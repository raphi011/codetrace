import { tick } from 'svelte';
import { Model } from './model';
import { build, type Act, type Row, type Turn } from './rows';
import type { Evidence, Trace } from './types';
import { bare } from './values';

export type View = 'story' | 'read' | 'calls';
export type Theme = 'system' | 'light' | 'dark';
/** What the side panel shows. With none open it follows the current call. */
export type Panel = { file: string; line: number; sig?: string } | { name: string; sig: string; url: string } | { name: string; value: string } | { name: string; text: string } | { hiding: true };
export interface Part { t: string; v?: string; go?: () => void }
/** The Read view registers itself here, so a jump can scroll it. */
export interface Reader {
  jump(at: string, i: number, near: boolean): void;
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

/** The state of the page, and everything a reader can do to it. */
export class Viewer {
  M = $state.raw<Model | null>(null);
  error = $state('');
  view = $state<View>('read');
  /** The current call, and the one picked in the call tree. */
  act = $state(0); sel = $state(-1);
  step = $state(0); detour = $state(false);
  open = $state.raw<Record<number, boolean>>({}); folded = $state.raw<Record<string, boolean>>({}); iter = $state.raw<Record<string, number>>({});
  all = $state.raw<Record<string, boolean>>({}); unf = $state.raw<Record<string, boolean>>({}); shut = $state.raw<Record<number, boolean>>({});
  notes = $state(true); skip = $state(false); setup = $state(false); reveal = $state(false);
  hid = $state.raw<Record<string, boolean>>({}); peek = $state.raw<Record<number, boolean>>({});
  panels = $state.raw<Panel[]>([]); vals = $state<boolean | null>(null);
  /** The row a jump went to, as in Row.at, for a moment. */
  flash = $state('');
  /** The call that was just expanded, for a moment: its rows slide in. */
  fresh = $state(-1);
  /** A package lit up in the timeline while the pointer is on it, and the call under the pointer. */
  lit = $state<string | null>(null); hover = $state(-1);
  copied = $state(''); palette = $state(false);
  q = $state(''); hits = $state.raw<number[]>([]); hit = $state(-1);
  /** Where the reader jumped from. */
  trail = $state.raw<{ i: number; place: Place; iter: Record<string, number> }[]>([]);
  w = $state(1320);
  theme = $state<Theme>('system'); night = $state(false); editor = $state<'hx' | 'code' | 'goland'>('hx');
  sizes = $state.raw<Record<string, number>>({});
  reader: Reader | null = null;
  private opener: Element | null = null;
  private timers: Record<string, ReturnType<typeof setTimeout>> = {};

  small = $derived(this.w < 700);
  dark = $derived(this.theme === 'system' ? this.night : this.theme === 'dark');
  valsOn = $derived(this.view === 'read' && (this.vals ?? this.w >= 1000));
  panel = $derived<Panel | null>(this.panels[this.panels.length - 1] ?? null);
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
    const ui = load(UI); this.theme = ui.theme || 'system'; this.editor = ui.editor || 'hx'; this.sizes = ui.sizes || {};
    const t = document.getElementById('trace')?.textContent; if (t && t[0] === '{') this.use(JSON.parse(t));
  }
  use(T: Trace) {
    const M = new Model(T); this.M = M;
    this.open = {}; this.iter = {}; this.all = {}; this.unf = {}; this.shut = {}; this.folded = {}; this.panels = []; this.peek = {}; this.trail = []; this.hits = [];
    this.error = ''; this.q = ''; this.hit = -1; this.sel = -1; this.setup = false; this.reveal = false; this.detour = false; this.step = 0; this.hid = load('codetrace:' + T.title);
    const first = M.notes.story[0]; this.view = first ? 'story' : 'read'; this.act = first ? first.show[0].call : M.main;
  }
  async read(f: File) {
    try { const d = JSON.parse(await f.text()); if (![1, 2].includes(d.version) || !Array.isArray(d.nodes) || !d.nodes.length) throw 0; this.use(d); }
    catch { this.error = `${f.name} isn't a trace this viewer can read. Record one with codetrace record.`; }
  }
  /** Keeps the theme, the editor and the sizes in this browser. */
  keepUi() { save(UI, { theme: this.theme, editor: this.editor, sizes: this.sizes }); }
  resize(k: string, px: number) { this.sizes = { ...this.sizes, [k]: Math.round(px) }; this.keepUi(); }
  private after(k: string, ms: number, f: () => void) { clearTimeout(this.timers[k]); this.timers[k] = setTimeout(f, ms); }

