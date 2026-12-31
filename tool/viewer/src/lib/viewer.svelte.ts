import { tick } from 'svelte';
import { given } from './data';
import { defPanel, mark, readPanel, sayPanel } from './address';
import { enlarge } from './enlarge.svelte';
import { nav, PRIVATE } from './history.svelte';
import { Model } from './model';
import { Desk } from './review.svelte';
import { Walk } from './changes.svelte';
import { build, rowFor, type Act, type Row, type Turn } from './rows';
import type { Evidence } from './types';
import { bare } from './values';

export type View = 'finding' | 'story' | 'read' | 'calls';
export type Theme = 'system' | 'light' | 'dark';
/** What the side panel shows. With none open it follows the current call. */
export type Panel = { file: string; line: number; sig?: string; def?: number } | { name: string; sig: string; url: string; def?: number } | { name: string; value: string; call?: number; at?: string } | { name: string; text: string } | { hiding: true } | { calls: true } | { objects: true; object?: number };
/** The tabs of the sidebar. */
export type Tab = 'values' | 'code' | 'calls' | 'hiding' | 'objects';
export interface Part { t: string; v?: string; go?: () => void }
/** The Read view registers itself here, so a jump can scroll it. */
export interface Reader {
  jump(row: string, near: boolean): void;
  /** What is on screen, and a way to put it back after the rows changed. */
  place(i?: number): Place; restore(p: Place): void;
  /** So that the scroll keys work. With a call, its heading or the link that stands for it when it's hidden. */
  focus?(i?: number): void;
}
/** Keys of rows and where they were on the screen, the best one first. */
export type Place = [key: string, y: number][];

const UI = 'codetrace-ui';
const load = (k: string) => { try { return JSON.parse(localStorage.getItem(k) || '{}') || {}; } catch { return {}; } };
const save = (k: string, v: unknown) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* not kept then */ } };

const tabOf = (p?: Panel): Tab | null => (!p || 'text' in p ? null : 'hiding' in p ? 'hiding' : 'calls' in p ? 'calls' : 'objects' in p ? 'objects' : 'value' in p ? 'values' : 'code');

/** The state of the page, and everything a reader can do to it. */
export class Viewer {
  M = $state.raw<Model | null>(null);
  /** The review that the trace belongs to, if it's one. */
  review = $state.raw<Desk | null>(null);
  /** The changes of a branch that the trace belongs to, if it's one. */
  walk = $state.raw<Walk | null>(null);
  view = $state<View>('read');
  /** The current call, and the one picked in the call tree. */
  act = $state(0); sel = $state(-1);
  step = $state(0);
  /** Counts how often the story was sent to a step, also to the one it's at. */
  told = $state(0);
  open = $state.raw<Record<number, boolean>>({}); folded = $state.raw<Record<string, boolean>>({}); iter = $state.raw<Record<string, number>>({});
  all = $state.raw<Record<string, boolean>>({}); unf = $state.raw<Record<string, boolean>>({}); shut = $state.raw<Record<number, boolean>>({});
  notes = $state(true); skip = $state(false); setup = $state(false); reveal = $state(false);
  hid = $state.raw<Record<string, boolean>>({}); peek = $state.raw<Record<number, boolean>>({});
  private stack = $state.raw<Panel[]>([]);
  /** The code that was opened last, for its tab. */
  opened = $state.raw<Panel[]>([]);
  get panels() { return this.stack; }
  set panels(to: Panel[]) { this.stack = to; if (tabOf(to[to.length - 1]) === 'code') this.opened = to; }
  vals = $state<boolean | null>(null);
  /** The row a jump went to, as in Row.at or by its key, for a moment. */
  flash = $state('');
  /** The call that was just expanded, for a moment: its rows slide in. */
  fresh = $state(-1);
  /** A package lit up in the timeline while the pointer is on it, and the call under the pointer. */
  lit = $state<string | null>(null); hover = $state(-1);
  copied = $state(''); palette = $state(false);
  q = $state(''); hits = $state.raw<number[]>([]); hit = $state(-1);
  /** The line that the last jump went to, and its call. */
  private spot = $state.raw<{ i: number; line: number | 'ret'; q?: number } | null>(null);
  w = $state(1320);
  theme = $state<Theme>('system'); night = $state(false); editor = $state('');
  sizes = $state.raw<Record<string, number>>({});
  reader: Reader | null = null;
  private opener: Element | null = null;
  private timers: Record<string, ReturnType<typeof setTimeout>> = {};

