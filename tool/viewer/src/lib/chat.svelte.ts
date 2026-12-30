import { tick } from 'svelte';
import * as from from './context';
import type { At, Ctx, Line } from './context';
import type { Editor, Place } from './editors.svelte';
import { enlarge } from './enlarge.svelte';
import { nav } from './history.svelte';
import { plain } from './markdown';
import type { Model } from './model';
import { viewer } from './viewer.svelte';

interface Agent { id: string; name: string; limits: string; risky: boolean }
interface Server { key: string; id: string; root: string; agents: Agent[]; trace: string }
export interface Message { id: number; mine: boolean; text: string; agent: string; ctx: Ctx[]; did: string[]; error: string; fresh: boolean; /** Files that aren't what was recorded any more. */ changed: string; /** What of the question the server had no room for. */ cut: string; /** What the question had no room for, by the key of its thing. */ lack: Record<string, string>; /** In a review, the finding and the run it was asked about. */ at: At | null }

const NARROW = 900; // below this the chat covers the page
const GONE = 'codetrace serve is no longer running. Start it again, and open the new address.';
const KEEP = 'codetrace-chat', OFTEN = 100; // ms between two looks at a growing answer
const at = (e: Element): Line => { const d = (e as HTMLElement).dataset; return { file: d.file!, L: +d.line!, call: +(d.call ?? -1), run: d.run ?? viewer.review?.run ?? '' }; };
interface Spot { line: Line; el: Element; pane: Element | null }
/** A line with its place. Rows that scroll away leave the page, so the line has to be read at once. */
const spot = (el?: Element | null): Spot | null => (el ? { line: at(el), el, pane: el.closest('main, aside') } : null);
const same = (a: Line, b: Line) => a.file === b.file && a.L === b.L && a.call === b.call && a.run === b.run;
const kept = () => { try { return JSON.parse(localStorage.getItem(KEEP) || '{}') || {}; } catch { return {}; } };

/** Questions to an agent on this machine. Only codetrace serve can start one, so in a page that is a file `on` is false. The conversation is in memory only. */
class Chat {
  private server = $state.raw<Server | null>(null);
  private first = viewer.review ?? viewer.M; agents: Agent[] = []; root = '';
  /** The server knows only the trace or the review that it was started with. */
  on = $derived(!!this.server && (viewer.review ?? viewer.M) === this.first);
  open = $state(false); agent = $state('');
  text = $state(''); items = $state.raw<Ctx[]>([]);
  said = $state<Message[]>([]); busy = $state(false);
  /** The lines the reader selected, and where to offer them. */
  picked = $state.raw<Line[]>([]); spot = $state.raw<{ x: number; y: number } | null>(null);
  input: HTMLTextAreaElement | null = null;
  /** How far the conversation was scrolled when it was closed, or null at its end. */
  y: number | null = null;
  private session = ''; private run: AbortController | null = null; private n = 0; private opener: Element | null = null;
  /** The things that will be sent, and what of them won't. */
  fits = $derived(from.fit(this.items));
  who = $derived(this.agents.find((a) => a.id === this.agent));

