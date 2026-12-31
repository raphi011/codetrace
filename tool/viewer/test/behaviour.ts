import { also, behaviour, often, page, place, ranges, reach, told, wayEnds, type Told } from '../src/lib/behaviour';

/** What the page of a function says. */
export function observed(say: (s: string) => void) {
  const b = behaviour!.fn!, o = b.now!;
  const line = (t: Told) => say(`  ${t.given.map((x) => `${x.name} = ${x.value}`).join(', ')} → ${t.gave || t.empty} ${place(b, t.s.at) ?? ''}`);
  say(`${b.name}: ${often(o)} ${reach(b)}`);
  for (const w of o.ways) { say(`${wayEnds(b, w)}, skipped ${ranges(w.skipped)}`); told([w.example, ...w.others]).slice(0, 5).forEach(line); }
  for (const x of o.odd) { say(`odd ${also(x)}`); told(x.shots).forEach(line); }
  say(`never ${ranges(b.never)}`);
  for (const c of [...b.callers, ...b.callees]) say(`page ${page(c.key) ?? ''}`);
}