  small = $derived(this.w < 700);
  dark = $derived(this.theme === 'system' ? this.night : this.theme === 'dark');
  valsOn = $derived(this.view === 'read' && (this.vals ?? this.w >= 1000));
  panel = $derived<Panel | null>(this.panels[this.panels.length - 1] ?? null);
  /** What the sidebar shows, or null when it's collapsed or shows something that has no tab. */
  tab = $derived<Tab | null>(this.panel ? tabOf(this.panel) : this.valsOn ? 'values' : null);
  /** The call that the sidebar is about when nothing was opened in it. */
  about = $derived(this.view === 'calls' && this.sel >= 0 ? this.sel : this.act);
  /** For every call: whether it or a caller of it is hidden. */
  gone = $derived.by(() => { const g: boolean[] = [], M = this.M; M?.order.forEach((i) => { const u = M.T.nodes[i].up; g[i] = (u >= 0 && g[u]) || this.hidden(i); }); return g; });
  /** The calls that j and k step through. */
  line = $derived.by(() => { const M = this.M, g = this.gone; return M ? M.order.filter((i) => !g[i] && (this.setup || !M.setup[i])) : []; });
  chain = $derived(this.M ? this.M.chain(this.act) : []);
  rows = $derived.by<Row[]>(() => (this.M && this.view === 'read' ? build(this) : []));
  layout = $derived(this.M ? this.M.layout(this.gone) : { bars: [], rows: 0, from: 0, to: 1 });
  /** Every function that can be hidden, for the list. */
  names = $derived.by(() => {
    const M = this.M, o = new Map<string, { name: string; n: number; off: boolean }>();
    M?.order.forEach((i) => { if (i === M.main || (M.setup[i] && !this.setup)) return; const k = M.full(i), e = o.get(k) || { name: k, n: 0, off: false }; e.n++; e.off ||= this.off(i); o.set(k, e); });
    return [...o.values()].sort((a, b) => +b.off - +a.off || b.n - a.n);
  });
  offs = $derived(this.names.filter((e) => e.off).length);

  constructor() {
    const ui = load(UI); this.theme = ui.theme || 'system'; this.editor = ui.editor || ''; this.sizes = ui.sizes || {};
    if (given && 'review' in given) this.review = new Desk(this, given); else if (given && 'changes' in given) this.walk = new Walk(this, given); else if (given) this.begin(new Model(given));
  }
  /** Starts to read a trace, with nothing opened yet. */
  begin(M: Model) {
    const T = M.T; this.M = M;
    this.open = {}; this.iter = {}; this.all = {}; this.unf = {}; this.shut = {}; this.folded = {}; this.panels = []; this.opened = []; this.peek = {}; this.spot = null; this.hits = [];
    this.q = ''; this.hit = -1; this.sel = -1; this.setup = false; this.reveal = false; this.step = 0; this.hid = load('codetrace:' + T.title);
    const first = M.notes.story[0]; this.view = first ? 'story' : 'read'; this.act = first ? first.show[0].call : M.main;
  }
  /** Keeps the theme, the editor and the sizes in this browser. */
  keepUi() { save(UI, { theme: this.theme, editor: this.editor, sizes: this.sizes }); }
  resize(k: string, px: number) { this.sizes = { ...this.sizes, [k]: Math.round(px) }; this.keepUi(); }
  private after(k: string, ms: number, f: () => void) { clearTimeout(this.timers[k]); this.timers[k] = setTimeout(f, ms); }

