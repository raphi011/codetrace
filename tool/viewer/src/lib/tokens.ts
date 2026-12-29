import type { Def, Trace } from './types';

/** One coloured piece of a source line. `def` points into trace.defs. */
export interface Tok { t: string; c: string; def?: number }

const KEY = new Set('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var'.split(' '));
const TYPES = new Set('any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr'.split(' '));
const FUNCS = new Set('append cap clear close complex copy delete imag len make max min new panic print println real recover'.split(' '));
const CONSTS = new Set(['true', 'false', 'nil', 'iota']);

/**
 * Colours Go by meaning, not by looks: trace.refs holds what Go's type checker resolved each
 * identifier to, so a type, a function, a field, a constant and a parameter all differ even
 * where they're spelled alike. What it didn't resolve falls back to the syntax around it.
 */
export function tokenize(T: Trace, file: string): Tok[][] {
  const src = T.files[file], at = new Map((T.refs[file] || []).map((r) => [r[0] + ':' + r[1], r[3]]));
  // Parameters, receivers and named results, by the lines of the signature that declares them.
  const own = T.fns.filter((f) => f.file === file).map((f) => ({ from: f.line, to: f.body, names: new Set([...(f.params || []), ...(f.results || [])]) }));
  const param = (line: number, name: string) => name !== '_' && own.some((f) => line >= f.from && line <= f.to && f.names.has(name));
  const lines: Tok[][] = [[]]; let col = 1; // in bytes, as Go counts
  const enc = new TextEncoder(), size = (s: string) => enc.encode(s).length;
  // Declarations aren't in refs, so remember what the code is inside of: a struct's fields, a const block, or neither.
  const inside: string[] = []; let first = true, decl = '', word = '';
  const put = (t: string, c: string, name?: (def: number | undefined) => string) => t.split('\n').forEach((p, i) => {
    if (i) { lines.push([]); col = 1; }
    if (!p) return;
    const L = lines[lines.length - 1], def = name ? at.get(lines.length + ':' + col) : undefined, z = L[L.length - 1];
    if (name) c = name(def);
    if (def === undefined && z && z.c === c && z.def === undefined) z.t += p; else L.push({ t: p, c, def });
    col += size(p);
  });
  const re = /(\/\/[^\n]*|\/\*[\s\S]*?\*\/)|("(?:[^"\\\n]|\\.)*"|`[^`]*`|'(?:[^'\\\n]|\\.)*')|(\b0[xXbBoO][\da-fA-F_.]+(?:[pP][+-]?\d+)?|(?:\b\d[\d_]*(?:\.[\d_]*)?|(?<![\w)\]])\.\d[\d_]*)(?:[eE][+-]?\d+)?i?)|([\p{L}_][\p{L}\p{N}_]*)|(\s+)|([\s\S])/gu;
  let m: RegExpExecArray | null, prev = '';
  while ((m = re.exec(src))) {
    const [t, com, str, num, id, space] = m;
    if (space) { put(t, ''); if (t.includes('\n')) { first = true; if (!inside.length) decl = ''; } continue; }
    if (com) { put(t, 't-com'); continue; }
    const next = src[re.lastIndex], after = /\S/.exec(src.slice(re.lastIndex, re.lastIndex + 40))?.[0] ?? '';
    if (str) {
      if (t[0] === '`') { // a struct tag's keys stand out from their values
        if (inside[inside.length - 1] === 'struct') t.split(/([\w.-]+)(?=:")/).forEach((p, i) => p && put(p, i % 2 ? 't-field' : 't-str')); else put(t, 't-str');
      } else t.split(/(\\(?:x[\da-fA-F]{2}|u[\da-fA-F]{4}|U[\da-fA-F]{8}|[0-7]{3}|.)|%[-+#0]*(?:\d+|\*)?(?:\.(?:\d+|\*)?)?(?:\[\d+\])?[a-zA-Z%])/).forEach((p, i) => p && put(p, i % 2 ? 't-esc' : 't-str'));
    } else if (num) put(t, 't-num');
    else if (id && KEY.has(t)) { put(t, 't-key'); word = t; if (!inside.length && /^(const|var|type|func)$/.test(t)) decl = t; }
    else if (id) {
      const where = inside[inside.length - 1], start = first || (prev === ',' && word === 'names'), was = prev;
      put(t, '', (def) => {
        if (def !== undefined) return meaning(T.defs[def], file, t, param);
        if (where === 'struct' && start && after !== '.' && next !== '\n' && next !== undefined && !/[`/]/.test(after)) { word = 'names'; return 't-field'; }
        if ((where === 'const' && start) || was === 'const') { word = 'names'; return 't-const'; }
        if (where === 'type' && start) return 't-type';
        if (was !== '.' && param(lines.length, t)) return 't-param';
        if (next === ':' && src[re.lastIndex + 1] === '\n' && start && where !== 'lit') return 't-const'; // a label
        return guess(t, next, was);
      });
    } else {
      put(t, 't-op');
      if (t === '{') inside.push(word === 'struct' || word === 'interface' ? word : 'block'); else if (t === '(') inside.push(!inside.length && prev === decl && /^(const|type)$/.test(decl) ? decl : 'paren');
      else if ('})'.includes(t)) inside.pop();
      if (t !== ',') word = '';
    }
    first = false; prev = t;
  }
  return lines;
}
function meaning(d: Def, file: string, name: string, param: (line: number, name: string) => boolean): string {
  const k = d.sig.slice(0, d.sig.indexOf(' '));
  if (k === 'type') return 't-type';
  if (k === 'func') return 't-func';
  if (k === 'field') return 't-field';
  if (k === 'const') return 't-const';
  if (k === 'label') return 't-const';
  if (k === 'package') return 't-pkg';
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
