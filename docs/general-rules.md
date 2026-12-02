# General rules

Project-independent rules for how work is done: by people and by AI coding sessions. They were
distilled from this repo's `CLAUDE.md`, `docs/architecture.md` and day-to-day working practice.

**How to use it in another project**

1. Copy this file into the project (e.g. `docs/general-rules.md`) unchanged.
2. Put everything project-specific (stack, names, ids, URLs, permissions, data sources, commands)
   in that project's own `CLAUDE.md`, and link this file at the top of it:
   `General rules: [docs/general-rules.md](docs/general-rules.md); this file holds the project specifics.`
3. Where a rule here names a placeholder (`<forge>`, `<repo>`, `<auth provider>`, `<design doc>`),
   the project's `CLAUDE.md` says what it is. When the two disagree, the project file wins, and the
   difference is worth writing down there with the reason.

---

## 1. Working with AI sessions

- **Triage and build are separate sessions.** A coordinating session only triages and routes: it
  reads, decides, writes briefs and checks results. Build work always goes to child sessions, each
  in its own worktree (own branch, own files, no collisions).
- **Infra work has one home.** Infrastructure/homelab changes go to one dedicated infra session (or
  repo), so there is one place that knows the machines.
- **Follow-ups go to the session that has the context,** not a new one that must rediscover it.
- **Briefs are self-contained:** the goal, the files/area, what's already ruled out, and what done
  looks like (tests, PR, auto-merge on). A brief says "auto-merge on", never "don't merge".
- **Two writers never touch the same files** at the same time.
- **Report outcomes faithfully.** Say what was and wasn't verified, and where: locally, in CI, or
  deployed. A sub-session's report is a claim; check the diff, the CI status or the deployed result
  before calling something done. Failing tests are reported with their output; skipped steps are
  named.
- **Ask only when blocked** on a decision that is genuinely the user's; otherwise pick the
  conventional default, say so, and proceed.
- Record durable lessons (tool quirks, environment facts) in the AI's memory or the project file,
  not in chat, so the next session doesn't relearn them.

## 2. Design first

- **Agree before building.** Design changes are discussed and written into the `<design doc>`
  (e.g. `docs/architecture.md`) and approved before code is written.
- Agreed decisions carry a date ("Agreed YYYY-MM-DD") and replace the earlier text, saying what
  they replace.
- Options are compared honestly, including the cheap alternative, with one recommendation.
- Claims in the design are measured where they can be ("measured", "not tested yet" are both fine;
  unmarked guesses are not).
- Rule changes land in the project file and the design doc in the same PR as the change that needs
  them.

## 3. Code organisation

- **Vertical slices:** group code by feature, not by technical layer. One use case = one folder with
  everything it needs (handler, logic, SQL, tests). No project-wide `handlers/`, `services/`,
  `repositories/` layers.
- **CQRS:** every slice is either a **command** (changes state) or a **query** (reads state), never
  both.
  - Commands run in one DB transaction, write their audit record in that transaction, and return
    only what the caller needs (e.g. an id). HTTP POST/PUT/PATCH/DELETE.
  - Queries are read-only with no side effects and may use read-optimised SQL. HTTP GET.
- Slices may share their feature's domain and store code; they never import other slices or other
  features. Features never import each other.
- **Cross-cutting concerns** (auth, telemetry, audit, errors, transactions, notifications) live in a
  shared platform layer and wrap slices; slices don't reimplement them.
- **One backend service** (modular monolith) unless there's a measured reason otherwise. Background
  jobs run in the same process.
- Generated code (DB query code, API types, clients) is committed and never hand-edited; change the
  source and regenerate.
- Code, identifiers and comments in English, whatever the UI language.

## 4. API

- **Spec-first:** the OpenAPI spec is the contract. Change the spec first, then regenerate server
  types and the frontend client. Requests are validated against the spec.
- **Changes are additive.** Open browser tabs run old frontend code for a long time. Removing or
  renaming an endpoint or a required field takes two releases: stop using it, ship, then remove it.
- Endpoints that act only on the caller's own data need a signed-in user, not a permission.
- Error responses carry the `trace_id`, so any user report can be traced.

## 5. Data

- **Money and prices are integers** (smallest unit). Never floats.
- **One source of truth per kind of entity.** Other features reference it by id and pick it with
  the shared picker; never a feature-local copy, copied names or free text.
- **One shared type per shared concept** (a phone number, an id format): one backend type, one DB
  domain, one spec schema, one frontend input/formatter. Never a feature-local format.
- **Importers normalise and report** bad rows (malformed, out of order, mixed formats); they never
  fix or drop them silently.
- Timestamps are stored in UTC; the source time zone is stated where data is imported.
- **Stats shared with others are counts** unless the user explicitly decides otherwise. Privacy
  decisions are recorded in the design doc with a date.

## 6. Databases and migrations

- One database engine unless there's a measured reason otherwise.
- Migrations are SQL files per feature, embedded, and applied on startup by the owner role, with a
  lock so two starting instances can't race.
