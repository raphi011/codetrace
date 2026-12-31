import { facts, path, reach } from '../src/lib/path.svelte';

/** What the first page of a path says, and how the reader gets on. */
export function walk(say: (s: string) => void) {
  const at = () => `read ${path.read} of ${path.open.length}, next ${path.next < 0 ? 'none' : path.stops[path.next].title}`;
  for (const s of path.stops) say(`${s.title} [${s.state}]${s.href ? ' -> ' + s.href + ', ' + facts(s) : ''}`);
  for (const p of path.data!.parts ?? []) say(`${p.pkg}: ${reach(p)}`);
  say(at()); const [a, b] = path.open; path.mark(a, true); say(at()); path.mark(b, true); say(at()); path.mark(a, false); say(at()); path.mark(a, true); say(at());
}
