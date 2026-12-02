// What the backend knows about the tab's listing (saved, applied, its newest tailoring), as the
// service worker reports it, kept fresh by the worker's events. The worker owns every backend
// call and follows running tailorings itself; this hook only asks and listens.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { ListingCapture } from '../shared/listing';
import {
  callWorker,
  isFromWorker,
  validatePageEvent,
  type CvTemplateId,
  type RemoteListing,
} from '../shared/messages';

export type RemoteAction = 'save' | 'apply' | 'tailor' | 'retry' | 'letter';

export interface RemoteState {
  data: RemoteListing | null;
  loading: boolean;
  /** Asking the worker failed (the backend is down, no host access, …). */
  error: unknown;
  /** The action running now. */
  busy: RemoteAction | null;
  /** The last failed action, shown until the next one. */
  actionError: { action: RemoteAction; error: unknown } | null;
}

export interface Remote extends RemoteState {
  reload: () => void;
  save: () => Promise<boolean>;
  markApplied: () => Promise<boolean>;
  tailor: (language: string | null, templateId: CvTemplateId | null, targetPages: number | null) => Promise<boolean>;
  retry: (tailoringId: string) => Promise<boolean>;
  coverLetter: (tailoringId: string) => Promise<boolean>;
}

const INITIAL: RemoteState = { data: null, loading: true, error: null, busy: null, actionError: null };

/**
 * While something runs, the panel asks again this often, in case an event was lost (a worker
 * that restarted between polls). Asking also makes the worker resume following it.
 */
export const IN_FLIGHT_REFRESH_MS = 10_000;

function isRunning(data: RemoteListing | null): boolean {
  const running = (status: string | undefined) => status === 'pending' || status === 'running';
  return running(data?.tailoring?.status) || running(data?.tailoring?.coverLetter?.status);
}

export function useRemote(tabId: number | null, capture: ListingCapture | null): Remote {
  const [state, setState] = useState<RemoteState>(INITIAL);
  // Answers for an earlier tab or page are dropped.
  const generation = useRef(0);
  const shownListing = useRef<string | null>(null);
  const key = tabId === null ? null : `${String(tabId)}|${capture?.url ?? ''}|${capture?.canonical_url ?? ''}`;

  const load = useCallback(
    async (quiet: boolean) => {
      const mine = ++generation.current;
      if (tabId === null) {
        setState({ ...INITIAL, loading: false });
        return;
      }
      if (!quiet) setState((s) => ({ ...s, loading: true }));
      try {
        const data = await callWorker('listing/lookup', { tabId });
        if (mine === generation.current) setState((s) => ({ ...s, data, loading: false, error: null }));
      } catch (error) {
        if (mine === generation.current) setState((s) => ({ ...s, loading: false, error }));
      }
    },
    // The key covers the page: a new page in the tab asks again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [tabId, key],
  );

  useEffect(() => {
    setState(INITIAL);
    void load(false);
  }, [load]);

  useEffect(() => {
    shownListing.current = state.data?.listing?.id ?? null;
  }, [state.data]);

  const running = isRunning(state.data);
  useEffect(() => {
    if (!running) return undefined;
    const timer = setInterval(() => void load(true), IN_FLIGHT_REFRESH_MS);
    return () => {
      clearInterval(timer);
    };
  }, [running, load]);

  useEffect(() => {
    const listener = (raw: unknown, sender: chrome.runtime.MessageSender, sendResponse: (response: unknown) => void): false => {
      if (!isFromWorker(sender, chrome.runtime.id, chrome.runtime.getURL(''))) return false;
      const event = validatePageEvent(raw);
      if (event?.type === 'event/tailoringChanged' && event.payload.listingId === shownListing.current) {
        // This panel shows the listing: the worker need not notify.
        sendResponse({ shown: true });
        void load(true);
      } else if (event?.type === 'event/settingsChanged' || (event?.type === 'event/sentChanged' && event.payload.tabId === tabId)) {
        // A sent application marked or undone in this tab changes the tracker row.
        void load(true);
      }
      return false;
    };
    chrome.runtime.onMessage.addListener(listener);
    return () => {
      chrome.runtime.onMessage.removeListener(listener);
    };
  }, [load, tabId]);

  const run = useCallback(
    async (action: RemoteAction, request: (tab: number) => Promise<RemoteListing>): Promise<boolean> => {
      if (tabId === null) return false;
      const mine = ++generation.current;
      setState((s) => ({ ...s, busy: action, actionError: null }));
      try {
        const data = await request(tabId);
        if (mine === generation.current) setState((s) => ({ ...s, data, busy: null, error: null }));
        return true;
      } catch (error) {
        setState((s) => ({ ...s, busy: null, actionError: mine === generation.current ? { action, error } : s.actionError }));
        return false;
      }
    },
    [tabId],
  );

  return {
    ...state,
    reload: useCallback(() => void load(false), [load]),
    save: useCallback(() => run('save', (tab) => callWorker('listing/save', { tabId: tab })), [run]),
    markApplied: useCallback(() => run('apply', (tab) => callWorker('listing/markApplied', { tabId: tab })), [run]),
    tailor: useCallback(
      (language: string | null, templateId: CvTemplateId | null, targetPages: number | null) =>
        run('tailor', (tab) => callWorker('tailoring/start', { tabId: tab, language, templateId, targetPages })),
      [run],
    ),
    retry: useCallback((tailoringId: string) => run('retry', (tab) => callWorker('tailoring/retry', { tabId: tab, tailoringId })), [run]),
    coverLetter: useCallback(
      (tailoringId: string) => run('letter', (tab) => callWorker('tailoring/coverLetter', { tabId: tab, tailoringId })),
      [run],
    ),
  };
}
