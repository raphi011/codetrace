import { holds, kind, matching, shelf } from '../src/lib/shelf.svelte';

/** What the start page says of each recording, and what its filter finds. */
export function listed(say: (s: string) => void) {
  const all = shelf.list!.cards; say(''); for (const c of all) say(`${kind(c)} ${c.title}: ${holds(c)}`);
  for (const q of ['pay DEV', 'b.json', 'nothing', 'review']) say(`"${q}" finds ${matching(all, q).map((c) => c.name).join()}`);
}
