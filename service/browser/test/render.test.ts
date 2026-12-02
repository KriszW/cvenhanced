// Renders local fixture pages in a real Chromium. Runs where the browser is installed: the test
// image (scripts/test-all.sh step browser-test).
import assert from "node:assert/strict";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, describe, it } from "node:test";
import { silentLogger } from "../src/log.ts";
import { RenderError, Renderer } from "../src/renderer.ts";
import { parseRenderRequest } from "../src/validate.ts";

const pages: Record<string, { status: number; body: string }> = {
  "/list": {
    status: 200,
    body: `<!doctype html><html><head><title>Jobs</title></head><body><ul id="jobs"></ul>
<img src="/pixel.png">
<script>
  let n = 0;
  const add = () => { const li = document.createElement("li"); li.className = "job"; li.textContent = "job " + (++n); document.getElementById("jobs").append(li); };
  setTimeout(add, 300);
  window.addEventListener("scroll", add);
  document.body.dataset.ua = navigator.userAgent;
  document.body.dataset.lang = navigator.language;
  document.body.dataset.tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  document.body.dataset.cookie = document.cookie;
  document.cookie = "visited=1";
</script><div style="height:5000px"></div></body></html>`,
  },
  "/gone": { status: 404, body: "<!doctype html><p>not here</p>" },
  "/slow": { status: 200, body: "" },
};

describe("Renderer (real Chromium)", () => {
  let fixture: Server;
  let base: string;
  const requested: string[] = [];
  const renderer = new Renderer({ channel: "chromium", allowPrivate: true, logger: silentLogger });

  before(async () => {
    fixture = createServer((req, res) => {
      requested.push(req.url ?? "");
      if (req.url === "/redirect") {
        res.writeHead(302, { location: "/list" });
        return res.end();
      }
      if (req.url === "/slow") return; // never answers
      const p = pages[req.url ?? ""] ?? { status: 404, body: "" };
      res.writeHead(p.status, { "content-type": "text/html; charset=utf-8" });
      res.end(p.body);
    });
    await new Promise<void>((r) => fixture.listen(0, "127.0.0.1", r));
    base = `http://127.0.0.1:${(fixture.address() as AddressInfo).port}`;
  });
  after(async () => {
    await renderer.close();
    fixture.closeAllConnections();
    fixture.close();
  });

  const req = (body: Record<string, unknown>) => parseRenderRequest(body, true);

  it("waits for a selector, scrolls, follows redirects and blocks images", async () => {
    const r = await renderer.render(
      req({ url: `${base}/redirect`, waitFor: { selector: "li.job" }, scroll: { times: 2, delayMs: 100 }, blockResources: ["image"] }),
    );
    assert.equal(r.status, 200);
    assert.equal(r.finalUrl, `${base}/list`);
    assert.equal(r.selectorFound, true);
    assert.match(r.html, /<li class="job">job 1<\/li>/);
    assert.match(r.html, /job 3/, "scrolling added items");
    assert.ok(!requested.includes("/pixel.png"), "the image was blocked");
    assert.match(r.html, /data-lang="en-US"/);
    assert.match(r.html, /data-tz="Europe\/Budapest"/);
    assert.doesNotMatch(r.html, /data-ua="[^"]*Headless/);
  });

  it("starts every render with a fresh context: no cookie survives", async () => {
    await renderer.render(req({ url: `${base}/list` }));
    const r = await renderer.render(req({ url: `${base}/list` }));
    assert.match(r.html, /data-cookie=""/);
  });

  it("passes the page's HTTP status through", async () => {
    const r = await renderer.render(req({ url: `${base}/gone` }));
    assert.equal(r.status, 404);
  });

  it("reports a selector that never appears without failing", async () => {
    const r = await renderer.render(req({ url: `${base}/gone`, timeoutMs: 1500, waitFor: { selector: "li.job" } }));
    assert.equal(r.selectorFound, false);
  });

  it("times out", async () => {
    await assert.rejects(renderer.render(req({ url: `${base}/slow`, timeoutMs: 1000 })), (err: unknown) => err instanceof RenderError && err.code === "timeout");
  });

  it("starts a new browser when the old one died", async () => {
    const old = await renderer.browser();
    await old.close();
    const r = await renderer.render(req({ url: `${base}/gone` }));
    assert.equal(r.status, 404);
    assert.notEqual(await renderer.browser(), old);
  });

  it("refuses private addresses when they are not allowed", async () => {
    const strict = new Renderer({ channel: "chromium", allowPrivate: false, logger: silentLogger });
    // parseRenderRequest would refuse it already; the renderer checks again before navigating.
    await assert.rejects(
      strict.render(parseRenderRequest({ url: "http://localhost:1/" }, true)),
      (err: unknown) => err instanceof RenderError && err.code === "forbidden_address",
    );
    await strict.close();
  });
});
