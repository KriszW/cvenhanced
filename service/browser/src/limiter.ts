// The render limiter: at most `concurrency` renders at once, a bounded queue behind them, and a
// minimum delay between two render starts on the same host.

export class BusyError extends Error {
  override name = "BusyError";
}

export class AbortedError extends Error {
  override name = "AbortedError";
}

export type LimiterOptions = {
  concurrency: number;
  maxQueue: number;
  hostDelayMs: number;
  now?: () => number;
  sleep?: (ms: number) => Promise<void>;
};

const defaultSleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export class Limiter {
  readonly #concurrency: number;
  readonly #maxQueue: number;
  readonly #hostDelayMs: number;
  readonly #now: () => number;
  readonly #sleep: (ms: number) => Promise<void>;
  readonly #waiting: Array<() => void> = [];
  readonly #lastStart = new Map<string, number>();
  #active = 0;

  constructor(opts: LimiterOptions) {
    this.#concurrency = Math.max(1, opts.concurrency);
    this.#maxQueue = Math.max(0, opts.maxQueue);
    this.#hostDelayMs = Math.max(0, opts.hostDelayMs);
    this.#now = opts.now ?? Date.now;
    this.#sleep = opts.sleep ?? defaultSleep;
  }

  get active(): number {
    return this.#active;
  }

  get queued(): number {
    return this.#waiting.length;
  }

  // run waits for a slot (BusyError when the queue is full), then for the host's delay, then runs
  // fn. A signal aborted while waiting gives up the turn (AbortedError).
  async run<T>(host: string, fn: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    await this.#acquire();
    try {
      if (signal?.aborted) throw new AbortedError("caller went away");
      await this.#hostGate(host);
      if (signal?.aborted) throw new AbortedError("caller went away");
      return await fn();
    } finally {
      this.#release();
    }
  }

  async #acquire(): Promise<void> {
    if (this.#active < this.#concurrency) {
      this.#active++;
      return;
    }
    if (this.#waiting.length >= this.#maxQueue) throw new BusyError("render queue is full");
    // The releasing caller hands its slot over, so #active stays counted.
    await new Promise<void>((resolve) => this.#waiting.push(resolve));
  }

  #release(): void {
    const next = this.#waiting.shift();
    if (next) next();
    else this.#active--;
  }

  // The start time is reserved before sleeping, so two renders of one host never start closer
  // than hostDelayMs apart, whichever slot they run in.
  async #hostGate(host: string): Promise<void> {
    const now = this.#now();
    const last = this.#lastStart.get(host);
    const start = last === undefined ? now : Math.max(now, last + this.#hostDelayMs);
    this.#lastStart.set(host, start);
    if (start > now) await this.#sleep(start - now);
  }
}
