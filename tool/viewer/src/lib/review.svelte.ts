import { nav } from './history.svelte';
import { Model } from './model';
import type { Finding, Proof, Review } from './types';
import type { View, Viewer } from './viewer.svelte';

/** The run with the fix, or the code as it is. */
export type Run = '' | 'after';
/** Where the reader is. Without a finding it's the overview. */
export interface Spot { id: string; run: Run; view: View; step: number }

/** A review: its findings, and which one is open in the viewer. Every way through it is a visit, so the browser can go back. */
export class Desk {
  id = $state(''); run = $state<Run>('');
  /** The finding that was open last, for the overview. */
  last = '';
  readonly good: Finding[]; readonly rest: Finding[];
  private models = new Map<string, Model>();

  closed = $derived(!this.id);
  at = $derived.by(() => this.good.findIndex((f) => f.id === this.id));
  finding = $derived.by<Finding | undefined>(() => this.good[this.at]);

  constructor(private v: Viewer, readonly R: Review) {
    // Go writes an empty list as null.
    for (const f of R.findings) { f.proof.changes ||= []; f.story ||= []; }
    // The address says which finding and run. The viewer adds the place in it.
    nav.part({
      read: () => (v.review !== this || this.closed ? {} : { finding: this.id, run: this.run }),
      write: (get) => { if (v.review === this) this.pick(get('finding'), get('run') === 'after' ? 'after' : ''); },
    }, -1);
    this.good = R.findings.filter((f) => f.proof.proven && f.proof.before?.length && f.story.length); this.rest = R.findings.filter((f) => !this.good.includes(f));
  }
  /** A run of the open finding, told by the finding's story. */
  model(run?: string): Model {
    const f = this.finding!, after = run === 'after' && f.proof.after?.[0], key = f.id + (after ? '/after' : '');
    let M = this.models.get(key);
    if (!M) this.models.set(key, (M = new Model(after || f.proof.before![0])));
    return M;
  }
  /** Where the reader is, to come back to it with go. */
  get spot(): Spot { return { id: this.id, run: this.run, view: this.v.view, step: this.v.step }; }
  /** Goes to the overview, a finding, a step or the other run. What isn't said stays, but another finding starts at its first page. */
  go(to: Partial<Spot>) { return nav.visit(() => this.move(to)); }
  /** Goes back to the overview. */
  leave() { nav.returnTo((get) => !get('finding'), () => this.pick('')); }
  private move(to: Partial<Spot>) {
    const v = this.v, id = to.id ?? this.id, other = id !== this.id, s: Spot = { ...(other ? { run: '' as Run, view: 'finding' as View, step: 0 } : this.spot), ...to, id };
    this.pick(id, s.run); const f = this.finding; if (!f) return;
    v.step = Math.max(0, Math.min(f.story.length - 1, s.step));
    if (s.view === 'story') return v.toStep(v.step);
    this.enter(s.run); v.panels = []; v.detour = false; v.view = s.view; if (s.view === 'calls') v.sel = v.act;
  }
  /** Makes a finding the open one. One that isn't there is the overview. */
  private pick(id: string, run: Run = '') {
    const v = this.v, f = this.good.find((x) => x.id === id);
    if (!f) { this.last = this.id || this.last; this.id = ''; v.panels = []; v.palette = false; }
    else if (f.id === this.id) this.enter(run);
    else { this.id = f.id; this.run = f.proof.after?.length ? run : ''; v.begin(this.model(this.run)); v.view = 'finding'; }
  }
  /** Reads on in another run, in the same view. Calls differ between runs, so what was opened doesn't come along. */
  enter(run: string = '') {
    const v = this.v, M = this.model(run); if (v.M === M) return;
    const { view, step, detour } = v; v.begin(M); v.view = view; v.step = step; v.detour = detour; this.run = M === this.model() ? '' : 'after';
  }
  /** Shows the current call in the other run, or its main call if it's not in there. */
  swap(run: Run) { return nav.visit(() => this.turn(run)); }
  private turn(run: Run) {
    const v = this.v, was = v.M!, name = was.full(v.act), nth = was.order.filter((i) => was.full(i) === name).indexOf(v.act), M = this.model(run); if (M === was) return;
    this.enter(run); const like = M.order.filter((i) => M.full(i) === name), i = like[Math.min(nth, like.length - 1)] ?? M.main;
    if (v.view === 'calls') { v.act = i; v.sel = i; } else return v.go(i);
  }
  next(d: number) { const f = this.good[this.at + d]; if (f) this.go({ id: f.id }); }
  /** What codetrace show needs to read the open finding. */
  from(run: string = this.run) { return ` -t '${this.R.path}#${this.id}${run === 'after' ? '/after' : ''}'`; }
  /** Whether a file of a run is not the repository's, or only some lines of it: the fix leaves others as they were. */
  foreign(file: string, M: Model | null, from = 1, to = Infinity): '' | 'added' | 'fix' {
    const c = this.finding?.proof.changes.find((x) => x.file === file && (!x.fix || M !== this.model())); if (!c?.fix) return c ? 'added' : '';
    let at = 0; // in the file with the fix, where a removed line has no number of its own
    return c.lines?.some((l) => { if (l.op !== '-') at = l.n; return !!l.op && at >= from && at <= to; }) ? 'fix' : '';
  }
  /** Where a line of a run is in the repository, which has the file without the fix. A line that the fix puts in is only near one there. */
  inRepository(file: string, line: number, M: Model): { M: Model; line: number; exact: boolean } {
    const c = this.finding?.proof.changes.find((x) => x.file === file && x.fix && !x.new), B = c && this.model(); if (!B || M === B || B.T.files[file] === undefined) return { M, line, exact: true };
    let shift = 0, last = 0; // of the lines before it: how far they moved, and where the last one is that stayed
    for (const l of c.lines || []) {
      if (l.op === '-') { shift++; continue; }
      if (l.op === '+' && l.n === line) return { M: B, line: Math.min(last + 1, B.raw(file).length), exact: false };
      if (l.n >= line) break;
      if (l.op) shift--; else last = l.n + shift;
    }
    return { M: B, line: line + shift, exact: true };
  }
  /** The keys that only a finding has. Says whether it was one. */
  key(k: string): boolean {
    const v = this.v, on = k === 'ArrowRight' || k === 'j', back = k === 'ArrowLeft' || k === 'k';
    if (k === 'Escape') this.leave();
    else if (k === ']') this.next(1); else if (k === '[') this.next(-1);
    else if (v.view === 'finding' && on) this.go({ view: 'story', step: 0 });
    else if (v.view === 'story' && v.step === 0 && back) this.go({ view: 'finding' });
    else return false;
    return true;
  }
}

