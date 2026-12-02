import AxeBuilder from '@axe-core/playwright';
import type { APIRequestContext, BrowserContext, Frame, Page, Worker } from '@playwright/test';
import { BACKEND, BLOCKED_FRAME_FIXTURES, badgeText, expect, expectAccessible, FIXTURES, FRAME_FIXTURES, openPanel, tabIdOf, test } from './fixtures';

// "Fill application" (A-03, D-15 to D-17) against a real backend (README.md, "Browser tests") on
// synthetic application forms in the style of the hosted job boards the extension meets
// (test/fixtures/pages/apply, careers/apply.html). The AI draft is checked on the fake provider
// only; on a backend without AI those questions are left for the owner. Browser tests never send
// a CV to a real AI provider.
test.skip(process.env.E2E_SKIP_BACKEND !== undefined, 'E2E_SKIP_BACKEND is set');

const WCAG = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'];
/** The fake AI's draft (service/frontend/e2e/ai-fixtures/autofill.draft.json). */
const AI_DRAFT = 'I want to build calm, reliable payment services in Go.';
const MAIN_CV_FILE = 'Jordan Sample - CV.pdf';
const PORTFOLIO = 'https://portfolio.example.com/jordan-sample';
const LINKEDIN = 'https://www.example.com/in/jordan-sample';

/** The fictional application profile the tests fill from (saved only while the profile is the default). */
const PROFILE = {
  contact: {
    given_name: 'Jordan',
    family_name: 'Sample',
    email: 'jordan.sample@example.com',
    phone: '+36 1 555 0123',
    address: { street: 'Példa utca 1.', postal_code: '1011', city: 'Budapest', country_code: 'HU' },
  },
  links: { linkedin: LINKEDIN, portfolio: PORTFOLIO, other: [] },
  work_authorisation: { authorised_regions: ['EU'], needs_sponsorship: false, visa_status: '' },
  salary: { amount: { amount_minor: 3_000_000_000, currency: 'HUF' }, period: 'year', negotiable: true },
  notice_period_days: 30,
  notice_period_text: '',
  earliest_start: '2027-02-01',
  relocation: { willing: true, regions: ['HU'] },
  remote_preference: 'hybrid',
  driving_licence: { has: true, categories: ['B'] },
  references: [],
};

interface Info {
  ai_configured: boolean;
  ai_provider: string | null;
}

async function backendInfo(request: APIRequestContext): Promise<Info> {
  const response = await request.get(`${BACKEND}/api/v1/info`);
  expect(response.status(), 'the backend at E2E_BACKEND_URL answers').toBe(200);
  return (await response.json()) as Info;
}

/** The sample CV as the main CV, as the tailoring test does (never replacing one that is not the sample). */
async function ensureSampleCv(request: APIRequestContext): Promise<boolean> {
  const current = await request.get(`${BACKEND}/api/v1/cv`);
  expect(current.status()).toBe(200);
  const cv = (await current.json()) as { revision: number; is_sample: boolean; document: { basics: { name: string } } };
  if (!cv.is_sample) return cv.document.basics.name === 'Jordan Sample';
  const saved = await request.put(`${BACKEND}/api/v1/cv`, { data: { revision: cv.revision, document: cv.document } });
  expect(saved.status(), 'save the sample as the main CV').toBe(200);
  return true;
}

/** The test profile, saved while the profile is the default; a profile someone saved is never replaced. */
async function ensureProfile(request: APIRequestContext): Promise<boolean> {
  const current = await request.get(`${BACKEND}/api/v1/profile`);
  expect(current.status()).toBe(200);
  const view = (await current.json()) as { is_default: boolean; profile: { links: { portfolio?: string } } };
  if (!view.is_default) return view.profile.links.portfolio === PORTFOLIO;
  const saved = await request.put(`${BACKEND}/api/v1/profile`, { data: PROFILE });
  expect(saved.status(), 'save the test profile').toBe(204);
  return true;
}

/** Creates a token as the owner (local-owner mode) and stores it in the extension; answers its id. */
async function pair(worker: Worker, request: APIRequestContext): Promise<string> {
  const created = await request.post(`${BACKEND}/api/v1/tokens`, { data: { name: 'Browser test (autofill)' } });
  expect(created.status()).toBe(201);
  const { id, token } = (await created.json()) as { id: string; token: string };
  await worker.evaluate(async ([backendUrl, secret]) => chrome.storage.local.set({ backendUrl, token: secret }), [BACKEND, token] as const);
  return id;
}

