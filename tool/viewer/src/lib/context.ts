import type { Model } from './model';
import { cautions, held, kindOf, line, test } from './review.svelte';
import type { Change, Finding, Note, Trace } from './types';
import { cut, tidy } from './values';
import { nav } from './history.svelte';
import { viewer } from './viewer.svelte';
import { shared, threw } from './words';

/** Something the reader added to a question: a name to show, facts from the trace for the agent, and the way back to it. */
export interface Ctx { key: string; name: string; text: string; /** Something of it is missing or shortened. */ short: boolean; go: () => unknown }
/** A line of code on the page, in a call or in a file alone. In a review also in which run of the open finding. */
export interface Line { file: string; L: number; call: number; run: string }
/** A finding and its run, in a review. */
export interface At { id: string; run: string }

/** Which run of the open finding a model is. */
export const runOf = (M: Model): string => { const d = viewer.review; return d?.finding && M !== d.model() ? 'after' : ''; };
/** Where the reader is, for a question about it. */
export const spot = (): At | null => { const d = viewer.review; return d && !d.closed ? { id: d.id, run: d.run } : null; };
/** A run as the server takes it. */
export const named = (at: At | null) => (at ? at.id + (at.run ? '/' + at.run : '') : '');
const model = (run: string) => viewer.review?.model(run) ?? viewer.M!;
/** Goes to a finding's run first, and then to something in it. */
const there = (at: At | null, go: () => unknown) => () => nav.visit(() => { const d = viewer.review; if (at && d) { if (d.id !== at.id) d.go({ id: at.id }); if (d.finding) d.enter(at.run); } return go(); });

const MOST = 7000; // characters of one thing
// Whether what is being put together was shortened anywhere. The agent sees that by … or (cut …), the reader by the chip.
let less = false;
const cap = (s: string) => { if (s.length <= MOST) return s; less = true; return s.slice(0, MOST) + '\n(cut, there is more)'; };
const val = (s: string, n = 600) => { if (s.length > n) less = true; return cut(s, n); };
const args = (M: Model, i: number, n: number) => { const s = M.args(i, n); if (s !== M.args(i, Infinity)) less = true; return s; };
const outs = (M: Model, i: number, n: number) => { const s = M.outs(i, n); if (s !== M.outs(i, Infinity)) less = true; return s; };
const some = <T>(a: T[], n: number) => { if (a.length > n) less = true; return a.slice(0, n); };
function made(M: Model, key: string, name: string, go: () => unknown, text: () => string): Ctx {
  less = false; const t = cap(text()), d = viewer.review, at = d ? { id: d.id, run: runOf(M) } : null;
  return { key: named(at) + '|' + key, name: cut(name, 80) + (at?.run ? ', with the fix' : ''), text: (at ? `From the finding ${at.id}, the run ${at.run ? 'after, with the fix' : 'before, the code as it is'}:\n` : '') + t, short: less, go: there(at, go) };
}
/** The same for what is about a finding itself. */
function told(f: Finding, key: string, name: string, text: () => string): Ctx { less = false; const t = cap(text()); return { key: f.id + '|' + key, name: cut(name, 80), text: `About the finding ${f.id}:\n` + t, short: less, go: () => viewer.review?.go({ id: f.id, view: 'finding' }) }; }

