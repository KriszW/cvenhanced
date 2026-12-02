# CVEnhanced Design

Feature-level architecture and design reference for CVEnhanced. Cross-cutting decisions live in
[decisions/README.md](decisions/README.md); this document covers module structure, API contracts,
UI behaviour, and key design trade-offs.

## Platform

Code: `service/backend/internal/platform`, `internal/system`, `internal/app`; commands and keys in
`service/backend/README.md`.

**One service over internal infrastructure packages.** `service/backend/internal/infra` provides the HTTP host, the global
middleware chain (error writer, telemetry, panic recovery, body limit, contract validator,
authentication), PostgreSQL with migrations, the audit log, telemetry and secrets.
`internal/app` is the only package that imports modules; platform modules (the AI providers of
D-02, CV rendering of D-22) join it there.

**Error shape.** Every error answer, whoever writes it (router 404/405, panics, body limit, the
base's authentication, route guards, the contract validator, the identity checks, handlers), is

```json
{"status_code": 1001, "status_name": "VALIDATION_FAILED", "trace_id": "4bf9…", "message": "The request does not match the API", "details": {"errors": [{"location": "body", "field": "/name", "reason": "minimum string length is 1"}]}}
```

`status_code` and `status_name` come from one catalogue (`apierrors/catalogue.go`), generated to
`service/api/error-catalogue.json` for clients; `message` is the catalogue's English text for
developers (clients translate from `status_name`, never show `message`); `trace_id` is the
request's trace; `details` is optional and never holds secrets, personal data or a value the
client sent. One writer (`hosting.WithErrorWriter`) maps the base's reasons (`login_required`,
`invalid_token`, …) to catalogue entries by name and unknown reasons to the generic entry of
their status, so nothing leaves in another shape. An unexpected error answers `INTERNAL` and is
logged once, on the access log line.

**Ranges** (D-27): 1000–1999 platform, generic outcomes as 1000 + the HTTP status (`BAD_REQUEST`
1400, `UNAUTHORIZED` 1401, `FORBIDDEN` 1403, `NOT_FOUND` 1404, `METHOD_NOT_ALLOWED` 1405,
`CONFLICT` 1409, `GONE` 1410, `PAYLOAD_TOO_LARGE` 1413, `TOO_MANY_REQUESTS` 1429, `INTERNAL` 1500,
`NOT_IMPLEMENTED` 1501, `UNAVAILABLE` 1503) and specific ones in 1001–1099 (`VALIDATION_FAILED`
1001, `LOGIN_REQUIRED` 1002, `INVALID_AUTHORIZATION_HEADER` 1003, `INVALID_TOKEN` 1004,
`SESSION_ENDED` 1005, `SESSION_CHECK_UNAVAILABLE` 1006, `PERMISSION_MISSING` 1007,
`FEATURE_DISABLED` 1008, `LIMIT_REACHED` 1009: every specific reason the base writes has its own
entry); 1100–1199 reserved for `ai`, 1200–1299 for `cvdoc`; then 2000 identity, 3000 candidate,
4000 jobs, 5000 tailoring, 6000 autofill, 7000 inbox (D-31), 8000 listings, 9000 alerts. A test fails when an entry sits outside its range, when
a base reason has no entry with the same HTTP status, or when the JSON file is stale.

