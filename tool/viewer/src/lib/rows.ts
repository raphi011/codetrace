import { at as origin } from './origins';
import type { Model } from './model';
import { chars, type Tok } from './tokens';
import type { Note, Rest } from './types';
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
  | { t: 'code'; L: number; /** The round that it's in. */ lo: number; hi: number; indent: number; blank: boolean; dim: boolean; after: boolean; toks: Tok[] | null; vals: [name: string, value: string, at?: string][]; fold: Fold | null; hid: { name: string; calls: number[] }[] }
  | { t: 'note'; note: Note }
  | { t: 'round'; L: number; lo: number; hi: number; n: number; of: number; vals: string; prev: Turn | null; next: Turn | null }
  | { t: 'more'; text: string; act: Act }
  | { t: 'rest'; texts: string[] }
  | { t: 'ret' }
);
export type RowOf<K extends Row['t']> = Extract<Row, { t: K }>;
type Code = RowOf<'code'>;

/**
 * Where a jump leads: the row of a line of call i, or the heading of the call. A line in a loop can be there once for each round, and
 * event q says which one is meant. The values in the head of a loop are on the heading of their round.
 */
export function rowFor(rows: Row[], i: number, line?: number | 'ret', q?: number): number {
  const at = i + ':' + (line || 'head'), then = (r: { lo: number; hi: number }) => q !== undefined && r.lo <= q && q < r.hi;
  const ways: ((r: Row) => boolean)[] = q === undefined || typeof line !== 'number' ? [] : [
    (r) => r.t === 'round' && r.i === i && r.L === line && then(r),
    (r) => r.t === 'code' && r.at === at && then(r),
    (r) => r.t === 'round' && r.i === i && then(r), // the line is folded
  ];
  for (const w of ways) { const k = rows.findLastIndex(w); if (k >= 0) return k; } // the last is the innermost
  const k = rows.findIndex((r) => r.at === at); return k >= 0 ? k : rows.findIndex((r) => r.at === i + ':head');
}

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
    let within: [number, number] = [n.from, n.to + 1];
    const raw = M.raw(f.file), base = M.indent(f.file, f.line) + 1, kids = M.kids[i], done = new Set<number>(), rest = n.rest || [], counted = new Set<Rest>();
    const status = (L: number, lo: number, hi: number) => M.status(i, L, lo, hi);
    const vals = (L: number, lo: number, hi: number, last = L, when?: number[]) => {
      const o: Record<string, [string, string, number]> = {}; n.vals.forEach((v, x) => { if (v.line >= L && v.line <= last && v.q >= lo && v.q < hi) v.n.forEach((k, j) => { o[k] = [v.v[j], origin.set(i, x, j), v.q]; }); });
      return Object.entries(o).map(([k, [v, at, q]]): [string, string, string] => { when?.push(q); return [k, v, at]; });
    };
    const telling = (vs: [string, string, string][]) => vs.filter((x) => !dull(tidy(x[1])));
    const line = (L: number, o: Partial<Code> = {}): Code => push(rs, 'code', { at: i + ':' + L, L, lo: within[0], hi: within[1], indent: Math.max(0, M.indent(f.file, L) - base), blank: false, dim: false, after: false, toks: null, vals: [], fold: null, hid: [], ...o });
    // Between the calls stands what the line had assigned by then, up to till. What was before the first one stands on the line, which is host.
    const calls = (L: number, lo: number, hi: number, till = lo, on: Row = rows[rows.length - 1]) => {
      const when: number[] = []; let left = vals(L, lo, till, L, when).map((v, k) => ({ v, q: when[k] })), shown = false;
      const until = (q: number) => {
        const vs = telling(left.filter((x) => x.q < q).map((x) => x.v)); left = left.filter((x) => x.q >= q);
        if (!vs.length) return;
        if (!shown && on.t === 'code') on.vals = vs;
        else line(L, { vals: vs, after: true, toks: [{ t: 'after the call', c: 't-com' }] }).at = '';
      };
      const all = kids.filter((k) => T.nodes[k].line === L && T.nodes[k].at >= lo && T.nodes[k].at < hi), at = all.filter((k) => !s.hidden(k)), host = rows[rows.length - 1]; all.forEach((k) => done.add(k));
      if (host.t === 'code' && at.length < all.length) {
        const by: Record<string, number[]> = {}; all.filter((k) => s.hidden(k)).forEach((k) => (by[M.label(k)] ||= []).push(k));
        host.hid = Object.entries(by).map(([name, calls]) => ({ name: name.replace(/^\w+\.(?=\w+\.)/, ''), calls }));
      }
      const key = i + ':' + L, long = at.length > 5, many = long && !s.all[key];
      (many ? at.slice(0, 1) : at).forEach((k) => { until(T.nodes[k].at); shown = true; frame(k, rs); });
      if (many) until(T.nodes[at[1]].at);
      if (long) push(rs, 'more', { text: many ? `Show ${at.length - 1} more calls from this line` : `Hide ${at.length - 1} of these calls`, act: { do: 'all', key, on: many } });
      const few = rest.filter((r) => r.by < 0 && r.line === L && r.q >= lo && r.q < hi && !counted.has(r)); few.forEach((r) => counted.add(r));
      if (few.length) { until(few[0].q); shown = true; push(rs, 'rest', { texts: M.rest(few) }); }
      until(Infinity);
    };
    const body = (a: number, b: number, lo: number, hi: number, round?: number) => {
      const was = within; within = [lo, hi];
      for (let L = a; L <= b; L++) {
        if (!raw[L - 1].trim()) { if (L > a && L < b && raw[L - 2].trim()) push(rs, 'gap', {}); continue; }
        const st = status(L, lo, hi);
        if (st !== 'yes') {
          let e = L; while (e < b && (!raw[e].trim() ? status(Math.min(e + 2, b), lo, hi) : status(e + 1, lo, hi)) === st) e++;
          const key = i + ':' + L, count = raw.slice(L - 1, e).filter((x) => x.trim()).length, lines = `${count} ${count === 1 ? 'line' : 'lines'}`, prev = rows[rows.length - 1];
          const host = prev.t === 'code' && !prev.after && !prev.fold && /([{:]|->|=>)\s*(\/\/.*)?$/.test(raw[L - 2]) ? prev : null, all = s.skip && st !== 'lit';
          // The button that showed them hides them again.
          if (s.unf[key] && !all) (host || line(L, { blank: true, at: i + ':' + L + ':fold' })).fold = { text: 'Hide ' + lines, close: '', act: { do: 'unfold', key, on: false } };
          if (all || s.unf[key]) { for (let j = L; j <= e; j++) if (raw[j - 1].trim()) line(j, { dim: true }); L = e; continue; }
          const fold: Fold = { text: `${lines} ${{ no: "didn't run", unknown: 'may have run' + (n.open ? ': this call never ended' : ''), lit: 'shown where this function runs' }[st]}`, close: '', act: { do: 'unfold', key, on: true } };
          (host || line(L, { blank: true })).fold = fold;
          if (host && e < b && /^\s*[})]+[(),]*$/.test(raw[e])) { fold.close = raw[e].trim(); e++; calls(e, lo, hi); }
          L = e; continue;
        }
        const lp = M.loop(n.fn, L);
        if (lp) {
          const after = (k: string) => !!lp.after?.includes(k), shuts = lp.shuts, hits = n.segs.filter((x) => x[0] === lp.seg && x[1] >= lo && x[1] < hi).map((x) => x[1]);
          const till = hits[0] ?? hi, first = line(L);
          for (let j = L + 1; j <= lp.body; j++) line(j, { vals: telling(vals(j, lo, till)) });
          calls(L, lo, hi, till, first);
          if (hits.length) {
            const key = i + ':' + L + ':' + lo, roll = hits.length > 3, cur = Math.min(s.iter[key] || 0, hits.length - 1);
            hits.forEach((h, x) => {
              const end = hits[x + 1] ?? hi;
              if (roll && x !== cur) { kids.forEach((k) => { if (T.nodes[k].at >= h && T.nodes[k].at < end) done.add(k); }); return; }
              const now = vals(L, h, end).filter(([k]) => !after(k)).map(([k, v]) => k + ' = ' + cut(tidy(v), 120)).join(', ');
              // The only round needs no heading unless it has values.
              if (now || hits.length > 1) push(rs, 'round', { L, lo: h, hi: end, n: x + 1, of: hits.length, vals: now, prev: roll && cur > 0 ? { key, to: cur - 1 } : null, next: roll && cur < hits.length - 1 ? { key, to: cur + 1 } : null });
              body(lp.body + 1, shuts ? lp.end - 1 : lp.end, h, end, x + 1);
              const then = telling(vals(L, h, end, lp.body).filter(([k]) => after(k)));
              if (then.length) line(L, { lo: h, hi: end, vals: then, after: true, toks: [{ t: 'after the round', c: 't-com' }] }).at = '';
            });
            if (shuts) { line(lp.end); calls(lp.end, lo, hi, hi); }
          } else { const p = rows[rows.length - 1]; if (p.t === 'code') p.fold = { text: 'never ran', close: shuts ? raw[lp.end - 1].trim() : '', act: { do: 'skip' } }; }
          tell(L); L = lp.end; continue;
        }
        line(L);
        calls(L, lo, hi, hi);
        tell(L, round);
      }
      within = was;
    };
    // The heading stands for the signature, and the panel shows what the call was given and returned.
    const mine = M.segs[n.fn] || [], sort = (a: [number, number][]) => a.sort((a, b) => a[0] - b[0] || a[1] - b[1]), span: [number, number] = [n.from, n.to + 1];
    const start = sort(mine.map((g) => g.a))[0] || [f.line, 1], stop = sort(mine.map((g) => g.b)).at(-1) || [f.end + 1, 1];
    // What the body's first line has of it: all of a short function, or the start of an expression after =.
    const top = raw[f.body - 1], from = start[0] === f.body ? chars(top, start[1]) : 0, braced = /\{\s*$/.test(top.slice(0, from)), till = stop[0] === f.body ? chars(top, stop[1]) : top.length;
    const some = f.body === f.end || (from > 0 && !braced && !!top.slice(from, till).trim()), shut = f.end > f.body && (braced || !from) && /^\s*\}[\s),;]*$/.test(raw[f.end - 1]);
    for (let L = f.line; L < f.body; L++) { calls(L, ...span); tell(L); }
    if (some) {
      let skip = from, left = top.slice(from, till).trimEnd().length; const only: Tok[] = [];
      for (const k of M.code(f.file)[f.body - 1]) { const a = Math.min(skip, k.t.length); skip -= a; const t = k.t.slice(a, a + left); left -= t.length; if (t) only.push({ ...k, t }); }
      line(f.body, { toks: only });
    }
    calls(f.body, ...span); tell(f.body);
    if (f.end > f.body) {
      body(f.body + 1, shut ? f.end - 1 : f.end, ...span);
      if (shut) { calls(f.end, ...span); tell(f.end); }
    }
    kids.filter((k) => !done.has(k) && !s.hidden(k)).forEach((k) => frame(k, rs));
    const others = rest.filter((r) => !counted.has(r)); if (others.length) push(rs, 'rest', { texts: M.rest(others) });
    push(rs, 'ret', { at: i + ':ret' });
  };
  if (s.notes && (M.notes.summary || M.notes.list.some((n) => n.kind === 'risk'))) push([], 'intro', {});
  const pre = M.roots.filter((x) => M.setup[x]);
  if (pre.length) push([], 'more', { text: `${s.setup ? 'Hide' : 'Show'} ${pre.length} setup ${pre.length === 1 ? 'call' : 'calls'} outside the request`, act: { do: 'setup' } });
  if (s.setup) pre.forEach((x) => frame(x, []));
  frame(M.main, []);
  if (T.rest?.length) push([], 'rest', { texts: M.rest(T.rest) });
  return rows;
}
