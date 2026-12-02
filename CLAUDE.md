General rules: [docs/general-rules.md](docs/general-rules.md) (kept verbatim; never modify that file — put all project-specific rules here).

# cvenhanced (CVEnhanced)

A CV automator and enhancer: one main CV, tailored per job listing by AI and exported as PDF or
DOCX; job feed aggregation across supported boards with alert rules; plus a Chrome extension that
recognises job listings, tailors and downloads the CV with one click, and fills in application
forms. Decisions: [docs/decisions/README.md](docs/decisions/README.md). Agreed feature designs:
[docs/design.md](docs/design.md).

## Public Repository & Zero-Leak Rule (Permanent)

**This repository is public and open source (`github.com/KriszW/cvenhanced`).** Never put any
personal, private, or internal infrastructure information into any tracked file, commit message,
test fixture, workflow, or code comment:

- **Forbidden:** private or internal domain names, homelab/LAN IP addresses (`192.168.*`, RFC1918),
  internal server hostnames, internal tool/service names or helper paths, personal email addresses,
  private repository paths/credentials, and real personal CV/resume details.
- **Required:** use neutral `example.com` placeholders in committed examples/defaults/tests, inject
  environment-specific URLs/registries/repos solely via CI variables, runtime config mounts, or
  external secret files, and keep real secrets outside the repository.
- **Automated enforcement:** `scripts/check-public-safe.sh` (invoked by `scripts/check-structure.sh`
  and CI) fails the build if forbidden patterns appear. Never weaken or bypass this check, and never
  modify `docs/general-rules.md` (its SHA-256 checksum is pinned in `scripts/check-structure.sh`).

## Placeholders of the general rules

| Placeholder | In this project |
|---|---|
| `<forge>` | Remote git host configured as `origin` (branch protection enforces status checks on `main`). |
| `<auth provider>` | Built-in lightweight Go OIDC 1.0 provider (`service/idp`, proxied at `/idp/*`) for out-of-the-box self-hosting, or any standard external OIDC provider (Keycloak, Authentik, etc.) configured via `SERVICE_LOGIN_*` env vars / config mount (`infra/homelab/compose.external-idp.yml`). Local testing also supports `local-owner` mode (`compose.local-owner.yml` / `SERVICE_ENV=test`). Extension uses personal access tokens in all modes. |
| `<design doc>` | `docs/decisions/README.md` (cross-cutting decisions) and `docs/design.md` (per-feature designs). |
| `<project>` | `cvenhanced`; metrics `cvenhanced_<area>_<thing>_<unit>`; migration markers `-- cvenhanced:contract <reason>`. |

## Toolchain & local development

- **OS & shells:** PowerShell 5.1+ and Git Bash (`bash` on Linux/macOS) run the helper scripts under
  `scripts/`.
- **Containers & runtimes:** Docker (Compose v2+), Go 1.26.5, Node 24+ (CI/images pin Node 24 and
  `golang:1.26.5-alpine3.23` / `golang:1.26.5-trixie`).
- **Self-contained Go builds:** All backend base packages live directly in `service/backend/internal/infra`,
  and `service/idp` is an independent Go module (`github.com/KriszW/cvenhanced/service/idp`). Plain
  `go test`, `go build`, and `docker build` work from a fresh `git clone` with no private repositories
  or external tokens.
- **Line endings & encoding:** Files are committed with LF endings (except `.ps1` CRLF in
  `.gitattributes`); `core.autocrlf` is off. On Windows PowerShell 5.1, rewrite files with UTF-8
  without BOM (Git Bash, `node`, or `[IO.File]::WriteAllText` with `UTF8Encoding($false)`).
- **Backend (`service/backend`):** `scripts/test.sh [unit|integration|all]`, `scripts/lint.sh`,
  `scripts/lint-spec.sh`, `scripts/vendor.sh`, `scripts/build-image.sh <tag>`. Config files are
  lower case (`config.local.yml`, `config.test.yml`, `config.prod.yml`) and `SERVICE_ENV` selects the
  environment (`local`, `test`, `prod`). Pinned tool images: `golang:1.26.5-alpine3.23`,
  `alpine:3.23` (backend runtime with `poppler-utils`), `postgres:18.7-alpine3.23`,
  `gotenberg/gotenberg:8.40.0-chromium`, golangci-lint `v2.15.0-alpine`, Redocly CLI `2.84.0`.
- **Built-in IdP (`service/idp`):** `scripts/lint.sh`, `scripts/test.sh [unit|integration|all]`.
- **Frontend (`service/frontend`):** `npm ci`, `npm run lint`, `npm run typecheck`, `npm test`,
  `npm run generate:api`, `npm run check:api`, `npm run build`, `npm run dev -- --port <p>`
  (`CVE_API_TARGET`, default `http://localhost:8480`). Browser tests: `e2e/` (standard suite and
  `e2e/compose.idp.yml` OIDC suite). A new feature adds one line to `src/app/registry.ts`; the API
  client must be named `api` for the queries/mutations lint rule.
- **Extension (`extension/`):** `npm ci`, `npm run check:api | gen:api | lint | typecheck | test |
  build | dev | package | e2e` (`e2e` builds `dist` and `dist-e2e` first). Load unpacked from
  `extension/dist`. Every OpenAPI spec change regenerates both `service/frontend` and `extension`
  types.
- **Browser tests & isolation:** Extension tailoring/autofill E2E tests assume initial fixture/sample
  state; run them on a dedicated test stack (never against a daily-use stack).