  // ---- hiding
  /** Whether a call is one to hide, even while it's shown by `peek` or `reveal`. */
  off(i: number, M = this.M!) { const name = M.full(i), u = this.hid[name]; return i !== M.main && (u !== undefined ? u : !M.keep[i] && M.hides.has(M.T.nodes[i].fn)); }
  /** As `gone`, for any run of a finding. */
  goneIn(M: Model): boolean[] { if (M === this.M) return this.gone; const g: boolean[] = []; for (const i of M.order) { const u = M.T.nodes[i].up; g[i] = (u >= 0 && g[u]) || (!this.reveal && this.off(i, M)); } return g; }
  hidden(i: number) { return !this.reveal && !this.peek[i] && this.off(i); }
  /** Changes what is hidden, and keeps the text that is on screen where it is. */
  private async veil(change: () => void, i?: number) {
    const was = this.reader?.place(i); change(); save('codetrace:' + this.M!.T.title, this.hid);
    const N = this.M!.T.nodes; let a = this.act; while (this.gone[a] && N[a].up >= 0) a = N[a].up; this.act = this.gone[a] ? this.M!.main : a;
    await tick(); if (was) this.reader?.restore(was);
  }
  hideFn(name: string, on: boolean, i?: number) {
    return this.veil(() => { const peek = { ...this.peek }; for (const j in peek) if (this.M!.full(+j) === name) delete peek[j]; this.peek = peek; this.hid = { ...this.hid, [name]: on }; if (on) this.reveal = false; }, i);
  }
  /** Hides the function of a call, or a hidden call that was opened again. */
  hideCall(i: number) {
    if (i === this.M!.main) return;
    if (this.off(i)) return this.veil(() => { const peek = { ...this.peek }; delete peek[i]; this.peek = peek; this.reveal = false; }, i);
    return this.hideFn(this.M!.full(i), true, i);
  }
  peekAt(calls: number[]) { const peek = { ...this.peek }; calls.forEach((k) => (peek[k] = true)); this.peek = peek; }
  toggleReveal() { return this.veil(() => { this.reveal = !this.reveal; this.peek = {}; }); }
  resetHidden() { return this.veil(() => { this.hid = {}; this.peek = {}; }); }

