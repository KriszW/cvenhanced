import { lazy, type ComponentType, type LazyExoticComponent } from 'react';

// After a release, an open tab still runs the old build; its next page chunk is gone from the
// server. The page then reloads once to get the new build. A sessionStorage flag stops a loop:
// if the chunk is missing again right after the reload, the error reaches the error display,
// whose "reload" button is the user's choice. Nothing else ever reloads on its own.

const reloadKey = 'cve.stale-build-reload';

/** Indirection so tests can observe the reload (jsdom cannot). */
export const pageReloader = {
  reload: (): void => {
    window.location.reload();
  },
};

function storage(): Storage | null {
  try {
    return window.sessionStorage;
  } catch {
    return null;
  }
}

/** Reloads the page unless this tab already did so for a missing chunk; returns whether it did. */
export function reloadOnceForStaleBuild(): boolean {
  const s = storage();
  if (!s || s.getItem(reloadKey)) return false;
  s.setItem(reloadKey, '1');
  pageReloader.reload();
  return true;
}

/** A chunk loaded fine: a later stale build may reload once again. */
export function clearStaleBuildReload(): void {
  storage()?.removeItem(reloadKey);
}

/** React.lazy for a feature page, with the stale build reload. */
export function lazyPage(
  loader: () => Promise<{ default: ComponentType }>,
): LazyExoticComponent<ComponentType> {
  return lazy(async () => {
    try {
      const module = await loader();
      clearStaleBuildReload();
      return module;
    } catch (error) {
      if (reloadOnceForStaleBuild()) return new Promise<never>(() => undefined);
      throw error;
    }
  });
}

/** Vite reports a failed preload of a chunk's dependencies with this event. */
export function listenForStaleBuild(target: Window = window): () => void {
  const onPreloadError = (event: Event) => {
    if (reloadOnceForStaleBuild()) event.preventDefault();
  };
  target.addEventListener('vite:preloadError', onPreloadError);
  return () => {
    target.removeEventListener('vite:preloadError', onPreloadError);
  };
}