- **The app connects as a restricted role**; migrations run as the owner. Monitoring gets its own
  role with no access to feature tables.
- **The audit log is append-only:** the app role has INSERT/SELECT only.
- **Expand-only by default:** new tables, nullable columns, columns with a default, new non-unique
  indexes, widening a CHECK.
- **Contract changes take two PRs or more:** dropping or renaming a column/table, `SET NOT NULL`, a
  type change, a NOT NULL column without default, a new UNIQUE/CHECK/foreign key on an existing
  table. First stop depending on the old shape and ship it; only a later release removes it. Mark the
  migration (e.g. `-- <project>:contract <reason>`). Never both in one PR.
- **CI enforces it:** a test fails on contract SQL without the marker, and CI runs the previous
  release's integration tests against the new schema.
- **Data follows the same rule:** write only what the previous release can read. A new enum value,
  status, JSON shape or file format ships the reader first, the writer in a later release.
- **Backfills copy, never overwrite.** Keep the old value until a later contract release, and make the
  read path handle unfilled rows, because the old version keeps writing during the overlap.
- A migration never deletes or rewrites data it can't rebuild.
- **Locks:** `SET LOCAL lock_timeout = '5s'` (or equivalent) on tables in use; big indexes built
  concurrently.

## 7. Deploys

- **Everything runs in containers**, and the whole stack runs on a dev machine with one compose
  command. Environment-specific hosting is deferred until it's needed.
- **One public origin:** a reverse proxy is the only exposed service; it routes `/api/*` to the app
  and everything else to the static frontend. No CORS, same-origin session cookie. App, frontend and
  database are never exposed directly.
- Images are tagged by commit SHA (or by content for rarely changing ones) and pinned; no floating
  tags that can restart a database mid-deploy.
- **Blue/green slots:** the new version starts next to the old one, migrates, passes a readiness
  check and a smoke test (API and frontend), and only then does the proxy switch with a reload, never
  a restart. A failed deploy leaves the old version serving.
- **Two versions run side by side.** Every release must run correctly on the next release's schema
  and data (section 6), and the API changes additively (section 4).
- **Rollback is one release deep and never automatic.** A release can pass the smoke test and still
  be broken; a human notices and decides. Keep the previous slot's images on the host so rollback
  needs no download.
- **Jobs and event handlers are safe to run twice,** also alongside the previous version, with a test
  (claim rows with `SKIP LOCKED`, re-check under lock, idempotent deletes, grace periods).
- Graceful shutdown limits cover the longest legitimate request (large uploads).
- The frontend handles a stale build: a missing chunk reloads once; a "new version" prompt never
  reloads without the user's click (it would lose form input).
- Any exception to these rules is a planned, documented gap (marked, e.g.
  `-- <project>:breaks-previous <reason>`, and said in the PR), never a quiet one.

## 8. Security and secrets

- **Secrets are out of scope for the AI.** It never reads, prints, edits, copies or greps secret or
  local config files or secret stores (`.env*`, local config YAML, `*.pem`, secret folders, password
  managers, the forge API token). It works with **key names only**; the user enters values. Enforce
  this with deny rules in the AI tool's settings, not only with text.
- **Never run commands that print resolved environments** (`env`, `printenv`, `docker compose
  config`, `docker inspect`).
- **Check for leaks by listing file names** (`git ls-files`, `grep -l`), never by printing values.
- Committed config holds no secrets; example files hold placeholders only.
- **One secret provider** loads secrets at startup, chosen per environment (a secret manager for
  shared environments, files outside the repo for local dev, env vars for tests). YAML values for
  secret keys are ignored. A missing key fails startup naming the key, never the value; startup logs
  list the provider and key names only.
- Each environment has its own credentials (dev leaks never touch prod); prod lives in a separate
  secret project/identity.
- Tokens are passed to tools on stdin or from files, never on the command line.
- Never log tokens, cookies, secrets or raw OAuth payloads. External user ids are fine.

## 9. Auth and access control

- **Auth is delegated to an external `<auth provider>`** (OAuth2/OIDC). Never build your own auth or
  store passwords.
- Membership in the configured group/organisation is required; others are rejected at login.
- **Provider role → app role → permissions.** Provider roles map to app roles via per-environment
  config; app roles map to permissions in code. Routes, slices and frontend features check
  **permissions**, never role names. The frontend gets the current user's permissions from the API.
- **Membership and roles are re-checked on token refresh,** and revocation takes effect promptly.
- Logins, denials, permission changes and all admin data changes are audited.

## 10. Observability

A feature is **not done** until it has:

1. **Structured logs** (JSON) carrying `trace_id`, `span_id`, `user_id`, feature, `env`, `version`.
2. **Traces:** HTTP, DB, outbound HTTP and background jobs are spanned.
3. **Metrics:** RED metrics from middleware, plus **business metrics** for the feature
   (`<project>_<area>_<thing>_<unit>`).
4. **Audit records** for every state-changing or security-relevant action, written **in the same
   DB transaction** as the change and also emitted as a log event (`audit=true`).
5. A **dashboard panel and/or alert** if the behaviour matters operationally.

