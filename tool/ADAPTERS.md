# Language adapters

The core (trace assembly, checks, notes, outline, page) knows no language. An adapter runs one test of its language and leaves a **recording**: a directory with `program.json`, `events.ndjson` and, if it can, `coverage.json`. Built-in adapters implement `adapter` in `recording.go` and are listed in `adapters`. Any other is a program: `codetrace record -lang X` runs `codetrace-lang-X` from PATH, in the traced directory, with the request as JSON on stdin. `testdata/toy` is a small complete one.

Without `-lang` the language is the one whose build file is closest to `-dir`, in it or above it. Only built-in adapters are found this way.

## Request
`{"format": 1, "dir": "/abs/module", "pkg": "", "run": "TestName", "skip": "regexp", "redact": "regexp", "out": "/abs/tmp/recording", "timeout": 600}`

`dir` is what the user gave, not where the build file is. `pkg` is empty unless given. `out` exists and is empty; the core deletes it. `timeout` is in seconds, for one run of the test. When it is over, stop the test with all it started, keep what was recorded and say so in `notes`. The core stops an adapter that takes more than twice as long and a minute.
Exit with 0 and a complete recording, or with another code and the reason on stderr. A failing test is still a recording. Never modify the traced repository. Built-in adapters make temporary directories with `scratch()` and start programs with `runChild()`, or `runLimited()` when they run the test, so that nothing is left when codetrace is stopped.

The core checks a recording before it uses it and names what is wrong, such as `fns[2] "fail": line 20, body 20, end 99 must rise and be in app/main.toy, which has 23 lines`.

## program.json: what the code is
`format` (1), `module`, `command` (what a person would type), `lang`, `files` (path to source, relative to `dir`, with forward slashes), `fns`, `segs`, `loops`, `defs`, `refs`, `silent`, `notes`. The last five may be missing. Lines and columns start at 1, columns count bytes. Indexes start at 0.

- `fns[]`: `name` (`Type.method`), `pkg` (may be empty), `file`, `line`, `body` (line where the body opens), `end`, `params`, `results` (names, `""` for one without), `seg` (the first segment, which runs on entry), `recv` (params[0] is the receiver), `lit` (lambda or closure) with `of` (name of the named function around it), `defer` (runs on the way out).
  Package short name and `name` together identify a function in notes, so tell overloads apart in `name`.
- `segs[]`: a straight-line piece of a function, `fn`, `a` and `b` as [line, column], `b` exclusive. A position belongs to the segment around it that starts last. Without columns, use whole lines: `[6, 1]` to `[8, 1]`. The first segment needs its columns when the body shares its first line with the signature, as in `fun f(x: Int) = when (x) {`: `a` is right after the `=` or the `{`, and an `a` right after a `{` tells that the closing `}` isn't part of the code.
  Start a new segment after every statement that branches, loops or catches. When a call throws and nothing shows that its caller went on (see `c` below), the later lines of every segment that spans the call count as not run.
