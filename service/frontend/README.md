# cvenhanced web app

The CVEnhanced web app: React 19, strict TypeScript, Vite, Mantine (the one component library),
TanStack Query, React Router, `openapi-fetch` on types generated from the contract, i18next (English
and Hungarian), Tabler icons. Tests: Vitest with Testing Library next to the code, Playwright with
axe in `e2e/` (its own package and image). Project rules: [CLAUDE.md](../../CLAUDE.md),
[docs/general-rules.md](../../docs/general-rules.md); the agreed design of the shell and the settings
page: [docs/design.md](../../docs/design.md) ("Web app shell and settings"); mockup:
[docs/mockups/frontend-shell.html](../../docs/mockups/frontend-shell.html).

All commands run from `service/frontend` unless they say otherwise. Node 24 in the images (Node 24
or newer locally). Versions are pinned exactly; `package-lock.json` and
`e2e/package-lock.json` are committed.

## Layout

```
src/theme.ts              the one theme: colours, fonts, radii, dark by default (the only place with colour literals)
src/main.tsx              entry: styles, i18n, stale-build listener, <App/>
src/app/                  registry.ts (the list of features), routes.tsx (routes from it), AppLayout (shell:
                          header, menu, footer from the registry), FeatureRoute (guard, title, lazy page),
                          queryClient.ts, i18n.ts + i18next.d.ts (all namespaces, typed keys), LocaleSync
src/features/<id>/        manifest.ts, the page, queries.ts, mutations.ts, locales/en.json + hu.json, tests
src/shared/api/           schema.gen.ts (generated), client.ts (api + call()), errors.ts (ApiError), statusNames.ts
src/shared/auth/          queries.ts (useMe: GET /api/v1/me), RequirePermission (route guard)
src/shared/i18n/          setup, locales (common, errors), language choice, Intl formatters
src/shared/registry/      the manifest type (defineFeature), lazyPage (stale-build reload)
src/shared/ui/            ErrorDisplay, AppModal, CopyIconButton, LoadingState, notify
src/shared/money/         the one money type, input (MoneyInput) and formatter (integer minor units, ISO 4217 digits)
src/test/                 test setup, fetch stub (stubApi), render helpers
eslint-rules/             the app's own lint rules (and their tests)
nginx/default.conf        the image's server: SPA fallback, caching, /healthz
e2e/                      Playwright tests, their package, image, and the stack they run against
```

## Where a feature goes

1. A folder `src/features/<id>/` (`id` is also its URL part, i18next namespace and menu key):
   - `manifest.ts`: `defineFeature({ id, titleKey: 'nav.title', category, icon, path, permission,
     status, nav, messages: { en, hu }, page: lazyPage(() => import('./ThePage')) })`.
     `category` is `workspace`, `account` or `system` (menu sections); `status` is `ready`, `beta` or
     `coming-soon` (a badge); `nav: false` puts the link in the footer instead of the menu;
     `permission` is `signed-in` (or `public`).
   - The page: `export default function ThePage(): JSX.Element`. Keep the explicit return type: the
     typed message keys are built from the registry, which imports the page lazily, and an inferred
     return type would make that a type cycle.
   - `locales/en.json` and `locales/hu.json` with the same keys, at least `nav.title`.
   - `queries.ts` (reads: `useQuery`, `useInfiniteQuery`, `api.GET`) and `mutations.ts` (writes:
     `useMutation`, `api.POST/PUT/PATCH/DELETE`), each call wrapped in `call()`.
   - Tests next to the code (`*.test.tsx`), with `stubApi` from `src/test/api.ts`.
2. Add the manifest to `features` in `src/app/registry.ts`. That is the only change navigation
   needs: the route, the menu or footer entry, the page title and the message namespace (with typed
   keys) come from it.
3. At least one browser test in `e2e/tests/` that opens the page and runs the axe check.

**Slots** (`src/shared/registry/slots.ts`): a feature that offers a place for another feature's
component renders `useSlot('<name>')`; the contributing feature sets `slots: { '<name>': Component }`
in its manifest, and `App` provides every manifest's contributions (`SlotProvider`), so neither
feature imports the other. A new slot is a new key of `SlotProps` with the props it passes. Today:
`jobs.listing.actions` (`{ listingId, listingTitle }`) on a job listing's page, filled by the
tailoring feature's "Tailor CV" (`src/features/tailoring/TailorSlot.tsx`), and `shell.header` (no
props) in the shell's header next to the colour-scheme switch, filled by the inbox feature's bell
(`src/features/inbox/InboxBell.tsx`: the unread count, asked again every minute and on focus).

