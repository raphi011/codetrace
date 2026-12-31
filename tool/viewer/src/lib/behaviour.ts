import type { Lang } from './types';
import { plain } from './markdown';
import { cut, dull, know, tidy } from './values';

// What one function did in all recordings, or the list of functions. See ../../../behaviour.go, which works it out and says what each means.

export interface Named { name: string; value: string }
export interface At { recording: number; call: number }
export interface Place { from: number; to: number; part?: boolean; text?: string; why?: string }
export type End = 'returned' | 'error' | 'panicked' | 'open' | 'dropped';
export interface Shot { recv?: Named; given: Named[]; gave: string[]; yields?: string[]; threw?: string; line?: number; changed?: Named[]; end: End; calls: number; at: At }
export interface Way { end: End; calls: number; tests: string[] | null; example: Shot; others: Shot[]; only: Place[]; skipped: Place[]; unsure: Place[]; inner: Place[]; left?: number; twin?: boolean }
export interface Odd { given: Named[]; loose?: string[]; /** Of a type of which two values can be written alike and differ. */ alike?: string[]; recv?: '' | 'same' | 'other' | 'unknown'; object?: { name: string; recording: number }; apart?: boolean; shots: Shot[]; more?: number; inside?: boolean }
export interface Observed {
  why?: string; from: number; source?: string[]; calls: number; counted: number; more: boolean; recordings: number; tests: string[]; unnamed: number;
  ways: Way[]; odd: Odd[]; oddMore?: number; errors: { end: End; text: string; calls: number; at: At }[]; errorsMore?: number;
}
export interface Contact { name: string; key?: string; file?: string; line?: number; via?: string; go?: boolean; counted?: number; calls: number; old?: boolean; at: At }
export interface Witness { title: string; test?: string; date: string; result?: string; differs?: number; checked: boolean; age: { old?: boolean; says?: string[] }; old?: boolean; file: string; href?: string; mark?: string }
export type State = 'seen' | 'reached' | 'start' | 'unreached' | 'no code' | 'unknown';
export interface Line { n: number; text: string; is: State }
export interface Behaviour {
  name: string; key: string; file: string; line: number; end: number; of?: string; panicked: string; state: State; why?: string; /** Only programs that tests start could run it. */ apart?: boolean; reached: number;
  code: Line[]; never: Place[]; unknown: Place[]; now: Observed | null; older: Observed[] | null; callers: Contact[]; callees: Contact[];
  recordings: Witness[] | null; missing: { test: string; /** It has a recording that says nothing about the code as it is now. */ has?: boolean; why?: string; do: string }[] | null; maybe?: string[]; notes?: string[];
}
export interface Listed { name: string; key: string; file: string; line: number; state: State; tests: number; calls: number; counted: number; old: number }
export interface Page { fn?: Behaviour; fns?: Listed[]; lang?: Lang; project?: string; note?: string; served?: boolean; /** The address of its map. */ map?: string }

/** Names and values come from code and recordings that anyone can have written. */
function calm<T>(x: T): T {
  if (typeof x === 'string') return plain(x) as T;
  if (Array.isArray(x)) return x.map(calm) as T;
  return x && typeof x === 'object' ? (Object.fromEntries(Object.entries(x).map(([k, v]) => [k, k === 'key' || k === 'href' ? v : calm(v)])) as T) : x;
}
export const behaviour: Page | null = (() => { try { return calm(JSON.parse(document.getElementById('behaviour')?.textContent || 'null') as Page | null); } catch { return null; } })();
know(behaviour?.lang?.nothing || []);

export const count = (n: number, one: string, many = one + 's') => `${n.toLocaleString('en')} ${n === 1 ? one : many}`;
/** The page of another function of the project, which only serve has. */
export const page = (key?: string) => (behaviour?.served && key ? '?fn=' + encodeURIComponent(key) : undefined);
/** Where a call is in the page of its recording. */
export function place(b: Behaviour, a: At): string | undefined { const r = b.recordings?.[a.recording]; return r?.href && a.call >= 0 ? `${r.href}#at=read.${a.call}&t=${r.mark}` : undefined; }

/** How a call ended, in words. */
export const ended = (b: Behaviour, e: End) => ({ returned: 'Returned', error: 'Returned an error', panicked: b.panicked[0].toUpperCase() + b.panicked.slice(1), open: 'Hadn’t ended when the recording did', dropped: 'Was suspended and never went on' })[e];
export const wayEnds = (b: Behaviour, w: Way) => (w.end === 'returned' && w.example.yields && !w.example.gave.length ? 'Ended' : ended(b, w.end)) + (w.left ? ` at line ${w.left}` : w.example.line ? ` at line ${w.example.line}` : '');
export const bad = (e: End) => e === 'error' || e === 'panicked';

