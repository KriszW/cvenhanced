// Browser tests with the built extension (dist-e2e, `npm run build:e2e`) loaded into Chromium.
// The fixture server runs on 8484 (E2E_FIXTURE_PORT); the pairing and tailoring tests need a
// backend at E2E_BACKEND_URL (README.md, "Browser tests").
import { defineConfig } from '@playwright/test';

const fixturePort = process.env.E2E_FIXTURE_PORT ?? '8484';

export default defineConfig({
  testDir: 'e2e',
  timeout: 45_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  // One browser with the extension at a time: each test file starts its own persistent profile.
  workers: 1,
  retries: 0,
  forbidOnly: process.env.CI !== undefined,
  reporter: [['list']],
  use: { trace: 'retain-on-failure' },
  webServer: {
    command: 'node e2e/serve-fixtures.mjs',
    url: `http://localhost:${fixturePort}/healthz`,
    reuseExistingServer: process.env.CI === undefined,
    timeout: 20_000,
  },
});
