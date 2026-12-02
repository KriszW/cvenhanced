// The content script, declared on every http(s) page (see docs/design.md for the trade-off).
// It does nothing but a cheap check unless the page looks like a job listing; then it extracts
// the listing and reports it to the service worker. On a page that may hold an application (a
// listing, an application page, or a tab the worker says holds one) it also listens for the
// owner sending a form and looks for a confirmation (A-09), reporting only counts and yes/no. It
// never touches the page, never makes a network call, never reads extension storage, and never
// throws into the page.
import type { ListingCapture } from '../shared/listing';
import { callWorker, fail, isFromWorker, isMessageOf, ok, validateContentMessage } from '../shared/messages';
import { profilePageOf } from '../shared/profile';
import { applicationForm, findConfirmation, looksLikeApplicationUrl } from '../shared/sent';
import { detectListing, isSpaSite, looksLikeJobPage } from './detect';
import { readPageText } from './pagetext';
import { readProfile } from './profile';

const DEBOUNCE_MS = 600;
const LATE_CHECKS_MS = [1_500, 4_000];
const WATCH_NON_SPA_MS = 20_000;
const MAX_SCANS_PER_MINUTE = 30;
/** After a send, a confirmation that renders without a page load is looked for this long. */
const CONFIRMATION_WATCH_MS = 60_000;
const CONFIRMATION_DEBOUNCE_MS = 500;

declare global {
  // The isolated world's own global, invisible to the page.
  var __cvenhancedContentLoaded: boolean | undefined;
}

interface UserActivation {
  isActive: boolean;
}

/**
 * Listens for the owner sending an application form, once armed: a trusted submit (the browser's,
 * after the owner's own click or Enter, never a page script's without one) of a form that looks
 * like an application form. The worker hears the form's field count and whether a CV was
 * attached, nothing it holds.
 */
function sentWatcher() {
  let armed = false;
  let confirmedReported = false;
  let observer: MutationObserver | null = null;

  const reportConfirmed = (): void => {
    if (confirmedReported) return;
    confirmedReported = true;
    callWorker('sent/confirmed', {}).catch(() => {
      confirmedReported = false;
    });
  };

  const stopWatching = (): void => {
    observer?.disconnect();
    observer = null;
  };

  /** A confirmation that renders late, or without a page load (a form sent in the page). */
  const watchConfirmation = (): void => {
    if (observer !== null) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    observer = new MutationObserver(() => {
      if (timer !== undefined) return;
      timer = setTimeout(() => {
        timer = undefined;
        if (findConfirmation(document, location.href)) {
          reportConfirmed();
          stopWatching();
        }
      }, CONFIRMATION_DEBOUNCE_MS);
    });
    observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, attributeFilter: ['hidden', 'style', 'class'] });
    setTimeout(stopWatching, CONFIRMATION_WATCH_MS);
  };

  const onSubmit = (event: Event): void => {
    try {
      if (!event.isTrusted || !(event.target instanceof HTMLFormElement)) return;
      const activation = Reflect.get(navigator, 'userActivation') as UserActivation | undefined;
      if (activation !== undefined && !activation.isActive) return;
      const facts = applicationForm(event.target, (event as SubmitEvent).submitter);
      if (facts === null) return;
      const referrer = /^https?:\/\//i.test(document.referrer) ? document.referrer.slice(0, 2048) : '';
      confirmedReported = false;
      callWorker('sent/submit', { ...facts, referrer }).catch(() => {
        // The worker restarts: the confirmation page that follows is asked about again.
      });
      watchConfirmation();
    } catch {
      // Never into the page.
    }
  };

  /** Starts listening (once). `check`: say now when the page already confirms an application. */
  const arm = (check: boolean): void => {
    if (!armed) {
      armed = true;
      document.addEventListener('submit', onSubmit, true);
    }
    if (check && findConfirmation(document, location.href)) reportConfirmed();
  };

  /** The worker's question on a page load: listen, and does the page confirm an application? */
  const answer = (confirm: boolean): { url: string; armed: boolean; confirmed: boolean } => {
    arm(false);
    const confirmed = findConfirmation(document, location.href);
    if (!confirmed && confirm) watchConfirmation();
    return { url: location.href, armed, confirmed };
  };

  return { isArmed: () => armed, arm, answer };
}

