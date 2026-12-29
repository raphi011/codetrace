import { tick } from 'svelte';

// Where the reader is, in the address and in the browser's history.
//
// A click that takes the reader somewhere runs in nav.visit, which makes an entry when the address
// changed by it. Everything else (scrolling, hiding, expanding) only updates the current entry.
// The address holds numbers and names of views, never a value or source, so it can be copied.
// What it doesn't say, such as how far something was scrolled, is kept for this tab alone.
//
//   nav.visit(() => this.open(id))                        a click that goes somewhere; the change happens at once, not after an await
//   nav.returnTo((get) => !get('finding'), close)         a "back to" button
//   nav.part({ read, write }, -1)                         a share of the address, once for the whole page
//   onMount(() => nav.keep('list', { save, restore }))    a scroll position

/** Something with a say in the address, such as the viewer or the review. */
export interface Part {
  /** What to put into the address. Runs in an effect, so reading state is enough to keep it up to date. */
  read(): Record<string, string | undefined>;
  /**
   * Shows what the address says. A key that is missing or makes no sense means what is shown at first.
   * `saved` gives what a Keeper left in this entry. Runs before the page is drawn again, and what it
   * returns runs after that, before the Keepers bring back theirs.
   */
  write(get: (key: string) => string, saved: (name: string) => unknown): (() => unknown) | void;
}
/** Something that the address doesn't hold and a return brings back, such as a scroll position. The one named PRIVATE is forgotten with the page. */
export interface Keeper { save(): unknown; restore?(was: never): void }

