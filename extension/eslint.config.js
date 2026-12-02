// ESLint: strict type-checked TypeScript, React hooks, no literal strings in JSX (every text
// comes from the message files), no colour literals outside src/theme.ts. Zero warnings (CI runs
// `eslint . --max-warnings 0`).
import js from '@eslint/js';
import i18next from 'eslint-plugin-i18next';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import { defineConfig } from 'eslint/config';
import tseslint from 'typescript-eslint';

const COLOUR = '/#[0-9a-fA-F]{3,8}\\b|\\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch)\\(/';
/** @type {import('eslint').Linter.RulesRecord} */
const colourRules = {
  'no-restricted-syntax': [
    'error',
    {
      selector: `Literal[value=${COLOUR}]`,
      message: 'Colours come from src/theme.ts only.',
    },
    {
      selector: `TemplateElement[value.raw=${COLOUR}]`,
      message: 'Colours come from src/theme.ts only.',
    },
  ],
};

export default defineConfig(
  { ignores: ['dist', 'dist-e2e', 'node_modules', 'test-results', 'playwright-report', 'test/fixtures', 'src/shared/api/schema.gen.ts'] },
  js.configs.recommended,
  ...tseslint.configs.strictTypeChecked,
  ...tseslint.configs.stylisticTypeChecked,
  {
    languageOptions: {
      parserOptions: {
        project: ['./tsconfig.json', './tsconfig.node.json'],
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      '@typescript-eslint/restrict-template-expressions': ['error', { allowNumber: false }],
      '@typescript-eslint/consistent-type-definitions': 'off',
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
      '@typescript-eslint/no-confusing-void-expression': ['error', { ignoreArrowShorthand: true }],
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ...reactHooks.configs.flat.recommended,
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    languageOptions: { globals: { ...globals.browser } },
    plugins: { i18next },
    rules: {
      'i18next/no-literal-string': [
        'error',
        {
          mode: 'jsx-only',
          'jsx-attributes': { exclude: ['data-testid', 'data-section', 'id', 'aria-labelledby', 'aria-describedby', 'aria-hidden', 'type', 'component', 'href', 'target', 'rel', 'variant', 'color', 'c', 'underline', 'size', 'tt', 'fs', 'fw', 'justify', 'wrap', 'align', 'gap', 'px', 'py', 'p', 'm', 'autoComplete', 'role', 'aria-live'] },
        },
      ],
      ...colourRules,
    },
  },
  {
    files: ['src/theme.ts'],
    rules: { 'no-restricted-syntax': 'off' },
  },
  {
    files: ['src/**/*.test.{ts,tsx}', 'test/**/*.ts'],
    rules: {
      'i18next/no-literal-string': 'off',
      '@typescript-eslint/no-non-null-assertion': 'off',
      '@typescript-eslint/no-unnecessary-type-parameters': 'off',
    },
  },
  {
    files: ['*.{js,mjs,ts}', 'scripts/**/*.mjs', 'build-tools/**/*.ts', 'e2e/**/*.{ts,mjs}'],
    languageOptions: { globals: { ...globals.node } },
    rules: { ...colourRules },
  },
);
