import { command, editors, link, column } from '../src/lib/editors.svelte';
import { nav } from '../src/lib/history.svelte';
import { viewer } from '../src/lib/viewer.svelte';

/** Goes through a trace with a story in a browser that has only a history, and prints the addresses. */
export async function places(say: (s: string) => void) {
  const on: Record<string, ((e: unknown) => void)[]> = {}, stack: { url: string; state: unknown }[] = [{ url: '', state: null }]; let k = 0; const kept: Record<string, string> = {};
  const put = (state: unknown, url: string) => { stack[k] = { state, url }; location.hash = url === '#' ? '' : url; }, location = { hash: '', pathname: '/x.html' };
  const go = (d: number) => { if (!stack[k + d]) return; k += d; location.hash = stack[k].url; on.popstate.forEach((f) => f({ state: stack[k].state })); };
  let clock = 5000; Date.now = () => clock;
  Object.assign(globalThis, {
    location, history: { get state() { return stack[k].state; }, pushState: (s: unknown, _: string, u: string) => { stack.length = ++k; put(s, u); }, replaceState: (s: unknown, _: string, u: string) => put(s, u), go, back: () => go(-1) },
    addEventListener: (t: string, f: (e: unknown) => void) => (on[t] ||= []).push(f), requestAnimationFrame: (f: () => void) => setTimeout(f), sessionStorage: { getItem: (n: string) => kept[n] ?? null, setItem: (n: string, v: string) => { kept[n] = v; } },
  });
  const M = viewer.M!, at = (what: string) => { say(`${what}: ${location.hash.replace(/&t=\w+/, '')} of ${stack.length}, ${viewer.view} ${viewer.act} ${viewer.panels.length}`); };
  const press = (key: string) => viewer.key({ key, target: null, preventDefault() {} } as unknown as KeyboardEvent);
  nav.start(); at('start');
  viewer.toStep(1); at('step'); void viewer.go(2, M.fn(2).line + 1); at('read'); viewer.toStory(); at('to story'); viewer.see(0); at('scrolled up'); viewer.see(1); at('scrolled down'); go(1); at('forward');
  viewer.show({ file: M.fn(0).file, line: 3 }); at('panel'); viewer.def(0); at('definition'); void viewer.panelClose(); at('closed'); go(2); at('forward twice'); go(-2); at('back');
  const n = M.T.nodes.findIndex((x) => x.vals.length > 0), v = M.T.nodes[n].vals[0]; viewer.show({ name: v.n[0], value: v.v[0], call: n }); at('value'); go(-1);
  viewer.code(n); at('function'); go(-1); at('back from it');
  clock += 5000; for (let i = 0; i < 5; i++) { clock += 200; press('j'); } at('five steps'); clock += 5000; press('j'); at('a later one'); go(-2); at('back over both');
  viewer.notes = !viewer.notes; viewer.show({ name: 'Copy this', text: 'x' }); at('what has no address');
  const t = /&t=(\w+)/.exec(location.hash)![0].slice(1);
  for (const h of ['#at=read.3.ret&panel=hiding&' + t, '#at=read.3&panel=calls&' + t, '#at=read.3&t=other', '#at=read.999999&' + t, '#at=story.77&' + t, '#at=calls.4&panel=def.99999_file.0.999999_value.0.0.99_file.0.2&' + t, '#%E0%A4', '#__proto__=1&at=constructor.1&' + t]) { stack.length = ++k; stack[k] = { url: h, state: null }; location.hash = h; on.popstate.forEach((f) => f({ state: null })); at(h.replace(t, 't')); }

  const tab = (what: string) => say(`${what}: ${viewer.tab ?? 'collapsed'}${viewer.panels.map((p) => ' ' + ('line' in p ? p.line : Object.keys(p)[0])).join('')}`);
  viewer.vals = null; viewer.opened = []; void viewer.go(2); tab('sidebar'); void viewer.toTab('values'); tab('values again'); void viewer.toTab('code'); tab('code of the call'); void viewer.toTab('code'); tab('code again');
  void viewer.go(0); void viewer.toTab('code'); tab('code of another call'); viewer.show({ file: M.fn(0).file, line: 3 }); void viewer.collapse(); tab('collapsed'); void viewer.go(2); void viewer.toTab('code'); tab('what was opened');
  void viewer.toTab('calls'); tab('calls'); void viewer.go(0); tab('calls of another'); viewer.toCalls(); void viewer.toTab('calls'); viewer.look(3); tab('picked in the tree'); void viewer.go(2);
  void viewer.toTab('hiding'); tab('hidden'); void viewer.toTab('values'); tab('values'); viewer.show({ name: v.n[0], value: v.v[0], call: n }); tab('one value'); void viewer.toTab('values'); tab('closed'); viewer.toStep(0); void viewer.toTab('code'); tab('in the story');

  const f = 'a b/é%?#.go', X = { ...M, T: { ...M.T, root: '/r x' }, raw: () => ['', '\tfunc (s *Store) Put(x int) {'] } as unknown as typeof M, place = { file: f, line: 2, col: column(X, f, 2) };
  say(`link ${link({ id: 'code', name: '', url: 'vscode://file', args: [] }, X, place)}`); say(`windows ${link({ id: 'code', name: '', url: 'vscode://file', args: [] }, { ...X, T: { ...M.T, root: 'C:\\r\\' } } as typeof M, { file: 'a.go', line: 1, col: 1 })}`);
  say(`command ${command({ id: 'x', name: '', args: ['x', '+{line}:{col0}', '{file}'] }, X, { ...place, file: "it's $(x).go" })}`);
  const def = M.T.defs.findIndex((d) => /\bReserve\(/.test(d.sig)), d = M.T.defs[def]; say(`${M.raw(d.file!)[d.line! - 1]} is at ${column(M, d.file!, d.line!, { file: d.file!, line: d.line!, def })}`);
  say(`files ${Object.keys(M.T.files).sort().map((x) => x + ' ' + (editors.state(M, x) || 'same')).join(', ')}. First ${editors.pick('')?.id}, last ${editors.pick('nvim')?.id}`);
}
