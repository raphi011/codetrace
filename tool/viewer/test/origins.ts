import { chain, how, parts, role } from '../src/lib/origins';
import { rowFor } from '../src/lib/rows';
import { cut, tidy } from '../src/lib/values';
import { viewer } from '../src/lib/viewer.svelte';

/** Prints where each value of the calls came from, as the panel shows it, and where the links lead. */
export async function origins(say: (s: string) => void) {
  const M = viewer.M!, O = M.T.origin; if (O.why) return say(O.why);
  const tell = (root: number, pad: string) => {
    const w = chain(M, root);
    for (const l of w.links) {
      const x = l.x, by = how(M, x);
      say(`${pad}${x.n}${x.v ? ' = ' + cut(tidy(x.v), 60) : ''} (${role(M, x)}${x.l ? ', line ' + x.l : ''}${x.r ? ', round ' + x.r : ''})${by ? ' by ' + by : ''}${x.w ? ': ' + x.w : ''}`);
      for (const k of x.m || []) say(`${pad}  same value, not proven: ${O.steps[k].n}`);
      for (const k of l.sides) tell(k, pad + '  + ');
    }
    for (const k of w.split) tell(k, pad + '  * ');
  };
  for (const [key, root] of Object.entries(O.of)) if (/^\d+\.o\d+$/.test(key)) { say(`== ${M.label(parseInt(key))} ${key}, parts ${parts(M, key).join(' ')}`); tell(root, ''); }
  for (const x of O.steps) if (x.r && x.q) { await viewer.go(x.c, x.l, x.q); const k = rowFor(viewer.rows, x.c, x.l, x.q), at = viewer.rows.slice(0, k + 1).findLast((r) => r.t === 'round' && r.i === x.c); if (viewer.place !== `${x.l}.${x.q}`) say(`the address of round ${x.r} is ${viewer.place}`); say(`round ${x.r} of ${M.label(x.c)}:${x.l} goes to ${at?.t === 'round' ? at.n : 0}`); }
}