let tokenId: string | null = null;

/**
 * Every test attaches the CV the backend renders as a PDF (GET /api/v1/autofill/files/main_cv,
 * through Gotenberg). A backend that cannot render fails here with the reason, not later as an
 * empty upload field. Asked once per run.
 */
let rendersPdf = false;

async function expectRendersPdf(request: APIRequestContext): Promise<void> {
  if (rendersPdf) return;
  const file = await request.get(`${BACKEND}/api/v1/autofill/files/main_cv`);
  const reason = file.ok() ? '' : ` (${String(file.status())} ${((await file.json().catch(() => ({}))) as { status_name?: string }).status_name ?? ''})`;
  expect(
    file.ok() && file.headers()['content-type'] === 'application/pdf',
    `the backend at E2E_BACKEND_URL must render the main CV as a PDF${reason}: it needs a Gotenberg (render.gotenbergUrl, SERVICE_RENDER_GOTENBERGURL; the stack has one, a native backend needs one started next to it)`,
  ).toBe(true);
  rendersPdf = true;
}

test.beforeEach(async ({ worker, request }) => {
  const info = await backendInfo(request);
  test.skip(info.ai_provider !== null && info.ai_provider !== 'fake', 'runs on the fake AI provider or without AI only');
  test.skip(!(await ensureSampleCv(request)), 'the main CV is not the sample the tests were written for');
  test.skip(!(await ensureProfile(request)), 'the application profile is not the test profile');
  await expectRendersPdf(request);
  tokenId = await pair(worker, request);
});

test.afterEach(async ({ request }) => {
  if (tokenId !== null) await request.delete(`${BACKEND}/api/v1/tokens/${tokenId}`);
  tokenId = null;
});

async function openPage(context: BrowserContext, worker: Worker, url: string): Promise<{ page: Page; tabId: number }> {
  const page = await context.newPage();
  await page.goto(url);
  return { page, tabId: await tabIdOf(worker, url) };
}

/** Nothing was submitted and no submit or next control was clicked by a script (watch.js). */
async function expectNotSubmitted(page: Page | Frame, url: string): Promise<void> {
  expect(page.url()).toBe(url);
  expect(await page.evaluate(() => ({ submitted: document.documentElement.dataset.submitted ?? null, clicked: document.documentElement.dataset.clicked ?? null }))).toEqual({
    submitted: null,
    clicked: null,
  });
}

async function fileName(page: Page | Frame, selector: string): Promise<string | null> {
  return page.locator(selector).evaluate((input) => (input as HTMLInputElement).files?.[0]?.name ?? null);
}

async function fill(panel: Page): Promise<void> {
  const application = panel.getByRole('region', { name: 'Application' });
  await application.getByRole('button', { name: /^Fill (application|again)/ }).click();
  await expect(application.getByTestId('autofill-result').or(application.getByTestId('autofill-error'))).toBeVisible({ timeout: 60_000 });
  await expect(application.getByTestId('autofill-error')).toBeHidden();
}

/** Takes earlier runs' answers to these questions out of the library, so the plan drafts them again. */
async function forgetAnswers(request: APIRequestContext, questions: string[]): Promise<void> {
  for (const question of questions) {
    const found = await request.get(`${BACKEND}/api/v1/autofill/answers`, { params: { q: question.replace(/[^\p{L}\p{N} ]/gu, ' ') } });
    const { items } = (await found.json()) as { items: { id: string; question: string }[] };
    for (const item of items.filter((i) => i.question === question)) {
      expect((await request.delete(`${BACKEND}/api/v1/autofill/answers/${item.id}`)).ok()).toBe(true);
    }
  }
}

