import { unpack } from './data';
import { nav } from './history.svelte';
import { lex, type Kind } from './lexer';
import { shelf } from './shelf.svelte';
import type { Lang } from './types';

// The map of a project, as atlas.go puts it together. Go says what is known, and this only which part of it is shown and where.

export interface Pkg { path: string; name: string; doc?: string; fns: number[] }
export interface Hit { test: number; ran: number; of: number; fns: number; old?: boolean; /** With `old`: only a recording has it, and nobody knows whether something changed. */ undated?: boolean; recording: number; call: number }
/** How many tests are known to reach a function. A recording needn't tell of which test it is. */
export const byTests = (f: { tests: number; others: number }) => f.tests ? count(f.tests, 'test') : f.others ? 'an unknown test' : 'no test';
export type State = 'reached' | 'start' | 'unreached' | 'apart' | 'unknown';
export interface AFn {
  key: string; name: string; own: string; pkg: number; file: string; line: number; end: number; lit?: boolean; in: number; old?: boolean; state: State; why: number;
  tests: number; /** Recordings that don't tell of which test they are. */ others: number; hits: Hit[]; more: number; maybe: number; calls: number; callers: number; /** `old` says why it isn't what the function does now. */ seen: { recording: number; call: number; calls: number; old?: string }[]; fewer: number;
}
/** Where a call was seen. With `counted`, `call` is the one in which it was counted. Without a line, code that isn't recorded can be in between. */
export interface Proof { recording: number; call: number; line?: number; via?: string; go?: boolean; counted?: boolean; n: number; old?: boolean }
/** `from` is -1 for a call from outside: a test, or code that isn't recorded. */
export interface AEdge { from: number; to: number; old?: boolean; seen: Proof[]; in: number }
export interface Flow { recording: number; call: number; fn: number; runs: number; steps: { call: number; fn: number; deep: number; n: number; go?: boolean }[]; more?: number; old?: boolean }
export interface ARecording { name: string; path: string; show: string; title: string; test: string; date: string; calls: number; age: { old?: boolean; says?: string[] }; differs: number; checked: boolean; failed: boolean }
/** Something to read about the project, by its kind. Without an address `do` writes it. */
export interface APage { kind: string; title: string; about?: string; say: string; old?: boolean; href?: string; do: string }
export interface AtlasData {
  title: string; module: string; root: string; lang: Lang; tool: string; date: string; mark: string; pkgs: Pkg[]; fns: AFn[]; whys: string[]; edges: AEdge[]; flows: Flow[]; starts: number[]; doors: number[];
  hot: { by: 'tests' | 'callers' | 'calls'; say: string; fns: number[] }[]; tests: { id: string; result: string; state: string; do: string }[]; recordings: ARecording[]; pages: APage[]; files: Record<string, string>; left: number; hidden: number;
  dark: string[]; notes: string[]; unlisted: boolean; known: { states: Partial<Record<State, number>>; recorded: number; tests: number; taken: number; stale: number };
  do: { refresh: string; record: string; how: string; behaviour: string; next: { test: number; adds: number }[] };
}

/** A part of the project: a folder of packages, a package, a file or a function. `id` is its place in the address. */
export interface Unit { id: string; kind: 'folder' | 'package' | 'file' | 'function'; name: string; /** Its last part. */ short: string; fns: number[]; pkgs: number; up: string }
/** Calls from one unit to another. */
export interface Line { from: string; to: string; edges: AEdge[]; /** Pairs of functions, as they are now. */ n: number }
export interface Box { unit: Unit; x: number; y: number; /** Where it stands if the map flows: its band, and its column in there. */ band?: number; col?: number }
export interface Layout { boxes: Box[]; at: Map<string, Box>; h: number; /** Where those begin that no recorded call leads to or from, or -1. */ apart: number; /** The gap between two columns if it goes from left to right and then down, or 0 if from top to bottom. */ flow: number }

export const STATES: { id: State; name: string; says: string }[] = [
  { id: 'reached', name: 'Reached', says: 'A test that is up to date runs it' }, { id: 'start', name: 'Around tests', says: 'It only runs before or after the tests, such as init' },
  { id: 'unreached', name: 'Not reached', says: 'All tests are known and up to date, and none runs it' }, { id: 'apart', name: 'Not by a test itself', says: 'No test runs it in its own process, while tests start programs that could, and nobody sees what those do' }, { id: 'unknown', name: 'Unknown', says: 'Nobody can tell, and it says why' },
];
/** More boxes than this are put together by their folder, and more lines than this are only shown for the box that is pointed at. */
export const MOST_BOXES = 24, MOST_LINES = 60;
export const count = (n: number, one: string, many = one + 's') => `${n.toLocaleString('en')} ${n === 1 ? one : many}`;

