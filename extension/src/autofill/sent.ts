// After a fill, the frame listens for the owner sending the form it filled (A-09): a trusted
// submit of that form (or of another form in this frame whose button reads like sending an
// application, the last step of a wizard), or a trusted press of its send button followed by the
// page moving on (another page, the form reset, the filled fields gone). It tells the worker which,
// with the form's field count and whether a CV was attached, never what a field holds. It only
// listens: it never sends a form itself (D-15).
import { controlLabel, formFacts, sendControlOf, submitKind, submitterOf, type FormFacts } from '../shared/sent';

/** After a press of the send button, the page moving on within this counts as sent. */
const CLICK_WATCH_MS = 15_000;
const POLL_MS = 500;

export type SentKind = 'submit' | 'click';
export type SentReport = (kind: SentKind, facts: FormFacts) => void;

interface UserActivation {
  isActive: boolean;
}

/** The owner's own act: a trusted event while the page has the owner's activation (a click, a key). */
function byTheOwner(event: Event): boolean {
  if (!event.isTrusted) return false;
  const activation = Reflect.get(navigator, 'userActivation') as UserActivation | undefined;
  return activation === undefined || activation.isActive;
}

export class SentWatch {
  private readonly filled: Element[];
  private readonly report: SentReport;
  private readonly roots = new Set<Document | ShadowRoot>();
  private listeners: [EventTarget, string, EventListener, boolean][] = [];
  private clickTimers: ReturnType<typeof setTimeout>[] = [];
  private poll: ReturnType<typeof setInterval> | undefined;
  /** A submit was reported since the last press of the send button (the page leaving after it is the same send). */
  private submitSeen = false;

  /** `filled`: the fields this fill put a value in. */
  constructor(filled: Element[], report: SentReport) {
    this.filled = filled;
    this.report = report;
    for (const el of filled) {
      const root = el.getRootNode();
      if (root instanceof Document || root instanceof ShadowRoot) this.roots.add(root);
    }
    this.roots.add(document);
  }

  start(): void {
    for (const root of this.roots) {
      this.listen(root, 'submit', (event) => {
        this.onSubmit(event);
      });
      this.listen(root, 'click', (event) => {
        this.onClick(event);
      });
    }
  }

  stop(): void {
    for (const [target, type, listener, capture] of this.listeners) target.removeEventListener(type, listener, capture);
    this.listeners = [];
    this.endClickWatch();
  }

  private listen(target: EventTarget, type: string, listener: EventListener, capture = true): void {
    target.addEventListener(type, listener, capture);
    this.listeners.push([target, type, listener, capture]);
  }

  private isFilledForm(form: HTMLFormElement): boolean {
    return this.filled.some((el) => (el as HTMLInputElement).form === form || form.contains(el));
  }

  private looseFacts(): FormFacts {
    const cvAttached = this.filled.some((el) => el instanceof HTMLInputElement && el.type === 'file' && (el.files?.length ?? 0) > 0);
    return { fieldCount: this.filled.length, cvAttached };
  }

  private send(kind: SentKind, facts: FormFacts): void {
    try {
      this.report(kind, facts);
    } catch {
      // Never into the page.
    }
  }

  private onSubmit(event: Event): void {
    try {
      const form = event.target;
      if (!byTheOwner(event) || !(form instanceof HTMLFormElement)) return;
      const kind = submitKind(controlLabel(submitterOf(form, (event as SubmitEvent).submitter) ?? form));
      // "Next" of a wizard is no send; a form the fill did not touch counts only when its button says so.
      if (kind === 'step' || (kind !== 'final' && !this.isFilledForm(form))) return;
      this.submitSeen = true;
      this.send('submit', formFacts(form));
    } catch {
      // Never into the page.
    }
  }

  private onClick(event: Event): void {
    try {
      if (!byTheOwner(event)) return;
      const control = sendControlOf(event.composedPath()[0] ?? event.target);
      if (control === null) return;
      const form = control.closest('form');
      const final = submitKind(controlLabel(control)) === 'final';
      if (form !== null ? !final && !this.isFilledForm(form) : !final) return;
      const facts = form !== null ? formFacts(form) : this.looseFacts();
      this.submitSeen = false;
      this.send('click', facts);
      this.watchAfterClick(form, facts);
    } catch {
      // Never into the page.
    }
  }

  /** The page moving on after the press: another page, the form reset, the filled fields gone. */
  private watchAfterClick(form: HTMLFormElement | null, facts: FormFacts): void {
    this.endClickWatch();
    const href = location.href;
    const sent = (): void => {
      this.endClickWatch();
      if (!this.submitSeen) this.send('submit', facts);
      this.submitSeen = true;
    };
    const onLeave: EventListener = () => {
      sent();
    };
    this.listen(window, 'pagehide', onLeave, false);
    if (form !== null) this.listen(form, 'reset', onLeave, false);
    this.poll = setInterval(() => {
      const gone = this.filled.length > 0 && this.filled.every((el) => !el.isConnected);
      if (location.href !== href || gone || (form !== null && !form.isConnected)) sent();
    }, POLL_MS);
    this.clickTimers.push(
      setTimeout(() => {
        this.endClickWatch();
      }, CLICK_WATCH_MS),
    );
  }

  private endClickWatch(): void {
    if (this.poll !== undefined) clearInterval(this.poll);
    this.poll = undefined;
    for (const timer of this.clickTimers) clearTimeout(timer);
    this.clickTimers = [];
    this.listeners = this.listeners.filter(([target, type, listener, capture]) => {
      if (type === 'pagehide' || type === 'reset') {
        target.removeEventListener(type, listener, capture);
        return false;
      }
      return true;
    });
  }
}
