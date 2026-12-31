import { at as origin } from './origins';
import type { Model } from './model';
import type { Panel } from './viewer.svelte';

// How the address names what a trace has: by numbers, so that it says nothing about the code.

const known = new WeakMap<Model, { id: string; files: string[] }>();
/** A few letters that change when the calls or the code around them do, so an old address isn't taken for a place in a new trace. */
export function mark(M: Model): { id: string; files: string[] } {
  let k = known.get(M);
  if (!k) {
    const T = M.T, files = Object.keys(T.files).sort(); let h = 0x811c9dc5; const add = (s: string) => { for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193); };
    for (const f of files) add(f + '\n' + M.raw(f).length); for (const f of T.fns) add(f.pkg + '.' + f.name + ':' + f.line); for (const n of T.nodes) add(n.fn + ',' + n.up + ',' + (n.line || 0) + ';'); add(String(T.defs.length));
    known.set(M, (k = { id: (h >>> 0).toString(36), files }));
  }
  return k;
}
const count = (s: string | undefined, end: number) => { const n = /^\d+$/.test(s || '') ? +s! : -1; return n < end ? n : -1; };

/** '' for what has no address, such as a text to copy. */
export function sayPanel(M: Model, p: Panel): string {
  if ('hiding' in p) return 'hiding';
  if ('calls' in p) return 'calls';
  if ('objects' in p) { const o = M.T.objects?.list.find((x) => x.id === p.object); return 'objects' + (o ? `.${o.id}.${o.entries[0].call}.${o.entries.length}` : ''); } // another recording can have the same calls and other numbers
  if ('text' in p) return '';
  if ('value' in p) {
    const n = p.call === undefined ? undefined : M.T.nodes[p.call]; if (!n) return '';
    const at = /^\d+\.(?:([io])(\d+)|v(\d+)\.(\d+))$/.exec(p.at || ''); if (at) return `value.${p.call}.${at[1] ? { i: 'in', o: 'out' }[at[1]] : at[3]}.${at[2] ?? at[4]}`;
    for (const [k, v] of n.vals.entries()) { const j = v.n.findIndex((x, q) => x === p.name && v.v[q] === p.value); if (j >= 0) return `value.${p.call}.${k}.${j}`; }
    const j = n.out.indexOf(p.value); return j < 0 ? '' : `value.${p.call}.out.${j}`;
  }
  if (p.def !== undefined) return 'def.' + p.def;
  return 'file' in p ? `file.${mark(M).files.indexOf(p.file)}.${p.line}` : '';
}
export function readPanel(M: Model, s: string): Panel | null {
  const [kind, a, b, c] = s.split('.'), T = M.T;
  if (kind === 'hiding') return { hiding: true };
  if (kind === 'calls') return { calls: true };
  if (kind === 'objects') { const o = T.objects?.list.find((x) => String(x.id) === a && String(x.entries[0].call) === b && String(x.entries.length) === c); return o ? { objects: true, object: o.id } : { objects: true }; }
  if (kind === 'def') { const k = count(a, T.defs.length); return k < 0 ? null : defPanel(M, k); }
  if (kind === 'file') { const file = mark(M).files[count(a, Infinity)], line = file ? count(b, M.raw(file).length + 1) : -1; return line < 1 ? null : { file, line }; }
  if (kind === 'value') {
    const call = count(a, T.nodes.length), n = T.nodes[call]; if (!n) return null;
    if (b === 'out') { const j = count(c, n.out.length); return j < 0 ? null : { name: RETURNED, value: n.out[j], call, at: origin.gave(call, j) }; }
    if (b === 'in') { const j = count(c, n.in.length); return j < 0 ? null : { name: M.fn(call).params[j], value: n.in[j], call, at: origin.given(call, j) }; }
    const v = n.vals[count(b, n.vals.length)], j = count(c, v?.v.length ?? 0); return j < 0 ? null : { name: v.n[j], value: v.v[j], call, at: origin.set(call, +b, j) };
  }
  return null;
}
export const RETURNED = 'What the call returned';
/** A definition, by its number in the trace. */
export function defPanel(M: Model, k: number): Panel {
  const d = M.T.defs[k]; return d.file ? { file: d.file, line: d.line!, sig: d.sig, def: k } : { name: d.name || d.sig.split(' ').slice(0, 2).join(' '), sig: d.sig, url: d.url || '', def: k };
}
