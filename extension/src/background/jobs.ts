// The service worker follows every tailoring (and cover letter) it started until it is ready or
// failed, so closing the panel loses nothing. The jobs live in chrome.storage.local (ids, no
// secrets), so a restarted worker (or browser) carries on: resumePolling() runs at every start,
// and an alarm wakes a sleeping worker while jobs remain. When one finishes, open panels hear
// `event/tailoringChanged`; if no panel shows that listing, a notification says so.
import { broadcast, type TailoringStatus } from '../shared/messages';
import { requireBackend, toExtensionError } from './api';
import { workerText } from './i18n';
import { getTailoringRaw, isInFlight, webUrlOf } from './remote';
import { readConfig } from './storage';

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export type PollTarget = 'cv' | 'cover_letter';

export interface PollJob {
  tailoringId: string;
  listingId: string;
  /** What is awaited: the tailored CV, or its cover letter. */
  target: PollTarget;
  /** The backend the job was started on; a changed address drops the job. */
  backendUrl: string;
  /** For the notification. */
  title: string;
  company: string;
  startedAt: number;
  /** The last status seen. */
  status: TailoringStatus;
  /** Polls in a row that got no answer. */
  failures: number;
}

const JOBS_KEY = 'tailoringJobs';
export const POLL_ALARM = 'cvenhanced-tailoring-poll';
/** Poll every 2 s for the first minute, then every 5 s. */
const FAST_MS = 2_000;
const SLOW_MS = 5_000;
const FAST_FOR_MS = 60_000;
/** A job older than this is given up (the backend's lease is 10 minutes, with one retry). */
export const MAX_AGE_MS = 30 * 60_000;
/** Polls in a row without an answer before a job is given up. */
export const MAX_FAILURES = 30;
/** Notification ids: `tailoring:<id>` opens the tailoring in the web app when clicked. */
const NOTIFICATION_PREFIX = 'tailoring:';

export const jobKey = (target: PollTarget, tailoringId: string): string => `${target}:${tailoringId}`;

function isJob(value: unknown): value is PollJob {
  return (
    isRecord(value) &&
    typeof value.tailoringId === 'string' &&
    typeof value.listingId === 'string' &&
    (value.target === 'cv' || value.target === 'cover_letter') &&
    typeof value.backendUrl === 'string' &&
    typeof value.startedAt === 'number' &&
    typeof value.failures === 'number'
  );
}

export async function readJobs(): Promise<Record<string, PollJob>> {
  const stored = await chrome.storage.local.get(JOBS_KEY);
  const raw = stored[JOBS_KEY];
  const jobs: Record<string, PollJob> = {};
  if (!isRecord(raw)) return jobs;
  for (const [key, value] of Object.entries(raw)) if (isJob(value)) jobs[key] = value;
  return jobs;
}

// Every change of the stored jobs runs one after the other (read, change, write), so a job added
// while a poll is waiting for the backend is never overwritten by the poll's older copy.
let queue: Promise<unknown> = Promise.resolve();

function mutateJobs<T>(change: (jobs: Record<string, PollJob>) => T): Promise<T> {
  const next = queue.then(async () => {
    const jobs = await readJobs();
    const result = change(jobs);
    if (Object.keys(jobs).length === 0) await chrome.storage.local.remove(JOBS_KEY);
    else await chrome.storage.local.set({ [JOBS_KEY]: jobs });
    return result;
  });
  queue = next.catch(() => undefined);
  return next;
}

let timer: ReturnType<typeof setTimeout> | undefined;
let timerDue = 0;
let running: Promise<void> | null = null;

/** Starts following a tailoring (or its letter). A job already followed keeps its start time. */
export async function follow(job: Omit<PollJob, 'failures' | 'startedAt'> & { startedAt?: number }): Promise<void> {
  await mutateJobs((jobs) => {
    const key = jobKey(job.target, job.tailoringId);
    const existing = jobs[key];
    jobs[key] = { ...job, startedAt: existing?.startedAt ?? job.startedAt ?? Date.now(), failures: 0 };
  });
  schedule(FAST_MS);
  await ensureAlarm(true);
}

/** At every worker start: carry on with what an earlier worker was following. */
export async function resumePolling(): Promise<void> {
  const jobs = await readJobs();
  if (Object.keys(jobs).length === 0) {
    await ensureAlarm(false);
    return;
  }
  await ensureAlarm(true);
  await pollNow();
}

/** One poll of every job; concurrent callers share the running one. */
export function pollNow(): Promise<void> {
  running ??= pollOnce().finally(() => {
    running = null;
  });
  return running;
}

/** Polls after `delayMs`, unless a poll is due sooner already (frequent callers never postpone it). */
function schedule(delayMs: number): void {
  const due = Date.now() + delayMs;
  if (timer !== undefined && timerDue <= due) return;
  if (timer !== undefined) clearTimeout(timer);
  timerDue = due;
  timer = setTimeout(() => {
    timer = undefined;
    void pollNow();
  }, delayMs);
}

async function ensureAlarm(on: boolean): Promise<void> {
  try {
    if (!on) {
      await chrome.alarms.clear(POLL_ALARM);
      return;
    }
    if ((await chrome.alarms.get(POLL_ALARM)) === undefined) {
      // A backstop for a worker that went to sleep between polls (30 s is the shortest period).
      await chrome.alarms.create(POLL_ALARM, { periodInMinutes: 0.5 });
    }
  } catch {
    // Alarms are a backstop; the timer still runs while the worker is awake.
  }
}

