import { about, STATES, tally, unseen, type Walk } from '../src/lib/changes.svelte';
import { viewer } from '../src/lib/viewer.svelte';

/** Walks through the changes of a branch as a reader would, and prints what the page says on the way. */
export async function changed(w: Walk, say: (s: string) => void) {
  const at = () => (w.closed ? 'all changes' : `test ${w.test + 1} ${w.when ? 'after' : 'before'}, #${viewer.act} ${viewer.M!.label(viewer.act)}${w.lost ? ', no match' : ''}${w.from()}`), C = w.C;
  say(`${at()}, ${C.here ? 'made here' : 'not made here'}`);
  for (const s of C.warn || []) say('! ' + s);
  say(tally(C).map(([s, n]) => `${STATES[s]}: ${n}`).join(', '));
  for (const f of C.fns!) {
    say(`# ${f.name}: ${f.says}${f.note ? ' ' + f.note.text : ''}`);
    for (const l of f.lines || []) if (l.op) { const t = w.toks(f.file, l); say(`  ${l.op}${l.n} ${l.ran || ''}${t.length > 1 ? ' in colours' : ''}${t.map((x) => x.t).join('') === l.t ? '' : ' WRONG'}`); }
    for (const d of f.diffs || []) {
      say(`  ${about(d)}: ${d.a} -> ${d.b}${(d.so || []).map((x) => `, so ${x.what}: ${x.a} -> ${x.b}`).join('')}`);
      for (const when of [0, 1] as const) if (d.call[when] >= 0) { await w.open(d.test, when, d.call[when]); say('    ' + at()); await w.swap(when ? 0 : 1); say('    other side ' + at()); }
      viewer.key({ key: 'Escape', target: null, preventDefault() {} } as unknown as KeyboardEvent); say('    escape ' + at());
    }
  }
  for (const x of unseen(C)) say(`${x.head}: ${x.fns.map((f) => f.f.name + ' ' + f.lines.map((l) => l.op + l.n).join(' ')).join(', ')}`);
  await w.open(99, 1); say('nothing there: ' + at());
}
