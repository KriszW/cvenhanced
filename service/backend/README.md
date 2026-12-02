# cvenhanced backend

The Go service behind CVEnhanced: one modular monolith with an inlined infrastructure layer
(`internal/infra`), PostgreSQL 18, and a spec-first API (`service/api/openapi.yaml`). Project rules:
[CLAUDE.md](../../CLAUDE.md), [docs/general-rules.md](../../docs/general-rules.md); the agreed
designs of the platform and of identity: [docs/design.md](../../docs/design.md) ("Platform",
"Identity and access").

All commands below run from `service/backend` unless they name another folder. The `.sh` scripts
run in Git Bash on Windows (`& "C:\Program Files\Git\bin\bash.exe" scripts/test.sh`) and in bash
in CI; they put every tool in its pinned container.

## Layout

```
cmd/server/                 main: config, secrets, start; `server healthcheck` for the container
config/                     config.yml + config.local.yml + config.test.yml (committed, no secrets)
internal/app/               composition root: the only package that imports modules; the HTTP listener with its graceful stop (server.go)
internal/infra/             inlined infrastructure base (database, hosting, auth, oidclogin, audit, notifications, telemetry, …)
internal/platform/
  apierrors/                the error catalogue (catalogue.go) and the one error writer
  apispec/                  the embedded contract (copy of service/api/openapi.yaml), the validator
  access/                   identity hooks around the base's authentication; the route guard
  ai/                       the AI gateway: providers, structured output, retries (below)
  ai/aitest/                its fake for tests (canned answers per task)
  config/                   configuration keys, secret keys
  contracts/                query contracts between modules (Candidate, Jobs, Tailoring) and their types
  cvdoc/                    the one CV document type, its rules and renderers: HTML, PDF (Gotenberg), DOCX
  money/                    the one money type (integer minor units, ISO 4217)
  paging/                   cursor paging for every list
  permissions/              x-permission requirements, permission names, the public allow-list
  apptest/                  the real HTTP chain for in-process handler tests (tests only)
internal/system/            GET /api/v1/info (not a module)
internal/modules/<module>/  module.go, api/ (generated), domain/, store/, commands/<slice>/,
                            queries/<slice>/, migrations/
internal/boundaries_test.go import rules between modules; expand/contract check of migrations
```

## Modules and error ranges

Modules never import each other (a test fails); they share only `internal/platform/...`, the base
and libraries. Each owns one PostgreSQL schema with its own goose version table
(`goose_<module>`), one API tag and one error range.

| Area | Schema / tag | Holds | Error codes |
|---|---|---|---|
| platform | — | Generic outcomes: 1000 + HTTP status (`NOT_FOUND` 1404, `INTERNAL` 1500, …) | 1000–1999 |
| platform | — | Specific platform errors (`VALIDATION_FAILED` 1001, `LOGIN_REQUIRED` 1002, …) | 1001–1099 |
| platform `ai` | — | The AI gateway (`AI_NOT_CONFIGURED`, `AI_RATE_LIMITED`, …; see "AI gateway") | 1100–1199 |
| platform `cvdoc` | — | CV rendering (`RENDER_UNAVAILABLE`, `RENDER_FAILED`, `RENDER_TIMEOUT`; see "CV rendering") | 1200–1299 |
| `identity` | `identity` | The owner, personal access tokens, local-owner mode | 2000–2999 |
| `candidate` | `candidate` | Main CV, application profile, CV import, improvement suggestions | 3000–3999 |
| `jobs` | `jobs` | Job listings, application tracker | 4000–4999 |
| `tailoring` | `tailoring` | Tailored CVs, match analysis, cover letters, exports | 5000–5999 |
| `autofill` | `autofill` | Form-fill planning, answer library | 6000–6999 |
| `inbox` | — / `inbox` | The in-app inbox's routes over the internal notifications package (`internal/infra/notifications`, stored in its tables) | 7000–7999 |

The catalogue is `internal/platform/apierrors/catalogue.go`, the single source; `go generate`
writes it to `service/api/error-catalogue.json` for the clients. Add entries in your area's block,
never renumber or rename one.

A module that needs bodies over the default 1 MiB registers its own limit for its path prefix
(`middlewares.AsBodyLimit` in its `Module`; `jobs` and `autofill` take 4 MiB under `/api/v1/jobs/` and
`/api/v1/autofill/`, `candidate` 3 MiB
for `/api/v1/cv/photo` and 11 MiB for `/api/v1/cv/imports`, a 10 MB CV file and its form, but 1 MiB for
`/api/v1/cv/imports/profile`, the longest prefix winning). A module that
other modules read from offers a small read contract (`jobs/contract.Reader`); the reading module
declares its own port and `internal/app` adapts one to the other. The candidate module's contract is
`contracts.Candidate` in `internal/platform/contracts` instead, next to the types its readers share
(see "CV rendering"). New contracts follow that pattern (D-29): `contracts.Jobs` is the jobs reader
adapted in `internal/app/contracts.go`; `contracts.Tailoring` (the tailoring module) hands autofill
the newest ready tailored CV of a listing, its PDF and its cover letter's PDF (docs/design.md, "Tailoring, match analysis
and cover letters"). Autofill reads all three and provides none.

