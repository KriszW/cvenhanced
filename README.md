# CVEnhanced

Self-hosted CV editor, honest AI job tailoring, multi-board job discovery, and Chrome/Edge
application companion — shipped with a built-in lightweight OIDC 1.0 identity provider and
MIT-licensed under [LICENSE](LICENSE).

## What it does

- **Main CV Editor & Import**: Maintain one canonical structured CV with live HTML/PDF preview,
  import existing **PDF**, **DOCX**, **JSON Resume**, or LinkedIn profiles (via the extension), and
  verify imported details against the source document before applying changes.
- **Honest AI Tailoring & Exports**: Generate tailored CVs for each job listing with deterministic
  honesty verification (select, reorder, and rephrase only what is already in your Main CV — reverted
  changes are itemized cleanly), match score & gap breakdown, target page count control, cover
  letters, interview preparation sets, and print-ready **PDF** (Gotenberg + Chromium) or **DOCX**
  exports.
- **Job Discovery, Search Profile & Alerts**: Poll 13 built-in job board adapters (`remoteok`,
  `remotive`, `arbeitnow`, `weworkremotely`, `workingnomads`, `jobicy`, `himalayas`, `linkedin`,
  `nofluffjobs`, `profession`, `devjobsat`, `karriereat`, `cvonline`) using a hardened headless
  browser sidecar with SSRF IP protection, GeoNames city/radius and remote-scope filtering, skill
  matching, in-app reminders inbox, and **Discord webhook alerts** + daily digests.
- **Chrome / Edge Extension (`extension/`)**: Manifest V3 companion that detects job postings on
  pages you browse, saves/tailors/downloads PDF or DOCX with one click, fills application forms
  from your profile + CV + answer library (never submitting forms automatically and never answering
  sensitive demographic fields), and tracks submitted applications.

## Quickstart (Self-Hosted Docker Compose + Built-In OIDC IdP)

Everything builds directly from a clean clone — zero private repositories or external tokens are
required.

### Prerequisites

- **Docker Engine / Docker Desktop** with Compose v2+
- **bash** (Git Bash on Windows, native bash on Linux/macOS) or **PowerShell 5.1+** on Windows

### 1. Clone and start the stack

```bash
git clone https://github.com/KriszW/cvenhanced.git
cd cvenhanced
./scripts/stack.sh up
```

On Windows PowerShell:

```powershell
git clone https://github.com/KriszW/cvenhanced.git
cd cvenhanced
scripts\stack.ps1 up
```

The startup script automatically creates missing credentials in `~/.cvenhanced-secrets/local/`
(`POSTGRES_PASSWORD`, `DB_OWNER_PASSWORD`, `OIDC_CLIENT_SECRET`, and a 2048-bit RSA
`SESSION_SIGNING_KEY`), builds every service container (`proxy`, `idp`, `backend`, `frontend`,
`db-bootstrap`, `gotenberg`, `browser`), runs database migrations, and verifies stack health.

### 2. Sign in and create your admin account

1. Open **http://localhost:8480** in your browser and click **Sign in**.
2. On first launch, the built-in Go OIDC 1.0 Identity Provider (`/idp/setup`) renders an initial
   admin registration page (`cvenhanced-member` + `owner` groups).
3. Create your username and password — you are redirected cleanly back into CVEnhanced with an active
   session. Manage users or change passwords anytime at `http://localhost:8480/idp/account`.

### 3. Enable AI features & alerts (optional)

