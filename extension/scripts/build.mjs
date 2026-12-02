// Builds the extension into dist/ (or dist-e2e/ with --e2e): pages and service worker, then the
// content script and the autofill script. --watch keeps the builds running (npm run dev).
import { readFile, rm, stat } from 'node:fs/promises';
import { build } from 'vite';

const watch = process.argv.includes('--watch');
const e2e = process.argv.includes('--e2e');
const mode = e2e ? 'e2e' : 'production';
const outDir = e2e ? 'dist-e2e' : 'dist';
/**
 * Size budgets: the content script runs on every page, so it stays small; the autofill script is
 * injected only when the owner clicks "Fill application".
 */
const SCRIPTS = [
  { file: 'content.js', budget: 80 * 1024 },
  { file: 'autofill.js', budget: 140 * 1024 },
];

await rm(outDir, { recursive: true, force: true });
const watchOption = watch ? { watch: {} } : {};
await build({ configFile: 'vite.config.ts', mode, logLevel: 'warn', build: watchOption });
await build({ configFile: 'vite.content.config.ts', mode, logLevel: 'warn', build: watchOption });
await build({ configFile: 'vite.autofill.config.ts', mode, logLevel: 'warn', build: watchOption });

if (!watch) {
  const sizes = [];
  for (const { file, budget } of SCRIPTS) {
    const { size } = await stat(`${outDir}/${file}`);
    sizes.push(`${file} ${(size / 1024).toFixed(1)} KiB of ${String(budget / 1024)} KiB`);
    if (size > budget) {
      console.error(`${file} is over its size budget.`);
      process.exit(1);
    }
    // Scripts in web pages must never reach extension storage (the token) or the network (D-26).
    const source = await readFile(`${outDir}/${file}`, 'utf8');
    const forbidden = ['chrome.storage', 'storage.local', 'storage.session', 'fetch(', 'XMLHttpRequest', 'WebSocket'].filter((s) => source.includes(s));
    if (forbidden.length > 0) {
      console.error(`${file} uses ${forbidden.join(', ')}: scripts in web pages must not.`);
      process.exit(1);
    }
  }
  console.log(`Built ${outDir}/ (${sizes.join(', ')})`);
}
