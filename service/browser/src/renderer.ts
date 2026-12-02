// The renderer: one shared Chromium process (relaunched when it dies) and a fresh browser context
// per render, so no cookie, storage or cache survives from one render to the next.
import { lookup } from "node:dns/promises";
import { chromium, errors as pwErrors, type Browser, type Route } from "playwright-core";
import type { Logger } from "./log.ts";
import { isForbiddenAddress, isForbiddenHost, limits, type RenderRequest } from "./validate.ts";

export type RenderResult = {
  status: number;
  finalUrl: string;
  html: string;
  // Present when the request named a selector: whether it appeared before the deadline.
  selectorFound?: boolean;
  timings: { navigationMs: number; renderMs: number };
};

// RenderError carries a stable code the HTTP layer maps to a status.
export class RenderError extends Error {
  override name = "RenderError";
  readonly code: "timeout" | "navigation_failed" | "forbidden_address" | "page_too_large" | "browser_unavailable";
  constructor(code: RenderError["code"], message: string) {
    super(message);
    this.code = code;
  }
}

export type BrowserOptions = {
  // "chromium" runs the full browser in its new headless mode; "" the headless shell.
  channel: string;
  allowPrivate: boolean;
  logger: Logger;
};

export class Renderer {
  readonly #opts: BrowserOptions;
  #browser: Browser | null = null;
  #launching: Promise<Browser> | null = null;
  #userAgent = "";

  constructor(opts: BrowserOptions) {
    this.#opts = opts;
  }

  get connected(): boolean {
    return this.#browser?.isConnected() ?? false;
  }

  // browser returns the shared process, launching it when there is none or it died.
  async browser(): Promise<Browser> {
    if (this.#browser?.isConnected()) return this.#browser;
    if (!this.#launching) {
      this.#launching = this.#launch().finally(() => {
        this.#launching = null;
      });
    }
    return this.#launching;
  }

  async #launch(): Promise<Browser> {
    const started = Date.now();
    const browser = await chromium.launch({
      headless: true,
      ...(this.#opts.channel ? { channel: this.#opts.channel } : {}),
      args: ["--disable-blink-features=AutomationControlled"],
    });
    browser.on("disconnected", () => {
      if (this.#browser === browser) this.#browser = null;
      this.#opts.logger.warn("browser disconnected; the next render starts a new one");
    });
    this.#browser = browser;
    // A desktop Chrome user agent of the same version, without the "Headless" marker.
    const major = browser.version().split(".")[0] ?? "0";
    this.#userAgent = `Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`;
    this.#opts.logger.info("browser started", { version: browser.version(), durationMs: Date.now() - started });
    return browser;
  }

  async close(): Promise<void> {
    const b = this.#browser;
    this.#browser = null;
    await b?.close().catch(() => undefined);
  }

  async render(req: RenderRequest, signal?: AbortSignal): Promise<RenderResult> {
    const started = Date.now();
    const deadline = started + req.timeoutMs;
    const remaining = () => Math.max(1, deadline - Date.now());

    if (!this.#opts.allowPrivate) await assertPublicHost(req.url.hostname);

    let browser: Browser;
    try {
      browser = await this.browser();
    } catch (err) {
      throw new RenderError("browser_unavailable", `browser did not start: ${firstLine(err)}`);
    }
    const context = await browser.newContext({
      userAgent: this.#userAgent,
      locale: "en-US",
      timezoneId: "Europe/Budapest",
      viewport: { width: 1366, height: 900 },
      extraHTTPHeaders: { "Accept-Language": "en-US,en;q=0.9" },
      serviceWorkers: "block",
      acceptDownloads: false,
    });
    const abort = () => void context.close().catch(() => undefined);
    signal?.addEventListener("abort", abort, { once: true });
    try {
      await context.route("**/*", (route) => this.#guard(route, req));
      const page = await context.newPage();
      const navStarted = Date.now();
      let response;
      try {
        response = await page.goto(req.url.toString(), { waitUntil: "domcontentloaded", timeout: remaining() });
      } catch (err) {
        if (err instanceof pwErrors.TimeoutError) throw new RenderError("timeout", "navigation timed out");
        throw new RenderError("navigation_failed", firstLine(err));
      }
      const navigationMs = Date.now() - navStarted;

      if (req.waitFor.networkIdle) {
        await page.waitForLoadState("networkidle", { timeout: remaining() }).catch(() => undefined);
      }
      let selectorFound: boolean | undefined;
      if (req.waitFor.selector) {
        selectorFound = await page
          .waitForSelector(req.waitFor.selector, { state: "attached", timeout: remaining() })
          .then(() => true)
          .catch((err: unknown) => {
            if (err instanceof pwErrors.TimeoutError) return false;
            throw new RenderError("navigation_failed", `waitFor.selector: ${firstLine(err)}`);
          });
      }
      for (let i = 0; i < req.scroll.times && Date.now() + req.scroll.delayMs < deadline; i++) {
        await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
        await page.waitForTimeout(req.scroll.delayMs);
      }

      const html = await page.content();
      if (Buffer.byteLength(html, "utf8") > limits.maxHtmlBytes) {
        throw new RenderError("page_too_large", `page is larger than ${limits.maxHtmlBytes} bytes`);
      }
      return {
        status: response?.status() ?? 0,
        finalUrl: page.url(),
        html,
        ...(selectorFound === undefined ? {} : { selectorFound }),
        timings: { navigationMs, renderMs: Date.now() - started },
      };
    } catch (err) {
      if (err instanceof RenderError) throw err;
      if (err instanceof pwErrors.TimeoutError) throw new RenderError("timeout", "render timed out");
      throw new RenderError("navigation_failed", firstLine(err));
    } finally {
      signal?.removeEventListener("abort", abort);
      await context.close().catch(() => undefined);
    }
  }

  // #guard runs for every request the page makes: blocked resource types are dropped, and
  // nothing may reach a local or private address (unless allowPrivate, for tests).
  async #guard(route: Route, req: RenderRequest): Promise<void> {
    const request = route.request();
    if ((req.blockResources as string[]).includes(request.resourceType())) return route.abort("blockedbyclient");
    if (!this.#opts.allowPrivate) {
      let host = "";
      try {
        host = new URL(request.url()).hostname;
      } catch {
        return route.abort("blockedbyclient");
      }
      if (isForbiddenHost(host)) return route.abort("blockedbyclient");
      // Redirects and frames reach new hosts: resolve them before letting the document load.
      if (request.isNavigationRequest()) {
        try {
          await assertPublicHost(host);
        } catch {
          return route.abort("blockedbyclient");
        }
      }
    }
    return route.continue();
  }
}

// assertPublicHost resolves a name and refuses it when any address is local or private.
async function assertPublicHost(hostname: string): Promise<void> {
  if (isForbiddenHost(hostname)) throw new RenderError("forbidden_address", "url points to a local or private address");
  let addresses: { address: string }[];
  try {
    addresses = await lookup(hostname.replace(/^\[|\]$/g, ""), { all: true });
  } catch {
    throw new RenderError("navigation_failed", "host name did not resolve");
  }
  if (addresses.some((a) => isForbiddenAddress(a.address))) {
    throw new RenderError("forbidden_address", "url resolves to a local or private address");
  }
}

// firstLine keeps a Playwright error short: its first line names the cause (net::ERR_...),
// the rest is a call log.
function firstLine(err: unknown): string {
  const msg = err instanceof Error ? err.message : String(err);
  return (msg.split("\n")[0] ?? "").slice(0, 300);
}
