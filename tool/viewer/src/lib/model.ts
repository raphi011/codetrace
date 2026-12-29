import { tokenize, type Tok } from './tokens';
import type { Loop, Note, Notes, Trace } from './types';
import { cut, dull, isError, tidy } from './values';

export const HUES = 5;
export interface Bar { i: number; row: number; from: number; to: number }

/** Where a span fits between those of a row, or -1. They're in order and don't overlap, so only its neighbours can be in the way. */
function free(lane: [number, number][], from: number, to: number): number {
  let lo = 0, hi = lane.length; while (lo < hi) { const k = (lo + hi) >> 1, x = lane[k]; if (x[0] < from || (x[0] === from && x[1] <= to)) lo = k + 1; else hi = k; }
  const hits = (x?: [number, number]) => !!x && x[0] < to && from < x[1];
  return hits(lane[lo - 1]) || hits(lane[lo]) ? -1 : lo;
}

/** What the page needs to know about a trace that doesn't change while reading. */
export class Model {
  kids: number[][]; roots: number[] = []; main: number; order: number[] = []; depth: number[]; maxDepth = 0;
  /** This call took the same path as an earlier one. */
  same: boolean[] = [];
  /** Calls before and after the main one, such as the test's setup. */
  setup: boolean[];
  /** A suggestion never hides a call that failed or has a note, in itself or below. */
  keep: boolean[] = [];
  notes: Notes; byCall: Note[][];
  /** Packages of the main call, busiest first. */
  pkgs: { pkg: string; n: number }[]; allPkgs: { pkg: string; n: number }[];
  private hues = new Map<string, number>();
  private codes = new Map<string, Tok[][]>(); private raws = new Map<string, string[]>(); private bests = new Map<string, number[]>();
  private segsOf: Record<string, number[]> = {}; private loops = new Map<string, Loop>();

