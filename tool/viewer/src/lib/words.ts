import type { Model } from './model';
import { cut, tidy } from './values';

// What the page says about a call and about the recording, in the words of its language.
const cap = (s: string) => s[0].toUpperCase() + s.slice(1);

/** How a call failed, with what was thrown if that was recorded. */
export const threw = (M: Model, i: number, max: number, f = (s: string) => s) => { const n = M.T.nodes[i]; return M.T.lang.panicked + (n.threw ? ': ' + cut(f(tidy(n.threw)), max) : ''); };
export const failedAt = (M: Model, i: number) => `${cap(M.T.lang.panicked)} at line ${M.T.nodes[i].panic}`;
/** Nothing tells that a call is the work of the one it stands under, which only started what runs it. */
export const shared = (M: Model, i: number) => { const n = M.T.nodes[i]; return n.go && n.back ? `on a ${M.T.lang.task} that this call started, maybe for another` : ''; };
/** What is special about a call, beside its name. */
export function tag(M: Model, i: number, open: boolean): string {
  const n = M.T.nodes[i], task = M.T.lang.task;
  return n.panic ? M.T.lang.panicked : M.failed(i) && !open ? 'returned an error' : n.bg ? `background ${task}, ran meanwhile` : n.go ? shared(M, i) || `own ${task}, runs in parallel` : M.fn(i).defer ? 'runs on the way out'
    : n.via ? 'called by ' + n.via.replace(/^.*\//, '') : n.dropped ? 'cancelled while it waited' : n.waits?.length ? `suspended ${n.waits.length === 1 ? 'once' : n.waits.length + ' times'}` : !open && M.same[i] ? 'same path as before' : '';
}
/** How a call ended. */
export function ended(M: Model, i: number): string {
  const n = M.T.nodes[i];
  return n.panic ? failedAt(M, i) : n.out.length ? (M.failed(i) ? 'Returned an error' : 'Returned') : n.dropped ? 'Cancelled' : n.go ? cap(M.T.lang.task) + ' finished' : 'Done';
}

/** The commit that ran, and whether it is all that ran. */
export function commit(M: Model): { text: string; dirty: string } | null {
  const g = M.T.git; if (!g) return null;
  return { text: `Commit ${g.commit.slice(0, 7)}${g.branch ? ' on ' + g.branch : ''}: ${g.subject}`, dirty: g.dirty ? 'The traced directory had uncommitted changes, so the commit alone is not what ran.' : '' };
}