  constructor() {
    try { this.server = JSON.parse(document.getElementById('chat')?.textContent || 'null'); } catch { /* a file */ }
    if (!this.server) return;
    const k = kept(); this.agents = this.server.agents; this.root = this.server.root; this.open = !!k.open;
    this.agent = this.agents.some((a) => a.id === k.agent) ? k.agent : this.agents[0]?.id || '';
    // Where it covers the page, going somewhere closes it, and going back opens it again. Beside the page it isn't part of the way.
    nav.keep('chat', { save: () => (innerWidth < NARROW ? this.open : undefined), restore: (was: boolean) => { if (innerWidth < NARROW) this.open = was; } });
  }
  keep() { try { localStorage.setItem(KEEP, JSON.stringify({ agent: this.agent, open: this.open })); } catch { /* not kept then */ } }
  /** Another agent doesn't know what was said, so it starts anew. */
  choose(id: string) { this.stop(); if (id !== this.agent) this.session = ''; this.agent = id; this.keep(); }
  async show() { if (!this.on) return; if (enlarge.el && !enlarge.el.matches('[data-chat]')) enlarge.close(false); if (!this.open) this.opener = document.activeElement; this.open = true; this.keep(); await tick(); this.input?.focus({ preventScroll: true }); }
  async hide() {
    this.open = false; this.keep(); const to = this.opener; this.opener = null; await tick();
    if (to instanceof HTMLElement && to.isConnected && to !== document.body) to.focus({ preventScroll: true }); else viewer.reader?.focus?.();
  }
  add(...c: (Ctx | null)[]) {
    const now = c.filter((x): x is Ctx => !!x && !this.items.some((y) => y.key === x.key)); this.items = [...this.items, ...now];
    return this.show();
  }
  /** Goes to something on the page. In a small window the chat covers it, so it makes way. */
  visit(go: () => unknown) {
    return nav.visit(() => { if (enlarge.el?.matches('[data-chat]')) enlarge.close(false); if (innerWidth < NARROW) { this.open = false; this.keep(); } return go(); });
  }
  /** Opens a file in an editor of this machine. Resolves to '' or to why it didn't open. */
  edit = async (editor: Editor['id'], at: Place, M: Model, anyway: boolean): Promise<string> => {
    const d = viewer.review;
    try {
      const r = await fetch('/edit/' + this.server!.id, { method: 'POST', headers: this.heads(), body: JSON.stringify({ trace: this.server!.trace, run: d ? from.named({ id: d.id, run: from.runOf(M) }) : '', editor, ...at, anyway }) });
      return r.ok ? '' : plain((await r.text()).trim()) || r.statusText;
    } catch { return GONE; }
  };
  private heads() { return { 'Content-Type': 'application/json', 'X-Codetrace': this.server!.key }; }
  drop(c: Ctx) { this.items = this.items.filter((x) => x !== c); this.input?.focus(); }
  addPicked() { const p = this.picked; this.unpick(); return this.add(...from.code(p)); }
  unpick() { this.picked = []; this.spot = null; this.span = null; this.anchor = null; this.last = null; this.held = false; }

