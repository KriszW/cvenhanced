#!/usr/bin/env node
// Checks that the browser extension's theme (extension/src/theme.ts) is still the web app's
// (service/frontend/src/theme.ts, the source): the same colour tuples, fonts, radii and the other
// theme options, the same default colour scheme and the same CSS variables. The extension keeps a
// copy because it is built on its own; this check keeps the copy honest. Run by
// scripts/check-structure.sh (so by the Structure CI job): node scripts/check-theme-sync.mjs
//
// It reads both files as text (no TypeScript compiler, no node_modules), so it needs only node.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const SOURCE = 'service/frontend/src/theme.ts';
export const COPY = 'extension/src/theme.ts';

const squash = (s) => s.replace(/\s+/g, '').replace(/,([}\]])/g, '$1');

/** The text between the bracket at `open` and its partner (strings and comments are skipped). */
function balanced(text, open) {
  const pairs = { '{': '}', '[': ']', '(': ')' };
  const stack = [];
  for (let i = open; i < text.length; i++) {
    const c = text[i];
    if (c === "'" || c === '"' || c === '`') {
      const end = text.indexOf(c, i + 1);
      if (end < 0) return null;
      i = end;
    } else if (c === '/' && text[i + 1] === '/') {
      i = text.indexOf('\n', i);
      if (i < 0) return null;
    } else if (pairs[c]) {
      stack.push(pairs[c]);
    } else if (c === stack.at(-1)) {
      stack.pop();
      if (stack.length === 0) return text.slice(open, i + 1);
    }
  }
  return null;
}

/** The comparable parts of a theme file: name → normalised text (null when missing). */
export function themeParts(text) {
  const parts = {};
  for (const m of text.matchAll(/const\s+(\w+)\s*:\s*MantineColorsTuple\s*=\s*\[/g)) {
    const body = balanced(text, m.index + m[0].length - 1);
    parts[`colours.${m[1]}`] = body && [...body.matchAll(/'([^']*)'|"([^"]*)"/g)].map((s) => (s[1] ?? s[2]).toLowerCase()).join(' ');
  }
  const font = text.match(/const\s+fontStack\s*=\s*\n?\s*("[^"]*"|'[^']*')/);
  parts.fontStack = font ? font[1].slice(1, -1) : null;
  const options = text.match(/createTheme\(\s*\{|MantineThemeOverride\s*=\s*\{/);
  parts.themeOptions = options ? squash(balanced(text, options.index + options[0].length - 1) ?? '') : null;
  const scheme = text.match(/defaultColorScheme\s*=\s*['"](\w+)['"]/);
  parts.defaultColorScheme = scheme ? scheme[1] : null;
  const resolver = text.match(/cssVariablesResolver\s*:\s*CSSVariablesResolver\s*=\s*\(\)\s*=>\s*\(/);
  parts.cssVariables = resolver ? squash(balanced(text, resolver.index + resolver[0].length - 1) ?? '') : null;
  return parts;
}

/** The differences between the source theme and its copy, one line each; empty when in sync. */
export function compareThemes(sourceText, copyText) {
  const source = themeParts(sourceText);
  const copy = themeParts(copyText);
  const problems = [];
  for (const [name, value] of Object.entries(source)) {
    if (value === null || value === '') {
      problems.push(`${name}: not found in ${SOURCE} (the check no longer understands the file; update it)`);
    } else if (!(name in copy) || copy[name] === null) {
      problems.push(`${name}: missing in ${COPY}`);
    } else if (copy[name] !== value) {
      problems.push(`${name}: differs\n    ${SOURCE}: ${value}\n    ${COPY}: ${copy[name]}`);
    }
  }
  for (const name of Object.keys(copy)) {
    if (name.startsWith('colours.') && !(name in source)) problems.push(`${name}: only in ${COPY}`);
  }
  return problems;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const root = join(dirname(fileURLToPath(import.meta.url)), '..');
  const problems = compareThemes(readFileSync(join(root, SOURCE), 'utf8'), readFileSync(join(root, COPY), 'utf8'));
  if (problems.length > 0) {
    console.error(`The extension's theme is out of sync with the web app's (${SOURCE} is the source; copy the change into ${COPY}):`);
    for (const p of problems) console.error(`  ${p}`);
    process.exit(1);
  }
  console.log('Theme in sync (web app and extension)');
}