  // ---- reading
  isOpen(i: number) {
    const M = this.M!; if (this.open[i] !== undefined) return this.open[i];
    if (this.folded[M.pkg(i)]) return false;
    return (!M.same[i] || M.byCall[i].length > 0) && (M.T.nodes[i].up >= 0 || i === M.main);
  }
  /** Changes which rows there are, and keeps the text that is on screen where it is. */
  private async steady(change: () => void) {
    const was = this.reader?.place(); change();
    // The current call may have gone into one that is closed now, or with the setup.
    const M = this.M!; if (this.view === 'read') this.act = M.setup[this.act] && !this.setup ? M.main : (M.chain(this.act).find((u) => !this.isOpen(u)) ?? this.act);
    await tick(); if (was) this.reader?.restore(was);
  }
  toggleNotes() { return this.steady(() => { this.notes = !this.notes; }); }
  toggleSetup() { return this.steady(() => { this.setup = !this.setup; }); }
  toggle(i: number) { const on = !this.isOpen(i); this.act = i; this.open = { ...this.open, [i]: on }; if (on) { this.fresh = i; this.after('fresh', 400, () => (this.fresh = -1)); } }
  do(a: Act) {
    if (a.do === 'unfold') this.unf = { ...this.unf, [a.key]: a.on };
    else if (a.do === 'all') this.all = { ...this.all, [a.key]: a.on };
    else if (a.do === 'setup') this.setup = !this.setup;
    else if (!this.skip) void this.steady(() => { this.skip = true; });
  }
  turn(r: Turn) { this.iter = { ...this.iter, [r.key]: r.to }; }
  toggleSkip() { return this.steady(() => { this.skip = !this.skip; this.unf = {}; }); }
  foldPkg(pkg: string) {
    const M = this.M!, open = { ...this.open }; for (const j in open) if (M.pkg(+j) === pkg) delete open[j];
    return this.steady(() => { this.open = open; this.folded = { ...this.folded, [pkg]: !this.folded[pkg] }; });
  }
  /** Opens a call in Read, with everything on the way to it, and scrolls to it or to one of its lines. */
  go(i: number, line?: number | 'ret', q?: number) { return nav.visit(() => this.jump(i, line, q)); }
  private async jump(i: number, line?: number | 'ret', q?: number) {
    const M = this.M!, near = this.view === 'read';
    this.reach(i, typeof line === 'number' ? line : undefined, q); this.view = 'read'; this.spot = line ? { i, line, q } : null;
    const to = this.rowKey(i, line, q); this.flash = to; this.after('flash', 1800, () => (this.flash = ''));
    await tick(); if (this.M === M) this.reader?.jump(to, near);
  }
  private rowKey(i: number, line?: number | 'ret', q?: number) { return this.rows[rowFor(this.rows, i, line, q)]?.key ?? ''; }
  /** The line of the current call that the last jump went to. */
  get jumped() { return this.spot?.i === this.act ? this.spot.line : undefined; }
  private get when() { return this.spot?.i === this.act ? this.spot.q : undefined; }
  /** The same for the address: a line, and when it ran if that matters. */
  get place() { return [this.jumped, this.when].filter(Boolean).join('.'); }
  /** Puts the current call, or the line that was jumped to, on the screen. */
  scroll() { this.reader?.jump(this.rowKey(this.act, this.jumped, this.when), false); }
  /** What a return needs besides the address. */
  kept() { return { iter: this.iter, peek: this.peek, open: this.open, all: this.all, unf: this.unf, shut: this.shut, vals: this.vals, setup: this.setup, skip: this.skip }; }
  /** Shows a place from the address. What makes no sense in this trace becomes its first page. */
  recall(view: string, n: number, line: number | 'ret' | undefined, panels: string[], saved: (name: string) => unknown, q?: number) {
    const M = this.M!, st = M.notes.story, was = saved('viewer') as ReturnType<Viewer['kept']> | undefined, call = n >= 0 && n < M.T.nodes.length; this.flash = ''; this.palette = false;
    if (was && this.vals === null) this.vals = was.vals;
    // After a reload, or from the other run of a finding, nothing is opened. Else what was opened since stays open.
    if (was && ![this.open, this.all, this.unf, this.shut].some((o) => Object.keys(o).length)) { this.open = was.open; this.all = was.all; this.unf = was.unf; this.shut = was.shut; this.setup ||= was.setup; this.skip ||= was.skip; }
    if (view === 'read' && call) {
      if (was) this.peek = was.peek; this.reach(n, typeof line === 'number' ? line : undefined, q); if (was) this.iter = was.iter;
      this.view = 'read'; this.spot = line === 'ret' || (line && line <= M.raw(M.fn(n).file).length) ? { i: n, line, q } : null;
    } else if (view === 'calls' && call) { this.view = 'calls'; this.sel = this.act = n; }
    else if (view === 'story' && n > 0 && n <= st.length) this.tell(n - 1);
    else if (this.review) this.view = 'finding';
    else if (st.length) this.tell(0);
    else { this.view = 'read'; this.act = M.main; this.spot = null; }
    this.panels = (saved(PRIVATE) as Panel[] | undefined) ?? panels.map((s) => readPanel(M, s)).filter((p) => p !== null);
  }
  /** Makes a call the current one, and opens everything on the way to it, also to the round in which a line of it ran at `q`. */
  private reach(i: number, line?: number, q?: number) {
    const M = this.M!, T = M.T, open = { ...this.open }, all = { ...this.all }, iter = { ...this.iter }, peek = { ...this.peek };
    for (const u of M.chain(i)) { if (!this.isOpen(u)) open[u] = true; if (this.off(u)) peek[u] = true; }
    // Turn every loop on the way to the round that holds this call, or in it event q of a line of its own.
    const turn = (up: number, line: number, q: number, head = 1) => { // with a head of 0 also when the line is that of the loop itself
      const p = T.nodes[up]; let lo = p.from, hi = p.to + 1;
      for (const l of T.loops.filter((x) => x.fn === p.fn && line >= (head ? x.body + 1 : x.line) && line <= x.end).sort((a, b) => a.line - b.line)) {
        const h = p.segs.filter((x) => x[0] === l.seg && x[1] >= lo && x[1] < hi).map((x) => x[1]); let k = 0; while (k + 1 < h.length && h[k + 1] <= q) k++;
        if (!h.length) break; const key = up + ':' + l.line + ':' + lo; if ((iter[key] || 0) !== k) iter[key] = k; lo = h[k]; hi = h[k + 1] ?? hi;
      }
    };
    if (line && q !== undefined) turn(i, line, q, 0);
    for (let u = i; T.nodes[u].up >= 0; u = T.nodes[u].up) {
      const n = T.nodes[u]; if (this.M!.kids[n.up].filter((k) => T.nodes[k].line === n.line).length > 5) all[n.up + ':' + n.line] = true;
      turn(n.up, n.line!, n.at);
    }
    // Only what changed, so that most jumps leave the rows as they are.
    const same = (a: object, b: object) => { const x = a as Record<string, unknown>, y = b as Record<string, unknown>, k = Object.keys(y); return k.length === Object.keys(x).length && k.every((j) => x[j] === y[j]); };
    if (!same(this.open, open)) this.open = open; if (!same(this.all, all)) this.all = all; if (!same(this.iter, iter)) this.iter = iter; if (!same(this.peek, peek)) this.peek = peek;
    this.act = i; if (M.setup[i]) this.setup = true;
  }
  move(d: number) { const l = this.line; if (l.length) return this.go(l[Math.min(l.length - 1, Math.max(0, l.indexOf(this.act) + d))]); }
  toRead() { return this.go(this.view === 'calls' && this.sel >= 0 ? this.sel : this.act); }
  toCalls() { nav.visit(() => { this.sel = this.act; this.view = 'calls'; this.panels = []; }); }
  /** Picks a call in the call tree and shows its code beside it, or keeps the list of calls there, which follows it. */
  look(i: number) { const f = this.M!.fn(i); nav.visit(() => { this.sel = i; if (this.tab !== 'calls') this.panels = [{ file: f.file, line: f.line }]; }); }
  toStep(k: number) { nav.visit(() => this.tell(k)); }
  /** The reader scrolled to a step: it's the current one now, without a visit. */
  see(k: number) { const s = this.M!.notes.story[k]; if (!s || k === this.step) return; this.review?.enter(s.show[0].in); this.step = k; this.act = s.show[0].call; }
  /** Back to the story, where it was left. From within, to the start of the step. */
  toStory() { if (this.view === 'story') return this.toStep(this.step); const at = 'story.' + (this.step + 1); nav.returnTo((get, now) => get('at') === at && (now('finding') ? get('finding') === now('finding') : get('t') === now('t')), () => this.tell(this.step)); }
  private tell(k: number) { const st = this.M!.notes.story; if (!st.length) return; k = Math.max(0, Math.min(st.length - 1, k)); this.review?.enter(st[k].show[0].in); this.step = k; this.told++; this.act = st[this.step].show[0].call; this.panels = []; this.view = 'story'; }

