# CVEnhanced browser extension

The Chrome Manifest V3 extension of CVEnhanced (D-14; works in Edge too): it recognises a job
listing on the page you are reading, shows its title, company, requirements and the rest in a side
panel, and pairs with your CVEnhanced backend by a personal access token. With one click it saves
the listing, tailors your main CV to it and lets you download the result as PDF or DOCX, write a
cover letter, and mark the listing as applied. On an application form, **Fill application** fills
in what it can from your profile, your CV and your answer library, attaches your CV, and leaves
the form for you to check and send: it never sends a form and never answers a sensitive question.
On your own LinkedIn profile it reads the pages you open, when you press the button, and sends
them to CVEnhanced as an import of your main CV, which you review and apply in the web app. Its
pages follow your browser's light or dark scheme, or the one you choose.

Project rules: [CLAUDE.md](../CLAUDE.md), [docs/general-rules.md](../docs/general-rules.md); the
design (architecture, the `ListingCapture` shape, the message types, detection, and design notes):
[docs/design.md](../docs/design.md), "Browser extension".

## Load it in Chrome or Edge

1. `npm ci` and `npm run build` in this folder (below). The extension is in `extension/dist`.
2. Open `chrome://extensions` (Edge: `edge://extensions`), switch on **Developer mode**, click
   **Load unpacked** and choose the `extension/dist` folder.
3. Pin the CVEnhanced button. On a job listing it shows a **JOB** badge; click it to open the side
   panel.

After a rebuild, press the reload arrow on the extension's card in `chrome://extensions`. Pages
that were open before the extension was (re)loaded get the detector when you reload them.

## Pair it with your backend

1. In the CVEnhanced web app, open **Settings**, create a personal access token (name it after the
   browser, e.g. "Chrome on my laptop") and copy it. It is shown only once.
2. Open the extension's options (the gear in the side panel, or right-click the button →
   Options).
3. Check the backend address (default `http://localhost:8480`, the local stack), paste the token
   and press **Test connection**. Chrome asks once for access to that address; allow it. The page
   then says whom the extension acts for ("Connected as …").

**Forget token** removes it from the browser. Revoke it in the web app's Settings to make it
useless everywhere. Saving a different backend address without a new token drops the old token,
so a token is never sent to another host.

## Tailor your CV for a listing (one click)