  // ---- hiding
  private suggested(name: string) { return this.M!.notes.hide.some((h) => h === name || (h.endsWith('.*') && name.startsWith(h.slice(0, -1)))); }
  /** Whether a call is one to hide, even while it's shown by `peek` or `reveal`. */
  off(i: number) { const M = this.M!, name = M.full(i), u = this.hid[name]; return i !== M.main && (u !== undefined ? u : !M.keep[i] && this.suggested(name)); }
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
  async go(i: number, line?: number | 'ret', remember = true) {
    const M = this.M!, T = M.T, open = { ...this.open }, all = { ...this.all }, iter = { ...this.iter }, peek = { ...this.peek };
    for (const u of M.chain(i)) { if (!this.isOpen(u)) open[u] = true; if (this.off(u)) peek[u] = true; }
    // Turn every loop on the way to the round that holds this call.
    for (let u = i; T.nodes[u].up >= 0; u = T.nodes[u].up) {
      const n = T.nodes[u], p = T.nodes[n.up]; let lo = p.from, hi = p.to + 1; if (this.M!.kids[n.up].filter((k) => T.nodes[k].line === n.line).length > 5) all[n.up + ':' + n.line] = true;
      for (const l of T.loops.filter((x) => x.fn === p.fn && n.line! > x.body && n.line! < x.end).sort((a, b) => a.line - b.line)) {
        const h = p.segs.filter((x) => x[0] === l.seg && x[1] >= lo && x[1] < hi).map((x) => x[1]); let k = 0; while (k + 1 < h.length && h[k + 1] <= n.at) k++;
        if (!h.length) break; const key = n.up + ':' + l.line + ':' + lo; if ((iter[key] || 0) !== k) iter[key] = k; lo = h[k]; hi = h[k + 1] ?? hi;
      }
    }
    if (remember && this.view === 'read' && this.act !== i) this.trail = [...this.trail.slice(-49), { i: this.act, place: this.reader?.place().slice(0, 300) ?? [], iter: this.iter }];
    const near = this.view === 'read'; if (this.view === 'story') this.detour = true;
    // Only what changed, so that most jumps leave the rows as they are.
    const same = (a: object, b: object) => { const x = a as Record<string, unknown>, y = b as Record<string, unknown>, k = Object.keys(y); return k.length === Object.keys(x).length && k.every((j) => x[j] === y[j]); };
    if (!same(this.open, open)) this.open = open; if (!same(this.all, all)) this.all = all; if (!same(this.iter, iter)) this.iter = iter; if (!same(this.peek, peek)) this.peek = peek;
    this.view = 'read'; this.act = i; if (M.setup[i]) this.setup = true;
    const at = i + ':' + (line || 'head'); this.flash = at; this.after('flash', 1800, () => (this.flash = ''));
    await tick(); this.reader?.jump(at, i, near);
  }
  /** Goes back to exactly where the last jump started. */
  async back() {
    const was = this.trail[this.trail.length - 1]; if (!was) return;
    this.trail = this.trail.slice(0, -1); this.iter = was.iter; this.act = was.i; this.flash = '';
    await tick(); this.reader?.restore(was.place);
  }
  move(d: number) { const l = this.line; if (l.length) return this.go(l[Math.min(l.length - 1, Math.max(0, l.indexOf(this.act) + d))], undefined, false); }
  toRead() { return this.go(this.view === 'calls' && this.sel >= 0 ? this.sel : this.act, undefined, false); }
  toCalls() { this.sel = this.act; this.view = 'calls'; this.panels = []; }
  toStep(k: number) { const st = this.M!.notes.story; if (!st.length) return; this.step = Math.max(0, Math.min(st.length - 1, k)); this.act = st[this.step].show[0].call; this.panels = []; this.detour = false; this.view = 'story'; }

  // ---- finding
  private hay: string[] = []; private hayOf: Model | null = null;
  /** Calls whose name, arguments, results or variables hold the text, names first. */
  find(q: string): number[] {
    const M = this.M!; q = q.trim().toLowerCase(); if (!q) return [];
    if (this.hayOf !== M) { this.hayOf = M; this.hay = M.T.nodes.map((n, i) => [M.label(i), M.args(i, 9999), M.outs(i, 9999), ...n.vals.flatMap((v) => v.v)].join(' ').toLowerCase()); }
    const by = M.order.filter((i) => this.hay[i].includes(q)), named = (i: number) => M.label(i).toLowerCase().includes(q);
    return [...by.filter(named), ...by.filter((i) => !named(i))];
  }
  /** Remembers what was searched for, so n and N go on from there. */
  pick(q: string, hits: number[], i: number) { this.q = q; this.hits = hits; this.hit = hits.indexOf(i); return this.go(i); }
  nextHit(d: number) { const n = this.hits.length; if (!n) return; this.hit = (this.hit + d + n) % n; return this.go(this.hits[this.hit]); }
  clearHits() { this.q = ''; this.hits = []; this.hit = -1; }

