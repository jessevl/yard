/**
 * @file vitest.config.ts
 * @description Vitest config: jsdom, globals, the same aliases as Vite.
 */
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import path from 'path';

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    setupFiles: ['./vitest.setup.ts'],
    include: ['src/**/*.{test,spec}.{ts,tsx}'],
    exclude: ['node_modules', 'dist', 'frameer'],
    globals: true,
    pool: 'forks',
  },
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
      '@frameer': path.resolve(import.meta.dirname, './frameer/src'),
    },
  },
});