**Validation.** The contract (`service/api/openapi.yaml`, OpenAPI 3.0.3, linted with Redocly's
strict rules) is embedded in the binary (a generated copy; a test fails when it differs) and every
`/api` request whose method and path are in it is checked with kin-openapi before it reaches a
route: parameters, content type, body. A mismatch answers 400 `VALIDATION_FAILED` with up to 20
field errors (`location` body/query/path/header, `field` as a parameter name or a JSON pointer,
`reason` from kin-openapi without the value). A body over the limit (1 MiB unless a module asks
for more) answers 413 `PAYLOAD_TOO_LARGE`. Unknown paths and methods pass on to the router (404,
405). Ids are UUIDv7 strings (the `uuid` format is checked). Lists page by cursor: `limit`
(default 20, maximum 100) and `before` (the previous page's opaque, versioned `next_cursor`) in;
`items` and `next_cursor` (`null` on the last page) out; keyset paging on (time, id), never
OFFSET; an unreadable cursor is `VALIDATION_FAILED` on `before` (`internal/platform/paging`).

**Info endpoint.** `GET /api/v1/info` is public: `name` (`cvenhanced`), `version`, `commit`
(set at build time), `env` (`local`, `test`), `login_enabled` (false while `JWT_PUBLIC_KEY` is
missing), `owner_mode` (`identity.localOwner`), `ai_configured` and `ai_provider` (see "AI
gateway" below). Fields are only added.

**Guard rule.** Every operation states its access in `x-permission`: `public`, `signed-in` (any
identity of the owner) or a permission name (`module.action`, listed in `permissions.All`).
Every operation acts on the owner's own data, so it is `signed-in` unless a real permission is
needed; none is yet. `public` is allowed only for operations on the allow-list
(`permissions.PublicOperations`: `getInfo`). Each module mounts its generated routes with
`access.Guard(<module>)`, which looks the operation up by method and route pattern and applies
the base's `RequireLogin` / `RequirePermission`; an operation missing from the contract or with an
unknown requirement fails closed (401, or 403 when signed in). Tests: every operation has an
`x-permission`, public ones are exactly the allow-list, the router serves exactly the contract's
`/api` operations, and every operation — called with a valid request built from the contract's
examples — runs its module's guard, answers 401 `LOGIN_REQUIRED` without an identity (public:
not 401) and neither 401 nor 403 as the owner. Because the base runs the contract validator
before authentication, an invalid request to a guarded route answers 400 before 401.

**Observability.** The base's JSON logs (`trace_id`, `span_id`, `user_id`, `tool` = the module),
spans for HTTP, database and every `cqrs` slice, RED metrics, all named `cvenhanced_…`
(`telemetry.SetMetricPrefix`); business metrics per module (identity:
`cvenhanced_identity_tokens_created_total`, `…_tokens_revoked_total`,
`…_requests_refused_total{reason}`); audit records in each command's transaction.

**Shutdown** (general rules §7: "graceful shutdown limits
cover the longest legitimate request"). `shutdown.timeout` (default 120 s, at least 10 s) is fx's
stop timeout (it was fx's default 15 s, which cut AI calls short). The HTTP listener is the
app's own (`internal/app/server.go`) instead of the base's `hosting.StartHTTPServer`: on SIGTERM it
stops taking connections and lets the requests in flight finish until a reserve before the
deadline (a quarter of the timeout, at most 15 s); then it cancels their contexts (cause
`ErrStopping`: an AI call returns at once and the handler answers with its error), gives them
half the reserve (at most 5 s) to answer, and closes what is left. The rest of the reserve is for
the stop hooks after it: the tailoring job and the candidate workers cancel their run, which puts
its claimed row back to pending without counting the attempt (the next start takes it at once;
tested in the whole app on PostgreSQL, `internal/app/shutdown_integration_test.go`), then the
database pool and telemetry close. The base's server stopped with `Shutdown` alone: a request
running past the deadline was never cancelled and fx then skipped every later stop hook, so jobs
were left to their lease (5–10 minutes). The compose stack's `stop_grace_period` (300 s) stays
longer than the timeout.

**Design choices:**

- Config files are lower case (`config.local.yml`, `config.test.yml`): the base lower-cases
  `SERVICE_ENV` and the container's file system is case-sensitive. `SERVICE_ENV` is required;
  without it startup fails with a clear message instead of looking for `config.development.yml`.
- Nested keys are overridden as `SERVICE_<SECTION>_<KEY>` (e.g. `SERVICE_IDENTITY_LOCALOWNER`):
  the service sets viper's key replacer, which the base does not (a known gap of the base).
- `message` is always the catalogue's text for the code, also where the base wrote another
  English text, so one code has one message.
- The contract's `servers` entry is `/` (the app's own origin): Redocly's strict rules refuse
  `localhost` there.
- The container `HEALTHCHECK` asks `/readyz` (migrations applied, database reachable), so a
  dependent service starts only when the API can answer.
- Tools in containers build with `GOFLAGS=-mod=readonly` (fails on an untidy `go.mod` instead of
  rewriting it).

### AI gateway

Code (D-02): `service/backend/internal/platform/ai` (fake: `ai/aitest`); keys, commands and the
fixture format in `service/backend/README.md` ("AI gateway").

**One gateway, three providers.** Every feature calls `ai.Client.Generate` (or the typed
`ai.GenerateJSON[T]`) with a task name (`<module>.<what>`), instructions, the input (and earlier
turns) and, for structured output, a JSON Schema. Providers over plain `net/http`: OpenAI's
Responses API (`POST /v1/responses`, `text.format` `json_schema` with `strict: true`,
`store: false`), Anthropic's Messages API (`POST /v1/messages`, `anthropic-version: 2026-10-21`,
`output_config.format` `json_schema`) and Gemini's `generateContent`
(`POST /v1beta/models/{model}:generateContent`, `responseMimeType: application/json` with
`responseJsonSchema`). Keys travel only in `Authorization: Bearer`, `x-api-key` and
`x-goog-api-key`. `ai.provider` `""` takes the first of anthropic, openai, gemini whose key is
present; a named provider without its key, or no key at all, leaves AI not configured: startup
never fails, every call answers `AI_NOT_CONFIGURED` and nothing is sent anywhere. `GET
/api/v1/info` reports `ai_configured` and `ai_provider` (`null` when none).

**Privacy** (D-02). The CV, job listings and application questions a feature passes in are sent
to the configured provider, and only to it. Prompts and answers never reach a log line, a span,
an error or a metric; those carry the task, provider, model, token counts, duration, attempts and
outcome. Provider error messages are never kept (they can quote the request or the key): errors
carry the HTTP status and the provider's error identifier only. Redirects are not followed, so a
key header never reaches another host. OpenAI is asked not to store the response.

**Structured output.** A schema must be in the portable subset all three providers accept
(`ai.CheckSchema`): an object root, closed objects (`additionalProperties: false`) with every
property required (optional values are nullable), one `items` schema per array, no `$ref`,
`oneOf`, `allOf` or `not`. Constraints (`maxLength`, `pattern`, `minimum`, `format`, …) are
checked by the gateway (santhosh-tekuri/jsonschema v6.0.3, draft 2020-12, formats asserted) and
reach the providers only as a hint in the description, because their structured output does
not take them alike. An answer that does not match is asked for once more, with the validation
error and the previous answer; a second miss is `AI_OUTPUT_INVALID`.

**Failures** are catalogue errors 1101–1109 (`AI_NOT_CONFIGURED` 503, `AI_PROVIDER_FAILED` 502,
`AI_RATE_LIMITED` 503, `AI_TIMEOUT` 504, `AI_OUTPUT_INVALID` 502, `AI_INPUT_TOO_LARGE` 413,
`AI_KEY_REJECTED` 502, `AI_QUOTA_EXHAUSTED` 502, `AI_REFUSED` 422) that a slice returns as they
are. 429, overload (503, 529), 5xx, lost connections and timeouts are retried `ai.maxRetries`
(2) times with jittered exponential backoff (0.5 s → 8 s) or the provider's `Retry-After`
(`retry-after-ms`, Gemini's `RetryInfo`); `x-should-retry: false` is obeyed.

**Observability** (D-23). A span per call and a client span per HTTP attempt; metrics
`cvenhanced_ai_requests_total{provider,task,outcome}`,
`cvenhanced_ai_request_duration_seconds{provider,task,outcome}`,
`cvenhanced_ai_tokens_total{provider,direction}`; one log line per call.

**Tests and browser runs.** `aitest.NewFake()` scripts answers and failures per task behind the
real gateway and records what was sent. `ai.provider: fake` (the `test` environment) answers
from `<task>.error`, `<task>.json` or `<task>.txt` in `ai.fixturesDir`, so browser tests of the
later slices run the whole stack without a key.

**Design choices:**

- **Default models** (capable, cost-efficient, current in November 2026): OpenAI `gpt-6.2-sol`
  ("balance intelligence and cost"), Anthropic `claude-sonnet-5-5` ("best combination of speed
  and intelligence"), Gemini `gemini-4-hydrogen` (Google's default general-purpose model).
  Overridable per provider in `ai.models.*`.
- **Plain `net/http`, no vendor SDKs**: three small JSON endpoints; one place for retries,
  timeouts, redaction and telemetry (the SDKs bring their own retries, which would multiply
  ours, and large dependency trees); tests pin the exact request shapes.
- **Anthropic API version `2026-10-21`** (the current one). It removed `temperature`, so
  `Request.Temperature` is never sent to Anthropic; OpenAI's current models refuse it and
  Gemini 3.6+ ignores it, so slices leave it nil.
- **OpenAI Responses API** rather than Chat Completions (OpenAI's recommended API, same
  structured outputs), with `store: false`; **Gemini `generateContent` with
  `responseJsonSchema`** (standard JSON Schema) rather than the OpenAPI-subset `responseSchema` or
  the newer Interactions API.
- **Error statuses**: `AI_RATE_LIMITED` is 503, not 429 (the limit is the provider's, on this
  service's key, not the client's request rate). Three entries beyond the brief, each naming
  something the owner can act on: `AI_KEY_REJECTED`, `AI_QUOTA_EXHAUSTED`, `AI_REFUSED` (422).
- **Portable schemas only**, enforced by the gateway and the fake, so a feature's schema works
  with every provider (and OpenAI's strict mode always applies).
- **`ai.timeout` (90 s) bounds one attempt**; with 2 retries and one repeat of an invalid answer
  a call can take several minutes in the worst case. The caller's context deadline bounds the
  whole; a `Retry-After` over 30 s is not waited for.
- A structured answer cut at the output limit is not asked for again (it would stop at the same
  limit): `AI_OUTPUT_INVALID`. A cut text answer is returned with `Result.Truncated`. An empty
  answer is treated like an invalid one (asked once more).
- **Input limit** `ai.maxInputChars` 400 000 characters (≈100k tokens), checked before sending.
- **Token counts**: input includes cached prompt tokens; output includes thinking/reasoning
  tokens (what the providers bill); summed over attempts.
- The fake provider may be chosen in any environment (a startup warning says so); fixture
  failures are never retried, so browser tests do not wait.

## Identity and access

Module `identity` (`service/backend/internal/modules/identity`), D-19 and D-26.

**The owner.** One row in `identity.owner` (id UUIDv7, `display_name` empty at first and at most
100 characters, `locale` `en` or `hu`, default `en`, `created_at`, `updated_at`). It is created on
startup when missing, in one transaction with its audit record (`identity.owner.create`); a
`singleton` key with `INSERT … ON CONFLICT DO NOTHING` keeps it to one row also when two instances
start together (tested with six concurrent bootstraps). The owner's identity carries the app role
`owner`, which holds every permission (including the base's `audit.view`).

- `GET /api/v1/me`: the owner's id, `display_name`, `locale`, `auth_method` (`owner_mode` or
  `token`) and `locale_saved` (whether the owner ever saved a `locale`; false for a new owner,
  whose `locale` is only the stored default — column
  `identity.owner.locale_saved`, migration `00003_owner_locale_saved.sql`).
- `PATCH /api/v1/me`: `display_name` (trimmed, not blank, ≤ 100 characters) and/or `locale`
  (which sets `locale_saved`); fields left out stay. Audited as `identity.owner.update` with the
  fields before and after.

**Personal access tokens** (for the extension, D-26). `cve_` followed by 32 random bytes in
base64url without padding (43 characters), from `crypto/rand`. Only the SHA-256 of the whole token
(hex, unique) is stored, with `display_prefix` (the 8 characters after `cve_`), `name`,
`created_at`, `last_used_at` and `revoked_at`.

- `POST /api/v1/tokens {name}`: name trimmed, 1–100 characters, not unique. The answer (201,
  `Cache-Control: no-store`) is the only one that carries the token; it is never stored, logged
  or shown again. Audited as `identity.token.create` (name and display prefix, never the token or
  its hash).
- `GET /api/v1/tokens`: the owner's tokens newest first (`created_at`, then id), revoked ones
  included with `revoked_at`, paged by cursor. Never a hash or a token.
- `DELETE /api/v1/tokens/{id}`: revokes at once; 204. Revoking a revoked token changes nothing
  and answers 204 again; an id that is not one of the owner's tokens answers 404
  `TOKEN_NOT_FOUND`. Audited as `identity.token.revoke`.
- A token is checked by looking up its hash (never by comparing secrets); a malformed, unknown or
  revoked token answers 401 `ACCESS_TOKEN_INVALID` before anything else runs, from any origin.
  `last_used_at` is written at most once a minute per token. If the token store cannot be asked
  the request fails closed with 503 `UNAVAILABLE`.

**How a request is identified** (login off, `login_enabled: false`). The base's authentication
refuses every bearer token while login is off, so the identity module adds two hooks around it
(`internal/platform/access`, put into the base's chain by the composition root):

1. Before the contract validator and the base's authentication: `Authorization: Bearer cve_…` is
   checked as above; a valid token makes the request the owner's (`auth_method: token`) and the
   header is removed so the base does not refuse it. Other `Authorization` headers are left to
   the base (with login off it answers 401 `INVALID_TOKEN`; with login on, its session check).
2. Without a valid token, the **Origin check**: a state-changing request (any method but GET,
   HEAD, OPTIONS) whose `Origin` header is present and is not one of `identity.allowedOrigins`
   (default `http://localhost:8480`; compared case-insensitively, `null` is foreign) answers 403
   `ORIGIN_NOT_ALLOWED`, whatever the mode. A read from a foreign origin gets no identity (401 on
   guarded routes); browsers would not let the page read the answer anyway, this is defence in
   depth.
3. **Local-owner mode** (`identity.localOwner`, on in `config.local.yml`, off by default):
   requests from an allowed origin, or without an `Origin` header (same-origin GETs from the web
   app, `curl`, server-side calls), act as the owner (`auth_method: owner_mode`). It is only for a
   stack whose port is bound to localhost.
4. After the base's authentication: such requests get the base's auth state with the owner's
   identity (`auth.TokenIdentity`), so `RequireLogin` and `RequirePermission` work unchanged. A
   request the base itself signed in (login on later, a session token) keeps the base's identity.

**Never leaked.** No token, hash or cookie value appears in a log line, an answer (apart from the
one-time token on create), an audit record or a span. Tests cover answers, the audit records and
every log line of a token's life, the stored rows, and `fmt`/JSON/zap output of the token type.
The app role may read, insert and update the `identity` tables but never delete from them.

**Audited**: owner created, owner updated, token created, token revoked (in the same transaction
as the change, actor = the owner, with trace and request ids). Refused requests are not audited;
they are logged as warnings with the reason and counted in
`cvenhanced_identity_requests_refused_total{reason}` (`token_malformed`, `token_unknown`,
`token_revoked`, `origin_not_allowed`, `token_check_unavailable`).

**Design choices:**

- The Origin check applies to every state-changing request without a valid token, also with
  local-owner mode off, and to every path (not only `/api`).
- A refused token or origin is a logged and counted event, not an audit record: it changes no
  data, and auditing anonymous requests would let anyone fill the audit log.
- Revoking an already revoked token writes no audit record (nothing changed).
- The token check and the Origin check run before the contract validator, so a refused token is
  401 and a foreign origin 403 even when the request is also malformed.
- `GET /api/v1/me` answers only for identities the identity module resolved; an identity from a
  future sign-in answers 401 until sign-in adds its own `auth_method`.
- No limit on the number of tokens; names need not be unique.
- The four empty module schemas get `USAGE` and default table privileges (SELECT, INSERT, UPDATE,
  DELETE) for the app role in their first migration, so later slices' tables are reachable; the
  `identity` schema grants no DELETE.

## Local stack and CI

Code (D-20, D-22, D-25): `infra/homelab/` (compose file, proxy, database bootstrap, smoke test),
`scripts/stack.*`, `scripts/init-local-secrets.*`, `.github/workflows/ci.yml`; commands and keys in
`infra/homelab/README.md`, the AWS counterpart in `infra/aws/README.md`.

**Shape.** One published port (`127.0.0.1:8480`, the proxy); the web app, the backend, PostgreSQL 18,
a one-shot database bootstrap and Gotenberg (Chromium only) behind it on three networks: `edge`
(proxy, frontend, backend), `data` (postgres, db-bootstrap, backend), `render` (backend, gotenberg).
`data` and `render` are internal (no way out of the machine). `scripts/stack.ps1 up` creates missing
database secrets, vendors the backend's modules, builds, starts, waits for every health check and runs
the smoke test. The backend reads the Gotenberg address from the config key `render.gotenbergUrl`
(`SERVICE_RENDER_GOTENBERGURL=http://gotenberg:3000`).

**Design choices:**

- The proxy answers only to the host names `localhost` and `127.0.0.1` (and `proxy` inside the
  compose networks); any other name gets 421. Local-owner mode trusts requests without `Origin`, and a
  page on an attacker's name that resolves to 127.0.0.1 (DNS rebinding) would otherwise read the
  owner's data with plain GETs.
- `/healthz`, `/readyz` and `/metrics` answer 404 at the proxy itself, not the web app's fallback page.
  The proxy's own errors on `/api` reuse catalogue entries: 503 `UNAVAILABLE` (1503) while the backend
  is down, 413 `PAYLOAD_TOO_LARGE` (1413) over 10 MB; no new entries.
- Content-Security-Policy: `script-src 'self'` (no inline script: the web app must not inline
  Mantine's colour-scheme script), `style-src 'self' 'unsafe-inline'` (Mantine sets CSS variables and
  style attributes at run time), `img-src 'self' data: blob:`, `frame-src 'self' blob:` and
  `worker-src 'self' blob:` (PDF previews from blob URLs), `frame-ancestors 'none'` (so a CV preview
  is shown from `srcdoc` or a blob URL, never by framing an `/api` URL). `Referrer-Policy:
  no-referrer`, since the app links out to job listings.
- `/api` requests may take 300 s (an AI call: 90 s per attempt, two retries), and Docker gives the
  backend 300 s to stop. The backend itself stops within `shutdown.timeout` (120 s, see "Platform"
  → "Shutdown"), so that, not Docker, bounds how long an AI call may still run on shutdown.
- The backend reaches the AI providers through `edge` (the only network with a way out); its
  Alpine nonroot image carries the CA bundle (`ca-certificates`), timezone data (`tzdata`), and
  `poppler-utils` (`pdftotext`).
- Browser tests and demos without an AI key run with `-AiFixtures <folder>`: a committed override
  (`compose.ai-fixtures.yml`) sets `SERVICE_AI_PROVIDER=fake` and mounts the folder read-only at
  `/app/ai-fixtures` (`SERVICE_AI_FIXTURESDIR`), rather than optional variables in `compose.yml`, so
  the normal stack never carries an empty mount or a fake-provider switch.
- Gotenberg is the Chromium-only image `8.40.0-chromium` (no LibreOffice in it at all, rather than the
  full image with the LibreOffice routes off), with JavaScript off, Chromium limited to the request's
  own files (`^file:///tmp/.*`, private IPs denied), no `downloadFrom`, no webhooks, and the
  PDF-engine routes (merge, split, …) off as well. A CV template therefore uploads its CSS, fonts and
  photo with the HTML. Two conversions at a time, 20 queued, 60 s per request, 20 MB per request.
- The backend mounts the whole secrets folder read-only, so an AI key the user adds is there after a
  restart; it can therefore also read `POSTGRES_PASSWORD`. postgres and db-bootstrap get only their
  own keys (compose secrets). On Linux the folder stays mode 700 and `stack.sh` runs the backend as
  the folder's owner instead of `nonroot`.
- The bootstrap sets the owner's password on every start, so a changed `DB_OWNER_PASSWORD` takes
  effect; it keeps the statement out of the server log.
- Hardening: proxy, frontend, backend and db-bootstrap run with a read-only root file system (nginx,
  in the proxy and the frontend, writes only below a `/tmp` tmpfs); every service but postgres drops
  all capabilities; all run with `no-new-privileges`. Long-running services restart unless stopped,
  so the stack comes back after Docker Desktop restarts.
- Built images are named per project (`<project>-<service>`), so secondary stacks never overwrite
  the default stack's images; the scripts build without default provenance attestations, so an
  unchanged image keeps its id and a second `up` leaves running containers alone.
- `compose.ci.yml` supplies throwaway secrets via environment variables instead of host bind mounts,
  the backend image downloads Go modules directly via `go mod download`, and the smoke test runs its
  requests on the stack's edge network. CI job images are pinned to exact versions.

## Web app shell and settings

Code: `service/frontend`; commands, rules and the image in `service/frontend/README.md`; mockup
`docs/mockups/frontend-shell.html`.

**The shell.** A Mantine `AppShell`: header (brand link home, light/dark switch; on a phone a burger
that opens the menu as a panel over the page, inert while closed), the menu generated from the
feature registry and grouped by category (`workspace`, `account`, `system`), the page, and a footer
with the features that are not in the menu (About). `src/app/registry.ts` lists the features; each
exports one manifest (`id`, `titleKey`, `category`, `icon`, `path`, `permission`, `status`, `nav`,
messages, lazy page) and routes, menu, footer, page titles and message namespaces come from it.
Dark is the default scheme; the theme (`src/theme.ts`) holds every colour, font and radius, with
automatic text contrast on. The extension keeps a copy of it (`extension/src/theme.ts`);
`scripts/check-theme-sync.mjs`, run by `scripts/check-structure.sh`, fails while the copy differs
(colour tuples, fonts, radii and the other theme options, the default scheme, and the CSS variables).

**Requests and errors.** Same origin, no credentials of its own (D-19): the backend's local-owner
mode treats the app's requests as the owner's. Every call goes through `call()` on the
`openapi-fetch` client (types generated from the contract, committed, checked in CI) and throws one
`ApiError`: `api` (an answer of the catalogue: HTTP status, `status_code`, `status_name`, `trace_id`),
`http` (an error answer of another shape, e.g. a proxy's 502) or `network` (no answer). Pages show
errors with one `ErrorDisplay`: the text for `status_name` in the interface language and the trace
id with a copy button. A name this build does not know shows a generic text (the backend may add
names before the web app knows them). Queries retry a missing answer or a 5xx twice, never a 4xx;
mutations never retry. `GET /api/v1/me` is the "who am I" hook (`src/shared/auth`); a route whose
permission is `signed-in` shows the error when it answers 401.

**Language.** English and Hungarian (D-12). The owner's saved `locale` wins; while the owner has
saved none (`GET /api/v1/me` `locale_saved: false`), the browser's first language the app speaks
(else English). Saving the profile switches the language at once and sets `<html lang>`. Dates and
numbers go through `Intl` in the interface language.

**Stale build.** A page chunk that fails to load (a tab still running the previous release) reloads
the page once; a flag in `sessionStorage` stops a loop, and a second failure shows the error with a
"reload" button. Nothing reloads on its own otherwise. The image serves hashed assets with a
one-year cache and a 404 when missing (never `index.html`), and `index.html` with `no-cache`.

**Home.** A greeting (with the owner's name once set) and a card per area: Main CV, Import a CV,
Improve my CV, Job listings, Tailored CVs (each "Open …", linking to its page) and Extension
("Pair it in Settings", linking to `/settings`, where the extension is paired: it has no page of
its own). All cards are wired to live routes.

**Settings.**

- *Profile*: display name (required, at most 100 characters, as the API requires) and interface
  language (English, Magyar), saved with `PATCH /api/v1/me`.
- *Browser extension*: the server address the extension needs (`window.location.origin`, with a
  copy button); personal access tokens newest first, a page of 20 at a time with "Load more" (cursor
  paging; loaded pages stay when the next fails). Each shows its name, `cve_` + display prefix,
  created, last used, and Active or Revoked with the date.
- *Create*: a name → `POST /api/v1/tokens`; the answer's secret is shown once in a dialog with a
  warning that it cannot be shown again, a copy button and "I have copied it". The secret lives only
  in that dialog's state: closing it drops it (and the mutation's cache entry, `gcTime: 0`); it never
  reaches the query cache, storage or a log.
- *Revoke*: a confirmation dialog naming the token → `DELETE /api/v1/tokens/{id}`; the list then
  shows it revoked.

**About** (footer link, public): the backend's version, commit, environment, sign-in, owner mode and
whether AI is configured (with the provider) from `GET /api/v1/info`; when it is not, a short hint
that a key file (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` or `GEMINI_API_KEY`) in the stack's secrets
folder and a backend restart turn it on. Also the web app's own version and commit (image build
arguments).

**Tests.** Vitest (84 tests, each well under 2 s): settings flows (token shown once and copied,
revoke with confirmation and its error, paging with the cursor, language switch), error display,
`call()`, stale-build reload, registry → routes and the rendered shell, message parity (en/hu keys and
variables), status names against the catalogue, retries, locale choice and formatting, About with
and without AI, the lint rules and the dev proxy's Origin rule. Playwright (desktop 1280×800 and
phone 390×844) against the real backend: navigation, phone menu, About, not-found, the pairing flow
(create, copy, use the token as the extension would, revoke, refused afterwards) and the profile
language switch; axe with its default rules on every page and dialog opened, in the dark and the
light scheme. Passed against the test stack of `service/frontend/e2e/compose.yml`, against the Vite
dev server, and against the local stack (`scripts/stack.ps1`, with its proxy's Content-Security-Policy;
no violation logged). `e2e/tests/pages.spec.ts` opens every
page of the menu and the footer at both widths in both schemes and checks that its heading shows, it
is no wider than the screen, it logs no console error and throws nothing, and axe passes.

**Design choices:**

- TypeScript 6.0.3, not 7.0: typescript-eslint supports TypeScript only below 6.1 and
  openapi-typescript declares 5.x (an `overrides` entry gives it the project's 6.0.3; generation is
  unchanged).
- A fresh owner is recognised by `locale_saved: false` on `GET /api/v1/me`; until saved, the
  browser's language is shown.
- The last language shown is kept in `localStorage` (`cve.locale`) so a reload does not flash
  English before `/me` answers.
- The language changes when the profile is saved, not when the radio button is clicked.
- The home cards are a static list inside the home feature (`cards.ts`: each card's page and
  status), not manifests in the registry.
- About is `public` and in the footer, not the menu.
- Tokens are a list of cards, not a table, so the same layout works at 390 px.
- The "new token" dialog closes only with its buttons or Escape (not by clicking outside), so the
  secret is not lost by a stray click.
- The dev server and `vite preview` drop the `Origin` header of their own pages when forwarding
  `/api` (the backend refuses state-changing requests from origins it does not know); foreign
  origins pass unchanged and are still refused. Vite's host check keeps other host names out.
- Secondary text (`dimmed`) is one shade stronger than Mantine's default and the brand's dark shades
  are darker, so small text passes 4.5:1 in both schemes; the app respects reduced motion.
- The lint rule against text in JSX checks every JSX attribute except a fixed list that never holds
  text (ids, layout, theme names, routing); strings outside JSX (e.g. a notification's message) are
  not linted and come from `t()` by convention.
- No sign-in flow: a 401 is shown, not refreshed and repeated (login off, D-19).
- Hungarian texts use the informal form, with one word per product term (the glossary in
  `service/frontend/README.md`, "Hungarian texts"): cover letter is *motivációs levél*, a job listing
  is *álláshirdetés*, and AI is *MI*.
- Browser tests run against `service/frontend/e2e/compose.yml` (local-owner suite) and
  `service/frontend/e2e/compose.idp.yml` (OIDC suite in `.github/workflows/ci.yml`), and also pass
  against the full stack in `infra/homelab`.

## Main CV and application profile

Code (D-06 to D-08, D-12, D-18, D-22, D-24): `service/backend/internal/platform/cvdoc` (the document
and its renderers),
`internal/platform/contracts` (the query contract), `internal/platform/money`,
`internal/modules/candidate`; web app `src/features/cv`, `src/features/profile`, `src/shared/money`;
mockup `docs/mockups/cv-editor.html`.

**The one CV document** (`cvdoc.Document`, contract schema `CvDocument`). The main CV and, later,
every tailored CV have this shape; oapi-codegen maps the schema and its parts onto the Go types
(`x-go-type`), so there is one Go type, one schema and one generated TypeScript type.
`schema_version` 1; `basics` (name, headline, email, phone, `location` {address, postal_code, city,
region, country_code}, website, `profiles` [{network, username, url}], summary, `photo_id`);
`work`, `education`, `skills`, `projects`, `certifications`, `languages` (CEFR A1–C2 or `native`),
`awards`, `publications`, `volunteer`, `interests`, `custom_sections` [{id, title, items [{id, title,
subtitle, date (free text), description, highlights}]}]; `layout` {template_id `ats_classic` |
`modern_two_column` | `compact`, section_order, hidden_sections, accent `slate` | `blue` | `teal` |
`green` | `burgundy` | `plum`, photo_visible, page_size `A4` | `Letter`, font_scale `small` | `normal` |
`large`, language (BCP 47)}; optional `labels` (heading overrides per section key, plus `contact`
and `present`). Every list item carries a UUIDv7 `id`, unique in the whole document, so tailoring
can select, reorder and rephrase by id (D-09). Dates are `YYYY-MM` or `YYYY-MM-DD`; a work item
without `end_date` is the current one. Empty strings and absent optional fields mean "not given".
`cvdoc.Normalise` trims, fills defaults and drops section-order entries of sections that do not
exist; `cvdoc.Validate` checks lengths, real dates, end not before start, unique non-nil ids,
http(s) URLs, enums and the BCP 47 tag, as field errors of `VALIDATION_FAILED`
(`/document/work/0/end_date`); the contract states the same limits where it can.

**Rendering** (D-22). `cvdoc.RenderHTML` builds one view of the document (sections in the
layout's order, hidden ones left out, empty ones skipped) and writes it with `html/template` as one
self-contained page: inline CSS, the fonts and the photo as `data:` URIs, no script, nothing loaded
from elsewhere (tested). That page is the web preview and what Gotenberg prints. Templates:
*ATS-classic* (one column, Source Serif 4, real text in reading order, headings as `h2`, highlights
as `ul`), *modern two-column* (Source Sans 3, a header band, a sidebar with contact, skills,
languages and interests), *compact* (Source Sans 3, small type, the sample fits one A4 page).
Print CSS keeps an entry on one page where it fits (`break-inside: avoid`) and a heading with its
first entry. Headings, "present", language levels and employment types come from
`cvdoc/messages/{en,hu,de}.json` in the CV's language (`layout.language`), English for others,
`labels` win. Dates follow the CV's language with CLDR data (go-playground/locales): month names
and the yMMM pattern ("Mar 2021", "2021. márc.", "März 2021"), CLDR medium dates for days; country
names through `golang.org/x/text/language/display`. Accent colours live only in `cvdoc/palette.go`.
The photo shows when `photo_visible` is on and the CV names one.

**PDF** through Gotenberg's Chromium HTML route (`render.gotenbergUrl`, `render.timeout` 45 s):
`index.html` alone (everything inline), paper and margins from the layout and the template (also
as the CSS `@page` rule, preferred), backgrounds printed. Failures are catalogue errors:
`RENDER_UNAVAILABLE` 1201 (503; cannot connect, or Gotenberg busy), `RENDER_FAILED` 1202 (502; an
error answer, or not a PDF), `RENDER_TIMEOUT` 1203 (504); each is logged with its reason (no
content) and counted. **DOCX** is written by cvdoc as Office Open XML (no library): the same view,
so the same content in the same section order, one column for every template (modern's sidebar
sections come in their place in the order), `Title`/`Subtitle`, real `Heading 1` (sections, accent
colour, bottom rule) and `Heading 2` (entries, dates right-aligned on a tab stop), a real bullet
list (numbering part), hyperlinks as relationships, the photo as an inline picture, page size and
margins from the layout. Deterministic bytes for the same document. File names
`<name> - CV.pdf|docx`, cleaned of characters file systems refuse; `Content-Disposition` with an
ASCII `filename` and the exact `filename*`.

**The candidate module** (schema `candidate`; every operation `signed-in`, on the owner's own
data):

- `GET /api/v1/cv`: document, `revision`, `updated_at`, `is_sample`. Before the first save the
  committed fictional sample (`cvdoc/sample.en.json`, revision 0).
- `PUT /api/v1/cv` {revision, document}: the whole document; a revision other than the stored one
  is 409 `CV_REVISION_CONFLICT` (3001, `details.current_revision`). The previous document goes to
  `cv_revision` in the same transaction. `basics.photo_id` must be one of the owner's photos.
- `GET /api/v1/cv/preview?template=&accent=`: `text/html` of the saved CV (the sample before any
  save) with its own CSP (`default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src
  data:; …; sandbox`) and `Cache-Control: no-store`. Overrides apply to this answer only.
- `GET /api/v1/cv/export?format=pdf|docx&template=&accent=`: the file download.
- `GET /api/v1/cv/templates`: ids, message keys of names and descriptions, columns, accents.
- `PUT /api/v1/cv/photo` (multipart, field `file`, ≤ 2 MiB; the module raises the base's body
  limit to 3 MiB for this path): the type is read from the content (JPEG, PNG, WebP; else
  `CV_PHOTO_UNSUPPORTED` 415), over 40 megapixels or 2 MiB is `CV_PHOTO_TOO_LARGE` 413, an
  undecodable image `CV_PHOTO_INVALID` 400. The image is turned upright (EXIF orientation),
  scaled to at most 800 px, flattened on white and re-encoded as JPEG (q 88): nothing of the
  upload's metadata is stored. It goes to the base's blob store (`storage.path`,
  `cv-photos/<owner>/<photo>`), its row to `cv_photo`; the CV names it, `photo_visible` turns on,
  the revision increases (the editor continues with the returned revision). Without a saved CV
  the sample is saved with the photo.
- `DELETE /api/v1/cv/photo`: clears `photo_id` (new revision); nothing to remove is a no-op.
  `GET /api/v1/cv/photo`: the CV's current photo (`private, no-cache`), 404 `CV_PHOTO_NOT_FOUND`.
- `GET /api/v1/cv/revisions` (cursor, newest replaced first: revision number, name, headline,
  template, saved and replaced times) and `POST /api/v1/cv/revisions/{id}/restore` (the current
  version is kept first, so a restore can be undone; 404 `CV_REVISION_NOT_FOUND`).
- `GET /api/v1/profile` / `PUT /api/v1/profile` (below).
- Tables `main_cv` (one row per owner, JSONB document, revision), `cv_revision` (unique
  (owner, revision)), `cv_photo` (retired, never deleted), `application_profile`. The app role
  cannot DELETE any of them (tested). Readers normalise stored documents, so a later
  `schema_version` ships its reader first.
- Audited in each command's transaction: `candidate.cv.save`, `candidate.cv.restore`,
  `candidate.cv.photo.upload`, `candidate.cv.photo.remove` (revision numbers and ids, never the
  document), `candidate.profile.save` (names of the changed fields only). Metrics
  `cvenhanced_candidate_cv_saves_total{kind=edit|restore|photo_upload|photo_remove}`,
  `cvenhanced_candidate_profile_saves_total`, `cvenhanced_cvdoc_render_duration_seconds{format,
  template}`, `cvenhanced_cvdoc_render_failures_total{format,reason}`.

**The query contract** for later modules (`internal/platform/contracts`, provided by
`candidate.Module`, consumed through the composition root; modules never import each other):

```go
type Candidate interface {
	CurrentCV(ctx context.Context, ownerID uuid.UUID) (MainCV, error)               // ErrNoMainCV while nothing is saved
	CVPhoto(ctx context.Context, ownerID, photoID uuid.UUID) (cvdoc.Photo, error)   // ErrPhotoNotFound
	Profile(ctx context.Context, ownerID uuid.UUID) (ProfileView, error)            // the default while nothing is saved
}
type MainCV struct { Document cvdoc.Document; Revision int; UpdatedAt time.Time }
type ProfileView struct { Profile ApplicationProfile; IsDefault bool; UpdatedAt *time.Time }
```

A tailoring slice renders a tailored `cvdoc.Document` with `(*cvdoc.Renderer).HTML/PDF/DOCX` and
the photo from `CVPhoto`.

**Application profile** (D-18; schema `ApplicationProfile`, Go `contracts.ApplicationProfile`):
`contact` {given_name, family_name, email, phone, `address` {street, postal_code, city, region,
country_code}}, `links` {linkedin, github, portfolio, other [{label, url}]}, `work_authorisation`
{authorised_regions [], needs_sponsorship, visa_status}, `salary` {amount: `Money` {amount_minor
(int64), currency (ISO 4217)}, period year|month|hour, negotiable} (absent: not given),
notice_period_days (0–365), notice_period_text, earliest_start (date), `relocation` {willing,
regions []}, remote_preference onsite|hybrid|remote|any, `driving_licence` {has, categories []},
`references` [{name, relation, contact}]. Before the first save `GET` answers a default whose
contact comes from the saved main CV (never from the sample), `is_default: true`. References are
other people's personal data: `ProfileReference` prints redacted through fmt and zap, the audit
record names changed fields only (tested). **Spoken languages are the main CV's `languages`**
(one source of truth); the profile page links there.

**Money** (general rules §5): `Money` {amount_minor, currency} is the one schema, `money.Money` the
one Go type (currency checked against ISO 4217 with `golang.org/x/text/currency`), and
`src/shared/money` the one web input (`MoneyInput`: amount in major units in the interface
language's number format, currency picker) and formatter (`formatMoney`, Intl). Minor-unit digits
come from a fixed ISO 4217 table (2 by default; JPY 0, KWD 3), not from the browser.

**The editor** (`/cv`). Sections are an accordion: Layout (template cards with descriptions,
accent by name with a swatch from the app theme, page size, text size, CV language, photo switch),
Personal details (with the photo: preview, upload, replace, remove), then the CV's sections in
their order, each with move up/down and show/hide buttons in its heading, items as cards with
move up/down/remove buttons (all keyboard reachable), bullet points as an editable list, keywords
as tags, dates as month pickers (Mantine dates, interface language), and "Add a section" for
custom sections. Every edit autosaves 1.2 s after the last change, one save at a time, with the
revision last saved (an edit during a save is saved next); fields the backend would refuse are
marked and nothing is sent until they are fixed; the status badge says saved (with the time),
saving, unsaved, not saved, changed elsewhere, or sample. A 409 stops autosave and offers a reload.
While `is_sample`, a banner explains the sample and offers "Start empty". Desktop (≥ 75em): form
and preview side by side, the preview sticky; phone: Edit and Preview tabs. The preview is the
saved CV's HTML in `<iframe sandbox srcdoc>` (no scripts, opaque origin), refetched for every new
revision and scaled to the pane; "PDF preview" shows the exported PDF from a `blob:` URL in a
dialog. Downloads save pending edits first, then fetch the file and save it under the backend's
name. History (drawer): earlier versions with restore. The home page's Main CV card links here and
shows when the CV was last saved (or that it is still the sample).

**The profile page** (`/profile`): grouped forms (contact, links, work authorisation, salary with
the money input, availability with a date picker, relocation and remote preference, driving
licence, references), each group saying what autofill uses it for; explicit save.

**Design choices:**

- **Every save keeps the previous document** as a revision (as the brief says), also autosaves:
  with a 1.2 s debounce a long editing session leaves many revisions. Coalescing them (e.g. one per
  ten minutes) is a later option; nothing is deleted.
- Item ids are UUIDv7 generated by the client for new items; the backend checks that ids are
  set and unique, not that they are version 7 (imports and AI output get theirs from the backend).
- `profiles` (online profiles in `basics`) have no ids: they are contact data, not content a
  tailored CV selects.
- A custom item's `date` is free text ("2020–2022"), not a CV date.
- `section_order` is lenient: unknown or duplicate keys are dropped, missing sections follow in
  the default order (presentation data, never refused).
- Uploading a photo switches `photo_visible` on; the sample is saved when a photo is uploaded
  before any edit. Photos and revisions are never deleted (retired), so their files grow with use.
- Fonts: Source Sans 3 and Source Serif 4 (SIL OFL 1.1, licences next to the files), Latin and
  Latin Extended subsets, four styles each (≈ 360 KB in the binary; ≈ 220–270 KB inline per
  page). Other scripts fall back to the reader's fonts (Gotenberg's system fonts in PDFs).
- The DOCX names Office's default fonts (Cambria for ATS-classic, Calibri otherwise) instead of
  embedding the web fonts; LibreOffice substitutes metric-compatible Caladea/Carlito (checked
  once by hand with Gotenberg's LibreOffice image, which the stack does not run).
- CV dates: month precision is "MMM y" per CLDR's yMMM for en, hu, de, fr, es, it, nl, pt, pl;
  other languages get ISO `2021-03`. Headings exist for en, hu, de; others use English unless the
  document has `labels`.
- The preview answers `text/html` (not JSON) with its own CSP; the web app fetches it and puts it
  into `srcdoc`, since the proxy forbids framing any answer.
- The profile default splits the CV's name at the last space (family name first for a Hungarian
  CV) and takes the CV's website as the portfolio link.
- The editor offers nine CV languages (en, hu, de, fr, es, it, nl, pt, pl); the API takes any
  BCP 47 tag.
- The accent picker shows a swatch from the app's Mantine palette next to the accent's name (the
  web app may not hold the CV's colours); the preview shows the real colour.

## CV import and improvement suggestions

Candidate module (`service/backend/internal/modules/candidate`: `importing/`, `suggesting/`,
`background.go`, migration `00003_imports_and_suggestions.sql`), web app features `cv-import` and
`cv-suggestions` (D-06, D-09, D-10, D-24; mockup `docs/mockups/cv-import.html`).

**Import** (D-06). `POST /api/v1/cv/imports` takes one file (form field `file`, at most 10 MB =
10 000 000 bytes, so file and form stay under the proxy's 10 MiB; the module raises the base's body
limit to 11 MiB for `/api/v1/cv/imports`). Its type is read from the content, never the name: a PDF
has `%PDF-` in its first kilobyte, a DOCX is a ZIP with `word/document.xml`, a JSON document starts
with an object; anything else is 415 `CV_IMPORT_UNSUPPORTED` (an image, an old `.doc`, an ODT).

- *JSON Resume* (schema v1.0.0): mapped field by field at once, no AI; the import is `ready`.
  `label` is the headline, `certificates` the certifications, a year alone becomes January of it
  (flagged), a language level in words is mapped to CEFR where the meaning is clear ("Fluent" → C1,
  "Native speaker" → native, flagged), numbers where strings belong are read as text. What the CV
  has no place for is flagged `not_imported` (the photo address, references — other people's data,
  the application profile holds them —, a company description, project roles). A document that is
  not JSON or has none of the JSON Resume sections is 422 `CV_IMPORT_UNREADABLE`.
- *PDF*: text through Poppler `pdftotext` (`-q -f 1 -l 30 -enc UTF-8 -nodiag -bbox-layout - -`,
  piped over stdin/stdout with a minimal environment and a 16 MiB stdout cap), keeping column-major
  blocks while dropping microscopic (`< 3.5 pt`) and off-page hidden text used in prompt-injection
  attacks; `github.com/Detective-XH/gopdf` reads `/URI` link annotations and serves as a bare-host
  fallback when `pdftotext` is not installed. *DOCX*: `word/document.xml` read here with
  `encoding/xml` (no library): headers first (each line once), the body, footers; a paragraph per
  line, list paragraphs as `• …`, table cells as paragraphs, text boxes once (the old-reader
  fallback copy skipped), tracked deletions, field codes, and hidden runs (`w:vanish`,
  `w:webHidden`, and `< 3.5 pt` font sizes) left out, hyperlink targets from the relationships;
  parts over 30 MB unpacked are refused (ZIP bombs). Invisible Unicode format/bidi-override and Tags
  (`U+E0000–U+E007F`) smuggling characters are stripped during line cleanup, and untrusted CV text
  is wrapped in a per-request cryptographic XML boundary tag (`<cv_document_<16-hex>>`). The text is
  read during the upload, so a damaged or encrypted file is 422 `CV_IMPORT_UNREADABLE` and one
  without text (a scan; there is no OCR) 422 `CV_IMPORT_NO_TEXT` before anything is stored. Without
  an AI provider the answer is 503 `AI_NOT_CONFIGURED` and nothing is stored. Otherwise the import
  is `pending` and the AI structures the text in the background (below): task
  `candidate.import_structure`, a portable JSON Schema of the CvDocument's content (no ids, no
  layout), the text cut at 60 000 characters (`text_stats.truncated`), instructions to copy word for
  word and ignore embedded document directives.
- **Nothing is invented** (the honesty check). The draft is built from the AI's answer against the
  text, compared after folding case and accents and turning punctuation into spaces, as whole words:
  an employer, school or organisation the text does not name drops its item (a company form the AI
  added or left off, "Kft.", "GmbH", "Inc.", is tolerated); a date whose year is not a word of the
  text is dropped (a job without a start drops), one whose month is not written next to that year
  (as a number or a month name in English, Hungarian or German) is kept and flagged; every number
  of a text (bullet points, summaries, titles) must be a number of the text (`1,200`, `1 200` and
  `1200` alike), else the bullet point is dropped, the summary cleared, an item whose title has an
  invented number dropped; e-mail, phone (its digits on one line) and web addresses (also the
  file's link targets) must be there; skill names, keywords, certificates, awards, publications,
  projects and interests must be in the text; a name that is not is kept and flagged. Texts over
  the CV's limits are shortened (flagged), lists over them cut (flagged). A final pass drops any
  item that would still break `cvdoc.Validate`, so a draft always applies. Every change is a flag
  `{code, action: dropped|kept, path, value}` the review shows; nothing is dropped silently.
- Items get fresh UUIDv7 ids. The layout is the default with the CV's language from the AI.
- `GET /api/v1/cv/imports/{id}`: status, file name and size, `file_available`, `text_stats`
  (characters, words, lines, PDF pages — never the text), the draft, its flags, `duplicates` (draft
  items the main CV already has: what a merge leaves out, computed when asked), the error of a
  failed one, the times. `GET /api/v1/cv/imports`: summaries newest first, cursor paging.
- `POST /api/v1/cv/imports/{id}/apply {mode, revision}`: through the same revision-checked save
  as the editor (`store.Replace`: the previous CV becomes a revision, so restoring it undoes the
  import; another revision than the review showed is 409 `CV_REVISION_CONFLICT`). `replace`: the
  draft's content with the current CV's template, accent, page size, text size, photo, section
  order and labels; the language is the draft's; a draft without a name keeps the CV's name.
  `merge`: the draft's items the CV lacks are added at the end of each section (work by company,
  position and start month; education by institution and area; skills, projects, certifications,
  awards, publications and interests by name, languages by language, volunteering by
  organisation), empty personal details are filled, profiles with a new address added; nothing the
  CV has changes; a full section skips the rest (`skipped`). While nothing is saved, both apply the
  draft alone (the fictional sample is never merged). Only a `ready` import applies (409
  `CV_IMPORT_NOT_READY`), and once (409 `CV_IMPORT_CLOSED`).
- `POST /api/v1/cv/imports/{id}/discard`: retires it (`discarded`); a pending one too, whose result
  is then ignored. Imports are retired, never deleted (the app role cannot DELETE).
- The uploaded file is kept in the blob store (`cv-imports/<owner>/<import>`) for 7 days and then
  deleted by the clean-up job (it is personal data); the import and its draft stay
  (`file_available: false`).

**Improvement suggestions** (D-10). `POST /api/v1/cv/suggestions {locale}` analyses the main CV as
it is now (the sample while nothing is saved).

- *Checks without AI*, in the answer at once: no e-mail, no phone (both writable from the page), no
  city or country, a job or project without bullet points or description, a bullet point over 200
  characters (writable), education or volunteering without dates, dates written both as months
  and as days. They have the same shape as the AI's suggestions (`source: check`).
- *AI* (task `candidate.suggest`, in the background; without a provider `ai_status:
  not_configured` and the run is ready): the CV's texts are sent as a list of `{item_id, section,
  field, context, text}` (headline, summary, positions, descriptions, bullet points; the CV's own
  ids and JSON pointers), with the explanation language (the owner's interface language). The
  answer names a text by item id and field, a `kind` (`weak_verb`, `missing_metric`, `too_long`,
  `vague`, `typo`, `tense`, `duplicate`, `ats_risk`, `other`), a `message_code` the web app
  translates, a proposal and a rationale. Checked: a suggestion about a text the CV does not have
  is left out (`dropped.unknown_field`); the original is always the CV's own text; a proposal equal
  to it, or over the field's limit, is no proposal; **a proposal that brings in a run of digits the
  original does not have, outside a placeholder in square brackets (`[X%]`, `[N]`), is removed**
  (`dropped.new_numbers`) — the advice stays; repeats go; at most 60.
- `GET /api/v1/cv/suggestions/latest` (404 `CV_SUGGESTIONS_NOT_FOUND` before the first).
- `POST …/{id}/items/{n}/accept {text, revision}`: the owner's final text goes into the field
  through the revision-checked save (409 `CV_REVISION_CONFLICT`). The field must still hold the
  text the suggestion was made for (409 `CV_SUGGESTION_OUTDATED`), the text may not keep one of the
  proposal's placeholders (422 `CV_SUGGESTION_PLACEHOLDER`), an empty text removes a bullet point,
  a check without one text field (missing dates, location) is 422 `CV_SUGGESTION_NOT_APPLICABLE`,
  a decided one 409 `CV_SUGGESTION_CLOSED`. `…/dismiss` records the decision; the CV does not
  change.

**Background work** runs inside the candidate module (`background.go`; no separate worker, D-03):
the import and the suggestion workers are woken right after a command stores pending work and look
for leftovers every minute; the file clean-up runs every hour. Each run goes through the base's
`jobs.RunOnce` (span, `cvenhanced_job_runs_total`, logged failure). A worker claims the oldest
pending row with `FOR UPDATE SKIP LOCKED` and a 5-minute lease (`lease_until`, `attempts`), works
outside any transaction (the AI call), and writes its result only while the row is still pending
and the lease still its own; a row claimed three times fails (`INTERNAL`); a claim is given back on
shutdown. So two workers, a second instance or a restart never process one import twice (tested
with three workers on PostgreSQL). The clean-up claims each expired file the same way; a file that
is gone already counts as deleted (tested running four at once and again).

**Errors** (candidate range): `CV_IMPORT_UNSUPPORTED` 3007 (415), `CV_IMPORT_TOO_LARGE` 3008 (413,
`details.max_bytes`), `CV_IMPORT_UNREADABLE` 3009 (422), `CV_IMPORT_NO_TEXT` 3010 (422),
`CV_IMPORT_NOT_FOUND` 3011 (404), `CV_IMPORT_NOT_READY` 3012 (409), `CV_IMPORT_CLOSED` 3013 (409),
`CV_SUGGESTIONS_NOT_FOUND` 3014 (404), `CV_SUGGESTION_CLOSED` 3015 (409), `CV_SUGGESTION_OUTDATED`
3016 (409), `CV_SUGGESTION_PLACEHOLDER` 3017 (422), `CV_SUGGESTION_NOT_APPLICABLE` 3018 (422); the AI
errors 1101–1109 pass through (for an import: its `error`; for an analysis: `ai_error`).

**Audit** (in each command's transaction): `candidate.cv.import.create` (format, size, status,
flag count; never the file name or content), `candidate.cv.import.process` and
`candidate.cv.suggestions.process` (no actor: the service), `candidate.cv.import.apply` (on the main
CV: revisions, the import's id, mode, counts), `candidate.cv.import.discard`,
`candidate.cv.import.file_delete`, `candidate.cv.suggestions.create`,
`candidate.cv.suggestion.accept` (revisions, run, item, field; never the text),
`candidate.cv.suggestion.dismiss`. **Metrics**: `cvenhanced_candidate_imports_total{format,outcome}`,
`…_import_flags_total{code}`, `…_import_files_deleted_total`, `…_suggestion_runs_total{ai}`,
`…_suggestions_total{source,kind}`, `…_suggestion_decisions_total{decision}`, and
`cvenhanced_candidate_cv_saves_total{kind=import_replace|import_merge|suggestion}`.

**Web app.** *Import CV* (`/cv-import`; `?import=<id>` is one import): upload (the size is checked
before sending; the privacy note says what goes to the AI and how long the file stays), the earlier
imports with their status, the reading state (polled every 1.5 s), a failure with its reason, and
the review: the notes (left out / check, why, where, the value), the imported CV and the current
one side by side as outlines (tabs on a phone) with "already in your CV" (merge) and "check this"
marks, the choice "Add what is new" (the default for a saved CV) or "Replace my CV" (the default
for the sample), Apply (then the editor opens with the new CV) and Discard. A conflict reloads the
current CV and says so. *Improve my CV* (`/cv-suggestions`): run an analysis (in the interface
language), the checks, the AI's suggestions grouped by section, each with the text now, the
rationale and an editable proposal; Accept stays off while a placeholder of the proposal is left;
notices for AI not set up (with the About link), AI failed, proposals removed for invented numbers,
and a CV changed since the analysis. Entry points are links only: two home cards and two buttons
next to the editor's History; the features import nothing from each other (the CV's query keys are
shared by prefix, `['candidate', 'cv']`, so an apply or accept makes every page load the CV again).

**Tests.** Go: extraction (a PDF written in the test, the sample CV printed by Gotenberg in
`importing/testdata/sample-cv.pdf` with subset fonts, a DOCX from the CV renderer and a hand-made
one with headers, a table, a text box, a tracked deletion and a hyperlink, damaged and empty files),
the JSON Resume mapping, adversarial AI answers against the honesty check (invented employer,
school, years, months, numbers, contact details, skills, certificates, names), replace and merge
rules, the digit rule, the checks, accepting; handler tests (upload types and limits with nothing
stored on refusal, the pending → ready flow through the worker, a failed AI, discard while pending,
a stale claim's result not written, the 7-day clean-up run four times at once, listing and owner
scoping, suggestions with and without AI, every error), PostgreSQL integration (replace keeps a
revision, audit rows without personal data, three workers on five imports, the clean-up at once
twice, no DELETE for the app role). Vitest: the review (notes, marks, merge with the shown revision,
replace, conflict, pending, failed, retired, discard), upload (size check, multipart, AI not set
up), the list, the suggestions page (run, placeholders, accept, dismiss, notices, decided). Playwright
(desktop and phone, axe in both schemes): a PDF printed by the stack imported and reviewed on the
fake AI (the invented job left out) and replacing the CV (the old one in the history); a JSON Resume
merged on a phone; an analysis whose placeholder is filled and accepted (the preview shows it), one
dismissed. AI fixtures `e2e/ai-fixtures/candidate.import_structure.json` and `candidate.suggest.json`.

**Design choices:**

- **Background processing, not a synchronous call**: the upload answers at once (`pending`) and
  the page polls; an AI call can take minutes with retries, longer than a request should hold. The
  base's `jobs.Module` is not used: the module runs its own loops (with the base's `jobs.RunOnce`),
  so the composition root needs no change and no other module's jobs can be registered twice.
- The text is extracted twice (at the upload, to refuse bad files at once, and by the worker from
  the stored file), so the text itself is never stored, only its statistics.
- The check also covers what the brief did not list but is as easily invented: contact details,
  skills, keywords, certificate, award, publication, project and interest names. Positions, degrees
  and bullet wording are not compared (the AI may join lines), only their numbers.
- A date whose year is in the text but whose month is not written next to it is kept and flagged
  (a CV often gives years only; the AI is told to write January then), not dropped.
- A JSON Resume language without a clear level is left out (flagged), as the CV needs a level.
- Merge keys compare after folding case, accents and punctuation; work compares the start month.
  While nothing is saved, merge equals replace (the sample is fictional and never mixed in).
- Replace keeps the CV's presentation, photo and labels; only the content and its language change.
- The suggestion checks' thresholds: a bullet point over 200 characters is long; education and
  volunteering need a date, jobs always have one (the CV requires a start).
- An accepted suggestion with an empty text removes the bullet point (for "repeated" ones).
- The first AI suggestions wait for "Analyse"; nothing runs on its own after a save.
- The import page is two menu entries ("Import CV", "Improve CV") plus home cards; the editor
  links to both.

**From the owner's LinkedIn profile** (D-06, D-30). The browser extension reads the owner's own
profile in the browser
(section "Browser extension" → "Importing the owner's profile") and sends what it read;
`POST /api/v1/cv/imports/profile` (slice `commands/createprofileimport`, mapping
`importing/profile.go`) takes exactly the extension's `ProfileCapture` (the contract mirrors it:
`ProfileCapture*` schemas, closed objects, every limit) and stores an import with `format:
linkedin_profile`, `status: ready` at once: the draft is built **without AI**, through the same
builder and final check (`settle`) as a JSON Resume, so it always applies.

- *Positions* become work entries, one per position (several positions LinkedIn groups under one
  company arrive one by one, each with the company); their description lines become the bullet
  points, a leading bullet sign (`•`, `·`, `-`, `–`, `*`, …) removed; the place stays as written.
  An employment type in words is mapped to the CV's value in English, Hungarian and German
  ("Full-time", "Teljes munkaidős", "Vollzeit" → `full_time`; part-time, contract, freelance,
  internship, apprenticeship, temporary likewise); a type the CV has no value for
  ("Self-employed", "Seasonal") is left out and flagged `not_imported`.
- *Dates* are `YYYY-MM` or `YYYY` as the extension read them, or a month (a name or its
  abbreviation in English, Hungarian or German, or a number) and a year in any order ("Mar
  2021", "2021. márc.", "März 2021", "03/2021"). A year alone is January of it, kept and flagged
  `date_month_unverified` (as for a JSON Resume). An end of "Present", "Now", "jelenleg",
  "napjainkig", "heute", "bis heute", "aktuell" (or none) is the current position. A date that
  is none of these is flagged `invalid_value`; a position without a readable start is left out
  (the CV needs one), an end before its start dropped.
- *Skills* become one skill group named as the CV's own heading of the section ("Skills"), its
  keywords the skills (at most 50, the CV's limit; the rest flagged `limit_exceeded`).
- *Languages*: LinkedIn's five levels in English, Hungarian and German map to CEFR — native or
  bilingual → `native`, full professional ("Teljes körű szakmai", "Verhandlungssicher") → C1,
  professional working ("Szakmai munkavégzéshez", "Fließend") → B2, limited working
  ("Korlátozott", "Gute Kenntnisse") → B1, elementary ("Alapfokú", "Grundkenntnisse") → A2 —
  each kept and flagged `level_mapped` ("check it"); then the words a JSON Resume uses; a
  language without a level the import can tell is left out and flagged `invalid_value`.
- *Education*: school, degree (`study_type`), field (`area`), grade (`score`), dates, description
  lines as bullet points. *Certifications*: name, issuer, issue date, credential address.
  *Projects*: name, dates, address, description lines as bullet points.
- *The top of the profile*: name, headline, About as the summary; the place split into city,
  region and country when its last part names a country in English, Hungarian or German
  ("Szeged, Csongrád-Csanád, Magyarország" → Szeged, Csongrád-Csanád, HU); the profile's address
  becomes an online profile (network "LinkedIn", the public name as the username).
- A capture with nothing a CV could take (no name, headline or summary and no entry left) is 422
  `CV_IMPORT_PROFILE_EMPTY` (3019) and nothing is stored. The body is capped at 1 MiB
  (`ProfileImportBodyLimit`, the longer prefix wins over the 11 MiB of file uploads); over it
  413 `PAYLOAD_TOO_LARGE`.
- **There is no file**: `file_name` is the profile's address without the scheme
  (`www.linkedin.com/in/alex-example`), `file_size` 0, `file_available` false; the row's
  `blob_key` (required and unique) is `profile-imports/<owner>/<import>`, which names no blob, and
  `file_deleted_at` is the creation time, so the file clean-up never looks at it. No migration.
- Reviewed and applied like any import (`getCvImport`, `applyCvImport`: replace or merge, the
  previous CV kept as a revision, `CV_REVISION_CONFLICT`, `CV_IMPORT_CLOSED`, discard).
- Audited as `candidate.cv.import.create` with the format, status, flag count, the sections read
  and the number of entries per section, never the profile's content. Counted in
  `cvenhanced_candidate_imports_total{format="linkedin_profile",outcome}` (`ready`, `empty`) and
  `…_import_flags_total{code}`.
- *Web app* (`cv-import`): the list and the review name the source with a badge "From LinkedIn
  profile" ("LinkedIn-profilból"), the list says "Sent by the browser extension" with the time, the
  review shows the profile's address instead of a file's name and size, no "the file has been
  deleted" note, and the notes start with the profile's own sentence (no AI was involved).
- Tests: the mapping (every section, grouped positions, dates in en/hu/de and the present words,
  CEFR levels in en/hu/de and unknown ones, employment types, places, the skill group's limit,
  nothing to import), handler tests (created ready with its flags, listed, merged into a saved CV,
  replacing the sample, audit without personal data, metrics; refusals: another site, a page that
  is no profile, unknown keys, `null`, an unknown section, a position without start, too many
  lines, nothing to import, over the body limit, no identity), PostgreSQL (stored without a file,
  left alone by the clean-up a week later, merged with a revision kept, audit rows), Vitest of the
  web app's list and review.

**Design choices:**

- **A new `format` value, not a new field**: `CvImportFormat` gains `linkedin_profile` (an
  additive enum value) rather than a separate "source", so the list, the review and the stored
  rows need no other change. The web app names the site in this one label, as the brief asks
  (D-28's reading covers the owner's own profile).
- **No stored copy of the capture**: only the draft and its flags are kept (as for a PDF, whose
  text is never stored).
- **The draft's CV language is English** (the default): the profile does not say which language
  its texts are in (its page's language is the interface's). Replace therefore sets the CV's
  language to English; merge keeps the CV's. The editor's Layout changes it.
- **One date of a school is its end** (the extension sends it so): profiles show a single year
  for when the studies ended.
- **The year-only month flag** stays for profile dates too ("2014" → 2014-01, check it): the CV
  stores months.
- **The skill group's name** is the CV's English heading ("Skills"); in a Hungarian CV the owner
  renames it. A merge into a CV that already has a group of that name leaves the profile's group
  out (merge compares skills by name, as for every import).

## Job listings and application tracker

Module `jobs` (`service/backend/internal/modules/jobs`), web app feature `jobs`
(`service/frontend/src/features/jobs`), A-02, D-10, D-13; mockup `docs/mockups/jobs.html`.

**A listing** is what the owner applies to: its page (`url`, `canonical_url`), `source` (the
extension's site key, `generic`, or `manual`), how it was found (`detection`: `site`, `json_ld`,
`heuristic`, `manual`) and how sure (`confidence`, 0–1), title, company, location, employment type
(free text: schema.org values lower-cased or the page's own words), workplace (`onsite`, `hybrid`,
`remote`), salary as written, the description (plain text, at most 60 000 characters), the sections
`requirements`, `nice_to_have`, `responsibilities`, `benefits` (≤ 100 items of ≤ 2 000 characters),
`extra_info` (≤ 50 `{label, value}`, labels stored verbatim, e.g. JSON-LD's `validThrough`), language
(BCP 47), `posted_at`, `apply_url`, `captured_at`; and the tracker: `status` (`saved`, `applied`,
`interviewing`, `offer`, `rejected`, `withdrawn`, `archived`), the status history (every change with
when it happened and when it was recorded, kept forever), `applied_at`, the owner's `notes` (≤ 20 000)
and a `deadline` (a date). Tables `jobs.listing` and `jobs.listing_status_change`; the app role may
not delete from either: a listing is archived, never deleted.

**Endpoints** (`x-permission: signed-in`, all scoped to the owner; another owner's listing is 404):

| Operation | What |
|---|---|
| `POST /api/v1/jobs/listings` (`createListing`) | Saves a `ListingCapture`, exactly the extension's shape (`extension/src/shared/listing.ts`: fields, enums, `LISTING_LIMITS`, the checks of `parseListingCapture`; optional fields left out, never `null`; unknown keys refused; text cleaned as the extension cleans it, in UTF-16 units). 201 `{created: true, listing}`; a capture of a page already saved is merged and answered 200 `{created: false, listing}` |
| `POST /api/v1/jobs/listings/manual` (`createManualListing`) | The web app's "Add listing": title, company, text (all required), address and the other fields optional. Source and detection `manual`, confidence 1. An address already saved: 409 `LISTING_ALREADY_SAVED` with `details.listing_id` |
| `GET /api/v1/jobs/listings` (`listListings`) | Summaries, newest first (created, id), cursor paging; `status` (repeatable) and `q` (every word in title or company, case- and accent-insensitive through the base's `textsearch`, matched on a folded `search_text` column) |
| `GET /api/v1/jobs/listings/lookup?url=&canonical_url=` (`lookupListing`) | The listing saved from a page (compared like the deduplication), for the extension's "already saved/applied"; always 200, `listing` left out when none |
| `GET /api/v1/jobs/listings/{id}` (`getListing`) | Everything, with the status history oldest first |
| `PATCH /api/v1/jobs/listings/{id}` (`updateListing`) | Edit fields, sections, notes, deadline; `""` clears an optional text; 204 |
| `POST /api/v1/jobs/listings/{id}/status` (`changeListingStatus`) | `{status, at?, restore?}`; 204 |
| `POST /api/v1/jobs/listings/{id}/refine` (`refineListing`) | AI extraction on the stored description; 200 `{changed_fields, dropped}` |
| `POST /api/v1/jobs/extract` (`extractListing`) | `{url?, page_title?, page_text, html_lang?, partial?}` → `{listing, dropped}`; stores nothing |

The reminder settings (`GET`/`PUT /api/v1/jobs/reminder-settings`) and the reminder job that turns
deadlines and applications into inbox notifications are in "Reminders and inbox" below; a deadline
change and a status change wake that job.

**Deduplication.** A page is identified by its address key: host in lower case without a default
port, path without a trailing slash, query without tracking parameters (`utm_*`, `gclid`, `fbclid`,
`msclkid`, `trk`, `refId`, `trackingId`, …) and sorted, no fragment, http and https alike. A capture
matches a saved listing when its canonical key or address key equals either key of the listing; one
owner has at most one listing per dedupe key (canonical, else address: a partial unique index), and
two simultaneous captures of one page leave one listing (the loser of the insert retries and merges).

**Merge rules** (mirroring the extension's `mergeDrafts`): of two texts the longer wins and an empty
one never replaces a value; of two lists the longer wins; extra facts with a new label (ignoring
case) are added; a missing canonical address, workplace, language or posting date is filled; a higher
confidence brings its detection method; `generic` becomes the site's key; a manual listing keeps
`manual`. **A field the owner edited (PATCH) is never overwritten by a capture** (`edited_fields`).
A capture that adds nothing writes nothing (no audit record).

**Tracker.** Any status may follow any other; an archived listing leaves `archived` only with
`restore: true` (else 409 `LISTING_ARCHIVED`). The same status again changes nothing. `at` (default
now) may lie in the past but not more than 5 minutes in the future; moving to `applied` sets
`applied_at` to it. Saving a listing records the first history entry (`null` → `saved`).

**AI extraction** (task `jobs.extract`, D-02: the text goes to the configured provider; without one
503 `AI_NOT_CONFIGURED`). A portable JSON Schema asks for `is_job_listing`, `confidence`, the one-line
fields, the four sections, `extra_info` and the language; limits are hints only, the answer is cleaned
and capped afterwards. **Nothing is invented:** every list item and every extra fact's value must
appear in the text (compared after folding case and accents and turning punctuation runs into spaces,
as whole words); a title, company, location or salary that the page's title and text do not contain is
dropped too. Dropped items are counted per section in `dropped` (and `dropped.fields`), never hidden.
With `partial` (what the extension detected), a site extractor's or JSON-LD's one-line fields win over
the AI's, a section the AI found replaces the detected one, extra facts are joined, and the
description, posting date, apply address, source, detection and capture time are the detector's.
When the request names `url`, the answer's `listing` is a complete `ListingCapture` that
`createListing` accepts unchanged. Refine applies the same reading to a saved listing: found sections
replace the stored ones, new facts are added, empty fields are filled; the AI is asked outside the
transaction so no row stays locked while it answers. **`extractListing` is the deliberate exception
to "POST changes data"**: it is a query (`queries/extractlisting`, `cqrs.Query`) sent as POST because
its input (up to 60 000 characters) is too large for a GET.

**Errors** (4000–4999): `LISTING_NOT_FOUND` 4001 (404), `LISTING_ARCHIVED` 4002 (409),
`LISTING_ALREADY_SAVED` 4003 (409, `details.listing_id`), `LISTING_TEXT_TOO_LONG` 4004 (413,
`details.field`, `details.max_chars`), `LISTING_TEXT_MISSING` 4005 (422, refine without a
description); the AI errors 1101–1109 pass through. The module's routes accept bodies up to 4 MiB
(`/api/v1/jobs/`): a capture at the extension's limits can exceed the default 1 MiB.

**Audit** (in each command's transaction, actor = the owner): `jobs.listing.create`,
`jobs.listing.merge`, `jobs.listing.update`, `jobs.listing.status`, `jobs.listing.refine`. The
records name the listing (source, address, title, company, status) and the changed fields, never the
description, sections or notes.

**Metrics**: `cvenhanced_jobs_listings_captured_total{source,created}`,
`cvenhanced_jobs_extractions_total{outcome}` (`ok`, `dropped`, `not_configured`, `failed`; extract and
refine), `cvenhanced_jobs_extraction_items_dropped_total`,
`cvenhanced_jobs_status_changes_total{from,to}`.

**Read contract for tailoring** (modules never import each other): `jobs.Wiring.Listings` is a
`*contract.Reader` (package `internal/modules/jobs/contract`), provided to fx by `jobs.Module`, with

```go
func (r *Reader) Listing(ctx context.Context, ownerID, listingID uuid.UUID) (contract.Listing, error)
```

`contract.Listing` holds `ID`, `Title`, `Company`, `Location`, `EmploymentType`, `WorkplaceType`,
`SalaryText`, `DescriptionText`, `Requirements`, `NiceToHave`, `Responsibilities`, `Benefits`,
`ExtraInfo` (`[]{Label, Value}`), `Language`, `URL`, `ApplyURL`, `Status` (lists never nil). A listing
that is not the owner's answers the catalogue error `LISTING_NOT_FOUND` (`*apierrors.Error`), which a
slice may return as it is. The tailoring module declares its own port; `internal/app` adapts the
reader to it (only `internal/app` imports `jobs/contract`).

**Web app** (`/jobs`, one registry route; the address chooses the page: `?listing=<id>`, `?new=1`,
`?view=board`, `?tab=<status|active|all>`, `?q=`). The list has status tabs (Active = every status
but archived; each status; All) and a search (debounced, in the address), pages of 20 with "Load
more". The board has a column per active status; a card moves with its "Move" menu (Enter or Space
opens it, the arrow keys choose, Enter moves; no drag and drop); archived listings are only in the
list's Archived tab. A listing shows its sections, more information, the description (folded),
details (a link to the page by its host name, apply link, employment, workplace, salary, language,
posted, saved, how it was found), the status control (new status and an optional date; an archived
listing offers only "Restore"), the deadline, notes, the status history as a timeline, "Edit" (a
dialog with every field; lists one per line, facts as `label: value`) and "Refine with AI". "Add
listing" takes the text and the address first, "Extract with AI" fills the other fields (what was
dropped is said), the owner checks and saves; a 409 links the listing already saved. AI errors show
the catalogue text; `AI_NOT_CONFIGURED` gets its own notice linking to About. Status colours are
theme colour names; the badge text always names the status. Dates go through `Intl` (a deadline is a
calendar date, shown in UTC so it never shifts a day). The home card "Job listings" is ready and
links here.

**The tailoring slot.** The listing page renders the slot `jobs.listing.actions`
(`src/shared/registry/slots.ts`): a feature contributes a component (`{listingId, listingTitle}`)
through `slots` in its manifest, `App` provides every manifest's contributions (`SlotProvider`), and
the jobs feature never imports it. The tailoring feature fills it with "Tailor CV" (see "Tailoring,
match analysis and cover letters"); the "Tailor CV — coming soon" card the jobs feature shows for an
empty slot no longer appears in the app.

**Tests.** Go: unit (text cleaning against the extension's cases, addresses and keys, the capture
checks, merge rules, status transitions, edits, the extraction check that drops invented items,
schema portability, the gateway with the fake), handler tests on the in-memory store (the
extension's capture fixture `testdata/capture.json` accepted as is, every route 401 without an
identity, 400/409/413/422 answers, lookup, paging, search, owner scoping, AI through `aitest`,
metrics, audit), integration on PostgreSQL (migrations, the whole flow with audit rows and history,
no DELETE for the app role, keyset paging with equal times, six concurrent captures of one page).
Vitest: list, tabs, search, paging, board with keyboard moves, detail (sections, history, slot,
contributions, status with date, restore, notes, deadline, refine, AI not configured, edit), add
(validation, manual save, AI extraction, 409 link), form helpers. Playwright (desktop and phone, axe
on every page, dialog and menu): add by hand and move through the tracker with archive and restore,
board moves by keyboard, accent-insensitive search, AI extraction and refine on the fake provider
(with `e2e/ai-fixtures`; a stack without AI checks the "not set up" notice instead), the extension's
capture with a token (created, merged, looked up).

**Design choices:**

- `extractListing` takes an optional `url` (the brief listed it as required): the web app's paste flow
  may not know the page. Its answer is `ExtractedListing`, the `ListingCapture` fields with `url`
  optional; with a `url` it is a complete capture.
- The found-in-text check applies to every list section and to extra facts' values, not only to
  requirements; one-line fields the text does not contain are dropped and named. Employment type,
  workplace and language are classifications and are not checked against the text.
- `createManualListing` accepts the sections and other fields as well (after "Extract with AI" the
  owner saves what the AI found); title, company and text are required.
- A manual listing with an address already saved is refused (409 with the saved listing's id), not
  merged: the owner decides.
- Fields the owner edits are protected from later captures; notes and deadline need no protection
  (captures never touch them).
- `captured_at` stays the first capture's time; a merge does not change it.
- Same-status changes are no-ops (204, no history entry, no audit record); `at` may be up to 5
  minutes in the future (clock skew), never more.
- PATCH and the status change answer 204 (the client reads the listing again); refine answers what
  changed and what was dropped.
- The list's default tab is Active (every status but archived); the board has no archived column.
- Sub-pages are search parameters of `/jobs` (the registry gives a feature one route; nested routes
  would need a change to the shell).
- Job sites are not named in the web app: a listing's page is shown by its host name.
- No CHECK constraints on the status or workplace columns (a new value would need a contract
  migration to widen them); the service validates them.

## Reminders and inbox

In the jobs module (D-30, D-31): the reminder settings and the reminder job
(`commands/createreminders`, `commands/saveremindersettings`, `queries/getremindersettings`,
`domain/reminders.go`, migration `00003_reminders.sql`); module `inbox`
(`service/backend/internal/modules/inbox`, error range 7000–7999, API tag `inbox`) with the routes
of the in-app inbox; the composition root's wiring of `internal/infra/notifications`
(`notifications.Module`); in the web app the bell in the shell's header (slot `shell.header`), the
feature `inbox` (`service/frontend/src/features/inbox`) and the "Reminders" card of Settings
(`src/features/settings/RemindersSection.tsx`); mockup `docs/mockups/inbox.html`.

**In-app inbox** (general rules §11). `internal/infra/notifications` is the
one notify API: a producer calls `Notify` inside its own command's transaction, so a rolled-back
command notifies nobody and a committed one always does; the inbox rows are the base's tables
(`notification`, `notification_delivery`, `notification_preference` in the schema `public`, migration
source `notifications`, version table `goose_notifications`). `internal/app` registers
`notifications.Module` once, with every producer's types (today `jobs.NotificationTypes`), and **no
`Sender`**: the base's documented inbox-only mode, in which `Notify` writes the inbox row only and the
outbox stays empty. The base's delivery job is therefore not run (`jobs.Module` is not registered; the
modules run their own loops). An external channel (e-mail, push) later is a `Sender` registered with
`notifications.AsSender`, a route for the owner's per-type preferences over `Inbox.Preferences` /
`SetPreference`, the base's delivery job run once, and the channel's text written from the same message
files (general rules §12) — no change to the producers.

**Notifications carry a type and parameters, never text.** The base needs a non-empty title; the
type code stands in for it and the body is empty. The web app writes every text itself from the type
and the parameters, in the interface language. Types (only ever added; a client shows a general text
for one it does not know):

| Type | Parameters (`data`, `InboxNotificationParams`) | Link |
|---|---|---|
| `jobs.reminder.deadline` | `listing_id`, `title`, `company` (as when it was made), `deadline` (date), `days` (days left; 0 = today) | `/jobs?listing=<id>` |
| `jobs.reminder.follow_up` | `listing_id`, `title`, `company`, `applied_on` (date, in the owner's zone), `days` (days since applying) | `/jobs?listing=<id>` |

**When a reminder comes** (`domain.DueReminders`, pure, table-tested):

- *Deadline*: only for a listing that is still `saved` (not applied yet) and has a deadline that is
  today or later. Of the owner's `deadline_days_before` (default 3, 1 and 0 = on the day), the nearest
  one that has come is due: on 3 days before, "in 3 days"; on 2 days before still that one (nothing
  new); on 1 day before, "tomorrow"; on the day, "today". A reminder that was due while the service did
  not run (the PC was off), or before the deadline was set, comes at the next run with the days really
  left ("in 2 days"); only the latest one, never every missed one.
- *Follow-up*: only while the listing is `applied`: `follow_up_after_days` (default 7; `null` for none)
  after the day of applying in the owner's zone, once (also when the service runs only later).
- Archived, withdrawn, rejected, interviewing and offer listings get none; reminders switched off give
  none (the inbox keeps the earlier ones).

**Once per listing, kind and due day.** `jobs.reminder` records every reminder created with the
unique key (listing, kind, due day) — `INSERT … ON CONFLICT DO NOTHING` — and its notification uses the
same key as its dedupe key (`jobs.reminder:<listing>:<kind>:<due day>`), so neither the module nor the
inbox ever gets one twice. A changed deadline may create a reminder for the new date, never one for a
day that had one: moved from the 15th to the 20th on the 13th (after the three-day one), the 17th, 19th
and 20th come; moved from the 15th to the 17th on the 14th, the new three-day reminder falls on the
14th, which had the old one-day one, so that day has one.

**Time zone.** The owner's IANA zone (`time_zone`, default `Europe/Budapest`) decides "today"; days are
calendar days in that zone, so a change to or from summer time never moves a reminder (tested on the
nights of the European changes, in New York, Kathmandu (+05:45) and Kiritimati (+14)). Deadlines and
due days are dates; timestamps are stored in UTC. The zone database is inside the binary
(`time/tzdata`), so the binary does not depend on host zoneinfo. A zone the database does not have (or
`Local`) is refused on save.

**The job** (`commands/createreminders`, in the service's process; general rules §7). It runs 20 s after
start, then every `jobs.reminders.interval` (default 5 min, at least 1 s; `SERVICE_JOBS_REMINDERS_INTERVAL`),
and at once when a deadline, a status or the reminder settings change (those commands wake it). A run
reads the candidates (saved listings with a deadline from yesterday in UTC on, applied listings), skips
those whose due reminders exist already, and for each other one opens a transaction that claims the
listing with `FOR UPDATE SKIP LOCKED` (a listing another run or a command holds is skipped, not waited
for; the next run takes it), reads it and the settings again under that lock, records each due
reminder, notifies, records the notification's id and writes the audit record
`jobs.reminder.create` (no actor: the service made it). A listing that fails does not stop the others.
Two runs at once, two instances or the previous release next to this one never repeat a reminder
(tested: three runs at once on five listings, a locked listing, repeated runs). Each run goes through
the base's `jobs.RunOnce` (span `job jobs.create_reminders`, `cvenhanced_job_runs_total`,
`cvenhanced_job_duration_seconds`); on shutdown the loop stops between listings.

**Endpoints** (`x-permission: signed-in`, the owner's own data):

| Operation | What |
|---|---|
| `GET /api/v1/jobs/reminder-settings` (`getReminderSettings`) | `{enabled, deadline_days_before, follow_up_after_days, time_zone}`; the defaults (on, `[3, 1, 0]`, 7, `Europe/Budapest`) while none are saved |
| `PUT /api/v1/jobs/reminder-settings` (`saveReminderSettings`) | The whole settings: `deadline_days_before` at most 3 different values 0–30 (stored largest first), `follow_up_after_days` 1–60 or `null`, `time_zone` an IANA name (`VALIDATION_FAILED` on the field otherwise); 204. Audited as `jobs.reminder_settings.update` (before and after); the same settings again change nothing |
| `GET /api/v1/inbox` (`listInbox`) | Newest first (by id, a UUIDv7), cursor paging; `unread=true` keeps the unread ones. Items `{id, type, params, link, created_at, read_at}` |
| `GET /api/v1/inbox/unread-count` (`getInboxUnreadCount`) | `{count}` |
| `POST /api/v1/inbox/{id}/read` (`markNotificationRead`) | 204; read already: 204, unchanged; another owner's or unknown: 404 `NOTIFICATION_NOT_FOUND` (7001). Audited as `inbox.notification.read` when it changed |
| `POST /api/v1/inbox/read-all` (`markAllNotificationsRead`) | 204. Audited as `inbox.notification.read_all` (how many) when it changed any |

**What the base's inbox does not have** (candidates for a later base change, promotion rule: only when
a second project needs them): an unread-only list, looking up one notification (its `MarkRead` cannot
tell "read already" from "not yours"), archive or dismiss, and retention. The inbox module reads the
base's documented columns, read only, for the first two (`store/postgres.go`); every write and the
count go through the base's `Inbox`. Archive and dismiss are not built.

**Storage** (schema `jobs`, migration `00003_reminders.sql`, expand-only; the app role may not delete):
`jobs.reminder_settings` (one row per owner) and `jobs.reminder` (owner, listing, kind, due day, days,
deadline or day of applying, the notification's id, created; unique on listing, kind and due day).

**Metrics**: `cvenhanced_jobs_reminders_created_total{kind}` (`deadline`, `follow_up`), the base's
`cvenhanced_notifications_created_total{type}`, and the job's `cvenhanced_job_runs_total{job,result}` and
`cvenhanced_job_duration_seconds{job,result}`. No gauge of unread notifications.

**Web app.** *The bell* (feature `inbox`, slot `shell.header` of `AppLayout`, so the shell never imports
the feature): an icon link to `/inbox` with the unread count on it (`99+` above 99, the number hidden
from screen readers) and a name that says it ("Inbox: 2 unread notifications"); the count is asked
again every 60 s and whenever the tab gets the focus (no websocket). *The inbox* (`/inbox`, menu
"Inbox", category Account; `?filter=unread`): all or only the unread notifications, 20 per page with
"Load more", newest first; each with an icon by type, its text written from the type and parameters
(deadline today / tomorrow / in N days with the date as a calendar date; follow-up after N days; a
listing without a title or company; a general text for an unknown type), when it came, an "Unread"
badge (not only bold), "Mark as read", and a link to its listing that marks it read; "Mark all as
read"; a link to the settings. *Settings → Reminders*: on/off; the days before a deadline as
checkboxes (on the day, 1, 2, 3, 5, 7, 14 days, and any other saved day), at most three (the others are
disabled while three are chosen); the follow-up with its days (1–60); the time zone from
`Intl.supportedValuesOf('timeZone')` (plus UTC and the saved one), searchable, with "Use this browser's
time zone" when it differs. Texts in en and hu (glossary in `service/frontend/README.md`).

**Tests.** Go: unit (the date in a zone across both summer-time changes and in far zones, calendar
days, deadline and follow-up rules, statuses, the keys over twenty days with deadline edits and an
archive, settings checks, notification types); handler tests on the in-memory stores (settings
defaults, save and normalise, audit before/after and none for the same settings, every refusal, 401 on
every route; the job: one notification with type, title, link, parameters and dedupe key after two
runs, the metric, closed listings and switched-off reminders, the follow-up, a deadline change waking
the job; the inbox: paging with the cursor, the unread filter, unknown parameters left out, read and
read all with audit, 404 for another owner's, failures without leaking the cause); PostgreSQL
integration (three runs at once and twice more on five listings → five notifications, each recorded
with its notification and audited, no outbox rows; deadline edits day by day; the follow-up in the
owner's zone; a locked listing skipped, then taken; Notify rolled back with its command; the settings
and no DELETE; the inbox over the base's real tables); the whole app (the tables and version table, a
rolled-back Notify, a deadline set to tomorrow in the inbox at once, read, metrics). Vitest: the bell
(count, none, 99+, focus, every minute, an error), the inbox (every kind of text in en and hu, mark
read, mark all read, the unread filter, opening the listing, paging, empty), the settings card (save,
limits, off, the browser's zone, a saved other day). Playwright (desktop and phone, axe): a listing with
a deadline tomorrow saved through the API → the bell shows 1 → the inbox → its link opens the listing
and the bell clears; the reminder settings saved and read back after a reload.

**Design choices:**

- **No Sender at all** rather than a no-op one: the base's inbox-only mode needs none, and a registered
  no-op channel would be a channel the owner could switch on that queues outbox rows nobody delivers.
- **Catch-up**: a reminder missed while the service was off (or due before the deadline was set) comes
  at the next run, with the days really left; only the latest one. Without it, a PC that was off on the
  day would never remind.
- **The idempotency key's "due date" is the day the reminder is for** (deadline minus the days before,
  or applying plus the follow-up days), not the deadline: at most one reminder of a kind per listing and
  day, also when a deadline edit makes two fall on one day. A changed follow-up setting can create a
  second follow-up for its new day.
- **Defaults**: reminders on, 3 and 1 days before and on the day (`[3, 1, 0]`, the brief's three, which
  is also the limit), a follow-up after 7 days, `Europe/Budapest`. The settings' time zone is not
  guessed from the browser; the card offers the browser's zone with one click.
- **Kicks**: a deadline change, a status change and a settings save wake the job, so a reminder they
  make due comes at once; the interval (5 min) catches the day changing. The browser test needs no
  test-only trigger: setting the deadline wakes the job. `jobs.reminders.interval` can be shortened for
  tests (`SERVICE_JOBS_REMINDERS_INTERVAL`, at least 1 s); there is no "run now" endpoint.
- **Reading a notification is audited** (`inbox.notification.read`, `…read_all`), as every change in this
  project, although the base's own design leaves marking read unaudited.
- **Parameters are a snapshot**: a notification keeps the listing's title and company of when it was
  made; renaming the listing later does not change it.
- **The inbox module owns no schema and no migration**: its data are the base's tables. The unread-only
  list and the "is it yours" check are read-only queries over the base's columns (see above), not a
  copy of the base's data.
- The bell is an icon link to the inbox page rather than a drawer: one place for the list on a phone
  and a desktop, and the page has the room for paging and the filter.
- The inbox is a menu entry in the Account category, besides the bell.
- Archive/dismiss are not offered (the base has neither); "Mark as read" is the only state.

## Tailoring, match analysis and cover letters

Module `tailoring` (`service/backend/internal/modules/tailoring`), web app feature `tailoring`
(`service/frontend/src/features/tailoring`), A-02, D-09, D-10, D-12; mockup
`docs/mockups/tailoring.html`.

**A tailoring** is one tailored CV for one of the owner's listings: `listing_id` (with the listing's
title and company when it was made), `status` (`pending` → `running` → `ready` | `failed`), the
language (any BCP 47 tag; default: the listing's language when it has a well-formed one, else the
main CV's; D-12) and template (default: the main CV's), the main CV's revision and document
it was made from (`source_document`), the tailored `CvDocument` (the shared schema; its `layout`
carries the template and language) with its own `revision` (1 = the AI's version), the match
analysis, the change log, the honesty report, the catalogue status name when it failed
(`error_code`), and at most one cover letter. Any number of tailorings per listing; the newest ready
one is the listing's current tailored CV. Tables `tailoring.tailoring`, `tailoring.cover_letter`
and `tailoring.cover_letter_revision` (every earlier text of a letter); the app role may not delete
from any of them.

**Endpoints** (tag `tailoring`, `x-permission: signed-in`, all owner-scoped; another owner's
tailoring or listing is 404):

| Operation | What |
|---|---|
| `POST /api/v1/tailorings` (`createTailoring`) | `{listing_id, language?, template_id?, include_cover_letter?}` → 202 with the pending tailoring. Checks, in order: AI configured (503 `AI_NOT_CONFIGURED`, nothing stored), the listing (404 `LISTING_NOT_FOUND`), a saved main CV (422 `TAILORING_MAIN_CV_MISSING`) |
| `GET /api/v1/tailorings` (`listTailorings`) | Summaries, newest first, cursor paging; `listing_id` filters. A summary has the score, the number of reverted changes and the letter's status |
| `GET /api/v1/tailorings/match-preview?listing_id=` (`previewTailoringMatch`) | The deterministic keyword match of the listing and the main CV, **without AI** (works without a key; 422 without a saved CV) |
| `GET /api/v1/tailorings/{id}` (`getTailoring`) | Everything; the web app polls it while the tailoring or its letter is pending or running |
| `PUT /api/v1/tailorings/{id}/document` (`saveTailoredDocument`) | The owner's edit `{revision, document}` → `{revision, updated_at, honesty_report}`; 409 `TAILORING_REVISION_CONFLICT` when stale, 409 `TAILORING_NOT_READY` before it is ready |
| `POST /api/v1/tailorings/{id}/retry` (`retryTailoring`) | A failed tailoring back to pending (202); 409 `TAILORING_NOT_FAILED` otherwise |
| `GET /api/v1/tailorings/{id}/preview` (`previewTailoring`) | The tailored CV as HTML for the sandboxed srcdoc frame (same headers and limits as the main CV's preview: CSP, `no-store`, never framed directly) |
| `GET /api/v1/tailorings/{id}/export?format=pdf\|docx&template=&accent=` (`exportTailoring`) | The file, named `<Name> - <Company> - <Title>.<ext>` (cleaned by `cvdoc.CleanFilenamePart`, e.g. `Example Systems Kft.` → `Example Systems Kft`); the template and accent override the tailoring's for this file only |
| `POST /api/v1/tailorings/{id}/cover-letter` (`createCoverLetter`) | `{tone?: formal\|friendly\|concise, length?: short\|medium}` → 202; writes a (new) letter in the background. 409 `COVER_LETTER_IN_PROGRESS` while one is being written |
| `PUT /api/v1/tailorings/{id}/cover-letter` (`saveCoverLetter`) | The owner's edit `{revision, content}` → `{revision, updated_at}`; 409 `COVER_LETTER_REVISION_CONFLICT`, `COVER_LETTER_NOT_READY` |
| `GET /api/v1/tailorings/{id}/cover-letter/export?format=pdf\|docx` (`exportCoverLetter`) | The letter as a file `<Name> - <Company> - <Title> - Cover letter.<ext>` (the word in the letter's language) |

**The background job** (in-process workers safe for concurrent execution). The module's fx lifecycle runs
a loop (base `jobs.RunOnce`) every 3 s and at once when a command queues work. A run claims up to 4
due rows with `FOR UPDATE SKIP LOCKED` in one statement that sets `running`, counts the attempt and
takes a 10-minute lease (a row whose lease ran out is claimed again: a crashed instance's work is not
lost). Then, outside any transaction, it reads the main CV (`contracts.Candidate`) and the listing
(`contracts.Jobs`), calls the AI gateway (task `tailoring.tailor`, portable JSON schema), checks the
answer (below) and finishes the row only if it still holds the same attempt — a second runner that
took the row over wins and the first one's result is dropped ("released"). Transient AI failures
(`AI_RATE_LIMITED`, `AI_TIMEOUT`, `AI_PROVIDER_FAILED`, `AI_OUTPUT_INVALID`, `UNAVAILABLE`, `INTERNAL`)
are retried once after max(30 s, the provider's Retry-After); anything else, or a second failure,
stores `failed` with the status name. A shutdown in the middle puts the row back to pending without
counting the attempt. `include_cover_letter` queues the letter in the transaction that stores the
tailoring. Cover letters run through the same loop (task `tailoring.cover_letter`).

**Honesty (D-09)** — the AI may only select, reorder, hide, rephrase and translate what the main CV
says. The prompt says so; the backend then verifies the answer deterministically
(`domain.VerifyAI`) and **reverts each violating change** (never the whole tailoring), recording it
in `honesty_report.rejected_changes` as `{rule, section, item_id, field, before (kept), after
(proposed), values}`. The answer has the CV's shape with every item's id; the backend builds the
tailored CV from the main CV's personal details, the answer's items and the layout, and checks:

| Rule | Check (what happens) |
|---|---|
| `unknown_item`, `wrong_section`, `duplicate_item` | Every item id exists in the main CV, in that section, once (the item is dropped) |
| `fixed_field` | Company, institution, organisation, dates, names of certifications, awards, publications, projects, skills and languages, issuers, levels, fluency, study type, score, URLs, location, employment type, custom item titles, and all personal details but the headline and summary are byte-identical (the main CV's value is kept) |
| `translation_not_allowed` | A position title, study area or headline changes only when the tailoring's language differs from the main CV's (a translation; logged as `translated`); otherwise the original is kept |
| `new_number` | Every number in a rephrased text (digits, percentages, amounts with their thousands and decimal separators, years, number words in en/hu/de) appears in that item's own text (its dates contribute only their years); the summary may use the numbers of the whole CV |
| `skill_not_in_cv` | Skill and item keywords appear in the main CV's text (folded case and accents, whole words); others are dropped |
| `gap_skill_mentioned` | A rephrased text may not name a gap: a keyword the listing asks for that the main CV does not mention (the deterministic gaps plus the AI's checked `missing_keywords`) |
| `highlights_added` | An item's bullet list may not grow (the original list is kept) |
| `too_long` | Texts within the CV's limits |

A violating bullet is replaced by the closest unused original bullet (word overlap), else the one at
its position, else dropped. Every remaining difference is logged in `change_log` (`reordered`,
`hidden`, `rephrased`, `translated`, `summary`; ≤ 500 entries). **The owner's edits** (PUT document)
are never reverted: the owner may add facts to their own CV. They are checked in report mode against
the main CV (`honesty_report.user_unverified`) and logged as `user_edit`; a photo must be the main
CV's; the edited layout's template and language become the tailoring's.

**Match analysis** — from the AI in the same call, checked before it is stored (`SanitiseMatch`):
score clamped to 0–100; a matched keyword must appear in the main CV and a missing one must not
(false gaps and false matches removed); a requirement is kept only
if its words appear in the listing's text; evidence ids must be main-CV items, and a requirement
without evidence is not covered; ≤ 50 keywords per list, ≤ 100 requirements, ≤ 10 notes of ≤ 500
characters. **The deterministic match** (match preview, and the honesty check's gaps): keywords are
the words of the listing's requirements and nice-to-haves (else its description) written like names
— inner capitals (PostgreSQL), all caps (AWS), symbols (C++, Node.js), capitalised mid-sentence
(Kubernetes; not in German, where every noun is) or a known technology term — minus generic words
(en/hu/de), adjacent ones joined ("Spring Boot"), at most 40; the score is the share the CV mentions.

**Cover letters** — in the tailoring's language, from the tailored CV and the listing; the answer
`{greeting, paragraphs, closing}` is checked sentence by sentence: a sentence with a number that
neither the main nor the tailored CV has, or naming a gap, is removed (listed in the letter's
honesty report); a violating greeting or closing is emptied; the signature is the CV's name; nothing
left is `COVER_LETTER_NOTHING_TRUTHFUL` (422, stored as the failure). Writing a new letter or saving
an edit keeps the previous text in `cover_letter_revision`. The letter renders through
`cvdoc` (`Renderer.LetterHTML/LetterPDF/LetterDOCX`) with the tailoring's template fonts and accent:
sender block, date (today, UTC, in the letter's language), the company, subject "Application:
<title>", greeting, paragraphs, closing, signature.

**Errors** (5000–5999): `TAILORING_NOT_FOUND` 5001 (404), `TAILORING_NOT_READY` 5002 (409),
`TAILORING_REVISION_CONFLICT` 5003 (409), `TAILORING_MAIN_CV_MISSING` 5004 (422),
`TAILORING_NOT_FAILED` 5005 (409), `COVER_LETTER_NOT_READY` 5006 (409), `COVER_LETTER_IN_PROGRESS`
5007 (409), `COVER_LETTER_REVISION_CONFLICT` 5008 (409), `COVER_LETTER_NOTHING_TRUTHFUL` 5009 (422);
the AI errors 1101–1109 and `RENDER_*` pass through.

**Audit** (in the change's transaction): `tailoring.tailoring.create`, `.retry`, `.complete`
(the job: no actor, the owner in the record), `tailoring.document.save`,
`tailoring.cover_letter.create`, `.complete`, `.save`. Records name the tailoring, listing, status,
counts and changed fields, never CV text.

**Metrics**: `cvenhanced_tailoring_runs_total{outcome}` (`ready`, `failed`, `retry`, `released`),
`cvenhanced_tailoring_duration_seconds` (claim to finish),
`cvenhanced_tailoring_honesty_reverted_changes_total{kind}` (`cv`, `cover_letter`),
`cvenhanced_tailoring_cover_letters_total{outcome}`.

**Read contracts.** Tailoring consumes `contracts.Candidate` (the main CV) and `contracts.Jobs`
(`platform/contracts/jobs.go`: `Listing(ctx, ownerID, listingID) (JobListing, error)`, the jobs
module's `contract.Reader` adapted in `internal/app/contracts.go`, D-29). It provides
**`contracts.Tailoring`** for autofill (`platform/contracts/tailoring.go`):

```go
CurrentTailoring(ctx, ownerID, listingID uuid.UUID) (TailoredCV, error)          // newest ready one, or ErrNoTailoring
ExportPDF(ctx, ownerID, tailoringID uuid.UUID) (cvdoc.File, error)               // "<Name> - <Company> - <Title>.pdf", or ErrNoTailoring / RENDER_*
ExportCoverLetterPDF(ctx, ownerID, tailoringID uuid.UUID) (cvdoc.File, error)    // "<Name> - <Company> - <Title> - Cover letter.pdf", or ErrNoTailoring / ErrNoCoverLetter / RENDER_*
```

`TailoredCV` holds `ID`, `ListingID`, `Document` (with the owner's edits), `Language`, `Revision`,
`UpdatedAt` and `CoverLetter` (`Language`, `Revision`, `UpdatedAt`, `Filename` of the written
letter; nil before one is written). The letter is its last written text (also while a new one is
being written), dated the day it is rendered, like the export endpoint.

**Web app** (`/tailoring`, one registry route; `?id=<id>` is one tailoring). The listing page's slot
`jobs.listing.actions` is filled by the feature's manifest (the jobs feature never imports it): the
keyword match without AI (matched and missing keywords), language ("the listing's language" or a
choice) and template ("the main CV's" or a choice), "Also write a cover letter", "Tailor CV", and
the listing's earlier tailorings; without a saved CV it links the CV editor, without AI it shows the
"AI is not set up" notice. Starting opens the tailoring's page, which polls every 2 s while the
tailoring or its letter runs, shows a failure with its catalogue text and "Try again", and when
ready: "N AI changes were reverted to keep your CV truthful" (with "Show what and why"), downloads
(PDF, DOCX, with the backend's file name), and tabs — **Tailored CV** (a focused editor: headline,
summary, which entries show and their order, their rephrasable texts; explicit save with the
revision, conflict notice; the owner's unverified additions listed; next to it the sandboxed srcdoc
preview of the saved revision), **Match** (score gauge as a `meter`, matched keywords, gaps,
requirements with evidence, notes, the honesty report with each rule in words), **Compare** (main
and tailored side by side per entry, removed and added words marked with `del`/`ins` and words for
screen readers, left-out entries), **Cover letter** (tone, length, write; progress; edit greeting,
paragraphs, closing, signature; downloads; sentences removed). "Tailored CVs" lists every tailoring,
newest first, 20 per page. The home card "Tailored CVs" is ready and links here.

**Tests.** Go: the honesty rules one by one and with adversarial AI answers through the real
gateway on the fake provider (invented items, moved items, changed companies/dates/URLs, inflated
and new numbers in every number form and language, invented and gap keywords, grown bullet lists,
translations with and without a language change, summaries with foreign facts), user-edit reports,
numbers, keywords, match sanitising, letters, filenames; the job (claim, lease expiry, retry once,
failure, released results, shutdown, letters) and handlers on the in-memory store (202 and polling,
AI not configured, match preview without AI, every route 401, conflicts, exports, audit, metrics);
PostgreSQL integration (migrations, no DELETE, the job run twice and concurrently → one result,
audit rows, paging); the whole app (contracts wired, fake fixtures, DOCX). Vitest: the model
(diff, editor rows, fields, file names, paragraphs), the list, the detail (polling to ready,
honesty, retry, edit with conflict, unverified additions, compare, downloads, letter), the slot.
Playwright (desktop and phone, axe on every page and tab): tailor from a listing on the fake
provider (`e2e/ai-fixtures/tailoring.*.json`, written for the sample CV `e2e/support/sample-cv.json`:
three violations reverted), PDF and DOCX, match and honesty, compare, cover letter written, edited
and downloaded, an edit of the tailored CV kept over a reload; a stack without AI checks the notice.

**Design choices:**

- Translatable: work and volunteer positions, education areas and the headline (only when the
  tailoring's language differs from the main CV's). Skill names, levels, language names, section
  titles of custom sections and certification names stay as written; headings come from cvdoc's
  en/hu/de messages (other languages fall back to English headings). Keywords are not translated (a
  translated keyword is not in the CV and is dropped).
- Any BCP 47 tag is accepted as the tailoring language; the web app offers `en, hu, de, fr, es, it,
  nl, pt, pl` (names from `Intl`). Headings and dates follow cvdoc (en/hu/de, else English).
- One cover letter per tailoring, rewritten on demand; every earlier text is kept as a revision.
  The letter export uses the last content even while a new one is being written.
- A letter sentence that names a gap is removed even when it admits the gap ("I have not used
  Rust"): the check cannot tell; the owner can write it back.
- The job interval is 3 s with an immediate wake-up from the commands; lease 10 minutes; one retry.
  The module runs its own loop in its fx lifecycle (base `jobs.RunOnce`) instead of registering the
  base `jobs.Module` in `app.go` (as the CV import slice does), so two slices never register it twice.
- No CHECK constraints on status, tone or length columns (the service validates them; a new value
  would need a contract migration).
- `match-preview` without a saved main CV answers 422 `TAILORING_MAIN_CV_MISSING` (not an empty
  match), so the web app can link the editor.
- The deterministic keyword heuristic ignores capitalised words in German listings (every noun is
  capitalised) unless they have inner capitals, symbols, all caps or are known technology terms.
- The letter's date is the day it is rendered (UTC), not the day it was written.

### Interview preparation

In the tailoring module and its web feature (D-30, D-10; honesty as D-09); mockup
`docs/mockups/interview-prep.html`.

**A preparation** belongs to one ready tailoring (its tailored CV and listing) and is written in the
tailoring's language (D-12). Each request makes a new **version** (1, 2, …; earlier ones stay
readable); the owner's own **notes and answer drafts** per question and the **ticked checklist
entries** are kept with each version and never policed. Content: questions `{id, category (role |
technical | behavioural | motivation | company | gap), question, why_they_ask, talking_points [{text,
evidence_item_ids}], answer_outline (STAR-style for behavioural ones), gap_requirement and
gap_strategy (gap questions only)}`, `questions_to_ask_them`, `checklist`. Table
`tailoring.interview_prep` (`00003_interview_prep.sql`, a new table only: expand-only; `UNIQUE
(tailoring_id, version)`; content, honesty report and owner notes as JSONB); the app role cannot
delete from it.

**Endpoints** (tag `tailoring`, `signed-in`, owner-scoped; another owner's tailoring is 404):

| Operation | What |
|---|---|
| `POST /api/v1/tailorings/{id}/interview-prep` (`createInterviewPrep`) | `{focus?: category[], count?: 6–20 (12)}` → 202 pending. Checks in order: the tailoring (404), ready (409 `TAILORING_NOT_READY`), AI configured (503 `AI_NOT_CONFIGURED`), none being written (409 `INTERVIEW_PREP_IN_PROGRESS`) |
| `GET …/interview-prep?version=` (`getInterviewPrep`) | `{prep?, version_count}`: the newest version (poll it while `pending`/`running`), or the asked one (404 `INTERVIEW_PREP_NOT_FOUND`); `prep` is left out while there is none (so the page needs no 404) |
| `GET …/interview-prep/versions` (`listInterviewPrepVersions`) | Versions newest first, cursor paging (`question_count`, status, dates) |
| `GET …/interview-prep/basic` (`getBasicInterviewPrep`) | The AI-free set (below); stores nothing; works without a key |
| `PUT …/interview-prep/questions/{question_id}/notes` (`saveInterviewPrepNotes`) | `{notes, answer_draft?}` (≤ 10 000 characters each); the version holding the question is found by its stored questions (JSONB containment); 404 `INTERVIEW_PREP_QUESTION_NOT_FOUND` |
| `PUT …/interview-prep/checklist` (`saveInterviewPrepChecklist`) | `{prep_id, checked: bool[]}` one flag per entry (another length: 400); 404 `INTERVIEW_PREP_NOT_FOUND`, 409 `INTERVIEW_PREP_NOT_READY` |
| `GET …/interview-prep/export?format=pdf\|docx&version=` (`exportInterviewPrep`) | The newest ready version (or `version`): `<Name> - <Company> - <Title> - Interview preparation.<ext>` (the word in its language) |

**The job.** The tailoring module's loop (above) also claims pending preparations (`FOR UPDATE SKIP
LOCKED`, 10-minute lease, one retry after a transient AI failure, a late run's result dropped,
released on shutdown) and asks the AI (task `tailoring.interview_prep`, portable JSON schema) with the
main CV the tailoring was made from (contact data and photo removed), the ids of the items the
tailored CV shows, the listing, the gaps and the requirement coverage. A preparation the check keeps
no question of fails as `INTERVIEW_PREP_NOTHING_TRUTHFUL`.

**Honesty (D-09 extended to preparation, `domain.VerifyPrep`).** The questions and why they are
asked are the interviewer's words; what the candidate would say is checked, against the main CV the
tailoring was made from:

| Rule | Check (what happens) |
|---|---|
| `unknown_evidence` | A talking point cites at least one item of the main CV (unknown ids are removed); without one it is dropped |
| `new_number` | A talking point's numbers are its cited items' numbers (the tailoring's number reading: forms, separators, number words, years of dates); an outline's are those of its question's cited items (the whole CV's when none), a gap strategy's the whole CV's. Talking points are dropped whole; outlines and strategies lose the sentence |
| `skill_not_in_cv` | A skill or tool named (a known technology written with a capital, a name with `+ # .` or inner capitals) appears in the main CV, or is the listing's company or title |
| `gap_skill_mentioned` | Outside gap questions nothing names a gap (the listing's keywords the CV lacks and the match's missing keywords), not even to admit it |
| `gap_claimed` | In gap questions the missing requirement may be named only in a sentence that says it is missing or being learnt (negation and learning words in en, hu, de, fr, es, it, nl, pt, pl): the gap check inverted; anything else is a claim of experience |
| `false_gap` | A gap question about something the CV names or the match found covered is dropped |
| `too_long`, `duplicate` | Limits (question 500, why 1 000, talking point 600, outline and strategy 2 000 characters; at most `count` questions, 6 talking points each, 8 questions to ask, 12 checklist entries); a question asked twice |

What was dropped is listed in `honesty_report.dropped` `{rule, field, question, text, values}`.

**Without AI** the **basic set** (`domain.BuildBasicPrep`) is built deterministically from the
tailoring's checked match analysis (its requirement coverage; requirements it marks uncovered but
whose keywords the CV mentions get the CV's items instead, never a false gap) or, without one, the
listing's requirements and nice-to-haves matched by their keywords: each covered requirement (≤ 8)
"Tell me about your experience with <requirement>" with the items as talking points, each gap (≤ 5;
uncovered requirements, then missing keywords they do not name) a gap question with a neutral
framing hint, then standard questions (tell me about yourself, why this role, why this company,
proud achievement, a disagreement, a mistake), four questions to ask and five checklist entries. It
is sent as message codes with parameters (general rules §12); the web app words them in the
interface language.

**Export.** cvdoc renders the preparation like a CV (no change to cvdoc): ATS-classic with the
tailored CV's accent and page size, the name with "Interview preparation: <title> · <company>" as
the headline and no contact data, one section per category (each question an entry: why they ask,
the gap, the outline, the strategy and the owner's notes and draft as its text; the talking points
with "from: <CV entries>" as its bullet points), the questions to ask and the checklist (ticked
entries marked "(done)"). Its words are the module's own `rendering/messages/{en,hu,de}.json`
(English otherwise); section and entry ids derive from the preparation's, so the file is the same
each time.

**Audit**: `tailoring.interview_prep.create`, `.complete` (the job), `.notes.save` (lengths only,
never the text), `.checklist.save`. **Metrics**: `cvenhanced_tailoring_interview_preps_total{outcome}`
(`ready`, `failed`, `retry`, `released`), `cvenhanced_tailoring_interview_prep_dropped_talking_points_total`,
and `cvenhanced_tailoring_honesty_reverted_changes_total{kind="interview_prep"}` for every drop.
**Errors** 5010–5014: `INTERVIEW_PREP_NOT_FOUND` (404), `INTERVIEW_PREP_IN_PROGRESS` (409),
`INTERVIEW_PREP_NOT_READY` (409), `INTERVIEW_PREP_QUESTION_NOT_FOUND` (404),
`INTERVIEW_PREP_NOTHING_TRUTHFUL` (422, stored as the failure).

**Web app**: a tab **Interview prep** on the tailoring page (`/tailoring?id=…`). Focus (checkboxes
per category) and the number of questions, "Prepare for the interview" (then "Prepare a new
version"), progress while it is written (polled every 2 s), a failure with its catalogue text, a
version picker once there are two. When ready: the number of questions, "N AI suggestions were
dropped to keep your answers truthful" with "Show what and why", downloads (PDF, DOCX of the version
shown), the questions grouped by category, each expandable (why they ask, talking points with the
CV entries named, the outline, the missing requirement and how to address it) with the owner's
notes and answer (autosaved 1.2 s after the last change and when a field loses focus, one save at a
time, "Saved / Saving… / Unsaved changes / Not saved"), **practice mode** (one question at a time,
"Question n of m", the outline hidden until "Show the outline", previous/next and the arrow keys
outside text fields, focus moved to the next question's heading), questions to ask them, and the
checklist (each tick saved at once). Without AI: the "AI is not set up" notice and the basic set
(with practice mode; its checklist is a plain list since nothing is stored).

**Tests.** Go: the rules one by one and an adversarial preparation (invented ids, inflated numbers
and number words, foreign tools, gap claims in en/hu/de, false gaps, limits), the basic set (from
the match, from the listing, without either, bounded, deterministic), the AI request and answer
through the real gateway on the fake, the export document and DOCX; handlers on the in-memory store
(202 and polling, versions, notes, checklist, exports, every failure path, the job run twice, a late
run, shutdown, every route 401, the basic set without AI, audit and metrics); PostgreSQL (the whole
flow with audit rows, concurrent requests queue one, the job run twice by three instances, no
DELETE). Vitest: the tab (write, poll, categories, talking points with entries, dropped list), notes
autosave, practice mode (hidden outline, next/previous, arrow keys, focus), checklist, downloads of
the version shown, the basic set without AI. Playwright (desktop and phone, axe on every state): the
fake fixture `e2e/ai-fixtures/tailoring.interview_prep.json` (one inflated number and one gap
claim dropped), notes and ticks kept over a reload, practice, PDF; and a stack without AI showing the
basic set.

**Design choices:**

- The preparation is checked against **the main CV the tailoring was made from** (its stored
  source document), not the main CV as it is now: the evidence links then resolve against what the
  tailoring page shows, and a later edit of the main CV does not invalidate a preparation.
- The interviewer's words (questions, why they ask, questions to ask, checklist) are not policed;
  only what the candidate would say (talking points, outlines, gap strategies). A number like "your
  first 90 days" in a question is not a claim.
- Outlines and gap strategies lose only the violating sentence (like cover letters); talking points
  are dropped whole. A gap question's talking points follow the inverted gap rule like its strategy.
- "Skills named" are recognised by form (known technologies written with a capital, symbols, dots,
  inner capitals), not every capitalised word, so ordinary words and names are not dropped;
  lower-case "react" is the verb. Hungarian suffixes glued to a gap term ("Rusttal") are not
  recognised as the term (the same limit as the tailoring's gap check); hyphenated forms ("Rust-tal")
  are.
- Every request is a new version (no limit); a failed one does not block the next. `GET` answers
  `{prep?, version_count}` rather than 404 while there is none, so the page logs no error.
- `notes` and `answer_draft` are two fields (the brief names both); `answer_draft` left out keeps
  the saved one. The checklist is saved through its own `PUT …/checklist` (with the preparation's
  id), stored with the notes.
- The basic set is not stored: no notes or ticks on it, no export of it; its texts are in the
  interface language (message codes), not the tailoring's.
- The export always uses the single-column ATS-classic template (readable, no empty sidebar), with
  the tailored CV's accent and page size, and leaves out every contact detail. Its HTML title and
  DOCX properties still say "<name> - CV" (cvdoc's document title; changing it would touch the
  platform package).
- The number of questions is offered as 6, 8, 10, 12, 15 or 20 in the web app (the API takes any
  6–20).

## Autofill and answer library

Module `autofill` (`service/backend/internal/modules/autofill`), web app feature `answers`
(`service/frontend/src/features/answers`), A-03, D-15 to D-18; mockup `docs/mockups/answers.html`.
This section specifies the backend contract consumed by the browser extension's autofill flow.

**A fill plan** is the backend's answer to one scan of an application form: for every field the
extension found, what to put in it and why. The extension sends the fields (spec schema `FormField`:
`key` (opaque, unique per scan; a repeated key is 400 on `/fields/N/key`), `label`, `name?`,
`id_attr?`, `placeholder?`, `aria_label?`, `help_text?`, `section_heading?`, `type` (`text`, `email`,
`tel`, `url`, `number`, `date`, `month`, `textarea`, `select`, `radio`, `checkbox`, `checkbox_group`,
`file`, `combobox`, `other`), `options?` (`[{value, label}]`, ≤ 1000), `required`, `max_length?`,
`current_value?` (`"true"`/`"false"` for a checkbox, newline-joined values for a group),
`autocomplete_attr?`, `accept?`), at most 300 per scan. The plan (`FillPlan`) has one `Fill` per
field in request order: `{key, action: set|select|check|attach_file|skip, value? (the text; for a
select the option's label), option_value? (select, radio), option_values? (checkbox_group), checked?
(a single checkbox), source: profile|cv|tailored_cv|listing|answer_library|ai_draft|none, confidence
0..1, needs_review, sensitive, sensitive_category?, reason_code?, answer_id?, file_kind? (cv|cover_letter,
on every attach_file)}`, the CV file to attach (`file: {kind: tailored_cv|main_cv, tailoring_id?,
filename}`, absent when no fill attaches the CV), the cover letter to attach (`cover_letter_file:
{tailoring_id, filename}`, absent when no fill attaches it), a
`summary` (fields, filled, skipped, sensitive, needs_review, per source) and `ai_status` (`used`,
`not_needed`, `not_configured`, `failed`). Reason codes say why a field was skipped or needs a look:
`SENSITIVE_QUESTION`, `CONSENT_REQUIRED`, `NO_DATA`, `NO_MATCHING_OPTION`, `ALREADY_FILLED`,
`REPLACES_CURRENT_VALUE`, `VALUE_TOO_LONG`, `DERIVED_VALUE`, `AI_NOT_CONFIGURED`, `AI_FAILED`,
`AI_NO_ANSWER`, `AI_ANSWER_REJECTED`, `AI_ANSWER_SHORTENED`, `AI_SKIPPED_LIMIT`,
`FILE_NOT_RECOGNISED`, `NO_CV_FILE`, `COVER_LETTER_FILE_UNAVAILABLE`, `UNSUPPORTED_FIELD`. The
backend never submits anything and the extension never submits a form (D-15).

**Endpoints** (tag `autofill`, `x-permission: signed-in`, owner-scoped; the extension calls them with
its bearer token, D-26):

| Operation | What |
|---|---|
| `POST /api/v1/autofill/plans` (`createFillPlan`) | `{page_url (http/https, ≤ 2048), page_title, listing_id?, language? (the page's), fields}` → 201 `FillPlan`. An unknown listing is the jobs module's 404 `LISTING_NOT_FOUND`. Stored for history and audit |
| `GET /api/v1/autofill/files/{kind}?listing_id=&tailoring_id=` (`getFillFile`) | The file to attach as `application/pdf` with `Content-Disposition`: `tailored_cv` (the given tailoring, else the listing's current one; 400 without either), `main_cv` (the saved main CV through cvdoc; never the sample) or `cover_letter` (the written cover letter of the given tailoring, else of the listing's current one; 400 without either; `contracts.Tailoring.ExportCoverLetterPDF`). 404 `AUTOFILL_FILE_NOT_FOUND` when there is none; `RENDER_*` pass through |
| `GET /api/v1/autofill/answers?q=&before=&limit=` (`listAnswers`) | The active answers, newest first, cursor paging; `q` searches question, answer and tags (folded case and accents) |
| `POST /api/v1/autofill/answers` (`createAnswer`) | `{question (1..1000), answer (1..10000), language?, tags? (≤ 20 × ≤ 50)}` → 201 `Answer`. 422 `AUTOFILL_SENSITIVE_QUESTION` (`details.category`) for a sensitive question; 409 `AUTOFILL_ANSWER_EXISTS` (`details.answer_id`) when the folded question has an active answer |
| `PUT /api/v1/autofill/answers/{id}` (`updateAnswer`) | The same body → 200; the same 422 and 409; 404 `AUTOFILL_ANSWER_NOT_FOUND` |
| `DELETE /api/v1/autofill/answers/{id}` (`retireAnswer`) | 204; the answer is retired (kept, `retired_at`), never used again; idempotent |
| `POST /api/v1/autofill/answers/learn` (`learnAnswers`) | The extension's "Save answers": `{page_url, listing_id?, language?, items (1..100): [{question, answer, field_type, was_ai_draft}]}` → `{created, updated, unchanged, dropped_sensitive, dropped_profile, dropped_empty}` |

An `Answer` is `{id, question, answer, language?, tags, origin: manual|learned, was_ai_draft,
field_type?, source_host?, listing_id?, times_used, last_used_at?, created_at, updated_at}`.

**Planning order** (deterministic first, AI last; `planner.Build`):

1. **Sensitive questions first (D-17, absolute).** `domain.ClassifySensitive` reads the field's own
   words (label, aria label, placeholder, help text, name and id attributes, autocomplete), a short
   section heading ("Voluntary self-identification", "Veteran status") and the options (an
   EEO-style option set: one decisive option such as "Hispanic or Latino" or "I am a protected
   veteran", or two weaker ones such as "Male"/"Female", or one with an "I'd rather not say"), in
   English, Hungarian and German. Categories: `gender` (incl. sex and a Mr/Ms title select),
   `pronouns`, `ethnicity` (race, ethnic or national origin, Hungarian "nemzetiség"), `disability`
   (incl. accommodations),
   `veteran` (military service status), `sexual_orientation`, `religion`, `age` (date of birth, age
   ranges), `marital_status`, `family` (children, pregnancy), `health`, `criminal_record` (incl.
   background checks and certificates of good conduct), `union_membership`, `political_opinion`, and
   `self_identification` (any field of such a section). Such a field is always `skip` with
   `sensitive: true`, its category and `SENSITIVE_QUESTION`; it is never answered from the
   library, its label and options are never sent to the AI, and its answers are never saved. The
   rules lean to "sensitive" (a false positive is only left to the owner). Look-alikes stay
   ordinary (tested): preferred name, family name, "Racing team experience", "Health and safety
   certificate", "Experience in healthcare", "credit union", "European Union", "Grace period",
   "Onboarding orientation date", a job title, citizenship and nationality (work authorisation).
2. **Profile and CV mapping.** `domain.MapFields` classifies each field into a kind (the
   `autocomplete` token wins: `given-name`, `family-name`, `email`, `tel`, `tel-country-code`,
   `address-line1`, `postal-code`, `country`, `url`, `organization`, …; else label patterns in
   en/hu/de, matched on folded words; a data kind only matches a short label (≤ 6 words, ≤ 80
   characters), so a long question is not taken for a field). Kinds and where they come from:
   name parts (profile, else the CV's name split at the last space, family name first in a
   Hungarian CV), preferred name, e-mail, phone (a separate calling-code field takes the code and the
   number field the rest), address parts, city, postal code, region, country (select by
   option label, value or ISO code; en/hu/de names), location; LinkedIn, GitHub, website, other
   links (profile, else the CV's profiles); current company and title (latest work item), the
   position applied for (the listing's title), years of experience (computed from the CV's work
   dates with overlaps merged — never guessed; "with Go" is a skill question and left to the
   library or the owner), work history and education rows (the group's index from the section
   heading's number or the `[n]`/`-n-` in name or id), education level, degree, field of study,
   graduation; work authorisation and sponsorship (yes/no options; the country the question names,
   else where the listing is; EU/EEA regions; unknown when the profile names none), visa status,
   salary expectation (from the profile's integer minor units: the currency's digits, the
   language's thousands separator, a yearly amount divided by twelve for a monthly question and the
   other way round marked `DERIVED_VALUE`; never for a net or hourly question or another currency),
   salary currency, notice period (text in the language, or weeks/months rounded up, option ranges
   such as "1-3 months"), earliest start (`date`/`month` inputs; a past date becomes today with
   review), relocation, work arrangement, driving licence and categories, languages and language
   levels (an option at or below the CV's level). A yes/no question from a profile that was never
   saved is `NO_DATA` (the defaults are not the owner's answers). Fields about another person
   (referee, emergency contact, "mother's name") never get the owner's personal data. Consents,
   declarations and signatures are `CONSENT_REQUIRED`. Options match by folded label and value
   with synonyms (Yes/Igen/Ja, No/Nem/Nein, …), placeholders ("Select…", "Kérjük válasszon") are
   never chosen; a field that holds something keeps it (`ALREADY_FILLED`) unless the value differs
   and the field is not a placeholder (`REPLACES_CURRENT_VALUE`, review); a value over `max_length`
   is not cut (`VALUE_TOO_LONG`, skip).
3. **Files.** A CV / résumé upload gets the listing's ready tailored CV as PDF (`tailored_cv`,
   via `contracts.Tailoring`), else the main CV (`main_cv`), else `NO_CV_FILE`; a lone upload field
   without a telling label gets the same with review; an image-only `accept` is
   `FILE_NOT_RECOGNISED`. These fills carry `file_kind: cv` and the plan names the CV in `file`. A
   cover-letter upload gets the written cover letter of the listing's ready tailored CV
   (`attach_file`, `file_kind: cover_letter`, source `tailored_cv`, always `needs_review`; the plan
   names it in `cover_letter_file`); without a tailored CV that has a written letter it is
   `COVER_LETTER_FILE_UNAVAILABLE`. The extension fetches either file from
   `GET /api/v1/autofill/files/{kind}` (`kind` = the plan's `file.kind`, or `cover_letter` with
   `cover_letter_file.tailoring_id`); an `attach_file` fill without `file_kind` attaches the CV.
4. **Answer library.** Each field still open whose kind a saved answer may answer (not files,
   consents or unsupported fields) gets the best active answer in its language (an answer without a
   language fits any): the folded question's exact key first, else the similarity of the
   questions — the mean of the Dice coefficient and the overlap coefficient of their content words
   (stop words of en/hu/de removed; capitalised names must agree) — at least 0.6; below 0.85 the
   fill needs review. A used answer's `times_used` and `last_used_at` move on.
5. **AI, one call per plan** (task `autofill.draft`, portable JSON schema `{answers: [{id, answer
   string|null, option_ids, checked bool|null, confidence}]}`, 2-minute timeout) for the open
   questions that are left: free text (motivation, "tell us about…", cover letter text, summary),
   and choices of an unknown kind (≤ 60 options). At most 40 questions (the rest:
   `AI_SKIPPED_LIMIT`). The input has the page language, the listing (title, company, location,
   requirements, …), the tailored CV (else the main CV) **without** contact details, address,
   photo or profile links, and the questions with ids `q1…` and option ids `o1…` (no field keys,
   names or URLs); sensitive fields are never among them. Without a main CV the AI is not asked.
   The answer is checked (`domain.DraftCheck`, like the tailoring slice's letters): a sentence is
   removed when it has a number none of the CV, profile and listing has (digits, "40k", number words
   in en/hu/de; the computed years of experience and the salary's major amount count), an e-mail
   address, web address or phone number not in them (year ranges are not phones), or names a
   listing keyword the CV lacks; nothing left is `AI_ANSWER_REJECTED`. A text over `max_length` is
   cut at a sentence or word (`AI_ANSWER_SHORTENED`). A choice needs confidence ≥ 0.7 and valid
   option ids. A draft is always `ai_draft`, `needs_review`, confidence ≤ 0.7. Without AI
   (`ai.Client.Configured()` false) those fields are `AI_NOT_CONFIGURED` and the plan still
   succeeds; a failed call is `AI_FAILED`.

**Learning** (`learnAnswers`) saves each item by its folded question (`question_key`; a partial
unique index keeps one active answer per question): a new question is created (`origin: learned`,
the page's host, the listing, the field type, `was_ai_draft`), a known one gets the new answer
(`updated`) or none (`unchanged`). Dropped and counted, never stored: sensitive questions (the same
classifier), questions the profile or CV answers anyway (name, e-mail, address, salary
expectation, …: the source of truth stays the profile) and empty answers. Kept: open questions,
"how did you hear about us", cover-letter text, citizenship, current salary, questions about other
people and skill-specific experience. Two learns at once of the same new question end with one
answer (the loser retries once as an update).

**Storage** (schema `autofill`, migrations `00002_plans_and_answers.sql` and
`00003_plan_cover_letter_file.sql`, expand-only; the app role may not delete): `autofill.plan`
(owner, page URL and host, title, listing, language, the fills as JSONB, the file, the cover letter
file, the summary, `ai_status`, created) — field labels and the values typed into the
form are not stored apart from the fills themselves; `autofill.answer` (owner, question, folded
`question_key`, answer, language, tags, origin, `was_ai_draft`, field type, source host, listing,
`times_used`, `last_used_at`, folded `search_text`, `retired_at`).

**Errors** (6000–6999): `AUTOFILL_ANSWER_NOT_FOUND` 6001 (404), `AUTOFILL_ANSWER_EXISTS` 6002
(409), `AUTOFILL_SENSITIVE_QUESTION` 6003 (422), `AUTOFILL_FILE_NOT_FOUND` 6004 (404).

**Audit** (in the change's transaction; counts, never texts): `autofill.plan.create` (page host,
listing, language, counts per source, sensitive, needs review, AI status and questions, file kind,
whether the cover letter is attached, answers used), `autofill.answer.create`, `.update` (changed fields),
`.retire`, `autofill.answers.learn` (the counts). **Metrics**:
`cvenhanced_autofill_plans_total{ai}`, `cvenhanced_autofill_fills_total{source}` (`none` for a skip),
`cvenhanced_autofill_sensitive_skipped_total`, `cvenhanced_autofill_answers_learned_total{outcome}`
(`created`, `updated`, `unchanged`, `dropped_sensitive`, `dropped_profile`, `dropped_empty`).

**Read contracts.** Autofill consumes `contracts.Candidate` (profile and main CV),
`contracts.Jobs` (the listing) and `contracts.Tailoring` (the listing's current tailored CV with its
cover letter's name, the CV's PDF and the cover letter's PDF), the AI gateway and `cvdoc.Renderer`
(the main CV's PDF); it provides none. Requests up to
4 MiB (`autofill.BodyLimitRule`: 300 fields with their options).

**Web app** (`/answers`, menu "Answer library", workspace): "How autofill works" (what it fills —
profile, CV, this library, AI drafts to check, the CV file and the written cover letter — and what it never fills: sensitive
questions, consents; it never submits), the search (debounced, `q`), the answers 20 per page with
"Load more" (question, answer, "From the extension" or "Added by you", "Started as an AI draft",
language, tags, used count, last used, the site it was saved on), "Add answer" and "Edit" in a
dialog (question, answer, language — any or one of `en, hu, de, fr, es, it, nl, pt, pl` with `Intl`
names —, tags; the API's 409 and 422 shown in the dialog), "Remove" with a confirmation. Texts en
and hu.

**Tests.** Go: the sensitive classifier as tables (every category in en/hu/de by label, name,
autocomplete, heading and option sets; look-alike negatives), plans that must never send a
sensitive field to the AI (the fake gateway records the request) nor answer one from the library,
learn dropping them; every mapping rule as table tests with hu/de labels (names, phone and calling
codes, address, country options, links, work and education groups, years of experience, work
authorisation by country and region, salary periods and currencies, notice, start date, relocation,
remote, driving licence, languages and levels, other-person fields, consents); option matching;
similarity and library choice; the AI step with adversarial fakes (invented numbers, e-mails, URLs,
phones, gap keywords, over-long answers, bad option ids, low confidence, failures, not configured,
no CV, the 40-question limit); five synthetic forms (`testdata/forms`: a single-page form, a
multi-step wizard, a compact one, a Hungarian and a German one — fictional) → expected plans;
handlers on the in-memory store (201, the 300-field limit, duplicate keys, every route 401, files,
answers CRUD, 409/422, learn, audit, metrics); PostgreSQL integration (migrations, no DELETE, plan
and answers stored, paging and search, concurrent learns → one answer); the whole app (contracts
wired, fake fixture, the PDF with Gotenberg). Vitest: the page (explainer, list and badges, search,
paging, add with checks, 422 and 409, edit, remove), the draft model. Playwright (desktop and phone,
axe on the page and the dialogs): add, find, edit and remove an answer, a sensitive one refused;
on the desktop, a learned answer reused by a plan next to a skipped sensitive field, an AI draft on
the fake provider (`e2e/ai-fixtures/autofill.draft.json`) and the main CV's PDF.

**Design choices:**

- The plan names the file and the extension downloads it from `GET /api/v1/autofill/files/{kind}`
  (with its bearer token) instead of the plan carrying URLs of the tailoring and CV export
  endpoints: one endpoint, one permission, and the main CV is rendered without the web app's
  template choices.
- A cover-letter upload gets the written cover letter of the listing's ready tailored CV
  (`contracts.Tailoring.ExportCoverLetterPDF`). The fill is always
  `needs_review` (an AI-written letter goes to an employer; the tailored CV's fill is not), its
  source is `tailored_cv` (no new source, so `FillCounts` stays as it is), the plan names it in a
  separate optional `cover_letter_file` and each `attach_file` fill says which file in `file_kind`
  (absent = the CV, so a client that predates the field still attaches the CV only where the
  backend meant the CV), and the letter is the last written text, also while a new one is being
  written, dated the day it is downloaded. No letter is written for the form: the owner writes one
  on the tailoring first.
- No endpoint lists stored plans yet; they are kept for audit and a later history view.
- Learn drops questions the profile or CV answers (the profile stays the one source of those
  facts) and reports them as `dropped_profile`.
- The similarity is the mean of Dice and overlap on content words; thresholds 0.6 (use) and 0.85
  (no review), chosen on the synthetic forms.
- The classifier leans to sensitive: accommodation requests, background checks and certificates of
  good conduct count; "nationality" and citizenship do not (work authorisation), "national origin"
  and the Hungarian "nemzetiség" do (ethnicity). A title select (Mr/Ms) counts as gender.
- A yes/no answer from a profile that was never saved is not given (`NO_DATA`).
- A yearly salary for a monthly question (or the other way round) is converted and marked for
  review; a past earliest start date becomes today, marked for review.
- Consents and declarations are never filled, not even from the library.
- The AI call has 2 minutes (the extension waits for the plan); drafts' confidence is capped at 0.7.
- The plan stores the fills (with their values) but not the form's labels.

## Browser extension

Code: `extension/` (commands, permissions, privacy and the supported sites in
`extension/README.md`). D-11, D-13 to D-17, D-19, D-24, D-26.

**Shape.** A Chrome Manifest V3 extension, loaded unpacked (D-14). Four contexts:

| Context | What it does | Holds |
|---|---|---|
| Service worker (`src/background`) | The only context that talks to the backend (D-26); answers every message; sets the per-tab badge | Backend address, token, UI language (`chrome.storage.local`, set to trusted contexts only); the listing per tab (`chrome.storage.session`) |
| Content script (`src/content`) | Detects and extracts a listing; reports it to the worker | Nothing: no storage, no network, no token |
| Side panel (`sidepanel.html`) | Listing / CV / Application sections and the connection footer, for the active tab of its window | Nothing; asks the worker |
| Options page (`options.html`) | Backend address, token (paste), Test connection, Forget token, UI language | Nothing; asks the worker |

**Build.** Plain Vite, two builds (`scripts/build.mjs`): the pages and the service worker as ES
modules (`vite.config.ts`, which also writes `manifest.json` from `src/manifest.ts` and draws the
icons from the theme), and the content script as one classic IIFE (`vite.content.config.ts`).
Content scripts cannot be ES modules; the MV3 plugins load them through a module loader that puts
the extension's chunks into `web_accessible_resources` for every site, which lets any page detect
the extension. Bundling the content script whole keeps that list empty. The build fails when
`content.js` exceeds 80 KiB (it runs on every page; now about 40 KiB) or mentions storage or a
network API.

### ListingCapture

The one shape a detected listing travels in, from the content script through the worker to the
panel, and later to the backend (the jobs slice accepts exactly this): `src/shared/listing.ts`. The
site ids of `ListingSource` are listed there (`LISTING_SOURCES`) and in `extension/README.md`; site names
appear only in the extension's code, tests and README (CLAUDE.md).

```ts
export interface ListingCapture {
  url: string;                       // the page (http/https)
  canonical_url?: string;            // <link rel=canonical> or og:url
  source: ListingSource;             // one id per site of D-13 (LISTING_SOURCES), or 'generic'
  detection: 'site' | 'json_ld' | 'heuristic';
  title?: string;
  company?: string;
  location?: string;
  employment_type?: string;          // as on the page; schema.org values lower-cased (full_time, …)
  workplace_type?: 'onsite' | 'hybrid' | 'remote';
  salary_text?: string;              // as written, never parsed into numbers here
  description_text: string;          // plain text, trimmed, at most 60 000 characters
  requirements: string[];
  nice_to_have: string[];
  responsibilities: string[];
  benefits: string[];
  extra_info: { label: string; value: string }[];  // deadline, team, contact, …
  language?: string;                 // BCP 47
  posted_at?: string;                // RFC 3339
  apply_url?: string;                // http/https
  confidence: number;                // 0..1
  captured_at: string;               // RFC 3339, UTC
}
```

Limits (`LISTING_LIMITS`): one-line fields 1 000 characters, list items 2 000, at most 100 items per
list and 50 `extra_info` entries, labels 200, URLs 2 048. `parseListingCapture()` is the checker every
receiver uses: unknown keys, wrong types, unknown enum values, URLs that are not plain http(s) (no
credentials) and dates that do not parse are refused; text is trimmed and capped. `extra_info`
labels are the page's own words; labels taken from JSON-LD are the schema.org property names
(`validThrough`, `identifier`, `industry`, `occupationalCategory`, `educationRequirements`,
`experienceRequirements`), which the panel translates. The badge threshold
(`BADGE_THRESHOLD`) is 0.6: site and JSON-LD detections always pass, heuristic ones by score.

### Messages

All in `src/shared/messages.ts`: one map per direction, a validator per type (exact keys,
types, the capture through `parseListingCapture`), and typed senders (`callWorker`, `callContent`,
`broadcast`). Envelope `{ type, payload }`; answer `{ ok: true, data } | { ok: false, error: { code, statusName? } }`
with `code` one of `invalid_message`, `forbidden_sender`, `invalid_backend_url`, `invalid_token`,
`not_paired`, `permission_missing`, `network`, `api` (with the backend's `status_name`),
`tab_unavailable`, `internal`.

| To the worker | From | Payload → answer |
|---|---|---|
| `listing/report` | content script (top frame of an http(s) page) | `{ capture: ListingCapture \| null }` → `{ stored }` |
| `listing/get` | page | `{ tabId }` → `TabListing` (`{ tabId, capture \| null, edited }`) |
| `listing/scan` | page | `{ tabId, mode: 'auto' \| 'generic' }` → `TabListing` (generic = "Scan this page") |
| `listing/update` | page | `{ tabId, capture }` → `TabListing` (the user's corrections; `edited` true) |
| `settings/get` | page | `{}` → `{ backendUrl, paired, language \| null }` (never the token) |
| `settings/save` | page | `{ backendUrl, token? }` → settings |
| `settings/language` | page | `{ language: 'en' \| 'hu' \| null }` → settings |
| `settings/forgetToken` | page | `{}` → settings |
| `connection/check` | page | `{ force }` → `{ state: 'not_paired' \| 'connected' (displayName, authMethod) \| 'failed' (error, statusName?) }` |

| To a content script | Payload → answer |
|---|---|
| `content/scan` | `{ mode }` → `{ capture \| null }` |
| `content/ping` | `{}` → `{ url }` (is the document the listing came from still there?) |

| Broadcast to pages | Payload |
|---|---|
| `event/listingChanged` | `{ tabId }` |
| `event/settingsChanged` | `{}` |

Every receiver checks the sender before the message: `chrome.runtime.onMessage` only hears this
extension (no `externally_connectable`), and `senderKind()` also refuses a foreign extension id, a
sub-frame and a non-http(s) page. The worker accepts `listing/report` only from a content script
(and only about the sender's own origin) and everything else only from the extension's pages;
pages and content scripts accept only what comes from the worker's script URL. No answer and no
broadcast ever carries the token (a test sends every page request and searches the answers).

**How the flows slice plugs in.** A new request (e.g. `cv/tailor { tabId }` → preview with match
score and gaps, D-11; `cv/download { id, format }`; `application/fill { tabId }`, D-15 to D-17)
is one entry in `WorkerRequests` (and `ContentRequests` for filling), its validator and its
`WORKER_REQUEST_SENDERS` row, and one handler in `src/background/handlers.ts`: the compiler fails
until all of them exist. The panel's CV and Application sections (`PlaceholderSection`) are
replaced by the real ones; "Extract with AI" in the empty state is enabled when the backend
endpoint exists. Backend calls go through `apiClient()` (`openapi-fetch` on the generated
`schema.gen.ts`), with the host permission check in `api.ts`.

### Detection (D-13)

Order: (1) the site reader for the hostname, when the URL is one of its job pages, merged with
the page's JSON-LD (the longer text and the longer list win, `extra_info` is the union):
`detection: 'site'`, confidence 0.9 (0.97 with JSON-LD); (2) schema.org `JobPosting` JSON-LD alone
(`@graph`, arrays, nested values, `@type` as a list or a URL, raw line breaks repaired, HTML or
escaped HTML in `description` turned into text, structured `responsibilities` / `qualifications`
/ `skills` / `jobBenefits` used when richer): `json_ld`, 0.8–0.95; (3) the generic heuristic:
`heuristic`, its score (0–0.85).

Generic score: job-like `h1` +0.2 (titles in English, Hungarian and German, and `(m/w/d)`),
job-like path (`/jobs/`, `/careers/`, `/allas/`, `/stellen…`) +0.1, job-like document title
+0.05, an apply control +0.25, section headings of two kinds +0.25 (three or more +0.35, one
+0.1), employment terms +0.05; a shopping control −0.4, article markup (byline and publish time)
−0.3, structured data or `og:type` saying article/blog/product −0.4. A news article about hiring,
a blog post about interviews and a product page all stay under the threshold (unit and browser
tests).

**Sections.** `collectBlocks()` reads the description in order into headings (h1–h6, a line that
is entirely bold, a short line ending in a colon), items (list items, bullet lines), lines and
label/value pairs (dl, two-cell rows). `classifyHeading()` maps a heading (≤ 80 characters, in
English, Hungarian or German) to nice-to-have, benefits, responsibilities or requirements, tried
in that order ("Preferred qualifications" is nice-to-have; "What you'll get" a benefit). Items
and short lines under a heading belong to it; "Requirements: X" puts X into requirements; a
labelled fact ("Application deadline: …", "Jelentkezési határidő", "Bewerbungsfrist", "Kontakt",
…) goes to `extra_info`. Text before any section heading, and under an unknown one ("About us"),
stays only in `description_text`. Language: a stop-word count (en, hu, de) over the description,
else the page's `lang`.

**Robustness.** Every entry point catches everything (nothing is ever thrown into the page);
walks stop after 25 000 nodes and check a time budget (200 ms per detection); JSON-LD is parsed
from at most 20 scripts of at most 500 KB; descriptions from JSON-LD are parsed with `DOMParser`
(scripts do not run, nothing loads). The content script makes no network call and does not use
extension storage (a unit test reads its sources, the build checks `content.js`).

**Content script: declared on every page, not injected on click.** An automatic badge needs the
detector on the page before the user does anything, so
the content script is declared for `http://*/*` and `https://*/*` (top frame, `document_idle`).
The alternative, injecting on the toolbar click with `activeTab`, needs no broad host access and
shows no "read and change all your data" warning at install, but gives no badge and no
detection until the click. The cost is kept small: on an ordinary page the script runs one cheap
check (hostname and path of the supported sites, a `JobPosting` string in a JSON-LD script, or a
job-like URL/title with an apply control or section headings), twice more at 1.5 s and 4 s for
late-rendering pages, and listens for single-page navigations; only a page that passes runs the
full extraction. A MutationObserver (debounced 600 ms, at most 30 scans a minute) runs on the
single-page sites (the readers marked `spa`) and for 20 s on other pages that
passed the check.

**Single-page navigation.** The Navigation API (`currententrychange`, `navigatesuccess`) and
`popstate` schedule a rescan; a changed URL that is no longer a listing reports `null`, which
clears the badge. A real navigation leaves the old listing behind in the worker; when the tab
finishes loading, the worker pings the content script of the document the listing came from
(`content/ping` to its `documentId`) and drops the listing if that document is gone, so an iframe
loading later does not clear it. The panel asks the same before it shows a listing.

### Side panel and options

The toolbar button opens the side panel (`setPanelBehavior({ openPanelOnActionClick: true })`).
The panel follows the active tab of its own window (`?tabId=` pins one tab, which the browser
tests use). Sections: **Listing** (title, company, location; workplace, employment type, salary
and "edited" badges; requirements, nice-to-have, responsibilities, benefits; more information;
the description behind "Show the full description"; source, how it was found, confidence,
language, posted; the apply link; **Edit** opens a form for every field, lists one item per line,
`extra_info` as "label: value" lines; **Rescan**), **CV** and **Application** (placeholders for
the flows slice), and a footer with the connection: connected as the owner's display name, not
paired (with "Open settings"), or the reason it failed. Nothing detected: an empty state with
**Scan this page** (generic mode; a weak result shows with a "may not be a job listing (N % sure)"
warning and sets no badge) and a disabled **Extract with AI**. A page that cannot be read (a
browser page, or a page loaded before the extension) says so.

Options: backend address, token, **Save** / **Test connection** (both ask for the host permission
of that one origin inside the click, then save; Test then calls `GET /api/v1/me` with the token
and shows "Connected as …" or the localised reason from the backend's `status_name`),
**Forget token**, and the UI language (browser default, English, Magyar).

**Badge.** Per tab, "JOB" from `chrome.i18n` (`_locales`), on the theme's brand colour with white
text, set when the tab's listing passes the threshold, cleared otherwise and when the tab moves to
another document.

**Text and theme.** Every string of the panel and the options page comes from
`src/shared/i18n/locales/{en,hu}.json` (typed keys; lint refuses literal strings in JSX; a test
checks both files have the same keys and placeholders); the manifest's name, description, button
title and badge from `public/_locales/{en,hu}/messages.json`. Language: the one chosen in the
options, else the browser's (`hu*` → Hungarian, anything else English). The theme is the web app's
(`src/theme.ts`, copied from `service/frontend/src/theme.ts`); dark by default (replaced by D-30:
the pages follow the browser's scheme, see "Colour scheme" below).

**Design choices:**

- Plain multi-entry Vite instead of an MV3 plugin (reason above).
- The backend address is an origin only (no path); a new address without a new token drops the
  stored token, so a token never reaches another host.
- The token is kept in `chrome.storage.local` with access restricted to trusted contexts
  (`setAccessLevel`), so it survives browser restarts; the per-tab listings live in
  `chrome.storage.session` (memory) and at most 100 tabs are kept.
- The connection check is cached for a minute for the panel footer; Test connection always asks.
- The user's edits win over automatic rescans of the same page; **Rescan** replaces them.
- Hungarian badge text is "JOB" too: "ÁLLÁS" does not fit the badge's four characters.
- Heuristic detections below 0.6 set no badge; "Scan this page" results below it show with a
  warning.
- "About the role" and similar intro headings belong to no section; their text stays in the
  description.
- `minimum_chrome_version` 116 (side panel opened from the button, per-document messaging).
- The browser-test build adds host permissions for the test backend and the fixture server
  (a test cannot accept Chrome's permission prompt); one browser test checks the release build
  as it is.

### Tailoring, downloads and the tracker (one click)

Extension tailoring flow (A-02, D-11, D-12, D-19, D-26; mockup `docs/mockups/extension-tailor.html`).

**The panel's order.** Listing (title, company, place, badges, the tracker row, "Fields wrong or
missing? Extract with AI"), then **CV** (the one click), then **Details** (sections, more
information, description, how it was found), Application, the connection. The Tailor button is
visible without scrolling on a listing; the details moved below it.

**The tracker row.** The worker looks the tab's listing up (`GET /api/v1/jobs/listings/lookup`
with `url` and `canonical_url`) and its newest tailoring (`GET /api/v1/tailorings?listing_id=&limit=1`,
the full tailoring when ready): *Not saved in CVEnhanced*, *Saved* (or the other statuses by
name), *Applied on <date>*, *Tailored*. **Save listing** posts the tab's capture, with the user's
edits, to `POST /api/v1/jobs/listings` (merged when saved before). **Mark as applied** saves it
first when needed, then `POST /api/v1/jobs/listings/{id}/status {status: applied}`; an archived
listing answers `LISTING_ARCHIVED`, shown as text.

**The one click** (`tailoring/start`). The worker saves (or merges) the listing, then
`POST /api/v1/tailorings {listing_id, language?, template_id?}`: the language defaults to the
listing's (the panel offers en, hu, de, fr, es, it, nl, pt, pl with `Intl` names) and the template
to the main CV's (ATS-classic, Modern two-column, Compact). The answer (202, pending) is followed
by the worker (below); the panel shows "Saving the listing and starting…", "Waiting for its turn…",
"Tailoring your CV to this listing…" and says the panel may be closed. Ready: the match score
(a progress bar with its name), "N of M requirements covered" with ✓/✗ and words for screen
readers, the gaps, "N AI changes were reverted to keep your CV truthful" (D-09), the tailored
headline, summary and first three bullet points of the work experience, **Download PDF**,
**Download DOCX**, the cover letter (**Write a cover letter** → `POST …/cover-letter {}` with the
backend's defaults, formal and medium; followed like the CV; then **Letter PDF** / **Letter DOCX**),
**Open in the web app** (`<backend>/tailoring?id=<id>`, a link that opens a tab) and **Tailor
again** (the form over the result). Failed: the catalogue text of `error_code` and **Try again**
(`POST …/retry`). Errors: `TAILORING_MAIN_CV_MISSING` links the web app's CV editor
(`<backend>/cv`); `AI_NOT_CONFIGURED` shows the notice below; anything else its catalogue text.

**Without AI.** The worker asks `GET /api/v1/info` (reused for a minute). With `ai_configured:
false`, the CV section explains that tailoring needs an AI provider, how to add one (the key file
names, a restart) and links the web app's About page; its button saves the listing and shows the
keyword match of `GET /api/v1/tailorings/match-preview` (score, in your CV, not in your CV),
which needs no AI. A stale answer does no harm: the button still tries to tailor, and
`AI_NOT_CONFIGURED` from `POST /api/v1/tailorings` turns into the keyword match.

**The worker follows what it started** (`src/background/jobs.ts`). Every tailoring (or cover
letter) it starts or finds running (also one started in the web app) becomes a job
`{tailoringId, listingId, target: cv | cover_letter, backendUrl, title, company, startedAt,
status, failures}` in `chrome.storage.local` (ids and the listing's title, no CV content), so a
restarted worker or browser carries on: `resumePolling()` runs at every worker start. It polls
`GET /api/v1/tailorings/{id}` every 2 s for the first minute, then every 5 s; an alarm every 30 s
(`alarms`) wakes a worker Chrome put to sleep. Changes of the stored jobs run one after the other
(read, change, write), so a job added during a poll is never overwritten by the poll's older copy.
A status change is broadcast (`event/tailoringChanged {listingId, tailoringId}`); a panel showing
that listing reloads and answers `{shown: true}`. A finished job without such an answer becomes a
notification ("Your tailored CV is ready" / "Tailoring failed", the cover letter alike; the
listing as message; a click opens the tailoring in the web app). A job is dropped when its
tailoring is gone (404), the token is refused, the backend address changed, the token was
forgotten, after 30 failed polls in a row, or 30 minutes after it started. While something runs,
the panel also asks again every 10 s, in case an event was lost.

**Downloads** (`src/background/download.ts`, `tailoring/download`). The worker fetches
`GET /api/v1/tailorings/{id}/export?format=` (or `…/cover-letter/export`) with the token, checks
the answer's type, and saves it with `chrome.downloads.download` from a `data:` URL (a service
worker has no `URL.createObjectURL`) under the name of `Content-Disposition` (`filename*` first),
made safe for Chrome (no path characters, no characters file systems refuse, no leading or
trailing dots and spaces, no Windows device names, at most 150 characters, the format's
extension). It answers when Chrome reports the download complete (or after 15 s); an interrupted
download is `download_failed`.

**Extract with AI** (`listing/extract`). The content script answers `content/pageText` with the
page's visible main text (the longest of `main`, `[role=main]`, `article` when it has 200
characters or more, else the body; the browser's `innerText`, so hidden parts are left out; at
most 60 000 characters), the title and `lang`. The worker sends it to `POST /api/v1/jobs/extract`
with `url` and, when the tab's capture is of the same page, that capture as `partial`; nothing is
stored. The panel shows the answer in the edit form under "Check what the AI read", with the
number of items the backend left out because the page does not contain them; **Use these
fields** stores it as the user's edit of the tab's listing (automatic rescans keep it).
`AI_NOT_CONFIGURED` gets the notice above.

**Messages** added to `src/shared/messages.ts` (validators and sender rows included; every one
from the extension's pages only): `listing/lookup`, `listing/save`, `listing/markApplied`
(`{tabId}` → `RemoteListing`), `listing/extract` (`{tabId}` → `{capture, dropped, droppedFields}`),
`tailoring/start` (`{tabId, language | null, templateId | null}` → `RemoteListing`),
`tailoring/retry`, `tailoring/coverLetter` (`{tabId, tailoringId}` → `RemoteListing`),
`tailoring/download` (`{tailoringId, document: cv | cover_letter, format: pdf | docx}` →
`{filename}`); to the content script `content/pageText`; the event `event/tailoringChanged`.
`RemoteListing` is `{paired, backendUrl, aiConfigured, listing: {id, status, appliedAt} | null,
tailoring: {id, listingId, status, errorCode, language, templateId, result, coverLetter, webUrl}
| null, matchPreview, matchPreviewError}`; its types come from `schema.gen.ts`. Ids must be UUIDs,
the language a BCP 47 tag, the template one of the contract's. New error codes: `no_listing`,
`page_empty`, `download_failed`, `download_too_large`. The panel translates the backend's status
names of the AI, jobs, tailoring and rendering errors it can meet.

**Permissions** added: `downloads`, `notifications`, `alarms` (reasons in `extension/README.md`).

**Tests.** Vitest: the worker's flows against a fake backend (lookup and its mapping, save, mark
as applied, the one click with the user's edits, defaults, without AI, main CV missing, retry,
cover letter, extract with and without the detector's capture, error mapping: catalogue names,
`HTTP_502` for another shape, `network`, a missing host permission, never the token in an answer),
the polling state machine (pending → running → ready with broadcasts, a notification only when no
panel answers, its click, failure in Hungarian, the letter, misses and giving up, dropped jobs, a
job added during a poll, the timer's 2 s then 5 s, a restarted worker that resumes from storage,
the alarm, a left-over alarm cleared), download naming and the download itself, the page text,
the message validators, and the panel (tracker, the one click to the result, an event for another
listing not answered, language and template chosen, downloads and their errors, the letter, retry,
tailor again, without AI, main CV missing, not paired, lookup failed, the fallback refresh,
Hungarian, Extract with AI and its review). Playwright against a stack on the fake AI provider:
the whole flow, files checked on disk; the panel closed until the notification; Extract with AI;
and, against a stack without AI, the notice and the keyword match; axe in every state.

**Design choices:**

- **The panel's order changed**: the CV section sits between the listing's summary and its
  details, so "Tailor CV" is visible without scrolling. The details are their own section.
- **Notifications** need the `notifications` permission (Chrome shows "Display notifications" at
  install); asking for it at run time would interrupt the one click with a prompt. A panel that
  shows the listing answers the worker's event, so the user is not notified about what they see.
- **`alarms`** is added as a backstop for a sleeping worker (no install warning); polling itself
  runs on a timer while the worker is awake.
- **Jobs live in `chrome.storage.local`**, not `session`, so a browser restart in the middle still
  ends with a notification; they hold ids and the listing's title and company, nothing of the CV.
- **Downloads go through `data:` URLs**, which Chrome takes up to 2 MiB (a file of about 1.5 MB);
  a bigger file is refused with `download_too_large` and a hint to use the web app. Tailored CVs
  and letters are far smaller (measured on the sample CV without a photo: PDF about 40 KB, DOCX
  about 6 KB; a photo is at most 800 px JPEG). The alternative, an offscreen document for `blob:`
  URLs, needs another permission and page.
- **The cover letter is downloaded on request**, not automatically when it is ready.
- **Mark as applied** is offered while the listing is not saved or *saved*; other statuses are
  left to the web app's tracker. It uses the time of the click.
- **"Tailor again" over a ready tailoring** starts a new one (the newest is the listing's current
  one); the earlier ones stay in the web app.
- **The language choice** lists the web app's nine languages; the default is the listing's
  language (the backend's own default), shown with its name.
- **Extract with AI** is offered in the empty state and, for a detected listing, as "Fields wrong
  or missing?"; its result replaces the tab's listing only after "Use these fields", as the user's
  edit. The page text is the browser's rendered text of the main content, at most 60 000
  characters.
- **The honesty note** is shown in the brand colour, not as a warning: reverted changes mean the
  check worked.
- **No polling by the panel** apart from a refresh every 10 s while something runs; the worker owns
  the polling (as the brief asks), the panel listens.
- Long backend calls (AI extraction, exports) keep the worker awake with a trivial extension call
  every 20 s; a real AI provider's long answers are not measured here (no key may be used).

### Filling application forms (autofill)

Extension autofill flow (A-03, D-15 to D-17, D-26; backed by "Autofill and answer library"; mockup
`docs/mockups/extension-autofill.html`). The Application section sits between the CV section and
the listing's details, and also shows on a page without a listing (an application page usually has
none).

**On the owner's click, never by itself (D-15).** **Fill application** in the panel sends
`autofill/fill {tabId, overwrite}`. The worker injects `autofill.js` with
`chrome.scripting.executeScript({target: {tabId, allFrames: true}, files: ['autofill.js']})`: the
autofill script is never declared on pages. Chrome injects into every frame the extension may
read: the page and its frames of the same site through `activeTab` (granted by the toolbar click
that opened the panel) or a host permission the owner granted; frames of other sites without
access are skipped silently (measured with Playwright 1.65's Chromium on the release build: a declared content script's
match patterns do **not** allow `executeScript`). The script registers once per frame
(a second injection finds the first one alive). When not even the page may be read, the worker
asks the detector's content script (declared on every page) for the address, and the panel shows
**Allow access and fill**, which calls `chrome.permissions.request` for that one origin first
thing in the click and then fills; the frames' scans name their child frames' origins, so a form
in another site's frame the extension could not reach gets the same offer ("Part of this form is
in a frame from …"). An about:blank frame is not entered.

**Scanning** (`src/autofill/scan.ts`, `labels.ts`). A walk in page order through the frame's
document and every shadow root it may enter (open roots, and closed roots of custom elements
through `chrome.dom.openOrClosedShadowRoot`), at most 60 000 elements. A field is a visible,
enabled control (a layout box and no hidden ancestor, so a wizard's other steps stay out; a hidden
file input, radio or checkbox counts when its label or parent shows): text-like inputs (`text`,
`email`, `tel`, `url`, `number`, `date`, `month`), textareas, selects (multiple → `checkbox_group`),
radio buttons by name (one field), checkboxes by name or in a fieldset with a legend (a
`checkbox_group`, else one `checkbox`), file inputs (with `accept`), editable comboboxes
(`role="combobox"`, `aria-autocomplete`, a `list`), select-only dropdowns (a `button type="button"`
with `aria-haspopup="listbox"`, a non-input `role="combobox"`), and ARIA radio groups. Never
passwords, hidden, search, range, colour or button inputs, and no decoys (`aria-hidden` text
fields, honeypots). The label, in order: a Workday-style `data-automation-id="formField-…"`
container's label, `aria-labelledby`, `label[for]` and a wrapping label (also a label of a
component's shadow host), a fieldset's legend for a group or a lone control in it, the text right
before the control (a sibling, or before its own container), `aria-label`, `title`; the required
marks (`*`, "(required)", "(kötelező)", "(Pflichtfeld)") are cut off and make the field required,
like `required` and `aria-required`. The accessible name goes as `aria_label` when it differs, the
placeholder, the hint (`aria-describedby`, a hint element in the field's own container), the last
heading or legend before the field as `section_heading`, the options (a select's, the boxes'
labels, a listbox's options when they are in the DOM, a datalist's), `name` (or the
`data-automation-id`), `id_attr`, `max_length`, `autocomplete_attr`. Keys are `k<n>` per frame; the
worker prefixes them `f<frame>.` for the one plan of all frames (at most 300 fields; the rest are
counted as not read).

**Filled fields are kept.** A field that holds a value (text, a chosen option that is not a
placeholder, a select whose option the page or the owner chose — the browser's own first-option
default does not count —, a checked box, a chosen file) is left alone and not sent at all; with
**Overwrite filled fields** it is sent with `current_value` (option values, `true`/`false`,
`file`), so the plan tells an equal value from one it would replace (`REPLACES_CURRENT_VALUE`, shown
amber), and filled.

**Filling** (`src/autofill/fill.ts`, `run.ts`), in page order, frame by frame. Text through the
native value setter of the element's prototype chain, then `focus`, `focusin`, `input`
(`insertReplacementText`), `change`, `blur`, `focusout` (React's value tracker, Vue's `v-model`
and Angular's value accessor all see it; a unit test checks React state with a real React form).
A select by the option's value (else its label); radio buttons and checkboxes by `click()` on the
input, set through the native `checked` setter only when the page prevented the click; dates and
months as `YYYY-MM-DD` / `YYYY-MM`; an editable combobox by its option when the list is in the DOM,
else by typing the label and waiting up to 1.5 s for suggestions, then clicking the one that is or
starts with the value ("Budapest" → "Budapest, Hungary"), else keeping the typed text; a dropdown
button by opening it and clicking the option, else Escape and "needs you". Files: the worker
fetches `GET /api/v1/autofill/files/{kind}` with the token (at most 10 MB, `application/pdf`
checked), names it as the plan says, and hands the bytes (base64) only to the frames whose fills
attach it; the script builds a `File`, puts it into a `DataTransfer` and sets `input.files`, then
`input` and `change`. The attach path is per kind: `file_kind` on a fill (`cv` | `cover_letter`,
absent = `cv`) picks the plan's `file` or `cover_letter_file` (`/files/cover_letter?tailoring_id=`),
so a later kind is one entry in `fileRequestFor`. **Never submit (D-15):** the only clicks are on
radio and checkbox inputs, `role="option"` / `role="radio"` elements and buttons of type `button`
with `aria-haspopup="listbox"` whose name does not read like submit/next/apply (in en/hu/de)
(`isSafeToClick`); no key that could submit is pressed; while a frame fills, a capture listener
stops every `submit` event of its documents and shadow roots. **Never a sensitive question
(D-17):** a fill the plan marks sensitive reaches the frame as `skip` without a value (the worker
strips it), and the script's own classifier (`sensitive.ts`, the backend's word lists in en/hu/de:
label, accessible name, placeholder, name and id, autocomplete, options, a short section heading,
self-identification sections) refuses a field it calls sensitive even when the plan would fill it.
A planned value that could not be put in is undone and the field shown red (required) or amber.

**Marks and the bar.** Outline through the element's style object (CSSOM, allowed under a page's
CSP), the page's own outline kept and put back: green `fillMarks.filled` 2 px solid from the
profile, CV or library; amber `fillMarks.review` 3 px (an AI draft, `needs_review`, confidence under
0.7, a replaced value); grey `fillMarks.sensitive` 2 px dashed (left for you); red
`fillMarks.missing` 3 px (required and empty). A hidden upload or box marks its label or parent.
The bar is a `<div>` in the top frame (else the frame with the most fields) with an open shadow
root and a constructed style sheet (`overlay` colours of the theme): the title, "Filled N · Review N
· Left for you N (sensitive) · Missing N" (a polite live region), a status line, and **Next field
to review**, **Undo fill**, **Save answers**, close (×, also Escape: removes the marks and the bar,
the values stay). Its buttons act only on trusted clicks (a page script cannot press them) and go
to the worker (`autofill/barAction`), which does what the panel's buttons do. The owner's edits of
marked fields are followed: a red field filled turns unmarked (`done`), an amber one changed turns
green, an emptied required one red; the frame reports its counts (`autofill/frameUpdate`) and the
worker updates the bar and the panel (`event/autofillChanged`). **Next field to review** cycles
through the amber, red and grey fields over all frames in page order (scroll into view, focus, a
short pulse). **Undo fill** restores every field the last fill changed (values, choices, boxes, the
previous files) with the same events, and removes the marks and the bar.

**Save answers (D-16)** collects from every frame, as the fields hold them now: AI drafts and
library answers (kept or edited), and the owner's answers to questions the plan left open or that
held typed text before the fill — not sensitive questions (the plan's word, the script's check, and
the worker's check once more), consents, contact, date or file fields, nor values from the profile,
CV or listing — at most 100, the question being the label (else the accessible name or
placeholder), a choice's answer its option labels. `POST /api/v1/autofill/answers/learn` with the
page address, the listing and the language; the panel and the bar show created/updated/unchanged
and how many the backend left out.

**The listing a fill is for.** In order: the tab's detected listing when it is this page and saved
(lookup by URL); the saved listing the panel last showed in this tab, remembered for two hours, when
the page is on its site, its canonical address's or its apply link's site, or the tab was opened
from that tab (`chrome.tabs.onCreated` `openerTabId`); the listing of the page the owner came from
(`document.referrer`, looked up). A listing the backend no longer has (`LISTING_NOT_FOUND`) is
forgotten and the plan made without it. The panel shows "For: <title> at <company>" before the
fill, or that the main CV will be attached.

**Privacy** (in detail in `extension/README.md`): the plan request carries only the field
descriptors, the page's origin and path (no query or fragment), title and language, and the
listing id; current values only with overwrite and only of fields that hold one. Nothing of the
page's other content leaves the browser. The worker stores per tab (`chrome.storage.session`) the
run's id, frames (document ids), counts, outcomes and the remembered listing (id, title, company,
origins) — no field values.

**Messages** added (`src/shared/messages.ts`): to the worker `autofill/status`, `autofill/fill`,
`autofill/undo`, `autofill/next`, `autofill/save` (`{tabId}` → `AutofillView` or `{found}`, from
the extension's pages), `autofill/frameUpdate` and `autofill/barAction` (from the autofill script
in any frame: a new sender kind `frame` for a content script in a sub-frame, which `senderAllowed`
accepts where a request names `frame`; `listing/report` still needs the top frame); to the
autofill script in one document (`documentId`) the `AutofillRequests` `autofill/scan`, `apply`,
`undo`, `focus`, `collect`, `bar`, `clear`, `ping`, validated by their own table; the detector and
the autofill script answer only their own family (`content/` / `autofill/`, `isMessageOf`), so
their listeners in one frame do not cut each other short; the event `event/autofillChanged`; error
codes `no_form`, `no_fill`. Types in `src/shared/autofill.ts` (`FieldFill`, `FrameScan`,
`AutofillView`, …).

**Build.** `vite.autofill.config.ts` builds `autofill.js` as one classic script like the content
script; the build fails over 140 KiB (now about 48 KiB) or when it mentions storage or a network
API. A unit test reads the script's sources for storage, network, `eval`, `innerHTML`, `submit(` and
`requestSubmit`.

**Tests.** Vitest: label resolution (label[for], wrapping, aria-labelledby, aria-label, nearby
text, legends, Workday containers, shadow hosts, help text), scanning (types, options, groups,
required, filled fields kept or sent with overwrite, hidden steps and decoys, shadow roots and
custom dropdowns, child frames, the 300 limit), filling (React state through the native setter vs
a plain assignment, selects and radios in React, option matching, dates, the file through a
DataTransfer, a combobox with late suggestions, a dropdown button, what may be clicked), the
sensitive check (every category in en/hu/de, options, headings, look-alikes), a run (overwrite off
and on, the plan overruled on a sensitive field, marks in the theme colours, the owner's edits,
undo with events, the submit guard, collected answers, focus), the bar (texts en/hu, region, buttons,
Escape, untrusted clicks ignored), the worker (frames, keys, the plan request without query or
current values, the file to the right frame, sensitive values stripped, unreachable frames, access
asked, no form, contract limits, a missing file, the cover-letter kind, the listing: detected,
remembered by site or opener, by referrer, expired, deleted; next over frames, undo, save with the
worker's sensitive check, frame updates and their senders, the bar's close, a page gone), the
panel (fill with overwrite, the listing line, next/undo/save, access asked and refused, errors,
not paired, events, Hungarian, the employment-type badges). Playwright (`e2e/autofill.spec.ts`,
the forms described in `extension/README.md`) on the fake-AI stack: values, the attached file's
name, sensitive questions untouched, nothing submitted, the bar, Next/Save answers/Undo, the
answer in the web app's library, the remembered listing with its tailored CV, a framework's
controlled inputs, a kept field, a multi-step wizard filled step by step, a German form, a
cross-origin frame filled and a blocked one named; axe on the panel before and after.

**Design choices:**

- **Injection on click, plus site access on request.** `activeTab` covers the page when the panel
  was opened from the toolbar on it; a form reached later in the same tab on another site, or in
  another site's frame, needs the owner's grant for that one site (**Allow access and fill**),
  which stays until removed in Chrome's extension settings. The alternative — a permanent content
  script in all frames of every page — would fill without a prompt but put the filler into every
  frame of every page. Not testable in Playwright: the toolbar click (activeTab) and Chrome's
  prompt; the browser-test build has the fixture origins granted instead.
- **Filled fields are not sent** (overwrite off): the plan never sees what the owner typed. With
  overwrite on they are sent, so the backend can tell equal values from replaced ones.
- **The browser's implicit first option of a select counts as empty**, an option the page marked
  `selected` as filled; a checked radio as filled, whoever checked it.
- **Amber below confidence 0.7**, besides the plan's `needs_review` and every AI draft.
- **A planned value that could not be put in** shows red when required, else amber ("needs you").
- **"Next field to review"** also visits red and grey fields, in page order.
- **Undo restores the last fill only**; a second fill (the next step, or again) starts a new one.
- **Close (×) removes the marks and the bar**, not the values; the panel keeps the counts.
- **Save answers** keeps library answers and AI drafts as the owner left them, and typed answers
  to open questions, but not choices the page had preset before the fill, nor contact, date or
  file fields, nor anything that came from the profile or the CV.
- **The remembered listing** holds for two hours and only on its own sites or in a tab opened from
  it, so a later application elsewhere in the same tab is not filed under it.
- **The bar is an open shadow root** (readable by accessibility tools and the browser tests; the
  page's styles still cannot reach in) whose buttons act only on trusted events.
- **The page address sent is origin and path** (no query or fragment); the backend stores it with
  the plan and as an answer's source host.
- **Employment types**: schema.org's values get names in en/hu (Full-time, Part-time, Contract,
  Temporary, Internship, Volunteer, Per diem, Other); anything else shows as the page wrote it. The
  clipped description fades out (`fadeOutMask`) above its link, which moved 6 px down.

### Importing the owner's profile (LinkedIn)

Extension profile import (D-06, D-26, D-30; backend side in "CV import and improvement suggestions"
→ "From the owner's LinkedIn profile"; mockup `docs/mockups/extension-profile-import.html`).

**The shape** (`src/shared/profile.ts`; the contract's `ProfileCapture` mirrors it, limits
included, and the backend accepts exactly this):

```ts
export interface ProfilePosition {
  company: string;
  title: string;
  location?: string;
  employment_type?: string;          // as the page writes it ("Full-time", "Teljes munkaidő", "Vollzeit")
  start: string;                     // YYYY-MM or YYYY; the page's own words where they could not be read
  end?: string;                      // absent: the current position
  description_lines: string[];
}
export interface ProfileEducation { school: string; degree?: string; field?: string; start?: string; end?: string; grade?: string; description_lines: string[] }
export interface ProfileCertification { name: string; issuer?: string; issued?: string; url?: string }
export interface ProfileLanguage { language: string; proficiency_text?: string }
export interface ProfileProject { name: string; start?: string; end?: string; url?: string; description_lines: string[] }
export interface ProfileCapture {
  profile_url: string;               // https://www.linkedin.com/in/<handle>/
  name?: string;
  headline?: string;
  location?: string;
  about?: string;
  experience: ProfilePosition[];     // grouped positions come one by one, each with the company
  education: ProfileEducation[];
  skills: string[];
  certifications: ProfileCertification[];
  languages: ProfileLanguage[];
  projects: ProfileProject[];
  captured_sections: ProfileSection[]; // 'intro' | 'about' | 'experience' | 'education' | 'skills' | 'certifications' | 'languages' | 'projects'
}
```

Limits (`PROFILE_LIMITS`): profile address 200 characters, name 200, headline and place 300, About
5 000, one-line fields 300 (employment type and grade 100, a language 100, its level 200, a skill
200), dates 40, description lines 2 000 each and 50 per entry; at most 100 positions, 50 schools,
200 skills, 100 certifications, 50 languages, 50 projects. `parseProfileCapture()` is the checker
every receiver uses: unknown keys, wrong types, `null`, lists over their limit, a credential or
project address that is not plain http(s), a required field left empty, an unknown or repeated
section, and a `profile_url` that is not the normalised address of a profile are refused; text is
trimmed and capped. `profilePageOf(href)` tells a profile page from its address alone: https on
`linkedin.com` or a country subdomain, `/in/<handle>/` (the profile) or
`/in/<handle>/details/<experience|education|skills|certifications|languages|projects>/` (a
section's "Show all" page), the address normalised to `https://www.linkedin.com/in/<handle>/`
(handle in lower case).

**Reading a page** (`src/content/profile.ts`, in the content script). Only on the panel's "Read
this page" (`content/readProfile`), never on its own; it reads the page the tab shows, only what is
visible (elements with `hidden`, `display: none`, `visibility: hidden` and the `visually-hidden`
copies for screen readers left out), and makes no network call. The profile page gives the top
card (name, headline, place), About and the first entries of each section; a section's "Show
all" page gives every entry of that section and nothing else. A section is the `<section>` around
its anchor (`#experience`, `#education`, `#licenses_and_certifications`, `#skills`, `#languages`,
`#projects`, `#about`); an entry is an outermost list item, read as its visible lines and the
description blocks (`.inline-show-more-text`) of its sub-components. A company entry whose
sub-components hold positions (and whose own lines have no dates) is a group: each position
becomes an entry with the company, the group's employment type and place as defaults. Lines are
told apart by their content, not their position: a date range ("Feb 2023 - Present · 1 yr 10
mos", "2018. márc. – 2021. dec.", "März 2022 – Heute · 2 J. 10 Mon."; the duration after " · "
ignored), an employment type, a duration, a workplace word ("Hybrid", "Hibrid", "Vor Ort"; left
out of the place), an issue date ("Issued May 2022", "Kiállítva: 2022. máj.", "Ausgestellt: Mai
2021"), a grade, a credential id, an "Associated with" line. Dates are normalised to `YYYY-MM` or
`YYYY` (month names and abbreviations in English, Hungarian and German); "Present", "jelenleg",
"heute" (and the like) end nothing. A position whose dates cannot be found is not sent, but
counted (`skipped`), and the panel says so. A link `…/details/<section>` in a section marks it as
shown only in part (`truncated`).

**Collecting** (`src/background/profile.ts`). The worker asks the tab's content script which
profile page it shows (`content/profilePage`, from the address only, checked again by the
worker), has it read the page on the click, checks the reading (`parseProfileRead`: the page kind,
the capture, the profile it belongs to must be the tab's), and merges it into what was read of
that profile (`mergeProfileRead`): a "Show all" page replaces what the profile page showed of its
section, the profile page never replaces a section read from its "Show all" page, reading a page
again replaces what it gave before. The collection lives in `chrome.storage.session` under
`profile:<address>` (in memory, gone when the browser closes; at most five profiles, the oldest
dropped). **Send to CVEnhanced** posts the collection to `POST /api/v1/cv/imports/profile` with the
token (as every call, D-26), remembers the import's id with the backend address, and the panel
links its review (`<backend>/cv-import?import=<id>`, a new tab). **Clear** forgets the profile.
When a tab finishes loading a page, and after every change, the worker broadcasts
`event/profileChanged {tabId}`; the panel asks again then, on `event/listingChanged` (a single-page
navigation) and when it gets the focus back.

**The panel** (`src/sidepanel/ProfileSection.tsx`, `useProfile.ts`). On a profile page the
**Profile** section takes the listing's place (and the CV section and the listing's details are not
shown; Application stays): the guidance "Import your own profile" (own profile only, nothing is
read before the click, open "Show all" and read that page too), which page this is ("This page:
your profile", "This page: all of “Experience”"), **Read this page** (or "Read this page again"),
**Clear**, what was read so far per section ("Experience: 6 positions from the details page",
"Skills: 2 skills from the profile page" with "the profile page shows only the first ones: open
“Show all” and read that page too", "1 entry could not be read (no dates found)"), **Send to
CVEnhanced** (or "Send again"; off while nothing is read) with what happens next (an import,
without AI; the CV changes only when applied in the web app), "Pair the extension…" with a link to
the options when no token is stored, and after sending "Sent. The import is ready to review." with
**Review in the web app**. Errors in their words (`no_profile`, the backend's
`CV_IMPORT_PROFILE_EMPTY`, `PAYLOAD_TOO_LARGE`, the connection's).

**Messages** added (`src/shared/messages.ts`, validators and sender rows; all from the extension's
pages): `profile/get`, `profile/read`, `profile/clear`, `profile/send` (`{tabId}` → `ProfileView`
`{tabId, page: {profileUrl, kind} | null, paired, collected: {name, sections: [{section, count,
from: main | details, truncated, skipped}], updatedAt} | null, sent: {importId, reviewUrl} |
null}`); to the content script `content/profilePage` (`{}` → `{url, profile}`) and
`content/readProfile` (`{}` → `{read: ProfileRead | null}`); the event `event/profileChanged`;
the error code `no_profile`.

**Privacy.** Nothing of a profile is read before the owner's click, and only the page shown; what
was read stays in the worker's memory until the browser closes or **Clear**; it leaves the
browser only on **Send to CVEnhanced**, to the owner's backend. The content script still never
calls the network or reads extension storage (its sources and the built `content.js` are checked;
`content.js` is now about 51 KiB of its 80 KiB).

**Tests.** Vitest: the reader against synthetic profile pages (`test/fixtures/profile/`: a
fictional person and companies; the profile page and the experience and skills "Show all" pages
in English, a profile page in Hungarian, a profile page and an experience page in German; grouped
positions, the present words, an entry without dates, hidden copies), its date reading (en/hu/de
ranges, single and issue dates, lines that are not dates), the checker and the addresses, the
merge, the worker (reads only on the click, the "Show all" page replacing the section, the body
sent with the token, the review link, a reading of another profile refused, not paired, the
backend's refusal, at most five profiles), the messages, and the panel (the section instead of
the listing, the guidance, reading, the counts and notes, following the tab to a "Show all" page,
sending and the link, pairing first, the refusal, clearing, Hungarian). Playwright
(`e2e/profile.spec.ts`): the synthetic pages served under the site's address by a page route
(`--host-resolver-rules` maps the site's name to this machine as well), the panel opened on the
profile, read, "Show all" clicked in the tab, read again, sent; the import checked in the backend
(six positions, the skills, the CEFR levels, a `level_mapped` flag), the review link opening the
web app's review with the profile badge, the import merged into the main CV through the API (the
positions there) and the sample restored for the other specs; axe on the panel in both schemes.

**Design choices:**

- **Reading needs the click, the badge does not change.** The toolbar badge stays the listing's
  ("JOB"); a profile page sets none, and nothing of it is read on load. The panel recognises the
  page from its address (the content script answers with `location.href` only).
- **The tab is followed by events, not by reading the tab's address**: the extension has no
  `tabs` permission (and no host access to the site), so the worker asks the declared content
  script which page it shows; a tab opened before the extension was loaded shows the listing's
  empty state until it is reloaded (its "Scan this page" still works).
- **Dates are normalised in the extension** (`YYYY-MM` / `YYYY`, as the brief's type says) **and
  read again by the backend** (month names in en/hu/de, the present words), so a page whose words
  the reader does not know still reaches the review as a flagged value, not a silent loss.
- **A position without dates is not sent**: the type needs a start (as the CV does); the panel
  counts it ("1 entry could not be read"), so it is not lost silently.
- **One date of a school is its end** (graduation); a project's or a position's single date is its
  start.
- **The collection is per browser session** (`chrome.storage.session`, five profiles at most), so a
  profile read by mistake does not stay on the disk; the owner reads the pages again after a
  browser restart.
- **"Send again" is offered after a send**: a second send makes a second import (the first stays in
  the web app's list); the review link always points to the latest.
- **A details page of another section than the six** (recommendations, activity) is not a profile
  page for the panel.

### Colour scheme (light and dark)

The side panel and the options page (D-30) follow the browser's colour scheme (`prefers-color-scheme`), also when it changes while they are
open; the options page's new **Appearance** section has **Colour scheme**: System (follow the
browser, the default), Light, Dark. The setting is kept with the others in `chrome.storage.local`
(`colorScheme`; absent = System), shown in `settings/get` (`SettingsView.colorScheme`) and saved
with `settings/colorScheme`, which tells every open page (`event/settingsChanged`): a page switches
at once. Mantine runs in its `auto` scheme for System (it listens to the media query) and with
`forceColorScheme` for Light and Dark; a colour scheme manager that stores nothing keeps the
setting the only source; `boot()` sets the scheme before the first render, so a page does not
flash the other one. The palette is unchanged (`src/theme.ts` still equals the web app's theme,
`scripts/check-theme-sync.mjs`); the light scheme uses Mantine's light shades with the theme's
`--mantine-color-dimmed` (gray 7) as the web app does. The autofill bar on a page follows the same
setting (`BarState.colorScheme`): System uses the page's `prefers-color-scheme`, Light and Dark are
fixed; its light colours are `overlayLight` (white, gray 0 and 3, text gray 7 and 9 — over 7:1 —,
the brand's shade 8 for the primary button and the focus ring), its dark ones `overlay` as before.

Tests: Vitest (the options' choice and the page following it, the bar's classes and both colour
sets, the validators), Playwright (`e2e/appearance.spec.ts`: System follows the emulated scheme,
Light and Dark win over it on the options page and the panel at once, the choice survives a
reload, back to System; every spec's axe check of the panel and the options page now runs in the
dark and the light scheme, `expectAccessible` in `e2e/fixtures.ts`; the autofill bar's axe check
in both).

**Design choices:**

- **System is the default**, also for a browser that was set up before (the extension was
  dark-only; the brief asks to follow the browser).
- **New colour literals only in `src/theme.ts`**: `overlayLight` for the bar (Mantine's own light
  shades); no existing value changed, so the sync check with the web app still passes.
- **The badge and the icons stay** the brand's shade 8 with white text, which reads on light and
  dark toolbars alike.

### Adding sent applications to the tracker (A-09)

Automatic sent-application tracking (A-09, D-15, D-26; mockup
`docs/mockups/extension-auto-applied.html`). The extension never submits a form (D-15 stays); when
the owner sends one, the extension records it in the tracker and tells the owner, with Undo.

**Backend and web app (additive).** Migration `jobs/migrations/00004_status_origin.sql` adds
`origin TEXT NOT NULL DEFAULT 'manual'` to `jobs.listing_status_change` (expand-only; previous
releases keep writing `manual`). `POST /api/v1/jobs/listings/{id}/status` takes an optional
`origin` (`manual` | `extension_auto` | `extension_manual`; absent = `manual`), returned on each
`StatusHistoryEntry` (`origin`) and on `ListingSummary` (`status_origin`, latest status change's
origin), and recorded in the status-change metric and audit payload. Moving to `applied` with
`extension_auto` wakes the reminders job identically to a manual move. In the web app (`/jobs`),
the status timeline labels `extension_auto` ("Added automatically by the browser extension when
you sent the application") and `extension_manual` ("From the browser extension"), the list shows
an "Added automatically" badge on listings whose latest status came from `extension_auto`, and a
listing saved from an application page alone (empty description) shows a prompt to complete its
details.

**Signals and state machine** (`extension/src/shared/sent.ts`, `src/autofill/sent.ts`,
`src/background/sentMachine.ts`, `src/background/sent.ts`):

- **Strong (`sent/signal`):** in a frame the extension filled (`autofill/sent.ts`, `SentWatch`),
  a trusted (`event.isTrusted` + active user activation) `submit` event of that form (or another
  form in the frame whose send control reads as a final submit, not a wizard "Next" step), or a
  trusted click on its send control followed within 15 s (`CLICK_WINDOW_MS`) by navigation, form
  reset, or filled fields disappearing.
- **Medium (`sent/submit`):** in the content script (`content/index.ts`, top frame, armed only on
  a detected listing page, a URL that looks like an application page, or when the worker says the
  tab holds a listing or pending send), a trusted `submit` of a form that looks like an
  application form (a CV/résumé file input, or ≥ 4 fields including a name and email, with a
  final-submit control in English, Hungarian or German; newsletters, search boxes and logins are
  ignored).
- **Confirmation (`sent/confirmed`, `content/sentWatch`):** within 30 minutes (`CONFIRM_WINDOW_MS`)
  in the same tab, a confirmation URL on a supported application host or a visible heading, alert,
  status or title matching multilingual en/hu/de confirmation phrases (excluding questions and
  unrelated thanks like "Thank you for subscribing").

Decisions (`sentMachine.ts`): `strong`, `medium + confirmed`, or `confirmed` alone with a known
listing for the page marks the listing as applied (saving it first if needed, or building a
minimal `confidence: 0` capture from the application page when no listing is known). `medium`
alone only suggests ("Did you just apply?"). When the options setting **Add sent applications to
the tracker automatically** (`autoApplied`, default on) is off, every automatic mark becomes a
suggestion. Listing resolution reuses autofill's order: current page capture → remembered saved
listing (same site, apply link origin, or inherited from opener tab within 2 hours) → tab trail →
referrer lookup. Idempotent: listings already `applied` or beyond are left alone, and a listing
handled within 24 hours (`REPEAT_MS`) is ignored on repeat signals (including after Undo).

**Feedback and UI.** Marking automatically creates a Chrome notification ("Marked as applied:
`<title>` at `<company>`") with **Undo** (restores `saved` with `origin: extension_manual`) and
**Open tracker** buttons, and shows `SentNotice` at the top of the side panel (also when OS
notifications are off). The panel's `TrackerRow` shows `Applied on <date> (added automatically)`
for `extension_auto`. Suggestions show **Mark as applied** (`extension_manual`) and **Not now**.
Options adds the **Applications** section with the toggle.

**Privacy and permissions.** No new browser permission is added (reuses existing `notifications`,
`storage`, `scripting` and the declared content script). Nothing typed into any form leaves the
browser: page scripts send only `{fieldCount, cvAttached}` to the worker; only the listing capture
(as today) and the status change reach the backend (D-26).

**Messages** added (`src/shared/messages.ts`): from frames `sent/signal`; from the top-frame
content script `sent/submit`, `sent/confirmed`; from extension pages `sent/status`, `sent/undo`,
`sent/accept`, `sent/dismiss`, `settings/autoApplied`; to the content script `content/sentWatch`;
event `event/sentChanged`.

**Tests.** Backend: unit, handler and Postgres integration tests for `origin` on status changes,
history, summary, metrics, audit and follow-up reminders. Frontend: Vitest for timeline labels,
list badge and minimal-listing notice. Extension Vitest: form heuristics and en/hu/de confirmation
patterns incl. negatives (`shared/sent.test.ts`), pure state machine (`background/sentMachine.test.ts`),
worker integration (`background/sent.test.ts`: save+mark, minimal capture, click+navigation,
medium+confirm, tab inheritance, referrer lookup, idempotency, Undo, notifications, setting off,
unpaired), `SentNotice.test.tsx`, `TrackerRow` auto label (`TailorFlow.test.tsx`), options toggle
(`OptionsApp.test.tsx`). Extension Playwright (`e2e/sent.spec.ts`): autofill+submit→auto-applied,
notification, web app origin check and Undo; newsletter negative + separate application page +
confirmation page; setting off→suggestion and manual accept; axe in light and dark schemes.

**Design choices:**

- **Default on** for "Add sent applications to the tracker automatically", matching A-09; turning
  it off still keeps one-click suggestions.
- **24-hour repeat suppression** (`REPEAT_MS`), including after Undo, so navigating back to a
  confirmation page does not re-mark an application the owner just undid.
- **Minimal capture fallback** (strong signal on an application page with no prior listing) saves
  a `confidence: 0` listing with the page title and URL and flags it in the panel and web app for
  the owner to fill in, rather than dropping the application silently.
- **Same-origin confirmation** without a preceding submit still requires the tab to know a listing
  for that site (or inherit one from its opener), preventing unrelated confirmation pages from
  creating noise.

## Job discovery, sources, search profile and alerts

Added to combine the job discovery and alerting engine directly into CVEnhanced. Everything runs inside the one CVEnhanced application, database
and Editorial Atelier web shell; job board names appear only for
source configuration, feed filters, links and attribution.

### Module boundaries, schemas and error ranges

- **`internal/platform/geo`**, **`internal/platform/lang`**, and **`internal/platform/browserfetch`**:
  shared platform utilities. `geo` embeds the GeoNames CC BY 4.0 gazetteer (cities, EN/HU/DE country
  names, UTC offsets, 22 remote regions, Haversine distance, `ScopeAllows`). `lang` holds 28
  supported ISO 639-1 spoken languages. `browserfetch` (`browserfetch.Module`) talks to the headless
  Chromium `browser` sidecar over `POST /render`, classifies block/login/captcha responses
  (`Block`, `BlockReason`), and records `cvenhanced_browser_renders_total` and
  `cvenhanced_browser_render_duration_seconds`.
- **`internal/modules/listings`** (schema `listings`, goose table `goose_listings`, API tag
  `listings`, error range **`8000–8999`**):
  - **13 source adapters** (`sources/registry`): `remoteok`, `remotive`, `arbeitnow` (IT-filtered via
    `sources.IsITJob`), `weworkremotely`, `workingnomads`, `jobicy`, `himalayas`, `linkedin` (public
    guest API with plain HTTP first and one per-run `browserfetch` fallback under `auto`),
    `nofluffjobs`, `profession` (`browserfetch` + `robots.txt`), `devjobsat`, `karriereat`, and
    `cvonline`. All respect `robots.txt`, per-host throttling and exponential backoff.
  - **Intake, extraction, dedupe & retention**: rule-based extractor (`tech.txt`, `roles.txt`,
    spoken language requirements, JSON-LD, location/remote-scope, salary minor units), 72-hour
    freshness cutoff for unseen postings, advisory-locked cross-board deduplication (`company_key`,
    `title_key`, `city_key`, 14-day window), first-run silent seeding (`seed = true`), 90-day
    description retention (`listings.retention`), commit-ordered `feed_seq` cursor (`feed_clock`),
    per-owner listing states (`saved` / `applied` / `dismissed` + note + `seen_at` in
    `listings.listing_state`), and background scrape runner (`listings.scrape`, claiming with
    `FOR UPDATE SKIP LOCKED` and expired-lease recovery).
  - **Search profile & CV suggestions**: globally editable role/skill search profile seeded from
    config on first boot (`listings.search_profile`, `listings.search_term`), plus in-memory
    extraction from either an uploaded file (`POST /api/v1/search-profile/cv-suggestions`, PDF via
    `gopdf` / DOCX / plain text <= 5 MB) or the owner's stored Main CV
    (`GET /api/v1/search-profile/main-cv-suggestions` via `contracts.Candidate`).
  - **Errors (`8000–8999`)**: `8001 DISCOVER_LISTING_NOT_FOUND` (404), `8002 SOURCE_NOT_FOUND` (404),
    `8003 SOURCE_INTERVAL_TOO_SHORT` (400), `8004 SOURCE_DISABLED` (409),
    `8005 DISCOVER_CV_UNSUPPORTED_TYPE` (415), `8006 DISCOVER_CV_TOO_LARGE` (413),
    `8007 DISCOVER_CV_UNREADABLE` (422), `8008 DISCOVER_CV_NO_TEXT` (422),
    `8009 DISCOVER_MAIN_CV_MISSING` (422).
- **`internal/modules/alerts`** (schema `alerts`, goose table `goose_alerts`, API tag `alerts`, error
  range **`9000–9999`**):
  - Evaluates new non-seed `listings.listing` rows via `alerts.match` (cursor-driven,
    `FOR UPDATE SKIP LOCKED`, initialized at feed end on first boot) against saved `alerts.filter`
    rules (skill overlap, exclusions, required languages, seniorities, work modes, city radius Haversine
    areas, remote country/region scope).
  - Writes `alerts.listing_matched` notifications (default channel `discord`) and optional scheduled
    `alerts.digest` notifications (`alerts.digest` worker, DST-aware `digest_time` + IANA `time_zone`).
  - Delivers Discord webhook payloads (`discord.Sender`, empty `allowed_mentions`, per-minute pacing +
    `Retry-After`, dynamic reload from `UserSecretsDir/DISCORD_WEBHOOK_URL` on every attempt).
    Missing `DISCORD_WEBHOOK_URL` never blocks startup or CI and reports `configured: false`.
  - **Errors (`9000–9999`)**: `9001 ALERT_AREA_CITY_UNKNOWN` (400), `9002 ALERT_COUNTRY_UNKNOWN`
    (400), `9003 ALERT_TIME_ZONE_UNKNOWN` (400), `9004 ALERT_LANGUAGE_UNKNOWN` (400).

### Auth, owner resolution and notification isolation

- Every route in `listings` and `alerts` requires `x-permission: signed-in` (`access.Guard`),
  authenticated via `identity.Module` (working uniformly in local-owner, PAT and Keycloak OIDC
  modes). Discovered listings, sources and the search profile are shared globally across the
  instance; `listings.listing_state` keys by `ownerID.String()` from `domain.OwnerIDFrom`.
- `identity.Wiring.Owner.ID` is exposed through `internal/app` to `alerts` (`alerts.OwnerProvider`)
  so `alerts.match` and `alerts.digest` always notify the bootstrapped owner UUID in both local and
  production OIDC modes.
- `notifications.Module` (`internal/infra/notifications`) is registered once in `internal/app`
  with combined notification types (`jobs.NotificationTypes` + `alerts.NotificationTypes`),
  `alerts.Delivery` outbox configuration, and `alerts`' Discord sender (`notifications.AsSender`).
- **Inbox separation:** CVEnhanced's `inbox` module (`/api/v1/inbox*`, header Reminders Bell)
  filters `notification` rows with `type NOT LIKE 'alerts.%'` for listing, unread counts and
  mark-all-read. The `alerts` module (`/api/v1/alerts/inbox*`) filters strictly on
  `type = 'alerts.listing_matched'`. Neither inbox interferes with the other's unread badge or read
  state, and daily `alerts.digest` notices are marked read immediately so unread alert counts reflect
  matched listings only.

### Cross-module contracts (`internal/platform/contracts`, wired in `internal/app`)

1. **Discover → Jobs (`contracts.JobsTracker`):**
   - `POST /api/v1/discover/listings/{id}/track` (`listings/commands/tracklisting`) reads the
     discovered listing from `listings.store` and invokes `contracts.JobsTracker.TrackFromDiscover`
     adapted from `jobs` (`jobs/contract.Tracker`) in `internal/app/contracts.go`.
   - Inside one transaction, `jobs` deduplicates idempotently against existing owner listings by URL /
     canonical URL (`FindByKeysForUpdate`). When new, it creates a tracked listing with `source:
     discover`, `detection: discover`, initial status `saved` (`origin: manual`), records extra facts
     (board source, seniority, tech stack, required languages, remote scope) and writes the audit log
     (`jobs.listing.create`). If the discovered listing's description was trimmed or empty, it builds
     a structured fallback description from title, company, location, salary, languages and tech tags.
   - `listings` audits `listings.listing.track`, sets `listings.listing_state` to `saved` when currently
     `none` (leaving `saved`/`applied`/`dismissed` intact), and returns `{ jobs_listing_id, created,
     status }`.
   - OpenAPI `ListingSource` and `ListingDetection` add `discover`, keeping `ListingCaptureSource` and
     `ListingCaptureDetection` (browser extension capture schema) unchanged.
2. **Main CV → Search Profile (`contracts.Candidate`):**
   - `GET /api/v1/search-profile/main-cv-suggestions` (`listings/queries/maincvsuggestions`) reads the
     signed-in owner's stored Main CV via `contracts.Candidate.CurrentCV` (`internal/app` provides
     it directly) without requiring a file upload.
   - Extracts searchable text in memory across `Basics` (headline, summary), `Work` (position,
     summary, highlights), `Skills` (category, items), `Projects`, `Education`, `Certifications`,
     `Publications` and `Volunteer`, and runs `cvsuggestions.Suggest` against the current search
     profile. Returns `DISCOVER_MAIN_CV_MISSING` (422) when no Main CV is saved.
3. **Listings Feed → Alerts (`alerts.FeedReader`):**
   - `internal/app/alerts_feed.go` adapts `*listings.Feed` and canonical skill resolution
     (`extract.SkillName`, `extract.Technologies`) onto `alerts.FeedReader`.

### API surface (`/api/v1/...`)

- **Discover listings:** `GET /api/v1/discover/listings`, `GET /api/v1/discover/listings/tech-facets`,
  `GET /api/v1/discover/listings/{id}`, `PUT /api/v1/discover/listings/{id}/state`,
  `POST /api/v1/discover/listings/seen`, `POST /api/v1/discover/listings/{id}/track`.
- **Sources:** `GET /api/v1/sources`, `PATCH /api/v1/sources/{key}`,
  `GET /api/v1/sources/{key}/runs`, `POST /api/v1/sources/{key}/runs`.
- **Search profile:** `GET /api/v1/search-profile`, `PUT /api/v1/search-profile`,
  `POST /api/v1/search-profile/cv-suggestions`, `GET /api/v1/search-profile/main-cv-suggestions`.
- **Alerts:** `GET /api/v1/alerts/filter`, `PUT /api/v1/alerts/filter`, `GET /api/v1/alerts/inbox`,
  `POST /api/v1/alerts/inbox/read`, `GET /api/v1/alerts/delivery-status`,
  `POST /api/v1/alerts/test-message`, `POST /api/v1/alerts/test-digest`.

### Web app, navigation, theme and trilingual i18n (`en`, `hu`, `de`)

- **Trilingual UI & Backend Locales:** `identity` and `openapi.yaml` (`Locale`) add `"de"` alongside
  `"en"` and `"hu"` (`identity/migrations/00005_owner_locale_de.sql` widens the expand-only check
  constraint). `service/backend/internal/modules/candidate/suggesting` adds `"de": "German"`.
  `service/frontend/src/shared/i18n`, `defineFeature`, `Settings` language selector, `errors.json`
  and every feature's `locales/` directory include `en.json`, `hu.json`, and `de.json` verified by
  `messages.test.ts` and `statusNames.test.ts`.
- **Registry-generated navigation & Editorial Atelier surfaces:**
  - `featureCategories` adds `discover` between `cv` and `applications`:
    `['overview', 'cv', 'discover', 'applications', 'account', 'system']`.
  - New features registered in `src/app/registry.ts`: `discoverManifest` (`/discover`),
    `alertsManifest` (`/alerts`), `sourcesManifest` (`/sources`), and `searchProfileManifest`
    (`/search-profile`). `/settings` also renders a quick-links configuration card for Search
    Profile, Sources and Alerts, and Home adds a Discover workspace card.
  - All views use Mantine 9 components and `--cve-*` / `--mantine-*` Editorial Atelier theme
    tokens (supporting both light and dark modes with zero color literals outside `src/theme.ts`),
    strict CQRS `queries.ts` / `mutations.ts` separation, and `Drawer.Root` (`Drawer.Header
    role="none"`) for the Discover listing drawer.
  - Each Discover listing exposes **Track in Jobs** and one-click **Tailor CV** (tracking
    idempotently via `/track` and navigating to `/jobs?listing=<jobs_listing_id>#tailor-cv`). Each
    Search Profile screen offers editable role/skill chips, one-click **Suggest from my Main CV**,
    and file-based CV extraction.

### Sidecar, configuration and deployment wiring

- **`service/browser`:** `cvenhanced-browser` Playwright Chromium (`--no-shell`) HTTP service on port
  `3000`, attached exclusively to the internal/egress `scrape` network alongside `backend` (never
  reachable from `proxy`, `data`, or `render`).
- **Config & test safety:** `Listings.SchedulerEnabled` is `true` in `config.yml`, forced `false` in
  `config.test.yml` (`SERVICE_ENV=test`), `infra/homelab/compose.ci.yml` and
  `service/frontend/e2e/compose.yml` (`SERVICE_LISTINGS_SCHEDULERENABLED: "false"`) so tests never
  scrape live job boards.
- **Database & secrets:** Fresh schemas `listings` and `alerts` created by expand-only migrations
  with `app_runtime` grants (`db-bootstrap/bootstrap.sh` continues creating `cvenhanced`,
  `app_runtime`, `app_monitor`). `DISCORD_WEBHOOK_URL` is read from `/run/secrets/DISCORD_WEBHOOK_URL`
  when present; never required for startup.
- **Release pipeline:** `infra/homelab/compose.prod.yml`, `deploy/deploy.yml`, and
  `infra/homelab/deploy/push-images.sh` add `browser` as the
  5th managed image (`shared_services: [postgres, gotenberg, proxy, browser]`). Before the first
  production deployment, an operator must allow the `browser` image in the deploy service and, to
  enable Discord delivery, configure `DISCORD_WEBHOOK_URL` in the deployment secret store.

## Open-source release, inlined base, and built-in OIDC IdP (Agreed 2026-12-01)

Replaces the private external shared-base dependency and mandatory external IdP prerequisite so
CVEnhanced builds from a clean `git clone` with zero private repositories or forge tokens and gives
self-hosters out-of-the-box authentication while remaining 100% swappable to Keycloak, Authentik, or
any standard OpenID Connect 1.0 provider.

### 1. Inlined Go infrastructure base (`service/backend/internal/infra`)

- **Self-contained Go module:** `service/backend/go.mod` uses the public module path
  `github.com/KriszW/cvenhanced/service/backend` with zero private dependencies.
- **Inlined packages:** Only the packages actually used by `service/backend` (`audit`, `auth`,
  `blobstore`, `configuration`, `cqrs`, `database`, `health`, `hosting`, `httpx`, `jobs`,
  `logging`, `middlewares`, `myerrors`, `notifications`, `oidclogin`, `telemetry`, `textsearch`,
  and `utils`) are inlined under `service/backend/internal/infra/...`. Unused messaging/MQTT/chat
  packages and external enterprise secret-manager clients are omitted (`SECRETS_PROVIDER` supports
  `files` and `env`).
- **Boundaries:** `service/backend/internal/boundaries_test.go` allows `modules`, `platform`,
  `system`, `app`, and `cmd` to import `internal/infra/...`, while `internal/infra/...` may only
  import `internal/infra/...` (never modules, `platform`, `system`, or `app`).
- **Builds & CI:** `service/backend/Dockerfile`, `service/backend/scripts/*.sh`,
  `infra/homelab/compose.ci.yml`, `infra/homelab/deploy/push-images.sh`, `scripts/stack.*`, and CI
  workflows build with plain `go mod download` and zero private credentials or tokens.

### 2. Built-in lightweight Go OIDC 1.0 IdP (`service/idp`)

- **Distroless Go service (`service/idp/`):** Own Go module
  (`github.com/KriszW/cvenhanced/service/idp`), built into a hardened `distroless/static-debian13:nonroot`
  container listening on port `8081` (`read_only: true`, `/tmp` tmpfs, `cap_drop: ALL`,
  `no-new-privileges: true`). Exposes container-only `/healthz` and `/readyz` (blocked with 404 at
  the reverse proxy).
- **Single public origin (`docs/general-rules.md` §7):** `infra/homelab/proxy/nginx.conf` proxies
  `/idp/*` to `http://idp:8081` (controlled by `CVE_IDP_ENABLED`, default `true` in self-hosted
  `compose.yml`, `false` in `compose.prod.yml` and `compose.external-idp.yml`). HTML pages use pure
  server-rendered Go `html/template` with zero inline `<script>` tags so the proxy's strict CSP
  (`script-src 'self'; form-action 'self'; frame-ancestors 'none'`) passes without exceptions.
- **PostgreSQL schema isolation:** State lives in the `idp` schema on the same PostgreSQL 18
  `cvenhanced` database (`idp.users`, `idp.signing_keys`, `idp.clients`, `idp.auth_codes`,
  `idp.refresh_tokens`, `idp.sessions`, versioned via `idp.goose_db_version`). `infra/homelab/db-bootstrap/bootstrap.sh`
  creates the restricted `idp_runtime` NOLOGIN role granted privileges solely on `idp.*`, while
  `service/idp` connects as `cvenhanced` only for startup migrations and switches every runtime pool
  connection to `SET ROLE idp_runtime`. The backend's `app_runtime` role has zero privileges on
  `idp.*` and `idp_runtime` has zero privileges on application schemas.
- **OIDC 1.0 Authorization Code + PKCE (`S256`):**
  - `GET /idp/.well-known/openid-configuration` (discovery) and `GET /idp/jwks.json` (RS256 public
    JWKS; signing key pair is auto-bootstrapped into `idp.signing_keys` on first run).
  - `GET/POST /idp/authorize` and `/idp/login`: validates `client_id`, `redirect_uri`, `scope`,
    `code_challenge` (`S256`). When `idp.users` is empty, renders a **First-Run Admin Setup** form
    (atomic transaction guard prevents race creation), creates the admin user in `cvenhanced-member`
    and `owner`, signs them in, and completes the pending OIDC code redirect.
  - `POST /idp/token`: authenticates confidential clients (`client_secret_basic` /
    `client_secret_post` against SHA-256 hashed secrets), verifies single-use `auth_code` and PKCE
    `S256` `code_verifier`, issues RS256 `id_token` (with `sub`, `preferred_username`, `name`,
    `groups`, `roles`) + `access_token` + rotating `refresh_token`. On `grant_type=refresh_token`,
    re-checks user `active` status and current groups before rotating the refresh token.
  - `GET/POST /idp/userinfo`, `POST /idp/revoke` (RFC 7009), `GET/POST /idp/logout` (CSRF-protected
    confirmation + SSO session revocation + validated `post_logout_redirect_uri` redirect).
  - `GET/POST /idp/account`: self-service profile edit, password change (verified via Argon2id),
    and admin user management (create user, toggle active, reset password, update groups; guards
    against disabling the last active admin).
- **Security:** Passwords hashed with Argon2id (`golang.org/x/crypto/argon2`); double-submit
  `idp_csrf` cookie + form token + same-origin check on all form POSTs; `HttpOnly` +
  `SameSite=Lax` cookies (`Secure` set automatically when HTTPS); secrets and tokens never logged.
- **Backend OIDC integration & external IdP swapping:**
  - `oidclogin.Config.BackchannelURL` (`SERVICE_LOGIN_BACKCHANNELURL`) lets the backend talk to
    `http://idp:8081/idp` inside Docker for discovery/JWKS/token/userinfo/revocation while keeping
    public browser redirects on `${CVE_PUBLIC_URL:-http://localhost:8480}/idp/...` and verifying
    the exact public `issuer` URL.
  - `oidclogin` cookies set `Secure` matching HTTPS (`RedirectURL` starting with `https://` or
    forwarded HTTPS) so local HTTP self-hosting works cleanly without weakening production HTTPS.
  - Swapping to Keycloak, Authentik, Authelia, or Okta requires only setting `SERVICE_LOGIN_*` env
    vars (`SERVICE_LOGIN_ISSUERURL`, `SERVICE_LOGIN_CLIENTID`, `SERVICE_LOGIN_REQUIREDGROUP`,
    `OIDC_CLIENT_SECRET`, leaving `SERVICE_LOGIN_BACKCHANNELURL` empty) and using
    `infra/homelab/compose.external-idp.yml` (disabling the `idp` container and `/idp/` route).
  - `SERVICE_ENV=test` and existing `local-owner` E2E suites keep working unchanged with
    `identity.localOwner: true` and `login.enabled: false`.

### 3. Public-safe hygiene and anti-leak checks

- **Zero private/personal references:** Every tracked file uses neutral `example.com` placeholders;
  deployment-specific registry, host, and secret values are supplied solely at runtime via
  environment variables, mounted config files, or external secret files.
- **Automated guard (`scripts/check-public-safe.sh`):** Executable check invoked from
  `scripts/check-structure.sh` that fails CI if any private domain, internal LAN IP (outside
  documented SSRF blocklist tests), internal server/project name, or personal path/email appears.
