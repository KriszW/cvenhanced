import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome, type FakeChrome } from '../../test/chrome';
import { renderPage, workerReplies } from '../../test/render';
import type { ListingCapture } from '../shared/listing';
import { ExtensionError, type ListingExtraction, type RemoteListing, type TailoringView } from '../shared/messages';
import { PanelApp } from './PanelApp';
import { IN_FLIGHT_REFRESH_MS } from './useRemote';

const BACKEND = 'http://localhost:8480';
const LISTING_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42';
const TAILORING_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e50';

const capture: ListingCapture = {
  url: 'https://jobs.example/jobs/1',
  source: 'generic',
  detection: 'json_ld',
  title: 'Senior Go Engineer',
  company: 'Example Systems Kft.',
  description_text: 'We build payment services.',
  requirements: ['Go and PostgreSQL in production', 'Kubernetes', 'Rust'],
  nice_to_have: [],
  responsibilities: [],
  benefits: [],
  extra_info: [],
  language: 'en',
  confidence: 0.95,
  captured_at: '2026-11-28T10:00:00.000Z',
};

const remote = (extra: Partial<RemoteListing> = {}): RemoteListing => ({
  paired: true,
  backendUrl: BACKEND,
  aiConfigured: true,
  listing: null,
  tailoring: null,
  matchPreview: null,
  matchPreviewError: null,
  ...extra,
});

const saved = { id: LISTING_ID, status: 'saved' as const, appliedAt: null, statusOrigin: 'manual' as const };

const pending: TailoringView = {
  id: TAILORING_ID,
  listingId: LISTING_ID,
  status: 'pending',
  errorCode: null,
  language: 'en',
  templateId: 'ats_classic',
  targetPages: 2,
  pageCount: null,
  result: null,
  coverLetter: null,
  webUrl: `${BACKEND}/tailoring?id=${TAILORING_ID}`,
};

const ready: TailoringView = {
  ...pending,
  status: 'ready',
  pageCount: 2,
  result: {
    score: 75,
    matchedKeywords: ['Go', 'PostgreSQL', 'Kubernetes'],
    missingKeywords: ['Rust'],
    requirements: [
      { requirement: 'Go and PostgreSQL in production', covered: true },
      { requirement: 'Kubernetes', covered: true },
      { requirement: 'Rust', covered: false },
    ],
    notes: [],
    revertedChanges: 3,
    headline: 'Backend engineer for payment services',
    summary: 'Nine years of payment services in Go and PostgreSQL.',
    highlights: ['Led the move to an event-driven design.', 'Mentored four engineers.'],
  },
};

let chrome: FakeChrome;
let lookup: RemoteListing;

function worker(table: Record<string, (payload: never) => unknown> = {}) {
  chrome.runtime.sendMessage.mockImplementation(
    workerReplies({
      'connection/check': () => ({ state: 'connected', backendUrl: BACKEND, displayName: 'Alex Example', authMethod: 'token' }),
      'listing/get': () => ({ tabId: 5, capture, edited: false }),
      'listing/lookup': () => lookup,
      ...table,
    }),
  );
}

const sent = (type: string) =>
  chrome.runtime.sendMessage.mock.calls.map((c) => c[0] as { type: string; payload: unknown }).filter((m) => m.type === type);

/** What the worker broadcasts when a followed tailoring moves on; answers what the panel replied. */
function tailoringChanged(): unknown[] {
  const replies: unknown[] = [];
  for (const listener of chrome.runtime.onMessage.listeners) {
    listener({ type: 'event/tailoringChanged', payload: { listingId: LISTING_ID, tailoringId: TAILORING_ID } }, { id: chrome.runtime.id, url: chrome.runtime.getURL('service-worker.js') }, (reply: unknown) =>
      replies.push(reply),
    );
  }
  return replies;
}

const cv = async () => within(await screen.findByRole('region', { name: 'CV' }));

