# Browser fetcher sidecar (`service/browser`)

A small internal service that renders a URL in headless Chromium and returns the final HTML and
status. Source adapters in the backend call it through one Go client,
`service/backend/internal/platform/browserfetch`; nothing else talks to it.

- **Image**: `node:24.22.3-bookworm-slim` with `playwright-core` 1.65.1 and Chromium only
  (`playwright-core install --no-shell chromium`, ~1.0 GB instead of the 3.7 GB all-browsers
  Playwright image). Only Chromium is launched (the full build in its new headless mode,
  `BROWSER_CHANNEL=chromium`). Runs as the image's non-root user `node`, read-only root file
  system, all capabilities dropped (compose's hardened block).
- **Code**: TypeScript run directly by Node's type stripping (no build step), type-checked with
  `tsc --noEmit` (strict). `src/main.ts` (configuration, start, shutdown), `src/server.ts` (HTTP
  API), `src/validate.ts` (input and address checks), `src/limiter.ts` (concurrency cap, queue,
  per-host delay), `src/renderer.ts` (the browser), `src/log.ts`, `src/healthcheck.ts`.
- **Network**: in the stack it is on the `scrape` network only, shared with the backend; not
  published. Address from the backend: `http://browser:3000` (`BrowserURL` in
  `service/backend/config/config.local.yml`).

## API

`POST /render` with `Content-Type: application/json`:

```json
{
  "url": "https://www.example.com/jobs?q=golang",
  "waitFor": { "selector": "ul.jobs li", "networkIdle": false },
  "timeoutMs": 30000,
  "scroll": { "times": 0, "delayMs": 500 },
  "blockResources": ["image", "font", "media"]
}
```

Only `url` is required. The answer (200):

```json
{
  "status": 200,
  "finalUrl": "https://www.example.com/jobs?q=golang",
  "html": "<!DOCTYPE html>…",
  "selectorFound": true,
  "timings": { "queueMs": 0, "navigationMs": 450, "renderMs": 900, "totalMs": 905 }
}
```

- `status` is the main document's HTTP status as the site sent it (a 403, 429 or 999 page is still
  a 200 answer of the sidecar: the Go client classifies it). `selectorFound` is present when a
  selector was asked for; a selector that never appears is not an error (block pages lack it).
- Steps: navigate until `domcontentloaded`, then optionally wait for network idle, then for the
  selector, then scroll to the bottom `times` times, `delayMs` apart, then serialise the DOM. All
  within `timeoutMs`.
- Errors: `{"error": code, "message": text}` with `400 invalid_request` (also a local or private
  address), `413 payload_too_large`, `415 unsupported_media_type`, `502 navigation_failed` (DNS,
  TLS, connection), `502 page_too_large`, `503 busy` (queue full), `503 browser_unavailable`,
  `504 timeout`.

`GET /healthz`: `200 {"status":"ok","active":n,"queued":n}` when the browser runs (it is started
again when it died), else 503. The container's health check runs `node src/healthcheck.ts`.

## Limits and behaviour

| What | Value |
|---|---|
| Body | 16 KiB; unknown fields are refused |
| `url` | http or https, at most 2048 characters, no credentials; never loopback, private, link-local (metadata), CGNAT, multicast or reserved addresses, `localhost`, `*.local`, `*.internal` or single-label names (compose services). Names are resolved and checked before the navigation, and every sub-request and redirect is checked again. |
| `timeoutMs` | 1000 to 60000, default 30000 |
| `waitFor.selector` | at most 500 characters |
| `scroll` | `times` 0 to 20, `delayMs` 0 to 5000 (default 500) |
| `blockResources` | `image`, `font`, `media`, `stylesheet` |
| Page size | 8 MiB of HTML, else `page_too_large` |
| Concurrency | `BROWSER_CONCURRENCY` pages at once (default 2), `BROWSER_MAX_QUEUE` waiting (default 16), then `503 busy` |
| Per-host delay | `BROWSER_HOST_DELAY_MS` between two render starts on one host (default 3000) |

- **One shared Chromium process**, started at boot and relaunched by the next render or health
  check when it died. **A fresh browser context per render**: no stored profile, no cookie,
  storage, cache or service worker survives a render.
- Context: a desktop Chrome user agent of the running version without the `Headless` marker
  (`Mozilla/5.0 (X11; Linux x86_64) … Chrome/<major>.0.0.0 Safari/537.36`), locale `en-US`
  (`Accept-Language: en-US,en;q=0.9`), time zone `Europe/Budapest`, viewport 1366×900, downloads
  off.
