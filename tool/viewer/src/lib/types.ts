// A review as `codetrace review view` writes it, see ../../../review.go. Only `proof` was measured, the rest is what the reviewer says.
export interface Review { review: number; title: string; path: string; root: string; findings: Finding[] }
export interface Finding {
  id: string; kind: string; severity: string; title: string; claim: string; impact?: string; evidence?: Evidence[]; hide?: string[]; story: Step[];
  actual?: Evidence; fixed?: Evidence; proof: Proof;
  /** Recorded files that changed since. */
  changed?: string[];
}
export interface Proof {
  proven: boolean; reason?: string; command: string; adapter: string; runs: number; held: number; attempt: number;
  /** In how many runs what was measured was the same, and what else wasn't found again in some. */
  core?: number; missed?: string[];
  /** The machine that wrote this page ran it. Without it all of this is only what a file says. */
  here?: boolean; /** In how many runs it held. */ says?: string;
  where?: string; what?: string; got?: string; want?: string; now?: string; same?: string[];
  /** The line that says what was expected. Without one it's the reviewer's judgement. */
  said?: { file: string; line: number; text: string; committed: boolean };
  tests?: { before: string[] | null; after?: string[] | null }; changes: Change[];
  git?: Trace['git']; status?: string[]; env?: Record<string, string>; notes?: string[]; /** What the test said when it failed. */ why?: string; before?: Trace[] | null; after?: Trace[] | null;
}
/** A file that isn't in the repository like this. */
export interface Change { file: string; fix?: boolean; new?: boolean; lines: { op: string; n: number; t: string }[] | null }

// What a branch changes in behaviour, as `codetrace changes` writes it, see ../../../changes.go.
export interface Side { name: string; commit: string; subject: string; tree?: boolean }
export interface Differs { state: string; kind: string; what: string; a?: string; b?: string; line?: number; test: number; call: [number, number]; more?: number; /** Where else in that call the same became the same. */ too?: string[]; /** What has to follow from other lines running. */ so?: Differs[] }
export interface ChangedLine { op: string; n: number; t: string; ran?: string; why?: string }
export interface ChangedFn {
  name: string; file: string; line: number; was?: string; wasIn?: string; how?: string; open?: string; state: string; says: string;
  lines?: ChangedLine[]; diffs?: Differs[]; others?: number; more?: string[]; first?: Differs; tests?: string[]; note?: { text: string };
}
export interface ChangedTest {
  id: string; was?: string; why: string; command: string; said: [string, string]; failed: [string, string]; missing: [string, string]; changed: string; laid?: string[]; checks: [string, string]; calls: [number, number];
  diffs?: Differs[]; /** For each call before, the same one after, or -1. */ to?: number[];
}
export interface Changes {
  changes: number; title: string; root: string; path?: string; date: string; base: Side; head: Side; /** What can make all of this wrong. */ warn?: string[]; how: string[] | null; count: { all: number; recorded: number; tested: number; start: number; unrun: number; unknown: number };
  fns: ChangedFn[] | null; further: ChangedFn[] | null; beyond?: number; renamed?: ChangedFn[]; outside: { file: string; lines: ChangedLine[]; names?: string[]; used?: string[] }[] | null;
  files: { file: string; is: string; was?: string; kind: string; why?: string; tests?: string[] }[] | null; tests: ChangedTest[] | null; news: { id: string; is: string; says: string }[] | null; notes: string[] | null; summary?: { text: string };
  /** This machine made it. Without it all of this is only what a file says. */ here?: boolean;
  /** Of each test, before and after. */ runs: [Trace | null, Trace | null][];
}

