import { fileURLToPath } from 'node:url';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';
import { apiProxy, defaultApiTarget } from './vite.proxy.ts';

const apiTarget = process.env.CVE_API_TARGET ?? defaultApiTarget;

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  server: {
    strictPort: true,
    proxy: { '/api': apiProxy(apiTarget) },
  },
  preview: {
    strictPort: true,
    proxy: { '/api': apiProxy(apiTarget) },
  },
  build: {
    target: 'es2023',
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}', 'eslint-rules/**/*.test.js', 'vite.proxy.test.ts'],
    slowTestThreshold: 500,
    testTimeout: 10000,
    restoreMocks: true,
    unstubGlobals: true,
  },
});
