# The local stack (infra/homelab)

The whole app on one machine with one command (D-20): a reverse proxy on one port, the web app,
the built-in OIDC Identity Provider (`service/idp`), the backend, PostgreSQL 18, Gotenberg for PDF
rendering (D-22), and the hardened headless browser sidecar (`service/browser`), started by
`scripts/stack.ps1` on Windows or `scripts/stack.sh` in Git Bash / Linux. Production Blue/Green
deployment uses `compose.prod.yml`; the AWS counterpart is in [../aws/README.md](../aws/README.md).

## What runs

| Service | Image | What it does | Networks | Published |
|---|---|---|---|---|
| `proxy` | built from `proxy/` on `nginxinc/nginx-unprivileged:1.30.6-alpine3.24` | `/idp/*` to the built-in OIDC IdP, `/api/*` to the backend, everything else to the web app; security headers; gzip; 10 MB body limit | edge | `127.0.0.1:<port>` only |
| `idp` | built from `service/idp` (distroless nonroot) | Built-in Go OIDC 1.0 Identity Provider (`/idp/*`, Argon2id, RS256 JWKS, `idp` schema) | edge, data | no |
| `frontend` | built from `service/frontend/Dockerfile` (`VERSION`, `COMMIT` from git, shown on the About page) | The web app's static files, port 8080, `/healthz` | edge | no |
| `backend` | built from `service/backend` (Alpine 3.23 nonroot + `poppler-utils`) | The API on port 8080; migrates the database as its owner on start; calls the AI providers (D-02); uploaded files (CV photos, imported CV files for 7 days) in the volume `<project>_blobs` at `/data/blobs`; stops within `shutdown.timeout` (120 s, "Known limits") | edge, data, render, scrape | no |
| `postgres` | `postgres:18.7-alpine3.23` | The database cluster; data in the volume `<project>_pgdata` | data | no |
| `db-bootstrap` | built from `db-bootstrap/` on the same PostgreSQL image | One-shot, on every start: creates what is missing of the roles `cvenhanced`, `app_runtime`, `idp_runtime`, `app_monitor` and the database `cvenhanced`, then exits | data | no |
| `gotenberg` | `gotenberg/gotenberg:8.40.0-chromium` | HTML to PDF with headless Chromium, for the backend only | render | no |
| `browser` | built from `service/browser` (Node 24 + Chromium, nonroot) | Hardened headless Chromium scraper sidecar (`POST /render`, SSRF IP/DNS guard) | scrape | no |

**Networks.** `edge` (proxy, idp, frontend, backend), `data` (postgres, db-bootstrap, idp, backend),
`render` (backend, gotenberg), `scrape` (backend, browser). The proxy reaches neither the database
nor Gotenberg. `data`, `render`, and `scrape` keep internal services off the edge network;
PostgreSQL and Gotenberg cannot reach anything outside the machine. The backend reaches the
internet through `edge`: the AI providers over HTTPS (`api.openai.com`, `api.anthropic.com`,
`generativelanguage.googleapis.com`), with the CA certificates of its Alpine image.

