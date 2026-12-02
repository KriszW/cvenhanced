// The container's health check (the image has no curl): exits 0 when GET /healthz answers 200.
export {};

const port = process.env.BROWSER_PORT || "3000";
try {
  const res = await fetch(`http://127.0.0.1:${port}/healthz`, { signal: AbortSignal.timeout(4000) });
  process.exit(res.ok ? 0 : 1);
} catch {
  process.exit(1);
}