/** Numbers as ranges, such as 3-5, 9. */
export function ranges(a: number[]): string {
  const s = [...new Set(a)].sort((x, y) => x - y), out: string[] = [];
  for (let i = 0; i < s.length; i++) { let j = i; while (s[j + 1] === s[j] + 1) j++; out.push(i === j ? String(s[i]) : s[i] + '-' + s[j]); i = j; }
  return out.join(', ');
}
/** Source with line numbers, and beside it what a call did there: lines that didn't run, and the last values set. */
function source(M: Model, file: string, lines: number[], call = -1, lo?: number, hi?: number): string {
  const raw = M.raw(file), n = call < 0 ? null : M.T.nodes[call], f = n && M.fn(call), from = lo ?? n?.from ?? 0, to = hi ?? (n ? n.to + 1 : 0); let last = 0;
  return lines.map((L) => {
    let more = '';
    if (n && f && f.file === file && L >= f.line && L <= f.end) {
      const st = M.status(call, L, from, to), o: Record<string, [string, number]> = {};
      if (st === 'no' && raw[L - 1].trim()) more = "didn't run in this call";
      else if (st === 'unknown' && raw[L - 1].trim()) more = 'may have run: the call never ended, and nothing tells how far it got';
      else if (st === 'lit') more = 'inner function, runs as a call of its own';
      for (const v of n.vals) if (v.line === L && v.q >= from && v.q < to) v.n.forEach((k, j) => (o[k] = [v.v[j], v.q]));
      // In the order that it happened: a value from before a call of the line isn't what is there after it.
      const kids = M.kids[call].filter((k) => { const c = M.T.nodes[k]; return c.line === L && c.at >= from && c.at < to; }), said: string[] = [];
      const vs = Object.entries(o), told = (l: typeof vs) => { if (l.length) said.push(l.map(([k, v]) => k + ' = ' + val(tidy(v[0]), 200)).join('; ')); };
      let left = vs, run: number[] = [];
      const called = () => { if (run.length) said.push('it called ' + run.slice(0, 3).map((k) => `#${k} ${M.full(k)}`).join(', ') + (run.length > 3 ? ` and ${run.length - 3} more` : '')); run = []; };
      if (vs.some(([, v]) => kids.some((k) => v[1] < M.T.nodes[k].at))) { // else all came after the calls
        for (const k of kids) {
          const now = left.filter(([, v]) => v[1] < M.T.nodes[k].at); left = left.filter((x) => !now.includes(x));
          if (now.length) { called(); told(now); }
          run.push(k);
        }
        called();
      }
      told(left);
      if (said.length) more = 'then ' + said.join(', then ');
    }
    const gap = last && L > last + 1 ? '     ...\n' : ''; last = L;
    return gap + String(L).padStart(5) + '  ' + (raw[L - 1] ?? '').replaceAll('\t', '  ') + (more ? '    <- ' + more : '');
  }).join('\n');
}
const span = (a: number, b: number) => Array.from({ length: Math.max(0, b - a + 1) }, (_, k) => a + k);
const where = (M: Model, i: number) => { const f = M.fn(i); return `${f.file}:${f.line}-${f.end}`; };
function head(M: Model, i: number): string {
  const n = M.T.nodes[i];
  return `Call #${i} ${M.full(i)}, ${where(M, i)}` + (n.up >= 0 ? `, called by #${n.up} ${M.full(n.up)}${n.line ? ' at line ' + n.line : ''}` : '') + (n.via ? `, through ${n.via}` : '') + (shared(M, i) ? `, on a ${M.T.lang.task} that this one started, maybe for another` : n.go ? `, in its own ${M.T.lang.task}` : '') + (n.bg ? `, on a background ${M.T.lang.task}, placed by time` : '') + (n.waits?.length ? `, suspended ${n.waits.length}×` : '') + (n.dropped ? ', cancelled while it waited' : '');
}

