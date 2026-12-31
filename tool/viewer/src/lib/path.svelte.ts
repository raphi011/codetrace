import { viewer } from './viewer.svelte';

// The path that this page belongs to: its first page, or that of one of its stops. See ../../../path_command.go.
// What was read stays in this browser.

export interface Stop {
  key: string; title: string; teaches: string; before: string; why: string; test: string; href: string; date: string;
  state: 'ready' | 'stale' | /** A later run doesn't bear out the story. */ 'doubt' | /** It can be about other calls than its author meant. */ 'look' | 'untold' | 'wrong' | 'none' | 'lost'; /** Why it's in this state, and what else to know of the recording. */ say: string[] | null;
  steps: string[]; calls: number; fns: number; /** Functions that ran in no stop before. */ new: number; pkgs: string[]; newPkgs: string[];
}
/** A package: `told` functions are shown in a story, `ran` ones only ran. */
export interface Part { pkg: string; fns: number; told: number; ran: number; why: string }
interface Data { id: string; title: string; about: string; project: string; stops: Stop[]; parts: Part[] | null; notes: string[] | null; do: string; at: number; home: string; /** The map of the project, if codetrace serve has one. */ map?: string }
/** What was read, and when that changed last. */
interface Progress { when: number; done: string[] }

const count = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;

/** What the recording of a stop shows, in words. */
export function facts(s: Stop): string {
  const all = `${count(s.calls, 'call')} of ${count(s.fns, 'function')}`;
  return !s.new ? `${all}, all of which ran in stops before` : s.new === s.fns ? all : `${all}, ${s.new} of them for the first time`;
}
export const reach = (p: Part) => (p.told + p.ran ? [[p.told, 'shown'], [p.ran, p.told ? 'more ran' : 'ran, none shown'], [p.fns - p.told - p.ran, 'not reached']].filter(([n]) => n).map((x) => x.join(' ')).join(', ') : p.why);
const say = (p: Progress) => [p.when, ...p.done].join('.');
const parse = (s: string | null | undefined): Progress | null => { const [when, ...done] = (s || '').split('.'); return /^\d+$/.test(when) ? { when: +when, done: done.filter((k) => /^[0-9a-f]+$/.test(k)) } : null; };

export class Path {
  readonly data: Data | null = (() => { try { return JSON.parse(document.getElementById('path')?.textContent || 'null') as Data | null; } catch { return null; } })();
  /** Whether this is the page with all stops, and else which stop it is, or -1. */
  readonly first = !!this.data && this.data.at < 0; readonly at = this.data?.at ?? -1;
  readonly stops = this.data?.stops ?? [];
  private progress = $state.raw<Progress>({ when: 0, done: [] });
  /** The stops that have a story, by their place. */
  readonly open = this.stops.flatMap((s, i) => (s.href ? [i] : []));
  readonly read = $derived(this.open.filter((i) => this.has(i)).length);
  /** Where to go on: the first one that wasn't read. */
  readonly next = $derived(this.open.find((i) => !this.has(i)) ?? -1);

  constructor() { this.load(); }
  has(i: number) { return this.progress.done.includes(this.stops[i].key); }
  /** The nearest stop with a story before or after this one, or -1. */
  beside(d: number) { const all = d < 0 ? this.open.filter((i) => i < this.at) : this.open.filter((i) => i > this.at); return (d < 0 ? all[all.length - 1] : all[0]) ?? -1; }

  // serve has another port each time, and so another localStorage, but a cookie is the same for all ports. A file has no cookies, and in some browsers
  // each file has a localStorage of its own, so there the links bring it along. The latest counts.
  private get file() { return typeof location === 'undefined' || location.protocol === 'file:'; }
  private get name() { return 'codetrace-path-' + this.data!.id; }
  load() {
    if (!this.data || typeof location === 'undefined') return;
    const all: (Progress | null)[] = [this.progress];
    try { all.push(parse(localStorage.getItem(this.name))); } catch { /* not kept then */ }
    if (this.file) all.push(parse(new URLSearchParams(location.search).get('done'))); else all.push(parse(document.cookie.split('; ').find((c) => c.startsWith(this.name + '='))?.slice(this.name.length + 1)));
    this.progress = all.reduce<Progress>((a, b) => (b && b.when > a.when ? b : a), this.progress);
  }
  mark(i: number, on: boolean) {
    if (!this.data || this.has(i) === on) return; const k = this.stops[i].key;
    this.progress = { when: Date.now(), done: on ? [...this.progress.done, k] : this.progress.done.filter((x) => x !== k) };
    if (typeof location === 'undefined') return;
    try { localStorage.setItem(this.name, say(this.progress)); } catch { /* not kept then */ }
    if (!this.file) document.cookie = `${this.name}=${say(this.progress)}; path=/; max-age=31536000; samesite=strict`;
  }
  private link(to: string) { return this.file && this.progress.when ? `${to}?done=${say(this.progress)}` : to; }
  href(i: number) { return this.link(this.stops[i].href); }
  get home() { return this.link(this.data!.home); }
  /** A story was read once its last step was reached. */
  follow() { if (this.at >= 0 && viewer.view === 'story' && viewer.M && viewer.step === viewer.M.notes.story.length - 1) this.mark(this.at, true); }
}
export const path = new Path();
