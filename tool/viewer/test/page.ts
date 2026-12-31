// Runs the viewer's logic on a trace and prints what the page says: node page.mjs trace.json [atlas | grow | places | objects | origins | chat | values | calls | said (what the agent gets of the calls) | ID of a call to go to]
import { arg, text } from './setup';
import { edge, grow, joined, snippets, type Span } from '../src/lib/around';
import type { Row } from '../src/lib/rows';
import type { Tok } from '../src/lib/tokens';
import { cut, isError, tidy } from '../src/lib/values';
import { viewer } from '../src/lib/viewer.svelte';
import { commit, ended, tag, threw } from '../src/lib/words';
import { mark } from '../src/lib/address';
import { observed } from './behaviour';
import { mapped } from './atlas';
import { call } from '../src/lib/context';
import { calls } from './calls';
import { changed } from './changes';
import { talk } from './chat';
import { objects } from './objects';
import { walk } from './path';
import { origins } from './origins';
import { places } from './places';
import { tell } from './review';
import { listed } from './shelf';
import { values } from './values';

const M = viewer.M!, N = M?.T.nodes, of = () => M, say = (s: string) => console.log(s);

/** A line's tokens with their kinds. Names are plain, as what they're coloured by depends on the language. */
function kinds(l: Tok[]): string {
  const kind: Record<string, string> = { 't-key': 'k:', 't-str': 's:', 't-esc': 's:', 't-num': 'n:', 't-com': 'c:' }, out: { k: string; t: string; def?: number }[] = [];
  for (const x of l) { const k = kind[x.c] || '', z = out[out.length - 1]; if (z && z.k === k && z.def === undefined && x.def === undefined) z.t += x.t; else out.push({ k, t: x.t, def: x.def }); }
  return out.map((x) => x.k + x.t).join(' ');
}
function print(r: Row) {
  const n = N[r.i];
  if (r.t === 'head') { say(`${M.label(r.i)} [${tag(M, r.i, r.open)}]`); say(`    given ${M.args(r.i, 999)}`); say(`    gave ${n.panic ? threw(M, r.i, 999) : M.outs(r.i, 999)}`); }
  if (r.t === 'code') say(`${(r.blank ? '' : String(r.L)).padStart(3)} |  ${r.blank ? '' : (r.toks ?? M.code(M.fn(r.i).file)[r.L - 1]).map((k) => k.t).join('').trimStart()}${r.fold ? '  // ' + r.fold.text : ''}${r.vals.map(([k, v]) => ` [${k} = ${cut(tidy(v), 100)}]`).join('')}`);
  if (r.t === 'round') say(`    Round ${r.n} of ${r.of} ${r.vals}`);
  if (r.t === 'rest') r.texts.forEach((x) => say(`    ${x}`));
  if (r.t === 'ret') say(`    ${ended(M, r.i)} ${n.threw ? tidy(n.threw) : n.out.filter(isError).map(tidy).join(', ')}`);
}

if (arg === 'values') values(JSON.parse(text), say);
else if (arg === 'calls') calls(say);
else if (arg === 'atlas') mapped(say);
else if (arg === 'shelf') listed(say);
else if (arg === 'path') walk(say);
else if (arg === 'behaviour') observed(say);
else if (arg === 'said') M.order.forEach((i) => say(call(i).text));
else if (arg === 'mark') say(mark(M).id);
else if (arg === 'chat') await talk(say);
else if (viewer.review) await tell(viewer.review, say);
else if (viewer.walk) await changed(viewer.walk, say);
else if (arg === 'objects') await objects(say);
else if (arg === 'places') await places(say);
else if (arg === 'origins') await origins(say);
else if (arg === 'grow') { // the story's first step: as told, with all the lines around, and as told again
  const show = M.notes.story[0].show, told = show.map((w): Span => [w.from, w.to]); let spans = [...told];
  const all = () => {
    const next = joined(show, spans), at = (j: number, up: boolean) => { const n = edge(of, show, spans, j, up).next; return n ? `${up ? '↑' : '↓'} ${n} ${n === 1 ? 'line' : 'lines'} ${up ? 'above' : 'below'}` : ''; };
    snippets(of, show, spans, () => viewer.gone).forEach((ls, j) => {
      say(`-- ${j}${j && show[j - 1].call === show[j].call && !next[j] ? ' gap' : ''} ${at(j, true)} ${at(j, false)}`);
      for (const l of ls) say(`${j} ${l.L}${l.out ? ' around' : l.first ? ' ' + l.first : ''} | ${M.raw(M.fn(show[j].call).file)[l.L - 1].trim()}`);
    });
  };
  const press = (j: number, up: boolean, more: boolean) => { spans = spans.with(j, grow(of, show, spans, j, up, more)); };
  all(); say('== grown');
  for (const up of [false, true]) show.forEach((_, j) => { for (let n = 0; edge(of, show, spans, j, up).next; n++) { if (n > 999) throw new Error('grows forever'); press(j, up, true); } });
  all(); say('== back');
  show.forEach((_, j) => { press(j, true, false); press(j, false, false); }); all();
} else {
  viewer.view = 'read'; viewer.setup = true; viewer.open = Object.fromEntries(M.order.map((i) => [i, true]));
  if (arg) await viewer.go(+arg);
  const v = M.T.said, c = commit(M);
  say([v.name, '-', v.tip, ...v.list, ...v.more].join(' ')); if (c) say(`${c.text}. ${c.dirty}`);
  viewer.rows.forEach(print);
  for (const f of Object.keys(M.T.files)) M.code(f).forEach((l) => say(kinds(l)));
}
