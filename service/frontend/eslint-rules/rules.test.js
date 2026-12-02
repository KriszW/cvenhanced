import path from 'node:path';
import { RuleTester } from 'eslint';
import { afterAll, describe, it } from 'vitest';
import cve from './index.js';

RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;
RuleTester.afterAll = afterAll;

const srcDir = path.resolve('/repo/src');
const file = (rel) => path.join(srcDir, rel);
const tester = new RuleTester({ languageOptions: { ecmaVersion: 'latest', sourceType: 'module' } });

tester.run('no-cross-feature-imports', cve.rules['no-cross-feature-imports'], {
  valid: [
    { code: "import x from './queries';", filename: file('features/settings/Page.tsx'), options: [{ srcDir }] },
    { code: "import x from '@/shared/api/client';", filename: file('features/settings/Page.tsx'), options: [{ srcDir }] },
    { code: "import x from '@/features/settings/manifest';", filename: file('app/registry.ts'), options: [{ srcDir }] },
    { code: "import x from 'react';", filename: file('shared/ui/X.tsx'), options: [{ srcDir }] },
  ],
  invalid: [
    {
      code: "import x from '@/features/home/manifest';",
      filename: file('features/settings/Page.tsx'),
      options: [{ srcDir }],
      errors: [{ messageId: 'otherFeature' }],
    },
    {
      code: "export { y } from '../../home/cards';",
      filename: file('features/settings/parts/Page.tsx'),
      options: [{ srcDir }],
      errors: [{ messageId: 'otherFeature' }],
    },
    {
      code: "const m = import('../about/AboutPage');",
      filename: file('features/settings/manifest.ts'),
      options: [{ srcDir }],
      errors: [{ messageId: 'otherFeature' }],
    },
    {
      code: "import { features } from '@/app/registry';",
      filename: file('features/home/HomePage.tsx'),
      options: [{ srcDir }],
      errors: [{ messageId: 'featureToApp' }],
    },
    {
      code: "import x from '../../features/settings/queries';",
      filename: file('shared/ui/X.tsx'),
      options: [{ srcDir }],
      errors: [{ messageId: 'sharedUp' }],
    },
  ],
});

tester.run('no-colour-literals', cve.rules['no-colour-literals'], {
  valid: [
    "const a = 'var(--mantine-color-brand-6)';",
    "const b = 'brand.6';",
    "const c = '/settings#tokens';",
    "const d = '&#123;';",
  ],
  invalid: [
    { code: "const a = '#fff';", errors: [{ messageId: 'colour' }] },
    { code: "const a = '1px solid #12AB34';", errors: [{ messageId: 'colour' }] },
    { code: "const a = 'rgb(0, 0, 0)';", errors: [{ messageId: 'colour' }] },
    { code: 'const a = `hsl(${h} 50% 50%)`;', errors: [{ messageId: 'colour' }] },
    { code: "const a = 'oklch(0.7 0.1 200)';", errors: [{ messageId: 'colour' }] },
  ],
});

tester.run('cqrs-split', cve.rules['cqrs-split'], {
  valid: [
    { code: "import { useQuery } from '@tanstack/react-query'; api.GET('/x');", filename: file('features/a/queries.ts') },
    { code: "import { useMutation } from '@tanstack/react-query'; api.POST('/x');", filename: file('features/a/mutations.ts') },
    { code: "import { useQueryClient } from '@tanstack/react-query';", filename: file('features/a/Page.tsx') },
    { code: "other.GET('/x');", filename: file('features/a/Page.tsx') },
  ],
  invalid: [
    {
      code: "import { useMutation } from '@tanstack/react-query';",
      filename: file('features/a/queries.ts'),
      errors: [{ messageId: 'mutationHook' }],
    },
    {
      code: "import { useInfiniteQuery } from '@tanstack/react-query';",
      filename: file('features/a/mutations.ts'),
      errors: [{ messageId: 'queryHook' }],
    },
    {
      code: "import { useQuery } from '@tanstack/react-query';",
      filename: file('features/a/Page.tsx'),
      errors: [{ messageId: 'queryHook' }],
    },
    { code: "api.DELETE('/x');", filename: file('features/a/queries.ts'), errors: [{ messageId: 'write' }] },
    { code: "api.GET('/x');", filename: file('features/a/mutations.ts'), errors: [{ messageId: 'read' }] },
  ],
});
