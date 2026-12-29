import type { Attachment } from 'svelte/attachments';
import { nav } from './history.svelte';

// Any part of the page can fill the window for a while.
//
//   <section {@attach enlarge.pane({ name: 'The answer' })}> … <Enlarge /> … </section>
//
// The key z, the button and the palette do the rest. It's the same element, only laid over the page,
// so what was typed, scrolled or is still running goes on. `shows` has the keys of the address that the
// part follows itself: when another one changes, the reader went somewhere it can't show, and it closes.
// Text in it can keep a readable width with `in-data-enlarged:` classes.

export interface Pane {
  /** For screen readers, unless the element has a label. */
  name: string;
  shows?: string[] | (() => string[]);
  /** Whether something in it takes the focus and shows a ring, such as a scrolled region. Else the element itself does. */
  inner?: boolean;
}
const BUSY = '[role=menu],[role=dialog]:not([data-enlarged]),[role=listbox]';
const ROLES = ['role', 'aria-modal', 'aria-label'];

/** Remembers which text is at the top of everything that is scrolled in here, and puts it back there. */
function hold(el: HTMLElement): () => void {
  const at: { box: Element; it: Element; y: number }[] = [];
  for (const box of [el, ...el.querySelectorAll('*')]) {
    if (box.scrollTop <= 0 || !/auto|scroll/.test(getComputedStyle(box).overflowY)) continue;
    const r = box.getBoundingClientRect();
    for (const [x, y] of [[0.5, 12], [0.2, 12], [0.5, 40], [0.2, 40]]) {
      const it = document.elementFromPoint(r.left + r.width * x, r.top + y); if (!it || it === box || !box.contains(it)) continue;
      at.push({ box, it, y: it.getBoundingClientRect().top - r.top }); break;
    }
  }
  return () => { for (const { box, it, y } of at) if (it.isConnected) { const off = it.getBoundingClientRect().top - box.getBoundingClientRect().top - y; if (Math.abs(off) > 0.5) box.scrollTop += off; } };
}

const tops = (el: HTMLElement) => [el, ...el.querySelectorAll('*')].filter((e) => e.scrollTop > 0).map((e): [Element, number] => [e, e.scrollTop]);

class Enlarger {
  /** What fills the window now, and what the key would enlarge. */
  el = $state.raw<HTMLElement | null>(null); aim = $state.raw<HTMLElement | null>(null);
  private panes = new Map<HTMLElement, Pane>();
  private over: HTMLElement | null = null; private last: HTMLElement | null = null;
  private undo: (() => void) | null = null; private from: Element | null = null; private on = false;
  /** Puts back what was at the top before it was enlarged, and how far everything was scrolled right after. */
  private first = () => {}; private after: [Element, number][] | null = null;

  pane(p: Pane): Attachment<HTMLElement> {
    return (el) => {
      this.listen(); this.panes.set(el, p); el.dataset.pane = ''; const own = !p.inner && !el.hasAttribute('tabindex'); if (own) el.tabIndex = 0;
      return () => { if (this.el === el) this.drop(); this.panes.delete(el); if (this.over === el) this.over = null; if (this.last === el) this.last = null; if (this.aim === el) this.aim = null; };
    };
  }
  /** What has the focus, else what the pointer is over, else what was used last. */
  private target() { return this.of(document.activeElement) ?? this.over ?? this.last; }
  private of(e: EventTarget | null) { return e instanceof Element ? e.closest<HTMLElement>('[data-pane]') : null; }
  private listen() {
    if (this.on) return; this.on = true;
    const look = () => { this.aim = this.target(); };
    document.addEventListener('focusin', (e) => { this.last = this.of(e.target) ?? this.last; look(); });
    document.addEventListener('focusout', () => queueMicrotask(look));
    document.addEventListener('pointerover', (e) => { this.over = this.of(e.target); look(); });
    // The page beside it can't be pressed, so a press there lands on something around it.
    document.addEventListener('pointerdown', (e) => { this.last = this.of(e.target) ?? this.last; if (this.el && e.target instanceof Node && e.target !== this.el && e.target.contains(this.el)) { e.preventDefault(); this.close(); } });
    nav.watch((changed, step) => {
      const p = this.el && this.panes.get(this.el); if (!p || step) return;
      const shows = typeof p.shows === 'function' ? p.shows() : p.shows || []; if (changed.some((k) => k !== 't' && !shows.includes(k))) this.close(false);
    });
  }

