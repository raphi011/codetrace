import type { Model } from './model';
import type { Origin } from './types';

// Where a value came from. codetrace works out each step, see ../../../origin.go. The page only follows them.

/** The value of a call that an answer is about, as in Panel.at: 7.i0, 7.o0 or 7.v3.1. */
export const at = { given: (call: number, j: number) => `${call}.i${j}`, gave: (call: number, j: number) => `${call}.o${j}`, set: (call: number, k: number, j: number) => `${call}.v${k}.${j}` };

const real = (x: Origin) => x.k === 'in' || x.k === 'out' || x.k === 'var';

/** The parts of a value that have an answer of their own. */
const known = new WeakMap<Model, Map<string, string[]>>();
export function parts(M: Model, key: string): string[] {
  let k = known.get(M);
  if (!k) { known.set(M, (k = new Map())); for (const x of Object.keys(M.T.origin.of)) { const [, of, path] = /^(\d+\.(?:[io]\d+|v\d+\.\d+))([\s\S]*)$/.exec(x)!; if (path) k.set(of, [...(k.get(of) || []), path]); } }
  return k.get(key) || [];
}

/** One step, and what else went into it besides the one that goes on below. */
export interface Link { i: number; x: Origin; sides: number[]; many: boolean }
/** The steps from a value back to where the way ends or splits in several. A total that each round adds to goes on, with what was added at its side. */
export function chain(M: Model, i: number): { links: Link[]; split: number[] } {
  const all = M.T.origin.steps, links: Link[] = [], seen = new Set<number>();
  for (;;) {
    const x = all[i], from = x.s || []; seen.add(i);
    const next = from.length < 2 ? from[0] : from.find((k) => all[k].k === 'var' && x.k === 'var' && all[k].c === x.c && all[k].n === x.n);
    const sides = from.length < 2 || next === undefined ? [] : from.filter((k) => k !== next);
    links.push({ i, x, sides, many: from.length > 1 });
    if (next === undefined || seen.has(next)) return { links, split: next === undefined ? from : [] };
    i = next;
  }
}

/** What a step is, in the words of a reader. */
export function role(M: Model, x: Origin): string {
  switch (x.k) {
    case 'in': return `given to ${M.label(x.c)}`;
    case 'out': return `returned by ${M.label(x.c)}`;
    case 'var': return `set in ${M.label(x.c)}`;
    case 'source': return 'written in the source';
    case 'zero': return 'empty';
    case 'made': return 'made here';
    case 'outside': return 'from outside';
    default: return 'unknown';
  }
}
export const file = (M: Model, x: Origin) => (x.c < 0 ? x.file || '' : M.fn(x.c).file);
/** The expression, unless it only repeats the name of the next step. */
export const how = (M: Model, x: Origin) => { const next = x.s?.length === 1 ? M.T.origin.steps[x.s[0]] : undefined; return x.h && !(next && (next.n === x.h || (!real(next) && next.v === x.h))) ? x.h : ''; };
export { real };