  // ---- the panel
  show(p: Panel) { if (!this.panels.length) this.opener = document.activeElement; this.panels = [...this.panels, p]; }
  def(k: number) { const d = this.M!.T.defs[k]; if (d.file) this.show({ file: d.file, line: d.line!, sig: d.sig }); else this.show({ name: d.sig.split(' ').slice(0, 2).join(' '), sig: d.sig, url: d.url || '' }); }
  showHidden() { if (this.panel && 'hiding' in this.panel) this.panels = []; else this.show({ hiding: true }); }
  panelBack() { this.panels = this.panels.slice(0, -1); }
  /** Closes the panel, and gives the focus back to what opened it. */
  async panelClose() {
    const el = document.activeElement, mine = !el || el === document.body || !!el.closest('aside'), to = this.panels.length ? this.opener : null; this.opener = null;
    if (this.panels.length) this.panels = []; else this.vals = false;
    await tick(); if (!mine) return;
    if (to instanceof HTMLElement && to.isConnected && to !== document.body) to.focus({ preventScroll: true }); else this.reader?.focus?.();
  }
  flipVals() { this.vals = this.panels.length ? true : !this.valsOn; this.panels = []; }
  command(p: { file: string; line: number }) { const at = `${this.M!.T.root}/${p.file}`; return { hx: `hx ${at}:${p.line}`, code: `code -g ${at}:${p.line}`, goland: `goland --line ${p.line} ${at}` }[this.editor]; }
  /** `copied` holds the id for a moment, so the button can say so. */
  async copy(id: string, text: string) {
    try { await navigator.clipboard.writeText(text); this.copied = id; this.after('copied', 1600, () => (this.copied = '')); } catch { this.show({ name: 'Copy this', text }); }
  }
  /** Copies a prompt about the current call or step for Claude Code. */
  ask() {
    const M = this.M!, T = M.T, x = M.notes.story[this.step];
    return this.copy('ask', this.view === 'story' ? `In ${T.title}, I'm at step ${this.step + 1} of the story, "${x.title}". It shows ${x.show.map((w) => `call #${w.call} (${M.full(w.call)}, lines ${w.from} to ${w.to})`).join(', ')}. Run "codetrace show ID" to see what a call did, then answer: `
      : `In ${T.title}, look at call #${this.act} (${M.label(this.act)}). Run "codetrace show ${this.act}" to see what it did, then answer: `);
  }

  // ---- notes
  /** Turns note text with {placeholders} into words and recorded values that lead to where they were recorded. */
  parts(n: { text: string; evidence?: Evidence[] }): Part[] {
    return n.text.split(/\{([^{}]+)\}/).map((t, i) => {
      if (i % 2 === 0) return { t };
      const e = (n.evidence || []).find((x) => (x.as || x.name) === t); if (!e) return { t: '{' + t + '}' };
      return { t: '', v: bare(e.value), go: () => void this.go(e.call, /^return|^after /.test(e.name || '') ? 'ret' : e.line || this.M!.fn(e.call).line) };
    });
  }
  words(n: { text: string; evidence?: Evidence[] }) { return this.parts(n).map((x) => x.t + (x.v || '')).join(''); }

  /** Single keys, unless the reader is typing or a dialog is open. */
  key(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { if (!this.M) return; e.preventDefault(); this.palette = !this.palette; return; }
    const el = e.target as HTMLElement | null;
    if (e.key === 'Escape' && !this.palette && !e.defaultPrevented && !el?.closest?.('[role=dialog],[role=menu]') && (this.panels.length || (this.valsOn && this.w < 900))) { e.preventDefault(); void this.panelClose(); return; }
    if (!this.M || this.palette || e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || /INPUT|SELECT|TEXTAREA/.test(el?.tagName || '') || el?.closest?.('[role=dialog],[role=menu],[role=separator]')) return;
    if (e.key === '/') { e.preventDefault(); this.palette = true; return; }
    if (e.key === 'n') return void this.nextHit(1);
    if (e.key === 'N') return void this.nextHit(-1);
    if (this.view === 'story') { const d = ({ ArrowRight: 1, j: 1, ArrowLeft: -1, k: -1 } as Record<string, number>)[e.key]; if (d) { e.preventDefault(); this.toStep(this.step + d); } return; }
    if (this.view !== 'read') return;
    if (e.key === 'j') this.move(1); else if (e.key === 'k') this.move(-1); else if (e.key === 'b') this.back(); else if (e.key === 'v') this.flipVals(); else if (e.key === 'h') this.hideCall(this.act);
  }
}
export const viewer = new Viewer();
