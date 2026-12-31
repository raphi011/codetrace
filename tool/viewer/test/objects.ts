import { mark, readPanel, sayPanel } from '../src/lib/address';
import { doubt, less, missing, moments, named, objectAt, objectsIn, objectTitle, pair, target, where } from '../src/lib/objects';
import { rowFor } from '../src/lib/rows';
import { viewer } from '../src/lib/viewer.svelte';

/** Prints the histories of all objects as the sidebar has them, and where each entry leads. */
export async function objects(say: (s: string) => void) {
  const M = viewer.M!; mark(M);
  if (!M.T.objects) say('none');
  for (const o of M.T.objects?.list || []) {
    const p = readPanel(M, sayPanel(M, { objects: true, object: o.id })); say(`== ${p && 'objects' in p ? objectTitle(M, p.object) : '?'}`);
    const other = readPanel(M, sayPanel(M, { objects: true, object: o.id }) + '9'); if (!other || !('objects' in other) || other.object) say('an address of another recording leads to this object');
    for (const m of moments(M, o)) {
      const [call, line, q] = target(m.at); await viewer.go(call, line, q);
      // The line has to be there, and in the round in which it ran.
      const row = viewer.rows[rowFor(viewer.rows, call, line, q)], vals = row && 'vals' in row && Array.isArray(row.vals) ? row.vals.map(([k, v]) => `${k} = ${v}`).join(', ') : '';
      say(`${m.head}${m.at.kind === 'changed' ? ` between ${where(M, m.at.from!)} and ${where(M, m.at)}` : ''}${m.as ? ', as ' + m.as : ''} | ${row ? row.t : 'nowhere'} ${vals}`);
      for (const f of m.fields) { const v = pair(f); say(f.kind === 'set' ? `    ${f.field}: set to ${v.now}${f.from ? ', last seen as ' + v.old + ' at ' + where(M, f.from) : ''}` : `    ${f.field}: ${v.old} -> ${v.now}`); }
      for (const n of m.notes) say('    ' + n);
    }
  }
  for (const o of M.T.objects?.list || []) { if (less(o)) say(less(o)); if (doubt(o)) say(`${named(o)}: ${doubt(o)}`); }
  if (M.T.objects) missing(M.T.objects).forEach(say);
  for (const i of M.order) for (const k of [...M.T.nodes[i].in.map((_, j) => `${i}.i${j}`), ...M.T.nodes[i].out.map((_, j) => `${i}.o${j}`)]) { const o = objectAt(M, k); if (o) say(`${k} is ${named(o)}`); }
  for (const i of M.order) { const l = objectsIn(M, i); if (l.length) say(`${M.label(i)} has ${l.map((x) => `${x.as.join('/')}:${named(x.o)}`).join(', ')}`); }
}
