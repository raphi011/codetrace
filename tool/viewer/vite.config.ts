import { readFileSync } from 'node:fs';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';
import { viteSingleFile } from 'vite-plugin-singlefile';

// `TRACE=/path/to/trace.json pnpm dev` serves the page with that trace. In a build the
// placeholders stay, and `codetrace view` fills them in.
const lt = '\\' + 'u003c'; // so the trace can't end its script tag
const sample = {
  name: 'trace',
  apply: 'serve' as const,
  transformIndexHtml(html: string) {
    const file = process.env.TRACE;
    if (!file) return html.replace('%TRACE%', () => 'null');
    const text = readFileSync(file, 'utf8');
    return html.replace('%TITLE%', () => JSON.parse(text).title).replace('%TRACE%', () => text.replaceAll('<', lt)).replace(/<meta http-equiv="Content-Security-Policy"[^>]*>/, '');
  },
};

export default defineConfig({
  plugins: [sample, tailwindcss(), svelte(), viteSingleFile()],
  build: { target: 'es2023', chunkSizeWarningLimit: 2000 },
});