export class Atlas {
  /** What is narrowed to, or '' for all of it. */
  scope = $state(''); fn = $state(-1); /** Two units whose calls are listed. */ pair = $state('');
  text = $state(''); by = $state(0); copied = $state('');
  readonly units = new Map<string, Unit>(); readonly roots: string[] = [];
  private kids = new Map<string, string[]>(); private into: AEdge[][]; private out: AEdge[][]; private timer: ReturnType<typeof setTimeout> | undefined;
  readonly unit = $derived(this.units.get(this.scope) ?? null);
  /** The boxes of what is shown. */
  readonly parts = $derived(this.cut(this.scope));
  readonly lines = $derived(this.between(this.parts));

  /** The folder that all packages are in, which isn't said of each. */
  base = '';

  constructor(readonly D: AtlasData) {
    this.into = D.fns.map(() => []); this.out = D.fns.map(() => []);
    for (const e of D.edges) { this.into[e.to].push(e); if (e.from >= 0) this.out[e.from].push(e); }
    this.grow(); this.by = Math.max(0, D.hot.findIndex((h) => h.fns.length));
  }
  callers(i: number) { return this.into[i]; }
  callees(i: number) { return this.out[i]; }
  kidsOf(id: string) { return this.kids.get(id) ?? []; }

  /** Builds the tree of folders, packages, files and functions. */
  private grow() {
    const D = this.D, sep = D.lang.pkgSep || '/';
    interface Folder { name: string; kids: Map<string, Folder>; pkg: number }
    const root: Folder = { name: '', kids: new Map(), pkg: -1 };
    D.pkgs.forEach((p, i) => {
      if (p.name === '.') { root.pkg = i; return; }
      let at = root; const way = p.name.split(sep);
      way.forEach((s, k) => { let next = at.kids.get(s); if (!next) at.kids.set(s, (next = { name: way.slice(0, k + 1).join(sep), kids: new Map(), pkg: -1 })); at = next; }); at.pkg = i;
    });
    const add = (u: Unit) => { this.units.set(u.id, u); (u.up ? this.kids.get(u.up) ?? this.kids.set(u.up, []).get(u.up)! : this.roots).push(u.id); };
    const files = new Map<string, number>(); for (const f of D.fns) if (!files.has(f.file)) files.set(f.file, files.size);
    let folders = 0;
    const pkg = (i: number, up: string) => {
      const p = D.pkgs[i], id = 'p' + i, by = new Map<string, number[]>(), last = p.name === '.' ? D.module || '.' : p.name; for (const f of p.fns) { const l = by.get(D.fns[f].file); if (l) l.push(f); else by.set(D.fns[f].file, [f]); }
      add({ id, kind: 'package', name: last, short: last.split(sep).pop()!, fns: p.fns, pkgs: 1, up });
      // A small package shows its functions at once.
      const flat = by.size < 2 || p.fns.filter((f) => !D.fns[f].lit).length <= MOST_BOXES;
      for (const [file, fns] of by) { const fid = 'f' + files.get(file); if (!flat) add({ id: fid, kind: 'file', name: file, short: file.split('/').pop()!, fns, pkgs: 1, up: id }); for (const f of fns) if (!D.fns[f].lit || D.fns[f].in < 0) add({ id: 'n' + f, kind: 'function', name: D.fns[f].name, short: D.fns[f].own, fns: [f], pkgs: 1, up: flat ? id : fid }); }
      // What is in a function counts as that function.
      for (const f of p.fns) { const o = D.fns[f].lit && D.fns[f].in >= 0 ? this.units.get('n' + D.fns[f].in) : undefined; if (o) o.fns.push(f); }
    };
    const walk = (f: Folder, up: string, top = false) => {
      if (f.kids.size === 0) { pkg(f.pkg, up); return; }
      if (f.kids.size === 1 && f.pkg < 0) { walk([...f.kids.values()][0], up, top); return; } // nothing to choose here
      let id = up;
      if (top) this.base = f.name; else { id = 'd' + folders++; add({ id, kind: 'folder', name: f.name, short: f.name.split(sep).pop()!, fns: [], pkgs: 0, up }); }
      if (f.pkg >= 0) pkg(f.pkg, id);
      for (const k of [...f.kids.keys()].sort()) walk(f.kids.get(k)!, id);
      if (id !== up) { const u = this.units.get(id)!; const all = this.kids.get(id)!.map((k) => this.units.get(k)!); u.fns = all.flatMap((k) => k.fns); u.pkgs = all.reduce((n, k) => n + k.pkgs, 0); }
    };
    if (D.pkgs.length) walk(root, '', true);
  }
  /** What a part consists of. Folders are opened as long as there is room for all that is in them, and one alone only if most packages are in it, so that a reader needn't wonder why just this one is. */
  private cut(id: string): Unit[] {
    const get = (l: string[]) => l.map((k) => this.units.get(k)!); let l = get(id ? this.kidsOf(id) : this.roots);
    // One package alone is what the whole map is about.
    while (l.length === 1 && l[0].kind !== 'function' && this.kidsOf(l[0].id).length) l = get(this.kidsOf(l[0].id));
    for (;;) {
      const folders = l.filter((u) => u.kind === 'folder'), room = (us: Unit[]) => us.length > 0 && us.reduce((n, u) => n + this.kidsOf(u.id).length - 1, l.length) <= MOST_BOXES, total = l.reduce((n, u) => n + u.pkgs, 0);
      const next = room(folders) ? folders : folders.filter((u) => u.pkgs * 2 > total && room([u])); if (!next.length) return l;
      l = l.flatMap((u) => (next.includes(u) ? get(this.kidsOf(u.id)) : [u]));
    }
  }
  /** The recorded calls between some units. */
  between(units: Unit[]): Line[] {
    const of = new Map<number, string>(); for (const u of units) for (const f of u.fns) of.set(f, u.id);
    const by = new Map<string, Line>();
    for (const e of this.D.edges) {
      const a = of.get(e.from), b = of.get(e.to); if (a === undefined || b === undefined || a === b) continue;
      const k = a + '_' + b; let l = by.get(k); if (!l) by.set(k, (l = { from: a, to: b, edges: [], n: 0 })); l.edges.push(e); if (!e.old) l.n++;
    }
    return [...by.values()];
  }
  /** Who calls a part from elsewhere, or whom it calls, by package. */
  around(u: Unit, out: boolean): { unit: Unit; line: Line }[] {
    const inside = new Set(u.fns), by = new Map<number, AEdge[]>();
    for (const f of u.fns) for (const e of out ? this.out[f] : this.into[f]) { const o = out ? e.to : e.from; if (o < 0 || inside.has(o)) continue; const p = this.D.fns[o].pkg, l = by.get(p); if (l) l.push(e); else by.set(p, [e]); }
    return [...by].map(([p, edges]) => { const o = this.units.get('p' + p)!; return { unit: o, line: { from: out ? u.id : o.id, to: out ? o.id : u.id, edges, n: edges.filter((e) => !e.old).length } }; }).sort((a, b) => b.line.n - a.line.n);
  }
  /** The calls that the panel lists. */
  readonly listed = $derived.by(() => {
    const [a, b] = this.pair.split('_').map((k) => this.units.get(k)); if (!a || !b) return null; const to = new Set(b.fns);
    return { from: a, to: b, edges: a.fns.flatMap((f) => this.out[f].filter((e) => to.has(e.to))) };
  });
  states(fns: number[]) { const n: Record<State, number> = { reached: 0, start: 0, unreached: 0, apart: 0, unknown: 0 }; for (const f of fns) n[this.D.fns[f].state]++; return n; }
  /** The way down to a part. */
  way(id: string): Unit[] { const l: Unit[] = []; for (let u = this.units.get(id); u; u = this.units.get(u.up)) l.unshift(u); return l; }
  why(f: AFn) { return f.why < 0 ? '' : this.D.whys[f.why]; }
  /** Packages and functions with every word of the text. */
  find(text: string): { units: Unit[]; fns: number[] } {
    const words = text.toLowerCase().split(/\s+/).filter(Boolean), D = this.D, has = (s: string) => { s = s.toLowerCase(); return words.every((w) => s.includes(w)); }; if (!words.length) return { units: [], fns: [] };
    // What is named like it comes first, before what only lies in a folder that is.
    const own = (i: number) => (words.every((w) => D.fns[i].own.toLowerCase().includes(w)) ? 0 : 1);
    return { units: [...this.units.values()].filter((u) => (u.kind === 'folder' || u.kind === 'package') && has(u.name)), fns: D.fns.map((_, i) => i).filter((i) => has(D.pkgs[D.fns[i].pkg].path + ' ' + D.fns[i].name + ' ' + D.fns[i].file)).sort((a, b) => own(a) - own(b)) };
  }

