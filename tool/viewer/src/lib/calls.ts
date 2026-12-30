import type { Model } from './model';
import { shortIds } from './values';
import { threw } from './words';

/** Calls of a function that were given the same and gave the same. `full` has what `text` shortens, `nth` counts from 1 in the order of the trace. */
export interface Called { text: string; full: string; calls: { i: number; nth: number }[] }

/** The recorded calls of the function that a call is of, in the order of the trace. */
export const alike = (M: Model, i: number) => M.order.filter((j) => M.T.nodes[j].fn === M.T.nodes[i].fn);
/** How often a function was called, for a heading. Calls that were only counted are never passed over. */
export function times(M: Model, calls: number[]): string {
  const fn = calls.length ? M.T.nodes[calls[0]].fn : -1, rest = [...(M.T.rest || []), ...M.T.nodes.flatMap((n) => n.rest || [])].reduce((n, r) => n + (r.fn === fn ? r.n : 0), 0);
  return `Called ${calls.length === 1 && !rest ? 'once' : calls.length + rest + ' times'} in this trace${rest ? `, ${rest} only counted` : ''}`;
}

/** The calls of a function for a list. They are compared as recorded, never as shown, and those that differ never read the same if their recorded values can tell them apart. */
export function called(M: Model, calls: number[]): Called[] {
  // What a method was called on isn't shown, so it doesn't count either.
  const recorded = (i: number) => { const n = M.T.nodes[i]; return { in: M.fn(i).recv && n.in.length > 1 ? n.in.slice(1) : n.in, out: n.out, threw: n.threw || '' }; };
  const short = shortIds(calls.flatMap((i) => { const r = recorded(i); return [...r.in, ...r.out, r.threw]; }));
  const same = new Map<string, Called['calls']>();
  calls.forEach((i, j) => { const n = M.T.nodes[i], key = JSON.stringify([recorded(i), n.panic || 0, !!n.dropped]), l = same.get(key); if (l) l.push({ i, nth: j + 1 }); else same.set(key, [{ i, nth: j + 1 }]); });
  const say = (i: number, max: number, f: (s: string) => string) => {
    const n = M.T.nodes[i], end = n.panic ? threw(M, i, max, f) : M.outs(i, max, f); return (M.args(i, max, f) || 'no arguments') + (end ? ' → ' + end : '');
  };
  const plain = (s: string) => s, raw = (i: number) => { const r = recorded(i); const end = M.T.nodes[i].panic ? [M.T.lang.panicked, r.threw] : r.out; return r.in.join(', ') + (end.length ? ' → ' + end.join(', ') : ''); };
  const rows = [...same.values()].map((calls) => ({ text: say(calls[0].i, 50, short), full: say(calls[0].i, Infinity, plain), calls }));
  // What was cut or tidied away can be all that differs: then those rows say more.
  for (const more of [(i: number) => say(i, Infinity, short), raw]) {
    const seen = new Map<string, number>(); rows.forEach((r) => seen.set(r.text, (seen.get(r.text) || 0) + 1));
    rows.forEach((r) => { if (seen.get(r.text)! > 1) r.text = more(r.calls[0].i); });
  }
  return rows;
}
