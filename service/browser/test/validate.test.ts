import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { isForbiddenAddress, isForbiddenHost, limits, parseRenderRequest, ValidationError } from "../src/validate.ts";

describe("parseRenderRequest", () => {
  it("fills the defaults", () => {
    const r = parseRenderRequest({ url: "https://example.com/jobs?q=go" }, false);
    assert.equal(r.url.toString(), "https://example.com/jobs?q=go");
    assert.equal(r.timeoutMs, limits.defaultTimeoutMs);
    assert.deepEqual(r.waitFor, { networkIdle: false });
    assert.deepEqual(r.scroll, { times: 0, delayMs: limits.defaultScrollDelayMs });
    assert.deepEqual(r.blockResources, []);
  });

  it("accepts every option", () => {
    const r = parseRenderRequest(
      {
        url: "http://example.com/",
        timeoutMs: 45000,
        waitFor: { selector: "ul.jobs > li", networkIdle: true },
        scroll: { times: 3, delayMs: 800 },
        blockResources: ["image", "font", "image"],
      },
      false,
    );
    assert.equal(r.timeoutMs, 45000);
    assert.deepEqual(r.waitFor, { selector: "ul.jobs > li", networkIdle: true });
    assert.deepEqual(r.scroll, { times: 3, delayMs: 800 });
    assert.deepEqual(r.blockResources, ["image", "font"]);
  });

  const rejected: Array<[string, unknown]> = [
    ["not an object", ["https://example.com"]],
    ["no url", {}],
    ["unknown field", { url: "https://example.com", cookies: "a=b" }],
    ["relative url", { url: "/jobs" }],
    ["file scheme", { url: "file:///etc/passwd" }],
    ["data scheme", { url: "data:text/html,<p>x</p>" }],
    ["javascript scheme", { url: "javascript:alert(1)" }],
    ["credentials", { url: "https://user:pw@example.com/" }],
    ["too long", { url: "https://example.com/" + "a".repeat(limits.maxUrlLength) }],
    ["localhost", { url: "http://localhost:8080/" }],
    ["loopback", { url: "http://127.0.0.1/" }],
    ["private", { url: "http://192.168.1.10/" }],
    ["metadata", { url: "http://169.254.169.254/latest/meta-data" }],
    ["ipv6 loopback", { url: "http://[::1]/" }],
    ["ipv4-mapped ipv6", { url: "http://[::ffff:10.0.0.1]/" }],
    ["compose service name", { url: "http://backend:8080/metrics" }],
    ["timeout too small", { url: "https://example.com", timeoutMs: 10 }],
    ["timeout too large", { url: "https://example.com", timeoutMs: 600000 }],
    ["timeout not integer", { url: "https://example.com", timeoutMs: 1500.5 }],
    ["empty selector", { url: "https://example.com", waitFor: { selector: " " } }],
    ["selector too long", { url: "https://example.com", waitFor: { selector: "a".repeat(limits.maxSelectorLength + 1) } }],
    ["networkIdle not boolean", { url: "https://example.com", waitFor: { networkIdle: "yes" } }],
    ["unknown waitFor field", { url: "https://example.com", waitFor: { script: "1" } }],
    ["too many scrolls", { url: "https://example.com", scroll: { times: 1000 } }],
    ["scroll delay too long", { url: "https://example.com", scroll: { times: 1, delayMs: 60000 } }],
    ["unknown resource type", { url: "https://example.com", blockResources: ["script"] }],
    ["blockResources not array", { url: "https://example.com", blockResources: "image" }],
  ];
  for (const [name, body] of rejected) {
    it(`rejects ${name}`, () => {
      assert.throws(() => parseRenderRequest(body, false), ValidationError);
    });
  }

  it("admits local addresses only when allowed", () => {
    assert.equal(parseRenderRequest({ url: "http://127.0.0.1:4000/x" }, true).url.port, "4000");
  });
});

describe("address checks", () => {
  const cases: Array<[string, boolean]> = [
    ["8.8.8.8", false],
    ["13.107.42.14", false],
    ["2606:4700::6810:84e5", false],
    ["10.1.2.3", true],
    ["172.20.0.5", true],
    ["100.64.0.1", true],
    ["0.0.0.0", true],
    ["::", true],
    ["fd00::1", true],
    ["fe80::1", true],
    ["::ffff:127.0.0.1", true],
    ["::ffff:7f00:1", true],
  ];
  for (const [addr, want] of cases) {
    it(`${addr} forbidden=${want}`, () => assert.equal(isForbiddenAddress(addr), want));
  }

  it("refuses local names without resolving them", () => {
    for (const h of ["localhost", "a.localhost", "browser", "metadata.google.internal", "printer.local", "LOCALHOST."]) {
      assert.equal(isForbiddenHost(h), true, h);
    }
    assert.equal(isForbiddenHost("www.example.com"), false);
  });
});
