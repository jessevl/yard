/**
 * @file vite.config.ts
 * @description Vite build and dev-server config: React, TanStack Router file routes, Tailwind, the @ and @frameer aliases, Frameer's lazyLucideCatalogue plugin (it keeps the Lucide catalogue out of the entry chunk), and the /api proxy to the backend.
 *
 * Ports come from YARD_BACKEND_PORT / YARD_FRONTEND_PORT (7080 / 3000).
 */
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { tanstackRouter } from '@tanstack/router-plugin/vite';
import tailwindcss from '@tailwindcss/vite';
import path from 'path';
import { lazyLucideCatalogue } from './frameer/src/build';

const backend = `http://localhost:${process.env.YARD_BACKEND_PORT ?? '7080'}`;

export default defineConfig({
  plugins: [lazyLucideCatalogue(), tanstackRouter({ target: 'react', autoCodeSplitting: true }), react(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
      '@frameer': path.resolve(import.meta.dirname, './frameer/src'),
    },
  },
  server: {
    port: Number(process.env.YARD_FRONTEND_PORT ?? '3000'),
    strictPort: true,
    proxy: { '/api': { target: backend, changeOrigin: false } },
  },
  build: { outDir: 'dist', sourcemap: false },
});