**The proxy.** One origin, no CORS (general rules §7). `Origin`, `Authorization` and cookies pass to
the backend unchanged. `/api` requests may take up to 300 s (an AI call: 90 s per attempt, two
retries). The backend's `/healthz`, `/readyz` and `/metrics` are never forwarded (the
three paths answer 404). Upstreams are resolved per request, so a restarted container is found again;
while one is down the proxy answers 503 (the API's error shape on `/api`, a small page elsewhere).
Local-owner mode (D-19) treats requests without an `Origin` header as the owner's, so the port is
bound to `127.0.0.1` and the proxy answers only to the host names `localhost` and `127.0.0.1`
(anything else gets 421, against DNS rebinding). Headers: a Content-Security-Policy that allows only
the app's own scripts (no inline script) and no framing (`frame-ancestors 'none'`),
`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy: no-referrer`, `Permissions-Policy`.

**Gotenberg** renders only what the request uploads: JavaScript off, Chromium limited to the request's
own files (`file:///tmp/...`), no `downloadFrom`, no webhooks, the PDF-engine routes off, no
LibreOffice in the image. A CV template therefore sends its CSS, fonts and the photo along as files of
the same request. The backend finds it at `http://gotenberg:3000`, config key `render.gotenbergUrl`
(`SERVICE_RENDER_GOTENBERGURL`).

**Backend configuration** set by `compose.yml`: `SERVICE_ENV=local`, `SECRETS_PROVIDER=files`,
`SECRETS_DIR=/run/secrets`, `SERVICE_DATABASE_HOST=postgres`, `SERVICE_IDENTITY_LOCALOWNER=true`,
`SERVICE_IDENTITY_ALLOWEDORIGINS=http://localhost:<port>,http://127.0.0.1:<port>`,
`SERVICE_RENDER_GOTENBERGURL=http://gotenberg:3000`. Everything else comes from
`service/backend/config/config.yml` and `config.local.yml`.

## Secrets

One file per key, outside the repository (D-25):

```
%USERPROFILE%\.cvenhanced-secrets\local\<KEY>          (Windows)
~/.cvenhanced-secrets/local/<KEY>                      (Git Bash, Linux)
```

| Key | Created by | Read by | What |
|---|---|---|---|
| `POSTGRES_PASSWORD` | `scripts/init-local-secrets.*` | postgres, db-bootstrap | The PostgreSQL superuser |
| `DB_OWNER_PASSWORD` | `scripts/init-local-secrets.*` | db-bootstrap, backend | The login role `cvenhanced`, which owns the database |
| `OIDC_CLIENT_SECRET` | `scripts/init-local-secrets.*` | idp, backend | Confidential OIDC client secret shared between `service/idp` (or external IdP) and `backend` |
| `SESSION_SIGNING_KEY` | `scripts/init-local-secrets.*` | backend | 2048-bit RSA PEM private key signing OIDC session cookies |
| `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` | you (optional) | backend | AI providers (D-02); without any, AI features answer "not configured" and everything else works |
| `DISCORD_WEBHOOK_URL` | you (optional) | backend | Discord webhook URL for Discover job alerts and digests |

`scripts\stack.ps1 up` runs `scripts\init-local-secrets.ps1` first: it creates the folder and each
missing database key with a random 32-character value, never changes an existing file and never
prints a value. Do not change `POSTGRES_PASSWORD` once the database exists (PostgreSQL keeps the one
it started with; `reset` starts over). `DB_OWNER_PASSWORD` may change: the bootstrap sets it again on
every start.

The containers see the files read-only: postgres and db-bootstrap only their own keys, the backend
the whole folder (so that an AI key you add is there after a restart). On Linux the folder is mode
700 and the files 644, and `stack.sh` runs the backend as the folder's owner.

**Add an AI key**: put the key alone into a file named after it (no quotes, a trailing newline does
not matter), e.g. `%USERPROFILE%\.cvenhanced-secrets\local\OPENAI_API_KEY`, then restart the backend:

```powershell
scripts\stack.ps1 restart -Service backend
```

The backend's log then says `AI gateway ready` with the provider and model, and
`http://localhost:8480/api/v1/info` answers `"ai_configured": true`. With several keys the first of
Anthropic, OpenAI, Gemini is used (`ai.provider` in `service/backend/README.md` picks one).

## AI without a key: fixtures (browser tests, demos)

`-AiFixtures <folder>` (bash: `--ai-fixtures <folder>`) runs the backend's AI gateway on its fake
provider: every AI call is answered from the files in that folder (`<task>.json`, `<task>.txt` or
`<task>.error`, named after the AI task, e.g. `tailoring.tailor.json`; format in
`service/backend/README.md`, "The fake in the running service"), and nothing is sent to a provider.
The folder is mounted read-only at `/app/ai-fixtures` (`infra/homelab/compose.ai-fixtures.yml` sets
`SERVICE_AI_PROVIDER=fake` and `SERVICE_AI_FIXTURESDIR=/app/ai-fixtures`); the fake reads it on every
call, so changed fixtures need no restart. Fixtures hold only fictional data (D-24). The committed
set is `service/frontend/e2e/ai-fixtures/` (one `<task>.json` per AI task, written for the sample
CV: listing extraction, CV import and suggestions, tailoring, cover letter, autofill drafts); the
web app's and the extension's browser tests use it, and it is enough for a demo without a key.
A browser-test stack, with such a folder:

```powershell
scripts\stack.ps1 up -Project cve-<slice> -Port 848x -AiFixtures service\frontend\e2e\ai-fixtures
scripts\stack.ps1 reset -Yes -Project cve-<slice> -Port 848x -AiFixtures service\frontend\e2e\ai-fixtures
```

Pass it to every command of that stack (relative paths count from where the script is started). A
later `up` without it puts the backend back on the real keys. The smoke test then also checks that
`/api/v1/info` names the provider `fake`.

## Commands

From the repository root. PowerShell (Windows):

```powershell
scripts\stack.ps1 up                       # secrets, vendor, build, start, wait for health, smoke test
scripts\stack.ps1 ps                       # containers and their health
scripts\stack.ps1 logs                     # last 200 lines of every service
scripts\stack.ps1 logs -Service backend -Follow
scripts\stack.ps1 smoke                    # the smoke test against the running stack
scripts\stack.ps1 restart                  # all services (-Service <name> for one)
scripts\stack.ps1 down                     # stop and remove containers; the data stays
scripts\stack.ps1 reset -Yes               # down and delete the data volumes (database and uploaded files)
```

If scripts are blocked by the execution policy:
`powershell -NoProfile -ExecutionPolicy Bypass -File scripts\stack.ps1 up`.

The exit code is 0 when the command succeeded and 1 when a step failed (the reason is the last line,
`stack: …`), also with the output redirected (`*> stack.log`, `2>&1 | Tee-Object`): with a redirected
output the tools' progress lines (which they write to stderr) are passed on as plain output, so
Windows PowerShell does not report them as errors.

Git Bash (Windows) or bash (Linux), the same commands:

```bash
scripts/stack.sh up
scripts/stack.sh ps
scripts/stack.sh logs --service backend --follow
scripts/stack.sh smoke
scripts/stack.sh restart --service backend
scripts/stack.sh down
scripts/stack.sh reset --yes
```

The app is at **http://localhost:8480**. Options (PowerShell / bash): `-Project` / `--project`
(compose project, default `cvenhanced`), `-Port` / `--port` (default `8480`), `-SecretsDir` /
`--secrets-dir` (default the folder above), `-AiFixtures` / `--ai-fixtures` (the fake AI provider,
above), `-ComposeOverride` / `--compose-override` (a further compose file for every command).

`up` needs Docker Desktop running and Git Bash (or bash on Linux/macOS); everything builds directly from
the repository with zero private external modules. It is safe to run again: secrets are kept, the bootstrap only adds
what is missing, and containers whose image did not change keep running.

**Running an isolated secondary stack** alongside the default `cvenhanced` stack on port `8480`
(for testing or experiments) uses a distinct project name and port (e.g., `8481–8495`), and can be
torn down cleanly afterwards:

```powershell
scripts\stack.ps1 up -Project cve-dev -Port 8485
scripts\stack.ps1 reset -Yes -Project cve-dev -Port 8485
```

## Smoke test

`tests/smoke.sh` (curl; run by `up` and by `smoke`) checks through the proxy: the web app answers
HTML; `/api/v1/info` is JSON with name `cvenhanced`; `/api/v1/me` acts as the owner without an
`Origin`; a POST from a foreign `Origin` gets 403 `ORIGIN_NOT_ALLOWED` and one from the app's own
origins passes that check; an unknown API path answers the error shape with a `trace_id`; a body over
10 MB gets the proxy's 413; `/metrics`, `/healthz`, `/readyz` (also through `/api/../`) are 404; an
unknown host name gets 421; the security headers are on pages and API answers. With Docker it also
checks the networks: the proxy reaches backend and frontend but not postgres, gotenberg or
db-bootstrap; Gotenberg answers `/health` on the render network and is unreachable from edge. With
`-AiFixtures` it also checks that `/api/v1/info` names the provider `fake`. It never prints an
answer's body.

## CI

`.github/workflows/ci.yml` (`infra` job): `config --quiet` of `compose.yml` with `compose.ci.yml`,
`compose.external-idp.yml`, `compose.local-owner.yml`, and `compose.prod.yml`; `nginx -t` of the
proxy image; `shellcheck` across all shell scripts; and the Playwright OIDC E2E stack
(`service/frontend/e2e/compose.idp.yml`). `compose.ci.yml` replaces the secrets folder with
throwaway values passed via environment variables so Compose copies them into the containers without
requiring host bind mounts. For the same reason `compose.ai-fixtures.yml` (a bind mount) works on a
developer machine but not in remote runners without baking or copying fixtures into the container.

## Known limits

- **Stopping the backend takes up to 2 minutes while an AI call runs.** `down`, `restart` and a
  recreate by `up` send the backend SIGTERM; it stops taking requests at once, lets the requests in
  flight finish for up to 105 s (an AI call takes up to 90 s per attempt), then cancels what still
  runs (the page shows the error and the action can be repeated) and gives the background jobs
  (tailoring, CV import, suggestions) the last 15 s to put their claimed work back, which the next
  start picks up at once. The limit is the backend's config key `shutdown.timeout` (default `120s`,
  `SERVICE_SHUTDOWN_TIMEOUT`); Docker's `stop_grace_period` for the backend (300 s in
  `compose.yml`) must stay longer, or Docker kills it first (a job killed that way is picked up
  again only when its lease runs out: 10 minutes for a tailoring, 5 for an import). The proxy still
  waits up to 300 s for an `/api` answer, so a call that ran past the backend's stop timeout ends
  with the backend's error, not the proxy's.