beforeEach(() => {
  chrome = installFakeChrome();
  window.history.replaceState({}, '', '/sidepanel.html?tabId=5');
  lookup = remote();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('the tracker', () => {
  it('saves the listing and marks it as applied', async () => {
    worker({
      'listing/save': () => (lookup = remote({ listing: saved })),
      'listing/markApplied': () => (lookup = remote({ listing: { ...saved, status: 'applied', appliedAt: '2026-11-28T10:00:00Z' } })),
    });
    await renderPage(<PanelApp />);
    const tracker = within(await screen.findByTestId('listing-tracker'));
    expect(tracker.getByTestId('tracker-status')).toHaveTextContent('Not saved in CVEnhanced');

    await userEvent.click(tracker.getByRole('button', { name: 'Save listing' }));
    await waitFor(() => {
      expect(tracker.getByTestId('tracker-status')).toHaveTextContent('Saved');
    });
    expect(sent('listing/save')[0]?.payload).toEqual({ tabId: 5 });
    expect(tracker.queryByRole('button', { name: 'Save listing' })).not.toBeInTheDocument();

    await userEvent.click(tracker.getByRole('button', { name: 'Mark as applied' }));
    await waitFor(() => {
      expect(tracker.getByTestId('tracker-status')).toHaveTextContent(`Applied on ${new Intl.DateTimeFormat('en', { dateStyle: 'medium' }).format(Date.parse('2026-11-28T10:00:00Z'))}`);
    });
    expect(tracker.queryByRole('button', { name: 'Mark as applied' })).not.toBeInTheDocument();
  });

  it('explains why a listing cannot be marked as applied', async () => {
    lookup = remote({ listing: saved });
    worker({ 'listing/markApplied': () => new ExtensionError('api', 'LISTING_ARCHIVED') });
    await renderPage(<PanelApp />);
    await userEvent.click(await screen.findByRole('button', { name: 'Mark as applied' }));
    expect(await screen.findByText(/archived in CVEnhanced/)).toBeInTheDocument();
  });

  it('says in the tracker row when a listing was marked as applied automatically', async () => {
    lookup = remote({ listing: { ...saved, status: 'applied', appliedAt: '2026-11-28T10:00:00Z', statusOrigin: 'extension_auto' } });
    worker();
    await renderPage(<PanelApp />);
    const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium' }).format(Date.parse('2026-11-28T10:00:00Z'));
    await waitFor(() => {
      expect(screen.getByTestId('tracker-status')).toHaveTextContent(`Applied on ${date} (added automatically)`);
    });
  });
});

describe('Tailor CV', () => {
  it('tailors with one click, shows the progress, and the result when the worker says it is ready', async () => {
    worker({ 'tailoring/start': () => (lookup = remote({ listing: saved, tailoring: pending })) });
    await renderPage(<PanelApp />);
    await userEvent.click(await (await cv()).findByRole('button', { name: 'Tailor CV' }));

    expect(sent('tailoring/start')[0]?.payload).toEqual({ tabId: 5, language: null, templateId: null, targetPages: 2 });
    expect(await (await cv()).findByText('Waiting for its turn…')).toBeInTheDocument();
    expect((await cv()).getByTestId('tailoring-progress')).toHaveTextContent(/You can close the panel/);

    lookup = remote({ listing: saved, tailoring: ready });
    // The panel shows this listing, so it tells the worker not to notify.
    expect(tailoringChanged()).toEqual([{ shown: true }]);

    const result = within(await screen.findByTestId('tailoring-result'));
    expect(result.getByTestId('match-score')).toHaveTextContent('75%');
    expect(result.getByTestId('page-count')).toHaveTextContent('2 pages');
    expect(result.getByTestId('target-pages')).toHaveTextContent('Target: 2 pages');
    expect(result.getByRole('progressbar', { name: 'Match score' })).toHaveAttribute('aria-valuenow', '75');
    expect(result.getByText('2 of 3 requirements covered')).toBeInTheDocument();
    const coverage = within(result.getByTestId('requirement-coverage'));
    expect(coverage.getByText('Rust').closest('li')).toHaveTextContent('Not covered:');
    expect(within(result.getByTestId('gaps')).getByText('Rust')).toBeInTheDocument();
    expect(result.getByTestId('honesty')).toHaveTextContent('3 AI changes were reverted to keep your CV truthful.');
    expect(result.getByText('Backend engineer for payment services')).toBeInTheDocument();
    expect(result.getByText('Mentored four engineers.')).toBeInTheDocument();
    expect(result.getByTestId('open-web-app')).toHaveAttribute('href', `${BACKEND}/tailoring?id=${TAILORING_ID}`);
    expect(screen.getByTestId('tracker-tailored')).toHaveTextContent('Tailored');
  });

  it('asks the worker again while a tailoring runs, in case an event was lost', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, toFake: ['setInterval', 'clearInterval'] });
    try {
      lookup = remote({ listing: saved, tailoring: { ...pending, status: 'running' } });
      worker();
      await renderPage(<PanelApp />);
      expect(await (await cv()).findByText('Tailoring your CV to this listing…')).toBeInTheDocument();
      const asked = sent('listing/lookup').length;
      lookup = remote({ listing: saved, tailoring: ready });
      await vi.advanceTimersByTimeAsync(IN_FLIGHT_REFRESH_MS);
      expect(await screen.findByTestId('tailoring-result')).toBeInTheDocument();
      expect(sent('listing/lookup').length).toBe(asked + 1);
      // Nothing runs any more: no more asking.
      await vi.advanceTimersByTimeAsync(IN_FLIGHT_REFRESH_MS * 3);
      expect(sent('listing/lookup').length).toBe(asked + 1);
    } finally {
      vi.useRealTimers();
    }
  });

  it('does not claim the listing when the event is about another one', async () => {
    lookup = remote({ listing: { ...saved, id: '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99' } });
    worker();
    await renderPage(<PanelApp />);
    await screen.findByTestId('listing-tracker');
    await waitFor(() => {
      expect(screen.getByTestId('tracker-status')).toHaveTextContent('Saved');
    });
    expect(tailoringChanged()).toEqual([]);
  });

  it('takes a chosen CV language, template and target length', async () => {
    worker({ 'tailoring/start': () => (lookup = remote({ listing: saved, tailoring: pending })) });
    await renderPage(<PanelApp />);
    const language = await (await cv()).findByRole('combobox', { name: 'CV language' });
    expect(language).toHaveValue("The listing's (English)");
    await userEvent.click(language);
    // jsdom runs no transitions: the open dropdown stays display: none, so the options count as hidden.
    await userEvent.click(await screen.findByRole('option', { name: 'German', hidden: true }));
    await userEvent.click((await cv()).getByRole('combobox', { name: 'Template' }));
    await userEvent.click(await screen.findByRole('option', { name: 'Compact', hidden: true }));
    const length = (await cv()).getByRole('combobox', { name: 'Target length' });
    expect(length).toHaveValue('2 pages');
    await userEvent.click(length);
    await userEvent.click(await screen.findByRole('option', { name: 'No page limit', hidden: true }));
    await userEvent.click((await cv()).getByRole('button', { name: 'Tailor CV' }));
    expect(sent('tailoring/start')[0]?.payload).toEqual({ tabId: 5, language: 'de', templateId: 'compact', targetPages: null });
  });

  it('downloads the PDF and the DOCX through the worker, and says where they went', async () => {
    lookup = remote({ listing: saved, tailoring: ready });
    worker({
      'tailoring/download': (payload: { format: string }) =>
        payload.format === 'pdf' ? { filename: 'Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf' } : new Error('download_failed'),
    });
    await renderPage(<PanelApp />);
    const result = within(await screen.findByTestId('tailoring-result'));
    await userEvent.click(result.getByRole('button', { name: 'Download PDF' }));
    expect(sent('tailoring/download')[0]?.payload).toEqual({ tailoringId: TAILORING_ID, document: 'cv', format: 'pdf' });
    expect(await result.findByTestId('download-done')).toHaveTextContent('Saved to your downloads: Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf');

    await userEvent.click(result.getByRole('button', { name: 'Download DOCX' }));
    expect(await result.findByTestId('download-error')).toHaveTextContent('The download did not work');
  });

  it('writes a cover letter and downloads it', async () => {
    lookup = remote({ listing: saved, tailoring: ready });
    worker({
      'tailoring/coverLetter': () => (lookup = remote({ listing: saved, tailoring: { ...ready, coverLetter: { status: 'running', errorCode: null, available: false } } })),
      'tailoring/download': () => ({ filename: 'Jordan Sample - Cover letter.pdf' }),
    });
    await renderPage(<PanelApp />);
    const letter = within(await screen.findByTestId('cover-letter'));
    await userEvent.click(letter.getByRole('button', { name: 'Write a cover letter' }));
    expect(sent('tailoring/coverLetter')[0]?.payload).toEqual({ tabId: 5, tailoringId: TAILORING_ID });
    expect(await letter.findByText('Writing your cover letter…')).toBeInTheDocument();

    lookup = remote({ listing: saved, tailoring: { ...ready, coverLetter: { status: 'ready', errorCode: null, available: true } } });
    tailoringChanged();
    await userEvent.click(await letter.findByRole('button', { name: 'Letter PDF' }));
    expect(sent('tailoring/download')[0]?.payload).toEqual({ tailoringId: TAILORING_ID, document: 'cover_letter', format: 'pdf' });
  });

  it('offers to try a failed tailoring again, with its reason', async () => {
    lookup = remote({ listing: saved, tailoring: { ...pending, status: 'failed', errorCode: 'AI_TIMEOUT' } });
    worker({ 'tailoring/retry': () => (lookup = remote({ listing: saved, tailoring: pending })) });
    await renderPage(<PanelApp />);
    const failed = within(await screen.findByTestId('tailoring-failed'));
    expect(failed.getByText('The AI provider took too long. Try again.')).toBeInTheDocument();
    await userEvent.click(failed.getByRole('button', { name: 'Try again' }));
    expect(sent('tailoring/retry')[0]?.payload).toEqual({ tabId: 5, tailoringId: TAILORING_ID });
    expect(await (await cv()).findByTestId('tailoring-progress')).toBeInTheDocument();
  });

  it('tailors again over a ready one, or goes back to it', async () => {
    lookup = remote({ listing: saved, tailoring: ready });
    worker();
    await renderPage(<PanelApp />);
    await userEvent.click(await (await cv()).findByRole('button', { name: 'Tailor again' }));
    expect((await cv()).getByRole('button', { name: 'Tailor CV' })).toBeInTheDocument();
    await userEvent.click((await cv()).getByRole('button', { name: 'Cancel' }));
    expect(screen.getByTestId('tailoring-result')).toBeInTheDocument();
  });

  it('without AI, explains how to set it up and shows the keyword match', async () => {
    lookup = remote({ aiConfigured: false, listing: saved, matchPreview: { score: 67, keywords: ['Go', 'PostgreSQL', 'Rust'], matchedKeywords: ['Go', 'PostgreSQL'], missingKeywords: ['Rust'] } });
    worker();
    await renderPage(<PanelApp />);
    const notice = within(await (await cv()).findByTestId('ai-not-configured'));
    expect(notice.getByText('AI is not set up')).toBeInTheDocument();
    expect(notice.getByText(/OPENAI_API_KEY/)).toBeInTheDocument();
    expect(notice.getByRole('link', { name: 'How AI is set up (web app)' })).toHaveAttribute('href', `${BACKEND}/about`);
    const preview = within((await cv()).getByTestId('match-preview'));
    expect(preview.getByTestId('match-preview-score')).toHaveTextContent('67%');
    expect(within(preview.getByTestId('match-preview-missing')).getByText('Rust')).toBeInTheDocument();
    expect((await cv()).getByRole('button', { name: 'Check the keyword match again' })).toBeInTheDocument();
    expect((await cv()).queryByRole('combobox', { name: 'CV language' })).not.toBeInTheDocument();
  });

  it('links the CV editor when the main CV is missing', async () => {
    worker({ 'tailoring/start': () => new ExtensionError('api', 'TAILORING_MAIN_CV_MISSING') });
    await renderPage(<PanelApp />);
    await userEvent.click(await (await cv()).findByRole('button', { name: 'Tailor CV' }));
    expect(await (await cv()).findByRole('link', { name: 'Open the CV editor' })).toHaveAttribute('href', `${BACKEND}/cv`);
    // Back to the form, ready for another try.
    expect((await cv()).getByRole('button', { name: 'Tailor CV' })).toBeEnabled();
  });

  it('asks to pair first, and says when CVEnhanced cannot be asked', async () => {
    lookup = remote({ paired: false });
    worker();
    await renderPage(<PanelApp />);
    expect(await (await cv()).findByText('Pair the extension with CVEnhanced to tailor your CV for this listing.')).toBeInTheDocument();
    cleanup();

    chrome.runtime.sendMessage.mockImplementation(
      workerReplies({
        'connection/check': () => ({ state: 'failed', backendUrl: BACKEND, error: 'network' }),
        'listing/get': () => ({ tabId: 5, capture, edited: false }),
        'listing/lookup': () => new Error('network'),
      }),
    );
    await renderPage(<PanelApp />);
    expect(await (await cv()).findByText('CVEnhanced could not be asked about this listing.')).toBeInTheDocument();
    expect((await cv()).getByRole('button', { name: 'Check again' })).toBeInTheDocument();
  });

  it('speaks Hungarian', async () => {
    lookup = remote({ listing: saved, tailoring: ready });
    worker();
    await renderPage(<PanelApp />, 'hu');
    expect(await screen.findByRole('heading', { name: 'Önéletrajz' })).toBeInTheDocument();
    expect(await screen.findByTestId('honesty')).toHaveTextContent('3 MI-változtatást visszavontunk');
    expect(screen.getByRole('button', { name: 'PDF letöltése' })).toBeInTheDocument();
  });
});