  constructor(readonly T: Trace) {
    // Go writes an empty list as null.
    T.loops ||= []; T.check.mismatches ||= []; T.fns.forEach((f) => { f.params ||= []; f.results ||= []; }); T.nodes.forEach((n) => { n.in ||= []; n.out ||= []; n.post ||= []; n.segs ||= []; n.vals ||= []; });
    const N = T.nodes; this.kids = N.map(() => []);
    N.forEach((n, i) => (n.up < 0 ? this.roots : this.kids[n.up]).push(i));
    this.kids.forEach((k) => k.sort((a, b) => N[a].at - N[b].at));
    const named = N.findIndex((n) => n.main), span = (i: number) => N[i].to - N[i].from;
    this.main = named >= 0 ? named : this.roots.reduce((a, b) => (span(b) > span(a) ? b : a), this.roots[0]);
    const walk = (i: number) => { this.order.push(i); this.kids[i].forEach(walk); }; this.roots.forEach(walk);
    // Ids instead of nested strings, so a deep trace stays cheap.
    const ids = new Map<string, number>(), sig: number[] = [], back = [...this.order].reverse();
    for (const i of back) { const k = N[i].fn + '(' + [...new Set(N[i].segs.map((s) => s[0]))].join() + (N[i].panic ? '!' : '') + '|' + this.kids[i].map((x) => sig[x]).join(); if (!ids.has(k)) ids.set(k, ids.size); sig[i] = ids.get(k)!; }
    const seen = new Set<number>(); this.order.forEach((i) => { this.same[i] = seen.has(sig[i]); seen.add(sig[i]); });
    this.depth = N.map(() => 0); const top: number[] = [];
    this.order.forEach((i) => { const u = N[i].up; top[i] = u < 0 ? i : top[u]; if (u >= 0) this.depth[i] = this.depth[u] + 1; this.maxDepth = Math.max(this.maxDepth, this.depth[i]); });
    this.setup = N.map((_, i) => top[i] !== this.main);
    T.segs.forEach((s, i) => (this.segsOf[T.fns[s.fn].file] ||= []).push(i));
    for (const l of T.loops) { const k = l.fn + ':' + l.line; if (l.end > l.line && !this.loops.has(k)) this.loops.set(k, l); }
    const raw = T.notes, old = !!raw && !raw.list; // version 1 kept only a map of functions
    this.notes = { summary: (!old && raw?.summary) || null, functions: ((old ? raw : raw?.functions) || {}) as Record<string, string>, list: (!old && raw?.list) || [], hide: (!old && raw?.hide) || [], story: (!old && raw?.story) || [] };
    this.byCall = N.map(() => []); this.notes.list.forEach((n) => this.byCall[n.call]?.push(n));
    for (const i of back) { this.keep[i] = this.keep[i] || this.failed(i) || this.byCall[i].length > 0; if (this.keep[i] && N[i].up >= 0) this.keep[N[i].up] = true; }
    const count = (is: number[]) => { const c = new Map<string, number>(); is.forEach((i) => { const p = this.pkg(i); c.set(p, (c.get(p) || 0) + 1); }); return [...c].map(([pkg, n]) => ({ pkg, n })).sort((a, b) => b.n - a.n); };
    this.pkgs = count(this.order.filter((i) => !this.setup[i])); this.allPkgs = count(this.order);
    // Colour goes to the main call's package, and to those with the most calls that a reader sees at first.
    const veiled: boolean[] = []; for (const i of this.order) { const u = N[i].up, name = this.full(i); veiled[i] = (u >= 0 && veiled[u]) || (i !== this.main && !this.keep[i] && this.notes.hide.some((h) => h === name || (h.endsWith('.*') && name.startsWith(h.slice(0, -1))))); }
    const first = this.pkg(this.main), busy = count(this.order.filter((i) => !this.setup[i] && !veiled[i])).map((p) => p.pkg).filter((p) => p !== first);
    [...busy.slice(0, HUES - 1), first].forEach((p, i) => this.hues.set(p, i));
  }
  last(s: string) { return s.split('/').pop()!; }
  fn(i: number) { return this.T.fns[this.T.nodes[i].fn]; }
  pkg(i: number) { return this.fn(i).pkg; }
  /** orders.Service.Place, the name that notes and hiding use. */
  full(i: number) { const f = this.fn(i); return this.last(f.pkg) + '.' + f.name; }
  label(i: number) { const f = this.fn(i); return this.last(f.pkg) + '.' + f.name.replace(/(\.func\d+)+$/, f.defer ? ' (deferred)' : ' (inner)'); }
  /** A CSS colour for a package: only the busiest have one, so no two share it. */
  hue(pkg: string) { const h = this.hues.get(pkg); return h === undefined ? 'var(--p-other)' : `var(--p${h})`; }
  hueOf(i: number) { return this.hue(this.pkg(i)); }
  failed(i: number) { const n = this.T.nodes[i]; return !!n.panic || n.out.some(isError); }
  risky(i: number) { return this.byCall[i].some((x) => x.kind === 'risk'); }
  chain(i: number) { const c: number[] = []; for (let u = i; u >= 0; u = this.T.nodes[u].up) c.unshift(u); return c; }
  args(i: number, max: number) {
    const n = this.T.nodes[i], f = this.fn(i), recv = f.name.includes('.') && !f.lit && n.in.length > 1;
    return n.in.map((v, j) => [f.params[j], tidy(v)]).filter((x, j) => !dull(x[1]) && !(recv && j === 0)).map((x) => x[0] + ' = ' + cut(x[1], max)).join(', ');
  }
  outs(i: number, max: number) { return this.T.nodes[i].out.map((v) => cut(tidy(v), max)).join(', '); }
  raw(file: string) { let r = this.raws.get(file); if (!r) this.raws.set(file, (r = this.T.files[file].split('\n'))); return r; }
  code(file: string) { let c = this.codes.get(file); if (!c) this.codes.set(file, (c = tokenize(this.T, file))); return c; }
  tabs(file: string, L: number) { return /^\t*/.exec(this.raw(file)[L - 1] ?? '')![0].length; }
  loop(fn: number, L: number) { return this.loops.get(fn + ':' + L); }
  segs(file: string) { return this.segsOf[file] || []; }
  /** The innermost block that a line starts in, or -1. */
  private best(file: string, L: number) {
    let c = this.bests.get(file); if (!c) this.bests.set(file, (c = []));
    if (c[L] !== undefined) return c[L];
    const S = this.T.segs, col = this.tabs(file, L) + 1; let best = -1;
    for (const x of this.segs(file)) { const { a, b } = S[x]; if ((a[0] < L || (a[0] === L && a[1] <= col)) && (L < b[0] || (L === b[0] && col < b[1])) && (best < 0 || a[0] > S[best].a[0] || (a[0] === S[best].a[0] && a[1] >= S[best].a[1]))) best = x; }
    return (c[L] = best);
  }
  /** Whether a line of a call ran between two moments. 'lit' is code of an inner function, which is shown where it runs. */
  status(i: number, L: number, lo: number, hi: number): 'yes' | 'no' | 'lit' {
    const T = this.T, n = T.nodes[i], f = this.fn(i), best = this.best(f.file, L);
    if (L === f.line || L === f.end || best < 0) return 'yes';
    if (T.segs[best].fn !== n.fn) { const g = T.fns[T.segs[best].fn]; return L > f.line && L < f.end && g.line >= f.line && g.end <= f.end ? 'lit' : 'yes'; }
    if (n.panic && L > n.panic) return 'no';
    if (!n.panic) { const stop = this.kids[i].find((k) => T.nodes[k].panic && !T.nodes[k].go), s = stop === undefined ? null : T.nodes[stop]; if (s && s.line! < L && s.at >= lo && s.at < hi) return 'no'; }
    return n.segs.some((x) => x[0] === best && x[1] >= lo && x[1] < hi) ? 'yes' : 'no';
  }
  /** The timeline: events run left to right, depth goes down. Calls that overlap get rows of their own. */
  layout(gone: boolean[]): { bars: Bar[]; rows: number; from: number; to: number } {
    const N = this.T.nodes, bars: Bar[] = [], lanes: [number, number][][] = [];
    const place = (i: number, row: number) => {
      const n = N[i]; let at = free((lanes[row] ||= []), n.from, n.to); while (at < 0) at = free((lanes[++row] ||= []), n.from, n.to);
      lanes[row].splice(at, 0, [n.from, n.to]); bars.push({ i, row, from: n.from, to: n.to + 1 });
      for (const k of this.kids[i]) if (!gone[k]) place(k, row + 1);
    };
    place(this.main, 0); return { bars, rows: lanes.length, from: N[this.main].from, to: N[this.main].to + 1 };
  }
}
