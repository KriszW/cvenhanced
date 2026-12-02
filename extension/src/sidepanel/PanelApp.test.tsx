import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { renderPage, workerReplies } from '../../test/render';
import type { AutofillView } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import type { ConnectionStatus, RemoteListing } from '../shared/messages';
import { PanelApp } from './PanelApp';

const capture: ListingCapture = {
  url: 'https://jobs.example/jobs/1',
  source: 'greenhouse',
  detection: 'site',
  title: 'Product Designer',
  company: 'Lumen Orchard',
  location: 'Lisbon',
  workplace_type: 'hybrid',
  description_text: 'We make a planning app.',
  requirements: ['A portfolio', 'Prototyping'],
  nice_to_have: ['Gardening'],
  responsibilities: ['Own the calendar'],
  benefits: [],
  extra_info: [{ label: 'validThrough', value: '2026-12-20T00:00:00.000Z' }],
  confidence: 0.97,
  captured_at: '2026-11-28T10:00:00.000Z',
};

const connected: ConnectionStatus = { state: 'connected', backendUrl: 'http://localhost:8480', displayName: 'Alex Example', authMethod: 'token' };
const notPairedRemote: RemoteListing = {
  paired: false,
  backendUrl: 'http://localhost:8480',
  aiConfigured: null,
  listing: null,
  tailoring: null,
  matchPreview: null,
  matchPreviewError: null,
};

const notPairedAutofill: AutofillView = { paired: false, backendUrl: 'http://localhost:8480', listing: null, run: null, blocked: [] };

let chrome: FakeChrome;

function worker(table: Record<string, (payload: never) => unknown>) {
  chrome.runtime.sendMessage.mockImplementation(
    workerReplies({ 'connection/check': () => connected, 'listing/lookup': () => notPairedRemote, 'autofill/status': () => notPairedAutofill, ...table }),
  );
}

const sent = (type: string) => chrome.runtime.sendMessage.mock.calls.map((c) => c[0] as { type: string; payload: unknown }).filter((m) => m.type === type);

beforeEach(() => {
  chrome = installFakeChrome();
  window.history.replaceState({}, '', '/sidepanel.html?tabId=5');
});

afterEach(() => {
  // Unmount first: effects clean up through chrome.*.
  cleanup();
  vi.unstubAllGlobals();
});

