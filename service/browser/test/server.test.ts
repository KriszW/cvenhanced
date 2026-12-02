import assert from "node:assert/strict";
import type { AddressInfo } from "node:net";
import type { Server } from "node:http";
import { after, before, describe, it } from "node:test";
import { Limiter } from "../src/limiter.ts";
import { silentLogger } from "../src/log.ts";
import { RenderError, type RenderResult } from "../src/renderer.ts";
import { newServer, type ServerDeps } from "../src/server.ts";
import type { RenderRequest } from "../src/validate.ts";

async function start(deps: Partial<ServerDeps>): Promise<{ server: Server; base: string }> {
  const server = newServer({
    limiter: new Limiter({ concurrency: 2, maxQueue: 2, hostDelayMs: 0 }),
    render: async () => page("<html></html>"),
    healthy: async () => true,
    allowPrivate: false,
    logger: silentLogger,
    ...deps,
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  return { server, base: `http://127.0.0.1:${(server.address() as AddressInfo).port}` };
}

const page = (html: string): RenderResult => ({ status: 200, finalUrl: "https://example.com/", html, timings: { navigationMs: 1, renderMs: 2 } });

const post = (base: string, body: unknown, type = "application/json") =>
  fetch(`${base}/render`, { method: "POST", headers: { "content-type": type }, body: typeof body === "string" ? body : JSON.stringify(body) });

describe("HTTP API", () => {
  let server: Server;
  let base: string;
  const seen: RenderRequest[] = [];
  before(async () => {
    ({ server, base } = await start({
      render: async (req) => {
        seen.push(req);
        if (req.url.hostname === "slow.example") throw new RenderError("timeout", "navigation timed out");
        return page("<html><body>ok</body></html>");
      },
    }));
  });
  after(() => server.close());

  it("renders and reports the timings", async () => {
    const res = await post(base, { url: "https://example.com/jobs", waitFor: { selector: "body" } });
    assert.equal(res.status, 200);
    const body = await res.json();
    assert.equal(body.html, "<html><body>ok</body></html>");
    assert.equal(body.status, 200);
    assert.equal(typeof body.timings.queueMs, "number");
    assert.equal(typeof body.timings.totalMs, "number");
    assert.equal(seen.at(-1)?.waitFor.selector, "body");
  });

  it("maps render errors to statuses", async () => {
    const res = await post(base, { url: "https://slow.example/" });
    assert.equal(res.status, 504);
    assert.deepEqual(await res.json(), { error: "timeout", message: "navigation timed out" });
  });

  const bad: Array<[string, unknown, string | undefined, number, string]> = [
    ["invalid JSON", "{", undefined, 400, "invalid_request"],
    ["wrong content type", { url: "https://example.com" }, "text/plain", 415, "unsupported_media_type"],
    ["private address", { url: "http://10.0.0.1/" }, undefined, 400, "invalid_request"],
    ["oversized body", { url: "https://example.com/", pad: "x".repeat(20_000) }, undefined, 413, "payload_too_large"],
  ];
  for (const [name, body, type, status, code] of bad) {
    it(`refuses ${name}`, async () => {
      const res = await post(base, body, type);
      assert.equal(res.status, status);
      assert.equal((await res.json()).error, code);
    });
  }

  it("answers 404 and 405", async () => {
    assert.equal((await fetch(`${base}/nope`)).status, 404);
    assert.equal((await fetch(`${base}/render`)).status, 405);
  });

  it("reports health", async () => {
    const res = await fetch(`${base}/healthz`);
    assert.equal(res.status, 200);
    assert.equal((await res.json()).status, "ok");
  });
});

describe("concurrency cap", () => {
  it("renders two at a time, queues two and answers 503 busy beyond", async () => {
    let running = 0;
    let peak = 0;
    const release: Array<() => void> = [];
    const { server, base } = await start({
      limiter: new Limiter({ concurrency: 2, maxQueue: 2, hostDelayMs: 0 }),
      render: async () => {
        running++;
        peak = Math.max(peak, running);
        await new Promise<void>((r) => release.push(r));
        running--;
        return page("<p>done</p>");
      },
    });
    try {
      const first = [1, 2, 3, 4].map((i) => post(base, { url: `https://site${i}.example/` }));
      while (release.length < 2) await new Promise((r) => setTimeout(r, 10));
      const health = await (await fetch(`${base}/healthz`)).json();
      assert.deepEqual([health.active, health.queued], [2, 2]);

      const busy = await post(base, { url: "https://site5.example/" });
      assert.equal(busy.status, 503);
      assert.equal((await busy.json()).error, "busy");

      while (release.length > 0 || running > 0) {
        release.splice(0).forEach((r) => r());
        await new Promise((r) => setTimeout(r, 10));
      }
      const statuses = await Promise.all(first.map(async (p) => (await p).status));
      assert.deepEqual(statuses, [200, 200, 200, 200]);
      assert.equal(peak, 2);
    } finally {
      server.close();
    }
  });
});