  // ---- selecting lines
  private marks = $derived(new Set(this.picked.map((x) => x.run + ':' + x.call + ':' + x.file + ':' + x.L)));
  marked(file: string, L: number, call: number, M = viewer.M!) { return this.marks.size > 0 && this.marks.has(from.runOf(M) + ':' + call + ':' + file + ':' + L); }
  /** What shift with the arrows moves, where the selection began, and the line it was dragged to last. */
  private span: { a: Line; b: Line; pane: Element | null } | null = null; private anchor: Spot | null = null; private last: Line | null = null; private held = false;
  /** From one line to another, as they follow on the page. The rows far off the screen aren't there, but their lines in the same call are known. */
  private between(from: Spot, to: Spot): Line[] {
    const { line: one, pane, el: a } = from, { line: two, el: b } = to, out = [one];
    if (pane && pane === to.pane && a.isConnected && b.isConnected && same(at(a), one)) { const all = [...pane.querySelectorAll('[data-file]')], x = all.indexOf(a), y = all.indexOf(b); if (x >= 0 && y >= 0) out.push(...all.slice(Math.min(x, y), Math.max(x, y) + 1).map(at)); }
    else if (pane?.matches('main') && pane === to.pane && viewer.view === 'read') {
      const M = viewer.M!, all = viewer.rows.flatMap((r) => (r.t === 'code' && !r.blank && !r.after ? [{ file: M.fn(r.i).file, L: r.L, call: r.i, run: one.run }] : [])), x = all.findIndex((r) => same(r, one)), y = all.findIndex((r) => same(r, two));
      if (x >= 0 && y >= 0) out.push(...all.slice(Math.min(x, y), Math.max(x, y) + 1));
    }
    if (one.file === two.file && one.call === two.call && one.run === two.run) for (let L = Math.min(one.L, two.L); L <= Math.max(one.L, two.L); L++) out.push({ ...one, L });
    return out;
  }
  private select(from: Spot, to: Spot) {
    const a = from.line, b = to.line; this.last = b; this.picked = same(a, b) ? [a] : this.between(from, to);
    this.span = a.file === b.file && a.call === b.call && a.run === b.run ? { a, b, pane: from.pane } : null;
  }
  /** Only the numbers select lines: a click takes one, a drag or shift all from the first to there. */
  press(e: PointerEvent) {
    const t = e.target as Element; if (e.button || t.closest('[data-pick]')) return;
    const to = t.closest('[data-no]') ? spot(t.closest('[data-file]')) : null;
    if (to) { if (!e.shiftKey || !this.anchor || this.anchor.pane !== to.pane) this.anchor = to; this.held = true; this.spot = null; this.select(this.anchor, to); return; }
    // Scrolling to the other end keeps the first one.
    if (t.clientWidth && (e.offsetX >= t.clientWidth || e.offsetY >= t.clientHeight)) return;
    if (this.picked.length) this.unpick();
  }
  drag(e: PointerEvent) {
    const a = this.anchor; if (!this.held || !a) return;
    let b = spot(document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-file]'));
    // Beside the lines or outside the window: the line at that height.
    if (a.pane && b?.pane !== a.pane) {
      const far = (x: Element) => { const y = x.getBoundingClientRect(); return Math.max(0, y.top - e.clientY, e.clientY - y.bottom); }, box = a.pane.getBoundingClientRect();
      const seen = [...a.pane.querySelectorAll('[data-file]')].filter((x) => { const y = x.getBoundingClientRect(); return y.bottom > box.top && y.top < box.bottom; });
      b = spot(seen.sort((x, y) => far(x) - far(y))[0]);
    }
    if (b && !(this.last && same(this.last, b.line))) this.select(a, b);
  }
  release(e: PointerEvent) { if (!this.held) return; this.drag(e); this.held = false; this.spot = { x: e.clientX, y: e.clientY }; }
  /** The touch became a scroll. */
  cancel() { if (this.held) this.unpick(); }
  /** The selected lines as they are in their files. */
  source(): string {
    const by = new Map<string, Line[]>(); for (const x of this.picked) { const k = x.run + ':' + x.call + ':' + x.file; by.set(k, [...(by.get(k) || []), x]); }
    return [...by.values()].map((g) => { const raw = (viewer.review?.model(g[0].run) ?? viewer.M!).raw(g[0].file); return [...new Set(g.map((x) => x.L))].sort((a, b) => a - b).map((L) => raw[L - 1] ?? '').join('\n'); }).join('\n\n');
  }
  /** Selects lines with the keyboard: the one with the focus or the current one first, then up or down from there. */
  private byKey(d: number) {
    if (!viewer.M || viewer.review?.closed) return;
    if (!d || !this.span) {
      const f = document.activeElement?.closest('[data-file]'), p = viewer.panel, pane = p && 'file' in p ? 'aside' : 'main', seen = [...document.querySelectorAll(pane + ' [data-file]')].filter((x) => { const y = x.getBoundingClientRect(); return y.top >= 48 && y.bottom <= innerHeight; });
      const el = f ?? seen.find((x) => (p && 'file' in p ? at(x).L === p.line : x.hasAttribute('data-mark') || (viewer.view === 'read' && at(x).call === viewer.act))) ?? seen[0]; if (!el) return;
      this.anchor = spot(el); this.span = { a: at(el), b: at(el), pane: el.closest('main, aside') };
    } else {
      const { b } = this.span, M = viewer.review?.model(b.run) ?? viewer.M, f = b.call >= 0 ? M.fn(b.call) : { line: 1, end: M.raw(b.file).length }; this.span = { ...this.span, b: { ...b, L: Math.min(f.end, Math.max(f.line, b.L + d)) } };
    }
    const { a, b, pane } = this.span, lo = Math.min(a.L, b.L); this.picked = Array.from({ length: Math.abs(a.L - b.L) + 1 }, (_, k) => ({ ...a, L: lo + k }));
    const el = [...(pane?.querySelectorAll('[data-file]') ?? [])].find((x) => { const y = at(x); return same(y, b); });
    if (el) { el.scrollIntoView({ block: 'nearest' }); const box = el.getBoundingClientRect(); this.spot = { x: box.left + 60, y: box.bottom }; }
  }
  /** Single keys, before the viewer's own. */
  key(e: KeyboardEvent): boolean {
    const el = e.target as HTMLElement | null; if (viewer.palette || e.defaultPrevented || el?.closest?.('[role=dialog]:not([data-enlarged]),[role=menu],[role=listbox]')) return false;
    const use = (f: () => unknown) => { e.preventDefault(); void f(); return true; };
    if (e.key === 'Escape' && enlarge.el) return false; // that closes first
    if (e.key === 'Escape') return this.picked.length ? use(() => this.unpick()) : el?.closest?.('[data-chat]') ? use(() => this.hide()) : false;
    if (e.metaKey || e.ctrlKey || e.altKey || /INPUT|SELECT|TEXTAREA/.test(el?.tagName || '') || el?.closest?.('[role=separator]')) return false;
    // The page's own keys would move what is behind the conversation.
    if (el?.closest?.('[data-chat]')) return e.key !== '/' && (enlarge.key(e), true);
    if (e.key === 'c' && this.on) return use(() => this.addHere());
    if (e.key === 's') return use(() => this.byKey(0));
    if (this.span && e.shiftKey && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) return use(() => this.byKey(e.key === 'ArrowDown' ? 1 : -1));
    return false;
  }

