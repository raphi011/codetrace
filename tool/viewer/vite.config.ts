import { createHash } from 'node:crypto';
import { existsSync, readdirSync, readFileSync, realpathSync } from 'node:fs';
import { dirname } from 'node:path';
import { gzipSync } from 'node:zlib';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig, type Plugin } from 'vite';
import { viteSingleFile } from 'vite-plugin-singlefile';

// `TRACE=/path/to/trace.html pnpm dev` serves the page of codetrace view with this source. In a build the
// placeholders stay, and `codetrace view` fills them in.
const sample = {
  name: 'trace',
  apply: 'serve' as const,
  transformIndexHtml(html: string) {
    const file = process.env.TRACE;
    if (!file) return html.replace('%TRACE%', () => 'null');
    const text = readFileSync(file, 'utf8');
    const of = (start: string) => text.split(start)[1].split('<')[0];
    return html.replace('%TITLE%', () => of('<title>')).replace('%TRACE%', () => of('id="trace">')).replace('%EDITORS%', () => of('id="editors">')).replace(/<meta http-equiv="Content-Security-Policy"[^>]*>/, '');
  },
};

// Says in the page what it was built from. TestDist in ../view_test.go compares it with what is there.
const source = {
  name: 'source',
  apply: 'build' as const,
  transformIndexHtml(html: string) {
    const h = createHash('sha256'), src = readdirSync('src', { recursive: true, withFileTypes: true }).filter((f) => f.isFile()).map((f) => `${f.parentPath}/${f.name}`.replaceAll('\\', '/'));
    for (const f of ['index.html', 'package.json', 'pnpm-lock.yaml', 'svelte.config.js', 'vite.config.ts', ...src].sort()) h.update(f + '\n').update(readFileSync(f));
    return html.replace('<title>', () => `<meta name="source" content="${h.digest('hex')}">\n<title>`);
  },
};

// Writes the licences of all that is in the page beside it, and packed into it, as a page is passed on alone. What is in there is asked of the bundler, so
// a new dependency is noticed, and one without a licence ends the build. The page names the file's hash
// for TestNotices.
const notices: Plugin = {
  name: 'notices',
  apply: 'build',
  enforce: 'post',
  generateBundle(_, bundle) {
    const found = new Map<string, string>(), take = (dir: string) => {
      while (!existsSync(dir + '/package.json') || !JSON.parse(readFileSync(dir + '/package.json', 'utf8')).name) { if (dirname(dir) === dir) this.error('No package around ' + dir); dir = dirname(dir); }
      const p = JSON.parse(readFileSync(dir + '/package.json', 'utf8')), file = readdirSync(dir).find((f) => /^licen[cs]e(\.(md|txt))?$/i.test(f));
      if (!file) this.error(`${p.name} is in the page and has no licence file`);
      const text = readFileSync(`${dir}/${file}`, 'utf8').split(/^#+ Licenses of bundled dependencies/m)[0]; // Vite's own bundle isn't in the page
      found.set(p.name, `${p.name} ${p.version}${p.license ? ` (${p.license})` : ''}\n\n${text.replaceAll('\r', '').trim()}\n`);
    };
    for (const c of Object.values(bundle)) if (c.type === 'chunk') for (const [id, m] of Object.entries(c.modules)) {
      if (!m.renderedLength) continue;
      const own = /^\0(vite|rolldown)\//.exec(id); // what a tool adds itself
      if (own) take(realpathSync('node_modules/vite') + (own[1] === 'vite' ? '' : '/../rolldown'));
      else if (id.includes('/node_modules/')) take(dirname(id.split('?')[0].replace('\0', '')));
      else if (!id.startsWith(process.cwd().replaceAll('\\', '/') + '/')) this.error('Whose is ' + JSON.stringify(id) + '?');
    }
    for (const f of readdirSync('src').filter((f) => f.endsWith('.css'))) {
      const css = readFileSync('src/' + f, 'utf8');
      for (const m of css.matchAll(/@import '([^.'][^']*)'/g)) take('node_modules/' + m[1]);
      for (const m of css.matchAll(/@font-face\{font-family:'([^']+)'/g)) if (!m[1].startsWith('IBM Plex ')) this.error('src/fonts-license.txt says nothing of ' + m[1]);
    }
    found.set('IBM Plex', 'IBM Plex Mono and IBM Plex Sans (OFL-1.1)\n\n' + readFileSync('src/fonts-license.txt', 'utf8'));
    const all = 'The page, index.html, contains these works of others. pnpm build writes this file.\n\n' + [...found].sort(([a], [b]) => (a < b ? -1 : 1)).map(([, t]) => '='.repeat(80) + '\n' + t).join('\n');
    this.emitFile({ type: 'asset', fileName: 'THIRD-PARTY-NOTICES.txt', source: all });
    const page = bundle['index.html']; if (page?.type !== 'asset') this.error('There is no page');
    page.source = String(page.source).replace('<title>', () => `<meta name="notices" content="${createHash('sha256').update(all).digest('hex')}">\n<title>`).replace('id="notices">', () => 'id="notices">' + gzipSync(all, { level: 9 }).toString('base64'));
  },
};

export default defineConfig({
  plugins: [sample, source, tailwindcss(), svelte(), notices, viteSingleFile()],
  build: { target: 'es2023', chunkSizeWarningLimit: 2000 },
});
