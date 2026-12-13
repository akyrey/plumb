import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// In development, run `plumb serve --port 7878` with PLUMB_DEV_TOKEN set to
// the same value as VITE_PLUMB_TOKEN, then `npm run dev` (see Makefile).
export default defineConfig({
  plugins: [svelte()],
  build: { outDir: 'build', emptyOutDir: true, chunkSizeWarningLimit: 800 },
  server: {
    port: 5173,
    proxy: { '/api': { target: 'http://localhost:7878', changeOrigin: true } },
  },
  test: { include: ['src/**/*.test.ts'], environment: 'node' },
});
