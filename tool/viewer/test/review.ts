import { cautions, flags, held, kindOf, test, type Desk } from '../src/lib/review.svelte';
import { viewer } from '../src/lib/viewer.svelte';

/** Walks through a review as a reader would, and prints what the page says on the way. */
export async function tell(d: Desk, say: (s: string) => void) {
  const press = (key: string) => viewer.key({ key, target: null, preventDefault() {} } as unknown as KeyboardEvent);
  const at = () => { const s = d.spot; return d.closed ? 'the overview, after ' + d.last : `${s.id}, ${s.view} ${s.step + 1}, ${s.run || 'before'}, ${viewer.M!.label(viewer.act)}`; };
  say(`closed ${d.closed}`);
  for (const f of d.rest) say(`NOT PROVEN ${f.id}: ${f.proof.reason}`);
  if (!d.good.length) return;
  for (const f of d.good) {
    say(`# ${f.id}: ${kindOf(f)}. ${held(f.proof)}`); for (const x of flags(f)) say('  flag ' + x);
    d.go({ id: f.id }); say('  opened ' + at()); say('  claim ' + viewer.words({ text: f.claim, evidence: f.evidence }));
    say(`  test ${test(f.proof.tests?.before)}${f.proof.after?.length ? ', then ' + test(f.proof.tests?.after) : ''}`); if (f.proof.why) say('  failed ' + f.proof.why); for (const x of cautions(f)) say('  note ' + x);
    f.story.forEach(() => { press('ArrowRight'); say('  step ' + at()); });
    for (const c of f.proof.changes) say(`  ${c.file} is ${d.foreign(c.file, d.model()) || 'the repository\'s'}, then ${d.foreign(c.file, d.model('after')) || 'the repository\'s'}`);
    for (const c of f.proof.changes) if (c.fix && !c.new) say(`  ${c.file} there: ${c.lines!.filter((l) => l.op !== '-').map((l) => { const at = d.inRepository(c.file, l.n, d.model('after')); return l.n + (at.exact ? '=' : '~') + at.line; }).join(' ')}`);
    viewer.see(0); say('  scrolled to ' + at()); viewer.see(f.story.length - 1); say('  scrolled to ' + at());
    f.story.forEach(() => press('ArrowLeft')); say('  back ' + at());
    await viewer.toRead(); if (f.proof.after?.length) { await d.swap('after'); say('  swapped ' + at() + d.from()); await d.swap(''); say('  and back ' + at() + d.from()); }
    viewer.toCalls(); if (f.proof.after?.length) { d.swap('after'); say('  calls ' + at()); const M = viewer.M!; say('  fixed ' + [...new Set(M.order.filter((i) => d.foreign(M.fn(i).file, M, M.fn(i).line, M.fn(i).end) === 'fix').map((i) => M.label(i)))].join()); }
    const was = d.spot; press('Escape'); say('  escape ' + at()); d.go(was); say('  again ' + at()); press('Escape');
  }
  d.go({ id: d.good[0].id }); press(']'); say('] ' + at()); press('['); say('[ ' + at()); press('['); say('[ ' + at());
  viewer.panels = [{ name: 'x', text: 'y' }]; press('Escape'); say('panel ' + viewer.panels.length + ' ' + at()); press('Escape'); say('escape ' + at()); press('Escape'); say('escape ' + at());
  d.go({ id: 'gone' }); say('unknown ' + at());
}
