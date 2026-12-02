import type { IncomingHttpHeaders } from 'node:http';
import type { ProxyOptions } from 'vite';

export const defaultApiTarget = 'http://localhost:8480';

/**
 * True when the request comes from a page the dev server itself served: its Origin is the dev
 * server's own address. A foreign Origin (another site in the same browser) is not.
 */
export function isOwnOrigin(headers: IncomingHttpHeaders): boolean {
  const origin = headers.origin;
  const host = headers.host;
  if (!origin || !host) return false;
  const own = origin.toLowerCase();
  const h = host.toLowerCase();
  return own === `http://${h}` || own === `https://${h}`;
}

/**
 * Forwards /api to the backend (or the local stack's proxy). The backend lets state-changing
 * requests through only from its own origins, and the dev server is a different origin, so the
 * Origin header of the dev server's own pages is dropped: the backend then treats the request
 * like one without an Origin (a same-origin GET or a local script). A foreign Origin is passed on
 * unchanged, so the backend still refuses it. Vite's host check keeps other host names out.
 */
export function apiProxy(target: string): ProxyOptions {
  return {
    target,
    changeOrigin: true,
    configure(proxy) {
      proxy.on('proxyReq', (proxyReq, req) => {
        if (isOwnOrigin(req.headers)) proxyReq.removeHeader('origin');
      });
    },
  };
}