  // ---- going somewhere
  go(id: string) { nav.visit(() => { this.scope = id; this.fn = -1; this.pair = ''; this.text = ''; }); }
  open(id: string) { if (id[0] === 'n') this.show(+id.slice(1)); else this.go(id); }
  show(i: number) { nav.visit(() => { this.fn = i; this.pair = ''; }); }
  list(l: { from: string; to: string }) { nav.visit(() => { this.pair = l.from + '_' + l.to; this.fn = -1; }); }
  close() { nav.visit(() => { this.fn = -1; this.pair = ''; }); }
  async copy(text: string) { try { await navigator.clipboard.writeText(text); this.copied = text; clearTimeout(this.timer); this.timer = setTimeout(() => (this.copied = ''), 1600); } catch { /* it can be selected */ } }
  /** The command that shows a call in the terminal. */
  command(recording: number, call: number) { return this.D.recordings[recording].show + (call < 0 ? '' : ' ' + call); }

  /** Shows what an address says: a place on this map, or a function by its key, as the page of a function leads here. One of another map leads to all of it. */
  from(get: (key: string) => string) {
    const key = get('key'), at = key ? this.D.fns.findIndex((f) => f.key === key) : -1, same = get('t') === this.D.mark, n = /^\d+$/.test(get('fn')) ? +get('fn') : -1;
    this.text = ''; this.scope = this.pair = ''; this.fn = at; if (at >= 0) this.scope = 'p' + this.D.fns[at].pkg; if (key || !same) return;
    if (this.units.has(get('in')) && get('in')[0] !== 'n') this.scope = get('in');
    if (n < this.D.fns.length) this.fn = n;
    if (get('calls').split('_').filter((k) => this.units.has(k)).length === 2) this.pair = get('calls');
  }
  /** The page of what a function did, or without a function that of all: `serve` has it, and else a command writes it. */
  behaviour(i = -1) { const id = shelf.project; return id && `../behaviour/${id}/${i < 0 ? '' : '?fn=' + encodeURIComponent(this.D.fns[i].key)}`; }
  makes(i: number) { const f = this.D.fns[i], at = `${f.file}:${f.line}`; return `${this.D.do.behaviour} ${/^[\w@%+=:,./-]+$/.test(at) && at[0] !== '-' ? at : `'${at.replaceAll("'", `'\\''`)}'`}`; }

  /** A function's source with the comment above it, each line in pieces with their kind. */
  source(i: number): { line: number; toks: { t: string; k: Kind }[] }[] | null {
    const f = this.D.fns[i], src = this.D.files[f.file]; if (src === undefined || f.old) return null;
    const raw = src.split('\n'); let from = f.line - 1; while (from > 0 && /^\s*(\/\/|#|\/?\*|@)/.test(raw[from - 1])) from--;
    const out: { line: number; toks: { t: string; k: Kind }[] }[] = [{ line: from + 1, toks: [] }];
    lex(raw.slice(from, f.end).join('\n'), this.D.lang.syntax?.[f.file.split('.').pop()!] ?? {}, (t, k) => t.split('\n').forEach((p, n) => { if (n) out.push({ line: from + 1 + out.length, toks: [] }); if (p) out[out.length - 1].toks.push({ t: p.replace(/\t/g, '    '), k }); }));
    return out;
  }
}

/** At least so much is between two columns of a map that flows, and above each band, where the lines over other boxes run. */
const ACROSS = 48, ABOVE = 30;

/**
 * Puts callers above what they call. Where calls go round in a circle, the fewest go upwards that a simple rule finds: the one of
 * whose calls the largest share leads out comes first. A long chain would be a tower with one box in each row, so it goes from left to
 * right in bands, as text does. Boxes with no recorded call to or from another one stand apart, as nobody knows their place.
 */
export function arrange(units: Unit[], lines: Line[], width: number, w: number, h: number): Layout {
  const gap = 16, deep = 52, per = Math.max(1, Math.floor((width + gap) / (w + gap))), linked = new Set(lines.flatMap((l) => [l.from, l.to]));
  const out = new Map<string, Line[]>(), into = new Map<string, Line[]>(); for (const l of lines) { (out.get(l.from) ?? out.set(l.from, []).get(l.from)!).push(l); (into.get(l.to) ?? into.set(l.to, []).get(l.to)!).push(l); }
  const left = new Set(units.filter((u) => linked.has(u.id)).map((u) => u.id)), first: string[] = [], last: string[] = [];
  const open = (l: Line[] | undefined, end: 'from' | 'to') => (l ?? []).filter((x) => left.has(x[end]));
  while (left.size) {
    let moved = false;
    for (const id of [...left]) if (!open(out.get(id), 'to').length) { left.delete(id); last.unshift(id); moved = true; }
    for (const id of [...left]) if (!open(into.get(id), 'from').length) { left.delete(id); first.push(id); moved = true; }
    if (moved || !left.size) continue;
    let best = '', most = -Infinity; const sum = (l: Line[]) => l.reduce((n, x) => n + x.edges.length, 0);
    for (const id of left) { const o = sum(open(out.get(id), 'to')), i = sum(open(into.get(id), 'from')), d = (o - i) / (o + i); if (d > most) { most = d; best = id; } }
    left.delete(best); first.push(best);
  }
  const order = [...first, ...last], rank = new Map(order.map((id, k) => [id, k])), level = new Map<string, number>();
  for (const id of order) level.set(id, Math.max(0, ...(into.get(id) ?? []).filter((l) => rank.get(l.from)! < rank.get(id)!).map((l) => level.get(l.from)! + 1)));
  const rows: string[][] = []; for (const id of order) (rows[level.get(id)!] ??= []).push(id);
  const get = new Map(units.map((u) => [u.id, u])), at = new Map<string, Box>(), boxes: Box[] = []; let y = 0;
  const put = (row: string[], end: number) => {
    for (let k = 0; k < row.length; k += per) {
      const part = row.slice(k, k + per), x0 = (width - part.length * (w + gap) + gap) / 2;
      part.forEach((id, j) => { const b: Box = { unit: get.get(id)!, x: Math.round(x0 + j * (w + gap)), y }; boxes.push(b); at.set(id, b); }); y += h + (k + per < row.length ? gap : end);
    }
  };
  const across = Math.floor((width + ACROSS) / (w + ACROSS)), flow = across > 2 && rows.length > across && rows.length > 4 && order.length <= rows.length * 1.5 && rows.every((r) => r.length < 4) ? Math.min(96, Math.floor((width - across * w) / (across - 1))) : 0;
  if (flow) {
    for (let k = 0; k < rows.length; k += across) {
      const band = rows.slice(k, k + across), tall = Math.max(...band.map((r) => r.length)) * (h + gap) - gap; y += ABOVE;
      band.forEach((row, col) => row.forEach((id, j) => { const b = { unit: get.get(id)!, x: col * (w + flow), y: Math.round(y + (tall - row.length * (h + gap) + gap) / 2) + j * (h + gap), band: k / across, col }; boxes.push(b); at.set(id, b); }));
      y += tall + deep / 2;
    }
    y += deep / 2;
  } else for (const [k, row] of rows.entries()) {
    // Below those that call them, so that the lines are short.
    const middle = (id: string) => { const l = (into.get(id) ?? []).map((x) => at.get(x.from)?.x).filter((x) => x !== undefined); return l.length ? l.reduce((a, b) => a + b, 0) / l.length : width / 2; };
    const key = new Map(row.map((id) => [id, middle(id)])); row.sort((a, b) => key.get(a)! - key.get(b)! || rank.get(a)! - rank.get(b)!); put(row, row.length === 1 && rows[k + 1]?.length === 1 ? 36 : deep);
  }
  const rest = units.filter((u) => !linked.has(u.id)).map((u) => u.id); let apart = -1;
  if (rest.length) { if (rows.length) y += 8; apart = y; y += rows.length ? 32 : 0; put(rest, gap); }
  return { boxes, at, h: Math.max(0, y - (rest.length ? gap : deep)), apart, flow };
}

const data = await unpack<AtlasData>('atlas');
/** The map, if this page is one. */
export const atlas = data && new Atlas(data);

if (atlas) nav.part({ read: () => (atlas.scope || atlas.fn >= 0 || atlas.pair ? { in: atlas.scope, fn: atlas.fn < 0 ? '' : '' + atlas.fn, calls: atlas.pair, t: atlas.D.mark } : {}), write: (get) => atlas.from(get) });
