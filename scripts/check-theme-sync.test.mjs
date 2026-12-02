// Tests of the theme sync check: node --test scripts/check-theme-sync.test.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { COPY, SOURCE, compareThemes, themeParts } from './check-theme-sync.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const source = readFileSync(join(root, SOURCE), 'utf8');
const copy = readFileSync(join(root, COPY), 'utf8');

test('the two theme files are in sync', () => {
  assert.deepEqual(compareThemes(source, copy), []);
});

test('it reads every part of the source', () => {
  const parts = themeParts(source);
  for (const name of ['colours.brand', 'colours.accent', 'colours.dark', 'fontStack', 'themeOptions', 'defaultColorScheme', 'cssVariables']) {
    assert.ok(parts[name], `${name} not read`);
  }
  assert.equal(parts['colours.brand'].split(' ').length, 10);
});

test('a changed shade, radius, scheme or CSS variable is a difference', () => {
  const brandShade = /'#045a4c'/;
  assert.match(source, brandShade);
  const cases = [
    [source.replace(brandShade, "'#045a4d'"), 'colours.brand'],
    [source.replace("md: '10px'", "md: '9px'"), 'themeOptions'],
    [source.replace("defaultColorScheme = 'dark'", "defaultColorScheme = 'light'"), 'defaultColorScheme'],
    [source.replace("'--mantine-color-dimmed': '#4c5b6a'", "'--mantine-color-dimmed': '#4c5b6b'"), 'cssVariables'],
    [source.replace("'Segoe UI', Roboto", "'Segoe UI', Inter"), 'fontStack'],
  ];
  for (const [changed, part] of cases) {
    assert.notEqual(changed, source, `${part}: the test's change did not apply`);
    const problems = compareThemes(changed, copy);
    assert.equal(problems.length, 1, `${part}: ${problems.join('; ')}`);
    assert.ok(problems[0].startsWith(`${part}:`), problems[0]);
  }
});

test('a colour tuple the copy lacks or only the copy has is a difference', () => {
  const extra = "const highlight: MantineColorsTuple = ['#000000'];\n";
  assert.match(compareThemes(source + extra, copy).join('\n'), /colours\.highlight: missing in/);
  assert.match(compareThemes(source, copy + extra).join('\n'), /colours\.highlight: only in/);
});

test('layout and case differences are not', () => {
  const reformatted = copy.replace("'#e7faf6'", "'#E7FAF6'").replace("  defaultRadius: 'md',\n", "  defaultRadius:\n    'md',\n");
  assert.deepEqual(compareThemes(source, reformatted), []);
});
