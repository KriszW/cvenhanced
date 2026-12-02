# The `listings` module

Takes in job postings from the sources on a schedule, keeps those posted in the last 72 hours,
extracts their metadata, dedupes them across sources, stores them (schema `listings`), and answers
the listing queries and the alerts module's feed.

## Layout

| Path | What |
|---|---|
| `module.go`, `routes.go` | The fx module (migrations, startup, scheduler job, routes, feed) and the slices' wiring. |
| `migrations/` | `00001` schema, `00002` tables: `source`, `scrape_run`, `search_profile`, `search_term`, `listing`, `posting`, `feed_clock`; `00003` a data fix (run requests of switched-off sources dropped); `00004` `listing.description_trimmed` (retention); `00005` `listing_state` (the user's marks); `00006` `listing.required_languages` (required spoken languages). |
| `retention/` | The job `listings.retention` (below). |
| `sources/` | The adapter contract (`sources.go`), the one polite HTTP client (`client.go`, `robots.go`) and `IsITJob` (`relevance.go`: is a posting plausibly an IT job, from its title and tags; for sources that list every kind of job). |
| `sources/<key>/` | One adapter each, with `testdata/` fixtures and a `-tags live` test: `remoteok`, `remotive`, `arbeitnow` (IT jobs only), `linkedin` (guest API over plain HTTP, the browser fetcher as fallback), `weworkremotely` (RSS), `workingnomads`, `himalayas`, `jobicy`, `nofluffjobs`, `profession` (through the browser sidecar), `devjobsat`, `karriereat`, `cvonline`. |
| `sources/registry/` | The list of adapters (one line per source). |
| `sources/sourcestest/` | Fixture server and requests for adapter tests. |
| `extract/` | Metadata extraction, pure functions: tech stack (`tech.txt`, ~180 technologies), required spoken languages (`language.go`), work mode, places and remote scope, seniority, employment type, salary (also as stated in a description), dedupe keys, JSON-LD. `AUDIT.md`: its measured accuracy on real listings. |
| `reextract/` | The re-extraction of stored listings (`server reextract`, below). |
| `intake/` | The pipeline: `Prepare` (extraction of one posting) and `Write` (freshness, dedupe, storage). |
| `scrape/` | The scheduler: claims due sources with a lease and runs them, bounded and concurrent. |
| `profile/` | The search profile's logic (classification, seed from config). |
| `extract/roles/` | The role dictionary of the CV import (`roles.txt`: software job titles in English, Hungarian and German), `Find` (roles in a text, counted) and `Canonical` (the role a search term means, seniority dropped). |
| `feed/` | The contract for the alerts module (below). |
| `store/` | All SQL. |
| `views/` | Store rows to API shapes, list cursors. |
| `queries/<name>/`, `commands/<name>/` | The slices of the `listings` tag. |

The shared place model (countries, regions, remote scope, city gazetteer, distances) is
`internal/platform/geo`, and the spoken-language catalogue (ISO 639-1 codes) is
`internal/platform/lang`, because the alerts module needs the same answers.

## Pipeline

1. **Schedule** (`scrape`, job `listings.scrape`, every `Listings.TickSeconds`): every enabled
   source whose `next_run_at` passed or whose run was requested (`POST /api/v1/sources/{key}/runs`)
   is claimed with `FOR UPDATE SKIP LOCKED` and a lease (`Listings.LeaseMinutes`), a `scrape_run`
   row is opened, and the source runs in its own goroutine (at most `Listings.MaxConcurrentRuns`
   at once). Two instances never run one source at once; a slow source delays nobody. A run still
   open when its source is claimed again (its process died) is closed as `failed`/`abandoned`.
2. **Fetch**: the adapter gets the search profile (roles and skills), the home country, the cut-off
   (72 hours before the run), the polite client and `Seen` (external ids seen in the last 7 days).
3. **Intake**, in one transaction with the run's record and the source's next run: a posting
   stored before (the same source and external id) is seen again whatever its age: its posting
   and its listing are marked seen (`last_seen_at`) and the listing's fields only improve
   (`intake.Improve`, below). A new posting published more than 72 hours before the run is dropped
   (`too_old`); one without a date takes its first-seen time (`posted_at_estimated`); one without a
   title is unreadable (`parse_failed`); otherwise the same normalised company and title (and city,
   unless remote) discovered within 14 days attach the posting to that listing (`merged`), which
   it may improve; otherwise a new listing. Listings found by a source's first successful run are
   `seed` (A-09). New listings take the next `feed_clock` value as the transaction's last statement.

   **The update rule** (`intake.Improve`): an update never makes a listing worse. Each field takes
   the new value only when it is richer than the stored one (known over empty or unknown, a real
   date over an estimated one, a longer description, more technologies, more places, a salary
   range over one end), or as rich and read from the listing's origin source, which owns its
   values. An estimated date never moves the stored date; another source only fills what is
   missing or adds what is richer. The dedupe keys never change.
4. **Next run**: the run's start plus the interval, never shorter than the adapter's minimum.
   `blocked` runs (403, 429, a captcha) back off: the interval doubles per blocked run in a row
   (capped at 24 hours), at least the source's `Retry-After`.

Outcomes: `ok`, `partial` (some postings or pages failed; what was read is kept), `failed`,
`blocked`. Only an error code is stored (`http_429`, `timeout`, `robots_disallowed`, `parse`, ...).
A block is `http_403`, `http_429` or `http_999` for a refusing status, and `login_wall`,
`challenge`, `captcha` or `block_page` for what a browser-rendered page showed (`browserfetch.Block`).

Metrics (D-18): `cvenhanced_listings_scrape_runs_total{source,outcome}`,
`cvenhanced_listings_scrape_duration_seconds{source}`,
`cvenhanced_listings_postings_total{source,result}` (`new`, `updated`, `merged`, `too_old`,
`parse_failed`), `cvenhanced_listings_discovered_total{source}`. Every outbound request is a span.

## Retention (`retention/`, job `listings.retention`, D-29)

Once a day (the first run a minute after startup), every listing whose `last_seen_at` is more than
`Listings.RetentionDays` days ago (default 90) and that still has a description loses it:
`description` becomes empty and `description_trimmed` true, in batches of 500. Nothing else
changes and no row is ever deleted (append/retain history): titles, companies, dedupe keys,
postings and dates stay for dedupe and history. The API and the UI are unchanged: a trimmed
listing simply has no description (such listings are far older than the default 72-hour view). A
source that shows a trimmed listing again with a description gives it back and clears the flag
(`store.UpdateListing`). Running the job again trims nothing more. One log line per run
(`listing descriptions trimmed`, with the count) and the counter
`cvenhanced_listings_descriptions_trimmed_total`; the base counts the runs
(`cvenhanced_job_runs_total{job="listings.retention"}`). The space of the dropped text is reused by
PostgreSQL for new rows (autovacuum); the files on disk do not shrink.

## Adding a source

1. A folder `sources/<key>/` with a type implementing `sources.Adapter`:
   - `Info()`: `Key` (lower case), `Name`, `HomeURL`, `DefaultInterval` (D-13: 30 minutes, LinkedIn
     60) and `MinInterval` from the site's terms (D-24), `Attribution` (what the terms ask for),
     `Robots` (`ObeyRobots` for HTML pages; `DocumentedAPI` for a published API or feed;
     `NamedByUser` only for LinkedIn, D-08), optionally `UserAgent` and `HostDelay`.
   - `Fetch(ctx, req)`: read with `req.HTTP.Get` (plain HTTP) or `req.HTTP.Browse` (a real browser:
     the `browserfetch` sidecar, D-25, with a `browserfetch.Request`); both apply robots.txt, the
     per-host delay and return classified errors. Return `sources.RawPosting`s (fill what the source
     states; put the page's JSON-LD in `JSONLD`), `ParseFailure`s for postings you could not read,
     and `sources.Blocked(...)` for refusals. Return every posting the source lists, also those
     stored before (`req.SeenBefore(id)`), with what the list gives; fetch detail pages only for
     the others; stop paging once past `req.Cutoff`.
   - Tests on recorded responses in `testdata/` (`sourcestest.Serve`, or
     `browserfetchtest.New().File(...)` for browser pages), and a `//go:build live` test.
   - An adapter that searches with the profile's terms and caps them per run implements
     `sources.Searcher` (`SearchPlan(profile)`, e.g. `sources.Plan(sources.SearchRoles, MaxRoles,
     len(roles))`): `GET /api/v1/sources` reports it as `search` and the Sources page says when a
     run leaves terms out.
2. One line in `sources/registry/registry.go`.

Adapters that read job pages for details (`nofluffjobs`, `profession`, `devjobsat`, `linkedin`, `karriereat`, `cvonline`) return the postings stored before with their list fields only and read job pages only for new ones, within their request budget: the update rule keeps what the job page gave (a list without dates, descriptions or titles never replaces them) and the listing's `last_seen_at` moves with every run that lists it.

The source row is inserted at the next start. Nothing else changes.

### Adapter notes

- **Arbeitnow** lists every kind of job, mostly German and non-IT. The adapter returns only the
  postings `sources.IsITJob` keeps (A-18): an IT tag or job type ("IT", "Software Development",
  "Tech"), a dictionary technology in the title or tags, or an IT role word in the title
  (developer and Entwickler unless a business or product one, engineers, architects and
  administrators of software, data, platforms, networks or systems, DevOps, data science, QA and
  test automation, the CV import's role dictionary); never the description. On the page
  recorded on 2026-11-28 (`arbeitnow/testdata/live-page1.json`) it keeps 106 of 300 jobs. A page
  stops the paging as seen only by the jobs it keeps (the dropped ones are never stored).
- **LinkedIn** reads the guest API (A-18, amending A-10) the way `Listings.Sources.LinkedIn.Fetch`
  says: `auto` (default) over plain HTTP with the honest user agent; a blocked answer (403, 429,
  999, a sign-in wall or captcha page) is tried once through the browser sidecar, which then reads
  the rest of the run; blocked there too (or no sidecar to try), the run is `blocked`. `http`
  never uses the sidecar, `browser` only the sidecar. Request cap, host delay and backoff are the
  same either way; the robots.txt exception stays LinkedIn's alone (D-24). On 2026-11-28 the guest
  search and job APIs answered plain HTTP with 200 while the sidecar got 429.
- **karriere.at** has no published API or feed. The adapter reads the site's own search page,
  `/jobs?keywords=<term>&locations=<place>[&page=N]`, with the headers its "more jobs" button
  sends (`Accept: application/json`, `X-Requested-With: XMLHttpRequest`): the same path then
  answers the page's state as JSON (about 47 KB instead of 230 KB of HTML). The list is ordered by
  relevance, not date, and dates are day-precise and relative ("Heute", "Gestern", "vor 3 Tagen
  veröffentlicht", or `20.11.2026`, read in Vienna time), so each search reads up to 3 pages of 15.
  The first 5 roles of the profile (its skills when it has none) are searched in `wien` and
  `burgenland` (the Austrian side of Sopron); the job page's JSON-LD gives the exact posting time,
  description, salary and country for new jobs listed within the cut-off (at most 20 a run). Its
  location names are reduced to towns (`Wien 22. Bezirk (Donaustadt)`, `Erdberg (Wien)` and
  `Südliches Wien` are Vienna; `Bezirk Mödling` is Mödling). "Homeoffice möglich" is hybrid.
- **Cvonline.hu** has no published API or feed. The adapter reads the site's search page,
  `/hu/allashirdetesek?search=<term>[&page=N]` (HTML, 20 jobs a page by relevance, N from 0), for
  the first 5 roles of the profile (its skills when it has none), up to 2 pages each, 10 s apart
  (the robots.txt's `Crawl-delay`). The list gives the title, company, place and a day-precise
  date (`28.11.2026`), taken as the day's start in Budapest; a new job is read only when that day
  starts within the cut-off (an earlier one would be dropped as too old), at most 15 job pages a
  run, whose JSON-LD gives the description, contract, town and country. Job pages live under
  `/hu/allas/`, `/hu/premium/allas/`, `/hu/freemium/allas/` or `/hu/lite/allas/` (the ad's package).
  Places such as `Budapest, Pest` (a county after the comma) or `Tatabánya, 2800 Magyarország`
  become the town and country. The site also lists jobs in Austria, many of them without a town and
  with the region as the company (`Vienna`, `Laendle`): they are taken as the site states them.

### Source checks (robots.txt and terms, D-24)

What was found before an adapter was built (A-18 item 4). "Built" sources are in the registry.

| Source | robots.txt (`User-agent: *`) | Terms | First requests (honest user agent) | Verdict |
|---|---|---|---|---|
| karriere.at (`karriereat`) | Everything allowed (`Disallow:` empty; only BLEXBot and AhrefsBot shut out), 2026-11-28 | [Nutzungsbedingungen](https://www.karriere.at/nutzungsbedingungen): no clause against automated reading of job ads (only copying or reverse-engineering the software) | 200 for search and job pages | **Built.** 30-minute default and minimum, 3 s between requests; a run is at most 30 list pages (5 terms × 2 places × 3 pages) plus 20 job pages. Live 2026-11-28 (one role): 25 requests, 20 postings fetched, 16 within 72 hours, no failures. |
| StepStone Austria (stepstone.at) | `/jobs/<term>` pages allowed (with a single `?q=`), `/public-api/`, `/5/resultlistpage` and most query strings disallowed, 2026-11-28 | [Nutzungsbedingungen](https://www.stepstone.at/Ueber-StepStone/rechtliche-hinweise/nutzungsbedingungen/) 4.3.4 forbids "Scraping- oder vergleichbare Techniken", the services are for individual job search only (1.2) | Home page 200; the allowed search page `/jobs/softwareentwickler/in-wien` never answered (no response in 120 s and again in 45 s), after which the terms page did not answer either | **Not built**: the terms forbid scraping and the site stops answering an automated client. No workaround (browser sidecar, other user agent) was tried. |
| Cvonline.hu (`cvonline`) | `/hu/allashirdetesek` search pages and job pages allowed; `/search/`, admin and user paths disallowed; `Crawl-delay: 10`, 2026-11-28 | [Felhasználási feltételek](https://www.cvonline.hu/hu/allasportal/felhasznalasi-feltetelek): no business use of the job seekers' services, nothing that endangers the site, the ads and CVs are a protected database; no clause against reading job ads (the ban on automated software in the [ÁSZF](https://www.cvonline.hu/hu/content/aszf) is about the CV database) | 200 for search and job pages | **Built.** 30-minute default and minimum, 10 s between requests; a run is at most 10 list pages (5 terms × 2 pages) plus 15 job pages. Live 2026-11-28 (one role): 7 requests, 5 postings fetched, 5 within 72 hours, no failures. About 300 IT jobs on the site, Hungary and Austria. |
| Jobline.hu | No rules (only content-signal comments), 2026-11-28 | - | The home page says the board closed on 2026-01-31 | **Not built**: the site no longer lists jobs. |
| Jobinfo.hu | Everything allowed (only a sitemap), 2026-11-28 | [ÁSZF](https://jobinfo.hu/storage/terms/20231005_125240_utc_ASZF_Jobinfo_2023_10_05.pdf) 7.1: any use of the content needs the operator's permission, mirroring is forbidden | 200 | **Not built**: about 200 jobs, one in its engineering and IT category (`/mernok-informatikus`), and the terms reserve every use. |
| Karrierportal.hu | No robots.txt (404), 2026-11-28 | - | 200 | **Not built**: an applicant tracking system for single employers' career pages, not a job board. |
| Indeed Hungary (hu.indeed.com) | `/jobs` mostly allowed, 2026-11-28 | [Terms](https://hu.indeed.com/legal): no automated system (bots, scrapers) without Indeed's written permission, beyond crawling as robots.txt outlines | 200 | **Not built**: the terms forbid automated access. |
| Jobs.hu (same network: CVCentrum, MunkaPortal) | No robots.txt (an HTML 404), 2026-11-28 | [ÁSZF](https://www.jobs.hu/aszf) 3: no automated scraping, robots or bots | 200 (36 jobs for "developer") | **Not built**: the terms forbid scraping. |
| Jooble (hu.jooble.org), Careerjet (careerjet.hu) | The search pages tried are allowed, 2026-11-28 | - | A Cloudflare challenge (Jooble 403, Careerjet a Turnstile page) on the first search | **Not built**: they refuse automated clients; aggregators of other boards anyway. |
| Dreamjobs.hu | No robots.txt on the site; its API host allows everything, 2026-11-28 | - | 200 | **Not built**: 14 jobs for "developer", the newest 11 days old: nothing within 72 hours. |
| Workania.hu | - | - | Redirects to its owner's corporate site | **Not built**: the board is gone. |

## The user's marks (`listing_state`, A-18 item 1, D-29)

One row per user and listing (`user_id` is the caller's id; the local owner's in `local-owner`
mode), made on the first mark: `state` (`none`, `saved`, `applied`, `dismissed`), a `note` of at
most 500 characters, `state_set_at` (moves only when the state changes; empty for `none`) and
`seen_at` (the first time the user saw it).

- `PUT /api/v1/listings/{id}/state` (`commands/setlistingstate`): sets the state and the note
  (trimmed; left out or empty: none). One transaction with its audit record
  `listings.listing_state.set` (state and note before and after); the same values again change
  and audit nothing. `Apply` holds the rule.
- `POST /api/v1/listings/seen` (`commands/marklistingsseen`): marks up to 500 listings seen; unknown
  ids are skipped, a seen listing keeps its first time. View state: not audited.
- Both act on the caller's own data: the contract says `x-own-data: true` instead of an
  `x-permission`, and the guard (`apispec.Guard`) asks only for a signed-in caller.
- `GET /api/v1/listings` and `GET /api/v1/listings/{id}` answer the caller's `state`, `note`,
  `state_set_at` and `seen`. The list filters by `state` (any of) and `unseen`, and leaves
  dismissed listings out unless `state` asks for them.

## Re-extraction (`reextract/`)

After a rule fix the listings stored before it can benefit too. On the local stack, from the
repository root:

```sh
docker compose -f infra/homelab/compose.yml -p cvenhanced exec backend /app/server reextract              # every listing
docker compose -f infra/homelab/compose.yml -p cvenhanced exec backend /app/server reextract --since 72h  # posted in the last 3 days
```

The backend image must already hold the new rules (rebuild the stack first).
(`--batch N`: listings per transaction, default 200.) It runs beside the serving process, in
batches of rows locked in their own transaction (an intake that improves one of them waits), and
logs counts only (`listings.reextract batch` / `done`: read, changed, changed per field). Running
it again changes nothing. It needs the schema migrated, which the server's start does.

It writes only **derived fields**: work mode, cities and countries, remote scope, seniority,
employment type, salary, technologies and required languages, which the extraction computes and so
can always be computed again. The **source data** (title, company, description, location and salary
texts, posting times, dedupe keys, postings) is never written (general rules §5).

What a source stated in its own fields (a work mode, a level, tags, a structured salary) is not
stored apart from what was derived from it, and it wins over the rules (D-14). So
`reextract.Derive` keeps every stored value the rules cannot judge:

- technologies: what the rules find in the title and description, plus the stored ones the text
  does not name at all (they came from tags, or the description was trimmed by retention); a
  stored one the text names but the rules now refuse ("Chef de projet", "Unity Catalog", "point de
  vue") is dropped;
- required languages: re-derived from the title and description; when retention trimmed the
  description and the title alone yields nothing, the stored languages stay;
- salary: a stored one stays; otherwise the salary text, then the description is read;
- work mode, seniority, employment type: a known value stays; unknown ones are read by the rules;
- places: cities that are countries become countries; places the location text names are added;
- remote scope: read again from the text it was read from.

## Configuration (`config/*.yml`, key `Listings`)

`SchedulerEnabled` (off in `config.test.yml`: no test stack ever scrapes), `TickSeconds`,
`MaxConcurrentRuns`, `LeaseMinutes`, `HomeCountry`, `RetentionDays` (retention, default 90), `UserAgent` (empty: the honest default
`CVEnhanced/1.0 (personal job alert tool; +https://github.com/KriszW/cvenhanced)`), and
`Search.Terms`, the search profile's seed until the user saves one (D-09), and `Sources.LinkedIn.Fetch`
(`auto`, `http` or `browser`, see the adapter notes; anything else fails startup).

## The CV import (`queries/cvsuggestions`, A-14, D-27)

`POST /api/v1/search-profile/cv-suggestions` (`sources.manage`) takes one `multipart/form-data`
part `file`: a PDF, DOCX or UTF-8 text CV of at most 5 MB, recognised by its content. It answers
the roles (`extract/roles`) and skills (`extract.TechMentions`, the tech dictionary) the CV names,
with counts and `in_profile`, most frequent first, at most 50 each. A query on POST: nothing is
stored or audited; the user saves through `PUT /api/v1/search-profile`.

- **In memory only.** The upload is read from the multipart stream into memory (never
  `ParseMultipartForm`, which spills to temporary files); the proxy streams this one path to the
  backend without request buffering (`client_max_body_size 6m`), so it never spools a CV either.
  The body limit of the path is 5 MB plus 64 KB (`middlewares.AsBodyLimit` in `module.go`).
- **Never logged.** One log line per import (`listings.cvsuggestions`): `size_bytes`,
  `document_type`, `pages`, `duration`, `roles`, `skills`, `outcome`. Never the file
  name, its content or the suggestions. Errors are catalogue errors with fixed messages.
- **Hostile files.** Size cap before parsing; DOCX: at most 1,000 zip entries and 20 MB of
  `word/document.xml` after decompression (counted while reading); PDF: at most 30 pages and
  10 seconds (a context-aware reader stops the library), its panics recovered; at most 512 KB of
  text is matched. Errors: 2005 `CV_UNSUPPORTED_TYPE`, 2006 `CV_TOO_LARGE`, 2007
  `CV_UNREADABLE`, 2008 `CV_NO_TEXT`.
- **PDF text** comes from `github.com/Detective-XH/gopdf` (pure Go, BSD, no dependencies): the glyphs of
  each page with their positions, laid out into lines and words by `writeLines`.
- **Metrics:** `cvenhanced_listings_cv_imports_total{document_type,outcome}`,
  `cvenhanced_listings_cv_import_duration_seconds{document_type}`.
- **Fixtures** are made-up CVs (D-27: never a real one), written by `testdata/gen` through
  `go generate`: `cv.pdf` (English; copied to `service/frontend/e2e/tests/fixtures/` for the
  browser tests), `cv.docx` (Hungarian), `cv.txt` (German), and hostile files (`bomb.docx`,
  `many-entries.docx`, `broken.pdf`, `image-only.pdf`, `picture.png`).

## Test data for test stacks

Test stacks run `SERVICE_ENV=test` (`config.test.yml`), so the scheduler is off. Browser tests put
six deterministic listings
(remote, hybrid, onsite; Budapest, Vienna, Eisenstadt; several sources; posted within 72 hours of
now) into their stack with:

```sh
infra/homelab/test/seed-listings.sh -p <compose project>
```

It runs `infra/homelab/test/listings-seed.sql` through `psql` inside the stack's `postgres`
container (local socket, no password). The file is idempotent; `seed_integration_test.go` keeps
it in step with the schema.

## The contract for the alerts module (`feed`)

The alerts module never imports this module. The composition root receives `*listings.Feed`
(`= *feed.Feed`, provided by `listings.Module`) and adapts it to the alerts module's own types in
`internal/app`:

```go
// Listings discovered after cursor ("" = from the beginning), oldest first, limit 1..500.
func (f *feed.Feed) DiscoveredAfter(ctx context.Context, cursor string, limit int) (feed.Page, error)
// The search profile's terms, in order; Kind is "role" or "skill" (D-26).
func (f *feed.Feed) SearchProfile(ctx context.Context) ([]feed.Term, error)

type Page struct { Items []Item; Cursor string } // Cursor: store it after handling Items
type Item struct {
    ID uuid.UUID; Title, Company string
    Sources []SourceLink            // {Key, Name, URL}: link back to every source
    WorkMode string                 // remote, hybrid, onsite, unknown
    Cities []Place                  // {Name, Country, Point *geo.Point}
    Countries []string              // ISO alpha-2
    RemoteScope geo.Scope           // geo.ScopeAllows(scope, "HU")
    Tech []string                   // canonical names
    RequiredLanguages []string      // ISO 639-1 lower-case codes
    Seniority, EmploymentType string
    Salary *Salary                  // {Min, Max *int64 (minor units), Currency, Period}
    PostedAt time.Time; PostedAtEstimated bool; DiscoveredAt time.Time
    Seed bool                       // A-09: discovered by the source's first run; do not notify
}
```

Errors: `feed.ErrBadCursor` for a cursor it did not make. **Never skips a listing**: positions
come from `listings.feed_clock`, taken as the last statement of the intake transaction and held
until it commits, so positions become visible in commit order (`feed_integration_test.go` shows a
transaction that started first and committed last is still delivered). The order is by commit, which
is discovery order up to concurrent runs. A listing is in the feed once (a later posting of the
same job on another source does not add it again, D-20).

Wiring sketch for `internal/app` (alerts defines its own `FeedReader` type):

```go
fx.Provide(func(f *listings.Feed) alerts.FeedReader { return feedAdapter{f} })
```