  /** What a question would be about now: the selected lines, else the call or step the reader is at. */
  here(): { name: string; make: () => Ctx[] } | null {
    if (this.picked.length) return { name: 'the selected code', make: () => from.code(this.picked) };
    const d = viewer.review; if (!viewer.M || d?.closed) return null;
    if (viewer.view === 'finding') return { name: 'this finding', make: () => [from.finding(d!.finding!)] };
    if (viewer.view === 'story') return { name: 'this step', make: () => [from.step(viewer.step)] };
    const i = viewer.view === 'calls' && viewer.sel >= 0 ? viewer.sel : viewer.act; return { name: viewer.M.label(i), make: () => [from.call(i)] };
  }
  addHere() { const c = this.here()?.make() ?? []; this.unpick(); return this.add(...c); }

  reset() { this.stop(); this.said = []; this.session = ''; this.input?.focus(); }
  stop() { this.run?.abort(); }
  async send() {
    const text = this.text.trim(); if (!text || this.busy || !this.server || !this.who) return;
    const fits = this.fits, ctx = fits.map((x) => ({ name: x.c.name, text: x.text })), lack = Object.fromEntries(fits.filter((x) => x.lack).map((x) => [x.c.key, x.lack]));
    const me = { agent: this.agent, ctx: [] as Ctx[], did: [] as string[], error: '', changed: '', cut: '', lack, at: from.spot() }, fresh = !this.session && this.said.length > 0;
    this.said.push({ ...me, id: ++this.n, mine: true, text, ctx: this.items, fresh }, { ...me, id: ++this.n, mine: false, text: '', fresh: false });
    const to = this.said[this.said.length - 1], run = (this.run = new AbortController()); // the proxy, so that changes show
    this.text = ''; this.items = []; this.busy = true; let ended = false, all = '', timer = 0;
    // The answer comes in many small pieces. Showing it takes the longer the more there is, so it gets that time.
    const show = async () => { const start = performance.now(); to.text = all.trimStart().replace(/\n{3,}/g, '\n\n'); await tick(); timer = 0; wait = Math.max(OFTEN, 4 * (performance.now() - start)); }; let wait = OFTEN;
    try {
      const r = await fetch('/ask/' + this.server.id, { method: 'POST', signal: run.signal, headers: this.heads(), body: JSON.stringify({ trace: this.server.trace, run: from.named(me.at), agent: this.agent, session: this.session, text, context: ctx }) });
      if (!r.ok || !r.body) throw Error((await r.text()).trim() || r.statusText);
      const read = r.body.pipeThrough(new TextDecoderStream()).getReader(); let rest = '';
      for (;;) {
        const { value, done } = await read.read(); if (done) break;
        const lines = (rest + value).split('\n'); rest = lines.pop()!;
        for (const l of lines) {
          const { k, t = '' } = JSON.parse(l) as { k: string; t?: string };
          if (k === 'session') this.session = t; else if (k === 'text') { all += t; timer ||= window.setTimeout(show, wait); } else if (k === 'changed') to.changed = plain(t); else if (k === 'cut') to.cut = plain(t);
          else if (k === 'tool') to.did.push(plain(t)); else if (k === 'denied') to.did.push('not allowed: ' + plain(t)); else if (k === 'error') { to.error = plain(t); ended = true; } else ended = true;
        }
      }
      if (!ended) to.error = 'The connection to codetrace serve ended.';
    } catch (e) { to.error = run.signal.aborted ? 'stopped' : e instanceof TypeError ? GONE : (e as Error).message; }
    clearTimeout(timer); await show();
    if (to.error === 'stopped') to.error = 'Stopped.';
    if (fresh || this.said.length === 2) { if (!to.text && !to.did.length) this.session = ''; }
    this.busy = false; this.run = null;
  }
}
export const chat = new Chat();
