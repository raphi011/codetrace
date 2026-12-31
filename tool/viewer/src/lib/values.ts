// Recorded values arrive as text such as &orders.Order{ID: "A", Items: [...]}.
// codetrace takes them apart in the same way, see tidy, split and field in ../../../agent.go. What both have to say is in testdata/values.json.
export interface Bit { t: string; c: string }

/** Words for no value, and those that are values themselves. Older recordings don't say what their language has. */
const nothing = new Set(['nil', 'null', 'None', 'undefined']), said = new Set(['true', 'false', 'True', 'False']);
export const constant = (s: string) => nothing.has(s) || said.has(s);
export const know = (words: string[]) => words.forEach((w) => nothing.add(w));

const outside = (s: string, f: (x: string) => string) => s.split(/("(?:[^"\\]|\\.)*")/).map((x, i) => (i % 2 ? x : f(x))).join('');
/** Drops type names, pointers and what wasn't recorded. */
export const tidy = (s: string) => outside(/^error\([\s\S]*\)$/.test(s) ? s.slice(6, -1) : s, (x) => x.replace(/&/g, '').replace(/(?:[\p{L}\p{N}_$]+(?:<[^"{}]*>)?\.)*[\p{L}\p{N}_$]+(?:<[^"{}]*>|\[[^"{}]*\])?\{/gu, (m) => (m === 'map{' ? m : '{')).replace(/[\p{L}\p{N}_$]+: \{…\}(, )?/gu, ''));
/** Counts whole characters, so none is cut in two. */
export const cut = (s: string, n: number) => { if (s.length <= n) return s; const c = [...s.slice(0, 2 * n + 2)]; return c.length > n ? c.slice(0, n - 1).join('') + '…' : s; };
export const isError = (v: string) => /^error\(/.test(v);
const ids = /\b(?:[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}|[\da-f]{32,})\b/gi;
/** Shortens UUIDs and hashes in the middle. Two that differ in these texts stay different, with a longer end or whole. */
export function shortIds(texts: string[]): (s: string) => string {
  const all = new Set(texts.flatMap((s) => s.match(ids) || [])), short = new Map<string, string>();
  for (const end of [4, 8, 12]) {
    const by = new Map<string, string[]>(); for (const id of all) if (!short.has(id)) { const s = id.slice(0, 8) + '…' + id.slice(-end); by.set(s, [...(by.get(s) || []), id]); }
    for (const [s, l] of by) if (l.length === 1) short.set(l[0], s);
  }
  return (s) => s.replace(ids, (id) => short.get(id) ?? id);
}
/** A value that says nothing. */
export const dull = (s: string) => s === '{…}' || s === 'func' || s === '{}';
/** Splits a value into coloured bits. */
export const bits = (s: string): Bit[] =>
  String(s).split(/("(?:[^"\\]|\\.)*"?|\b[\da-f]{8}-[\da-f-]{27}|\b[\da-fA-F]{8}…[\da-fA-F]{4,12}\b|\b\d{4}-\d\d-\d\dT[\d:.]+|\b\d[\d.]*\b|[\p{L}\p{N}_$\]]+(?=: | = )|[\p{L}_$][\p{L}\p{N}_$]*)/u)
    .map((t, i, all) => ({ t, c: i % 2 ? (t[0] === '"' ? 't-str' : /^[\da-f]{4,8}-\S{12}|^[\da-f]{8}…/i.test(t) ? '' : /^\d/.test(t) ? 't-num' : constant(t) ? 't-const' : /^(?:: | = )/.test(all[i + 1] ?? '') ? 't-mut' : '') : '' }))
    .filter((x) => x.t);
/** The value as words in a sentence: a string loses its quotes. */
export const bare = (v: unknown) => { const s = tidy(String(v)); try { return s[0] === '"' ? String(JSON.parse(s)) : s; } catch { return s; } };

export function split(s: string): string[] {
  const out: string[] = []; let d = 0, q = false, a = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (q) { if (c === '\\') i++; else if (c === '"') q = false; continue; }
    if (c === '"') q = true; else if ('{[('.includes(c)) d++; else if ('}])'.includes(c)) d--;
    else if (c === ',' && !d && s[i + 1] === ' ') { out.push(s.slice(a, i)); a = i + 2; }
  }
  out.push(s.slice(a)); return out;
}
/** Splits `key: value` at the first colon outside of strings and brackets, as a map's key can be a struct. */
function pair(s: string): [string, string] | null {
  let d = 0, q = false;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (q) { if (c === '\\') i++; else if (c === '"') q = false; continue; }
    if (c === '"') q = true; else if ('{[('.includes(c)) d++; else if ('}])'.includes(c)) d--;
    else if (c === ':' && !d && s[i + 1] === ' ') return i ? [s.slice(0, i), s.slice(i + 2)] : null;
  }
  return null;
}
function fields(s: string): Record<string, string> | null {
  const m = /^(?:map)?\{([\s\S]*)\}$/.exec(s); if (!m) return null;
  const all = new Map<string, string[]>();
  for (const p of split(m[1])) { const k = pair(p); if (!k) return null; all.set(k[0], [...all.get(k[0]) || [], k[1]]); }
  return Object.fromEntries([...all].map(([k, l]) => [k, l.length > 1 ? `{several: [${l.sort().join(', ')}]}` : l[0]])); // different keys that look the same
}
export interface Change { k: string; a: string; b: string }
export function diff(a: string, b: string, path: string, out: Change[] = []): Change[] {
  if (a === b) return out;
  const x = fields(a), y = fields(b);
  if (x && y) { for (const k of new Set([...Object.keys(x), ...Object.keys(y)])) diff(x[k] ?? 'none', y[k] ?? 'none', path + (/^[\p{L}\p{N}_$]+$/u.test(k) ? '.' + k : `[${k}]`), out); return out; }
  out.push({ k: path, a: cut(a, 70), b: cut(b, 160) }); return out;
}
/** `7 ×5` in a list stands for five in a row. `"a" NUL ×9` is one text. */
const run = (x: string) => { const m = /^([\s\S]*\S) ×(\d+)$/.exec(x); return m && !m[1].endsWith(' NUL') ? { v: m[1], n: Number(m[2]) } : { v: x, n: 1 }; };
/** How many elements a value has. */
const size = (v: Tree) => (v.kind === 'atom' ? 0 : v.kind === 'list' ? v.items.reduce((n, x) => { const [a, b] = x.k.split('–').map(Number); return n + (b === undefined ? 1 : b - a + 1); }, 0) : v.items.length);
/** A value as a tree for the panel, tidied or as recorded: then `type` has its type. `more` means the recording left something out. A part that can't be read stays text. */
export type Tree = { kind: 'atom'; t: string } | { kind: 'struct' | 'map' | 'list'; type: string; items: { k: string; v: Tree }[]; more: boolean; t: string };
export function parse(s: string): Tree {
  s = s.trim();
  const wrapped = /^error\(([\s\S]*)\)$/.exec(s);
  if (wrapped) { const v = parse(wrapped[1]); return v.kind === 'atom' ? { kind: 'atom', t: s } : { ...v, type: `error(${v.type})`, t: s }; }
  const m = /^(&*(?:[\p{L}\p{N}_$.]+(?:<[^"{}]*>[\p{L}\p{N}_$.]*|\[[^"{}]*\])?(?=\{))?)([{[])([\s\S]*)$/u.exec(s); if (!m) return { kind: 'atom', t: s };
  const kind = m[2] === '[' ? 'list' : /^&*map$/.test(m[1]) ? 'map' : 'struct';
  const whole = m[3].endsWith(kind === 'list' ? ']' : '}'), body = whole ? m[3].slice(0, -1) : m[3]; // a cut value has no end
  if (!body.trim() || /^\[\d*\]\w/.test(s)) return { kind: 'atom', t: s };
  const items: { k: string; v: Tree }[] = []; let more = !whole, count = 0;
  for (const p of split(body)) {
    const x = p.trim(); if (!x) continue;
    if (/^…/.test(x)) { more = true; continue; }
    const k = kind === 'list' ? null : pair(x);
    if (kind === 'list') { const r = run(x); items.push({ k: r.n > 1 ? `${count}–${count + r.n - 1}` : String(count), v: parse(r.v) }); count += r.n; continue; }
    items.push(k ? { k: k[0], v: parse(k[1]) } : { k: '', v: parse(x) });
  }
  return items.length ? { kind, type: m[1], items, more, t: s } : { kind: 'atom', t: s };
}
const none = (s: string) => nothing.has(s) || /^(\{…?\}|func)$/.test(s), zero = (s: string) => none(s) || /^(|""|0|0s|false|False|\[\]|map\{\}|0001-01-01T.*|0{8}-[0-]+)$/.test(s);
/** The few words of a tidied value that fit beside a line of code, or '' when it has none that help. */
export function brief(s: string, max = 40): string {
  if (none(s)) return '';
  const v = parse(s); if (v.kind === 'atom') return s.length <= max && !/[{[]/.test(s) ? s : '';
  if (v.kind === 'list' && s.length <= max && !/\{/.test(s)) return s;
  if (v.kind !== 'struct') return `${size(v)}${v.more ? '+' : ''} ${size(v) === 1 ? 'item' : 'items'}`;
  const out: string[] = []; let len = 0, left = v.more;
  for (const x of v.items) { const t = x.v.t, n = x.k.length + t.length + 2; if (x.v.kind === 'atom' && x.k && !zero(t) && len + n <= max + 16 && out.length < 3) { out.push(x.k + ': ' + t); len += n; } else left = true; }
  return out.length ? `{${out.join(', ')}${left ? ', …' : ''}}` : '';
}