describe('side panel', () => {
  it('shows the detected listing of the tab and the connection', async () => {
    worker({ 'listing/get': () => ({ tabId: 5, capture, edited: false }) });
    await renderPage(<PanelApp />);

    expect(await screen.findByTestId('listing-title')).toHaveTextContent('Product Designer');
    expect(screen.getByTestId('listing-company')).toHaveTextContent('Lumen Orchard');
    const requirements = within(screen.getByTestId('listing-requirements'));
    expect(requirements.getByText('A portfolio')).toBeInTheDocument();
    expect(requirements.getByText('Prototyping')).toBeInTheDocument();
    expect(within(screen.getByTestId('listing-benefits')).getByText('Nothing found')).toBeInTheDocument();
    expect(screen.getByText('Hybrid')).toBeInTheDocument();
    expect(screen.getByText('Apply by')).toBeInTheDocument();
    expect(screen.getByText('Greenhouse')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'CV' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Application' })).toBeInTheDocument();
    expect(await screen.findByText('Connected as Alex Example')).toBeInTheDocument();
    expect(sent('listing/get')[0]?.payload).toEqual({ tabId: 5 });
  });

  it('offers "Scan this page" when nothing was detected, and AI extraction only once paired', async () => {
    worker({
      'listing/get': () => ({ tabId: 5, capture: null, edited: false }),
      'listing/scan': () => ({ tabId: 5, capture: { ...capture, detection: 'heuristic', confidence: 0.3, source: 'generic' }, edited: false }),
    });
    await renderPage(<PanelApp />);

    expect(await screen.findByText('No job listing found on this page')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Extract with AI' })).toBeDisabled();
    expect(await screen.findByText(/needs the extension paired/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Scan this page' }));

    expect(sent('listing/scan')[0]?.payload).toEqual({ tabId: 5, mode: 'generic' });
    expect(await screen.findByText(/may not be a job listing \(30% sure\)/)).toBeInTheDocument();
  });

  it('says when the page cannot be read', async () => {
    worker({ 'listing/get': () => ({ tabId: 5, capture: null, edited: false }), 'listing/scan': () => new Error('tab_unavailable') });
    await renderPage(<PanelApp />);
    await userEvent.click(await screen.findByRole('button', { name: 'Scan this page' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('This page cannot be read');
  });

  it('lets the user correct fields before use', async () => {
    worker({
      'listing/get': () => ({ tabId: 5, capture, edited: false }),
      'listing/update': (payload: { capture: ListingCapture }) => ({ tabId: 5, capture: payload.capture, edited: true }),
    });
    await renderPage(<PanelApp />);
    await userEvent.click(await screen.findByRole('button', { name: 'Edit' }));

    const title = screen.getByRole('textbox', { name: 'Title' });
    await userEvent.clear(title);
    await userEvent.paste('Senior Product Designer');
    const requirements = screen.getByRole('textbox', { name: 'Requirements' });
    await userEvent.type(requirements, '{enter}Figma');
    await userEvent.click(screen.getByRole('button', { name: 'Save changes' }));

    const update = sent('listing/update')[0]?.payload as { tabId: number; capture: ListingCapture };
    expect(update.tabId).toBe(5);
    expect(update.capture).toMatchObject({ title: 'Senior Product Designer', requirements: ['A portfolio', 'Prototyping', 'Figma'], url: capture.url });
    expect(await screen.findByText('Edited by you')).toBeInTheDocument();
  });

  it('rescans on request', async () => {
    worker({ 'listing/get': () => ({ tabId: 5, capture, edited: false }), 'listing/scan': () => ({ tabId: 5, capture, edited: false }) });
    await renderPage(<PanelApp />);
    await userEvent.click(await screen.findByRole('button', { name: 'Rescan' }));
    await waitFor(() => {
      expect(sent('listing/scan')[0]?.payload).toEqual({ tabId: 5, mode: 'auto' });
    });
  });

  it('points to the settings when not paired', async () => {
    worker({ 'listing/get': () => ({ tabId: 5, capture: null, edited: false }), 'connection/check': () => ({ state: 'not_paired', backendUrl: 'http://localhost:8480' }) });
    await renderPage(<PanelApp />);
    expect(await screen.findByText('Not paired with CVEnhanced')).toBeInTheDocument();
    await userEvent.click(within(screen.getByTestId('connection-status')).getByRole('button', { name: 'Open settings' }));
    expect(chrome.runtime.openOptionsPage).toHaveBeenCalled();
  });

  it('explains a refused token', async () => {
    worker({
      'listing/get': () => ({ tabId: 5, capture: null, edited: false }),
      'connection/check': () => ({ state: 'failed', backendUrl: 'http://localhost:8480', error: 'api', statusName: 'ACCESS_TOKEN_INVALID' }),
    });
    await renderPage(<PanelApp />);
    expect(await screen.findByText(/The backend refused the token/)).toBeInTheDocument();
  });

  it('speaks Hungarian', async () => {
    worker({ 'listing/get': () => ({ tabId: 5, capture, edited: false }) });
    await renderPage(<PanelApp />, 'hu');
    expect(await screen.findByRole('heading', { name: 'Hirdetés' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Elvárások' })).toBeInTheDocument();
    expect(await screen.findByText('Kapcsolódva: Alex Example')).toBeInTheDocument();
  });

  it('refreshes when the worker says the tab changed', async () => {
    let current: ListingCapture | null = null;
    worker({ 'listing/get': () => ({ tabId: 5, capture: current, edited: false }) });
    await renderPage(<PanelApp />);
    expect(await screen.findByText('No job listing found on this page')).toBeInTheDocument();

    current = capture;
    for (const listener of chrome.runtime.onMessage.listeners) {
      listener({ type: 'event/listingChanged', payload: { tabId: 5 } }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') });
    }
    expect(await screen.findByTestId('listing-title')).toHaveTextContent('Product Designer');
  });

  it('ignores events that do not come from the worker', async () => {
    let current: ListingCapture | null = null;
    worker({ 'listing/get': () => ({ tabId: 5, capture: current, edited: false }) });
    await renderPage(<PanelApp />);
    expect(await screen.findByText('No job listing found on this page')).toBeInTheDocument();
    const calls = sent('listing/get').length;

    current = capture;
    for (const listener of chrome.runtime.onMessage.listeners) {
      listener({ type: 'event/listingChanged', payload: { tabId: 5 } }, { id: chrome.runtime.id, url: 'https://evil.example/', tab: { id: 1 } });
      listener({ type: 'event/listingChanged', payload: { tabId: 5 } }, { id: 'another-extension', url: 'chrome-extension://another/service-worker.js' });
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(sent('listing/get').length).toBe(calls);
  });
});
