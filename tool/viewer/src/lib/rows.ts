import type { Model } from './model';
import type { Tok } from './tokens';
import type { Note } from './types';
import { cut, dull, tidy } from './values';

/** What decides which rows the Read view has. */
export interface Reading {
  M: Model | null; isOpen(i: number): boolean; hidden(i: number): boolean;
  iter: Record<string, number>; all: Record<string, boolean>; unf: Record<string, boolean>; notes: boolean; skip: boolean; setup: boolean;
}
export type Act = { do: 'unfold'; key: string; on: boolean } | { do: 'all'; key: string; on: boolean } | { do: 'skip' } | { do: 'setup' };
/** Turns a loop to another round. */
export interface Turn { key: string; to: number }
export interface Fold { text: string; close: string; act: Act }
/** `path` holds the calls around a row, outermost first, `i` the innermost (-1 for none). `at` is what a jump looks for: call:line, call:head or call:ret. */
interface Base { key: string; at: string; path: number[]; i: number }
export type Row = Base & (
  | { t: 'intro' }
  | { t: 'gap' }
  | { t: 'head'; open: boolean; note: string }
  | { t: 'code'; L: number; indent: number; blank: boolean; dim: boolean; after: boolean; toks: Tok[] | null; vals: [string, string][]; fold: Fold | null; hid: { name: string; calls: number[] }[] }
  | { t: 'note'; note: Note }
  | { t: 'round'; n: number; of: number; vals: string; prev: Turn | null; next: Turn | null }
  | { t: 'more'; text: string; act: Act }
  | { t: 'ret' }
);
export type RowOf<K extends Row['t']> = Extract<Row, { t: K }>;
type Code = RowOf<'code'>;