// ---- in words
export const kindOf = (f: Finding) => `${f.severity[0].toUpperCase() + f.severity.slice(1)} severity ${f.kind}`;
export const held = (p: Proof) => { const s = p.says || ''; return p.here ? s[0].toUpperCase() + s.slice(1) : 'Not checked here. The file says: ' + s; };
/** A text as one line, with characters that nobody sees written out. Only the page starts a line with what it says itself. */
export const line = (s: string) => s.replace(/[\p{Cc}\p{Zl}\p{Zp}\p{Bidi_Control}]/gu, (c) => (c === '\n' ? '\\n' : c === '\t' ? ' ' : '[U+' + c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0') + ']'));
/** What the test said in all of the runs. */
export function test(said: string[] | null | undefined): string {
  const n = (x: string) => said?.filter((s) => s === x).length || 0;
  return !said?.length || n('') ? "ended, but whether it passed isn't known" : !n('failed') ? 'passed' : !n('passed') ? 'failed' : `failed in ${n('failed')} of ${said.length} runs`;
}
/** What a reader should know before believing it, short for the overview. */
export function flags(f: Finding): string[] {
  const p = f.proof, out: string[] = [];
  if (!p.here) out.push('Not checked here');
  if (f.changed?.length) out.push('Code changed since');
  if (p.git?.dirty) out.push('Uncommitted changes');
  if ([...(p.tests?.before || ['']), ...(p.after?.length ? p.tests?.after || [''] : [])].includes('')) out.push('Test outcome unknown');
  if (p.notes?.length) out.push(p.notes.length === 1 ? '1 note' : `${p.notes.length} notes`);
  return out;
}
/** The same in full, for the page of the finding. */
export function cautions(f: Finding): string[] {
  const p = f.proof, few = (a: string[]) => a.slice(0, 5).join(', ') + (a.length > 5 ? ` and ${a.length - 5} more` : ''), out: string[] = [];
  if (!p.here) out.push(`The machine that wrote this page didn't run it, so everything here is only what the file says, and it can be made up. "codetrace review verify ${f.id}" checks it. That runs the tests in the file, so read them first.`);
  if (f.changed?.length) out.push(`The code has changed since these runs: ${few(f.changed)}. "codetrace review verify ${f.id}" runs its tests again${p.here ? '' : ', the ones in the file'}.`);
  const core = Math.max(p.core ?? 0, p.held);
  if (core < p.runs) out.push(`It happened in ${core} of ${p.runs} runs, so it depends on something that changes.`);
  for (const m of p.missed || []) out.push(m[0].toUpperCase() + m.slice(1));
  if (p.git?.dirty) out.push('The code had uncommitted changes, so the commit alone is not what ran' + (p.status?.length ? ': ' + few(p.status) : '') + '.');
  if ([...(p.tests?.before || ['']), ...(p.after?.length ? p.tests?.after || [''] : [])].includes('')) out.push("What recorded the runs doesn't say whether the test passed.");
  return [...out, ...(p.notes || [])];
}