Rules:

- OpenTelemetry everywhere. Dashboards, alerts and collector config live in the repo and are
  validated in CI (config checks, alert rule unit tests, dashboards reference only metrics that
  exist).
- **Log an error once, at the edge;** use levels consistently.
- `trace_id` is returned in error responses.
- High-cardinality values (`trace_id`, `user_id`) are log metadata, not index labels.
- Monitoring pushes from an agent next to the app to a central stack; the central side never reaches
  into app hosts or databases.

## 11. Notifications

- **Every user-facing message lands in an in-app inbox.** External channels (DM, email) are only a
  delivery of an in-app notification, never a message of their own.
- All producers go through **one notify API**, called inside the producing command's transaction: a
  rolled-back command sends nothing, a committed one always delivers.
- External delivery uses an outbox table and a background job (retries with backoff, permanent
  failures recorded, never payloads in error fields), safe to run twice.
- Users control the external channel per notification type; the inbox is always on.

## 12. Product and text

- **One brand name,** used consistently. Old names never appear in text, code comments or UI.
- **Built for several languages and locales from the start.** A project may ship with one
  language, but adding another must need nothing but new message files.
  - Every user-visible text comes from message files keyed by language: no strings in code or
    markup, attributes and error texts included. Lint enforces it, and a missing key fails the
    build.
  - Numbers, dates, times, currencies and plurals are formatted for the user's locale, never by
    hand.
  - The backend sends stable codes, not text to show; the frontend translates them. Text the
    backend must produce itself (a notification, an email) goes through the same message files.
  - Each user's language is their own choice, with a sensible default; nothing assumes one
    language for everyone.
- **Never mention any other site.** No competitor, reference site or similar service is named or
  credited: not in the UI, not in marketing text, not in code comments or documentation. What the
  project itself uses is named only where the work needs it: a tool or library in technical
  documentation, a supplier in a parts list, a licence notice that a dependency requires.

## 13. Frontend

- **One component library.** Don't add a second one or a utility-CSS framework next to it.
- **All colors, radii, fonts and spacing come from the theme** (theme object + CSS variables). **No
  hardcoded colors in components,** lint-enforced, so the palette can change in one place.
- Pick a default theme (e.g. dark) and design for it.
- **Registry-generated navigation:** each feature exports one manifest (id, title, category, icon,
  path, required permission, status). Routes, sidebar, search and the home page are generated from
  the registry; never hand-edit navigation.
- Data fetching keeps queries and mutations in separate files per feature, mirroring the backend's
  CQRS split.
- Strict TypeScript.
- Long lists render once (memoised) and paginate.

## 14. Testing

A change is **not done** until it is tested and all tests pass. Missing tests are a bug.

- **Backend:** table-driven unit tests for slice logic, handler tests (in-process HTTP), integration
  tests against throwaway databases for queries, migrations and audit. Auth, permission and audit
  behaviour are always covered.
- **Frontend unit/component:** tests next to the code for formatting, data logic, hooks and
  components. Test behaviour the user sees, not internals.
- **Keep unit tests fast** (well under 2 s each): small fakes, cheap queries in large DOMs (label/text
  over role+name), and a slow-test report checked when adding tests. A slow test today is a red main
  tomorrow.
- **End-to-end:** every feature's main flows and the app shell (navigation, search, permissions,
  mobile). New features ship with at least one e2e spec.
- **Bug fixes come with a test that fails before the fix.**
- Background jobs get a "runs twice" test (section 7).
- **All suites run in containers,** locally and in CI. Nothing merges with failing tests.

## 15. Git and CI

- Default branch `main`. Work happens on branches; force-pushing shared branches is avoided.
- **Every PR opens with auto-merge on** (merge when checks succeed, delete the branch), set right
  after creating it. The required checks are the gate, so a red PR never merges.
- **Branch protection on `main`** requires every CI job that matters (backend, frontend, e2e,
  observability config, deploy scripts).
- `main` auto-deploys to the test environment.
- CI and the registry live on `<forge>`, next to the code.
- **CI failures can be read without the web UI.** Each job ends with a step that runs only on
  failure and posts the last lines of the failed step's output as a comment on the pull request.
  AI sessions then read a failure through the forge's API instead of waiting for a person to
  paste the log.
  - It costs a few lines per job. Post the tail only, with the job and the step named.
  - **Only test, lint and build output may be captured, never a step that handles a secret:**
    captured text is not masked the way the job log is.
  - A job that never runs for a pull request (it runs only on `main`, or only when a person
    starts it) has no pull request to comment on. Its log is copied and pasted by hand, by the
    person, when a session needs it.
- **CI speed and flakiness hygiene:**
  - Measure before changing (runner cores, CPU pressure, step times published as commit statuses).
  - Parallel jobs share the runner: cap workers per job (e.g. a share of the cores, not one per
    core) so jobs don't starve each other and time out at random.
  - Queue CI runs when the runner can't take two at once.
  - A flaky test is a bug: find the cause (timing, shared state, load) and fix it; don't just retry.
- Commit messages say why, not only what.
