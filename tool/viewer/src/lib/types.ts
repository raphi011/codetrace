// The trace as `codetrace record` writes it, see ../../../main.go.
export interface Fn { name: string; pkg: string; file: string; line: number; body: number; end: number; params: string[]; results: string[]; seg: number; lit?: boolean; defer?: boolean }
export interface Seg { fn: number; a: [number, number]; b: [number, number] }
export interface Loop { fn: number; line: number; body: number; end: number; seg: number }
export interface Def { sig: string; file?: string; line?: number; url?: string }
export interface Val { q: number; line: number; n: string[]; v: string[] }
export interface Call {
  fn: number; up: number; at: number; from: number; to: number; g: number; line?: number; via?: string; go?: boolean; bg?: boolean; main?: boolean;
  in: string[]; out: string[]; post: string[]; panic?: number; open?: boolean; segs: [number, number][]; vals: Val[];
}
export interface Evidence { as?: string; check?: string; call: number; line?: number; name?: string; value?: string | number; fn?: string; round?: number }
export interface Note { id?: string; call: number; line?: number; kind: 'fact' | 'why' | 'risk'; text: string; evidence?: Evidence[] }
export interface Show { call: number; from: number; to: number; mark?: number[] }
export interface Step { title: string; text: string; why?: string; evidence?: Evidence[]; show: Show[] }
export interface Notes { summary: Note | null; functions: Record<string, string>; list: Note[]; hide: string[]; story: Step[] }
export interface Trace {
  version: number; title: string; module: string; root: string; command: string; date: string;
  check: { blocks: number; mismatches: string[]; outside?: string[]; enters: number; exits: number };
  files: Record<string, string>; refs: Record<string, [number, number, number, number][]>; defs: Def[]; fns: Fn[]; segs: Seg[]; loops: Loop[]; nodes: Call[];
  notes?: Partial<Notes> & Record<string, unknown>;
}