- `loops[]`: `fn`, `line`, `body`, `end`, and `seg`, which starts once per round. The last line may close the loop with `}` or `end`, or be part of the round.
- `defs[]`: `sig`, and `file` + `line` in the module or `url` of its docs. `name` is a short title. `refs[file][]`: [line, column, length, index in defs], at the start of the name.
- `silent[]`: segments that ran only in calls you left out, so that coverage isn't told of a mismatch. How often such a function was called isn't known then, and evidence with its count is refused, unless `o` events tell. `notes[]`: what else a reader should know, in full sentences, such as which calls were left out.
- `lang`: `id`, `name`, `pkgSep` (a package's short name follows the last one: `/` or `.`), `task` (what runs in parallel: goroutine, thread, coroutine), `panicked` (how a call failed, as in "it … at line 3": panicked, threw an exception), `syntax`.
- `lang.syntax`, by file extension without the dot, so a trace can mix languages: `keywords`, `line` (starts of line comments), `block` ([start, end] of others), `nested` (blocks nest), `regex` (has literals such as `/a+/`), `strings`. The longest start of a comment wins, so Lua's `--[[` can be next to `--`. Each string has `open` and `close`, and may set `escape` (backslash), `lines` (spans lines), `char` (holds one character, so Rust's `'a` isn't a string) and `holes`: code inside as [start, end], or a single name with an empty end. Kotlin's `"`: `[["${", "}"], ["$", ""]]`.

## events.ndjson: what happened
One object per line. `q` rises from line to line, over all threads and processes. `g` is the thread or task it happened on, `id` a function, segment or line.

| k | Meaning | Fields |
|---|---|---|
| e | enter | id fn, in values, cs call sites ("file:line", innermost first), via library function in between as shown, tok if started by a `g` |
| x | return | id fn, out, in (parameters afterwards). cs (first is where) only if it was cut short there and no segment tells, such as by a recover |
| p | left by panic or exception | id fn, in, cs (first is where), out what was thrown, at most one, as `error("message")` |
| b | segment starts | id seg. Not for a function's first one |
| v | values assigned | id line, n names, in values |
| g | starts a parallel task | id line, tok |
| c | goes on after a throw that something else caught | id line it goes on at |
| s | suspends: leaves its thread, isn't finished | id fn, tok, cs (first is where it awaits) |
| r | resumes on this thread | id fn, tok |
| d | dropped: suspended, and will never resume, such as a cancelled task | id fn, tok |
| o | calls that were counted, not recorded | id fn, count, of the `q` of the recorded `e` they happened in (none for calls from outside), cs where that call made them itself, else by: the fn that isn't recorded and did, threw if the last one threw, via |
| t | a text that is used more than once | id above 0, in the text |

Anywhere in `in`, `out`, `n` and `cs`, the number of an earlier `t` can stand for its text: `{"q": 1, "k": "t", "id": 1, "in": ["a long value"]}`, then `"in": [1, "short"]`. A long value that comes back in every call then takes its space once.

Only the open call at the top of a thread can return or suspend. `s` and `r` are for async functions and coroutines: the call keeps its place, its parent and its values, and what it calls after `r` is its own, on whatever thread. When a chain suspends, the innermost call goes first, and resumes first. A tok above 0 names one suspended call until it resumes or is dropped. They don't clash with those of `g`.
`r` may be logged before the `s` it answers, when another thread was faster: the core then takes that thread's events after the `s`. The same goes for `e` and its `g`. An `e` with a tok belongs to the call that logged the `g`, even on a thread where other calls are open, such as an event loop's.
When a dropped call was itself waiting for others, these are dropped with it. Calls that never end are reported, apart from what differs from the coverage.

What a caller did after one of its calls threw decides which of its lines ran. These show that it went on: `c`, a later `v`, or an `e` or `g` from a later line before its next `b`; and a plain `x` when the call came `via` a library. Otherwise it left the segment. So log `c` whenever you can tell, above all for library code that swallows exceptions (`assertThrows`), and `b` for a handler. An async call that suspended first throws where its caller awaits it, the `cs` of the caller's `s`, not where it was called.

## Values
Text in one grammar, whatever the language: `true`, `12`, `"quoted, with JSON escapes"`, `[a, b]`, `map{k: v}`, `pkg.Type{field: value}`, `error("message")`, `func`, and the language's own word for nothing: `nil`, `null`. Type names are dropped when shown, so `{` must follow them directly. A result that starts with `error(` counts as a failure. Cut values end in `…`. Equal neighbours in a list can be written once, `[7 ×5, 8]`. Library objects give their name and what identifies them, `lib.Type{ID: "x", …}`. Never call the traced code to print a value.

`redact` is a case-insensitive regexp on parameter, variable, field and key names. It applies to a key without its quotes, and to each part of a dotted name as well: `^token$` matches `u.token` and `map{"token": …}`. Write `‹redacted›` for their values, so they never reach the disk.

A function whose name matches, or a part of it as in `Token.read`, hides what it returns (`out`, and variables named in `results`) and what it throws, also in the `p` of the calls that this goes through. Its type may stay: `error("IOError: ‹redacted›")`. The core repeats all this, and drops `message`, but only your runtime can keep it off the disk.

## coverage.json: the independent witness, optional
`{"tool": "Go's coverage", "counts": true, "blocks": [{"file": "a.go", "line": 3, "col": 12, "hits": 2}]}` from a separate run without instrumentation. `tool` is shown to the reader.

With `counts` each block's hits must equal how often the segment at its position started. Without it only ran (above 0) or didn't is compared. Leave out `col` for a tool that knows lines: a line ran if anything on it did. Blocks of files that aren't in `files` are ignored. Leave out blocks the tool is known to get wrong. Code that ran in no block is reported as unchecked. Without the file, the trace says that nothing was checked.

## outcome.json: what the test said, optional
`{"test": "passed"}` or `"failed"`, if it failed in any of the runs. Then `message` can have what it said, which a review shows beside the finding, or nothing if values are to be redacted. Without one, what left the outermost call is taken. A review refuses a fix whose test fails. Without the file it says that the outcome isn't known.