## Where a slice goes (recipe)

1. **Spec first.** Add the operation to `service/api/openapi.yaml` with the module's tag, an
   `operationId`, `x-permission: signed-in` (every operation acts on the owner's own data; a
   permission name only when one is really needed, added to `permissions.All`), the error
   responses (`$ref: '#/components/responses/…'`), an example for every JSON request body and path
   parameter (the guard test builds its requests from them), and, for a list, the `Limit` and
   `Before` parameters with an answer of `items` + `next_cursor`. Lint it (`scripts/lint-spec.sh`).
2. **Generate**: `go generate ./...`. A module's first operation also needs its `api/` folder:
   copy `internal/modules/identity/api/generate.go` and `oapi-codegen.yaml`, set the tag, and mount
   the strict server in `module.go` with `access.Guard(Name)` exactly as the identity module does.
3. **One folder per slice**: `commands/<name>/` (POST, PUT, PATCH, DELETE) or `queries/<name>/`
   (GET), never both. The slice holds its handler (one method of the generated strict server),
   its logic wrapped in `cqrs.Command` / `cqrs.Query` named `<module>.<slice>`, and its tests.
   Store code shared by the module's slices lives in `store/`, plain types and rules in `domain/`.
4. **Commands** run in one transaction (`store.InTx`) and write their audit record in it
   (`tx.Audit`, action `<module>.<thing>.<verb>`), and return only what the caller needs.
   Queries have no side effects.
5. **Expected failures** are catalogue errors: `return nil, apierrors.X.Err()` (or
   `apierrors.Validation(…)` with field errors). Anything else answers `INTERNAL` and is logged once
   on the access log line, never sent.
6. **Migrations** go to `migrations/NNNNN_<what>.sql` in the module's schema, expand-only; a
   contract change takes two releases and carries `-- cvenhanced:contract <reason>`.
7. **Tests**: table-driven unit tests next to the slice, handler tests through
   `apptest.Handler` (the real chain), integration tests (`//go:build integration`) on a
   throwaway database (`dbtest.New`) for SQL, migrations and audit records. A business metric
   (`cvenhanced_<area>_<thing>_<unit>`) where the behaviour matters.
8. `scripts/lint.sh`, `scripts/test.sh`, then commit the generated files with the change.

## Commands

| What | Command |
|---|---|
| Fill the module cache | `go mod download` |
| Generate (API code per module, embedded contract copy, `service/api/error-catalogue.json`) | `go generate ./...` — must leave no diff |
| Lint the contract (Redocly strict, `redocly/cli:2.84.0`) | `scripts/lint-spec.sh` |
| Lint Go (`golangci/golangci-lint:v2.15.0-alpine`, `.golangci.yml`, zero findings) | `scripts/lint.sh` |
| Unit and handler tests, natively | `go test ./...` |
| Integration tests, natively | see below |
| All tests in containers, as CI runs them (`golang:1.26.5-trixie` + `poppler-utils`, `-race` with cgo; unit, then integration on throwaway `postgres:18.7-alpine3.23` and `gotenberg/gotenberg:8.40.0-chromium`) | `scripts/test.sh` (or `scripts/test.sh unit` / `integration`) |
| Vendor the modules into `vendor/` | `scripts/vendor.sh` |
| Build the image locally | `scripts/build-image.sh [tag]` (default `cvenhanced-backend:dev`) |
| Build the image directly with Docker | `docker build --build-arg VERSION=<v> --build-arg COMMIT=<sha> -t <tag> service/backend` (from the repository root) |

Integration tests natively, against a throwaway PostgreSQL (use your session's port; the user
may create databases):

```bash
docker run -d --name cvenhanced-test-pg -p 55432:5432 -e POSTGRES_PASSWORD=throwaway-test-only postgres:18.7-alpine3.23
TEST_DATABASE_URL='postgres://postgres:throwaway-test-only@localhost:55432/postgres?sslmode=disable' go test -tags integration ./...
docker rm -f cvenhanced-test-pg
```

Concurrency bugs show up only under the race detector, which CI always uses: before a commit, run
the tests with `-race` (`scripts/test.sh` does; natively it needs a C compiler on the PATH).

`scripts/test.sh` takes the same `TEST_DATABASE_URL` when it is set (as seen from inside the test
container, e.g. `host.docker.internal:55432`), and otherwise starts and removes its own database.
The PDF tests of `internal/platform/cvdoc` need a Gotenberg at `TEST_GOTENBERG_URL` (they skip
without one); `scripts/test.sh` starts `gotenberg/gotenberg:8.40.0-chromium` with the stack's flags
unless it is set. Natively: `docker run -d --name cvenhanced-test-gotenberg -p 127.0.0.1:53000:3000
gotenberg/gotenberg:8.40.0-chromium`, then `TEST_GOTENBERG_URL=http://127.0.0.1:53000` next to
`TEST_DATABASE_URL`.