- **Repository gates:** `scripts/check-structure.sh` checks required paths, `docs/general-rules.md`
  SHA-256 immutability, executable bits on tracked `*.sh` (`100755`), `scripts/check-theme-sync.mjs`,
  no tracked file over 5 MB, and `scripts/check-public-safe.sh`.

## Layout

| Path | What |
|---|---|
| `service/api/` | `openapi.yaml` (the contract), `redocly.yaml`, `error-catalogue.json` (generated) |
| `service/backend/` | Go backend monolith: `cmd/server`, `config/`, `internal/app` (composition root), `internal/infra/` (inlined base packages), `internal/platform/` (`apierrors`, `apispec`, `browserfetch`, `config`, `contracts`, `cvdoc`, `geo`, `lang`, `permissions`, `ai`), `internal/system`, `internal/modules/<module>` |
| `service/idp/` | Built-in lightweight Go OIDC 1.0 Identity Provider (Authorization Code + PKCE S256, RS256 JWKS, Argon2id, PostgreSQL `idp` schema) |
| `service/browser/` | Hardened headless Chromium scraper sidecar (`POST /render`, SSRF IP/DNS guard) |
| `service/frontend/` | React 19 + Mantine web app; `e2e/` holds Playwright suites |
| `extension/` | Chrome MV3 extension (TypeScript, Vite); unit + Chromium E2E tests |
| `deploy/` | `deploy.yml` (declarative Blue/Green suffixed-slot release descriptor for production) |
| `infra/homelab/` | Self-hosted Compose stack (`compose.yml`, `compose.external-idp.yml`, `compose.local-owner.yml`, `compose.prod.yml`), nginx proxy, `db-bootstrap`, release image push script, smoke test |
| `infra/aws/` | AWS architecture mapping note |
| `docs/` | `general-rules.md`, `decisions/README.md`, `design.md`, `mockups/` |
| `scripts/` | `check-structure.sh`, `check-public-safe.sh`, `check-theme-sync.mjs`, `init-local-secrets.*`, `stack.*` |
| `.github/workflows/` | GitHub Actions CI (`ci.yml`) |

## Modules

| Module | Holds | Error range |
|---|---|---|
| `identity` | The owner, OIDC session exchange/cookies, personal access tokens, local-owner mode | 2000–2999 |
| `candidate` | Main CV, application profile, CV import, improvement suggestions | 3000–3999 |
| `jobs` | Job listings (captured or extracted), application tracker | 4000–4999 |
| `tailoring` | Tailored CVs, match score and gaps, cover letters, interview prep, exports | 5000–5999 |
| `autofill` | Form-fill planning, answer library | 6000–6999 |
| `inbox` | In-app reminders inbox over `infra/notifications` | 7000–7999 |
| `listings` | Discover feed, 13 job board adapters, search profile, retention | 8000–8999 |
| `alerts` | Listing match rules, Discord webhook delivery, alert inbox, daily digests | 9000–9999 |

Platform: 1000–1099 generic, 1100–1199 `ai`, 1200–1299 `cvdoc` rendering. Modules never import
each other; they use small query contracts wired in `internal/app`. Every operation acts on the
owner's own data, so it needs a signed-in identity (OIDC session, local owner in dev/test, or PAT).

## Local Compose Stack & Ports

- Port `8480` is the default local stack (`compose project cvenhanced`); isolated dev/test stacks
  use custom `--project` / `--port` (e.g., `8481–8495`) and `reset --yes` when finished.
- Commands: `scripts/stack.sh up|down|restart|logs|ps|smoke|reset [--project <name>] [--port <port>] [--ai-fixtures <folder>] [--compose-override <file>]` (or PowerShell `scripts\stack.ps1`).
- Services: `proxy` (only published port, bound to `127.0.0.1`, `/idp/*` -> `idp`, `/api/*` -> `backend`, `/` -> `frontend`), `idp`, `postgres`, `db-bootstrap`, `backend`, `frontend`, `gotenberg`, `browser`.
- Networks: `edge` (internet egress for AI providers and job discovery), `data`, `render`, `scrape` (internal).
- Generated secrets (`scripts/init-local-secrets.*`): `POSTGRES_PASSWORD`, `DB_OWNER_PASSWORD`, `OIDC_CLIENT_SECRET`, `SESSION_SIGNING_KEY`; optional: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`, `DISCORD_WEBHOOK_URL`. Proxy CSP forbids inline scripts and framing; HTML previews use sandboxed `srcdoc` iframes.

## Git & CI

- Work happens on branches and merges via pull request after all checks pass.
- Commit messages say why, stage exact filenames (never `git add -A`), never commit build output,
  `node_modules`, `vendor/`, secrets, or personal data, and end with
  `Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>`.
- `scripts/check-structure.sh` (including `scripts/check-public-safe.sh` and `scripts/check-theme-sync.mjs`)
  must pass on every commit to `main`.
- CI runs via GitHub Actions (`.github/workflows/ci.yml`).

## Secrets and personal data

- Secret files live outside the repository under `%USERPROFILE%\.cvenhanced-secrets\<env>\<KEY>`
  (`~/.cvenhanced-secrets/<env>/<KEY>` on Unix), one file per key. Never read, list, print, copy,
  or name the secrets folder in agent tool commands.
- Never run `env`, `printenv`, `Get-ChildItem env:`, `docker compose config`, or `docker inspect`.
- Personal data never enters git: use only fictional sample fixtures (`Jordan Sample`, `example.com`).
- No unrelated third-party CV or resume brand is named in product copy or docs. Supported job
  boards appear only in `listings` source adapters, `extension/` detectors/README, and Discover attribution.
