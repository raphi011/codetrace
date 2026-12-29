/** The Markdown of an answer as data, so that nothing in it can become HTML. Links and images stay text. */
export type Inline = { k: 'text' | 'code' | 'bold' | 'italic' | 'ref'; t: string };
export type Block =
  | { k: 'p' | 'quote'; of: Inline[] }
  | { k: 'h'; of: Inline[] }
  | { k: 'li'; of: Inline[]; depth: number; mark: string }
  | { k: 'pre'; t: string }
  | { k: 'table'; head: Inline[][]; rows: Inline[][][] }
  | { k: 'hr' };

// Everything here has a limit and starts at a word's start, so that no text takes long.
const REF = /((?<![\w/&#-])(?:[a-z0-9][a-z0-9-]{0,39}(?:\/after|\/before)?)?#\d{1,7}\b|(?<![\w/@~+.-])(?:[\w@~+.-]{0,80}\/){0,20}[\w@+-][\w@+.-]{0,120}\.\w{1,12}:\d{1,7}(?:-\d{1,7})?)/;
const MARKS = /(``(?:[^`]|`(?!`)){1,400}``|`[^`]{1,400}`|\*\*(?:[^*]|\*(?!\*)){1,400}\*\*|(?<![\w*])\*[^*\s][^*]{0,400}\*(?![\w*])|!?\[[^\][]{0,300}\]\([^)\s]{0,500}\))/;
const LONG = 2000;
const isRef = (s: string) => new RegExp('^' + REF.source + '$').test(s);
const refs = (t: string, k: Inline['k']): Inline[] => t.split(REF).filter(Boolean).map((x) => ({ k: isRef(x) ? 'ref' : k, t: x }));

/** Characters that turn the direction of the text can make it read as something else, so they are written out. */
export const plain = (s: string) => s.replace(/\p{Bidi_Control}/gu, (c) => '[U+' + c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0') + ']');

export function inline(s: string): Inline[] {
  const out: Inline[] = [];
  while (s.length > LONG) { const at = s.lastIndexOf(' ', LONG), n = at > 0 ? at : LONG; out.push(...inline(s.slice(0, n))); s = s.slice(n); }
  for (const p of s.split(MARKS)) {
    if (!p) continue;
    const link = /^!?\[([^\]]*)\]\(([^)\s]*)\)$/.exec(p);
    if (/^`/.test(p) && p.length > 2 && p.endsWith('`')) { const t = p.replace(/^`+ ?| ?`+$/g, ''); out.push({ k: isRef(t) ? 'ref' : 'code', t }); }
    else if (/^\*\*.+\*\*$/s.test(p)) out.push(...inline(p.slice(2, -2)).map((x): Inline => (x.k === 'text' ? { ...x, k: 'bold' } : x)));
    else if (/^\*.+\*$/s.test(p)) out.push(...refs(p.slice(1, -1), 'italic'));
    // A link into the code is one, any other shows where it leads.
    else if (link) out.push(...(isRef(link[2].replace(/#L(\d+).*$/, ':$1')) ? [{ k: 'ref' as const, t: link[2].replace(/#L(\d+).*$/, ':$1') }] : isRef(link[1]) ? refs(link[1], 'text') : [{ k: 'text' as const, t: !link[1] || link[1] === link[2] ? link[2] : `${link[1]} (${link[2]})` }]));
    else out.push(...refs(p, 'text'));
  }
  return out;
}
export function blocks(src: string): Block[] {
  const L = plain(src).replace(/\r/g, '').split('\n'), out: Block[] = []; let para: string[] = [];
  const end = () => { if (para.length) out.push({ k: 'p', of: inline(para.join(' ')) }); para = []; };
  const cells = (s: string) => s.trim().replace(/^\||\|$/g, '').split(/(?<!\\)\|/).map((x) => inline(x.trim().replaceAll('\\|', '|')));
  for (let i = 0; i < L.length; i++) {
    const s = L[i], fence = /^\s*(```+|~~~+)/.exec(s); let m: RegExpExecArray | null;
    if (s.length > LONG) para.push(s);
    else if (fence) { end(); const code: string[] = []; while (++i < L.length && !L[i].trim().startsWith(fence[1])) code.push(L[i]); out.push({ k: 'pre', t: code.join('\n') }); }
    else if (!s.trim()) end();
    else if ((m = /^#{1,6}\s+(.*)$/.exec(s))) { end(); out.push({ k: 'h', of: inline(m[1]) }); }
    else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(s)) { end(); out.push({ k: 'hr' }); }
    else if ((m = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/.exec(s))) { end(); let t = m[3]; while (i + 1 < L.length && /^\s+\S/.test(L[i + 1]) && !/^\s*([-*+]|\d+[.)]|```|~~~)(\s|\w|$)/.test(L[i + 1])) t += ' ' + L[++i].trim(); out.push({ k: 'li', of: inline(t), depth: Math.min(4, Math.floor(m[1].length / 2)), mark: /\d/.test(m[2]) ? m[2] : '•' }); }
    else if ((m = /^>\s?(.*)$/.exec(s))) { end(); let t = m[1]; while (i + 1 < L.length && L[i + 1].startsWith('>')) t += ' ' + L[++i].replace(/^>\s?/, ''); out.push({ k: 'quote', of: inline(t) }); }
    else if (s.includes('|') && /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test((L[i + 1] ?? '').slice(0, LONG))) { end(); const rows: Inline[][][] = []; i++; while (i + 1 < L.length && L[i + 1].includes('|')) rows.push(cells(L[++i])); out.push({ k: 'table', head: cells(s), rows }); }
    else para.push(s.trim());
  }
  end(); return out;
}