1. Open a job listing; the **JOB** badge appears. Open the side panel.
2. The **Listing** section says where it stands in CVEnhanced: *Not saved*, *Saved*, *Applied on
   …*, *Tailored*. **Save listing** and **Mark as applied** move it in the web app's tracker.
   Fields wrong or missing? **Edit** them, or **Extract with AI** (the page's text goes to your
   backend's AI, and you check what it read before it is used).
3. In the **CV** section, press **Tailor CV**. The CV language defaults to the listing's and the
   template to your main CV's; both can be changed first. The listing is saved (with your edits)
   and the tailoring starts. You may close the panel: the extension keeps following it and shows a
   notification when it is ready (or failed).
4. The result: the match score, which requirements your CV covers, the gaps, how many AI changes
   were reverted to keep the CV truthful, and the start of the tailored CV. **Download PDF** /
   **Download DOCX** save it in your downloads folder under the name the backend gives it
   (`<Name> - <Company> - <Title>.pdf`). **Write a cover letter** writes one in the background;
   then download it. **Open in the web app** opens the tailored CV for editing.

Without an AI key on the backend the panel says so (how to add one, with a link to the web app's
About page) and shows the keyword match of your CV and the listing instead, which needs no AI.
Tailoring needs a saved main CV; without one the panel links the web app's CV editor.

## Fill in an application form

1. Open the application form (on the listing's own page, or the page its **Apply** link opens) and
   the side panel. The **Application** section says which saved listing the fill is for: the
   listing of this page, the one the panel showed in this tab before you went on to the form (on
   the same site or the site of its apply link, for two hours), the one of the tab that opened this
   one, or the page you came from. Without one your main CV is attached and the answers do not
   know the job: save the listing (or tailor your CV) first for a better fit.
2. Press **Fill application**. The extension reads the form in the page and in its frames
   (including another site's embedded form, once you allowed that site), asks your backend for a
   plan and fills it in: contact details, address, links, work authorisation, salary, notice,
   start date and the rest from your **profile** and **CV**, answers you saved before from your
   **answer library**, open questions as **AI drafts** for you to check, and your CV as a PDF in the
   upload field (the listing's tailored CV when there is one, else your main CV). A cover letter
   upload field gets the tailored CV's cover letter as a PDF when you have written one (marked
   amber to check); otherwise it is left for you. Fields that
   already hold something are left alone unless you tick **Overwrite filled fields**.
3. Every field it touched is marked on the page: **green** from your profile or CV, **amber** to
   check (AI drafts, low confidence, a replaced value), **grey dashed** left for you (sensitive
   questions such as gender, ethnicity, disability, veteran status, age, health: never filled,
   D-17), **red** required and still empty (consents and declarations are always yours to give). A
   bar at the bottom of the page and the panel say the same: "Filled 14 · Review 3 · Left for you 2
   (sensitive) · Missing 1".
4. **Next field to review** brings the next amber, red or grey field into view. **Undo fill** puts
   back what the fields held before the last fill. **Save answers** keeps your answers to open
   questions, as you checked or edited them, in the answer library for the next form (D-16);
   sensitive questions and what your profile answers anyway are never saved there.
5. On a form of several steps, fill each step when it shows: press the form's own **Next** yourself,
   then **Fill again**. The extension never presses Submit, Next or Apply.
6. Check everything and send the form yourself.

The first time on a site the extension may not read (the panel was opened on another site, or the
form sits in another site's frame) the panel asks: **Allow access and fill** asks Chrome for access
to that one site; the access stays until you remove it in `chrome://extensions` → CVEnhanced →
Site access.

## Track applications you send automatically

1. When you send an application form yourself (never the extension — it still never submits), or
   when a confirmation page follows ("Thank you for applying", "Köszönjük a jelentkezésed",
   "Vielen Dank für Ihre Bewerbung"), CVEnhanced marks the listing as **Applied** in your tracker
   (saving it first when needed, with origin `extension_auto`).
2. A browser notification ("Marked as applied: …") offers **Undo** (puts the listing back to
   **Saved**) and **Open tracker**. The same notice stays at the top of the side panel (including
   when browser notifications are off), and the listing's badge shows *Applied on … (added
   automatically)*.
3. On a form you filled by hand without a confirmation page yet, or when **Settings** →
   **Applications** → **Add sent applications to the tracker automatically** is switched off, the
   extension does not change the tracker by itself — it only asks *"Did you just apply?"* with a
   one-click **Mark as applied** button.
4. Ordinary forms (newsletters, search boxes, logins) are ignored. A listing already marked as
   applied (or further along) is left alone, and a second signal for the same listing within 24
   hours does nothing.

## Import your LinkedIn profile

Use this on your own profile only.

1. Open your profile (`linkedin.com/in/<you>/`) and the side panel. The **Profile** section takes
   the listing's place. Nothing is read yet.
2. Press **Read this page**. The panel says what it read per section ("Experience: 3 positions
   from the profile page"). The profile page shows only the first entries of a section; where it
   says so, open the section's **Show all** link in the tab and press **Read this page** there too
   ("Experience: 7 positions from the details page"). The panel keeps what you read in this
   browser session (until the browser closes, or **Clear**), and a "Show all" page replaces what
   the profile page showed of its section.
3. Press **Send to CVEnhanced**. The backend makes an import of it, without AI: positions (also
   several at one company) become your work entries with their description as bullet points,
   dates in English, Hungarian or German are read ("Present", "jelenleg", "heute" = current),
   skills become one skill group, language levels are mapped to CEFR where the wording is clear,
   and whatever could not be read is listed for you to check.
4. **Review in the web app** opens the import: add what is new to your CV or replace it, as with
   a CV file. Nothing in your CV changes before that.

The reader relies on the profile pages' structure, imitated by the synthetic pages in
`test/fixtures/profile/`; when the site changes it, fix the reader (`src/content/profile.ts`) and
its fixtures.

## Light and dark

The side panel, the options page and the bar the extension shows on a form it filled follow your
browser's colour scheme. **Settings** → **Appearance** → **Colour scheme**: System (the default),
Light or Dark.

## Supported sites

Each has its own reader (`src/content/sites/`), merged with the page's schema.org `JobPosting`
data when present:

| Site | Job pages |
|---|---|
| LinkedIn | `linkedin.com/jobs/view/<id>`, and job search/collections with `currentJobId` (follows the listing you click without a page load); your own profile `linkedin.com/in/<you>/` and its "Show all" pages `…/details/<section>/` for the profile import (read only when you press **Read this page**) |
| Indeed | any Indeed country domain: `/viewjob`, or a search with a selected job (`vjk`/`jk`) |
| Glassdoor | any Glassdoor country domain: `/job-listing/…`, `/Job/…`, `jobListing.htm` |
| Greenhouse | `job-boards(.eu).greenhouse.io/<board>/jobs/<id>`, `boards.greenhouse.io/<board>/jobs/<id>` |
| Lever | `jobs(.eu).lever.co/<company>/<posting id>` |
| Workday | `<tenant>.wd<n>.myworkdayjobs.com/…/job/…` (and `myworkdaysite.com`) |
| SmartRecruiters | `jobs.smartrecruiters.com/<Company>/<id>-…` |
| Ashby | `jobs.ashbyhq.com/<org>/<posting id>` |
| Teamtailor | `<company>.teamtailor.com/jobs/<id>-…` |
| Personio | `<company>.jobs.personio.de` / `.com`: `/job/<id>` |
| StepStone | `stepstone.de` and its sister domains: `/stellenangebote--…` |
| profession.hu | `www.profession.hu/allas/…` |

Any other page: schema.org `JobPosting` JSON-LD, then a generic heuristic (a job-like title or
address, an "apply" control, section headings such as Requirements / Elvárások / Ihr Profil). The
badge appears only above a confidence threshold; "Scan this page" in the panel reads any page on
request, and "Extract with AI" has the backend's AI read the page's text.

The site readers rely on page structure that the sites change from time to time. They were
written against synthetic pages (`test/fixtures/sites/`) that imitate those markers, not against
live pages; when a site changes, JSON-LD and the generic reader still catch most listings, and the
reader is fixed by updating its selectors and its fixture.

## Permissions, and why

| Permission | Why |
|---|---|
| `storage` | The backend address, the token, the UI language, the colour scheme and the automatic-tracking toggle (`chrome.storage.local`, readable by the extension's own pages and worker only); the listing per tab, sent-application tab state and what you had it read of your profile (`chrome.storage.session`, in memory). |
| `sidePanel` | The side panel that the toolbar button opens. |
| `activeTab` | "Scan this page" on a tab that has no detector yet (opened before the extension loaded), and **Fill application**: after your click on the toolbar button Chrome grants access to that one tab's site, and the worker injects the detector, or the autofill script into the page and its frames of the same site. |
| `scripting` | The injections above. The autofill script is never declared on pages: it is injected only when you press **Fill application** (D-15). |
| `downloads` | **Download PDF / DOCX** and the cover letter: the service worker fetches the file with your token and hands it to Chrome's downloads under the backend's file name. Chrome shows "Manage your downloads" at install. |
| `notifications` | "Your tailored CV is ready" (or "Tailoring failed") when tailoring finishes while no side panel shows that listing, and "Marked as applied" / "Did you just apply?" (with Undo / Open tracker) when you send an application. Chrome shows "Display notifications" at install. |
| `alarms` | A wake-up every 30 seconds while a tailoring or cover letter is being written, so a service worker that Chrome put to sleep carries on following it. No warning at install. |
| Content script on `http://*/*` and `https://*/*` | The automatic **JOB** badge needs the detector on every page. It does only cheap checks unless the page looks like a listing, never changes the page, and never sends anything anywhere. Chrome therefore shows "Read and change all your data on all websites" at install. |
| Optional host access (`http://*/*`, `https://*/*`) | Requested for **one** origin at a time, always inside your click: the backend address you enter (at pairing, e.g. `http://localhost:8480/*`), and the site of an application form when you press **Allow access and fill** (a form on a site the toolbar click did not cover, or inside another site's frame). Nothing else is ever requested. |

No `tabs`, no `webRequest`, no `web_accessible_resources`, no `externally_connectable`: web
pages cannot see or call the extension.

## Privacy

- Pages are read in your browser by the content script. It sends what it found to the extension's
  own service worker, never to the network, and never reads extension storage.
- Only the service worker talks to the backend (D-26), and only to the address you entered, with
  your token: `GET /api/v1/me` (when you press Test connection, and when the side panel opens, at
  most once a minute); `GET /api/v1/info` (is AI set up); for the listing in the panel, the lookup
  by its address and its tailorings. Only when you press a button does it send something: the
  listing as detected and edited (**Save listing**, **Mark as applied**, **Tailor CV**), or the
  page's visible text, at most 60 000 characters (**Extract with AI**). Your backend sends the
  listing, the page text and your CV to its AI provider (D-02).
- **Fill application** sends your backend a description of the form's fields and nothing else of
  the page: for each visible field its label or question (as the page shows it), its name and id
  attributes, placeholder, accessible name, hint text, the heading of its section, its type, its
  options (value and label), whether it is required, its maximum length, its `autocomplete` and
  `accept` attributes; the page's address **without** its query and fragment (which may carry
  tokens of the site), its title and language; and the saved listing it is for (by id, or looked
  up by the address of the page you came from). What a field already holds is sent only with
  **Overwrite filled fields** ticked, and only for the fields that hold something (the plan then
  tells an equal value from one it would replace); without it, fields that hold something are not
  sent at all. Your backend answers with the plan; questions the AI drafts go to its AI provider
  without your contact details (see docs/design.md, "Autofill and answer library"). The CV file is
  fetched by the worker with your token and handed to the page's upload field as bytes; it is not
  stored anywhere else.
- **Save answers** sends the questions and your current answers of the open questions you were
  asked (AI drafts as you kept or edited them, library answers, and what you typed into questions
  the plan left open or answered before the fill), with the field's type and whether it started as
  an AI draft. Never a sensitive question's answer (the page script and the worker both check, and
  the backend drops any it recognises), never a consent, never contact data, dates or files, never
  a value that came from your profile or CV.
- The autofill script runs only in the tab where you pressed the button, in the frames the
  extension may read; like the detector it makes no network call, never reads extension storage,
  and never runs code of the page. It changes the page only to fill the planned fields and to draw
  the marks (an outline set through the element's style, put back when the marks go) and the bar
  (in its own shadow root). It never presses a submit, next or apply control and stops any form
  submission while it fills. The worker keeps the last fill's counts and outcomes per tab in
  memory (`chrome.storage.session`), never the values.
- The token stays in the service worker's storage; it is never shown again, never logged, never
  given to a content script or a page. The listings found are kept in memory per tab and dropped
  when the tab closes or navigates away. The tailorings being followed are kept as ids (no
  content) until they finish. Downloaded files go to your downloads folder only.
- **Automatic application tracking** sends nothing of what you typed into a form anywhere. On pages
  that may hold an application, the content script (and the autofill script on a form it filled)
  sends only the form's field count and whether a CV file was attached to the service worker. When
  the worker marks the listing as applied, it sends only the listing capture (as with **Save
  listing**) and the status change (`status: applied`, `at`, `origin: extension_auto`) to your
  backend. No new browser permission is needed.
- **Your profile** is read only when you press **Read this page**, and only the page you see (the
  content script looks at the page's address before that, nothing else). What it read stays in
  the worker's memory (`chrome.storage.session`, at most five profiles) until the browser closes
  or you press **Clear**, and is sent only when you press **Send to CVEnhanced**, to your backend
  (`POST /api/v1/cv/imports/profile`), which keeps the CV draft made of it, not the pages.

## Layout

```
manifest source        src/manifest.ts (written to dist/manifest.json with the package version)
src/theme.ts           the one theme (the web app's palette); no colour literal elsewhere
src/shared/            listing.ts (ListingCapture), profile.ts (ProfileCapture), sent.ts (sent-form
                       and confirmation heuristics), messages.ts (every message type), settings.ts,
                       api/schema.gen.ts (generated), i18n/ (en, hu), ui/ (providers, colour
                       scheme, boot)
src/background/        the service worker: messages (handlers.ts), token and settings (storage.ts),
                       badge, backend calls (api.ts, remote.ts), following tailorings and
                       notifications (jobs.ts), downloads (download.ts), filling forms
                       (autofill.ts), automatic applied tracking (sentMachine.ts, sent.ts), the
                       profile import (profile.ts), asking the content script (content.ts), its own
                       texts (i18n.ts)
src/content/           the content script: detect.ts (order), jsonld.ts, sites/, generic.ts,
                       sections.ts (splitter), text.ts, pagetext.ts (for AI extraction),
                       profile.ts (the profile reader, on request only), index.ts (lifecycle, SPA
                       navigation, sent-form/confirmation watcher)
src/autofill/          the autofill script, injected on "Fill application": scan.ts (fields),
                       labels.ts, sensitive.ts (its own check), fill.ts (values and clicks),
                       run.ts (one fill: undo, edits, answers), sent.ts (post-fill submit watcher),
                       marks.ts, bar.ts, index.ts
src/sidepanel/         the side panel (React + Mantine): SentNotice (auto-applied / suggestion),
                       ListingSection (+ TrackerRow), CvSection (+ TailoringResult),
                       ApplicationSection, ProfileSection (on a profile page), useRemote,
                       useAutofill, useSent and useProfile
src/options/           the options page
public/_locales/       chrome.i18n texts: name, description, button title, badge
test/fixtures/         synthetic pages: sites/ for the readers, pages/ served to the browser tests,
                       profile/ for the profile reader (en, hu, de; also served by profile.spec.ts)
e2e/                   Playwright tests with the built extension loaded
build-tools/icons.ts   draws the icons from the theme at build time
```

## Commands

All from `extension/`. Node 24 or newer (the images use `node:24.22.3`).

| What | Command |
|---|---|
| Install exactly what the lock file says | `npm ci` |
| Generate the API types from `../service/api/openapi.yaml` | `npm run gen:api` |
| Check they are up to date (CI) | `npm run check:api` |
| Lint (zero warnings; no text in JSX, no colour literals) | `npm run lint` |
| Type check (app and tests, then configs, scripts and e2e) | `npm run typecheck` |
| Unit tests (Vitest, jsdom) | `npm test` |
| Build into `dist/` (fails if `content.js` grows over 80 KiB or `autofill.js` over 140 KiB, or either touches storage/network) | `npm run build` |
| Rebuild on every change (reload the extension after each) | `npm run dev` |
| Zip `dist/` into `dist/cvenhanced-extension-<version>.zip` | `npm run package` |
| Browser tests (builds `dist/` and `dist-e2e/`, serves the fixtures on 8484 or `E2E_FIXTURE_PORT`, and on a second origin on 8486 or `E2E_FRAME_PORT`) | `npm run e2e` |

Once per machine for the browser tests: `npx playwright install chromium`.

### Browser tests

The pairing test needs a backend in local-owner mode at `E2E_BACKEND_URL` (default
`http://localhost:8494`); it creates its own token there with `POST /api/v1/tokens`, as the owner
does in the web app. The autofill tests also need it to render PDFs (the CV they attach), so it
needs a Gotenberg; without one they fail at once, saying so. A throwaway one, natively (Git Bash;
see `service/backend/README.md`):

```bash
docker run -d --name cve-extension-pg -p 127.0.0.1:55484:5432 -e POSTGRES_PASSWORD=throwaway-test-only postgres:18.7-alpine3.23
docker run -d --name cve-extension-gotenberg -p 127.0.0.1:53084:3000 gotenberg/gotenberg:8.40.0-chromium
cd service/backend
SERVICE_ENV=local SERVICE_HTTP_PORT=8494 SERVICE_DATABASE_HOST=localhost SERVICE_DATABASE_PORT=55484 \
SERVICE_DATABASE_USER=postgres SERVICE_DATABASE_NAME=postgres \
SERVICE_RENDER_GOTENBERGURL=http://127.0.0.1:53084 \
SECRETS_PROVIDER=env DB_OWNER_PASSWORD=throwaway-test-only go run ./cmd/server
# in extension/, another shell:
E2E_BACKEND_URL=http://localhost:8494 npm run e2e
# afterwards
docker rm -f cve-extension-pg cve-extension-gotenberg
```

A token by hand, for trying the extension against that backend:
`curl -s -X POST -H 'Content-Type: application/json' -d '{"name":"Chrome"}' http://localhost:8494/api/v1/tokens`
(the answer holds the token once).

`E2E_SKIP_BACKEND=1` skips the pairing, tailoring and autofill tests when no backend is around (the
report then names them as skipped). `HEADED=1` shows the browser. `E2E_FIXTURE_PORT` moves the
fixture server off 8484 and `E2E_FRAME_PORT` its second origin off 8486 (the browser-test build
grants host access to both).

**The tailoring tests** (`e2e/tailor.spec.ts`) adapt to the backend they find, and never send
anything to a real AI provider:

- On the **fake AI provider** (`ai_provider: fake`, a stack started with the fixtures of
  `service/frontend/e2e/ai-fixtures`): the whole one-click flow (save, tailor, the result with
  score, coverage and the honesty note, PDF and DOCX downloads checked on disk under the backend's
  file name, a cover letter, the web app opened on the tailoring, mark as applied and the web
  app's listing page saying so), the worker following a tailoring with the panel closed until its
  notification, and "Extract with AI" on a page the detector does not recognise. The fixtures name
  the sample CV's items, so the test saves the sample as the main CV while nothing is saved yet
  (it never replaces a main CV that is not the sample).
- On a backend **without AI**: the "AI is not set up" notice and the keyword match.

**The autofill tests** (`e2e/autofill.spec.ts`) fill synthetic application forms
(`test/fixtures/pages/apply/`, `careers/apply.html`; fictional, imitating only the structures the
filler meets): a hosted board page in the style of Greenhouse (the listing and its form, an
equal-opportunity section, a résumé upload behind a styled button, a location box that suggests
places as one types), an application page in the style of Lever reached from a listing (fields
whose values live in a script's state like a framework's controlled inputs; radio cards), a
multi-step wizard in the style of Workday (web components with shadow roots, `data-automation-id`
labels, dropdown buttons, a hidden upload), a German form (salutation and date of birth: sensitive;
a privacy consent: left for the owner), and a form inside another origin's iframe (the second
fixture port; the same port under `127.0.0.1` stands for a site the extension may not read). They
check the values in the page, the attached file's name (`input.files[0].name`), that sensitive
questions stay untouched, that no form was submitted and no submit or next control clicked by a
script (`watch.js`), the bar and the panel's counts, Next/Undo/Save answers, the saved answer in
the web app's answer library, and axe on the panel. They save the sample CV as the main CV and a
fictional application profile while both are still the defaults (never replacing yours), take the
answers they write out of the library before they start, and revoke their token. With the fake AI
provider they also tailor the CV first and expect the tailored CV in the upload field; without AI
the open questions stay empty.

**The profile import test** (`e2e/profile.spec.ts`) serves the synthetic profile pages of
`test/fixtures/profile/en/` under the site's own address (`https://www.linkedin.com/in/alex-example/`
and its experience "Show all" page) with a page route, so the content script and the panel meet
them where they would meet the real ones; every other request to the site answers 404 from the
route, and the test browser maps the site's name to this machine
(`--host-resolver-rules`), so nothing reaches the site. It reads both pages from the panel, sends
them, checks the import in the backend and its review page in the web app, merges it into the
main CV through the API and restores the sample CV afterwards (only while the main CV is the
sample, as the other tests). It needs no AI.

**Light and dark**: `expectAccessible` (`e2e/fixtures.ts`) runs axe on the panel and the options
page in the dark and the light scheme (emulated; the extension follows the browser's scheme by
default), and `e2e/appearance.spec.ts` checks the options page's colour scheme choice.

A developer stack for all of them (PowerShell, from the repository root; one port for the stack,
two others for the fixtures):

```powershell
scripts\stack.ps1 up -Project cve-<name> -Port 8491 -AiFixtures service\frontend\e2e\ai-fixtures
cd extension; $env:E2E_BACKEND_URL='http://localhost:8491'; $env:E2E_FIXTURE_PORT='8492'; $env:E2E_FRAME_PORT='8493'; npm run e2e
cd ..; scripts\stack.ps1 up -Project cve-<name> -Port 8491      # the same stack without AI
cd extension; npm run e2e                                         # now the no-AI test runs
cd ..; scripts\stack.ps1 reset -Yes -Project cve-<name> -Port 8491
```

The tests load the extension into Playwright's Chromium in headless mode (persistent profile,
`--load-extension`). They read the badge through the service worker, and open the side panel's
page in a tab with `?tabId=<id>` (Playwright cannot open the real side panel). Downloads go to a
folder inside the throwaway profile, never to the machine's own Downloads folder; the tailoring
test hands them back from Playwright to Chrome's own download manager (CDP
`Browser.setDownloadBehavior: default`), because Playwright would save every file under a random
name and hide the name the extension gave. They use the build in
`dist-e2e/`, which differs from `dist/` in one thing: its manifest grants host access to the test
backend and to the fixture server's two origins at install, because a test cannot click Chrome's
permission prompt and needs tab URLs to find its tabs (for the same reason the autofill tests
cannot press **Allow access and fill**: they check that the panel names the site). One test loads
the release build `dist/` itself and checks that it starts, asks for no host access and detects a
listing. Axe checks the side panel (listing, empty state, before and after tailoring, the AI
review, without AI, before and after a fill, asking for site access) and the options page.

### In containers

From the repository root (the build context includes `service/api/openapi.yaml`):

```bash
# check:api, lint, typecheck, unit tests, build and package in node:24.22.3-alpine3.23
docker build -f extension/Dockerfile --target ci -t cve-extension-ci .
# browser tests in mcr.microsoft.com/playwright:v1.65.1-noble, against a backend on the host
docker build -f extension/Dockerfile --target e2e -t cve-extension-e2e .
docker run --rm --init --ipc=host -e E2E_BACKEND_URL=http://host.docker.internal:8494 cve-extension-e2e
docker image rm cve-extension-ci cve-extension-e2e
```

Against a stack of `scripts/stack.*` instead, join its `edge` network and use the proxy's
in-network name (the proxy answers only `localhost`, `127.0.0.1` and `proxy`, so
`host.docker.internal` would get 421):
`docker run --rm --init --ipc=host --network cve-<name>_edge -e E2E_BACKEND_URL=http://proxy:8080 -e E2E_FIXTURE_PORT=8492 -e E2E_FRAME_PORT=8493 cve-extension-e2e`.

CI: `.github/workflows/ci.yml` (`extension` job: API type check, lint, typecheck, unit tests, and
production build). The Playwright browser suite runs against a developer stack as above.

## Adding a site reader

1. A synthetic page in `test/fixtures/sites/<site>.html` that imitates only the markers the
   reader uses, with fictional content (D-24).
2. `src/content/sites/<site>.ts`: `host`, `isJobUrl` (cheap, URL only), `spa`, and `extract`
   (title and description required, the rest optional; `describe()`/`describeParts()` split the
   sections). Add it to `sites/index.ts` and its id to `LISTING_SOURCES` in `src/shared/listing.ts`
   (the jobs slice's backend must accept the new value first: additive change).
3. A case in `src/content/sites/sites.test.ts`, the site's name in both message files
   (`panel.source.<id>`), and a row in the table above.
