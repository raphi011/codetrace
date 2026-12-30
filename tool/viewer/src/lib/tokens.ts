import { lex } from './lexer';
import type { Def, Trace } from './types';
import { constant } from './values';

/** One coloured piece of a source line. `def` points into trace.defs. */
export interface Tok { t: string; c: string; def?: number }

const TYPES = new Set('any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr'.split(' '));
const FUNCS = new Set('append cap clear close complex copy delete imag len make max min new panic print println real recover'.split(' '));
const CONSTS = new Set(['true', 'false', 'nil', 'iota']);

const ASCII = /^[\x00-\x7f]*$/, UTF8 = new TextEncoder();
/** How many bytes a text has, which is what columns count. */
const size = (s: string) => (ASCII.test(s) ? s.length : UTF8.encode(s).length);
/** Turns a column, which counts bytes from 1, into a place in the line. */
export function chars(s: string, col: number): number { let i = 0; for (const c of s) { if ((col -= size(c)) < 1) break; i += c.length; } return i; }

/**
 * Colours source by meaning, not by looks: trace.refs holds what the language's own tools resolved each
 * identifier to. Go's say what a name is, so a type, a function, a field, a constant and a parameter all
 * differ even where they're spelled alike. What wasn't resolved falls back to the syntax around it.
 */
export function tokenize(T: Trace, file: string): Tok[][] {
  const src = T.files[file], go = T.lang.id === 'go', at = new Map((T.refs[file] || []).map((r) => [r[0] + ':' + r[1], r[3]]));
  // Parameters, receivers and named results, by the lines that know them.
  const own = T.fns.filter((f) => f.file === file).map((f) => ({ from: f.line, to: go ? f.body : f.end, names: new Set([...f.params, ...f.results]) }));
  const param = (line: number, name: string) => name !== '_' && own.some((f) => line >= f.from && line <= f.to && f.names.has(name));
  const lines: Tok[][] = [[]]; let col = 1, pos = 0; // the column in bytes, and the place in the source after this token
  // Go's declarations aren't in refs, so remember what the code is inside of: a struct's fields, a const block, or neither.
  const inside: string[] = []; let first = true, decl = '', word = '', prev = '';
  const put = (t: string, c: string, name?: (def: number | undefined) => string) => t.split('\n').forEach((p, i) => {
    if (i) { lines.push([]); col = 1; }
    if (!p) return;
    const L = lines[lines.length - 1], def = name ? at.get(lines.length + ':' + col) : undefined, z = L[L.length - 1];
    if (name) c = name(def);
    if (def === undefined && z && z.c === c && z.def === undefined) z.t += p; else L.push({ t: p, c, def });
    col += size(p);
  });
  const some = (t: string, by: RegExp, odd: string) => t.split(by).forEach((p, i) => p && put(p, i % 2 ? odd : 't-str'));
  const ESCAPE = go ? /(\\(?:x[\da-fA-F]{2}|u[\da-fA-F]{4}|U[\da-fA-F]{8}|[0-7]{3}|.)|%[-+#0]*(?:\d+|\*)?(?:\.(?:\d+|\*)?)?(?:\[\d+\])?[a-zA-Z%])/ : /(\\(?:x[\da-fA-F]{2}|u\{[\da-fA-F]+\}|u[\da-fA-F]{4}|.))/;
  lex(src, T.lang.syntax[file.split('.').pop()!] || {}, (t, kind) => {
    pos += t.length; const end = pos;
    if (kind === 'space') { put(t, ''); if (t.includes('\n')) { first = true; if (!inside.length) decl = ''; } return; }
    if (kind === 'com') return put(t, 't-com');
    if (kind === 'str') some(t, ESCAPE, 't-esc');
    else if (kind === 'raw') { if (go && inside[inside.length - 1] === 'struct') some(t, /([\w.-]+)(?=:")/, 't-field'); else put(t, 't-str'); } // a struct tag's keys stand out from their values
    else if (kind === 'num') put(t, 't-num');
    else if (kind === 'key') { put(t, 't-key'); word = t; if (!inside.length && /^(const|var|type|func)$/.test(t)) decl = t; }
    else if (kind === 'id') {
      const next = src[end], was = prev;
      if (!go) put(t, '', (def) => (def !== undefined && FIRM.test(T.defs[def].kind ?? '') && meaning(T.defs[def], file, t, param)) || looks(t, /\S/.exec(src.slice(end, end + 9))?.[0] ?? '', was, was !== '.' && param(lines.length, t), def !== undefined));
      else {
        const after = /\S/.exec(src.slice(end, end + 40))?.[0] ?? '', where = inside[inside.length - 1], start = first || (prev === ',' && word === 'names');
        put(t, '', (def) => {
          if (def !== undefined) return meaning(T.defs[def], file, t, param);
          if (where === 'struct' && start && after !== '.' && next !== '\n' && next !== undefined && !/[`/]/.test(after)) { word = 'names'; return 't-field'; }
          if ((where === 'const' && start) || was === 'const') { word = 'names'; return 't-const'; }
          if (where === 'type' && start) return 't-type';
          if (was !== '.' && param(lines.length, t)) return 't-param';
          if (next === ':' && src[end + 1] === '\n' && start) return 't-const'; // a label
          return guess(t, next, was);
        });
      }
    } else {
      put(t, 't-op');
      if (t === '{') inside.push(word === 'struct' || word === 'interface' ? word : 'block'); else if (t === '(') inside.push(!inside.length && prev === decl && /^(const|type)$/.test(decl) ? decl : 'paren');
      else if ('})'.includes(t)) inside.pop();
      if (t !== ',') word = '';
    }
    first = false; prev = t;
  });
  return lines;
}
/** Kinds that tell more than how a name is written. A field in capitals is a constant in most languages. */
const FIRM = /^(type|func|const|param|package)$/;
/** What the language's own tools say a name is. */
function meaning(d: Def, file: string, name: string, param: (line: number, name: string) => boolean): string {
  const k = d.kind ?? d.sig.slice(0, d.sig.indexOf(' ')); // older recordings of Go have it there
  if (k === 'type') return 't-type';
  if (k === 'func') return 't-func';
  if (k === 'field') return 't-field';
  if (k === 'const') return 't-const';
  if (k === 'label') return 't-const';
  if (k === 'package') return 't-pkg';
  if (k === 'param') return 't-param';
  if (k === 'var' && d.file === file && param(d.line!, name)) return 't-param';
  return '';
}
function guess(name: string, next: string, prev: string): string {
  if (prev !== '.') { if (TYPES.has(name)) return 't-type'; if (CONSTS.has(name)) return 't-const'; if (FUNCS.has(name) && next === '(') return 't-func'; }
  if (prev === 'func' || next === '(') return 't-func';
  if (prev === 'type') return 't-type';
  if (prev !== '.' && next === '.' && /^[a-z]\w*$/.test(name)) return 't-pkg';
  return '';
}
/** What a name is in any other language, going by the habits that most of them share. */
function looks(name: string, next: string, prev: string, param: boolean, known: boolean): string {
  if (prev !== '.' && constant(name)) return 't-const';
  if (param) return 't-param';
  if (/^\p{Lu}[\p{Lu}\p{N}_]+$/u.test(name)) return 't-const';
  if (/^\p{Lu}/u.test(name)) return 't-type';
  if (next === '(' || (known && next === '{')) return 't-func';
  return known ? 't-field' : '';
}