export function call(i: number, M = viewer.M!): Ctx {
  const n = M.T.nodes[i], f = M.fn(i);
  return made(M, 'call:' + i, `#${i} ${M.label(i)}`, () => viewer.go(i), () => {
    const out = [head(M, i)], kids = M.kids[i];
    n.in.forEach((v, j) => out.push(`given ${f.params[j] ?? j} = ${val(v)}`));
    if (n.panic) out.push(`it ${threw(M, i, 600)}, at line ${n.panic}`); else n.out.forEach((v, j) => out.push(`returned${f.results[j] ? ' ' + f.results[j] + ' =' : n.out.length > 1 ? ` ${j} =` : ''} ${val(v)}`));
    n.post.forEach((v, j) => { if (n.in[j] !== undefined && tidy(v) !== tidy(n.in[j])) out.push(`afterwards ${f.params[j] ?? j} = ${val(v)}`); });
    if (kids.length) out.push('calls: ' + some(kids, 40).map((k) => `#${k} ${M.full(k)}${M.T.nodes[k].line ? ' at line ' + M.T.nodes[k].line : ''}`).join(', ') + (kids.length > 40 ? ` (cut, there are ${kids.length - 40} more)` : ''));
    return [...out, source(M, f.file, span(f.line, f.end), i)].join('\n');
  });
}
export function value(name: string, v: string, i = viewer.act): Ctx {
  const M = viewer.M!;
  return made(M, `value:${i}:${name}:${v}`, `${name || 'Value'} in #${i}`, () => viewer.show({ name: name || 'A value', value: v, call: i }), () => `A recorded value, seen at: ${head(M, i)}\n${name || 'value'} = ${v}`);
}
export function round(i: number, line: number, k: number, lo: number, hi: number): Ctx {
  const M = viewer.M!, f = M.fn(i), l = M.loop(M.T.nodes[i].fn, line)!;
  return made(M, `round:${i}:${line}:${lo}`, `Round ${k} of ${M.label(i)}:${line}`, () => viewer.go(i, line), () => {
    const kids = M.kids[i].filter((x) => M.T.nodes[x].at >= lo && M.T.nodes[x].at < hi).map((x) => { const o = outs(M, x, 80); return `#${x} ${M.full(x)}(${args(M, x, 80)})${o ? ' -> ' + o : ''}`; });
    return `Round ${k} of the loop at ${f.file}:${line}, in ${head(M, i)}\n${source(M, f.file, span(l.line, l.end), i, lo, hi)}${kids.length ? '\ncalls in this round: ' + kids.join(', ') : ''}`;
  });
}
/** A function by its place, with how it was called. */
export function fn(file: string, line: number): Ctx | null {
  const M = viewer.M!, x = M.T.fns.findIndex((f) => f.file === file && f.line === line); if (x < 0) return null;
  const f = M.T.fns[x], name = M.T.names[x], calls = M.order.filter((i) => M.T.nodes[i].fn === x), note = M.notes.functions[name];
  return made(M, 'fn:' + name + file + line, name + '()', () => viewer.show({ file, line }), () => {
    const said = some(calls, 15).map((i) => { const o = outs(M, i, 120); return `#${i} (${args(M, i, 120)})${M.T.nodes[i].panic ? ' ' + threw(M, i, 120) : o ? ' -> ' + o : ''}`; });
    return [`Function ${name}, ${file}:${f.line}-${f.end}, called ${calls.length === 1 ? 'once' : calls.length + ' times'}`, ...(note ? ['note: ' + note] : []), ...said, ...(calls.length > 15 ? [`(cut, there are ${calls.length - 15} more calls)`] : []), source(M, file, span(f.line, f.end))].join('\n');
  });
}
export function pkg(p: string): Ctx {
  const M = viewer.M!, by = new Map<string, number[]>();
  M.order.forEach((i) => { if (M.pkg(i) === p) { const k = `${M.full(i)}, ${where(M, i)}`; by.set(k, [...(by.get(k) || []), i]); } });
  const first = [...by.values()][0]?.[0];
  return made(M, 'pkg:' + p, 'package ' + M.last(p), () => first !== undefined && viewer.go(first), () => `Package ${p}, its functions in this recording:\n` + [...by].map(([k, a]) => `${k}: calls ${ranges(a)}`).join('\n'));
}
export function note(n: Note): Ctx {
  const M = viewer.M!, words = viewer.words(n), kind = { fact: 'Fact', why: 'Likely reason', risk: 'Possible problem' }[n.kind] ?? 'Summary';
  return made(M, 'note:' + n.call + ':' + words, `${kind}: ${cut(words, 40)}`, () => viewer.go(n.call, n.line || undefined), () => `A note by an earlier agent (${kind.toLowerCase()}), at ${head(M, n.call)}${n.line ? ', line ' + n.line : ''}:\n${words}`);
}
export function step(k: number): Ctx {
  const M = viewer.M!, s = M.notes.story[k];
  const by = viewer.review ? "in the reviewer's words, which are a claim" : 'by an earlier agent', of = (run?: string) => (viewer.review ? model(run || '') : M);
  return made(M, 'step:' + k, `Step ${k + 1}: ${cut(s.title, 40)}`, () => viewer.toStep(k), () => [`Step ${k + 1} of the story, ${by}: ${s.title}`, viewer.words(s), ...(s.why ? ['Likely reason: ' + viewer.words({ text: s.why, evidence: s.evidence })] : []), ...s.show.map((w) => `${w.text ? viewer.words({ text: w.text, evidence: s.evidence }) + '\n\n' : ''}${viewer.review ? `In the run ${w.in || 'before'}: ` : ''}${head(of(w.in), w.call)}\n${source(of(w.in), of(w.in).fn(w.call).file, span(w.from, w.to), w.call)}`)].join('\n\n'));
}
const foreign = (M: Model, file: string, n: number[]) => { const is = viewer.review?.foreign(file, M, n[0], n[n.length - 1]); return is === 'added' ? ', a file that the reviewer added for the proof' : is === 'fix' ? ', with lines that the proposed fix changed' : ''; };