- `-AiFixtures` is a bind mount, so it does not work in CI (see "CI").

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `Docker is not reachable` | Docker Desktop is not running: start it, wait for "Engine running", run the command again. |
| `Port 8480 on 127.0.0.1 is in use by another program` | Something else listens there. Stop it, or use another port: `scripts\stack.ps1 up -Port 8490` (then the app is at that port). |
| `Git Bash was not found` | Install Git for Windows (it brings Git Bash and curl). |
| The vendor step fails | Go cache/network error while downloading public Go modules: `cd service/backend; go mod download` shows why (`service/backend/README.md`). |
| `db-bootstrap` exited with an error | `scripts\stack.ps1 logs -Service db-bootstrap`. "password authentication failed" means `POSTGRES_PASSWORD` changed after the database was created: put the old file back, or `reset -Yes` (deletes the data). |
| The backend stays unhealthy | `scripts\stack.ps1 logs -Service backend`: a missing secret is named in the first lines. |
| AI features answer `AI_NOT_CONFIGURED` | No AI key file in the secrets folder (or `ai.provider` names one whose key is missing): add one and `restart -Service backend` (above). `AI_KEY_REJECTED`: the key is wrong. |
| The page says "CVEnhanced is not available right now" | The web app container is down or starting: `scripts\stack.ps1 ps`, then `logs -Service frontend`. |
| 421 Misdirected Request | The app was opened under another host name; use `http://localhost:<port>` or `http://127.0.0.1:<port>`. |
