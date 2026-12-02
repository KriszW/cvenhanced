// The tab's profile page and what was read of that profile, as the service worker holds it. Asked
// again when the tab loads another page (a "Show all" page), when the profile changes, when the
// settings change (pairing), and when the panel gets the focus back.
import { useCallback, useEffect, useRef, useState } from 'react';
import { callWorker, type ProfileView } from '../shared/messages';
import { usePageEvents } from '../shared/ui/app';

export type ProfileAction = 'read' | 'clear' | 'send';

export interface ProfileState {
  loading: boolean;
  view: ProfileView | null;
  busy: ProfileAction | null;
  /** The last failed action, shown until the next one. */
  actionError: { action: ProfileAction; error: unknown } | null;
}

export interface Profile extends ProfileState {
  read: () => Promise<boolean>;
  clear: () => Promise<boolean>;
  send: () => Promise<boolean>;
}

export function useProfile(tabId: number | null): Profile {
  const [state, setState] = useState<ProfileState>({ loading: true, view: null, busy: null, actionError: null });
  // Answers for an earlier tab are dropped.
  const generation = useRef(0);
  const shownTab = useRef(tabId);
  useEffect(() => {
    shownTab.current = tabId;
  }, [tabId]);

  const load = useCallback(async () => {
    const mine = ++generation.current;
    if (tabId === null) {
      setState({ loading: false, view: null, busy: null, actionError: null });
      return;
    }
    try {
      const view = await callWorker('profile/get', { tabId });
      if (mine === generation.current) setState((s) => ({ ...s, loading: false, view }));
    } catch {
      if (mine === generation.current) setState((s) => ({ ...s, loading: false, view: null }));
    }
  }, [tabId]);

  useEffect(() => {
    setState({ loading: true, view: null, busy: null, actionError: null });
    void load();
  }, [load]);

  usePageEvents((event) => {
    if (event.type === 'event/settingsChanged') void load();
    else if ((event.type === 'event/profileChanged' || event.type === 'event/listingChanged') && event.payload.tabId === tabId) void load();
  });

  useEffect(() => {
    const onFocus = (): void => void load();
    window.addEventListener('focus', onFocus);
    return () => {
      window.removeEventListener('focus', onFocus);
    };
  }, [load]);

  const run = useCallback(
    async (action: ProfileAction): Promise<boolean> => {
      if (tabId === null) return false;
      setState((s) => ({ ...s, busy: action, actionError: null }));
      try {
        const view = await callWorker(`profile/${action}`, { tabId });
        if (shownTab.current !== tabId) return true;
        // The action's answer is the freshest view: an ask started meanwhile (its own event) is dropped.
        generation.current++;
        setState((s) => ({ ...s, view, busy: null }));
        return true;
      } catch (error) {
        if (shownTab.current === tabId) setState((s) => ({ ...s, busy: null, actionError: { action, error } }));
        return false;
      }
    },
    [tabId],
  );

  return {
    ...state,
    read: useCallback(() => run('read'), [run]),
    clear: useCallback(() => run('clear'), [run]),
    send: useCallback(() => run('send'), [run]),
  };
}
