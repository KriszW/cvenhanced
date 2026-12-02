// The browser fetcher sidecar (D-25): configuration from the environment, the server, shutdown.
import { Limiter } from "./limiter.ts";
import { jsonLogger } from "./log.ts";
import { Renderer } from "./renderer.ts";
import { newServer } from "./server.ts";

function intEnv(name: string, dflt: number, min: number, max: number): number {
  const raw = process.env[name];
  if (raw === undefined || raw === "") return dflt;
  const v = Number(raw);
  if (!Number.isInteger(v) || v < min || v > max) throw new Error(`${name} must be an integer from ${min} to ${max}`);
  return v;
}

const logger = jsonLogger("cvenhanced-browser");
const config = {
  port: intEnv("BROWSER_PORT", 3000, 1, 65535),
  concurrency: intEnv("BROWSER_CONCURRENCY", 2, 1, 8),
  maxQueue: intEnv("BROWSER_MAX_QUEUE", 16, 0, 256),
  hostDelayMs: intEnv("BROWSER_HOST_DELAY_MS", 3000, 0, 600_000),
  channel: process.env.BROWSER_CHANNEL ?? "chromium",
  // Only for the service's own tests: lets a render reach loopback and private addresses.
  allowPrivate: process.env.BROWSER_ALLOW_PRIVATE === "true",
};

const renderer = new Renderer({ channel: config.channel, allowPrivate: config.allowPrivate, logger });
const limiter = new Limiter({ concurrency: config.concurrency, maxQueue: config.maxQueue, hostDelayMs: config.hostDelayMs });
const server = newServer({
  limiter,
  render: (req, signal) => renderer.render(req, signal),
  healthy: async () => renderer.connected || (await renderer.browser().then(() => true)),
  allowPrivate: config.allowPrivate,
  logger,
});

// Start the browser right away so the health check reports a working one; a failure is retried by
// the next render or health check.
renderer.browser().catch((err: unknown) => logger.error("browser did not start", { error: err instanceof Error ? err.message.split("\n")[0] : "unknown" }));

server.listen(config.port, () => {
  const { port, ...rest } = config;
  logger.info("listening", { port, ...rest });
});

let stopping = false;
async function shutdown(signal: string) {
  if (stopping) return;
  stopping = true;
  logger.info("shutting down", { signal });
  server.close();
  await renderer.close();
  process.exit(0);
}
process.on("SIGTERM", () => void shutdown("SIGTERM"));
process.on("SIGINT", () => void shutdown("SIGINT"));
