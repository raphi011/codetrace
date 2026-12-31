import type { Changes, Review, Trace } from './types';

// What codetrace puts into the page, see ../../../page.go: each value and the code of the runs once, packed as gzip in base64.
type Run = Omit<Trace, 'nodes'> & { code: number; nodes: Record<'in' | 'out' | 'post' | 'vals', unknown>[] };
interface Packed { values: string[]; codes: Partial<Trace>[]; runs: Run[]; review?: Review; changes?: Changes; of?: [number, number][] }

/** What an element of the page holds, unpacked. */
export async function unpack<T>(id: string): Promise<T | null> {
  const t = document.getElementById(id)?.textContent || 'null';
  if (t[0] === 'H') {
    if (!('DecompressionStream' in globalThis)) { document.body.textContent = 'This page needs a browser from 2023 or later.'; throw new Error('no DecompressionStream'); }
    const s = atob(t), b = new Uint8Array(s.length); for (let i = 0; i < b.length; i++) b[i] = s.charCodeAt(i);
    return new Response(new Blob([b]).stream().pipeThrough(new DecompressionStream('gzip'))).json();
  }
  return t[0] === '{' ? JSON.parse(t) : null; // plain in tests
}
async function read(): Promise<Trace | Review | Changes | null> {
  const d = await unpack<Packed>('trace');
  if (!d) return null;
  const { values } = d, put = (l: unknown) => ((l as number[] | null) || []).map((k) => values[k]);
  const runs = d.runs.map((r) => {
    for (const n of r.nodes) { n.in = put(n.in); n.out = put(n.out); n.post = put(n.post); n.vals = ((n.vals as { v: unknown }[] | null) || []).map((x) => { x.v = put(x.v); return x; }); }
    for (const x of r.origin.steps as unknown as Record<string, unknown>[]) for (const k of ['n', 'v', 'h', 'w']) x[k] = values[x[k] as number];
    return { ...r, ...d.codes[r.code] } as unknown as Trace;
  });
  if (d.changes) { d.changes.runs = d.of!.map(([a, b]) => [runs[a] ?? null, runs[b] ?? null]); return d.changes; }
  if (!d.review) return runs[0];
  (d.review.findings ||= []).forEach((f, i) => { const [a, b] = d.of![i]; f.proof.before = a < 0 ? [] : [runs[a]]; f.proof.after = b < 0 ? [] : [runs[b]]; });
  return d.review;
}
export const given = await read();