// ---- a review
/** What was measured, and who says what should have been. */
function facts(f: Finding): string[] {
  const p = f.proof, out = [`${p.here ? 'Measured by codetrace' : "NOT CHECKED HERE: this machine didn't run it, and a file can say anything. The file says that codetrace measured"}: in ${p.where} ${p.what} ${p.got}, expected ${p.want}${p.now ? `, and with the fix ${p.now}` : ''}.`, `${held(p)}. The test ${test(p.tests?.before)}${p.after?.length ? `, with the fix it ${test(p.tests?.after)}` : '. No fix was run'}.`];
  out.push(p.said ? `Expected by ${p.said.file}:${p.said.line}${p.said.committed ? '' : ', which is not committed'}: ${p.said.text.trim()}` : "What was expected is only the reviewer's judgement.");
  return [...out, ...(p.same || []).map((s) => 'The fix left this as it was: ' + s), ...cautions(f).map((s) => 'Note: ' + s)].map(line);
}
export function measured(f: Finding): Ctx { return told(f, 'measured', `Measured: ${f.proof.what} ${f.proof.got}`, () => facts(f).join('\n')); }
/** A finding, with the words of the reviewer apart from what was measured. */
export function finding(f: Finding): Ctx {
  const say = (text: string) => line(viewer.words({ text, evidence: f.evidence }));
  return told(f, 'finding', 'Finding: ' + f.title, () => ["The reviewer's words, which are a claim:", line(`${f.title} (${kindOf(f)})`), say(f.claim), ...(f.impact ? ['Why it matters, in their opinion: ' + say(f.impact)] : []), '', ...(f.proof.proven ? facts(f) : [line('Nothing proves it: ' + (f.proof.reason || 'it was never run.'))])].join('\n'));
}
/** A file that the proof added or the fix changed, or one line of it with those around. */
export function change(f: Finding, c: Change, k = -1): Ctx {
  const all = c.lines || [], l = all[k], from = k < 0 ? 0 : Math.max(0, k - 4), what = c.fix ? `${c.new ? 'A new file' : 'A change'} of the fix that the reviewer proposes` : 'A file that the reviewer added for the proof';
  const row = (x: (typeof all)[0], j: number) => `${j === k ? '>' : ' '}${String(x.n).padStart(5)} ${(c.fix && x.op) || ' '} ${x.t.replaceAll('\t', '  ')}`;
  return told(f, `change:${c.file}:${c.fix ? 'fix' : ''}:${k}`, c.file.split('/').pop() + (l ? `:${c.fix ? l.op : ''}${l.n}` : c.fix ? ', the fix' : ', added'), () => `${what}, not in the repository: ${c.file}${l ? `\nAbout the line marked with >${c.fix && l.op ? `, which it ${l.op === '-' ? 'removes' : 'adds'}` : ''}:` : ''}\n${all.slice(from, k < 0 ? undefined : k + 5).map((x, j) => row(x, from + j)).join('\n')}`);
}