test('a hosted board page: fills from the profile and the CV, attaches the CV, drafts the open question, leaves sensitive questions, never submits, saves the answers', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const fakeAi = (await backendInfo(request)).ai_provider === 'fake';
  await forgetAnswers(request, ['Why do you want to work at Example Systems?', 'How did you hear about this job?']);
  const url = `${FIXTURES}/apply/greenhouse-style.html?run=${String(Date.now())}`;
  const { page, tabId } = await openPage(context, worker, url);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  const panel = await openPanel(context, extensionId, tabId);
  const application = panel.getByRole('region', { name: 'Application' });
  await expect(application.getByRole('button', { name: 'Fill application' })).toBeVisible();
  await expect(application.getByTestId('autofill-no-listing')).toBeVisible();
  await expectAccessible(panel, 'panel before the fill');

  // The listing's clipped description: its "Show the full description" link sits below the text, not over it.
  const description = panel.getByTestId('listing-description');
  const clipped = await description.locator(':scope > div').first().boundingBox();
  const link = await description.getByRole('button', { name: 'Show the full description' }).boundingBox();
  expect(clipped !== null && link !== null && link.y >= clipped.y + clipped.height).toBe(true);
  await expect(panel.getByTestId('listing-employment-type')).toHaveText('Full-time');

  await fill(panel);

  // From the profile and the CV.
  await expect(page.locator('#first_name')).toHaveValue('Jordan');
  await expect(page.locator('#last_name')).toHaveValue('Sample');
  await expect(page.locator('#email')).toHaveValue('jordan.sample@example.com');
  await expect(page.locator('#phone')).not.toHaveValue('');
  await expect(page.locator('#linkedin')).toHaveValue(LINKEDIN);
  await expect(page.locator('#authorized')).toHaveValue('1');
  // The location box suggests places as one types; the fill chose the suggestion.
  await expect(page.locator('#location')).toHaveValue('Budapest, Hungary');
  // The main CV, fetched by the worker with the token and put into the hidden upload field.
  expect(await fileName(page, '#resume')).toBe(MAIN_CV_FILE);
  await expect(application.getByTestId('autofill-file')).toHaveText(`Attached: ${MAIN_CV_FILE}`);
  if (fakeAi) await expect(page.locator('#why')).toHaveValue(AI_DRAFT);
  // Sensitive questions (D-17) are untouched.
  for (const id of ['#gender', '#veteran', '#disability']) await expect(page.locator(id)).toHaveValue('');
  await expectNotSubmitted(page, url);

  // The bar on the page and the panel say the same.
  const bar = page.getByRole('region', { name: 'CVEnhanced autofill' });
  await expect(bar).toContainText('Left for you 3 (sensitive)');
  await expect(application.getByTestId('autofill-sensitive')).toHaveText('Left for you 3 (sensitive)');
  const filled = await application.getByTestId('autofill-filled').textContent();
  await expect(bar).toContainText(filled ?? 'missing');
  await expectAccessible(panel, 'panel after the fill');
  // The bar follows the page's scheme (the owner's setting is "System"): axe in both.
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    const barResults = await new AxeBuilder({ page }).include('[data-cvenhanced="autofill-bar"]').withTags(WCAG).analyze();
    expect(barResults.violations.map((v) => v.id), `the bar on the page (${scheme})`).toEqual([]);
  }

  // "Next field to review" brings a marked field into focus.
  await bar.getByRole('button', { name: 'Next field to review' }).click();
  await expect.poll(() => page.evaluate(() => document.activeElement?.id ?? '')).toMatch(/^(why|gender|veteran|disability|heard)$/);

  // The owner edits the draft and keeps it: Save answers puts it into the answer library.
  const answer = `Calm, observable payment services ${String(Date.now())}.`;
  await page.locator('#why').fill(answer);
  await page.locator('#heard').fill('A former colleague');
  await bar.getByRole('button', { name: 'Save answers' }).click();
  await expect(bar).toContainText('Answers saved:');
  await expect(application.getByTestId('autofill-learned')).toContainText('Saved:');
  const library = await request.get(`${BACKEND}/api/v1/autofill/answers`, { params: { q: answer.split(' ').at(-1)?.replace('.', '') ?? '' } });
  const { items } = (await library.json()) as { items: { question: string; answer: string; origin: string; was_ai_draft: boolean }[] };
  expect(items.find((i) => i.answer === answer)).toMatchObject({ question: 'Why do you want to work at Example Systems?', origin: 'learned', was_ai_draft: fakeAi });
  // The web app's answer library shows it (where the backend serves the web app: a stack, not the
  // bare backend of CI, where the API check above is the proof).
  const webApp = await request.get(`${BACKEND}/answers`);
  if (webApp.ok() && (webApp.headers()['content-type'] ?? '').startsWith('text/html')) {
    const web = await context.newPage();
    await web.goto(`${BACKEND}/answers`);
    await web.getByRole('searchbox').fill(answer.split(' ').at(-1)?.replace('.', '') ?? '');
    await expect(web.getByRole('listitem', { name: 'Why do you want to work at Example Systems?' })).toContainText(answer);
  }

  // Undo puts back what the fields held.
  await panel.bringToFront();
  await application.getByRole('button', { name: 'Undo fill' }).click();
  await expect(application.getByTestId('autofill-undone')).toBeVisible();
  await expect(page.locator('#first_name')).toHaveValue('');
  await expect(page.locator('#authorized')).toHaveValue('');
  expect(await fileName(page, '#resume')).toBeNull();
  await expect(bar).toBeHidden();
  await expectNotSubmitted(page, url);
});

