// Fails when src/shared/api/schema.gen.ts is not what openapi-typescript generates from
// ../api/openapi.yaml now (run `npm run generate:api` and commit the result).
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync } from 'node:fs';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const committed = path.join(root, 'src', 'shared', 'api', 'schema.gen.ts');
const scratchDir = path.join(root, 'node_modules', '.tmp');
const fresh = path.join(scratchDir, 'schema.gen.check.ts');
const cli = path.join(root, 'node_modules', 'openapi-typescript', 'bin', 'cli.js');

mkdirSync(scratchDir, { recursive: true });
execFileSync(process.execPath, [cli, path.join('..', 'api', 'openapi.yaml'), '--output', fresh], {
  cwd: root,
  stdio: ['ignore', 'ignore', 'inherit'],
});
const expected = readFileSync(fresh, 'utf8');
rmSync(fresh);
const actual = readFileSync(committed, 'utf8');

if (expected !== actual) {
  console.error('src/shared/api/schema.gen.ts is stale: run `npm run generate:api` and commit it.');
  process.exit(1);
}
console.log('src/shared/api/schema.gen.ts is up to date.');
