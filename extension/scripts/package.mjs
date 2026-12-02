// Zips dist/ into dist/cvenhanced-extension-<version>.zip (for "Load unpacked" elsewhere, or a
// later store upload). Run after `npm run build`.
import { readdir, readFile, stat, writeFile } from 'node:fs/promises';
import { join, relative, sep } from 'node:path';
import { zipSync } from 'fflate';

const parsed = /** @type {unknown} */ (JSON.parse(await readFile('package.json', 'utf8')));
const version =
  typeof parsed === 'object' && parsed !== null && 'version' in parsed && typeof parsed.version === 'string' ? parsed.version : '0.0.0';
const root = 'dist';
const target = join(root, `cvenhanced-extension-${version}.zip`);

try {
  await stat(join(root, 'manifest.json'));
} catch {
  console.error('dist/manifest.json is missing: run `npm run build` first.');
  process.exit(1);
}

/**
 * @param {string} dir
 * @param {Record<string, Uint8Array>} files
 * @returns {Promise<Record<string, Uint8Array>>}
 */
async function collect(dir, files) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) await collect(path, files);
    else if (!entry.name.endsWith('.zip')) files[relative(root, path).split(sep).join('/')] = new Uint8Array(await readFile(path));
  }
  return files;
}

const files = await collect(root, {});
// A fixed time stamp keeps the archive reproducible.
const zip = zipSync(files, { level: 9, mtime: new Date('2026-01-01T00:00:00Z') });
await writeFile(target, zip);
console.log(`Wrote ${target} (${String(Object.keys(files).length)} files, ${(zip.length / 1024).toFixed(1)} KiB)`);