test('an application page after its listing: the remembered listing and its tailored CV, controlled inputs, filled fields kept', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const fakeAi = (await backendInfo(request)).ai_provider === 'fake';
  const listingUrl = `${FIXTURES}/careers/senior-go-engineer.html?run=${String(Date.now())}`;
  const { page, tabId } = await openPage(context, worker, listingUrl);
  await expect.poll(() => badgeText(worker, tabId)).toBe('JOB');
  const panel = await openPanel(context, extensionId, tabId);
  if (fakeAi) {
    // The one click first: the fill then attaches the tailored CV (D-15).
    await panel.getByRole('region', { name: 'CV' }).getByRole('button', { name: 'Tailor CV' }).click();
    await expect(panel.getByTestId('tailoring-result')).toBeVisible({ timeout: 60_000 });
  } else {
    await panel.getByRole('button', { name: 'Save listing' }).click();
  }
  await expect(panel.getByTestId('tracker-status')).toHaveText('Saved');

  // The owner goes on to the application page in the same tab and types a phone number first.
  const applyUrl = `${FIXTURES}/careers/apply.html`;
  await page.goto(applyUrl);
  await page.locator('input[name="phone"]').fill('+36 30 000 0000');
  await panel.reload();
  const application = panel.getByRole('region', { name: 'Application' });
  await expect(application.getByTestId('autofill-listing')).toHaveText('For: Senior Go Engineer at Example Systems Kft.');

  await fill(panel);
  await expect(page.locator('input[name="name"]')).toHaveValue('Jordan Sample');
  await expect(page.locator('input[name="email"]')).toHaveValue('jordan.sample@example.com');
  await expect(page.locator('input[name="urls[Portfolio]"]')).toHaveValue(PORTFOLIO);
  // Kept: it held a value and "Overwrite filled fields" was off.
  await expect(page.locator('input[name="phone"]')).toHaveValue('+36 30 000 0000');
  await expect(application).toContainText('1 field already held a value and was kept.');
  // Sensitive: the pronoun question.
  await expect(page.locator('input[name="cards[pronoun][field0]"]')).toHaveValue('');
  const attached = fakeAi ? 'Jordan Sample - Example Systems Kft - Senior Go Engineer.pdf' : MAIN_CV_FILE;
  expect(await fileName(page, 'input[name="resume"]')).toBe(attached);
  await expect(application.getByTestId('autofill-file')).toHaveText(`Attached: ${attached}`);
  // The page's own state (a framework's controlled inputs) saw the values, and they stay after its re-render.
  await expect(page.locator('#state-summary')).toContainText('"name":"Jordan Sample"');
  await page.waitForTimeout(600);
  await expect(page.locator('input[name="name"]')).toHaveValue('Jordan Sample');
  await expectNotSubmitted(page, applyUrl);
});

test('a multi-step wizard of web components: fills the step on show, never presses Next', async ({ context, worker, extensionId, request }) => {
  test.setTimeout(120_000);
  const fakeAi = (await backendInfo(request)).ai_provider === 'fake';
  const url = `${FIXTURES}/apply/workday-style.html`;
  const { page, tabId } = await openPage(context, worker, url);
  const panel = await openPanel(context, extensionId, tabId);

  await fill(panel);
  const field = (automation: string) => page.locator(`[data-automation-id="${automation}"]`);
  await expect(field('legalNameSection_firstName')).toHaveValue('Jordan');
  await expect(field('legalNameSection_lastName')).toHaveValue('Sample');
  await expect(field('email')).toHaveValue('jordan.sample@example.com');
  // The dropdown was opened and its option chosen.
  await expect(field('countryDropdown')).toHaveText('Hungary');
  await expect(page.locator('#step-title')).toHaveText('My Information');
  await expectNotSubmitted(page, url);

  // The owner presses Next; the next click fills the step now showing.
  await page.getByRole('button', { name: 'Next', exact: true }).click();
  await expect(page.locator('#step-title')).toHaveText('My Experience');
  await fill(panel);
  await expect(page.locator('[data-automation-id="file-upload-status"]')).toHaveText(`Uploaded: ${MAIN_CV_FILE}`);
  if (fakeAi) await expect(field('motivation')).toHaveValue(AI_DRAFT);
  await expect(page.locator('#step-title')).toHaveText('My Experience');

  await page.getByRole('button', { name: 'Next', exact: true }).click();
  await fill(panel);
  // The voluntary self-identification step: everything is left for the owner.
  await expect(field('gender')).toHaveText('Select One');
  await expect(field('ethnicityDropdown')).toHaveText('Select One');
  await expect(panel.getByTestId('autofill-sensitive')).toHaveText('Left for you 2 (sensitive)');
  await expectNotSubmitted(page, url);
});

