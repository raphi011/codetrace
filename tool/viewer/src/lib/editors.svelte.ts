import type { Model } from './model';
import type { Panel } from './viewer.svelte';

// The editors of the machine that made the page. See ../../../editor.go.

export interface Editor { id: string; name: string; url?: string; term?: boolean; args: string[] }
export interface Place { file: string; line: number; col: number }

const read = (): Editor[] => { try { const d = JSON.parse(document.getElementById('editors')?.textContent || 'null'); return Array.isArray(d?.editors) ? d.editors : []; } catch { return []; } };

class Editors {
  readonly list = read();
  /**
   * Starts any of them, where a server on this machine does it. It resolves to '' or to why it didn't open.
   * `anyway` is for a file that has changed, which the reader was told. Without it a page can only follow links.
   */
  start = $state.raw<((id: string, at: Place, M: Model, anyway: boolean) => Promise<string>) | null>(null);

  /** What pressing one does: opens the file, or copies the command that would. */
  opens(e: Editor) { return !!this.start || !!e.url; }
  /** The one that was used last, else the first that opens. */
  pick(id: string): Editor | undefined { return this.list.find((e) => e.id === id) ?? this.list.find((e) => this.opens(e)) ?? this.list[0]; }
  /** How a file is on the disk, as far as the page was told when it was made. */
  state(M: Model, file: string): '' | 'changed' | 'gone' { return M.T.disk?.[file] ?? ''; }
}
export const editors = new Editors();

const path = (M: Model, at: Place) => M.T.root.replace(/[\\/]+$/, '') + '/' + at.file;
export function link(e: Editor, M: Model, at: Place): string {
  const p = path(M, at).replaceAll('\\', '/').split('/').map(encodeURIComponent).join('/'); return `${e.url}${p.startsWith('/') ? '' : '/'}${p}:${at.line}:${at.col}`;
}
/** The command to paste into a shell. */
export function command(e: Editor, M: Model, at: Place): string {
  const put: Record<string, string> = { file: path(M, at), line: '' + at.line, col: '' + at.col, col0: '' + (at.col - 1) };
  return e.args.map((a) => a.replace(/\{(file|line|col|col0)\}/g, (_, k: string) => put[k])).map((a) => (/^[\w@%+=:,./-]+$/.test(a) ? a : `'${a.replaceAll("'", `'\\''`)}'`)).join(' ');
}
/** The column of what a line is about: the name that is defined there, else its first character. */
export function column(M: Model, file: string, line: number, p?: Panel): number {
  const s = M.raw(file)[line - 1] ?? '', first = Math.max(0, s.search(/\S/)) + 1; if (!p || !('def' in p) || p.def === undefined) return first;
  const name = M.T.fns.find((f) => f.file === file && f.line === line)?.name.split('.').pop(), words = new Set(M.T.defs[p.def].sig.match(/[\p{L}\p{N}_$]+/gu));
  let at = 1; for (const k of M.code(file)[line - 1] ?? []) { if (name ? k.t === name : /^t-(type|func|const|field)$/.test(k.c) && words.has(k.t)) return at; at += k.t.length; } return first;
}
