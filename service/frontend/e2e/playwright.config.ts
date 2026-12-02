import { defineConfig, devices } from '@playwright/test';

// The stack under test: the web app with its /api behind one origin (the local stack's proxy, or
// the dev server with its /api proxy). Default: this session's own stack (e2e/compose.yml). The
// clipboard check needs a secure context: http://localhost or https.
const baseURL = process.env.E2E_BASE_URL ?? 'http://localhost:8482';

export default defineConfig({
  testDir: './tests',
  // One shared backend: the specs change the owner's data, so they run one at a time.
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    locale: 'en-US',
    colorScheme: 'dark',
    // The app respects reduced motion: dialogs appear at once, so the checks never see a fade.
    reducedMotion: 'reduce',
    trace: 'retain-on-failure',
  },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } } },
    { name: 'phone', use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 } } },
  ],
});
