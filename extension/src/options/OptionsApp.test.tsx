import { cleanup, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { renderPage, workerReplies } from '../../test/render';
import { OptionsApp } from './OptionsApp';

const TOKEN = `cve_${'a1B2c3D4e5'.repeat(5).slice(0, 43)}`;

let chrome: FakeChrome;
let paired = false;
let colorScheme = 'system';
let autoApplied = true;

const sent = (type: string) => chrome.runtime.sendMessage.mock.calls.map((c) => c[0] as { type: string; payload: unknown }).filter((m) => m.type === type);

beforeEach(() => {
  chrome = installFakeChrome();
  paired = false;
  colorScheme = 'system';
  autoApplied = true;
  chrome.runtime.sendMessage.mockImplementation(
    workerReplies({
      'settings/get': () => ({ backendUrl: 'http://localhost:8480', paired, language: null, colorScheme, autoApplied }),
      'settings/colorScheme': (payload: { colorScheme: string }) => {
        colorScheme = payload.colorScheme;
        return { backendUrl: 'http://localhost:8480', paired, language: null, colorScheme, autoApplied };
      },
      'settings/autoApplied': (payload: { enabled: boolean }) => {
        autoApplied = payload.enabled;
        return { backendUrl: 'http://localhost:8480', paired, language: null, colorScheme, autoApplied };
      },
      'settings/save': (payload: { backendUrl: string; token?: string }) => {
        if (payload.token !== undefined) paired = true;
        return { backendUrl: payload.backendUrl, paired, language: null, colorScheme, autoApplied };
      },
      'settings/forgetToken': () => {
        paired = false;
        return { backendUrl: 'http://localhost:8480', paired, language: null, colorScheme, autoApplied };
      },
      'settings/language': (payload: { language: string | null }) => ({ backendUrl: 'http://localhost:8480', paired, language: payload.language, colorScheme, autoApplied }),
      'connection/check': () => ({ state: 'connected', backendUrl: 'http://localhost:8480', displayName: 'Alex Example', authMethod: 'token' }),
    }),
  );
});

afterEach(() => {
  // Unmount first: effects clean up through chrome.*.
  cleanup();
  vi.unstubAllGlobals();
});

describe('options page', () => {
  it('pairs: asks for the backend host permission, saves the token and shows whom it connects as', async () => {
    await renderPage(<OptionsApp />);
    await waitFor(() => {
      expect(screen.getByRole('textbox', { name: /Backend address/ })).toHaveValue('http://localhost:8480');
    });
    await userEvent.click(screen.getByLabelText(/Personal access token/));
    await userEvent.paste(TOKEN);
    await userEvent.click(screen.getByRole('button', { name: 'Test connection' }));

    expect(await screen.findByText('Connected as Alex Example.')).toBeInTheDocument();
    expect(chrome.permissions.request).toHaveBeenCalledWith({ origins: ['http://localhost:8480/*'] });
    expect(sent('settings/save')[0]?.payload).toEqual({ backendUrl: 'http://localhost:8480', token: TOKEN });
    expect(sent('connection/check')[0]?.payload).toEqual({ force: true });
    // The token is not shown again.
    expect(screen.getByLabelText(/Personal access token/)).toHaveValue('');
    expect(screen.getByTestId('token-state')).toHaveTextContent('A token is saved for this address.');
  });

  it('refuses something that is not a token, without saving', async () => {
    await renderPage(<OptionsApp />);
    await userEvent.click(await screen.findByLabelText(/Personal access token/));
    await userEvent.paste('password123');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText(/That is not a CVEnhanced token/)).toBeInTheDocument();
    expect(sent('settings/save')).toEqual([]);
    expect(chrome.permissions.request).not.toHaveBeenCalled();
  });

  it('refuses an address with a path', async () => {
    await renderPage(<OptionsApp />);
    const address = await screen.findByRole('textbox', { name: /Backend address/ });
    await userEvent.clear(address);
    await userEvent.paste('http://localhost:8480/api');
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText(/without a path/)).toBeInTheDocument();
    expect(sent('settings/save')).toEqual([]);
  });

  it('warns when the host permission is refused', async () => {
    chrome.permissions.request.mockResolvedValueOnce(false);
    await renderPage(<OptionsApp />);
    await userEvent.click(await screen.findByLabelText(/Personal access token/));
    await userEvent.paste(TOKEN);
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText(/Access to http:\/\/localhost:8480 was not granted/)).toBeInTheDocument();
  });

  it('forgets the token', async () => {
    paired = true;
    await renderPage(<OptionsApp />);
    const forget = await screen.findByRole('button', { name: 'Forget token' });
    await waitFor(() => {
      expect(forget).toBeEnabled();
    });
    await userEvent.click(forget);
    expect(await screen.findByText('The token is forgotten.')).toBeInTheDocument();
    expect(screen.getByTestId('token-state')).toHaveTextContent('No token is saved.');
  });

  it('shows why the connection failed', async () => {
    paired = true;
    chrome.runtime.sendMessage.mockImplementation(
      workerReplies({
        'settings/get': () => ({ backendUrl: 'http://localhost:8480', paired: true, language: null, colorScheme: 'system' }),
        'connection/check': () => ({ state: 'failed', backendUrl: 'http://localhost:8480', error: 'network' }),
      }),
    );
    await renderPage(<OptionsApp />);
    await waitFor(() => {
      expect(screen.getByTestId('token-state')).toHaveTextContent('A token is saved');
    });
    await userEvent.click(screen.getByRole('button', { name: 'Test connection' }));
    expect(await screen.findByText(/The backend did not answer/)).toBeInTheDocument();
  });

  it('chooses the colour scheme, and the page follows at once', async () => {
    await renderPage(<OptionsApp />);
    const select = await screen.findByLabelText('Colour scheme', { selector: 'input' });
    await waitFor(() => {
      expect(select).toHaveValue('System (follow the browser)');
    });
    await userEvent.click(select);
    await userEvent.click(await screen.findByRole('option', { name: 'Dark', hidden: true }));
    expect(sent('settings/colorScheme')[0]?.payload).toEqual({ colorScheme: 'dark' });
    // The worker tells every page; this one changes its scheme.
    for (const listener of chrome.runtime.onMessage.listeners) {
      listener({ type: 'event/settingsChanged', payload: {} }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') }, () => undefined);
    }
    await waitFor(() => {
      expect(document.documentElement).toHaveAttribute('data-mantine-color-scheme', 'dark');
    });
    await userEvent.click(select);
    await userEvent.click(await screen.findByRole('option', { name: 'Light', hidden: true }));
    for (const listener of chrome.runtime.onMessage.listeners) {
      listener({ type: 'event/settingsChanged', payload: {} }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') }, () => undefined);
    }
    await waitFor(() => {
      expect(document.documentElement).toHaveAttribute('data-mantine-color-scheme', 'light');
    });
  });

  it('toggles automatic tracking of sent applications', async () => {
    await renderPage(<OptionsApp />);
    const toggle = await screen.findByRole('switch', { name: /^Add sent applications to the tracker automatically/ });
    await waitFor(() => {
      expect(toggle).toBeEnabled();
    });
    expect(toggle).toBeChecked();

    await userEvent.click(toggle);
    expect(sent('settings/autoApplied')[0]?.payload).toEqual({ enabled: false });
    await waitFor(() => {
      expect(toggle).not.toBeChecked();
    });

    await userEvent.click(toggle);
    expect(sent('settings/autoApplied')[1]?.payload).toEqual({ enabled: true });
    await waitFor(() => {
      expect(toggle).toBeChecked();
    });
  });
});