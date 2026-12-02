import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { BusyError, Limiter } from "../src/limiter.ts";

const tick = () => new Promise<void>((r) => setImmediate(r));

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => (resolve = r));
  return { promise, resolve };
}

describe("Limiter", () => {
  it("runs at most `concurrency` at once and refuses beyond the queue", async () => {
    const limiter = new Limiter({ concurrency: 2, maxQueue: 2, hostDelayMs: 0 });
    const gates = Array.from({ length: 4 }, deferred);
    let running = 0;
    let peak = 0;
    const runs = gates.map((g, i) =>
      limiter.run(`host${i}`, async () => {
        running++;
        peak = Math.max(peak, running);
        await g.promise;
        running--;
        return i;
      }),
    );
    await tick();
    assert.equal(limiter.active, 2);
    assert.equal(limiter.queued, 2);
    await assert.rejects(limiter.run("host9", async () => 9), BusyError);

    gates.forEach((g) => g.resolve());
    assert.deepEqual(await Promise.all(runs), [0, 1, 2, 3]);
    assert.equal(peak, 2);
    assert.equal(limiter.active, 0);
    assert.equal(limiter.queued, 0);
  });

  it("keeps renders of one host hostDelayMs apart, other hosts unaffected", async () => {
    let clock = 1_000;
    const slept: number[] = [];
    const limiter = new Limiter({
      concurrency: 4,
      maxQueue: 4,
      hostDelayMs: 3_000,
      now: () => clock,
      sleep: async (ms) => {
        slept.push(ms);
      },
    });
    await limiter.run("a.example", async () => undefined);
    await limiter.run("b.example", async () => undefined);
    clock += 1_000;
    await limiter.run("a.example", async () => undefined);
    await limiter.run("a.example", async () => undefined);
    // a: first at 1000; second reserved at 4000 (slept 2000 from 2000); third at 7000 (slept 5000).
    assert.deepEqual(slept, [2_000, 5_000]);
  });

  it("frees the slot when the work throws", async () => {
    const limiter = new Limiter({ concurrency: 1, maxQueue: 0, hostDelayMs: 0 });
    await assert.rejects(limiter.run("h", async () => Promise.reject(new Error("boom"))), /boom/);
    assert.equal(await limiter.run("h", async () => 7), 7);
  });
});
