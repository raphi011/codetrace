// Recorded values arrive as text such as &orders.Order{ID: "A", Items: [...]}.
export interface Bit { t: string; c: string }

const outside = (s: string, f: (x: string) => string) => s.split(/("(?:[^"\\]|\\.)*")/).map((x, i) => (i % 2 ? x : f(x))).join('');
/** Drops type names, pointers and what wasn't recorded. */
export const tidy = (s: string) => outside(/^error\([\s\S]*\)$/.test(s) ? s.slice(6, -1) : s, (x) => x.replace(/&/g, '').replace(/\b\w+\.\w+(?=\{)/g, '').replace(/\w+: \{…\}(, )?/g, ''));
export const cut = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + '…' : s);
export const isError = (v: string) => /^error\(/.test(v);
/** A value that says nothing. */
export const dull = (s: string) => s === '{…}' || s === 'func' || s === '{}';
/** Splits a value into coloured bits. */
export const bits = (s: string): Bit[] =>
  String(s).split(/("(?:[^"\\]|\\.)*"?|\b[\da-f]{8}-[\da-f-]{27}|\b\d{4}-\d\d-\d\dT[\d:.]+|\b\d[\d.]*\b|\b(?:true|false|nil)\b|[\w\]]+(?=: | = ))/)
    .map((t, i) => ({ t, c: i % 2 ? (t[0] === '"' ? 't-str' : /^[\da-f]{4,8}-\S{12}/.test(t) ? '' : /^\d/.test(t) ? 't-num' : /^(true|false|nil)$/.test(t) ? 't-const' : 't-mut') : '' }))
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
  const o: Record<string, string> = {};
  for (const p of split(m[1])) { const k = pair(p); if (!k) return null; o[k[0]] = k[1]; }
  return o;
}
export interface Change { k: string; a: string; b: string }
export function diff(a: string, b: string, path: string, out: Change[] = []): Change[] {
  if (a === b) return out;
  const x = fields(a), y = fields(b);
  if (x && y) { for (const k of new Set([...Object.keys(x), ...Object.keys(y)])) diff(x[k] ?? 'none', y[k] ?? 'none', path + (/^\w+$/.test(k) ? '.' + k : `[${k}]`), out); return out; }
  out.push({ k: path, a: cut(a, 70), b: cut(b, 160) }); return out;
}
/** A value as a tree for the panel, tidied or as recorded: then `type` has its type. `more` means the recording left something out. A part that can't be read stays text. */
export type Tree = { kind: 'atom'; t: string } | { kind: 'struct' | 'map' | 'list'; type: string; items: { k: string; v: Tree }[]; more: boolean; t: string };
export function parse(s: string): Tree {
  s = s.trim();
  const wrapped = /^error\(([\s\S]*)\)$/.exec(s);
  if (wrapped) { const v = parse(wrapped[1]); return v.kind === 'atom' ? { kind: 'atom', t: s } : { ...v, type: `error(${v.type})`, t: s }; }
  const m = /^(&*(?:[\w.]+(?:\[[^\]]*\])?(?=\{))?)([{[])([\s\S]*)$/.exec(s); if (!m) return { kind: 'atom', t: s };
  const kind = m[2] === '[' ? 'list' : /^&*map$/.test(m[1]) ? 'map' : 'struct';
  const whole = m[3].endsWith(kind === 'list' ? ']' : '}'), body = (whole ? m[3].slice(0, -1) : m[3]).trim(); // a cut value has no end
  if (!body || /^\[\d*\]\w/.test(s)) return { kind: 'atom', t: s };
  const items: { k: string; v: Tree }[] = []; let more = !whole;
  for (const p of split(body)) {
    const x = p.trim(); if (!x) continue;
    if (/^…/.test(x)) { more = true; continue; }
    const k = kind === 'list' ? null : pair(x);
    items.push(k ? { k: k[0], v: parse(k[1]) } : { k: kind === 'list' ? String(items.length) : '', v: parse(x) });
  }
  return items.length ? { kind, type: m[1], items, more, t: s } : { kind: 'atom', t: s };
}
const zero = /^(|""|0|0s|nil|false|\{…?\}|\[\]|map\{\}|func|0001-01-01T.*|0{8}-[0-]+)$/;
/** The few words of a tidied value that fit beside a line of code, or '' when it has none that help. */
export function brief(s: string, max = 40): string {
  if (/^(nil|\{…?\}|func)$/.test(s)) return '';
  const v = parse(s); if (v.kind === 'atom') return s.length <= max && !/[{[]/.test(s) ? s : '';
  if (v.kind === 'list' && s.length <= max && !/\{/.test(s)) return s;
  if (v.kind !== 'struct') return `${v.items.length}${v.more ? '+' : ''} ${v.items.length === 1 ? 'item' : 'items'}`;
  const out: string[] = []; let size = 0, left = v.more;
  for (const x of v.items) { const t = x.v.t, n = x.k.length + t.length + 2; if (x.v.kind === 'atom' && x.k && !zero.test(t) && size + n <= max + 16 && out.length < 3) { out.push(x.k + ': ' + t); size += n; } else left = true; }
  return out.length ? `{${out.join(', ')}${left ? ', …' : ''}}` : '';
}
