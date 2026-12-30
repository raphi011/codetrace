import { chat } from '../src/lib/chat.svelte';
import * as from from '../src/lib/context';
import { enlarge } from '../src/lib/enlarge.svelte';
import { nav } from '../src/lib/history.svelte';
import { blocks, inline } from '../src/lib/markdown';
import { viewer } from '../src/lib/viewer.svelte';

/** Asks questions like a reader, with a server and a browser that only answer what they're told to, and prints what was sent and shown. */
export async function talk(say: (s: string) => void) {
  const on: Record<string, ((e: unknown) => void)[]> = {}, stack = [{ url: '', state: null as unknown }]; let k = 0;
  const location = { hash: '', pathname: '/x' }, put = (state: unknown, _: string, url: string) => { stack[k] = { state, url }; location.hash = url === '#' ? '' : url; };
  const go = (d: number) => { if (!stack[k + d]) return; k += d; location.hash = stack[k].url; on.popstate.forEach((f) => f({ state: stack[k].state })); };
  const wait = () => new Promise((f) => setTimeout(f, 20));
  Object.assign(globalThis, {
    innerWidth: 1400, location, history: { get state() { return stack[k].state; }, pushState: (...a: [unknown, string, string]) => { stack.length = ++k; put(...a); }, replaceState: put, go, back: () => go(-1) },
    addEventListener: (t: string, f: (e: unknown) => void) => (on[t] ||= []).push(f), requestAnimationFrame: (f: () => void) => setTimeout(f), getSelection: () => null, window: globalThis,
  });
  nav.start(); const at = (what: string) => say(`${what}: ${location.hash.replace(/&t=\w+/, '')}, chat ${chat.open ? 'open' : 'closed'}`);
  let sent: Record<string, unknown> = {}, reply: () => Response | Promise<Response> = () => new Response('');
  Object.assign(globalThis, { fetch: async (url: string, o: { body: string; headers: Record<string, string> }) => { sent = { url, key: o.headers['X-Codetrace'], ...JSON.parse(o.body) }; return reply(); } });
  const lines = (...a: [string, string?][]) => () => new Response(a.map(([k, t]) => JSON.stringify({ k, t }) + '\n').join('')), last = () => chat.said[chat.said.length - 1];
  const ask = async (text: string) => { chat.text = text; await chat.send(); const m = last(); say(`asked ${sent.url} ${sent.key} ${sent.trace} run "${sent.run}" session "${sent.session}" with ${(sent.context as unknown[]).length}: ${m.text.slice(0, 60)}|${m.changed}|${m.did.join()}|${m.error}`); };
  const press = (key: string, target: unknown = null) => { let used = false; const e = { key, target, get defaultPrevented() { return used; }, preventDefault() { used = true; } } as unknown as KeyboardEvent; if (!chat.key(e)) viewer.key(e); return used; };
  const where = (ref: string, a: from.At | null = null) => { const f = from.link(ref, a); if (!f) return say(`${ref} leads nowhere`); void chat.visit(f); at(ref); };

  if (viewer.review) {
    const d = viewer.review, f = d.good[0]; say(`on ${chat.on}, about ${chat.here()?.name}`); await ask('all?');
    d.go({ id: f.id }); say('here ' + chat.here()!.name); for (const c of [...chat.here()!.make(), from.measured(f), from.change(f, f.proof.changes.find((c) => c.fix)!, 3)]) say(`== ${c.name}\n${c.text}`);
    d.go({ view: 'story', step: f.story.length - 1 }); await ask('why?'); say(`the step says whose words: ${from.step(0).text.includes("in the reviewer's words, which are a claim")}`);
    await viewer.toRead(); await d.swap('after'); const c = from.call(viewer.act); say(`${c.name} | ${c.text.split('\n')[0]}`); say('run ' + from.named(from.spot()));
    d.leave(); at('left'); void c.go(); at('chip'); go(-1); at('back'); where(`${f.id}/after#1`); where(`${f.id}#1`); where('#1', { id: d.good[1].id, run: '' }); where('nothing#1'); where(`${f.id}/after#99999`); where('#1');
    say(await chat.edit('vim', { file: 'a', line: 1, col: 1 }, d.model('after'), false) + 'edit ' + sent.run); return;
  }

  // What is too long is said on the chip, and to the agent.
  const M = viewer.M!, long = 'x'.repeat(100000), items = [from.call(2), ...Array.from({ length: 11 }, (_, i) => from.value('v' + i, long))];
  say(from.fit(items).map((x) => `${x.lack || 'whole'} ${x.text.length}${/\((cut|not sent)[^)]*\)$/.exec(x.text)?.[0] ?? ''}`).join('\n'));
  // A place that isn't in the trace is no link.
  const file = M.fn(2).file, base = file.split('/').pop()!; for (const r of ['#2', '#99999', `${file}:3`, `${base}:3`, `${file}:0`, `${file}:99999`, 'none.go:1', '../etc/passwd.x:1', 'a#2']) where(r);
  say(`with the root ${!!from.link(M.T.root + '/' + file + ':4')}`);
  // Going back in a small window shows the chat again, and beside the page it always stays.
  chat.open = true; where('#3'); go(-1); await wait(); at('back'); Object.assign(globalThis, { innerWidth: 600 }); where('#4'); go(-1); await wait(); at('back'); go(1); await wait(); at('forward'); Object.assign(globalThis, { innerWidth: 1400 });

  reply = lines(['session', 's1'], ['changed', 'a\u{202e}.go'], ['tool', 'Read x'], ['text', 'one '], ['denied', 'Bash'], ['text', 'two'], ['done']); chat.items = [from.call(2)]; await ask('q1');
  reply = lines(['text', 'three'], ['error', 'The answer was cut here, it became too long.']); await ask('q2');
  reply = lines(['text', 'half']); await ask('q3'); reply = () => new Response('Too many', { status: 429 }); await ask('q4'); reply = () => Promise.reject(new TypeError('x')); await ask('q5');
  reply = () => new Response('/r/a.go has changed\n', { status: 412 }); say(await chat.edit('vim', { file: 'a.go', line: 2, col: 3 }, M, false)); say(JSON.stringify(sent)); reply = () => new Response(null, { status: 204 }); say(`opened "${await chat.edit('vim', { file: 'a.go', line: 2, col: 3 }, M, true)}"`);

  // Lines that were selected while the first of them scrolled away: rows leave the page, so what follows comes from the list.
  await viewer.go(M.main); const pane = { matches: (s: string) => s === 'main' }, rows = viewer.rows.flatMap((r) => (r.t === 'code' && !r.blank && !r.after ? [r] : []));
  const el = (r: (typeof rows)[0], number = true) => { const e = { dataset: { file: M.fn(r.i).file, line: '' + r.L, call: '' + r.i }, isConnected: false, closest: (s: string): unknown => (s === '[data-file]' || (s === '[data-no]' && number) ? e : s === 'main, aside' ? pane : null) }; return e; };
  const [a, b] = [rows[1], rows[rows.length - 2]]; Object.assign(document, { elementFromPoint: () => el(b) });
  const down = (r: (typeof rows)[0], shiftKey = false, number = true) => chat.press({ target: el(r, number), button: 0, shiftKey } as unknown as PointerEvent), up = () => chat.release({ clientX: 0, clientY: 900 } as unknown as PointerEvent), many = () => new Set(chat.picked.map((p) => p.call + ':' + p.L)).size;
  down(a, false, false); up(); say(`dragged over code ${many()}`); down(b); up(); say(`a click ${many()}, ${chat.source() === M.raw(M.fn(b.i).file)[b.L - 1]}`); down(a, false, false); say(`a click beside it ${many()}`);
  down(a); up(); const dragged = many(); down(a); chat.cancel(); say(`a scroll ${many()}`); Object.assign(document, { elementFromPoint: () => el(a) }); down(a); up(); say(`one ${many()}`); Object.assign(document, { elementFromPoint: () => el(b) }); down(b, true); up(); say(`with shift the same as dragged ${many() === dragged}`);
  const seen = new Set(rows.slice(1, -1).map((r) => r.i + ':' + r.L)); say(`selected all ${seen.size > 20 && [...seen].every((x) => chat.picked.some((p) => p.call + ':' + p.L === x))}, in ${from.code(chat.picked).length === new Set(rows.slice(1, -1).map((r) => r.i)).size ? 'one part a call' : 'other parts'}`);

  // Escape: a menu, what fills the window, the selection, then the chat.
  const inChat = { closest: (s: string) => (s.includes('[data-chat]') ? {} : null) }, menu = { closest: (s: string) => (s.includes('[role=menu]') ? {} : null) }, picked = () => `${chat.picked.length > 0} ${chat.open}`;
  chat.open = true; let closed = 0; const close = enlarge.close; enlarge.close = () => { closed++; enlarge.el = null; }; enlarge.el = { matches: () => true } as unknown as HTMLElement;
  chat.key({ key: 'Escape', target: menu } as unknown as KeyboardEvent); say('in a menu ' + picked()); press('Escape', inChat); say(`enlarged ${closed} ${picked()}`); press('Escape', inChat); say('selection ' + picked()); press('Escape', inChat); say('chat ' + picked()); enlarge.close = close;
  const act = viewer.act; press('j', inChat); say(`keys in the chat move the page ${viewer.act !== act}`);

  // What an answer can't do.
  const text = (s: string) => blocks(s).map((b) => ('of' in b ? b.k + ' ' + b.of.map((x) => `${x.k}(${x.t})`).join('') : b.k)).join(' / ');
  for (const s of ['<img src=x onerror=1> [a](javascript:1) ![b](http://x/y)', 'see `api/api.go:3` and #2, stock-leak/after#7, not a/#3', 'r\u{202e}esrever\u{2066}', '``a`b`` **#4** [x](api/api.go#L5)']) say(text(s));
  const start = Date.now(); for (const c of ['*', '`', '[', '#', 'a/', 'a-', '|', '> ', '**a']) { blocks(c.repeat(20000)); inline(c.repeat(20000)); } say('quick ' + (Date.now() - start < 5000));
}