function start(): void {
  let lastUrl = location.href;
  let lastSignature: string | null = null;
  let observer: MutationObserver | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let recentScans: number[] = [];
  const sent = sentWatcher();

  const signature = (capture: ListingCapture | null): string =>
    capture === null
      ? 'none'
      : JSON.stringify([capture.url, capture.title, capture.company, capture.description_text.length, capture.requirements.length]);

  const report = (capture: ListingCapture | null, force: boolean): void => {
    const next = signature(capture);
    if (!force && next === lastSignature) return;
    lastSignature = next;
    callWorker('listing/report', { capture }).catch(() => {
      // The worker is restarting or the extension was reloaded; the next scan reports again.
    });
  };

  const scan = (): void => {
    try {
      const href = location.href;
      const urlChanged = href !== lastUrl;
      lastUrl = href;
      if (!looksLikeJobPage(document, href)) {
        // Clear a badge set for an earlier view of this tab (single-page navigation).
        if (urlChanged || (lastSignature !== null && lastSignature !== 'none')) report(null, urlChanged);
        return;
      }
      const now = Date.now();
      recentScans = recentScans.filter((t) => now - t < 60_000);
      if (recentScans.length >= MAX_SCANS_PER_MINUTE) return;
      recentScans.push(now);
      const capture = detectListing(document, href, { mode: 'auto' });
      if (capture !== null || urlChanged || lastSignature !== null) report(capture, urlChanged);
      // A listing page: an application may be sent from here (its own form) or confirmed here.
      if (capture !== null && !sent.isArmed()) sent.arm(true);
    } catch {
      // Never into the page.
    }
  };

  const schedule = (): void => {
    if (timer !== undefined) return;
    timer = setTimeout(() => {
      timer = undefined;
      scan();
    }, DEBOUNCE_MS);
  };

  const watch = (durationMs: number | null): void => {
    if (observer === null) {
      observer = new MutationObserver(schedule);
      observer.observe(document.documentElement, { childList: true, subtree: true });
    }
    if (durationMs !== null) {
      setTimeout(() => {
        if (!isSpaSite(location.href)) {
          observer?.disconnect();
          observer = null;
        }
      }, durationMs);
    }
  };

  chrome.runtime.onMessage.addListener((raw: unknown, sender, sendResponse) => {
    if (!isFromWorker(sender, chrome.runtime.id, chrome.runtime.getURL(''))) return false;
    // The autofill script, when injected into this frame, answers its own requests.
    if (!isMessageOf(raw, 'content/')) return false;
    const message = validateContentMessage(raw);
    if (message === null) {
      sendResponse(fail('invalid_message'));
      return false;
    }
    try {
      if (message.type === 'content/ping') {
        sendResponse(ok({ url: location.href }));
        return false;
      }
      if (message.type === 'content/pageText') {
        sendResponse(ok({ url: location.href, ...readPageText(document) }));
        return false;
      }
      if (message.type === 'content/profilePage') {
        sendResponse(ok({ url: location.href, profile: profilePageOf(location.href) }));
        return false;
      }
      if (message.type === 'content/readProfile') {
        // Only now, on the owner's "Read this page" in the panel: never on its own.
        sendResponse(ok({ read: readProfile(document, location.href) }));
        return false;
      }
      if (message.type === 'content/sentWatch') {
        sendResponse(ok(sent.answer(message.payload.confirm)));
        return false;
      }
      const capture = detectListing(document, location.href, { mode: message.payload.mode });
      lastUrl = location.href;
      lastSignature = signature(capture);
      sendResponse(ok({ capture }));
    } catch {
      sendResponse(fail('internal'));
    }
    return false;
  });

  // Single-page navigations: the Navigation API where present, history events otherwise. The
  // scan waits for the debounce, so the new view has rendered.
  const nav = (globalThis as { navigation?: EventTarget }).navigation;
  nav?.addEventListener('currententrychange', schedule);
  nav?.addEventListener('navigatesuccess', schedule);
  addEventListener('popstate', schedule);
  // A page restored from the back/forward cache: the worker cleared the tab when it loaded.
  addEventListener('pageshow', (event) => {
    if (event.persisted) {
      lastSignature = null;
      scan();
    }
  });

  scan();
  // An application page (its address says so): listen for the form being sent.
  if (looksLikeApplicationUrl(location.href)) sent.arm(true);
  if (isSpaSite(location.href)) {
    watch(null);
  } else if (looksLikeJobPage(document, location.href)) {
    watch(WATCH_NON_SPA_MS);
  }
  for (const delay of LATE_CHECKS_MS) {
    setTimeout(() => {
      if (lastSignature === null || lastSignature === 'none') scan();
    }, delay);
  }
}

if (globalThis.__cvenhancedContentLoaded !== true) {
  globalThis.__cvenhancedContentLoaded = true;
  try {
    start();
  } catch {
    // Never into the page.
  }
}