type Outcome =
  | { kind: 'progress'; status: TailoringStatus }
  | { kind: 'done'; status: TailoringStatus; errorCode: string | null }
  | { kind: 'drop' }
  | { kind: 'retry' };

/** The status the job waits on, from the tailoring. */
function targetStatus(job: PollJob, tailoring: Awaited<ReturnType<typeof getTailoringRaw>>): { status: TailoringStatus; errorCode: string | null } {
  if (job.target === 'cv') return { status: tailoring.status, errorCode: tailoring.error_code ?? null };
  const letter = tailoring.cover_letter;
  // The letter is queued with a ready tailoring; a failed tailoring never writes it.
  if (letter === undefined) return tailoring.status === 'failed' ? { status: 'failed', errorCode: tailoring.error_code ?? null } : { status: 'pending', errorCode: null };
  return { status: letter.status, errorCode: letter.error_code ?? null };
}

async function pollOnce(): Promise<void> {
  const snapshot = await readJobs();
  const keys = Object.keys(snapshot);
  if (keys.length === 0) {
    await ensureAlarm(false);
    return;
  }
  const config = await readConfig();
  const now = Date.now();
  const outcomes = new Map<string, Outcome>();
  let backend: Awaited<ReturnType<typeof requireBackend>> | null = null;
  try {
    backend = await requireBackend();
  } catch {
    // Not paired (or no access) any more: nothing can be followed.
  }

  for (const key of keys) {
    const job = snapshot[key];
    if (job === undefined) continue;
    if (backend === null || config.backendUrl !== job.backendUrl || now - job.startedAt > MAX_AGE_MS) {
      outcomes.set(key, { kind: 'drop' });
      continue;
    }
    try {
      const { status, errorCode } = targetStatus(job, await getTailoringRaw(backend, job.tailoringId));
      outcomes.set(key, isInFlight(status) ? { kind: 'progress', status } : { kind: 'done', status, errorCode });
    } catch (error) {
      const failure = toExtensionError(error);
      // The tailoring is gone (another backend, another owner) or the token was refused.
      const final = failure.code === 'api' && /^(TAILORING_NOT_FOUND|ACCESS_TOKEN_INVALID|HTTP_404)$/.test(failure.statusName ?? '');
      outcomes.set(key, final ? { kind: 'drop' } : { kind: 'retry' });
    }
  }

  const changed: PollJob[] = [];
  const finished: { job: PollJob; status: TailoringStatus; errorCode: string | null }[] = [];
  const remaining = await mutateJobs((jobs) => {
    for (const [key, outcome] of outcomes) {
      const job = jobs[key];
      if (job === undefined) continue;
      if (outcome.kind === 'drop') {
        Reflect.deleteProperty(jobs, key);
      } else if (outcome.kind === 'done') {
        Reflect.deleteProperty(jobs, key);
        finished.push({ job, status: outcome.status, errorCode: outcome.errorCode });
      } else if (outcome.kind === 'progress') {
        if (outcome.status !== job.status) changed.push({ ...job, status: outcome.status });
        jobs[key] = { ...job, status: outcome.status, failures: 0 };
      } else if (job.failures + 1 >= MAX_FAILURES) {
        Reflect.deleteProperty(jobs, key);
      } else {
        jobs[key] = { ...job, failures: job.failures + 1 };
      }
    }
    return Object.values(jobs);
  });

  for (const job of changed) await broadcast('event/tailoringChanged', { listingId: job.listingId, tailoringId: job.tailoringId });
  for (const { job, status } of finished) await announce(job, status);

  if (remaining.length === 0) {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
    await ensureAlarm(false);
    return;
  }
  const fast = remaining.some((job) => Date.now() - job.startedAt < FAST_FOR_MS);
  schedule(fast ? FAST_MS : SLOW_MS);
}

/** Tells the panels; notifies the user when no panel shows the listing. */
async function announce(job: PollJob, status: TailoringStatus): Promise<void> {
  const reply = await broadcast('event/tailoringChanged', { listingId: job.listingId, tailoringId: job.tailoringId });
  if (isRecord(reply) && reply.shown === true) return;
  await notify(job, status === 'ready');
}

async function notify(job: PollJob, ready: boolean): Promise<void> {
  try {
    const t = await workerText();
    const listing =
      job.title === '' ? t('notifications.untitled') : job.company === '' ? job.title : t('notifications.listingAtCompany', { title: job.title, company: job.company });
    const kind = job.target === 'cv' ? (ready ? 'cvReady' : 'cvFailed') : ready ? 'letterReady' : 'letterFailed';
    await chrome.notifications.create(`${NOTIFICATION_PREFIX}${job.tailoringId}`, {
      type: 'basic',
      iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
      title: t(`notifications.${kind}Title`),
      message: listing,
      contextMessage: t(`notifications.${kind}Hint`),
      priority: 0,
    });
  } catch {
    // Notifications are switched off for the browser: the panel shows the result when opened.
  }
}

/** A click on a notification opens the tailoring in the web app. */
export async function onNotificationClicked(notificationId: string): Promise<void> {
  if (!notificationId.startsWith(NOTIFICATION_PREFIX)) return;
  const tailoringId = notificationId.slice(NOTIFICATION_PREFIX.length);
  const config = await readConfig();
  await chrome.tabs.create({ url: webUrlOf(config.backendUrl, tailoringId) });
  await chrome.notifications.clear(notificationId);
}

/** For tests: forget the in-memory timer and poll of a previous worker "instance". */
export function resetPollerForTests(): void {
  if (timer !== undefined) clearTimeout(timer);
  timer = undefined;
  running = null;
  queue = Promise.resolve();
}
