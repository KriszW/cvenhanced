// The listing of one tab, as the service worker holds it, kept fresh by its events.
import { useCallback, useEffect, useState } from 'react';
import type { ListingCapture } from '../shared/listing';
import { callWorker, type ScanMode, type TabListing } from '../shared/messages';
import { usePageEvents } from '../shared/ui/app';

export interface ListingState {
  loading: boolean;
  listing: TabListing | null;
  /** The last failed action (scan or save), shown until the next one. */
  error: unknown;
  busy: boolean;
}

export function useListing(tabId: number | null) {
  const [state, setState] = useState<ListingState>({ loading: true, listing: null, error: null, busy: false });

  const load = useCallback(async () => {
    if (tabId === null) {
      setState({ loading: false, listing: null, error: null, busy: false });
      return;
    }
    try {
      const listing = await callWorker('listing/get', { tabId });
      setState((s) => ({ ...s, loading: false, listing }));
    } catch (error) {
      setState((s) => ({ ...s, loading: false, listing: null, error }));
    }
  }, [tabId]);

  useEffect(() => {
    setState({ loading: true, listing: null, error: null, busy: false });
    void load();
  }, [load]);

  usePageEvents((event) => {
    if (event.type === 'event/listingChanged' && event.payload.tabId === tabId) void load();
  });

  const run = useCallback(async (action: () => Promise<TabListing>) => {
    setState((s) => ({ ...s, busy: true, error: null }));
    try {
      const listing = await action();
      setState({ loading: false, listing, error: null, busy: false });
      return true;
    } catch (error) {
      setState((s) => ({ ...s, busy: false, error }));
      return false;
    }
  }, []);

  const scan = useCallback(
    (mode: ScanMode) => (tabId === null ? Promise.resolve(false) : run(() => callWorker('listing/scan', { tabId, mode }))),
    [run, tabId],
  );
  const save = useCallback(
    (capture: ListingCapture) => (tabId === null ? Promise.resolve(false) : run(() => callWorker('listing/update', { tabId, capture }))),
    [run, tabId],
  );

  return { ...state, scan, save };
}