Without an API key, CV editing, imports, job discovery, keyword matching, answer library, and PDF/DOCX
exports all work offline. To turn on AI tailoring, AI import structuring, cover letters, and interview
prep, put your API key in `~/.cvenhanced-secrets/local/` (Windows:
`%USERPROFILE%\.cvenhanced-secrets\local\`) and restart the backend:

| Feature | Secret file name | Default model / behavior |
|---|---|---|
| OpenAI | `OPENAI_API_KEY` | `gpt-6.2-sol` |
| Anthropic | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| Google Gemini | `GEMINI_API_KEY` | `gemini-4-hydrogen` |
| Discord job alerts | `DISCORD_WEBHOOK_URL` | Sends matched Discover alerts & digests |

```bash
./scripts/stack.sh restart --service backend
```

Override the selected AI provider (`anthropic`, `openai`, `gemini`) or model via
`SERVICE_AI_PROVIDER` / `SERVICE_AI_MODELS_*` or `service/backend/config/config.local.yml`. You can
also test AI flows without any API key using the committed sample fixtures:

```bash
./scripts/stack.sh up --ai-fixtures service/frontend/e2e/ai-fixtures
```

## Using an External OIDC Provider (Keycloak, Authentik, Authelia, Okta, ...)

The built-in `service/idp` container implements standard OpenID Connect 1.0 Authorization Code +
PKCE (`S256`), `/.well-known/openid-configuration`, and `/jwks.json`. To point CVEnhanced at an
external OIDC provider instead:

1. Store your external OIDC client secret in `OIDC_CLIENT_SECRET` under your secrets directory
   (or omit/leave empty for public PKCE clients if supported).
2. Configure the standard OIDC variables on `backend`:
   - `SERVICE_LOGIN_ENABLED=true`
   - `SERVICE_LOGIN_ISSUERURL=https://idp.example.com/realms/cvenhanced` (or your Authentik/Okta issuer)
   - `SERVICE_LOGIN_CLIENTID=cvenhanced`
   - `SERVICE_LOGIN_REDIRECTURL=https://cvenhanced.example.com/api/auth/callback`
   - `SERVICE_LOGIN_POSTLOGOUTREDIRECTURL=https://cvenhanced.example.com/`
   - `SERVICE_LOGIN_REQUIREDGROUP=cvenhanced-member`
   - `SERVICE_IDENTITY_ALLOWEDORIGINS=https://cvenhanced.example.com`
3. Layer `infra/homelab/compose.external-idp.yml` so the built-in `idp` container and `/idp/*`
   proxy upstream are disabled:

```bash
./scripts/stack.sh up --compose-override infra/homelab/compose.external-idp.yml
```

For local unauthenticated single-owner development/testing, use
`infra/homelab/compose.local-owner.yml` (`SERVICE_IDENTITY_LOCALOWNER=true`, `SERVICE_LOGIN_ENABLED=false`).

## Chrome / Edge Extension Setup

```bash
cd extension
npm ci
npm run build
```

1. Open `chrome://extensions` (or `edge://extensions`), enable **Developer mode**, and click **Load
   unpacked** on `extension/dist`.
2. In the CVEnhanced web app, go to **Settings -> Browser extension**, generate a personal access
   token, and copy it.
3. Open extension **Options**, enter your CVEnhanced URL (default `http://localhost:8480`), paste the
   token, and click **Test connection**.

See [extension/README.md](extension/README.md) for site support and usage details.

## Stack Management Commands

```bash
./scripts/stack.sh up            # generate missing secrets, build images, start, smoke test
./scripts/stack.sh ps            # container status & health
./scripts/stack.sh logs          # view container logs (--service backend --follow)
./scripts/stack.sh smoke         # run proxy/API/network smoke tests (SMOKE_OIDC_E2E=1 supported)
./scripts/stack.sh down          # stop containers while preserving pgdata and blobs volumes
./scripts/stack.sh reset --yes   # remove containers and volumes
```

## Repository Structure

| Component | Description | Documentation |
|---|---|---|
| `service/api/` | OpenAPI specification & error catalogue | — |
| `service/backend/` | Go backend monolith (`internal/infra`, modules, migrations) | [service/backend/README.md](service/backend/README.md) |
| `service/idp/` | Built-in Go OIDC 1.0 Identity Provider | [docs/design.md](docs/design.md) |
| `service/browser/` | Hardened Chromium scraper sidecar (`POST /render`) | [service/browser/README.md](service/browser/README.md) |
| `service/frontend/` | React 19 + Mantine web application & Playwright suites | [service/frontend/README.md](service/frontend/README.md) |
| `extension/` | Chrome/Edge MV3 companion extension | [extension/README.md](extension/README.md) |
| `infra/homelab/` | Self-hosted & Blue/Green production Compose stacks | [infra/homelab/README.md](infra/homelab/README.md) |
| `docs/` | Architecture design & decision records | [docs/design.md](docs/design.md) |

## Verification & Anti-Leak Gate

Run repository structure, license, theme-sync, and public-safety scans before pushing changes:

```bash
./scripts/check-structure.sh
```

`scripts/check-public-safe.sh` fails CI if private domains, LAN IPs, internal hostnames, or
personal identifiers appear in tracked files.

## License

Released under the [MIT License](LICENSE).