// The trace as `codetrace record` writes it, see ../../../main.go.
export interface Fn { name: string; pkg: string; file: string; line: number; body: number; end: number; params: string[]; results: string[]; seg: number; recv?: boolean; lit?: boolean; of?: string; defer?: boolean }
export interface Seg { fn: number; a: [number, number]; b: [number, number] }
/** `shuts`: its last line only closes it. */
export interface Loop { fn: number; line: number; body: number; end: number; seg: number; /** Names whose value on the first line is from after a round, not its start. */ after?: string[]; shuts?: boolean }
export interface Def { /** type, func, field, const, var, param or package */ kind?: string; sig: string; name?: string; file?: string; line?: number; url?: string }
export interface Val { q: number; line: number; n: string[]; v: string[] }
export interface Call {
  fn: number; up: number; at: number; from: number; to: number; g: number; line?: number; via?: string; go?: boolean; bg?: boolean; /** With `go`: the thread was started there, but can run this for another. */ back?: boolean; main?: boolean;
  in: string[]; out: string[]; post: string[]; panic?: number; threw?: string; open?: boolean; dropped?: boolean; waits?: unknown[]; /** Of each time that a segment started at `q` and was left early: after which line, and where it went on, or 0, or -1 if nothing tells. */ stops?: [q: number, line: number, back: number][]; segs: [number, number][]; vals: Val[];
  /** Calls that were counted, not recorded. */
  rest?: Rest[];
}
/** `n` calls of a function, before `q`: made at a line, or by a function that isn't recorded either (else `by` is -1). */
export interface Rest { q: number; fn: number; line?: number; by: number; n: number }
export interface Evidence { /** after: the run with the fix, in a finding */ in?: string; as?: string; check?: string; call: number; line?: number; name?: string; value?: string | number; fn?: string; round?: number }
export interface Note { id?: string; call: number; line?: number; kind: 'fact' | 'why' | 'risk'; text: string; evidence?: Evidence[] }
/** Lines of a call. `text` stands above them. */
export interface Show { in?: string; text?: string; call: number; from: number; to: number; mark?: number[] }
export interface Step { title: string; text: string; why?: string; evidence?: Evidence[]; show: Show[] }
export interface Notes { summary: Note | null; functions: Record<string, string>; list: Note[]; story: Step[] }
/** How a kind of file is written, for its colours. Holes are code in a string, as in "${", "}". Without an end they hold one name. */
export interface Syntax {
  keywords: string[]; line?: string[]; block?: [string, string][]; nested?: boolean; regex?: boolean;
  strings?: { open: string; close: string; escape?: boolean; lines?: boolean; char?: boolean; holes?: [string, string][] }[];
}
export interface Lang { id: string; name: string; pkgSep: string; task: string; panicked: string; /** Its words for no value. */ nothing?: string[]; syntax: Record<string, Syntax> }
/** Where an object was seen, at `q`. in: when the call began, after: when it ended, out: as its result, at: on a line. */
export interface Place { q: number; call: number; how: 'in' | 'after' | 'out' | 'at'; line?: number; name?: string }
/**
 * One thing in the history of an object. set: the line did it. changed: something did, between `from` and here.
 * Without `old` or `new` a field wasn't there. `mixed`: another thread looked at the same time, so nobody knows which value came first.
 * `blind`: it was set, but what is cut, redacted or looks like others leaves open whether it changed.
 */
export interface Happened extends Place { kind: 'first' | 'passed' | 'returned' | 'inside' | 'set' | 'changed' | 'last'; field?: string; old?: string; new?: string; from?: Place; mixed?: boolean; blind?: boolean }
/** See ../../../history.go. `blind`: fields that can't be compared. `more`: entries that were left out. `left`: changes that were. */
export interface Thing { id: number; type: string; seen: number; blind?: string[]; more?: number; left?: number; entries: Happened[] }
/** What an independent tool says of the recording, and what it can't say. */
export interface Verdict { is: 'good' | 'part' | 'none' | 'vary' | 'bad'; short: string; name: string; tip: string; list: string[]; more: string[] }
export interface Trace {
  version: number; title: string; module: string; root: string; command: string; date: string; lang: Lang;
  /** The commit that was checked out. With `dirty` it isn't all that ran. */
  git?: { commit: string; branch?: string; subject: string; dirty?: boolean };
  files: Record<string, string>; refs: Record<string, [number, number, number, number][]>; defs: Def[]; fns: Fn[]; segs: Seg[]; loops: Loop[]; nodes: Call[]; rest?: Rest[];
  notes?: Partial<Notes> & Record<string, unknown>;
  // What codetrace makes of it for the page, see ../../../page.go.
  /** Of the functions, as notes have them. */ names: string[]; /** Whether a function's last line only closes it. */ shuts: boolean[];
  /** For each line of a file: the segments that tell whether it ran, and -2 less one without which it didn't, if it can run without theirs, and how deep it's indented. */ asks: Record<string, (number[] | null)[]>; levels: Record<string, number[]>;
  /** Files that this machine doesn't have like this. */ disk?: Record<string, 'changed' | 'gone'>;
  /** Calls that took the path of an earlier one, and functions that the notes hide. */ same: number[]; hides: number[];
  said: Verdict;
  /** Missing if the recording can't tell objects apart. `more` were only seen inside others and never seen to change, and in `dim` of these changes can be missing. `over` aren't in the list only because it is full. `full` had a number when the recorder gave no more, and nobody counts those that came later. */ objects?: { list: Thing[]; more?: number; dim?: number; over?: number; full?: number };
  origin: Origins;
}
/** Where values came from, see ../../../origin_page.go. */
export interface Origins { /** Why there is nothing to show. */ why?: string; steps: Origin[]; /** The step of a value, see at in origins.ts. A path into the value can follow. */ of: Record<string, number>; /** There was no room for all. */ cut?: boolean }
export interface Origin {
  /** in, out or var for a recorded value. The way ends with source, zero, made, outside or unknown. */ k: string;
  /** The call, or -1, and then the file. */ c: number; file?: string; /** line */ l?: number; /** an event of its round */ q?: number; /** round */ r?: number;
  /** name */ n: string; /** value */ v: string; /** by which expression */ h: string; /** why, or what to know */ w: string; /** It leads to more, which isn't followed. */ d?: boolean;
  /** The steps that it comes from. */ s?: number[]; /** Steps with the same value, which proves nothing. */ m?: number[];
}