/** The main call as one text: each call's code sits where it was called, with only what ran. */
export function build(s: Reading): Row[] {
  const M = s.M!, T = M.T, rows: Row[] = [], told = new Set<number>(), shown = new Set<Note>(), used = new Map<string, number>();
  const push = <K extends Row['t']>(path: number[], t: K, o: Omit<RowOf<K>, 't' | 'key' | 'at' | 'path' | 'i'> & { at?: string }): RowOf<K> => {
    const i = path[path.length - 1] ?? -1, id = o.at || i + ':' + t, n = (used.get(id) || 0) + 1; used.set(id, n);
    const row = { at: '', ...o, t, key: n > 1 ? id + '#' + n : id, path, i } as unknown as RowOf<K>; rows.push(row); return row;
  };
  const frame = (i: number, outer: number[]) => {
    const n = T.nodes[i], f = M.fn(i), rs = [...outer, i], open = s.isOpen(i);
    push(rs, 'head', { at: i + ':head', open, note: s.notes && open && !told.has(n.fn) ? M.notes.functions[M.full(i)] || '' : '' });
    if (open && s.notes) told.add(n.fn);
    if (!open) return;
    const tell = (L: number, round?: number) => {
      if (!s.notes) return;
      for (const x of M.byCall[i]) {
        if ((x.line || 0) !== L || shown.has(x)) continue;
        const pin = (x.evidence || []).find((e) => e.call === i && e.line === L && e.round); if (pin && round && pin.round !== round) continue;
        shown.add(x); push(rs, 'note', { note: x });
      }
    };
    tell(0);
    const raw = M.raw(f.file), base = M.tabs(f.file, f.line) + 1, kids = M.kids[i], done = new Set<number>();
    const status = (L: number, lo: number, hi: number) => M.status(i, L, lo, hi);
    const vals = (L: number, lo: number, hi: number) => {
      const o: Record<string, string> = {}; for (const v of n.vals) if (v.line === L && v.q >= lo && v.q < hi) v.n.forEach((k, j) => { o[k] = v.v[j]; });
      return Object.entries(o);
    };
    const telling = (vs: [string, string][]) => vs.filter((x) => !dull(tidy(x[1])));
    const line = (L: number, o: Partial<Code> = {}): Code => push(rs, 'code', { at: i + ':' + L, L, indent: Math.max(0, M.tabs(f.file, L) - base), blank: false, dim: false, after: false, toks: null, vals: [], fold: null, hid: [], ...o });
    const calls = (L: number, lo: number, hi: number) => {
      const all = kids.filter((k) => T.nodes[k].line === L && T.nodes[k].at >= lo && T.nodes[k].at < hi), at = all.filter((k) => !s.hidden(k)), host = rows[rows.length - 1]; all.forEach((k) => done.add(k));
      if (host.t === 'code' && at.length < all.length) {
        const by: Record<string, number[]> = {}; all.filter((k) => s.hidden(k)).forEach((k) => (by[M.label(k)] ||= []).push(k));
        host.hid = Object.entries(by).map(([name, calls]) => ({ name: name.replace(/^\w+\.(?=\w+\.)/, ''), calls }));
      }
      const key = i + ':' + L, long = at.length > 5, many = long && !s.all[key];
      (many ? at.slice(0, 1) : at).forEach((k) => frame(k, rs));
      if (long) push(rs, 'more', { text: many ? `Show ${at.length - 1} more calls from this line` : `Hide ${at.length - 1} of these calls`, act: { do: 'all', key, on: many } });
    };
    const body = (a: number, b: number, lo: number, hi: number, round?: number) => {
      for (let L = a; L <= b; L++) {
        if (!raw[L - 1].trim()) { if (L > a && L < b && raw[L - 2].trim()) push(rs, 'gap', {}); continue; }
        const st = status(L, lo, hi);
        if (st !== 'yes') {
          let e = L; while (e < b && (!raw[e].trim() ? status(Math.min(e + 2, b), lo, hi) : status(e + 1, lo, hi)) === st) e++;
          const key = i + ':' + L, count = raw.slice(L - 1, e).filter((x) => x.trim()).length, lines = `${count} ${count === 1 ? 'line' : 'lines'}`, prev = rows[rows.length - 1];
          const host = prev.t === 'code' && !prev.after && !prev.fold && /[{:]\s*(\/\/.*)?$/.test(raw[L - 2]) ? prev : null, all = s.skip && st === 'no';
          // The button that showed them hides them again.
          if (s.unf[key] && !all) (host || line(L, { blank: true, at: i + ':' + L + ':fold' })).fold = { text: 'Hide ' + lines, close: '', act: { do: 'unfold', key, on: false } };
          if (all || s.unf[key]) { for (let j = L; j <= e; j++) if (raw[j - 1].trim()) line(j, { dim: true }); L = e; continue; }
          const fold: Fold = { text: `${lines} ${st === 'no' ? "didn't run" : 'shown where this function runs'}`, close: '', act: { do: 'unfold', key, on: true } };
          (host || line(L, { blank: true })).fold = fold;
          if (host && e < b && /^\s*[})]+[(),]*$/.test(raw[e])) { fold.close = raw[e].trim(); e++; calls(e, lo, hi); }
          L = e; continue;
        }
        const lp = M.loop(n.fn, L);
        if (lp) {
          const hits = n.segs.filter((x) => x[0] === lp.seg && x[1] >= lo && x[1] < hi).map((x) => x[1]);
          for (let j = L; j <= lp.body; j++) line(j);
          calls(L, lo, hi);
          if (hits.length) {
            const key = i + ':' + L + ':' + lo, roll = hits.length > 3, cur = Math.min(s.iter[key] || 0, hits.length - 1);
            hits.forEach((h, x) => {
              const end = hits[x + 1] ?? hi;
              if (roll && x !== cur) { kids.forEach((k) => { if (T.nodes[k].at >= h && T.nodes[k].at < end) done.add(k); }); return; }
              const now = vals(L, h, end).map(([k, v]) => k + ' = ' + cut(tidy(v), 120)).join(', ');
              // The only round needs no heading unless it has values.
              if (now || hits.length > 1) push(rs, 'round', { n: x + 1, of: hits.length, vals: now, prev: roll && cur > 0 ? { key, to: cur - 1 } : null, next: roll && cur < hits.length - 1 ? { key, to: cur + 1 } : null });
              body(lp.body + 1, lp.end - 1, h, end, x + 1);
            });
            line(lp.end);
          } else { const p = rows[rows.length - 1]; if (p.t === 'code') p.fold = { text: 'never ran', close: '}', act: { do: 'skip' } }; }
          tell(L); L = lp.end; continue;
        }
        const vs = telling(vals(L, lo, hi)), row = line(L), size = rows.length;
        calls(L, lo, hi);
        if (rows.length === size) row.vals = vs;
        else if (vs.length) line(L, { vals: vs, after: true, toks: [{ t: 'after the call', c: 't-com' }] }).at = '';
        tell(L, round);
      }
    };
    // The heading stands for the signature, and the panel shows what the call was given and returned.
    const start = M.segs(f.file).map((x) => T.segs[x]).filter((g) => g.fn === n.fn).map((g) => g.a).sort((a, b) => a[0] - b[0] || a[1] - b[1])[0] || [f.line, 1], span: [number, number] = [n.from, n.to + 1], shut = /^\s*\}[\s),;]*$/.test(raw[f.end - 1]);
    if (start[0] === f.end) { // all on one line: only what is between the braces
      let skip = start[1] - 1, left = raw[f.end - 1].slice(skip).replace(/\s*\}[^}]*$/, '').length; const only: Tok[] = [];
      for (const k of M.code(f.file)[f.end - 1]) { const from = Math.min(skip, k.t.length); skip -= from; const t = k.t.slice(from, from + left); left -= t.length; if (t) only.push({ ...k, t }); }
      line(f.end, { toks: only }); calls(f.end, ...span); tell(f.end);
    } else {
      for (let L = f.line; L <= start[0]; L++) { calls(L, ...span); tell(L); }
      body(start[0] + 1, shut ? f.end - 1 : f.end, ...span);
      if (shut) { calls(f.end, ...span); tell(f.end); }
    }
    kids.filter((k) => !done.has(k) && !s.hidden(k)).forEach((k) => frame(k, rs));
    push(rs, 'ret', { at: i + ':ret' });
  };
  if (s.notes && (M.notes.summary || M.notes.list.some((n) => n.kind === 'risk'))) push([], 'intro', {});
  const pre = M.roots.filter((x) => M.setup[x]);
  if (pre.length) push([], 'more', { text: `${s.setup ? 'Hide' : 'Show'} ${pre.length} setup ${pre.length === 1 ? 'call' : 'calls'} outside the request`, act: { do: 'setup' } });
  if (s.setup) pre.forEach((x) => frame(x, []));
  frame(M.main, []);
  return rows;
}
