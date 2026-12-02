import { expect, test as base } from '@playwright/test';

export { expect };

/**
 * Every test starts with the owner's interface language set to English (the specs share one
 * backend, and one of them switches the language). The request has no Origin header, which the
 * backend accepts in local-owner mode, like a local script.
 */
export const test = base.extend<{ englishOwner: undefined }>({
  englishOwner: [
    async ({ request }, use) => {
      const reset = await request.patch('/api/v1/me', { data: { locale: 'en' } });
      expect(reset.status(), 'reset the owner’s language').toBe(204);
      await use(undefined);
    },
    { auto: true },
  ],
});