A feature with sub-pages keeps one route and chooses the page from search parameters (the jobs
feature: `/jobs?listing=<id>`, `/jobs?new=1`, `/jobs?view=board`; the tailoring feature:
`/tailoring?id=<id>`; the inbox: `/inbox?filter=unread`).

## Rules (lint and tests enforce them)

| Rule | Enforced by |
|---|---|
| No text in JSX: every user-visible string, attributes included (`aria-label`, `title`, `placeholder`, `label`, …), comes from the message files | `i18next/no-literal-string` in `jsx-only` mode with type information; only attributes that never hold text are exempt (`eslint.config.js`, `nonTextAttributes`) |
| Message keys are typed: a missing key fails the type check; `hu` must have every `en` key | `tsc` (`src/app/i18next.d.ts`, `defineFeature`), `src/app/messages.test.ts` (same keys, no empty text, same `{{variables}}`) |
| No colour literals (`#hex`, `rgb()`, `hsl()`, `oklch()`, …) outside `src/theme.ts`; use theme colour names or CSS variables | `cve/no-colour-literals` |
| The extension's copy of the theme (`extension/src/theme.ts`: colour tuples, fonts, radii, the other options, the default scheme, the CSS variables) equals `src/theme.ts`, the source: change both together | `scripts/check-theme-sync.mjs` (run by `scripts/check-structure.sh`, so by the Structure CI job; its tests: `node --test scripts/check-theme-sync.test.mjs`) |
| Queries and mutations live in separate files (`queries.ts`, `mutations.ts`) | `cve/cqrs-split` |
| Features never import each other or `src/app`; `src/shared` imports neither | `cve/no-cross-feature-imports` |
| Every API call goes through `call()` and throws one `ApiError` (`kind`, `httpStatus`, `statusCode`, `statusName`, `traceId`); pages show errors with `ErrorDisplay` (text from `status_name`, copyable trace id) | review; `client.test.ts`, `ErrorDisplay.test.tsx` |
| `statusNames.ts` lists exactly the names of `service/api/error-catalogue.json`, and `errors.json` (en, hu) has a text for each | `src/shared/api/statusNames.test.ts` |
| Strict TypeScript, ESLint with zero warnings | `npm run typecheck`, `npm run lint` |
| Unit tests stay well under 2 s each (Vitest marks tests over 500 ms) | `vite.config.ts` `slowTestThreshold` |

Other conventions: dates and numbers through `useFormatters()` (Intl, current language); money through
`src/shared/money` (`MoneyInput`, `formatMoney`: the API's `Money` is an integer of minor units, never
a float); month and day pickers from `@mantine/dates` (part of Mantine) inside a `DatesProvider` with
the interface language; dialogs
through `AppModal`, confirmations through `notify()` (both name their close button); a drawer is
composed (`Drawer.Root`) with `Drawer.Header role="none"` like `AppModal`, so it adds no second banner;
lists page with
an infinite query on the cursor and keep loaded pages when the next one fails; long lists render
memoised rows. A page chunk that is missing after a release reloads the page once
(`lazyPage`, sessionStorage guard); nothing else reloads on its own.

## Hungarian texts

Every `hu.json` speaks to the owner informally (the "te" form: *Mentsd el*, *Próbáld újra*, never
*Mentse*, *Ön*), in short sentences like the English ones, and uses one word for each thing of the
product. Keys never change for a wording; only texts do.

