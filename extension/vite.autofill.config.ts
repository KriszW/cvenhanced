// The autofill script: one self-contained classic script (IIFE), injected by the service worker
// into the frames of a tab when the owner clicks "Fill application" (never declared on pages).
import { resolve } from 'node:path';
import { defineConfig } from 'vite';

export default defineConfig(({ mode }) => ({
  publicDir: false,
  build: {
    outDir: mode === 'e2e' ? 'dist-e2e' : 'dist',
    emptyOutDir: false,
    target: 'chrome116',
    sourcemap: false,
    lib: {
      entry: resolve(import.meta.dirname, 'src/autofill/index.ts'),
      formats: ['iife'],
      name: 'cvenhancedAutofill',
      fileName: () => 'autofill.js',
    },
  },
}));