  toggle(el = this.target()) { if (this.el && (!el || el === this.el)) this.close(); else if (el) this.open(el); }
  open(el: HTMLElement) {
    if (this.el) this.close(false); const p = this.panes.get(el); if (!p) return;
    this.after = null; const back = (this.first = hold(el)), was = ROLES.map((k) => el.getAttribute(k)), quiet: HTMLElement[] = []; this.from = document.activeElement;
    // Something empty of the same size keeps its place, so that nothing behind it moves.
    const gap = document.createElement('div'); gap.className = el.className; gap.style.cssText = el.style.cssText;
    gap.style.minHeight = el.offsetHeight + 'px'; gap.style.visibility = 'hidden'; gap.ariaHidden = 'true'; el.before(gap);
    // Menus and dialogs are outside of #app and stay in reach.
    for (let n = el; n.parentElement && n.id !== 'app'; n = n.parentElement) for (const s of n.parentElement.children) if (s !== n && s instanceof HTMLElement && !s.inert) { s.inert = true; quiet.push(s); }
    el.dataset.enlarged = ''; el.role = 'dialog'; el.ariaModal = 'true'; if (!was[2]) el.ariaLabel = p.name;
    this.undo = () => { delete el.dataset.enlarged; ROLES.forEach((k, j) => { if (k === 'aria-label' && was[j]) return; if (was[j] === null) el.removeAttribute(k); else el.setAttribute(k, was[j]!); }); gap.remove(); for (const s of quiet) s.inert = false; };
    this.el = el; this.settle(back, () => { if (this.el === el) this.after = tops(el); });
    if (!el.contains(document.activeElement)) (el.querySelector<HTMLElement>('[tabindex="0"]') ?? el).focus({ preventScroll: true });
  }
  /** Puts it back where it was. The focus stays if it's in there, and else returns to what had it. */
  close(focus = true) {
    const el = this.el; if (!el) return; const from = this.from, now = new Map(tops(el));
    // Who scrolled in it finds the same text at the top. Else it's exactly as it was, also at the end of a list, where a high window has no room for that.
    const still = !!this.after && now.size === this.after.length && this.after.every(([e, y]) => now.get(e) === y), back = still ? this.first : hold(el);
     this.drop(); this.settle(back);
    if (focus && !el.contains(document.activeElement) && from instanceof HTMLElement && from.isConnected) from.focus({ preventScroll: true });
  }
  private drop() { this.undo?.(); this.undo = null; this.el = null; this.from = null; this.first = () => {}; }
  /** Text wraps anew, and long lists measure their rows a little later. */
  private settle(back: () => void, done?: () => void) { back(); let n = 5; const again = () => { back(); if (--n) requestAnimationFrame(again); else done?.(); }; requestAnimationFrame(again); }

  /** Whether a key was for this. Comes before all other keys. */
  key(e: KeyboardEvent): boolean {
    const t = e.target instanceof HTMLElement ? e.target : null; if (e.defaultPrevented || e.isComposing || t?.closest(BUSY)) return false;
    if (e.key === 'Escape' && this.el) { e.preventDefault(); this.close(); return true; }
    if (e.key !== 'z' || e.metaKey || e.ctrlKey || e.altKey || t?.isContentEditable || /^(INPUT|SELECT|TEXTAREA)$/.test(t?.tagName || '')) return false;
    if (this.el) this.close(); else { const to = this.target(); if (!to) return false; this.open(to); }
    e.preventDefault(); return true;
  }
}
export const enlarge = new Enlarger();
