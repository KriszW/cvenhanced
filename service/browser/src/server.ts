// The internal HTTP API: POST /render and GET /healthz. Errors leave as {"error": code, "message"}.
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import { AbortedError, BusyError, type Limiter } from "./limiter.ts";
import type { Logger } from "./log.ts";
import { RenderError, type RenderResult } from "./renderer.ts";
import { limits, parseRenderRequest, ValidationError, type RenderRequest } from "./validate.ts";

export type ServerDeps = {
  limiter: Limiter;
  render: (req: RenderRequest, signal: AbortSignal) => Promise<RenderResult>;
  healthy: () => Promise<boolean>;
  allowPrivate: boolean;
  logger: Logger;
};

const statusOf: Record<string, number> = {
  invalid_request: 400,
  forbidden_address: 400,
  not_found: 404,
  method_not_allowed: 405,
  payload_too_large: 413,
  unsupported_media_type: 415,
  busy: 503,
  browser_unavailable: 503,
  navigation_failed: 502,
  page_too_large: 502,
  timeout: 504,
  internal: 500,
};

class HTTPError extends Error {
  readonly code: string;
  constructor(code: string, message: string) {
    super(message);
    this.code = code;
  }
}

export function newServer(deps: ServerDeps): Server {
  return createServer((req, res) => {
    handle(deps, req, res).catch((err: unknown) => {
      deps.logger.error("unhandled", { error: err instanceof Error ? err.name : "unknown" });
      if (!res.headersSent) send(res, 500, { error: "internal", message: "internal error" });
    });
  });
}

async function handle(deps: ServerDeps, req: IncomingMessage, res: ServerResponse): Promise<void> {
  const path = (req.url ?? "/").split("?")[0];
  if (path === "/healthz") {
    if (req.method !== "GET" && req.method !== "HEAD") return sendError(res, "method_not_allowed", "use GET");
    const ok = await deps.healthy().catch(() => false);
    return send(res, ok ? 200 : 503, { status: ok ? "ok" : "unavailable", active: deps.limiter.active, queued: deps.limiter.queued });
  }
  if (path !== "/render") return sendError(res, "not_found", "no such endpoint");
  if (req.method !== "POST") return sendError(res, "method_not_allowed", "use POST");

  const started = Date.now();
  let host = "";
  let request: RenderRequest;
  try {
    if (!(req.headers["content-type"] ?? "").toLowerCase().startsWith("application/json")) {
      throw new HTTPError("unsupported_media_type", "content type must be application/json");
    }
    request = parseRenderRequest(await readJSON(req), deps.allowPrivate);
  } catch (err) {
    if (err instanceof HTTPError) return sendError(res, err.code, err.message);
    if (err instanceof ValidationError) return sendError(res, "invalid_request", err.message);
    throw err;
  }
  host = request.url.hostname;

  // The caller hanging up (its own timeout) ends the render; the request body is read by now.
  const abort = new AbortController();
  res.on("close", () => {
    if (!res.writableFinished) abort.abort();
  });

  let queueMs = 0;
  try {
    const result = await deps.limiter.run(
      host,
      () => {
        queueMs = Date.now() - started;
        return deps.render(request, abort.signal);
      },
      abort.signal,
    );
    const totalMs = Date.now() - started;
    deps.logger.info("render", { host, status: result.status, result: "ok", durationMs: totalMs, queueMs });
    send(res, 200, { ...result, timings: { queueMs, ...result.timings, totalMs } });
  } catch (err) {
    const code =
      err instanceof RenderError ? err.code : err instanceof BusyError ? "busy" : err instanceof AbortedError ? "aborted" : "internal";
    const durationMs = Date.now() - started;
    if (code === "aborted") {
      deps.logger.info("render", { host, result: code, durationMs, queueMs });
      return;
    }
    deps.logger[code === "internal" ? "error" : "info"]("render", { host, result: code, durationMs, queueMs });
    const message = err instanceof Error && code !== "internal" ? err.message : "internal error";
    sendError(res, code, message);
  }
}

function readJSON(req: IncomingMessage): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    let size = 0;
    let done = false;
    req.on("data", (chunk: Buffer) => {
      if (done) return;
      size += chunk.length;
      if (size > limits.maxBodyBytes) {
        done = true;
        reject(new HTTPError("payload_too_large", `body is larger than ${limits.maxBodyBytes} bytes`));
        req.resume();
        return;
      }
      chunks.push(chunk);
    });
    req.on("end", () => {
      if (done) return;
      done = true;
      try {
        resolve(JSON.parse(Buffer.concat(chunks).toString("utf8")));
      } catch {
        reject(new HTTPError("invalid_request", "body is not valid JSON"));
      }
    });
    req.on("error", (err) => {
      if (!done) {
        done = true;
        reject(err);
      }
    });
  });
}

function sendError(res: ServerResponse, code: string, message: string): void {
  send(res, statusOf[code] ?? 500, { error: code, message });
}

function send(res: ServerResponse, status: number, body: unknown): void {
  const data = JSON.stringify(body);
  res.writeHead(status, {
    "content-type": "application/json; charset=utf-8",
    "content-length": Buffer.byteLength(data),
    "cache-control": "no-store",
  });
  res.end(data);
}
