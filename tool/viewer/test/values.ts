import { cut, dull, parse, tidy, type Tree } from '../src/lib/values';

interface Case { v: string; tidy: string; cut?: string; dull?: boolean; parts: Record<string, string> }
/** Prints where the page makes something else of a value than testdata/values.json says. */
export function values(cases: Case[], say: (s: string) => void) {
  for (const c of cases) {
    const t = tidy(c.v); if (t !== c.tidy || dull(t) !== !!c.dull) say(`${c.v} is ${t}, says nothing ${dull(t)}`);
    if (c.cut && cut(t, 4) !== c.cut) say(`${t} is cut to ${cut(t, 4)}`);
    for (const [path, want] of Object.entries(c.parts)) {
      let x: Tree | undefined = parse(t);
      for (const [, name, key] of path.matchAll(/\.((?:Base\.)?[^.[]+)|\[("[^"]*"|\d+)\]/g)) { const k = name ?? key; x = x?.kind === 'atom' ? undefined : x?.items.find((i) => i.k === k || i.k.startsWith(k + '–'))?.v; }
      if (x?.t !== want) say(`${t}${path} is ${x?.t}`);
    }
  }
}
