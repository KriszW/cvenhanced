// What the extension did about an application the owner sent in the tab (A-09), as the service
// worker reports it: a listing marked as applied (with Undo), or the question "Did you just
// apply?". The worker does the work; this hook asks, listens for `event/sentChanged`, and runs the
// panel's buttons.
import { useCallback, useEffect, useRef, useState } from 'react';
import { callWorker, type SentView } from '../shared/messages';
import { usePageEvents } from '../shared/ui/app';

export type SentAction = 'undo' | 'accept' | 'dismiss';

export interface Sent {
  data: SentView | null;
  busy: SentAction | null;
  actionError: unknown;
  undo: () => void;
  accept: () => void;
  dismiss: () => void;
}

export function useSent(tabId: number | null): Sent {
  const [loaded, setLoaded] = useState<{ tabId: number; view: SentView } | null>(null);
  const [busy, setBusy] = useState<SentAction | null>(null);
  const [actionError, setActionError] = useState<{ tabId: number; error: unknown } | null>(null);
  const generation = useRef(0);

  const load = useCallback(() => {
    const mine = ++generation.current;
    if (tabId === null) return;
    callWorker('sent/status', { tabId }).then(
      (view) => {
        if (mine === generation.current) setLoaded({ tabId, view });
      },
      () => {
        // Nothing to show; the rest of the panel says what is wrong with the connection.
        if (mine === generation.current) setLoaded(null);
      },
    );
  }, [tabId]);

  useEffect(() => {
    load();
  }, [load]);

  usePageEvents((event) => {
    if ((event.type === 'event/sentChanged' && event.payload.tabId === tabId) || event.type === 'event/settingsChanged') load();
  });

  const run = useCallback(
    (action: SentAction) => {
      if (tabId === null) return;
      const mine = ++generation.current;
      setBusy(action);
      setActionError(null);
      const type = action === 'undo' ? 'sent/undo' : action === 'accept' ? 'sent/accept' : 'sent/dismiss';
      callWorker(type, { tabId })
        .then((view) => {
          if (mine === generation.current) setLoaded({ tabId, view });
        })
        .catch((error: unknown) => {
          setActionError({ tabId, error });
        })
        .finally(() => {
          setBusy(null);
        });
    },
    [tabId],
  );

  return {
    data: tabId !== null && loaded?.tabId === tabId ? loaded.view : null,
    busy,
    actionError: tabId !== null && actionError?.tabId === tabId ? actionError.error : null,
    undo: useCallback(() => {
      run('undo');
    }, [run]),
    accept: useCallback(() => {
      run('accept');
    }, [run]),
    dismiss: useCallback(() => {
      run('dismiss');
    }, [run]),
  };
}