| English | Hungarian | Not |
|---|---|---|
| CV | önéletrajz | CV, rezümé |
| main CV | fő önéletrajz | forrás-önéletrajz (only to explain it once) |
| tailored CV; tailor; tailoring | testreszabott önéletrajz; testre szab (*szabd testre*, *testre szabja*); testreszabás | személyre szabott |
| job listing | álláshirdetés (*az álláshirdetés*) | hirdetés alone, állásajánlat, pozíció (a listing's title is *pozíció*) |
| application; apply; application form | jelentkezés; jelentkezik (*Jelentkeztem*); jelentkezési űrlap | pályázat, álláspályázat |
| application profile | jelentkezési profil | jelentkezési adatok |
| cover letter | motivációs levél | kísérőlevél (the extension and the backend's file names say *motivációs levél*) |
| AI; AI provider; AI draft | MI; MI-szolgáltató; MI-vázlat | AI, mesterséges intelligencia |
| backend (in texts) | szerver | backend |
| section of the CV; custom section | szakasz; saját szakasz | rész |
| bullet point | felsoroláspont | felsorolási pont |
| headline | címsor | fejléc |
| match score; gaps; keywords | egyezési pontszám; hiányok; kulcsszavak | |
| interview preparation (interview prep) | interjúfelkészülés | interjú-előkészítés |
| talking point; answer outline; practice mode | érv; válaszvázlat; gyakorlás | beszédtéma |
| checklist | ellenőrzőlista | csekklista |
| answer library | válaszkönyvtár | |
| extension; personal access token | (böngésző)bővítmény; személyes hozzáférési token | |
| reload (to continue) | töltsd be újra (a page: *töltsd újra az oldalt*) | |
| inbox; notification; unread | értesítések; értesítés; olvasatlan | postafiók, üzenet |
| reminder; deadline; follow up (on an application) | emlékeztető; (jelentkezési) határidő; érdeklődik (*Ideje érdeklődni*) | figyelmeztetés |
| time zone | időzóna | |

Dates and numbers come from `Intl` in the interface language (`2026. nov. 28.`), never written by
hand; month pickers use `YYYY. MMM`. The backend's CV headings and dates (`internal/platform/cvdoc`,
`messages/hu.json`, CLDR `y. MMM`: *2021. márc.*) use the same words.

## Commands

| What | Command |
|---|---|
| Install | `npm ci` |
| Generate the API types from `../api/openapi.yaml` (after every contract change; commit the result) | `npm run generate:api` |
| Check the committed API types are current | `npm run check:api` |
| Lint (zero warnings) | `npm run lint` |
| Type check (app, tests, build configuration) | `npm run typecheck` |
| Unit and component tests | `npm test` (watch: `npm run test:watch`) |
| Build (to `dist/`) | `npm run build` |
| Dev server, `/api` forwarded to `CVE_API_TARGET` (default `http://localhost:8480`, the local stack) | `npm run dev -- --port 8482` (PowerShell: `$env:CVE_API_TARGET='http://localhost:8480'; npm run dev`) |
| Serve the build with the same `/api` forwarding | `npm run preview -- --port 8482` |
| The same checks in a Node 24 container (from the repository root; `node_modules` in a named volume) | see below |
| Build the image | `docker build --build-arg VERSION=<v> --build-arg COMMIT=<sha> -t cvenhanced-frontend:dev service/frontend` (from the repository root) |
| Browser tests | see "Browser tests" |

The dev server and `vite preview` drop the `Origin` header of requests from their own pages before
forwarding them: the backend accepts state-changing requests only from its own origins, and the dev
server is another one. A foreign `Origin` is forwarded unchanged, so the backend still refuses it.

Lint, type check, unit tests, the API types check and the build in `node:24` (repository root,
PowerShell; Git Bash: `$PWD` the same):

```powershell
docker run --rm -v "${PWD}:/repo" -v cvenhanced-frontend-nm:/repo/service/frontend/node_modules `
  -w /repo/service/frontend node:24.22.3-alpine3.24 `
  sh -c "npm ci && npm run lint && npm run typecheck && npm test && npm run check:api && npm run build"
docker volume rm cvenhanced-frontend-nm
```

The whole repository is mounted because the tests read `service/api/error-catalogue.json`.

## Browser tests

`e2e/` is its own package (`@playwright/test`, `@axe-core/playwright`). The tests drive a running
stack at `E2E_BASE_URL` (default `http://localhost:8482`) on two projects, `desktop` (1280×800) and
`phone` (390×844), and run axe (all its default rules) on every page and dialog they open, in the
dark and the light theme. They share one backend, so they run one at a time; each starts by setting
the owner's language back to English. The texts they look for come from the app's message files.
The clipboard check needs a secure context: `E2E_BASE_URL` must be `http://localhost…` or `https://`.

`e2e/compose.yml` is the stack they run against: PostgreSQL, the backend image, Gotenberg (the CV's PDF
downloads, with the local stack's flags), the web app image and a small proxy (`e2e/proxy/`) that serves both on one origin like the local stack's proxy
(throwaway passwords only). Variables: `BACKEND_IMAGE` (default `cvenhanced-backend:dev`),
`FRONTEND_IMAGE` (default `cvenhanced-frontend:dev`), `E2E_PORT` (proxy, default 8482) and
`E2E_PG_PORT` (PostgreSQL, default 55482), both bound to 127.0.0.1.

```powershell
# from the repository root: the two images
& "C:\Program Files\Git\bin\bash.exe" service/backend/scripts/build-image.sh cvenhanced-backend:dev
docker build -t cvenhanced-frontend:dev service/frontend

cd service/frontend
docker compose -p cve-frontend-e2e -f e2e/compose.yml up -d --build --wait

# natively (once: npm --prefix e2e ci; npx --prefix e2e playwright install chromium)
cd e2e; $env:E2E_BASE_URL='http://localhost:8482'; npx playwright test; cd ..

# or in the Playwright image (mcr.microsoft.com/playwright:v1.65.1-noble), inside the stack
docker compose -p cve-frontend-e2e -f e2e/compose.yml --profile run run --rm --build e2e

docker compose -p cve-frontend-e2e -f e2e/compose.yml --profile run down -v
```

Against any other stack: `E2E_BASE_URL=<url> npx playwright test` in `e2e/`. The local stack of
`infra/homelab` (it builds this Dockerfile behind its proxy), from the repository root:

```powershell
scripts\stack.ps1 up -Project cve-frontend-e2e -Port 8482
cd service\frontend\e2e; $env:E2E_BASE_URL='http://localhost:8482'; npx playwright test; cd ..\..\..
scripts\stack.ps1 reset -Yes -Project cve-frontend-e2e -Port 8482
```

AI flows run against the fake provider with the fixtures of `e2e/ai-fixtures` (one file per AI task,
e.g. `jobs.extract.json`; fictional data only): add `-AiFixtures service\frontend\e2e\ai-fixtures`
to every `stack.ps1` command. A spec asks `/api/v1/info` for the provider: on a stack without AI (as
`e2e/compose.yml`, which has no fixtures) it checks the "AI is not set up" notice instead.

The reminder flow (`e2e/tests/inbox.spec.ts`) needs no test-only switch: setting a listing's deadline
wakes the backend's reminder job, so the reminder is in the inbox within a moment (the spec waits up
to 15 s). It starts by putting the reminder settings back to the defaults and marking every
notification read (the specs share one backend), and puts the settings back when it ends.

The test image alone: `docker build -f e2e/Dockerfile -t cvenhanced-frontend-e2e:dev service/frontend`
and `docker run --rm --network host -e E2E_BASE_URL=<url> cvenhanced-frontend-e2e:dev` (Linux hosts;
on Docker Desktop use the compose service above). The image's Playwright version must equal
`@playwright/test` in `e2e/package.json`.

## The image

`Dockerfile` (build context `service/frontend`): `node:24.22.3-alpine3.24` builds, `vite build`
with the build arguments `VERSION` and `COMMIT` (shown on the About page); the result is served by
`nginxinc/nginx-unprivileged:1.30.6-alpine3.24`.

| | |
|---|---|
| Listens on | `8080` (unprivileged user); runs with all capabilities dropped and a read-only root file system when `/tmp` is a tmpfs (checked 2026-11-28) |
| Routes | Every path that is not a file answers `index.html` (the app's routes); `/assets/*` (hashed) are cached for a year and a missing one is a 404 (a stale tab then reloads once); `index.html` is `no-cache` |
| Health | `GET /healthz` answers 200; the image's `HEALTHCHECK` asks it |
| In the local stack | Service `frontend` behind the proxy, which sends `/api/*` to the backend and everything else here, and sets the security headers |
| CI | `.github/workflows/ci.yml`: lint, type check, unit tests, API types, build, plus OIDC E2E with `e2e/compose.idp.yml` |