- **Logs**: JSON lines on stdout with the target host, status, result, duration and queue time;
  never the URL's path or query, never page content.
- Chromium runs without its own sandbox (Playwright's default in containers); the container's
  hardening (non-root, read-only, no capabilities, no new privileges, memory limit) bounds it.

Environment: `BROWSER_PORT` (3000), `BROWSER_CONCURRENCY`, `BROWSER_MAX_QUEUE`,
`BROWSER_HOST_DELAY_MS`, `BROWSER_CHANNEL` (`chromium`; empty for the headless shell),
`BROWSER_ALLOW_PRIVATE` (`true` only in the service's own tests).

## From Go

```go
// A module's constructor receives the interface from the composition root.
func newAdapter(fetch browserfetch.Fetcher) *adapter { return &adapter{fetch: fetch} }

page, err := a.fetch.Render(ctx, browserfetch.Request{
    URL:             "https://www.example.com/jobs?q=golang",
    WaitForSelector: "ul.jobs li",
    Timeout:         30 * time.Second,
    BlockResources:  []browserfetch.Resource{browserfetch.ResourceImage, browserfetch.ResourceFont},
})
switch {
case errors.Is(err, browserfetch.ErrBlocked):     // 403/429/999, sign-in wall, captcha or block page: record the run as blocked, back off (D-08)
case errors.Is(err, browserfetch.ErrUnavailable): // sidecar down, not configured or busy: try at the next run
case errors.Is(err, browserfetch.ErrTimeout), errors.Is(err, browserfetch.ErrFailed), errors.Is(err, browserfetch.ErrInvalid):
case err == nil: // parse page.HTML
}
```

- Every error is a `*browserfetch.Error` (kind, host, page status, reason); `ErrBlocked` comes with
  the page and a `Code`: `http_403`, `http_429`, `http_999` for a refusing status, otherwise what
  the page showed, whatever its status: `login_wall`, `challenge`, `captcha`, `block_page`. The
  polite client stores that code with the run. `browserfetch.Block(page)` (code and reason) and
  `BlockReason(page)` are exported for pages fetched otherwise.
- Spans `browserfetch.render` (target host only), metrics `cvenhanced_browser_renders_total{host,result}`
  and `cvenhanced_browser_render_duration_seconds{host,result}`; `result` is `ok`, `blocked`,
  `timeout`, `unavailable`, `invalid` or `failed`.
- The call may wait `Timeout` plus 90 s (queue and host delay); the caller's context bounds it.
- Tests: `browserfetchtest.New().Page(url, page).File(t, url, "testdata/x.html").Error(url, err)`
  is a fake `Fetcher`; it applies `Block` like the real client.
- Adapters still follow D-24 and D-08 themselves: robots.txt, their own pacing and page caps, and
  backoff on `ErrBlocked`. The sidecar's per-host delay is a floor, not the pacing.

## Tests

```sh
# Build the test image (with Chromium) and run typecheck + tests from the repository root:
docker build --target test -t cvenhanced-browser:test service/browser
docker run --rm --init --ipc=host cvenhanced-browser:test
```

What runs: `tsc --noEmit`, then `node --test` for input validation and the address checks, the
limiter (cap, queue, per-host delay), the HTTP API with a fake renderer (status mapping, limits,
the concurrency cap: 2 rendering, 2 queued, the fifth answered `503 busy`), and real Chromium
renders of local fixture pages (selector wait, scroll, redirect, image blocking, locale and time
zone, no cookie between renders, status pass-through, timeout, relaunch after the browser died,
private addresses refused). The Go client's tests run in `go-test`.

Live checks against the real job boards are opt-in and never in the default suite:

```sh
service/browser/scripts/live-check.sh [--port 8589]
```

It builds the sidecar, runs it on `127.0.0.1` for the length of the check, renders each page
once through the Go client (`go test -tags live`, `internal/platform/browserfetch/live_test.go`),
a few seconds apart, and keeps the HTML in `test-results/browser-live/` (gitignored).

## Findings for the adapters (live, 2026-11-28)

Each page was fetched once, without signing in, a few seconds to a minute apart; plain HTTP was
measured with curl and a desktop user agent.

### LinkedIn (D-08, A-10)

| Page | Plain HTTP | Through the sidecar |
|---|---|---|
| Guest API `/jobs-guest/jobs/api/seeMoreJobPostings/search?keywords=golang&location=Hungary&f_TPR=r259200&start=0` | 200, 30 KB, 0.41 s, 10 cards | 200, 0.62 s, the same 10 cards |
| Guest search page `/jobs/search?keywords=golang&location=Hungary&f_TPR=r259200` | not measured | 200, 1.1 s, 293 KB, 60 cards (title "Golang Jobs in Hungary (262 Open Roles)") |
| Job page `/jobs/view/<id>` (also with the slug, after a 60 s pause) | 200, 240 KB, full job | **blocked**: HTTP 429, then on `https://www.linkedin.com/` with title "LinkedIn: Log In or Sign Up" (sign-in wall), twice |
| Guest job API `/jobs-guest/jobs/api/jobPosting/<id>` | 200, 32 KB | 200, 0.65 s, full job |

- **Use the guest API for both lists and jobs.** The guest search page renders the same cards as the
  API (60 at once instead of 10 per `start` step); the full job page refuses the browser, the guest
  job API does not.
- **Cards** (API and search page, `li > div.base-card`; the API answers a bare list of `<li>`
  fragments): job id `data-entity-urn="urn:li:jobPosting:<id>"`;
  link `a.base-card__full-link[href]` (`https://hu.linkedin.com/jobs/view/<slug>-<id>?…`); title
  `h3.base-search-card__title`; company `h4.base-search-card__subtitle a` (company page link);
  location `span.job-search-card__location` ("Budapest, Budapest, Hungary"); posting date
  `time.job-search-card__listdate[datetime]` (a date, `YYYY-MM-DD`; `…__listdate--new` for the
  newest), text "1 day ago". No salary element on these cards.
- **Job** (guest job API): title `h2.top-card-layout__title`; company `a.topcard__org-name-link`;
  location `span.topcard__flavor--bullet`; posting time only relative, `span.posted-time-ago__text`
  ("1 day ago"): take the date from the card; description `div.show-more-less-html__markup` (inside
  `.description__text`); criteria `li.description__job-criteria-item` with
  `h3.description__job-criteria-subheader` (seen: Seniority level, Employment type, Industries) and `span.description__job-criteria-text`; applicants `.num-applicants__caption`. No
  `<time>` and no JSON-LD on it.
- **`f_TPR=r259200` works** (every card dated within the last 3 days; the page labels it "Past
  week"). **`f_WT=1|2|3` does not**: with `f_WT=2` the guest search page and the guest API returned
  the same job ids as without it, and the guest page offers only the date and company filters.
  Remote, hybrid or onsite must come from the job's text.
- Blocks seen: only on the full job page (429 and the sign-in wall). The Go client classifies both
  as `ErrBlocked`. No captcha appeared.

### profession.hu (D-24, D-25)

| Page | Plain HTTP | Through the sidecar |
|---|---|---|
| List `/allasok/1,0,0,golang` | **500**, 39 KB, 0.10 s, "The URL you requested has been blocked" | **200**, 3.8 s (navigation 1.7 s, network idle), 482 KB, the real page: 7 jobs |
| Job `/allas/<slug>-<id>?keyword=…` | not measured | **200**, 4.6 s, 428 KB, the real page with JSON-LD |

- **The sidecar gets the real pages** with no extra headers, waiting or home-page visit (none was
  needed, so none was tried).
- **Cards**: `ul#advertisement-result-list > li.advertisement-result-list-item`, attributes
  `data-prof-id` (job id), `data-link` (job URL), `data-item-name` (title), `data-item-brand`
  (company), `data-location-id` ("Pest_megye,_Budapest"), `data-category1..6` (category, type,
  experience). Inside: title `h2 a`, company `#detailed-job-card-<id>-details-company-name
  .details-text`, location `#detailed-job-card-<id>-details-location`, collapsed details (benefits,
  "Teljes munkaidő • Alkalmazotti jogviszony", experience, tasks). **No posting date on the card**:
  take it from the job page.
- **Job page JSON-LD** (`script[type="application/ld+json"]`, an `@graph`; pick `@type: JobPosting`):
  `title`, `datePosted` (`2026-11-23`), `validThrough`, `hiringOrganization.name`,
  `jobLocation.address` (locality, region, postal code, country `HU`), `jobLocationType` (empty for
  an onsite job), `applicantLocationRequirements`, `employmentType`, `experienceRequirements`,
  `educationRequirements`, `occupationalCategory`, `description` (HTML), `responsibilities`,
  `skills`, `workHours`, `url`. No `baseSalary` on the job seen.
- **Paging**: the first number of `/allasok/<page>,0,0,<keyword>` is the page (`1,0,0,golang`); the
  search had 7 results on one page, so further pages were not measured. The list page links an RSS
  feed `/allasok/1,0,0,golang?rss` (D-24 prefers it where it is enough).
- The keyword search matches the text: the first hit was a "Senior Python Developer" whose skills
  name Go; the adapter's own filter must decide.
