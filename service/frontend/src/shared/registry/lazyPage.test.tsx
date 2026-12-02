import { act, render, screen } from '@testing-library/react';
import { Component, Suspense, type ComponentType, type ReactNode } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { lazyPage, listenForStaleBuild, pageReloader } from './lazyPage';

function Page() {
  return <p>page</p>;
}

class Boundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  override render() {
    return this.state.failed ? <p>failed</p> : this.props.children;
  }
}

async function renderLazy(loader: () => Promise<{ default: ComponentType }>) {
  const Lazy = lazyPage(loader);
  await act(async () => {
    render(
      <Boundary>
        <Suspense fallback={<p>loading</p>}>
          <Lazy />
        </Suspense>
      </Boundary>,
    );
    await Promise.resolve();
  });
}

const missingChunk = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module'));

describe('stale build handling', () => {
  it('reloads the page once when a page chunk is missing', async () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => undefined);
    await renderLazy(missingChunk);
    expect(reload).toHaveBeenCalledOnce();
    expect(screen.getByText('loading')).toBeInTheDocument();
  });

  it('shows the error instead of reloading again right after a reload', async () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => undefined);
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    window.sessionStorage.setItem('cve.stale-build-reload', '1');
    await renderLazy(missingChunk);
    expect(await screen.findByText('failed')).toBeInTheDocument();
    expect(reload).not.toHaveBeenCalled();
  });

  it('allows a new reload after a page loaded fine', async () => {
    window.sessionStorage.setItem('cve.stale-build-reload', '1');
    await renderLazy(() => Promise.resolve({ default: Page }));
    expect(await screen.findByText('page')).toBeInTheDocument();
    expect(window.sessionStorage.getItem('cve.stale-build-reload')).toBeNull();
  });

  it('handles a failed preload the same way', () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => undefined);
    const stop = listenForStaleBuild();
    const first = new Event('vite:preloadError', { cancelable: true });
    window.dispatchEvent(first);
    const second = new Event('vite:preloadError', { cancelable: true });
    window.dispatchEvent(second);
    stop();
    expect(reload).toHaveBeenCalledOnce();
    expect(first.defaultPrevented).toBe(true);
    expect(second.defaultPrevented).toBe(false);
  });
});
