import { cleanup, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { renderPage, workerReplies } from '../../test/render';
import type { AutofillView } from '../shared/autofill';
import { ExtensionError, type ConnectionStatus, type ProfileView } from '../shared/messages';
import { PanelApp } from './PanelApp';

const ALEX = 'https://www.linkedin.com/in/alex-example/';
const IMPORT_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e77';
const connected: ConnectionStatus = { state: 'connected', backendUrl: 'http://localhost:8480', displayName: 'Alex Example', authMethod: 'token' };
const autofill: AutofillView = { paired: true, backendUrl: 'http://localhost:8480', listing: null, run: null, blocked: [] };

const onMain: ProfileView = { tabId: 5, page: { profileUrl: ALEX, kind: 'main' }, paired: true, collected: null, sent: null };
const readMain: ProfileView = {
  ...onMain,
  collected: {
    name: 'Alex Example',
    updatedAt: 1,
    sections: [
      { section: 'intro', count: 1, from: 'main', truncated: false, skipped: 0 },
      { section: 'experience', count: 3, from: 'main', truncated: true, skipped: 1 },
      { section: 'skills', count: 2, from: 'main', truncated: true, skipped: 0 },
    ],
  },
};
const readDetails: ProfileView = {
  ...readMain,
  page: { profileUrl: ALEX, kind: 'experience' },
  collected: {
    name: 'Alex Example',
    updatedAt: 2,
    sections: [
      { section: 'intro', count: 1, from: 'main', truncated: false, skipped: 0 },
      { section: 'experience', count: 7, from: 'details', truncated: false, skipped: 0 },
    ],
  },
};

let chrome: FakeChrome;

function worker(table: Record<string, (payload: never) => unknown>) {
  chrome.runtime.sendMessage.mockImplementation(
    workerReplies({
      'connection/check': () => connected,
      'autofill/status': () => autofill,
      'listing/get': () => ({ tabId: 5, capture: null, edited: false }),
      'listing/lookup': () => ({ paired: true, backendUrl: 'http://localhost:8480', aiConfigured: null, listing: null, tailoring: null, matchPreview: null, matchPreviewError: null }),
      ...table,
    }),
  );
}

const sent = (type: string) => chrome.runtime.sendMessage.mock.calls.map((c) => c[0] as { type: string; payload: unknown }).filter((m) => m.type === type);

/** The worker's broadcast, as a page receives it. */
function broadcast(type: string, payload: unknown): void {
  for (const listener of chrome.runtime.onMessage.listeners) {
    listener({ type, payload }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') }, () => undefined);
  }
}

beforeEach(() => {
  chrome = installFakeChrome();
  window.history.replaceState({}, '', '/sidepanel.html?tabId=5');
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('the profile section', () => {
  it('replaces the listing on a profile page, says to import your own profile, and reads only on the click', async () => {
    let view = onMain;
    worker({ 'profile/get': () => view, 'profile/read': () => (view = readMain) });
    const user = userEvent.setup();
    await renderPage(<PanelApp />);

    expect(await screen.findByRole('heading', { name: 'Profile' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Listing' })).not.toBeInTheDocument();
    expect(screen.getByText('Import your own profile')).toBeInTheDocument();
    expect(screen.getByTestId('profile-page')).toHaveTextContent('This page: your profile');
    expect(screen.getByText('Nothing read yet.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send to CVEnhanced' })).toBeDisabled();
    expect(sent('profile/read')).toHaveLength(0);

    await user.click(screen.getByRole('button', { name: 'Read this page' }));
    expect(sent('profile/read')[0]?.payload).toEqual({ tabId: 5 });
    expect(await screen.findByText('Read so far: Alex Example')).toBeInTheDocument();
    expect(screen.getByText('Experience: 3 positions from the profile page')).toBeInTheDocument();
    expect(screen.getByText('Skills: 2 skills from the profile page')).toBeInTheDocument();
    expect(screen.getAllByText(/open “Show all” and read that page too/)).toHaveLength(2);
    expect(screen.getByText('1 entry could not be read (no dates found).')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Read this page again' })).toBeInTheDocument();
  });

  it('follows the tab to a "Show all" page, sends the profile and links its review', async () => {
    let view = readMain;
    worker({
      'profile/get': () => view,
      'profile/send': () => (view = { ...view, sent: { importId: IMPORT_ID, reviewUrl: `http://localhost:8480/cv-import?import=${IMPORT_ID}` } }),
    });
    const user = userEvent.setup();
    await renderPage(<PanelApp />);
    expect(await screen.findByText('Experience: 3 positions from the profile page')).toBeInTheDocument();

    view = readDetails;
    broadcast('event/profileChanged', { tabId: 5 });
    expect(await screen.findByText('Experience: 7 positions from the details page')).toBeInTheDocument();
    expect(screen.getByTestId('profile-page')).toHaveTextContent('This page: all of “Experience”');

    await user.click(screen.getByRole('button', { name: 'Send to CVEnhanced' }));
    expect(sent('profile/send')[0]?.payload).toEqual({ tabId: 5 });
    const review = await screen.findByRole('link', { name: 'Review in the web app' });
    expect(review).toHaveAttribute('href', `http://localhost:8480/cv-import?import=${IMPORT_ID}`);
    expect(review).toHaveAttribute('target', '_blank');
    expect(screen.getByRole('button', { name: 'Send again' })).toBeInTheDocument();
  });

  it('asks for pairing first, shows a refusal, and clears', async () => {
    let view: ProfileView = { ...readMain, paired: false };
    worker({
      'profile/get': () => view,
      'profile/clear': () => (view = { ...view, collected: null }),
    });
    const user = userEvent.setup();
    await renderPage(<PanelApp />);
    expect(await screen.findByText('Pair the extension with CVEnhanced to send your profile.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Send to CVEnhanced' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Clear' }));
    expect(await screen.findByText('Nothing read yet.')).toBeInTheDocument();

    view = readMain;
    worker({ 'profile/get': () => view, 'profile/send': () => new ExtensionError('api', 'CV_IMPORT_PROFILE_EMPTY') });
    broadcast('event/settingsChanged', {});
    await user.click(await screen.findByRole('button', { name: 'Send to CVEnhanced' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The pages read so far hold nothing for a CV.');
  });

  it('speaks Hungarian', async () => {
    worker({ 'profile/get': () => readDetails });
    await renderPage(<PanelApp />, 'hu');
    expect(await screen.findByText('A saját profilodat importáld')).toBeInTheDocument();
    expect(screen.getByText('Szakmai tapasztalat: 7 munkahely a részletes oldalról')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Küldés a CVEnhancednek' })).toBeEnabled();
  });

  it('is ready for the next click when the reading\'s own event arrived while it ran', async () => {
    let view = onMain;
    worker({
      'profile/get': () => view,
      'profile/read': async () => {
        // The worker tells every page about the change before it answers.
        broadcast('event/profileChanged', { tabId: 5 });
        await new Promise((r) => setTimeout(r, 20));
        return (view = readMain);
      },
    });
    const user = userEvent.setup();
    await renderPage(<PanelApp />);
    await user.click(await screen.findByRole('button', { name: 'Read this page' }));
    const again = await screen.findByRole('button', { name: 'Read this page again' });
    await waitFor(() => {
      expect(again).toBeEnabled();
    });
    expect(again).not.toHaveAttribute('data-loading');
  });

  it('shows the listing as before on any other page', async () => {
    worker({ 'profile/get': () => ({ ...onMain, page: null }) });
    await renderPage(<PanelApp />);
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Listing' })).toBeInTheDocument();
    });
    expect(screen.queryByRole('heading', { name: 'Profile' })).not.toBeInTheDocument();
  });
});