test('a German form: names, address and country from the profile, the CV attached, consents and sensitive questions left', async ({ context, worker, extensionId }) => {
  test.setTimeout(90_000);
  const url = `${FIXTURES}/apply/german.html`;
  const { page, tabId } = await openPage(context, worker, url);
  const panel = await openPanel(context, extensionId, tabId);

  await fill(panel);
  await expect(page.locator('#vorname')).toHaveValue('Jordan');
  await expect(page.locator('#nachname')).toHaveValue('Sample');
  await expect(page.locator('#mail')).toHaveValue('jordan.sample@example.com');
  await expect(page.locator('#ort')).toHaveValue('Budapest');
  await expect(page.locator('#plz')).toHaveValue('1011');
  await expect(page.locator('#land')).toHaveValue('HU');
  await expect(page.locator('#eintritt')).toHaveValue('2027-02-01');
  expect(await fileName(page, '#cv')).toBe(MAIN_CV_FILE);
  // Sensitive (D-17): salutation and date of birth; consent: only the owner gives it.
  await expect(page.locator('#anrede')).toHaveValue('');
  await expect(page.locator('#geburtsdatum')).toHaveValue('');
  await expect(page.locator('input[name="datenschutz"]')).not.toBeChecked();
  await expect(panel.getByTestId('autofill-sensitive')).toHaveText('Left for you 2 (sensitive)');
  await expect(panel.getByTestId('autofill-missing')).not.toHaveText('Missing 0');
  await expectNotSubmitted(page, url);
});

test('a form inside another site\'s frame: filled there, marked from the page; a frame it may not read is named', async ({ context, worker, extensionId }) => {
  test.setTimeout(90_000);
  const url = `${FIXTURES}/apply/embed-host.html?frame=${encodeURIComponent(FRAME_FIXTURES)}`;
  const { page, tabId } = await openPage(context, worker, url);
  const frame = page.frameLocator('iframe[title="Application form"]');
  await expect(frame.locator('#fn')).toBeVisible();
  const panel = await openPanel(context, extensionId, tabId);

  await fill(panel);
  await expect(frame.locator('#fn')).toHaveValue('Jordan');
  await expect(frame.locator('#ln')).toHaveValue('Sample');
  await expect(frame.locator('#em')).toHaveValue('jordan.sample@example.com');
  expect(await frame.locator('#cv').evaluate((input) => (input as HTMLInputElement).files?.[0]?.name ?? null)).toBe(MAIN_CV_FILE);
  await expect(frame.locator('#gender')).toHaveValue('');
  // The bar is on the page itself, counting the frame's fields.
  await expect(page.getByRole('region', { name: 'CVEnhanced autofill' })).toContainText('Left for you 1 (sensitive)');
  const inner = page.frames().find((f) => f.url().startsWith(FRAME_FIXTURES));
  if (inner === undefined) throw new Error('no frame');
  await expectNotSubmitted(inner, `${FRAME_FIXTURES}/apply/embedded-form.html`);
  await expectNotSubmitted(page, url);

  // The same form from an origin the extension may not read: the panel names it and offers access.
  const blockedUrl = `${FIXTURES}/apply/embed-host.html?frame=${encodeURIComponent(BLOCKED_FRAME_FIXTURES)}&blocked=1`;
  const blocked = await openPage(context, worker, blockedUrl);
  await expect(blocked.page.frameLocator('iframe').locator('#fn')).toBeVisible();
  const blockedPanel = await openPanel(context, extensionId, blocked.tabId);
  await blockedPanel.getByRole('region', { name: 'Application' }).getByRole('button', { name: 'Fill application' }).click();
  const notice = blockedPanel.getByTestId('autofill-blocked');
  await expect(notice).toContainText(BLOCKED_FRAME_FIXTURES.replace('http://', ''));
  await expect(notice.getByRole('button', { name: 'Allow access and fill' })).toBeVisible();
  await expectAccessible(blockedPanel, 'panel asking for access');
});
