import { cleanup, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { renderPage, workerReplies } from '../../test/render';
import type { AutofillRunView, AutofillView } from '../shared/autofill';
import type { ListingCapture } from '../shared/listing';
import { ExtensionError, type RemoteListing } from '../shared/messages';
import { PanelApp } from './PanelApp';

const BACKEND = 'http://localhost:8480';
const remote: RemoteListing = { paired: true, backendUrl: BACKEND, aiConfigured: true, listing: null, tailoring: null, matchPreview: null, matchPreviewError: null };
const idle: AutofillView = { paired: true, backendUrl: BACKEND, listing: null, run: null, blocked: [] };
const run: AutofillRunView = {
  runId: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99',
  counts: { filled: 14, review: 3, sensitive: 2, missing: 1 },
  kept: 2,
  truncated: 0,
  fields: 22,
  aiStatus: 'used',
  fileName: 'Jordan Sample - CV.pdf',
  fileError: null,
  unreachable: [],
  undone: false,
  learned: null,
  listing: { id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42', title: 'Senior Go Engineer', company: 'Example Systems Kft.' },
};

let chrome: FakeChrome;

function worker(table: Record<string, (payload: never) => unknown>) {
  chrome.runtime.sendMessage.mockImplementation(
    workerReplies({
      'connection/check': () => ({ state: 'connected', backendUrl: BACKEND, displayName: 'Alex Example', authMethod: 'token' }),
      'listing/get': () => ({ tabId: 5, capture: null, edited: false }),
      'listing/lookup': () => remote,
      'autofill/status': () => idle,
      ...table,
    }),
  );
}

const sent = (type: string) => chrome.runtime.sendMessage.mock.calls.map((c) => c[0] as { type: string; payload: unknown }).filter((m) => m.type === type);
const section = async () => within(await screen.findByRole('region', { name: 'Application' }));

beforeEach(() => {
  chrome = installFakeChrome();
  window.history.replaceState({}, '', '/sidepanel.html?tabId=5');
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('the Application section', () => {
  it('fills the form on the owner\'s click, with "overwrite filled fields" as they chose, and shows what it did', async () => {
    worker({ 'autofill/fill': () => ({ ...idle, run }) });
    await renderPage(<PanelApp />);
    const app = await section();
    expect(app.getByText(/never sends the form/)).toBeInTheDocument();
    expect(app.getByTestId('autofill-no-listing')).toBeInTheDocument();
    await userEvent.click(app.getByRole('checkbox', { name: /Overwrite filled fields/ }));
    await userEvent.click(app.getByRole('button', { name: 'Fill application' }));

    expect(sent('autofill/fill')[0]?.payload).toEqual({ tabId: 5, overwrite: true });
    const summary = await app.findByRole('list', { name: 'What the fill did' });
    expect(within(summary).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Filled 14', 'Review 3', 'Left for you 2 (sensitive)', 'Missing 1']);
    expect(app.getByText('2 fields already held a value and were kept.')).toBeInTheDocument();
    expect(app.getByTestId('autofill-file')).toHaveTextContent('Attached: Jordan Sample - CV.pdf');
    expect(app.getByRole('button', { name: 'Fill again (next step)' })).toBeInTheDocument();
  });

  it('says which listing the fill is for', async () => {
    worker({ 'autofill/status': () => ({ ...idle, listing: run.listing }) });
    await renderPage(<PanelApp />);
    expect((await section()).getByTestId('autofill-listing')).toHaveTextContent('For: Senior Go Engineer at Example Systems Kft.');
  });

  it('walks the fields to review, undoes the fill and saves the answers', async () => {
    let found = true;
    worker({
      'autofill/status': () => ({ ...idle, run }),
      'autofill/next': () => ({ found }),
      'autofill/save': () => ({ ...idle, run: { ...run, learned: { created: 2, updated: 1, unchanged: 0, dropped_sensitive: 1, dropped_profile: 1, dropped_empty: 0 } } }),
      'autofill/undo': () => ({ ...idle, run: { ...run, undone: true } }),
    });
    await renderPage(<PanelApp />);
    const app = await section();
    await userEvent.click(await app.findByRole('button', { name: 'Next field to review' }));
    expect(sent('autofill/next')[0]?.payload).toEqual({ tabId: 5 });
    found = false;
    await userEvent.click(app.getByRole('button', { name: 'Next field to review' }));
    expect(await app.findByText('Nothing left to review.')).toBeInTheDocument();

    await userEvent.click(app.getByRole('button', { name: 'Save answers' }));
    const learned = await app.findByTestId('autofill-learned');
    expect(learned).toHaveTextContent('Saved: 2 new, 1 updated, 0 unchanged.');
    expect(learned).toHaveTextContent('2 left out (sensitive, from your profile, or empty).');
    expect(within(learned).getByRole('link', { name: 'Open the answer library' })).toHaveAttribute('href', `${BACKEND}/answers`);

    await userEvent.click(app.getByRole('button', { name: 'Undo fill' }));
    expect(await app.findByTestId('autofill-undone')).toHaveTextContent('The fill was undone');
  });

  it('asks for access to a site it may not read inside the click, then fills', async () => {
    worker({ 'autofill/fill': () => ({ ...idle, blocked: ['https://apply.example.org/*'] }) });
    await renderPage(<PanelApp />);
    const app = await section();
    await userEvent.click(app.getByRole('button', { name: 'Fill application' }));
    const notice = await app.findByTestId('autofill-blocked');
    expect(notice).toHaveTextContent('Allow access to apply.example.org once');

    worker({ 'autofill/fill': () => ({ ...idle, run }) });
    await userEvent.click(within(notice).getByRole('button', { name: 'Allow access and fill' }));
    expect(chrome.permissions.request).toHaveBeenCalledWith({ origins: ['https://apply.example.org/*'] });
    expect(await app.findByRole('list', { name: 'What the fill did' })).toBeInTheDocument();
  });

  it('fills nothing when the owner refuses access, and says so', async () => {
    worker({ 'autofill/status': () => ({ ...idle, run: { ...run, unreachable: ['https://boards.example.com/*'] } }) });
    chrome.permissions.request.mockImplementation(() => Promise.resolve(false));
    await renderPage(<PanelApp />);
    const app = await section();
    const notice = await app.findByTestId('autofill-unreachable');
    expect(notice).toHaveTextContent('Part of this form is in a frame from boards.example.com');
    await userEvent.click(within(notice).getByRole('button', { name: 'Allow access and fill' }));
    expect(await app.findByText('Access was not granted, so the form was not filled.')).toBeInTheDocument();
    expect(sent('autofill/fill')).toEqual([]);
  });

  it('explains a page without a form, an AI that is not set up and a CV that could not be attached', async () => {
    worker({
      'autofill/status': () => ({ ...idle, run: { ...run, aiStatus: 'not_configured', fileName: null, fileError: 'AUTOFILL_FILE_NOT_FOUND' } }),
      'autofill/fill': () => new ExtensionError('no_form'),
    });
    await renderPage(<PanelApp />);
    const app = await section();
    expect(await app.findByText(/AI is not set up on your backend/)).toBeInTheDocument();
    expect(app.getByTestId('autofill-file-error')).toHaveTextContent('There is no CV to attach yet.');
    await userEvent.click(app.getByRole('button', { name: 'Fill again (next step)' }));
    expect(await app.findByTestId('autofill-error')).toHaveTextContent('No form fields found on this page.');
  });

  it('points to the settings when not paired', async () => {
    worker({ 'autofill/status': () => ({ ...idle, paired: false }) });
    await renderPage(<PanelApp />);
    const app = await section();
    expect(await app.findByText('Pair the extension with CVEnhanced to fill in applications.')).toBeInTheDocument();
    await userEvent.click(app.getByRole('button', { name: 'Open settings' }));
    expect(chrome.runtime.openOptionsPage).toHaveBeenCalled();
  });

  it('refreshes when the worker says the fill changed (the owner edited the page)', async () => {
    let current: AutofillView = { ...idle, run };
    worker({ 'autofill/status': () => current });
    await renderPage(<PanelApp />);
    const app = await section();
    expect(await app.findByText('Missing 1')).toBeInTheDocument();
    current = { ...idle, run: { ...run, counts: { ...run.counts, missing: 0 } } };
    for (const listener of chrome.runtime.onMessage.listeners) {
      listener({ type: 'event/autofillChanged', payload: { tabId: 5 } }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') });
    }
    expect(await app.findByText('Missing 0')).toBeInTheDocument();
  });

  it('speaks Hungarian', async () => {
    worker({ 'autofill/status': () => ({ ...idle, run }) });
    await renderPage(<PanelApp />, 'hu');
    const app = within(await screen.findByRole('region', { name: 'Jelentkezés' }));
    expect(await app.findByText('Rád hagyva 2 (érzékeny)')).toBeInTheDocument();
    expect(app.getByRole('button', { name: 'Válaszok mentése' })).toBeInTheDocument();
  });
});

describe('the listing badges', () => {
  const capture: ListingCapture = {
    url: 'https://jobs.example/jobs/1',
    source: 'generic',
    detection: 'json_ld',
    title: 'Senior Go Engineer',
    description_text: 'We build payment services.',
    requirements: [],
    nice_to_have: [],
    responsibilities: [],
    benefits: [],
    extra_info: [],
    confidence: 0.9,
    captured_at: '2026-11-28T10:00:00.000Z',
  };

  it.each([
    ['full_time', 'en', 'Full-time'],
    ['per_diem', 'en', 'Per diem'],
    ['part_time', 'hu', 'Részmunkaidő'],
    ['Vollzeit, unbefristet', 'en', 'Vollzeit, unbefristet'],
  ] as const)('shows the employment type %s as "%s" text %s', async (value, language, text) => {
    worker({ 'listing/get': () => ({ tabId: 5, capture: { ...capture, employment_type: value }, edited: false }) });
    await renderPage(<PanelApp />, language);
    expect(await screen.findByTestId('listing-employment-type')).toHaveTextContent(text);
  });
});
