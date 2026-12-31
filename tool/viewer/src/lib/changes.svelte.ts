import { nav } from './history.svelte';
import { Model } from './model';
import type { ChangedLine, Changes, Differs } from './types';
import type { Viewer } from './viewer.svelte';

/** The run before the change, or the one after it. */
export type When = 0 | 1;

/** What a branch changes, and which of its recordings is open. Without one it's the page with all changes. */
export class Walk {
  test = $state(-1); when = $state<When>(1);
  /** The call that the reader left has no known counterpart in this run. */
  lost = $state(false);
  closed = $derived(this.test < 0);
  private models = new Map<string, Model>();

  constructor(private v: Viewer, readonly C: Changes) {
    // Go writes an empty list as null.
    C.fns ||= []; C.further ||= []; C.outside ||= []; C.files ||= []; C.tests ||= []; C.news ||= []; C.notes ||= []; C.how ||= [];
    nav.part({
      read: () => (this.closed ? {} : { test: '' + (this.test + 1), run: this.when ? 'after' : 'before' }),
      write: (get) => { this.pick(/^\d+$/.test(get('test')) ? +get('test') - 1 : -1, get('run') === 'before' ? 0 : 1); },
    }, -1);
  }
  /** A recording, if there is one of that side. */
  model(test: number, when: When): Model | null {
    const T = this.C.runs[test]?.[when], key = test + '/' + when; if (!T) return null;
    let M = this.models.get(key); if (!M) this.models.set(key, (M = new Model(T))); return M;
  }
  private pick(test: number, when: When) {
    const M = this.model(test, when); this.lost = false;
    if (!M) { this.test = -1; this.v.panels = []; this.v.palette = false; return; }
    this.test = test; this.when = when; if (this.v.M !== M) this.v.begin(M);
  }
  /** Opens a recording, at a call or at its start. */
  open(test: number, when: When, call = -1) { return nav.visit(() => { this.pick(test, when); if (!this.closed) return this.v.go(call < 0 ? this.v.M!.main : call); }); }
  leave() { nav.returnTo((get) => !get('test'), () => this.pick(-1, 1)); }
  /** The same call in the other run, if they were matched. */
  other(call: number): number { const to = this.C.tests![this.test]?.to ?? []; return this.when ? to.indexOf(call) : (to[call] ?? -1); }
  /** Shows the current call in the other run. One that wasn't matched is never swapped for one that only looks like it. */
  swap(when: When) {
    if (when === this.when) return;
    return nav.visit(() => { const v = this.v, tree = v.view === 'calls', at = this.other(tree && v.sel >= 0 ? v.sel : v.act); this.pick(this.test, when); this.lost = at < 0; const i = at < 0 ? v.M!.main : at; if (tree) { v.view = 'calls'; v.act = v.sel = i; } else return v.go(i); });
  }
  /** What codetrace show needs to read the open recording. */
  from() { return ` -t '${this.C.path}#${this.test + 1}/${this.when ? 'after' : 'before'}'`; }
  key(k: string): boolean { if (k !== 'Escape') return false; this.leave(); return true; }
  /** The colours of a line of the diff, from a recording that has the same line there. */
  toks(file: string, l: ChangedLine): { t: string; c: string }[] {
    const when: When = l.op === '-' ? 0 : 1;
    for (let i = 0; i < this.C.runs.length; i++) { if (this.C.runs[i][when]?.files[file] === undefined) continue; const M = this.model(i, when)!; if (M.raw(file)[l.n - 1] === l.t) return M.code(file)[l.n - 1]; }
    return [{ t: l.t, c: '' }];
  }
}

// ---- in words
export const STATES: Record<string, string> = { differs: 'Behaves differently', varies: 'Only varies', same: 'No difference seen', unrun: 'No test runs it', unrecorded: 'Not recorded', new: 'New', gone: 'Gone', unknown: 'Unknown' };
/** The order in which a reader wants to know them. */
export const ORDER = ['differs', 'unknown', 'unrun', 'unrecorded', 'new', 'gone', 'varies', 'same'];
export const RAN: Record<string, [sign: string, says: string]> = {
  recorded: ['ran', 'ran in a recorded test'], tested: ['other', 'ran only in tests that were not recorded'], start: ['start', 'ran only before or after the tests'], unrun: ['not run', 'no test ran it'], unknown: ['?', 'whether a test ran it is unknown'],
};
/** What a difference is about. Its values come beside it. */
export function about(d: Differs): string {
  const what = ({ argument: 'argument ', after: 'after the call, ', error: 'error, ' } as Record<string, string>)[d.kind] ?? '', all = [what + d.what, ...(d.too || [])], last = all.pop()!;
  return (d.state === 'varies' ? 'Varies between runs of the same code: ' : d.state === 'inside' ? 'Inside it: ' : '') + (all.length ? all.join(', ') + ' and ' : '') + last;
}
/** The states of all changed functions with how many are in each. */
export const tally = (C: Changes) => ORDER.map((s) => [s, C.fns!.filter((f) => f.state === s).length] as const).filter(([, n]) => n);

/** The changed lines that no test ran, and apart from them those of which nobody knows it, by function. */
export const unseen = (C: Changes) => ([['unrun', 'Changed lines that no test ran'], ['unknown', 'Changed lines of which nobody knows whether a test runs them']] as const).map(([ran, head]) => ({ head,
  fns: C.fns!.map((f) => ({ f, lines: (f.lines || []).filter((l) => l.ran === ran) })).filter((x) => x.lines.length).map((x) => ({ ...x, whys: [...new Set(x.lines.map((l) => l.why).filter(Boolean))] })) })).filter((x) => x.fns.length);
