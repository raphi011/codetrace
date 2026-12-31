import { arrange, atlas, type Unit } from '../src/lib/atlas.svelte';
import { nav } from '../src/lib/history.svelte';

/** What the map shows, whether its boxes have room, and where clicks lead. */
export function mapped(say: (s: string) => void) {
  const A = atlas!, first = [...A.parts], W = 176, H = 72; say('');
  const show = (name: string) => say(`${name}: ${A.parts.length} boxes, ${A.lines.length} lines`);
  show('all');
  for (const width of [1016, 358]) {
    const w = width < 520 ? Math.floor((width - 16) / 2) : W, L = arrange(first, A.lines, width, w, H), over = L.boxes.some((a, i) => a.x < 0 || a.x + w > width || a.y + H > L.h || L.boxes.some((b, j) => j > i && Math.abs(a.x - b.x) < w && Math.abs(a.y - b.y) < H));
    say(`at ${width}: ${L.boxes.length === first.length && !over ? 'fits' : 'boxes are over each other'}, ${A.lines.filter((l) => L.at.get(l.from)!.y >= L.at.get(l.to)!.y).length} of ${A.lines.length} go up`);
  }
  for (const u of A.roots.map((id) => A.units.get(id)!)) { A.go(u.id); show(u.name); }
  A.go('');
  const at = () => nav.hash() + (nav.hash() === '#' ? ' ' : ''), named = (s: string): Unit | undefined => [...A.units.values()].find((u) => u.short === s), desk = named('desk'); if (!desk) return;
  A.go(desk.id); say(`desk is ${at()}`); const i = A.D.fns.findIndex((f) => f.own === 'enter'); A.show(i); say(`enter is ${at()}`); const link = at(); A.close(); say(`back: ${at()}`); A.go(''); say(`back: ${at()}`);
  const e = A.callees(i).find((x) => A.D.fns[x.to].own === 'pay')!, p = e.seen[0]; say(`enter calls pay call ${p.call}${e.old ? ' before a change' : ''}: ${A.command(p.recording, p.call)}`);
  say('source of enter: ' + A.source(i)!.map((l) => `${l.line} ${l.toks.map((t) => t.t).join('').trim()}`).join(' | '));
  say(`"pay" finds ${A.find('pay').fns.map((f) => A.D.fns[f].name).join()}`);
  say(`page of enter: ${A.makes(i)}`);
  // An address of another map leads to the whole of this one.
  Object.assign(globalThis, { location: { hash: link.replace(/t=.*/, 't=0'), pathname: '/x.html' }, history: { state: null, replaceState() {} }, addEventListener() {}, requestAnimationFrame() {} }); A.show(i); nav.start(); say(`another map: ${at()}`);
  for (const key of [A.D.fns[i].key, 'gone']) { A.from((k) => (k === 'key' ? key : '')); say(`by its key: ${at()}`); }
}