/** Told after every visit and return, with the keys that changed. `step` when it was only a key that steps on. */
type Watcher = (changed: string[], step: boolean) => void;
interface Entry { hash: string; kept: Record<string, unknown> }
interface Visit {
  /** For keys that step on. Steps of a kind that follow each other quickly share an entry. */
  step?: string;
  /** For what closes something: its key in the address. Goes back if it was opened from there, and makes no entry otherwise. */
  undo?: string;
}
export const PRIVATE = 'private';
const QUICK = 1000, STORE = 'codetrace-places', MOST = 60;
const parse = (hash: string) => new URLSearchParams(hash.replace(/^#/, ''));

export class Nav {
  /** How many entries of this page are behind. */
  at = $state(0);
  private parts: { part: Part; order: number }[] = [];
  private keepers = new Map<string, Keeper>();
  private entries: Entry[] = [];
  private watchers = new Set<Watcher>(); private id = Math.random().toString(36).slice(2);
  private on = false; private busy = 0; private turn = 0; private step = ''; private when = 0; private quiet = false;
  private timer: ReturnType<typeof setTimeout> | undefined;

  /** Parts with a lower order show their share first: a review picks the trace that the viewer then moves in. */
  part(part: Part, order = 0) { this.parts.push({ part, order }); this.parts.sort((a, b) => a.order - b.order); }
  /** Registers while a component lives: `onMount(() => nav.keep('story', {…}))`. */
  keep(name: string, k: Keeper): () => void { this.keepers.set(name, k); return () => { if (this.keepers.get(name) === k) this.keepers.delete(name); }; }

  watch(f: Watcher): () => void { this.watchers.add(f); return () => this.watchers.delete(f); }
  private tell(was: string, now: string, step = false) {
    const a = parse(was), b = parse(now), keys = [...new Set([...a.keys(), ...b.keys()])].filter((k) => a.get(k) !== b.get(k));
    if (keys.length) for (const f of this.watchers) f(keys, step);
  }

  /** The address of what is shown now. */
  hash(): string {
    const q = new URLSearchParams(); for (const { part } of this.parts) for (const [k, v] of Object.entries(part.read())) if (v) q.set(k, v);
    return '#' + q.toString();
  }
  /** Runs a change that takes the reader somewhere. One inside another belongs to it. */
  visit<T>(change: () => T, how: Visit = {}): T {
    if (!this.on || this.busy) return change();
    this.leave(); this.busy++; let out: T; try { out = change(); } finally { this.busy--; }
    const hash = this.hash(), now = Date.now(), same = how.step && this.step === how.step && now - this.when < QUICK;
    this.step = how.step || ''; this.when = now; this.turn++;
    if (hash === this.entries[this.at].hash) return out;
    const was = this.entries[this.at].hash;
    if (how.undo) { const k = this.opened(hash, how.undo); if (k < 0) this.put(hash); else { this.quiet = true; history.go(k - this.at); } }
    else if (same) this.put(hash);
    else { this.entries.length = ++this.at; this.entries.push({ hash, kept: {} }); this.write(true); }
    this.tell(was, hash, !!how.step); return out;
  }
  /** Goes back to the nearest entry whose address passes, or makes a visit when there is none. No circles that way. */
  returnTo(is: (get: (key: string) => string, now: (key: string) => string) => boolean, or: () => unknown) {
    if (!this.on || this.busy) return void or();
    const now = parse(this.hash()), k = this.find((h) => { const q = parse(h); return is((key) => q.get(key) || '', (key) => now.get(key) || ''); });
    if (k < 0) return void this.visit(or); history.go(k - this.at);
  }
  back() { if (this.at > 0) history.back(); }
  /** The entry from which something was opened, past others where it was open, too. */
  private opened(hash: string, key: string) { for (let k = this.at - 1; k >= 0 && this.entries[k]; k--) { if (this.entries[k].hash === hash) return k; if (!parse(this.entries[k].hash).get(key)) break; } return -1; }
  private find(is: (hash: string) => boolean) { for (let k = this.at - 1; k >= 0; k--) if (this.entries[k] && is(this.entries[k].hash)) return k; return -1; }

  /** Shows what the address says. Call it before the page is drawn. */
  start() {
    if (this.on || typeof history === 'undefined') return; this.on = true;
    history.scrollRestoration = 'manual';
    const at = history.state?.codetrace;
    if (Number.isInteger(at) && at >= 0) {
      this.at = at; this.id = history.state.id;
      try { const old = JSON.parse(sessionStorage.getItem(STORE + location.pathname) || '{}'); if (old.id === this.id && Array.isArray(old.entries)) this.entries = old.entries; } catch { /* the address is enough */ }
    }
    addEventListener('popstate', (e) => {
      const to = e.state?.codetrace, was = this.hash(); if (!this.quiet) this.leave(); this.step = '';
      if (Number.isInteger(to)) this.at = to; else this.entries.length = ++this.at; // an address that was typed in, or a link
      this.show(); this.tell(was, this.hash());
    });
    addEventListener('pagehide', () => { this.leave(); try { sessionStorage.setItem(STORE + location.pathname, JSON.stringify({ id: this.id, entries: this.entries.map((x) => x && { ...x, kept: Object.fromEntries(Object.entries(x.kept).filter(([k]) => k !== PRIVATE)) }) })); } catch { /* then without */ } });
    this.show();
  }
  /** Keeps the address up to date with what changed without a visit. Call it in an effect. */
  follow() {
    const hash = this.hash(); if (!this.on || this.busy) return;
    clearTimeout(this.timer); this.timer = setTimeout(() => { if (hash === this.hash()) this.put(hash); }, 250);
  }

  private show() {
    // What was scrolled just before leaving is only in the entry, not yet in the address.
    const was = this.entries[this.at], hash = was?.hash ?? location.hash, kept = was?.kept ?? {}, q = parse(hash), turn = ++this.turn, quiet = this.quiet; this.quiet = false;
    if (quiet && hash === this.hash()) return; // it was closed before going back, and the rest of the page stays as it is
    const after: (() => unknown)[] = []; this.busy++;
    try { for (const { part } of this.parts) { const f = part.write((k) => q.get(k) || '', (k) => kept[k]); if (f) after.push(f); } } finally { this.busy--; }
    this.put(this.hash());
    const set = () => { for (const [k, v] of this.keepers) if (kept[k] !== undefined) v.restore?.(kept[k] as never); };
    void tick().then(() => { if (turn !== this.turn) return; for (const f of after) f(); set(); requestAnimationFrame(() => { if (turn === this.turn) set(); }); });
  }
  /** Remembers how the page is before it changes. */
  private leave() { clearTimeout(this.timer); const e = this.entries[this.at]; if (e) { e.hash = this.busy ? e.hash : this.hash(); e.kept = {}; for (const [k, v] of this.keepers) e.kept[k] = v.save(); } }
  private put(hash: string) { const e = this.entries[this.at], same = e?.hash === hash; this.entries[this.at] = { hash, kept: same ? e.kept : {} }; if (!same || location.hash !== hash) this.write(false); }
  private write(push: boolean) {
    try { history[push ? 'pushState' : 'replaceState']({ codetrace: this.at, id: this.id }, '', this.entries[this.at].hash); } catch { /* a browser that limits how often, or a page without an address */ }
    if (this.at > MOST) for (let k = 0; k < this.at - MOST; k++) if (this.entries[k]) this.entries[k].kept = {};
  }
}
export const nav = new Nav();
