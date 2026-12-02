// The tab's fill as the service worker reports it (the last run's counts, the listing it is for),
// and the panel's actions on it. The worker does the work; this hook asks, listens for its
// `event/autofillChanged`, and asks Chrome for site access inside the owner's click when the
// page (or a frame of it) may not be read yet.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { AutofillView } from '../shared/autofill';
import { callWorker } from '../shared/messages';
import { usePageEvents } from '../shared/ui/app';

export type AutofillAction = 'fill' | 'undo' | 'next' | 'save';
export type AutofillNotice = 'permissionDenied' | 'noneLeft' | null;

export interface AutofillState {
  data: AutofillView | null;
  loading: boolean;
  error: unknown;
  busy: AutofillAction | null;
  actionError: unknown;
  notice: AutofillNotice;
}

const INITIAL: AutofillState = { data: null, loading: true, error: null, busy: null, actionError: null, notice: null };

export interface Autofill extends AutofillState {
  fill: (overwrite: boolean) => void;
  /** Asks for access to `origins` (inside the click), then fills. */
  allowAndFill: (origins: string[], overwrite: boolean) => void;
  undo: () => void;
  next: () => void;
  save: () => void;
}

/** `listingKey` changes when the panel learns the tab's saved listing: the worker remembers it then. */
export function useAutofill(tabId: number | null, listingKey: string | null): Autofill {
  const [state, setState] = useState<AutofillState>(INITIAL);
  const generation = useRef(0);

  const load = useCallback(
    async (quiet: boolean) => {
      const mine = ++generation.current;
      if (tabId === null) {
        setState({ ...INITIAL, loading: false });
        return;
      }
      if (!quiet) setState((s) => ({ ...s, loading: true }));
      try {
        const data = await callWorker('autofill/status', { tabId });
        if (mine === generation.current) setState((s) => ({ ...s, data, loading: false, error: null }));
      } catch (error) {
        if (mine === generation.current) setState((s) => ({ ...s, loading: false, error }));
      }
    },
    // A newly saved listing changes what the next fill is for.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [tabId, listingKey],
  );

  useEffect(() => {
    setState(INITIAL);
    void load(false);
  }, [load]);

  usePageEvents((event) => {
    const forThisTab = (event.type === 'event/autofillChanged' || event.type === 'event/listingChanged') && event.payload.tabId === tabId;
    // A page left (the next step of a form, another site) changes what a fill would be for.
    if (forThisTab || event.type === 'event/settingsChanged') void load(true);
  });

  const run = useCallback(
    (action: AutofillAction, request: (tab: number) => Promise<AutofillView | null>) => {
      if (tabId === null) return;
      const mine = ++generation.current;
      setState((s) => ({ ...s, busy: action, actionError: null, notice: null }));
      request(tabId)
        .then((data) => {
          if (mine === generation.current) setState((s) => ({ ...s, data: data ?? s.data, busy: null, error: null }));
          else setState((s) => ({ ...s, busy: null }));
        })
        .catch((error: unknown) => {
          setState((s) => ({ ...s, busy: null, actionError: error }));
        });
    },
    [tabId],
  );

  const fill = useCallback((overwrite: boolean) => {
    run('fill', (tab) => callWorker('autofill/fill', { tabId: tab, overwrite }));
  }, [run]);

  const allowAndFill = useCallback(
    (origins: string[], overwrite: boolean) => {
      // Chrome asks the owner only inside a click: the request comes first, before any await.
      const asked = chrome.permissions.request({ origins });
      run('fill', async (tab) => {
        const granted = await asked.catch(() => false);
        if (!granted) {
          setState((s) => ({ ...s, notice: 'permissionDenied' }));
          return null;
        }
        return callWorker('autofill/fill', { tabId: tab, overwrite });
      });
    },
    [run],
  );

  const undo = useCallback(() => {
    run('undo', (tab) => callWorker('autofill/undo', { tabId: tab }));
  }, [run]);

  const next = useCallback(() => {
    run('next', async (tab) => {
      const { found } = await callWorker('autofill/next', { tabId: tab });
      if (!found) setState((s) => ({ ...s, notice: 'noneLeft' }));
      return null;
    });
  }, [run]);

  const save = useCallback(() => {
    run('save', (tab) => callWorker('autofill/save', { tabId: tab }));
  }, [run]);

  return { ...state, fill, allowAndFill, undo, next, save };
}
