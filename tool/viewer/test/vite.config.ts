import { svelte } from '@sveltejs/vite-plugin-svelte';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

// Builds the viewer's logic without its components, as it runs in the browser, for node. See page in ../../view_test.go.
export default defineConfig({
  root: fileURLToPath(new URL('..', import.meta.url)),
  plugins: [svelte()], logLevel: 'warn',
  build: { target: 'es2023', minify: false, emptyOutDir: true, lib: { entry: 'test/page.ts', formats: ['es'], fileName: () => 'page.mjs' } },
});
