// Validation of POST /render bodies and of the addresses a render may reach. Everything a caller
// sends is checked here; the renderer trusts the result.
import { BlockList, isIP } from "node:net";

export const resourceTypes = ["image", "font", "media", "stylesheet"] as const;
export type ResourceType = (typeof resourceTypes)[number];

export type RenderRequest = {
  url: URL;
  timeoutMs: number;
  waitFor: { selector?: string; networkIdle: boolean };
  scroll: { times: number; delayMs: number };
  blockResources: ResourceType[];
};

export const limits = {
  maxBodyBytes: 16 * 1024,
  maxUrlLength: 2048,
  maxSelectorLength: 500,
  defaultTimeoutMs: 30_000,
  minTimeoutMs: 1_000,
  maxTimeoutMs: 60_000,
  maxScrollTimes: 20,
  defaultScrollDelayMs: 500,
  maxScrollDelayMs: 5_000,
  maxHtmlBytes: 8 * 1024 * 1024,
} as const;

export class ValidationError extends Error {
  override name = "ValidationError";
}

const fail = (msg: string): never => {
  throw new ValidationError(msg);
};

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function onlyKeys(o: Record<string, unknown>, allowed: string[], where: string) {
  for (const k of Object.keys(o)) {
    if (!allowed.includes(k)) fail(`${where}: unknown field ${JSON.stringify(k).slice(0, 60)}`);
  }
}

function int(v: unknown, name: string, min: number, max: number, dflt: number): number {
  if (v === undefined) return dflt;
  if (typeof v !== "number" || !Number.isInteger(v) || v < min || v > max) fail(`${name} must be an integer from ${min} to ${max}`);
  return v as number;
}

// parseRenderRequest checks a decoded JSON body. allowPrivate admits loopback and private
// addresses (the service's own tests only).
export function parseRenderRequest(body: unknown, allowPrivate: boolean): RenderRequest {
  if (!isObject(body)) return fail("body must be a JSON object");
  onlyKeys(body, ["url", "waitFor", "timeoutMs", "scroll", "blockResources"], "body");

  if (typeof body.url !== "string" || body.url === "") return fail("url is required");
  if (body.url.length > limits.maxUrlLength) fail(`url is longer than ${limits.maxUrlLength} characters`);
  let url: URL;
  try {
    url = new URL(body.url);
  } catch {
    return fail("url is not a valid absolute URL");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") fail("url must be http or https");
  if (url.username !== "" || url.password !== "") fail("url must not carry credentials");
  if (!allowPrivate && isForbiddenHost(url.hostname)) fail("url must not point to a local or private address");

  const timeoutMs = int(body.timeoutMs, "timeoutMs", limits.minTimeoutMs, limits.maxTimeoutMs, limits.defaultTimeoutMs);

  const waitFor: RenderRequest["waitFor"] = { networkIdle: false };
  if (body.waitFor !== undefined) {
    if (!isObject(body.waitFor)) return fail("waitFor must be an object");
    onlyKeys(body.waitFor, ["selector", "networkIdle"], "waitFor");
    const { selector, networkIdle } = body.waitFor;
    if (selector !== undefined) {
      if (typeof selector !== "string" || selector.trim() === "" || selector.length > limits.maxSelectorLength) {
        fail(`waitFor.selector must be a non-empty string of at most ${limits.maxSelectorLength} characters`);
      }
      waitFor.selector = selector as string;
    }
    if (networkIdle !== undefined) {
      if (typeof networkIdle !== "boolean") fail("waitFor.networkIdle must be a boolean");
      waitFor.networkIdle = networkIdle as boolean;
    }
  }

  const scroll: RenderRequest["scroll"] = { times: 0, delayMs: limits.defaultScrollDelayMs };
  if (body.scroll !== undefined) {
    if (!isObject(body.scroll)) return fail("scroll must be an object");
    onlyKeys(body.scroll, ["times", "delayMs"], "scroll");
    scroll.times = int(body.scroll.times, "scroll.times", 0, limits.maxScrollTimes, 0);
    scroll.delayMs = int(body.scroll.delayMs, "scroll.delayMs", 0, limits.maxScrollDelayMs, limits.defaultScrollDelayMs);
  }

  const blockResources: ResourceType[] = [];
  if (body.blockResources !== undefined) {
    if (!Array.isArray(body.blockResources)) return fail("blockResources must be an array");
    for (const r of body.blockResources) {
      if (!resourceTypes.includes(r)) fail(`blockResources accepts only ${resourceTypes.join(", ")}`);
      if (!blockResources.includes(r)) blockResources.push(r);
    }
  }

  return { url, timeoutMs, waitFor, scroll, blockResources };
}

// Addresses a render must never reach: loopback, private, link-local (cloud metadata), carrier-grade
// NAT, multicast, reserved, and the unspecified address.
const forbidden = new BlockList();
for (const [net, prefix] of [
  ["0.0.0.0", 8],
  ["10.0.0.0", 8],
  ["100.64.0.0", 10],
  ["127.0.0.0", 8],
  ["169.254.0.0", 16],
  ["172.16.0.0", 12],
  ["192.0.0.0", 24],
  ["192.168.0.0", 16],
  ["198.18.0.0", 15],
  ["224.0.0.0", 4],
  ["240.0.0.0", 4],
] as const) {
  forbidden.addSubnet(net, prefix, "ipv4");
}
for (const [net, prefix] of [
  ["::", 128],
  ["::1", 128],
  ["fc00::", 7],
  ["fe80::", 10],
  ["ff00::", 8],
  ["64:ff9b::", 96],
] as const) {
  forbidden.addSubnet(net, prefix, "ipv6");
}

// isForbiddenAddress is true for an IP literal in a forbidden range (IPv4-mapped IPv6 included).
export function isForbiddenAddress(address: string): boolean {
  const a = address.replace(/^\[|\]$/g, "");
  const family = isIP(a);
  if (family === 4) return forbidden.check(a, "ipv4");
  if (family === 6) {
    const mapped = /^::ffff:(\d+\.\d+\.\d+\.\d+)$/i.exec(a);
    if (mapped?.[1]) return forbidden.check(mapped[1], "ipv4");
    const hexMapped = /^::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})$/i.exec(a);
    if (hexMapped?.[1] && hexMapped[2]) {
      const hi = parseInt(hexMapped[1], 16);
      const lo = parseInt(hexMapped[2], 16);
      return forbidden.check(`${hi >> 8}.${hi & 255}.${lo >> 8}.${lo & 255}`, "ipv4");
    }
    return forbidden.check(a, "ipv6");
  }
  return false;
}

// isForbiddenHost checks a URL's host name without resolving it: local names and forbidden IP
// literals. Names are resolved and checked again right before the navigation (renderer).
export function isForbiddenHost(hostname: string): boolean {
  const h = hostname.toLowerCase().replace(/\.$/, "");
  if (h === "" || h === "localhost" || h.endsWith(".localhost") || h.endsWith(".internal") || h.endsWith(".local")) return true;
  if (!h.includes(".") && isIP(h.replace(/^\[|\]$/g, "")) === 0) return true; // single-label names: compose service names
  return isForbiddenAddress(h);
}