Run the service natively against a throwaway PostgreSQL (the superuser is fine for a quick run;
`SECRETS_PROVIDER=env` reads the password from the environment):

```bash
SERVICE_ENV=local SERVICE_HTTP_PORT=8481 SERVICE_DATABASE_HOST=localhost SERVICE_DATABASE_PORT=55432 \
SERVICE_DATABASE_USER=postgres SERVICE_DATABASE_NAME=postgres \
SECRETS_PROVIDER=env DB_OWNER_PASSWORD=throwaway-test-only go run ./cmd/server
curl -s http://localhost:8481/api/v1/info; curl -s http://localhost:8481/readyz
```

## Configuration

`config/config.yml` holds every key with its default; `config/config.<SERVICE_ENV>.yml` is merged
over it (`SERVICE_ENV` is required: `local` or `test`; the base lower-cases it, so the files are
lower case). One environment variable overrides one key: `SERVICE_` + the key path in upper case,
joined by `_`. Lists take comma-separated values.

| Key | Environment variable | Default | `local` | Meaning |
|---|---|---|---|---|
| `http.port` | `SERVICE_HTTP_PORT` | `8080` | | Listener port (all interfaces) |
| `database.host` | `SERVICE_DATABASE_HOST` | `localhost` | `postgres` | PostgreSQL host |
| `database.port` | `SERVICE_DATABASE_PORT` | `5432` | | PostgreSQL port |
| `database.name` | `SERVICE_DATABASE_NAME` | `cvenhanced` | | Database |
| `database.user` | `SERVICE_DATABASE_USER` | `cvenhanced` | | Login role: owns the database, runs the migrations |
| `database.sslMode` | `SERVICE_DATABASE_SSLMODE` | `disable` | | libpq `sslmode` |
| `jwt.issuer`, `jwt.audience` | `SERVICE_JWT_ISSUER`, `SERVICE_JWT_AUDIENCE` | `cvenhanced` | | For sign-in later; unused while login is off |
| `identity.localOwner` | `SERVICE_IDENTITY_LOCALOWNER` | `false` | `true` | Local-owner mode (docs/design.md) |
| `identity.allowedOrigins` | `SERVICE_IDENTITY_ALLOWEDORIGINS` | `http://localhost:8480` | | The web app's own origins |
| `ai.provider` | `SERVICE_AI_PROVIDER` | `""` (auto) | `""` | AI provider: `""` = the first of anthropic, openai, gemini whose key is present; or `openai`, `anthropic`, `gemini`; `fake` (`test`: always) |
| `ai.models.openai` / `.anthropic` / `.gemini` | `SERVICE_AI_MODELS_OPENAI`, … | `gpt-6.2-sol` / `claude-sonnet-5-5` / `gemini-4-hydrogen` | | Model per provider |
| `ai.baseUrls.openai` / `.anthropic` / `.gemini` | `SERVICE_AI_BASEURLS_OPENAI`, … | `https://api.openai.com` / `https://api.anthropic.com` / `https://generativelanguage.googleapis.com` | | API roots (an optional path prefix, no query) |
| `ai.timeout` | `SERVICE_AI_TIMEOUT` | `180s` | | One attempt |
| `ai.maxRetries` | `SERVICE_AI_MAXRETRIES` | `2` | | Repeats after 429, 5xx, a lost connection, a timeout |
| `ai.maxOutputTokens` | `SERVICE_AI_MAXOUTPUTTOKENS` | `16384` | | Output limit of a request that sets none (thinking included) |
| `ai.maxInputChars` | `SERVICE_AI_MAXINPUTCHARS` | `400000` | | Larger inputs answer `AI_INPUT_TOO_LARGE` before anything is sent |
| `ai.fixturesDir` | `SERVICE_AI_FIXTURESDIR` | `""` | | The fake provider's answers (`<task>.json`, `.txt`, `.error`) |
| `render.gotenbergUrl` | `SERVICE_RENDER_GOTENBERGURL` | `http://gotenberg:3000` | | The PDF renderer (Gotenberg's Chromium route); the local stack sets it |
| `render.timeout` | `SERVICE_RENDER_TIMEOUT` | `45s` | | One PDF rendering |
| `storage.path` | `SERVICE_STORAGE_PATH` | `.data/blobs` (the image: `/data/blobs`) | | The blob store of uploaded files (CV photos; imported CV files, deleted after 7 days); a volume in containers |
| `shutdown.timeout` | `SERVICE_SHUTDOWN_TIMEOUT` | `120s` | | How long the service may take to stop after SIGTERM (at least `10s`): requests in flight finish until 15 s before the end, are then cancelled, and the background jobs give their claimed work back (docs/design.md, "Platform" → "Shutdown"). The container's stop grace period must be longer |
| `jobs.reminders.interval` | `SERVICE_JOBS_REMINDERS_INTERVAL` | `5m` | | How often the reminder job looks for deadline and follow-up reminders that are due (at least `1s`); it also runs at once when a deadline, a status or the reminder settings change (docs/design.md, "Reminders and inbox") |

Other environment variables: `SECRETS_PROVIDER`, `SECRETS_DIR` (below);
`OTEL_EXPORTER_OTLP_ENDPOINT` (optional: export traces over OTLP/HTTP).

## Secrets

One provider loads them at startup, chosen by `SECRETS_PROVIDER`: `files` (default) reads one
file per key from `SECRETS_DIR` (default `~/.cvenhanced-secrets/<env>`), `env` reads environment
variables (tests and quick runs with throwaway values). Values in YAML are never read. A missing
required key stops startup naming the key; the startup log names the provider and the key names,
never a value.

| Key | Required | What |
|---|---|---|
| `DB_OWNER_PASSWORD` | yes | Password of the login role `database.user` (`cvenhanced`) |
| `OIDC_CLIENT_SECRET` | when login enabled | OIDC client secret used for `/api/auth/callback` and `/api/auth/refresh` |
| `JWT_PUBLIC_KEY` | no | PEM public key for session validation when not using OIDC discovery |
| `OPENAI_API_KEY` | no | OpenAI API key (the user's); missing = OpenAI is not used |
| `ANTHROPIC_API_KEY` | no | Anthropic API key (the user's); missing = Anthropic is not used |
| `GEMINI_API_KEY` | no | Google Gemini API key (the user's); missing = Gemini is not used |

Without any AI key the service starts as usual; AI features answer `AI_NOT_CONFIGURED`.

## AI gateway

`internal/platform/ai` is the one way every feature calls an AI model (D-02): CV import and
structuring, improvement suggestions, job extraction, tailoring, match analysis, cover letters,
autofill drafts. Providers: **OpenAI** (Responses API), **Anthropic** (Messages API, version
`2026-10-21`) and **Google Gemini** (`generateContent`), over plain `net/http`; and a **fake** for
tests and browser runs. Design and the choices made: [docs/design.md](../../docs/design.md),
"Platform" → "AI gateway".

**Privacy.** The text a feature passes in (the CV, job listings, application questions) is sent
to the configured provider. Without a configured provider nothing is sent anywhere. Prompts and
answers are never logged, put on spans, errors or metrics; keys travel only in the provider's
authentication header. OpenAI requests set `store: false`.

### Turning it on: add a key

1. Put the key into a file named exactly after the key, holding only the key:
   `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` or `GEMINI_API_KEY`, in your local secrets folder
   (`~/.cvenhanced-secrets/local/` on Linux/macOS, `%USERPROFILE%\.cvenhanced-secrets\local\` on
   Windows; inside the container it is mounted at `SECRETS_DIR`, `/run/secrets`).
2. Restart the backend. The startup log says `AI gateway ready` with the provider and the model
   (or warns `AI is not configured`), and `GET /api/v1/info` answers `"ai_configured": true,
   "ai_provider": "anthropic"`.

With several keys, `ai.provider: ""` takes the first of anthropic, openai, gemini; set
`ai.provider` (`SERVICE_AI_PROVIDER`) to pick one. A provider named without its key leaves AI
not configured (a warning at startup), it never fails startup. Models are pinned per provider
(`ai.models.*`, defaults above, checked against the providers' model lists in November 2026).

### Using it from a slice

The module gets an `ai.Client` (from `ai.Module`, wired in `internal/app`) and calls it with a
task name (`<module>.<what>`, lower case: metrics, spans, logs and fixture files use it), the
instructions, the input and, for structured output, a JSON Schema:

```go
var schema = json.RawMessage(`{"type":"object","properties":{
  "summary":{"type":"string","maxLength":600},
  "skills":{"type":"array","items":{"type":"string"}},
  "start":{"type":["string","null"],"format":"date"}},
  "required":["summary","skills","start"],"additionalProperties":false}`)

type tailored struct {
	Summary string   `json:"summary"`
	Skills  []string `json:"skills"`
	Start   *string  `json:"start"`
}

out, _, err := ai.GenerateJSON[tailored](ctx, h.ai, ai.Request{
	Task:   "tailoring.tailor",
	System: instructions, // the prompt, from the slice
	Input:  cvAndListing, // personal data: goes to the provider only
	Schema: schema,
})
if err != nil {
	return nil, err // AI failures are catalogue errors (below): return them as they are
}
// out is validated against the schema; the gateway already logged and counted the call
// (Result, the second value, has the provider, model and token counts).
```

- `Generate` returns text (`Result.Text`, `Result.Truncated` when the limit cut it); with a
  `Schema`, `Result.JSON` is validated and compact, and `GenerateJSON[T]` unmarshals it.
- Optional: `Messages` (earlier user/assistant turns), `MaxOutputTokens` (default
  `ai.maxOutputTokens`). Leave `Temperature` nil: the pinned models refuse it (OpenAI) or ignore
  it (Gemini), and Anthropic's API version removed it (never sent there).
- **Schemas must be portable** (`ai.CheckSchema`; the gateway and the fake refuse others): the
  root is `{"type":"object"}`; every object lists its properties, sets
  `"additionalProperties": false` and names every property in `required` (an optional value is
  nullable: `"type": ["string", "null"]`); arrays have one `items` schema; keywords only `type`,
  `properties`, `required`, `additionalProperties`, `items`, `enum`, `const`, `description`,
  `title`, `anyOf` (not at the root), and the constraints `minLength`, `maxLength`, `pattern`,
  `format`, `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf`,
  `minItems`, `maxItems`, `uniqueItems`. No `$ref`/`$defs`, `oneOf`, `allOf`, `not`. The gateway
  checks the constraints itself; providers see them only as a hint in the description.
- An answer that does not match is asked for once more (with the validation error); a second
  miss is `AI_OUTPUT_INVALID`. Rate limits, 5xx, lost connections and timeouts are retried
  `ai.maxRetries` times with jittered backoff (0.5 s, 1 s, … up to 8 s) or the provider's
  `Retry-After` (a wait over 30 s is not waited: `AI_RATE_LIMITED` with
  `details.retry_after_seconds`). The caller's context deadline bounds everything; one attempt is
  bounded by `ai.timeout`.
- Never log, audit or put into an error what was sent or answered; the gateway logs one line per
  call already.

**Errors** (`internal/platform/apierrors`, range 1100–1199; clients translate from the name):

| Code | Name | HTTP | When | What the owner can do |
|---|---|---|---|---|
| 1101 | `AI_NOT_CONFIGURED` | 503 | No provider key | Add a key, restart |
| 1102 | `AI_PROVIDER_FAILED` | 502 | 5xx after retries, connection lost, unreadable answer, a refused request (wrong model name) | Try later; check the model name |
| 1103 | `AI_RATE_LIMITED` | 503 | 429 or overloaded (503, 529) after retries | Wait (`details.retry_after_seconds` when known) |
| 1104 | `AI_TIMEOUT` | 504 | Attempts timed out, or the caller's deadline passed | Try again |
| 1105 | `AI_OUTPUT_INVALID` | 502 | The answer did not match the schema twice, was empty twice, or was cut at the output limit | Try again |
| 1106 | `AI_INPUT_TOO_LARGE` | 413 | Over `ai.maxInputChars`, or over the model's context | Shorten the input |
| 1107 | `AI_KEY_REJECTED` | 502 | 401/403 from the provider | Fix the key |
| 1108 | `AI_QUOTA_EXHAUSTED` | 502 | No credit or quota left (OpenAI `insufficient_quota`, Anthropic spend limit or billing) | Top up the account |
| 1109 | `AI_REFUSED` | 422 | The model or the provider's safety filter declined | Change the input |

Other failures (an invalid task name, a non-portable schema, a conversation that does not start
and end with a user message) are programming errors: plain errors, answered `INTERNAL`.

**Observability.** A span per call (`ai <task>`: `ai.task`, `gen_ai.provider.name`,
`gen_ai.request.model`, `gen_ai.response.model`, `gen_ai.usage.input_tokens`,
`gen_ai.usage.output_tokens`, `ai.attempts`, `ai.outcome`) and a client span per HTTP attempt
(method, host, path, status). Metrics: `cvenhanced_ai_requests_total{provider,task,outcome}`,
`cvenhanced_ai_request_duration_seconds{provider,task,outcome}`,
`cvenhanced_ai_tokens_total{provider,direction}` (outcome `ok`, `not_configured`,
`rate_limited`, `timeout`, `provider_failed`, `output_invalid`, `input_too_large`,
`key_rejected`, `quota_exhausted`, `refused`, `canceled`, `error`; provider `none` when not
configured). One log line `ai call` per call with task, provider, model, outcome, `duration_ms`,
token counts, attempts and a safe `cause`.

### The fake, in unit and handler tests

```go
fake := aitest.NewFake().On("tailoring.tailor", `{"summary":"…","skills":["Go"],"start":null}`)
fake.Script("jobs.extract", aitest.RateLimited(0), aitest.JSON(listing))  // in order; the last repeats
handler := tailor.New(fake)                 // *aitest.Fake is an ai.Client
…
calls := fake.CallsFor("tailoring.tailor")  // what was sent, one per attempt (System, Messages, Schema)
```

The fake runs behind the real gateway (schema check, the one repeat of an invalid answer,
retries without waiting, catalogue errors). Simulated failures: `RateLimited`, `ServerError`,
`Timeout`, `KeyRejected`, `QuotaExhausted`, `InputTooLarge`, `Refused`, `Truncated`, `Failure`.
An unscripted task answers `AI_PROVIDER_FAILED`. `ai.NotConfigured(ai.Options{})` is the
not-configured client.

### The fake in the running service (browser tests)

`ai.provider: fake` (always so in `SERVICE_ENV=test`; elsewhere `SERVICE_AI_PROVIDER=fake`, which
logs a warning) answers from files in `ai.fixturesDir` (`SERVICE_AI_FIXTURESDIR`), read on every
call: `<task>.error` (one word: `rate_limited`, `timeout`, `provider_failed`, `key_rejected`,
`quota_exhausted`, `input_too_large`, `refused`; never retried), else `<task>.json` (validated
against the request's schema like a real answer), else `<task>.txt`. A task without a file answers
`AI_PROVIDER_FAILED` and logs which files were looked for. Example for the stack:
`SERVICE_AI_PROVIDER=fake SERVICE_AI_FIXTURESDIR=/app/ai-fixtures` with the folder of fixtures
mounted read-only there (only fictional data, D-24).

### Provider references (checked 2026-11-28)

- OpenAI: https://developers.openai.com/api/reference/resources/responses/methods/create,
  https://developers.openai.com/api/docs/guides/structured-outputs, https://developers.openai.com/api/docs/models
- Anthropic: https://platform.claude.com/docs/en/api/messages,
  https://platform.claude.com/docs/en/build-with-claude/structured-outputs,
  https://platform.claude.com/docs/en/api/versioning, https://platform.claude.com/docs/en/api/errors,
  https://platform.claude.com/docs/en/models/overview
- Gemini: https://ai.google.dev/api/generate-content, https://ai.google.dev/gemini-api/docs/structured-output,
  https://ai.google.dev/gemini-api/docs/models

## CV rendering

`internal/platform/cvdoc` is the one CV document (`cvdoc.Document`, the contract's `CvDocument`
through `x-go-type`) and its renderers (D-22); the design is in
[docs/design.md](../../docs/design.md), "Main CV and application profile". A module gets a
`*cvdoc.Renderer` (from `cvdoc.Module`, wired in `internal/app`):

```go
doc.Normalise()
if errs := cvdoc.Validate(&doc, "/document"); len(errs) > 0 {
	return apierrors.Validation(errs...)
}
page, err := renderer.HTML(ctx, doc, cvdoc.RenderOptions{Photo: photo})                  // self-contained HTML (the preview)
file, err := renderer.PDF(ctx, doc, cvdoc.RenderOptions{Template: cvdoc.TemplateCompact}) // through Gotenberg
file, err = renderer.DOCX(ctx, doc, cvdoc.RenderOptions{})                                // Office Open XML, written here
// file.Data, file.ContentType, file.Filename ("<name> - CV.pdf"); cvdoc.ContentDisposition(file.Filename)
letter, err := renderer.LetterPDF(ctx, doc, cvdoc.Letter{Date: "2026-11-28", Paragraphs: ps}, cvdoc.RenderOptions{}) // a cover letter in the CV's styling (also LetterHTML, LetterDOCX)
name := cvdoc.CleanFilenamePart(company, 60)                                              // one part of a file name, cleaned as Filename cleans the name
```

- Headings and words: `cvdoc/messages/{en,hu,de}.json` (a test keeps the keys equal); dates per the
  CV's language (CLDR, `github.com/go-playground/locales`); colours only in `cvdoc/palette.go`;
  fonts in `cvdoc/fonts/` (SIL OFL 1.1, the licence next to each family).
- The three templates are `cvdoc/templates/cv.html.tmpl` with one stylesheet each; cover letters are
  `cvdoc/templates/letter.html.tmpl` + `letter.css` on top of the template's stylesheet. After changing
  a template, `go test ./internal/platform/cvdoc -run TestGolden -update` rewrites the golden files
  in `cvdoc/testdata/golden/` (fonts and photo replaced by a marker); review their diff.
- Errors (range 1200–1299): `RENDER_UNAVAILABLE` 1201 (503: Gotenberg cannot be reached or is
  busy), `RENDER_FAILED` 1202 (502: an error answer or not a PDF), `RENDER_TIMEOUT` 1203 (504).
- Metrics: `cvenhanced_cvdoc_render_duration_seconds{format,template}`,
  `cvenhanced_cvdoc_render_failures_total{format,reason}`.

Other modules read the main CV, its photos and the application profile through
`contracts.Candidate` (provided by the candidate module; ask for it in an fx constructor). Money is
`money.Money` (integer minor units, ISO 4217).

## CV import and improvement suggestions

The candidate module reads CV files and suggests improvements; the design is in
[docs/design.md](../../docs/design.md), "CV import and improvement suggestions".

- `candidate/importing`: the file type from its content (`Detect`), the text of a PDF through
  Poppler `pdftotext` (`-bbox-layout -nodiag`, filtering microscopic `< 3.5 pt` and off-page hidden
  text; `github.com/Detective-XH/gopdf` reads link annotations and acts as a bare-host fallback)
  and of a DOCX read here (`word/document.xml`, headers, footers, hyperlinks, skipping hidden
  `w:vanish`/`w:webHidden`/microscopic runs), Unicode format/Tags smuggling cleanup, the JSON
  Resume mapping, the AI task `candidate.import_structure` (with per-request random XML boundary
  tags and honesty check against the source text), and `Replace`/`Merge`.
- `candidate/importing/profile.go`: the owner's LinkedIn profile as the browser extension read it
  (`POST /api/v1/cv/imports/profile`, slice `commands/createprofileimport`), mapped without AI:
  dates in en/hu/de, LinkedIn's language levels to CEFR, employment types, the place; ready at once,
  no file (body limit 1 MiB, `ProfileImportBodyLimit`).
- `candidate/suggesting`: the checks without AI, the AI task `candidate.suggest` with the digit rule
  (`IntroducesNumbers`: a proposal may bring in a number only inside a `[placeholder]`), accepting.
- Fixtures of the fake provider for these tasks (fictional data only): `candidate.import_structure.json`
  (the answer for the sample CV's PDF, `candidate/testdata/import_structure.json`) and
  `candidate.suggest.json` (`service/frontend/e2e/ai-fixtures/`).

**Background work** runs in the module itself (`candidate/background.go`; the base's `jobs.Module` is
not registered by the app): the import and the suggestion workers are woken when a command stores
pending work and look for leftovers every minute; the clean-up of uploaded files runs every hour.
Each run goes through the base's `jobs.RunOnce` (a span `job <name>`, `cvenhanced_job_runs_total`,
`cvenhanced_job_duration_seconds`, a logged failure). Pending work is claimed with
`FOR UPDATE SKIP LOCKED` and a 5-minute lease (`lease_until`, `attempts`, at most 3 claims), and a
result is written only while the lease is still the worker's, so two workers or two instances never
process one import twice. On shutdown a claim is given back. Uploaded files are deleted 7 days after
the upload (`domain.ImportFileRetention`); the drafts stay.

Metrics: `cvenhanced_candidate_imports_total{format,outcome}`, `…_import_flags_total{code}`,
`…_import_files_deleted_total`, `…_suggestion_runs_total{ai}`, `…_suggestions_total{source,kind}`,
`…_suggestion_decisions_total{decision}`, and `cvenhanced_candidate_cv_saves_total` with the kinds
`import_replace`, `import_merge`, `suggestion`.

## Autofill and the answer library

The autofill module plans how to fill in an application form the browser extension scanned, and
keeps the owner's answer library; the design (the plan's shape, the planning order, the rules) is in
[docs/design.md](../../docs/design.md), "Autofill and answer library".

- `autofill/domain`: the rules, all pure functions with table tests. `sensitive.go` is the
  sensitive-question classifier (D-17): every plan, every saved answer and every learned answer goes
  through it first, and a sensitive field is never filled, answered from the library or sent to the
  AI. When a form shows a sensitive question the classifier misses, add the case to
  `sensitive_test.go` first. `kinds.go` maps fields to kinds (label patterns in en/hu/de, the
  `autocomplete` token), `values.go` and `render.go` fill them from the profile and the CV,
  `similarity.go` matches saved answers, `aicheck.go` checks AI drafts.
- `autofill/planner`: one plan: the facts through `contracts.Candidate`, `contracts.Jobs` and
  `contracts.Tailoring`, the deterministic mapping, files, the library, then one AI call (task
  `autofill.draft`, 2-minute timeout) for the open questions left.
- `autofill/testdata/forms`: synthetic application forms (fictional, named by their shape, never
  after a job site) with the plan each must give; `forms_test.go` runs them.
- The extension downloads the files to attach from `GET /api/v1/autofill/files/{kind}`: the listing's
  tailored CV (`contracts.Tailoring.ExportPDF`) or the main CV rendered by `cvdoc`, and the tailored
  CV's written cover letter (`cover_letter`, `contracts.Tailoring.ExportCoverLetterPDF`).
- Fixture of the fake provider for the browser tests: `autofill.draft.json`
  (`service/frontend/e2e/ai-fixtures/`).

Metrics: `cvenhanced_autofill_plans_total{ai}`, `…_fills_total{source}`,
`…_sensitive_skipped_total`, `…_answers_learned_total{outcome}`.

## Reminders and the inbox

Every user-facing message lands in the in-app inbox (general rules §11): `internal/infra/notifications`
is registered once in `internal/app` (`notifications.Module` with every producer's types) and served by
the `inbox` module's routes (alongside Discord webhook alerts in `internal/modules/alerts`). The design and
the rules are in [docs/design.md](../../docs/design.md), "Reminders and inbox".

A producer (a command or a background job) notifies **inside its own transaction**, so a rolled-back
command notifies nobody:

```go
err := store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
	// … the command's change and its audit record …
	_, err := tx.Notify(ctx, notifications.Notification{ // the module's store passes its pgx.Tx to (*notifications.Notifier).Notify
		UserID:    ownerID.String(),
		Type:      "jobs.reminder.deadline", // registered in the module's NotificationTypes
		Title:     "jobs.reminder.deadline", // the base needs a title: the type code, never text to show
		Link:      "/jobs?listing=" + listingID.String(),
		Data:      params,                   // the facts the web app writes the text from (InboxNotificationParams)
		DedupeKey: key,                      // makes a producer that may run twice notify once
	})
	return err
})
```

- A new type is added to the producing module's `NotificationTypes` (wired in `internal/app`), to the
  description of `listInbox` and `InboxNotificationParams` in the contract (additions only), and to the
  web app's texts (`src/features/inbox/text.ts`, `locales/*.json`); a client that does not know a type
  shows a general text.
- The jobs module's reminder job (`jobs/commands/createreminders`, loop in its fx lifecycle,
  `jobs.reminders.interval`) claims listings with `FOR UPDATE SKIP LOCKED` and records each reminder
  once per listing, kind and due day (`jobs.reminder`, unique); the notification's dedupe key is the
  same key. "Today" is counted in the owner's IANA zone (`time/tzdata` is compiled in).
- The inbox module reads the base's `notification` table directly only for what the base's `Inbox`
  lacks (the unread-only list, "is this notification the owner's"); everything else goes through
  `*notifications.Inbox`.

Metrics: `cvenhanced_jobs_reminders_created_total{kind}`, the base's
`cvenhanced_notifications_created_total{type}`, and `cvenhanced_job_runs_total` /
`cvenhanced_job_duration_seconds` with `job="jobs.create_reminders"`.

## Database

One PostgreSQL 18 cluster for the service, database **`cvenhanced`**.

| Role | Login | Created by | What |
|---|---|---|---|
| `cvenhanced` | yes (`DB_OWNER_PASSWORD`) | infra bootstrap | Owns the database; the service connects as it and **runs the migrations** on startup (under a lock), then every pool connection does `SET ROLE app_runtime` |
| `app_runtime` | no | infra bootstrap (the base's migration creates it only if missing) | What the app runs as: SELECT/INSERT/UPDATE/DELETE on tables created later, INSERT/SELECT only on `audit_log`; no DELETE on `identity` tables |
| `app_monitor` | yes, no password in v1 | infra bootstrap | For a metrics exporter later: `pg_monitor`, no table access |

The owner is not a superuser and needs no `CREATEROLE` when the bootstrap creates the two roles
first (granting `pg_monitor` needs a superuser). The bootstrap, as the superuser, on a new
cluster:

```sql
CREATE ROLE cvenhanced LOGIN PASSWORD '<DB_OWNER_PASSWORD>';
CREATE DATABASE cvenhanced OWNER cvenhanced;
CREATE ROLE app_runtime NOLOGIN;
GRANT app_runtime TO cvenhanced;
CREATE ROLE app_monitor LOGIN;
GRANT pg_monitor TO app_monitor;
```

Migrations: the base's platform set (`goose_platform`: `app_runtime`, `audit_log`, `app_monitor`),
the base's shared `notifications` set (`goose_notifications`: the inbox's `notification`,
`notification_delivery`, `notification_preference` in `public`), then one set per module
(`goose_<module>`), each embedded in the binary. Tested with exactly this bootstrap on a fresh
`postgres:18.7-alpine3.23`.

## Image

`Dockerfile` (build context `service/backend`): `golang:1.26.5-alpine3.23`, `CGO_ENABLED=0`,
`-trimpath`, version and commit through `-ldflags`, on `alpine:3.23` (pinned by digest) with
`poppler-utils`, `ca-certificates`, and `tzdata`, running as nonroot user `65532:65532`. Modules
are downloaded directly via `go mod download` from public proxies with zero private credentials.

### Running the image

| | |
|---|---|
| Listens on | `8080` inside (`SERVICE_HTTP_PORT`); never published directly, the proxy forwards `/api/*` only |
| Health | `HEALTHCHECK` runs `/app/server healthcheck`, which asks `/readyz` (database reachable, migrations applied) |
| Operational endpoints | `/healthz`, `/readyz`, `/metrics` (Prometheus) on the same port; not for the proxy |
| Required environment | `SERVICE_ENV=local`; `SECRETS_DIR=/run/secrets` with the folder holding `DB_OWNER_PASSWORD` (and, optionally, the AI keys) mounted there read-only (files readable by uid 65532) |
| Optional environment | `SERVICE_DATABASE_HOST` (default in `local`: `postgres`), the other `SERVICE_…` keys above, `OTEL_EXPORTER_OTLP_ENDPOINT` |
| Proxy | Pass `Origin` and `Authorization` through unchanged. Local-owner mode trusts requests without `Origin`, so the published port is bound to `127.0.0.1` only |

```bash
docker run --rm -p 127.0.0.1:8481:8080 -e SERVICE_ENV=local -e SERVICE_DATABASE_HOST=<db host> \
  -e SECRETS_DIR=/run/secrets -v <folder with DB_OWNER_PASSWORD>:/run/secrets:ro cvenhanced-backend:dev
```