const LONG = 220;
/** Arguments and results as they are shown: without types, unless two only differ in these. */
export interface Told { s: Shot; given: { name: string; value: string }[]; gave: string; empty: string; full: string }
export function told(shots: Shot[]): Told[] {
  const as = (s: Shot, f: (x: string) => string) => {
    const given = s.given.map((x) => ({ name: x.name, value: f(x.value) })).filter((x) => !dull(x.value));
    const way = s.yields?.length ? [`gave on the way ${s.yields.slice(0, 5).map(f).join(', ')}${s.yields.length > 5 ? ` … ${s.yields.length - 5} more` : ''}`] : [];
    return { given, gave: [...way, ...(s.end === 'panicked' ? [f(s.threw || '')] : s.gave.length ? [s.gave.map(f).join(', ')] : [])].filter(Boolean).join(', then ') };
  };
  const text = (x: { given: Named[]; gave: string }, s: Shot) => JSON.stringify([x, s.end]);
  const seen = new Map<string, number>(); for (const s of shots) { const k = text(as(s, tidy), s); seen.set(k, (seen.get(k) || 0) + 1); }
  return shots.map((s) => {
    const clean = as(s, tidy), raw = as(s, String), use = seen.get(text(clean, s))! > 1 ? raw : clean;
    return {
      s, given: use.given.map((x) => ({ name: x.name, value: cut(x.value, LONG) })), gave: cut(use.gave, LONG),
      empty: s.end === 'panicked' ? 'the recording doesn’t tell what' : s.end === 'open' || s.end === 'dropped' ? 'no result' : 'nothing',
      full: `${raw.given.map((x) => x.name + ' = ' + x.value).join(', ')} → ${raw.gave}`,
    };
  });
}
export const short = (v: string) => cut(tidy(v), LONG);

export const range = (p: Place) => (p.to > p.from ? `${p.from}–${p.to}` : `${p.from}`);
export const ranges = (l: Place[]) => l.map(range).join(', ');
export const within = (l: Place[], n: number) => l.some((p) => p.from <= n && n <= p.to);

/** How much was seen, and how much wasn't. */
export function often(o: Observed): string {
  const tests = !o.unnamed ? count(o.tests.length, 'test') : !o.tests.length ? 'tests that the index can’t tell' : `${count(o.tests.length, 'test')} and ${o.unnamed} more that the index can’t tell`;
  return `${count(o.calls, 'call')} in ${count(o.recordings, 'recording')} of ${tests}.` + (o.counted ? ` ${o.counted.toLocaleString('en')} more ${o.counted === 1 ? 'was' : 'were'} only counted, so nobody has seen what they did.` : '') + (o.more ? ' There were others that weren’t even counted.' : '');
}
/** What the index says of the tests. */
export function reach(b: Behaviour): string {
  if (b.state === 'reached' && !b.reached && b.now?.tests.length && !b.now.unnamed) return ''; // only recordings tell, and those have been counted
  if (b.apart && b.why) return b.why[0].toUpperCase() + b.why.slice(1) + '.';
  const s = b.state === 'reached' ? (b.reached ? `As the code is now, ${count(b.reached, 'test reaches', 'tests reach')} it` : 'A recording has it, of a test that the index can’t tell') : b.state === 'start' ? 'It only runs before or after the tests, not in one' : b.state === 'unreached' ? 'No test reaches it' : 'Which tests reach it is unknown';
  return s + (b.why ? ': ' + b.why : '') + '.';
}
/** What is known of what else was the same. No reason for the result: nobody knows that. */
export function also(o: Odd): string {
  const s: string[] = [];
  if (o.loose?.length) s.push(`${o.loose.join(', ')} only ${o.loose.length === 1 ? 'looks' : 'look'} the same, not all of it was recorded`);
  if (o.alike?.length) s.push(`${o.alike.join(', ')} may only look the same: values of such a type, an interface or one with a pointer, can be written alike and differ`);
  if (o.recv === 'same') s.push('the receiver was recorded the same in some of them');
  if (o.recv === 'other') s.push('the receiver wasn’t recorded the same');
  if (o.recv === 'unknown') s.push('whether the receiver was the same isn’t known');
  if (o.object) { const r = behaviour?.fn?.recordings?.[o.object.recording]; s.push(`${o.object.name} was the receiver with each of these results${r ? ' in the recording ' + r.title : ''}`); }
  if (o.apart) s.push('no two of these results are of the same object');
  if (o.inside) s.push('what the function captured isn’t recorded here');
  const t = s.join('; '); return t && t[0].toUpperCase() + t.slice(1) + '.';
}
/** Lines that a test begins, and that no recorded call ran. */
export function unseen(b: Behaviour): Place[] {
  const out: Place[] = []; let open = false; if (!b.now) return out;
  for (const l of b.code) { if (l.is === 'no code') continue; if (l.is === 'reached') { if (open) out[out.length - 1].to = l.n; else out.push({ from: l.n, to: l.n, text: l.text.trim() }); } open = l.is === 'reached'; }
  return out;
}
export function says(r: Witness): string {
  return [r.date, r.result === 'failed' ? 'the test failed' : '', r.differs ? `differs from the coverage in ${count(r.differs, 'place')}` : r.checked ? '' : 'not checked against a coverage', ...(r.age.says ?? [])].filter(Boolean).join(', ');
}
/** Those with every word of the text. */
export function matching(l: Listed[], text: string): Listed[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean); return words.length ? l.filter((f) => { const hay = (f.name + ' ' + f.file).toLowerCase(); return words.every((w) => hay.includes(w)); }) : l;
}
