import { tokenize, type Tok } from './tokens';
import type { Loop, Note, Notes, Rest, Seg, Trace } from './types';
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
  same: boolean[];
  /** Functions that the notes hide. */
  hides: Set<number>;
  /** Calls before and after the main one, such as the test's setup. */
  setup: boolean[];
  /** A suggestion never hides a call that failed or has a note, in itself or below. */
  keep: boolean[] = [];
  notes: Notes; byCall: Note[][];
  /** Packages of the main call, busiest first. */
  pkgs: { pkg: string; n: number }[]; allPkgs: { pkg: string; n: number }[];
  private hues = new Map<string, number>();
  private codes = new Map<string, Tok[][]>(); private raws = new Map<string, string[]>();
  /** Segments by function. */
  segs: Seg[][] = []; private loops = new Map<string, Loop>();

  constructor(readonly T: Trace) {
    // What is empty may be missing, and Go writes an empty list as null.
    T.lang ||= { id: '', name: '', pkgSep: '/', task: 'thread', panicked: 'failed', syntax: {} }; T.lang.syntax ||= {}; T.refs ||= {}; T.defs ||= []; T.fns.forEach((f) => { f.params ||= []; f.results ||= []; }); T.nodes.forEach((n) => { n.segs ||= []; });
    const N = T.nodes; this.kids = N.map(() => []);
    N.forEach((n, i) => (n.up < 0 ? this.roots : this.kids[n.up]).push(i));
    this.kids.forEach((k) => k.sort((a, b) => N[a].at - N[b].at));
    const named = N.findIndex((n) => n.main), span = (i: number) => N[i].to - N[i].from;
    this.main = named >= 0 ? named : this.roots.reduce((a, b) => (span(b) > span(a) ? b : a), this.roots[0]);
    const walk = (i: number) => { this.order.push(i); this.kids[i].forEach(walk); }; this.roots.forEach(walk);
    this.same = N.map(() => false); for (const i of T.same) this.same[i] = true; this.hides = new Set(T.hides);
    this.depth = N.map(() => 0); const top: number[] = [];
    this.order.forEach((i) => { const u = N[i].up; top[i] = u < 0 ? i : top[u]; if (u >= 0) this.depth[i] = this.depth[u] + 1; this.maxDepth = Math.max(this.maxDepth, this.depth[i]); });
    this.setup = N.map((_, i) => top[i] !== this.main);
    for (const s of T.segs) (this.segs[s.fn] ||= []).push(s);
    for (const l of T.loops) this.loops.set(l.fn + ':' + l.line, l);
    const said = T.notes; this.notes = { summary: said?.summary || null, functions: said?.functions || {}, list: said?.list || [], story: said?.story || [] };
    this.byCall = N.map(() => []); this.notes.list.forEach((n) => this.byCall[n.call]?.push(n));
    for (const i of [...this.order].reverse()) { this.keep[i] = this.keep[i] || this.failed(i) || this.byCall[i].length > 0; if (this.keep[i] && N[i].up >= 0) this.keep[N[i].up] = true; }
    const count = (is: number[]) => { const c = new Map<string, number>(); is.forEach((i) => { const p = this.pkg(i); c.set(p, (c.get(p) || 0) + 1); }); return [...c].map(([pkg, n]) => ({ pkg, n })).sort((a, b) => b.n - a.n); };
    this.pkgs = count(this.order.filter((i) => !this.setup[i])); this.allPkgs = count(this.order);
    // Colour goes to the main call's package, and to those with the most calls that a reader sees at first.
    const veiled: boolean[] = []; for (const i of this.order) { const u = N[i].up; veiled[i] = (u >= 0 && veiled[u]) || (i !== this.main && !this.keep[i] && this.hides.has(N[i].fn)); }
    const first = this.pkg(this.main), busy = count(this.order.filter((i) => !this.setup[i] && !veiled[i])).map((p) => p.pkg).filter((p) => p !== first);
    [...busy.slice(0, HUES - 1), first].forEach((p, i) => this.hues.set(p, i));
  }
  /** The short name of a package. */
  last(pkg: string) { return pkg.split(this.T.lang.pkgSep).pop() || 'default'; }
  base(file: string) { return file.split('/').pop()!; }
  /** Calls that were only counted, in words. */
  rest(rest: Rest[] = []): string[] {
    const sum = new Map<string, number>(); for (const r of rest) { const k = `${this.T.names[r.fn]}|${r.by >= 0 ? ' inside of them' : ''}`; sum.set(k, (sum.get(k) || 0) + r.n); }
    return [...sum].sort((a, b) => +a[0].endsWith('them') - +b[0].endsWith('them')).map(([k, n]) => { const [name, how] = k.split('|'); return `+ ${n} more ${n === 1 ? 'call' : 'calls'} of ${name}${how}, counted but not recorded`; });
  }
  fn(i: number) { return this.T.fns[this.T.nodes[i].fn]; }
  pkg(i: number) { return this.fn(i).pkg; }
  /** orders.Service.Place, the name that notes and hiding use. */
  full(i: number) { return this.T.names[this.T.nodes[i].fn]; }
  /** Without the package. A function inside another one goes by the name of that one. */
  bare(i: number) { const f = this.fn(i); return f.of ? f.of + (f.defer ? ' (deferred)' : ' (inner)') : f.name; }
  label(i: number) { return this.full(i).slice(0, -this.fn(i).name.length) + this.bare(i); }
  /** A CSS colour for a package: only the busiest have one, so no two share it. */
  hue(pkg: string) { const h = this.hues.get(pkg); return h === undefined ? 'var(--p-other)' : `var(--p${h})`; }
  hueOf(i: number) { return this.hue(this.pkg(i)); }
  failed(i: number) { const n = this.T.nodes[i]; return !!n.panic || n.out.some(isError); }
  risky(i: number) { return this.byCall[i].some((x) => x.kind === 'risk'); }
  chain(i: number) { const c: number[] = []; for (let u = i; u >= 0; u = this.T.nodes[u].up) c.unshift(u); return c; }
  args(i: number, max: number) {
    const n = this.T.nodes[i], f = this.fn(i), recv = f.recv && n.in.length > 1;
    return n.in.map((v, j) => [f.params[j], tidy(v)]).filter((x, j) => !dull(x[1]) && !(recv && j === 0)).map((x) => x[0] + ' = ' + cut(x[1], max)).join(', ');
  }
  outs(i: number, max: number) { return this.T.nodes[i].out.map((v) => cut(tidy(v), max)).join(', '); }
  raw(file: string) { let r = this.raws.get(file); if (!r) this.raws.set(file, (r = this.T.files[file].split('\n'))); return r; }
  code(file: string) { let c = this.codes.get(file); if (!c) this.codes.set(file, (c = tokenize(this.T, file))); return c; }
  /** How deep a line is indented. */
  indent(file: string, L: number) { return this.T.levels[file][L - 1] ?? 0; }
  loop(fn: number, L: number) { return this.loops.get(fn + ':' + L); }
  /** Whether a line of a call ran between two moments. 'lit' is code of an inner function, which is shown where it runs. */
  status(i: number, L: number, lo: number, hi: number): 'yes' | 'no' | 'lit' {
    const T = this.T, n = T.nodes[i], f = this.fn(i), at = T.blocks[f.file][L - 1] ?? -1;
    if (L === f.line || L === f.end || at < 0) return 'yes';
    if (T.segs[at].fn !== n.fn) { const g = T.fns[T.segs[at].fn]; return g.line >= f.line && g.end <= f.end ? 'lit' : 'yes'; }
    return n.segs.some(([s, q]) => s === at && q >= lo && q < hi && !n.stops?.some((x) => x[0] === q && x[1] < L && (!x[2] || L < x[2]))) ? 'yes' : 'no';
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