/** Selected lines, one entry for each call or file they are in. */
export function code(lines: Line[]): Ctx[] {
  const by = new Map<string, Line[]>();
  for (const x of lines) { const k = x.run + ':' + x.call + ':' + x.file; by.set(k, [...(by.get(k) || []), x]); }
  return [...by.values()].map((g) => {
    const { file, call, run } = g[0], M = model(run), n = [...new Set(g.map((x) => x.L))].sort((a, b) => a - b), r = ranges(n);
    return made(M, `code:${call}:${file}:${r}`, `${file.split('/').pop()}:${r}`, () => (call >= 0 ? viewer.go(call, n[0]) : viewer.show({ file, line: n[0] })), () => `Lines ${r} of ${file}${foreign(M, file, n)}${call >= 0 ? ', as they ran in ' + head(M, call) : ''}\n${source(M, file, n, call)}`);
  });
}
const ROOM = 60000; // characters of all that is added to one question
/** What of it a question has room for. */
export interface Sent { c: Ctx; text: string; lack: '' | 'shortened' | 'not sent' }
export function fit(items: Ctx[]): Sent[] {
  let room = ROOM;
  return items.map((c) => {
    if (room < 200) return { c, text: '(not sent, the question was too long)', lack: 'not sent' };
    const all = c.text.length <= room, text = all ? c.text : c.text.slice(0, room) + '\n(cut, there is more)'; room -= Math.min(room, c.text.length);
    return { c, text, lack: all && !c.short ? '' : 'shortened' };
  });
}
const sizes = new WeakMap<Trace, Record<string, number>>();
const size = (T: Trace, file: string) => { let s = sizes.get(T); if (!s) sizes.set(T, (s = {})); return (s[file] ??= T.files[file].split('\n').length); };
/** The recording of a run, if the page has it. */
const recording = (at: At | null): Trace | undefined => { const d = viewer.review; if (!d) return viewer.M?.T; const p = at ? d.good.find((f) => f.id === at.id)?.proof : undefined; return (at?.run ? p?.after : p?.before)?.[0]; };
/** A place in the code or a call that an answer names, if it's in the trace. In a review `at` is where the question was asked, and ID#12 or ID/after#12 name another run. */
export function link(ref: string, at: At | null = null): (() => unknown) | null {
  const call = /^(?:([\w-]+)(?:\/(after|before))?)?#(\d+)$/.exec(ref);
  if (call) { const to = call[1] ? { id: call[1], run: call[2] === 'after' ? 'after' : '' } : at; if (call[1] && !viewer.review) return null; const T = recording(to), i = +call[3]; return T && i < T.nodes.length ? there(to, () => viewer.go(i)) : null; }
  const m = /^(.+?):(\d+)(?:-\d+)?$/.exec(ref), T = recording(at); if (!m || !T) return null;
  const path = m[1].replace(/^\.\//, '').replace(T.root + '/', ''), all = Object.keys(T.files), ends = all.filter((f) => f.endsWith('/' + path));
  const file = all.includes(path) ? path : ends.length === 1 ? ends[0] : '';
  return file && +m[2] >= 1 && +m[2] <= size(T, file) ? there(at, () => viewer.show({ file, line: +m[2] })) : null;
}
