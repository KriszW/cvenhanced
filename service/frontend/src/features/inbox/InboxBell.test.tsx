import { focusManager } from '@tanstack/react-query';
import { act, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import InboxBell from './InboxBell';

const t = i18next.t.bind(i18next);

function stubCount(initial: number) {
  let count = initial;
  const calls = stubApi({ 'GET /api/v1/inbox/unread-count': () => json({ count }) });
  return {
    calls,
    set: (n: number) => {
      count = n;
    },
  };
}

describe('InboxBell', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows the unread count and links to the inbox', async () => {
    stubCount(3);
    renderPage(<InboxBell />);
    const bell = await screen.findByRole('link', { name: t('inbox:bell.unread', { count: 3 }) });
    expect(bell).toHaveAttribute('href', '/inbox');
    expect(screen.getByText('3')).toBeInTheDocument();
  });

  it('shows no number when nothing is unread, and 99+ above 99', async () => {
    const count = stubCount(0);
    const view = renderPage(<InboxBell />);
    expect(await screen.findByRole('link', { name: t('inbox:bell.label') })).toBeInTheDocument();
    expect(screen.queryByText('0')).not.toBeInTheDocument();
    view.unmount();

    count.set(250);
    renderPage(<InboxBell />);
    expect(await screen.findByRole('link', { name: t('inbox:bell.unread', { count: 250 }) })).toBeInTheDocument();
    expect(screen.getByText(t('inbox:bell.overflow'))).toBeInTheDocument();
  });

  it('asks again when the tab gets the focus', async () => {
    const count = stubCount(1);
    renderPage(<InboxBell />);
    await screen.findByRole('link', { name: t('inbox:bell.unread', { count: 1 }) });
    count.set(2);
    act(() => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });
    expect(await screen.findByRole('link', { name: t('inbox:bell.unread', { count: 2 }) })).toBeInTheDocument();
    focusManager.setFocused(undefined);
  });

  it('asks again every minute', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const count = stubCount(1);
    renderPage(<InboxBell />);
    await screen.findByRole('link', { name: t('inbox:bell.unread', { count: 1 }) });
    count.set(4);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000);
    });
    await waitFor(() => {
      expect(screen.getByRole('link', { name: t('inbox:bell.unread', { count: 4 }) })).toBeInTheDocument();
    });
    expect(count.calls.filter((c) => c.path === '/api/v1/inbox/unread-count').length).toBeGreaterThanOrEqual(2);
  });

  it('stays a plain bell when the count cannot be read', async () => {
    stubApi({ 'GET /api/v1/inbox/unread-count': () => apiError('LOGIN_REQUIRED', 1002, 401) });
    renderPage(<InboxBell />);
    expect(await screen.findByRole('link', { name: t('inbox:bell.label') })).toBeInTheDocument();
  });
});
