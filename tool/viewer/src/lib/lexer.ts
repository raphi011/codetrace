import type { Syntax } from './types';

/** What a piece of source is, by its looks alone. `raw` is a string in which a backslash means nothing. */
export type Kind = 'space' | 'com' | 'str' | 'raw' | 'num' | 'key' | 'id' | 'op';
type Out = (t: string, kind: Kind) => void;

const WORD = /[\p{L}_$][\p{L}\p{N}_$]*/uy, PLAIN = /[\p{L}_][\p{L}\p{N}_]*/uy, SPACE = /\s+/y;
const REGEX = /\/(?![*\/])(?:[^\\\/[\n]|\\[^\n]|\[(?:[^\]\\\n]|\\[^\n])*\])+\/\w*/y;
const NUM = /0[xXbBoO][\da-fA-F_.]+(?:[pP][+-]?\d+)?\w*|(?:\d[\d_]*(?:\.\d[\d_]*)?|(?<![\w)\].])\.\d[\d_]*)(?:[eE][+-]?\d+)?\w*/y;
const CHAR = /^\\(?:u\{?[\da-fA-F]+\}?|U[\da-fA-F]{8}|x[\da-fA-F]+|[0-7]+|[^\n])/;
const take = (re: RegExp, s: string, i: number) => { re.lastIndex = i; return re.exec(s)?.[0] ?? ''; };

/** Splits source into comments, strings, numbers and names by the syntax its adapter gave for the file. The code in a string, as in "$name", comes out as code. */
export function lex(s: string, x: Partial<Syntax>, out: Out): void {
  const strings = [...(x.strings || [])].sort((a, b) => b.open.length - a.open.length), keys = new Set(x.keywords);
  // Reads one string, and returns where it ended, or 0 if it isn't one.
  const string = (i: number, q: NonNullable<Syntax['strings']>[number]): number => {
    const kind = q.escape ? 'str' : 'raw'; let a = i, j = i + q.open.length;
    if (q.char) {
      const m = (q.escape && CHAR.exec(s.slice(j, j + 14))) || /^[^\n]/u.exec(s.slice(j, j + 2)); if (!m || !s.startsWith(q.close, j + m[0].length)) return 0;
      j += m[0].length + q.close.length; out(s.slice(i, j), kind); return j;
    }
    while (j < s.length) {
      if (q.escape && s[j] === '\\') { j += 2; continue; }
      if (s.startsWith(q.close, j)) { j += q.close.length; while (q.close.length > 1 && s.startsWith(q.close[0], j) && new Set(q.close).size === 1) j++; break; }
      if (s[j] === '\n' && !q.lines) break;
      const h = q.holes?.find((y) => s.startsWith(y[0], j) && (y[1] || take(PLAIN, s, j + y[0].length)));
      if (h) {
        out(s.slice(a, j + h[0].length), kind); j += h[0].length;
        if (h[1]) j = code(j, h[1]); else { const w = take(PLAIN, s, j); out(w, 'id'); j += w.length; }
        a = j; continue;
      }
      j++;
    }
    j = Math.min(j, s.length); if (j > a) out(s.slice(a, j), kind); return j;
  };
  // Reads code up to `end`, which closes a hole in a string, and returns where it stopped.
  const code = (i: number, end: string): number => {
    let value = false; // the token before was a value, so a slash divides
    for (let deep = 0; i < s.length;) {
      if (end && !deep && s.startsWith(end, i)) return i;
      if (end) { if (s[i] === '{') deep++; else if (s[i] === '}') deep--; }
      let t = take(SPACE, s, i); if (t) { out(t, 'space'); i += t.length; continue; }
      // The longest start wins, as Lua's --[[ is no comment to the end of the line.
      let rest = ''; for (const c of x.line || []) if (c.length > rest.length && s.startsWith(c, i)) rest = c;
      let block: [string, string] | undefined; for (const c of x.block || []) if (c[0].length > (block ? block[0] : rest).length && s.startsWith(c[0], i)) block = c;
      if (block) {
        let j = i + block[0].length;
        for (let n = 1; j < s.length && n;) if (s.startsWith(block[1], j)) { n--; j += block[1].length; } else if (x.nested && s.startsWith(block[0], j)) { n++; j += block[0].length; } else j++;
        out(s.slice(i, j), 'com'); i = j; continue;
      }
      if (rest) { const e = s.indexOf('\n', i), j = e < 0 ? s.length : e; out(s.slice(i, j), 'com'); i = j; continue; }
      let j = 0; for (const q of strings) if (s.startsWith(q.open, i) && (j = string(i, q))) break;
      if (j) { i = j; value = true; continue; }
      if (x.regex && !value && (t = take(REGEX, s, i))) { out(t, 'raw'); i += t.length; value = true; continue; }
      let kind: Kind = 'num';
      if (!(t = take(NUM, s, i))) { if ((t = take(WORD, s, i))) kind = keys.has(t) ? 'key' : 'id'; else { t = String.fromCodePoint(s.codePointAt(i)!); kind = 'op'; } }
      out(t, kind); i += t.length; value = kind === 'num' || kind === 'id' || (kind === 'op' && ')]}'.includes(t));
    }
    return i;
  };
  code(0, '');
}