  // ---- finding
  private hay: string[] = []; private hayOf: Model | null = null;
  /** Calls whose name, arguments, results or variables hold the text, names first. */
  find(q: string): number[] {
    const M = this.M!; q = q.trim().toLowerCase(); if (!q) return [];
    if (this.hayOf !== M) { this.hayOf = M; this.hay = M.T.nodes.map((n, i) => [M.label(i), M.args(i, 9999), M.outs(i, 9999), n.threw || '', ...n.vals.flatMap((v) => v.v)].join(' ').toLowerCase()); }
    const by = M.order.filter((i) => this.hay[i].includes(q)), named = (i: number) => M.label(i).toLowerCase().includes(q);
    return [...by.filter(named), ...by.filter((i) => !named(i))];
  }
  /** Remembers what was searched for, so n and N go on from there. */
  pick(q: string, hits: number[], i: number) { this.q = q; this.hits = hits; this.hit = hits.indexOf(i); return this.go(i); }
  nextHit(d: number) { const n = this.hits.length; if (!n) return; this.hit = (this.hit + d + n) % n; return this.go(this.hits[this.hit]); }
  clearHits() { this.q = ''; this.hits = []; this.hit = -1; }

  // ---- the panel
  show(p: Panel) { nav.visit(() => { if (!this.panels.length) this.opener = document.activeElement; this.panels = [...this.panels, p]; }); }
  /** The definition of a name, in the run where it was pressed. */
  def(k: number, M = this.M!) { nav.visit(() => { if (M !== this.M) this.review?.enter(M === this.review.model() ? '' : 'after'); this.show(defPanel(M, k)); }); }
  /** The function of a call in its file, in the run that the call is of. At another line, if what the reader sees of it doesn't have its start. */
  code(i: number, M = this.M!, line = M.fn(i).line) { nav.visit(() => { if (M !== this.M) this.review?.enter(M === this.review.model() ? '' : 'after'); this.show({ file: M.fn(i).file, line }); }); }
  showHidden() { if (this.panel && 'hiding' in this.panel) this.drop(); else this.show({ hiding: true }); }
  panelBack() { this.drop(this.panels.slice(0, -1)); }
  private drop(to: Panel[] = []) { nav.visit(() => { this.panels = to; }, { undo: 'panel' }); }
  /** Closes the panel, and gives the focus back to what opened it. */
  async panelClose() {
    const el = document.activeElement, mine = !el || el === document.body || !!el.closest('aside'), to = this.panels.length ? this.opener : null; this.opener = null;
    if (this.panels.length) this.drop(); else this.vals = false;
    await tick(); if (!mine) return;
    if (to instanceof HTMLElement && to.isConnected && to !== document.body) to.focus({ preventScroll: true }); else this.reader?.focus?.();
  }
  /** Leaves only the tabs of the sidebar. */
  collapse() { if (this.view === 'read') this.vals = false; return this.panelClose(); }
  /** Shows a tab of the sidebar, or collapses it when it's the one that shows. */
  toTab(t: Tab) {
    if (this.tab === t) return this.collapse();
    if (t === 'values') { this.vals = true; return this.drop(); }
    nav.visit(() => {
      if (!this.panels.length) this.opener = document.activeElement;
      if (t === 'hiding') this.panels = [{ hiding: true }];
      else if (t === 'calls') this.panels = [{ calls: true }];
      else if (t === 'objects') this.panels = [{ objects: true }];
      else if (this.opened.length) this.panels = this.opened;
      // Nobody opened this one, so the tab doesn't come back to it from another call.
      else { const f = this.M!.fn(this.about); this.panels = [{ file: f.file, line: f.line }]; this.opened = []; }
    });
  }
  flipVals() { this.vals = this.panels.length ? true : !this.valsOn; this.drop(); }
  /** `copied` holds the id for a moment, so the button can say so. */
  async copy(id: string, text: string) {
    try { await navigator.clipboard.writeText(text); this.copied = id; this.after('copied', 1600, () => (this.copied = '')); } catch { this.show({ name: 'Copy this', text }); }
  }
  /** Copies a prompt about the current call or step, for any agent that can run codetrace. */
  ask() {
    const M = this.M!, T = M.T, x = M.notes.story[this.step];
    return this.copy('ask', this.view === 'story' ? `In ${T.title}, I'm at step ${this.step + 1} of the story, "${x.title}". It shows ${x.show.map((w) => `call #${w.call} (${M.full(w.call)}, lines ${w.from} to ${w.to}${w.in ? ', in the run with the fix, option' + this.review?.from(w.in) : ''})`).join(', ')}. Run "codetrace show ID${this.review?.from('') ?? ''}" to see what a call did, then answer: `
      : `In ${T.title}, look at call #${this.act} (${M.label(this.act)}). Run "codetrace show ${this.act}${this.review?.from() ?? this.walk?.from() ?? ''}" to see what it did, then answer: `);
  }

