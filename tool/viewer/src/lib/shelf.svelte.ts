import { plain } from './markdown';

// The other recordings and reviews that codetrace serve found. A page that is a file knows of none.

/** What the list says of a file, see card in shelf.go. */
export interface Card {
  id: string; kind: 'trace' | 'review' | 'path' | 'changes'; title: string; name: string; project: string; lang: string; date: string;
  git: { commit: string; branch?: string; subject: string; dirty?: boolean } | null;
  calls: number; steps: number; findings: Record<string, number> | null; states?: Record<string, number>; proven: number; changed: number; closed: string; bad: string; do: string; /** The project whose map leads to it. */ in?: string;
}
/** A project with an index, whose map leads to all else that is known of it. See atlas_serve.go. */
export interface Project { id: string; name: string; dir: string; date: string; recordings: number }
export interface List { projects?: Project[]; cards: Card[]; cut: boolean; places: string[] }

const count = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
const RANKS = ['high', 'medium', 'low'];

/** What kind of page it is: one with a story, one to read, a path through several, a review, or what a branch changes. */
export const kind = (c: Card) => (c.kind === 'path' ? 'Path' : c.kind === 'review' ? 'Review' : c.kind === 'changes' ? 'Changes' : c.steps ? 'Story' : 'Recording');
/** How much is in it. */
export function holds(c: Card): string {
  if (c.kind === 'path') return count(c.steps, 'stop');
  if (c.kind === 'trace') return c.steps ? `${count(c.steps, 'step')}, ${count(c.calls, 'call')}` : count(c.calls, 'call');
  if (c.kind === 'changes') { const s = c.states ?? {}, all = Object.values(s).reduce((a, b) => a + b, 0); return `${count(all, 'changed function')}, ${s.differs || 'none'} seen to behave differently`; }
  const f = c.findings ?? {}, all = Object.values(f).reduce((a, b) => a + b, 0), by = RANKS.filter((r) => f[r]).map((r) => `${f[r]} ${r}`).join(', ');
  return `${count(all, 'finding')}${by ? ' (' + by + ')' : ''}, ${c.proven ? (c.proven === all ? '' : c.proven + ' ') + 'proven, says the file' : 'none proven'}`;
}
/** Those that have every word of the text somewhere. */
export function matching(cards: Card[], text: string): Card[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean); if (!words.length) return cards;
  return cards.filter((c) => { const hay = [c.title, c.name, c.project, c.lang, c.date, kind(c), c.git?.commit, c.git?.branch, c.git?.subject].join(' ').toLowerCase(); return words.every((w) => hay.includes(w)); });
}
/** Titles come from files that anyone can have written. */
const tidy = (l: List): List => ({ ...l, projects: (l.projects ?? []).map((p) => ({ ...p, name: plain(p.name), dir: plain(p.dir) })), cards: l.cards.map((c) => ({ ...c, title: plain(c.title) || 'Without a title', name: plain(c.name), project: plain(c.project), do: plain(c.do), closed: plain(c.closed), bad: plain(c.bad), git: c.git && { ...c.git, branch: plain(c.git.branch || ''), subject: plain(c.git.subject) } })) });

class Shelf {
  private data = (() => { try { return JSON.parse(document.getElementById('shelf')?.textContent || 'null') as { id?: string; why?: string; note?: string; list?: List; project?: string; map?: { name: string; href: string } } | null; } catch { return null; } })();
  /** Whether there is a list to go to. */
  readonly on = !!this.data;
  /** The list, if this is its page, and why it's shown instead of what was asked for. */
  readonly list = this.data?.list ? tidy(this.data.list) : null; readonly note = plain(this.data?.note || '');
  /** The project that a map is of. */
  readonly project = this.data?.project || '';
  /** The map of the project that a branch is of. */
  readonly map = this.data?.map ? { name: plain(this.data.map.name), href: this.data.map.href } : null;
  /** Why this recording has no chat and no editors. */
  readonly why = plain(this.data?.why || '');
  /** The other recordings that can be opened, once they were asked for. */
  others = $state.raw<Card[]>([]);
  /** Addresses are relative, so that the page needn't know its key. */
  readonly home = '../';
  href(c: Card) { return (this.list ? '' : '../') + c.id + '/'; }
  /** Asks the server what there is now. */
  async look() {
    if (!this.on || this.list) return;
    try { const r = await fetch('../list'); if (r.ok) this.others = tidy((await r.json()) as List).cards.filter((c) => !c.bad && c.id !== this.data!.id); } catch { /* it isn't running any more, so there is nowhere to go */ }
  }
}
export const shelf = new Shelf();
