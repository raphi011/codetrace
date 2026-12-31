import { alike } from './calls';
import type { Model } from './model';
import type { Happened, Place, Thing } from './types';
import { tidy } from './values';

// The history of an object in words, see ../../../history.go. What nobody saw is said, never filled in.

/** Order #12 */
export const named = (o: Thing) => `${o.type.slice(o.type.split('<')[0].lastIndexOf('.') + 1)} #${o.id}`; // the names in Box<shop.Item> have dots, too
export const objectOf = (M: Model, id: number | undefined) => M.T.objects?.list.find((o) => o.id === id);
export const objectTitle = (M: Model, id: number | undefined) => { const o = objectOf(M, id); return o ? named(o) : 'Objects'; };
export const tells = (e: Happened) => e.kind === 'set' || e.kind === 'changed';
/** How many changes of its fields were seen. */
export const changes = (o: Thing) => o.entries.filter((e) => e.kind === 'changed' || (e.kind === 'set' && !e.blind && e.from)).length;
export const times = (n: number, one: string, more = one + 's') => `${n} ${n === 1 ? one : more}`;

const names = new WeakMap<Model, string[]>();
/** A call by its name, and its number in the list of calls if the function was called more than once. */
function which(M: Model, call: number): string {
  let l = names.get(M); if (!l) names.set(M, (l = []));
  if (!l[call]) { const all = alike(M, call); all.forEach((i, k) => (l[i] = M.label(i) + (all.length > 1 ? ` (call ${k + 1})` : ''))); }
  return l[call] ?? M.label(call);
}
/** What a list of objects doesn't have, and why. Nothing is said of what nobody knows. */
export const missing = (all: { list: Thing[]; more?: number; dim?: number; over?: number; full?: number }): string[] => [
  ...(all.more ? [`${times(all.more, 'more was', 'more were')} only seen inside others and never seen to change, so there is no history.${all.dim ? ` In ${all.dim} of them changes can be missing.` : ''}`] : []),
  ...(all.over ? [`${times(all.over, 'more object was', 'more objects were')} left out, because a recording keeps the histories of ${all.list.length} objects. Nothing here tells whether they changed.`] : []),
  ...(all.full ? [`The recorder stopped numbering objects after ${all.full}. Those that came later have no history, and nothing counts them: one that isn't listed can have been there, and changed.`] : []),
];
/** What the history of one doesn't have. */
export const less = (o: Thing) => [
  ...(o.more ? [`${times(o.more, 'place')} where it was only a part of something else ${o.more === 1 ? 'was' : 'were'} left out. No change is left out for that.`] : []),
  ...(o.left ? [`${times(o.left, 'more change was', 'more changes were')} left out, because a history keeps only so many.`] : []),
].join(' ');
/** What the number of its changes doesn't say. */
export const doubt = (o: Thing) => (o.blind?.length ? `Changes can be missing: ${o.blind.join(', ')}` : '');
/** Where a place is, as words after "Changed between". */
export function where(M: Model, p: Place): string {
  const call = which(M, p.call);
  return p.how === 'at' ? `line ${p.line} of ${call}` : p.how === 'in' ? `the start of ${call}` : p.how === 'after' ? `the end of ${call}` : `the return of ${call}`;
}
/** What Read is asked for to show it. */
export const target = (p: Place): [call: number, line?: number | 'ret', q?: number] => (p.how === 'at' ? [p.call, p.line, p.q] : p.how === 'in' ? [p.call] : [p.call, 'ret']);

/** Two values as they are shown: with their types, if nothing else is different. */
export function pair(e: Happened): { old: string; now: string } {
  const old = tidy(e.old || ''), now = tidy(e.new || ''), same = old === now && e.old !== e.new, or = (s: string) => s || 'not there';
  return same ? { old: or(e.old || ''), now: or(e.new || '') } : { old: or(old), now: or(now) };
}

/** What happened at one place. Fields that changed between the same two places are together. */
export interface Moment { at: Happened; head: string; as: string; fields: Happened[]; notes: string[] }
export function moments(M: Model, o: Thing): Moment[] {
  const out: Moment[] = [], task = M.T.lang.task;
  for (const e of o.entries) {
    const z = out[out.length - 1];
    if (tells(e) && z && z.at.kind === e.kind && z.at.q === e.q && z.at.from?.q === e.from?.q && z.at.from?.call === e.from?.call && !z.at.mixed === !e.mixed && !z.at.blind === !e.blind) { z.fields.push(e); continue; }
    const call = which(M, e.call), notes: string[] = [];
    const head = e.kind === 'first' ? `First seen at ${where(M, e)}` : e.kind === 'last' ? `Last seen at ${where(M, e)}` : e.kind === 'passed' ? `Passed to ${call}` : e.kind === 'returned' ? `Returned by ${call}`
      : e.kind === 'inside' ? (e.how === 'out' ? `Inside of what ${call} returned` : `Inside of what ${call} was given`) : e.kind === 'set' ? `Set by ${where(M, e)}` : 'Changed by unknown code';
    if (e.mixed) notes.push(`Another ${task} saw it at the same time, so which value came first is unknown.`);
    if (e.blind) notes.push('The value is cut, redacted or looks like others, so whether it changed is unknown.');
    else if (e.kind === 'set' && !e.from) notes.push("What it was before wasn't seen.");
    out.push({ at: e, head, as: e.name || '', fields: tells(e) ? [e] : [], notes });
  }
  return out;
}

const here = new WeakMap<Model, Map<number, { o: Thing; as: string[] }[]>>();
/** The objects that a call was given or returned, and those that its lines set, with their names there. */
export function objectsIn(M: Model, call: number): { o: Thing; as: string[] }[] {
  let by = here.get(M);
  if (!by) {
    here.set(M, (by = new Map()));
    for (const o of M.T.objects?.list || []) for (const e of o.entries) {
      if (e.kind === 'inside' || e.kind === 'last' || e.kind === 'changed') continue;
      let l = by.get(e.call); if (!l) by.set(e.call, (l = [])); let x = l.find((x) => x.o === o); if (!x) l.push((x = { o, as: [] }));
      const as = e.kind === 'set' ? '' : e.name || ''; if (as && !x.as.includes(as)) x.as.push(as);
    }
  }
  return by.get(call) || [];
}

/** The object that a call was given or returned as a whole, by its place as in origins.ts. A variable's isn't known by its name. */
export function objectAt(M: Model, at: string): Thing | undefined {
  const [, call, how, j] = /^(\d+)\.([io])(\d+)$/.exec(at) || []; if (!call || (how === 'o' && M.T.nodes[+call].out.length > 1)) return;
  const name = how === 'o' ? 'return' : M.fn(+call).params[+j], is = M.T.objects?.list.filter((o) => o.entries.some((e) => e.call === +call && e.how === (how === 'o' ? 'out' : 'in') && e.name === name)) || [];
  return is.length === 1 ? is[0] : undefined;
}