  // ---- notes
  /** Turns note text with {placeholders} into words and recorded values that lead to where they were recorded. */
  parts(n: { text: string; evidence?: Evidence[] }): Part[] {
    return n.text.split(/\{([^{}]+)\}/).map((t, i, all) => {
      if (i % 2 === 0) return { t };
      const e = (n.evidence || []).find((x) => (x.as || x.name) === t); if (!e) return { t: '{' + t + '}' };
      // An empty text would leave a gap in the sentence, unless its author has quotes around it.
      return { t: '', v: bare(e.value) || (all[i - 1].endsWith('"') ? '' : '""'), go: () => nav.visit(() => { this.review?.enter(e.in); void this.go(e.call, /^return|^after |^threw/.test(e.name || '') ? 'ret' : e.line || this.M!.fn(e.call).line); }) };
    });
  }
  words(n: { text: string; evidence?: Evidence[] }) { return this.parts(n).map((x) => x.t + (x.v || '')).join(''); }

  /** Single keys, unless the reader is typing or a dialog is open. */
  key(e: KeyboardEvent) {
    if (!this.palette && enlarge.key(e)) return;
    if (this.review?.closed || this.walk?.closed) return; // the overview has keys of its own
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { if (!this.M) return; e.preventDefault(); this.palette = !this.palette; return; }
    const el = e.target as HTMLElement | null;
    if (e.key === 'Escape' && !this.palette && !e.defaultPrevented && !el?.closest?.('[role=dialog]:not([data-enlarged]),[role=menu]') && (this.panels.length || (this.valsOn && this.w < 900))) { e.preventDefault(); void this.panelClose(); return; }
    if (!this.M || this.palette || e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || /INPUT|SELECT|TEXTAREA/.test(el?.tagName || '') || el?.closest?.('[role=dialog]:not([data-enlarged]),[role=menu],[role=separator]')) return;
    if (e.key === '/') { e.preventDefault(); this.palette = true; return; }
    if (this.review?.key(e.key) || this.walk?.key(e.key)) { e.preventDefault(); return; }
    if (e.key === 'n') return void nav.visit(() => this.nextHit(1), { step: 'hit' });
    if (e.key === 'N') return void nav.visit(() => this.nextHit(-1), { step: 'hit' });
    if (this.view === 'story') { const d = ({ ArrowRight: 1, j: 1, ArrowLeft: -1, k: -1 } as Record<string, number>)[e.key]; if (d) { e.preventDefault(); nav.visit(() => this.toStep(this.step + d), { step: 'story' }); } return; }
    if (this.view !== 'read') return;
    if (e.key === 'j' || e.key === 'k') void nav.visit(() => this.move(e.key === 'j' ? 1 : -1), { step: 'call' }); else if (e.key === 'b') nav.back(); else if (e.key === 'v') this.flipVals(); else if (e.key === 'h') this.hideCall(this.act);
  }
}
export const viewer = new Viewer();

