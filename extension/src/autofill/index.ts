// The autofill script. The service worker injects it into every frame of a tab it may reach when
// the owner clicks "Fill application" in the side panel (chrome.scripting, never declared on
// pages; D-15: on click, never automatically). It reads the frame's form, fills what the plan
// says, marks the fields and shows the bar; afterwards it listens for the owner sending the form
// it filled and tells the worker (A-09: counts only). It never submits a form, never makes a
// network call, never reads extension storage, and never throws into the page.
import type { BarAction, FrameScan } from '../shared/autofill';
import { callWorker, fail, isFromWorker, isMessageOf, ok, validateAutofillMessage, type AutofillMessage, type Reply } from '../shared/messages';
import { detectLanguage } from '../content/language';
import { showBar, type Bar } from './bar';
import { unmarkAll } from './marks';
import { FrameRun } from './run';
import { scanDocument, type ScanResult } from './scan';
import { SentWatch } from './sent';

declare global {
  // The isolated world's own global, invisible to the page.
  var __cvenhancedAutofill: { alive: () => boolean } | undefined;
}

const LANG_PATTERN = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$/;
/** The owner's edits are reported to the worker at most this often. */
const UPDATE_DEBOUNCE_MS = 250;

function httpOnly(url: string): string {
  return /^https?:\/\//i.test(url) ? url : '';
}

function start(): void {
  let scan: ScanResult | null = null;
  let run: FrameRun | null = null;
  /** The last run this frame took part in (it stays after an undo, until the next fill). */
  let lastRunId: string | null = null;
  /** The run the bar in this frame shows (the top frame may show it without fields of its own). */
  let barRunId: string | null = null;
  let bar: Bar | null = null;
  let barHost: Element | null = null;
  let updateTimer: ReturnType<typeof setTimeout> | undefined;
  /** Listens for the owner sending the form the last fill filled (stopped by Undo or the next fill). */
  let sentWatch: SentWatch | null = null;

  const watchSent = (current: FrameRun): void => {
    sentWatch?.stop();
    const runId = current.runId;
    sentWatch = new SentWatch(current.filledElements(), (kind, facts) => {
      callWorker('sent/signal', { runId, kind, ...facts }).catch(() => {
        // The worker restarts: the confirmation page that follows is asked about again.
      });
    });
    sentWatch.start();
  };

  const reportChange = (): void => {
    if (updateTimer !== undefined) clearTimeout(updateTimer);
    updateTimer = setTimeout(() => {
      updateTimer = undefined;
      if (run === null) return;
      callWorker('autofill/frameUpdate', { runId: run.runId, counts: run.counts(), attention: run.attention() }).catch(() => {
        // The worker restarts or the extension was reloaded: the marks stay right on the page.
      });
    }, UPDATE_DEBOUNCE_MS);
  };

  const barAction = (action: BarAction): void => {
    if (barRunId === null) return;
    callWorker('autofill/barAction', { runId: barRunId, action }).catch(() => {
      // Without the worker the bar can still be closed.
      if (action === 'close') clear();
    });
  };

  const clear = (): void => {
    run?.clear();
    unmarkAll();
    bar?.remove();
    bar = null;
    barHost = null;
  };

  const doScan = (overwrite: boolean): FrameScan => {
    scan = scanDocument(document, overwrite, barHost);
    const labels = scan.records.map((r) => r.field.label).join('. ');
    const pageLang = document.documentElement.lang.trim();
    const lang = LANG_PATTERN.test(pageLang) ? pageLang : (detectLanguage(labels, '') ?? '');
    return {
      url: location.href,
      title: document.title.slice(0, 1000),
      lang,
      referrer: httpOnly(document.referrer),
      fields: scan.records.map((r) => r.field),
      kept: scan.kept.length,
      truncated: scan.truncated,
      childFrames: scan.childFrames,
    };
  };

  const handle = async (message: AutofillMessage): Promise<Reply<unknown>> => {
    switch (message.type) {
      case 'autofill/scan':
        return ok(doScan(message.payload.overwrite));
      case 'autofill/apply': {
        if (scan === null) return fail('no_form');
        run?.clear();
        const { runId, fills, files, overwrite } = message.payload;
        run = new FrameRun(runId, scan.records, scan.kept);
        lastRunId = runId;
        run.setOnChange(reportChange);
        await run.apply(fills, files, overwrite);
        watchSent(run);
        return ok({ counts: run.counts(), attention: run.attention() });
      }
      case 'autofill/undo': {
        if (run?.runId !== message.payload.runId) return ok({ restored: 0 });
        const restored = run.undo();
        run = null;
        sentWatch?.stop();
        sentWatch = null;
        unmarkAll();
        return ok({ restored });
      }
      case 'autofill/focus':
        return ok({ found: run?.runId === message.payload.runId && run.focus(message.payload.index) });
      case 'autofill/collect':
        return ok({ items: run?.runId === message.payload.runId ? run.collect() : [] });
      case 'autofill/bar': {
        barRunId = message.payload.runId;
        lastRunId ??= barRunId;
        if (bar === null) {
          bar = showBar(message.payload, barAction);
          barHost = document.querySelector('[data-cvenhanced="autofill-bar"]');
        } else {
          bar.update(message.payload);
        }
        return ok({ shown: true });
      }
      case 'autofill/clear':
        clear();
        return ok({ cleared: true });
      case 'autofill/ping':
        return ok({ alive: lastRunId === message.payload.runId });
    }
  };

  chrome.runtime.onMessage.addListener((raw: unknown, sender, sendResponse) => {
    if (!isFromWorker(sender, chrome.runtime.id, chrome.runtime.getURL(''))) return false;
    // The detector's content script (top frames) answers its own requests.
    if (!isMessageOf(raw, 'autofill/')) return false;
    const message = validateAutofillMessage(raw);
    if (message === null) {
      sendResponse(fail('invalid_message'));
      return false;
    }
    handle(message)
      .then(sendResponse)
      .catch(() => {
        sendResponse(fail('internal'));
      });
    return true;
  });
}

// Injected again on every click: the first copy of this extension's instance stays in charge.
if (globalThis.__cvenhancedAutofill?.alive() !== true) {
  const id = chrome.runtime.id;
  globalThis.__cvenhancedAutofill = { alive: () => typeof chrome.runtime.id === 'string' && chrome.runtime.id === id };
  try {
    start();
  } catch {
    // Never into the page.
  }
}
