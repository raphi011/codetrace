// The viewer reads its trace from the page, so a page with the trace that was asked for stands in for the browser's.
declare const process: { argv: string[]; getBuiltinModule(name: 'node:fs'): { readFileSync(file: string, as: 'utf8'): string } };
export const text = process.getBuiltinModule('node:fs').readFileSync(process.argv[2], 'utf8');
const editing = process.argv[4];
const pages = ['shelf', 'path', 'behaviour', 'atlas']; // those without a recording
Object.assign(globalThis, { HTMLElement: class {}, document: { getElementById: (id: string) => (id === 'trace' && !pages.includes(process.argv[3]) ? { textContent: text } : id === 'editors' && editing ? { textContent: editing } : id === 'chat' && process.argv[3] === 'chat' ? { textContent: '{"key":"K","id":"I","root":"/r","trace":"H","agents":[{"id":"claude","name":"Claude Code","limits":""}]}' } : id === process.argv[3] && pages.includes(id) ? { textContent: text } : null) } });
export const arg = process.argv[3] || '';
