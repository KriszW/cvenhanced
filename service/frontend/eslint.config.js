import path from 'node:path';
import js from '@eslint/js';
import { defineConfig, globalIgnores } from 'eslint/config';
import i18next from 'eslint-plugin-i18next';
import reactHooks from 'eslint-plugin-react-hooks';
import { reactRefresh } from 'eslint-plugin-react-refresh';
import globals from 'globals';
import tseslint from 'typescript-eslint';
import cve from './eslint-rules/index.js';

const srcDir = path.join(import.meta.dirname, 'src');
const testFiles = ['src/**/*.test.{ts,tsx}', 'src/test/**'];

// JSX attributes that never hold text a person reads (ids, layout, theme names, routing). Every
// other attribute, aria-label/title/placeholder/label/description included, must come from the
// message files.
const nonTextAttributes = [
  ...['className', 'styleName', 'style', 'type', 'key', 'id', 'width', 'height'],
  ...['styles', 'classNames', 'vars', 'component', 'to', 'href', 'target', 'rel', 'src', 'role', 'scope'],
  ...['lang', 'dir', 'name', 'htmlFor', 'autoComplete', 'inputMode', 'enterKeyHint', 'layout', 'orientation'],
  ...['size', 'color', 'c', 'bg', 'variant', 'radius', 'shadow', 'gap', 'justify', 'align', 'wrap', 'position'],
  ...['tt', 'fw', 'fs', 'ff', 'fz', 'lh', 'ta', 'td', 'display', 'pos', 'underline'],
  ...['w', 'h', 'maw', 'mah', 'miw', 'mih', 'm', 'mt', 'mb', 'ml', 'mr', 'mx', 'my'],
  ...['p', 'pt', 'pb', 'pl', 'pr', 'px', 'py', 'hiddenFrom', 'visibleFrom'],
  'aria-(controls|labelledby|describedby|owns|activedescendant|errormessage|details|current|live)',
  'data-.*',
];

export default defineConfig([
  globalIgnores(['dist/', 'coverage/', 'node_modules/', 'e2e/node_modules/', 'e2e/test-results/', 'e2e/playwright-report/', 'src/shared/api/schema.gen.ts']),

  {
    files: ['**/*.{js,mjs}'],
    extends: [js.configs.recommended],
    languageOptions: { globals: globals.node },
  },

  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, tseslint.configs.strictTypeChecked, tseslint.configs.stylisticTypeChecked],
    languageOptions: {
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    rules: {
      '@typescript-eslint/restrict-template-expressions': ['error', { allowNumber: true }],
    },
  },

  // The app.
  {
    files: ['src/**/*.{ts,tsx}'],
    extends: [reactHooks.configs.flat['recommended-latest'], reactRefresh.configs.vite()],
    languageOptions: { globals: globals.browser },
    plugins: { i18next, cve },
    rules: {
      // Every user-visible string comes from the message files: JSX text and attributes, also
      // strings inside JSX expressions. Literal union props (variant="filled") pass through the
      // type information; the attributes above never hold text.
      'i18next/no-literal-string': [
        'error',
        {
          mode: 'jsx-only',
          'jsx-attributes': { exclude: nonTextAttributes },
          'object-properties': { exclude: ['[A-Z_-]+', 'color', 'variant', 'position'] },
        },
      ],
      'cve/no-cross-feature-imports': ['error', { srcDir }],
      'cve/no-colour-literals': 'error',
      'cve/cqrs-split': 'error',
    },
  },
  {
    files: ['src/theme.ts'],
    rules: { 'cve/no-colour-literals': 'off' },
  },
  {
    files: testFiles,
    rules: {
      'i18next/no-literal-string': 'off',
      'cve/cqrs-split': 'off',
      'cve/no-colour-literals': 'off',
      '@typescript-eslint/no-non-null-assertion': 'off',
    },
  },

  // Browser tests: own package (e2e/package.json), linted here without type information.
  {
    files: ['e2e/**/*.ts'],
    extends: [tseslint.configs.disableTypeChecked],
    languageOptions: { parserOptions: { projectService: false }, globals: globals.node },
  },

  // Node-side TypeScript files of the build.
  {
    files: ['vite.config.ts', 'vite.proxy.ts', 'vite.proxy.test.ts'],
    languageOptions: { globals: globals.node },
  },
]);