describe('Extract with AI', () => {
  const extraction: ListingExtraction = {
    capture: { ...capture, title: 'Junior Platform Engineer', requirements: ['2+ years with Linux servers'] },
    dropped: 2,
    droppedFields: ['salary_text'],
  };

  it('reads the page with AI and lets the user check the fields before they are used', async () => {
    worker({
      'listing/get': () => ({ tabId: 5, capture: null, edited: false }),
      'listing/extract': () => extraction,
      'listing/update': (payload: { capture: ListingCapture }) => ({ tabId: 5, capture: payload.capture, edited: true }),
    });
    await renderPage(<PanelApp />);
    const button = await screen.findByRole('button', { name: 'Extract with AI' });
    await waitFor(() => {
      expect(button).toBeEnabled();
    });
    await userEvent.click(button);

    const review = within(await screen.findByTestId('extract-review'));
    expect(review.getByText('Check what the AI read')).toBeInTheDocument();
    expect(review.getByText('3 items were left out because the page does not contain them.')).toBeInTheDocument();
    expect(review.getByRole('textbox', { name: 'Title' })).toHaveValue('Junior Platform Engineer');
    await userEvent.click(review.getByRole('button', { name: 'Use these fields' }));

    const update = sent('listing/update')[0]?.payload as { capture: ListingCapture };
    expect(update.capture).toMatchObject({ title: 'Junior Platform Engineer', requirements: ['2+ years with Linux servers'] });
    expect(await screen.findByTestId('listing-title')).toHaveTextContent('Junior Platform Engineer');
  });

  it('explains a backend without AI', async () => {
    worker({ 'listing/extract': () => new ExtensionError('api', 'AI_NOT_CONFIGURED') });
    await renderPage(<PanelApp />);
    await userEvent.click(await screen.findByRole('button', { name: 'Extract with AI' }));
    const notice = within(await screen.findByTestId('ai-not-configured'));
    expect(notice.getByText(/Reading a page with AI needs an AI provider/)).toBeInTheDocument();
  });
});
