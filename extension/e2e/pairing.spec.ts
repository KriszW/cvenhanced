import { BACKEND, expect, expectAccessible, test } from './fixtures';

// Needs a running backend (README.md, "Browser tests"): its local-owner mode lets this test,
// as the owner, create a token the way the web app's Settings page does.
test.skip(process.env.E2E_SKIP_BACKEND !== undefined, 'E2E_SKIP_BACKEND is set');

const DISPLAY_NAME = 'Alex Example';
/** The token this test made in the backend, revoked after it (pass or fail). */
let createdTokenId: string | null = null;

test.afterEach(async ({ request }) => {
  if (createdTokenId === null) return;
  const revoked = await request.delete(`${BACKEND}/api/v1/tokens/${createdTokenId}`);
  createdTokenId = null;
  expect(revoked.ok(), 'the test token is revoked').toBe(true);
});

test('pairing: paste a token in the options page, test the connection, see the owner', async ({ context, extensionId, request }) => {
  const me = await request.patch(`${BACKEND}/api/v1/me`, { data: { display_name: DISPLAY_NAME } });
  expect(me.status(), 'the backend at E2E_BACKEND_URL answers in local-owner mode').toBe(204);
  const created = await request.post(`${BACKEND}/api/v1/tokens`, { data: { name: 'Browser test' } });
  expect(created.status()).toBe(201);
  const { id: tokenId, token } = (await created.json()) as { id: string; token: string };
  createdTokenId = tokenId;

  const options = await context.newPage();
  await options.goto(`chrome-extension://${extensionId}/options.html`);
  await expect(options.getByRole('heading', { name: 'CVEnhanced settings' })).toBeVisible();
  await expect(options.getByTestId('token-state')).toHaveText('No token is saved.');
  await expectAccessible(options, 'options page');

  // A token that is not one: refused by the backend, explained.
  await options.getByRole('textbox', { name: 'Backend address' }).fill(BACKEND);
  await options.getByLabel('Personal access token').fill(`cve_${'0'.repeat(43)}`);
  await options.getByRole('button', { name: 'Test connection' }).click();
  await expect(options.getByTestId('connection-result')).toContainText('The backend refused the token');

  // The real one.
  await options.getByLabel('Personal access token').fill(token);
  await options.getByRole('button', { name: 'Test connection' }).click();
  await expect(options.getByTestId('connection-result')).toHaveText(`Connected as ${DISPLAY_NAME}.`);
  await expect(options.getByTestId('token-state')).toHaveText('A token is saved for this address.');
  await expect(options.getByLabel('Personal access token')).toHaveValue('');

  // The side panel's footer shows the same.
  const panel = await context.newPage();
  await panel.goto(`chrome-extension://${extensionId}/sidepanel.html`);
  await expect(panel.getByTestId('connection-status')).toContainText(`Connected as ${DISPLAY_NAME}`);

  // Forget the token: the panel follows.
  await options.bringToFront();
  await options.getByRole('button', { name: 'Forget token' }).click();
  await expect(options.getByTestId('token-state')).toHaveText('No token is saved.');
  await expect(panel.getByTestId('connection-status')).toContainText('Not paired with CVEnhanced');
});

