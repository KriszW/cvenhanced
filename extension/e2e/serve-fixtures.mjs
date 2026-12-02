// Serves the synthetic test pages (test/fixtures/pages) for the browser tests on
// http://localhost:8484 (E2E_FIXTURE_PORT), and the same pages on a second origin,
// http://localhost:8486 (E2E_FRAME_PORT), for forms inside a frame from another site. Static files
// only; nothing leaves this folder.
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { extname, join, normalize, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(fileURLToPath(new URL('../test/fixtures/pages', import.meta.url)));
const ports = [Number(process.env.E2E_FIXTURE_PORT ?? '8484'), Number(process.env.E2E_FRAME_PORT ?? '8486')];
/** @type {Record<string, string>} */
const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8' };

function handler(/** @type {import('node:http').IncomingMessage} */ request, /** @type {import('node:http').ServerResponse} */ response) {
  void (async () => {
    const path = decodeURIComponent(new URL(request.url ?? '/', 'http://localhost').pathname);
    if (path === '/healthz') {
      response.writeHead(200, { 'Content-Type': 'text/plain' }).end('ok');
      return;
    }
    const file = normalize(join(root, path.endsWith('/') ? `${path}index.html` : path));
    if (!file.startsWith(root + sep)) {
      response.writeHead(403).end();
      return;
    }
    try {
      const body = await readFile(file);
      response.writeHead(200, { 'Content-Type': TYPES[extname(file)] ?? 'application/octet-stream', 'Cache-Control': 'no-store' }).end(body);
    } catch {
      response.writeHead(404, { 'Content-Type': 'text/plain' }).end('not found');
    }
  })();
}

for (const port of ports) {
  createServer(handler).listen(port, () => {
    console.log(`Fixtures on http://localhost:${String(port)}/`);
  });
}