// What the address has of all this: the view with its call, line or step, what the side panel shows, and which trace they're about.
nav.part({
  read() {
    const v = viewer, M = v.M; if (!M || v.review?.closed || v.walk?.closed) return {};
    const { act, view, panels } = v, line = v.place;
    const at = view === 'story' ? `story.${v.step + 1}` : view === 'read' ? `read.${act}` + (line ? '.' + line : '') : view === 'calls' ? `calls.${v.sel < 0 ? act : v.sel}` : '';
    return { at, panel: panels.slice(-5).map((p) => sayPanel(M, p)).filter(Boolean).join('_'), t: mark(M).id };
  },
  write(get, saved) {
    const v = viewer, M = v.M; if (!M || v.review?.closed || v.walk?.closed) return;
    // Without a mark the address was made for this trace just now, by the map of codetrace serve.
    const same = !get('t') || get('t') === mark(M).id, [view, n, line, q] = same ? get('at').split('.') : [''];
    v.recall(view, /^\d+$/.test(n) ? +n : -1, line === 'ret' ? line : +line || undefined, same ? get('panel').split('_') : [], saved, +q || undefined);
    return () => { if (v.view === 'read' && !saved('read')) v.scroll(); };
  },
});
nav.keep('viewer', { save: () => viewer.kept() });
nav.keep(PRIVATE, { save: () => viewer.panels });
