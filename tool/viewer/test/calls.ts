import { alike, called, times } from '../src/lib/calls';
import { Model } from '../src/lib/model';
import type { Trace } from '../src/lib/types';
import { bits } from '../src/lib/values';

/** Prints how the calls of a method are listed. The first value of each is what it was called on. */
export function calls(say: (s: string) => void) {
  const list = (what: string, ...of: { in: string[]; out?: string[]; panic?: number; threw?: string }[]) => {
    const nodes = of.map((c, i) => ({ fn: 0, up: -1, at: i, from: i, to: i, segs: [], vals: [], post: {}, out: [], ...c, in: ['{N: ' + i + '}', ...c.in] }));
    const M = new Model({ fns: [{ name: 'Has', pkg: 'a', file: 'a.go', line: 1, end: 2, recv: 'C', params: ['c', 'id'], results: [] }], names: ['a.C.Has'], nodes, same: [], hides: [], segs: [], loops: [], files: {} } as unknown as Trace);
    say('== ' + what); for (const r of called(M, M.order)) say(`${r.calls.map((c) => c.nth).join()}: ${r.text}${r.full === r.text ? '' : ' | ' + r.full}`);
  };
  const id = (head: string, tail: string) => `${head}-5130-74c9-8dab-${tail}`, a = id('01a2c5c9', 'bf79b4579617'), long = 'x'.repeat(60);
  list('same', { in: [a], out: ['true'] }, { in: [a], out: ['false'] }, { in: [a], out: ['true'] });
  list('ends alike', { in: [a] }, { in: [id('01a2c5c9', 'bf79b4570000')] }, { in: [id('01a2c5c9', 'bf7900009617')] }, { in: [a.replace('5130', '5131')] });
  list('cut alike', { in: [`"${long}1"`] }, { in: [`"${long}2"`] });
  list('tidied alike', { in: ['a.X{N: 1}'] }, { in: ['a.Y{N: 1}'] });
  list('failed', { in: ['1'], panic: 2, threw: '"no"' }, { in: ['1'] }, { in: ['1'], panic: 2, threw: '"no"' });
  const f = { pkg: 'a', file: 'a.go', line: 1, end: 2, params: [], results: [] }, n = (fn: number, more = {}) => ({ fn, up: -1, at: 0, from: 0, to: 0, segs: [], vals: [], post: {}, in: [], out: [], ...more });
  const M = new Model({ fns: [{ ...f, name: 'A' }, { ...f, name: 'B' }], names: ['a.A', 'a.B'], nodes: [n(0, { rest: [{ q: 0, fn: 1, by: -1, n: 3 }] }), n(1), n(0)], rest: [{ q: 0, fn: 1, by: 0, n: 2 }], same: [], hides: [], segs: [], loops: [], files: {} } as unknown as Trace);
  for (const i of [0, 1]) say(`== of ${M.full(i)}: ${alike(M, i).join()}. ${times(M, alike(M, i))}.`);
  const names = new Model({ fns: [{ ...f, name: 'Shop.Pay.func1', of: 'Shop.Pay', defer: true }, { ...f, name: 'pay.func2', of: 'pay' }, { ...f, name: 'Shop.Pay' }], names: ['a.Shop.Pay.func1', 'a.pay.func2', 'a.Shop.Pay'], nodes: [n(0), n(1), n(2)], rest: [], same: [], hides: [], segs: [], loops: [], files: {} } as unknown as Trace);
  for (const i of [0, 1, 2]) say(`== named ${names.label(i)}, ${names.bare(i)}, ${names.short(i)}`);
  say('== colours ' + bits('id = 01a2c5c9…9617').map((b) => `${b.t}[${b.c}]`).join(''));
}
