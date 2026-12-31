import { at as origin } from './origins';
import type { Model } from './model';
import type { Show } from './types';
import { brief, cut, isError, tidy } from './values';

/** The first and the last line that a snippet of the story shows. */
export type Span = [from: number, to: number];
export const MORE = 10;
/** The run that a snippet is from: a finding's step can show two of them. */
export type Of = (w: Show) => Model;

/** How far a snippet can grow: to the ends of its file, or up to the lines that another snippet shows. */
export function reach(of: Of, show: Show[], spans: Span[], j: number): Span {
  const w = show[j], M = of(w), file = M.fn(w.call).file, raw = M.raw(file), [a, b] = spans[j];
  let lo = 1, hi = raw.length > 1 && !raw[raw.length - 1] ? raw.length - 1 : raw.length;
  show.forEach((x, i) => {
    // Two calls of one function show the same lines on purpose.
    if (i === j || of(x) !== M || M.fn(x.call).file !== file || (x.call !== w.call && x.from <= w.to && x.to >= w.from)) return;
    const [c, d] = spans[i]; if (c < a) lo = Math.max(lo, Math.min(a, d + 1)); if (d > b) hi = Math.min(hi, Math.max(b, c - 1));
  });
  return [lo, Math.max(hi, b)];
}
/** Moves one edge of a snippet out by a few lines, or back to where the story has it. */
export function grow(of: Of, show: Show[], spans: Span[], j: number, up: boolean, more: boolean): Span {
  const w = show[j], [a, b] = spans[j], [lo, hi] = reach(of, show, spans, j);
  return up ? [more ? Math.max(lo, a - MORE) : w.from, b] : [a, more ? Math.min(hi, b + MORE) : w.to];
}
/** What can be done at an edge: `next` lines would come with a press, `added` ones can go away. */
export function edge(of: Of, show: Show[], spans: Span[], j: number, up: boolean): { next: number; added: number } {
  const w = show[j], [a, b] = spans[j], [lo, hi] = reach(of, show, spans, j);
  return { next: Math.min(MORE, up ? a - lo : hi - b), added: up ? w.from - a : b - w.to };
}
/** Snippets of a call that grew together read as one. */
export const joined = (show: Show[], spans: Span[]) => spans.map((s, j) => j > 0 && show[j - 1].call === show[j].call && show[j - 1].in === show[j].in && spans[j - 1][1] + 1 === s[0]);

/** `out` is a line around the call, which the recording says nothing about. `note` starts a run of them. */
export interface Line { L: number; on: boolean; ran: boolean; out: boolean; note: boolean; indent: number; /** What to say where lines begin that didn't run. */ first: string; vals: { n: string; t: string; full: string; bad: boolean; at?: string }[] }
/** The lines of a step's snippets. */
export function snippets(of: Of, show: Show[], spans: Span[], gone: (w: Show) => boolean[]): Line[][] {
  const next = joined(show, spans);
  // Those that read as one share their indentation.
  const bases = show.map((w, j) => { const M = of(w), file = M.fn(w.call).file, raw = M.raw(file); let m = Infinity; for (let L = spans[j][0]; L <= spans[j][1]; L++) if (raw[L - 1]?.trim()) m = Math.min(m, M.indent(file, L)); return m; });
  for (let j = 1; j < show.length; j++) if (next[j]) bases[j] = Math.min(bases[j], bases[j - 1]);
  for (let j = show.length - 1; j > 0; j--) if (next[j]) bases[j - 1] = Math.min(bases[j], bases[j - 1]);
  return show.map((w, j) => {
    const M = of(w), n = M.T.nodes[w.call], f = M.fn(w.call), [from, to] = spans[j], gap = (L: number) => ({ no: "didn't run", unknown: 'may have run', yes: '', lit: '' })[M.status(w.call, L, n.from, n.to + 1)];
    return Array.from({ length: to - from + 1 }, (_, d) => from + d).map((L) => {
      const indent = Math.max(0, M.indent(f.file, L) - bases[j]);
      if (L < f.line || L > f.end) return { L, on: false, ran: true, out: true, note: L === from || L === f.end + 1, first: '', indent, vals: [] };
      const on = !!w.mark?.includes(L), off = gap(L), o: Record<string, [string, string]> = {};
      if (on) n.vals.forEach((v, x) => { if (v.line === L) v.n.forEach((name, q) => { o[name] = [v.v[q], origin.set(w.call, x, q)]; }); });
      const said = Object.entries(o).map(([name, [v, at]]): [string, string, string] => [name, v, at]);
      // A line that sets nothing can still have called something: what came back stands for it.
      const back = on && !said.length ? M.kids[w.call].filter((k) => M.T.nodes[k].line === L && !gone(w)[k] && !M.T.nodes[k].go).at(-1) : undefined;
      if (back !== undefined) said.push(...M.T.nodes[back].out.map((v, q): [string, string, string] => ['→', v, origin.gave(back, q)]));
      // Only the words that help beside a line: a press shows all of it.
      const vals = said.map(([name, v, at]) => ({ n: name, t: isError(v) ? cut(tidy(v), 60) : brief(tidy(v)), full: v, bad: isError(v), at })).filter((x) => x.t);
      return { L, on, ran: !off, out: false, note: false, first: L === from || L === f.line || gap(L - 1) !== off ? off : '', indent, vals };
    });
  });
}
