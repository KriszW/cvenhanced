// Build of the extension pages (side panel, options) and the service worker. The content script
// is built separately as one classic script (vite.content.config.ts): content scripts cannot be
// ES modules, and bundling it whole keeps web_accessible_resources empty. Both builds are run
// by scripts/build.mjs.
import react from '@vitejs/plugin-react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { defineConfig, type Plugin } from 'vite';
import { iconPng } from './build-tools/icons.ts';
import { buildManifest } from './src/manifest.ts';
import { palette } from './src/theme.ts';

const pkg = JSON.parse(readFileSync(resolve(import.meta.dirname, 'package.json'), 'utf8')) as { version: string };

export const FIXTURE_ORIGIN = `http://localhost:${process.env.E2E_FIXTURE_PORT ?? '8484'}`;
/** The second origin the browser tests serve the same pages on (a form inside another site's frame). */
export const FRAME_ORIGIN = `http://localhost:${process.env.E2E_FRAME_PORT ?? '8486'}`;

/** dist/manifest.json and dist/icons/*.png. */
function extensionFiles(testHostPermissions: string[]): Plugin {
  return {
    name: 'cvenhanced-extension-files',
    generateBundle() {
      const manifest = buildManifest({ version: pkg.version, testHostPermissions });
      this.emitFile({ type: 'asset', fileName: 'manifest.json', source: `${JSON.stringify(manifest, null, 2)}\n` });
      for (const size of [16, 32, 48, 128]) {
        this.emitFile({
          type: 'asset',
          fileName: `icons/icon-${String(size)}.png`,
          source: iconPng(size, palette.iconBackground, palette.iconForeground),
        });
      }
    },
  };
}

export function outDirFor(mode: string): string {
  return mode === 'e2e' ? 'dist-e2e' : 'dist';
}

export default defineConfig(({ mode }) => {
  const backend = (process.env.E2E_BACKEND_URL ?? 'http://localhost:8494').replace(/\/+$/, '');
  const testHostPermissions = mode === 'e2e' ? [`${backend}/*`, `${FIXTURE_ORIGIN}/*`, `${FRAME_ORIGIN}/*`] : [];
  return {
    plugins: [react(), extensionFiles(testHostPermissions)],
    build: {
      outDir: outDirFor(mode),
      emptyOutDir: false,
      target: 'chrome116',
      modulePreload: false,
      sourcemap: false,
      chunkSizeWarningLimit: 1500,
      rolldownOptions: {
        input: {
          sidepanel: resolve(import.meta.dirname, 'sidepanel.html'),
          options: resolve(import.meta.dirname, 'options.html'),
          'service-worker': resolve(import.meta.dirname, 'src/background/service-worker.ts'),
        },
        output: {
          entryFileNames: (chunk) => (chunk.name === 'service-worker' ? 'service-worker.js' : 'assets/[name]-[hash].js'),
          chunkFileNames: 'assets/[name]-[hash].js',
          assetFileNames: 'assets/[name]-[hash][extname]',
        },
      },
    },
  };
});
