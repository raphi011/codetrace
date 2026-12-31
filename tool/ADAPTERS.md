# Language adapters

The core (trace assembly, checks, notes, outline, page) knows no language. An adapter describes its language, runs one test of it and leaves a **recording**. Built-in adapters implement `adapter` and `session` in `recording.go` and are listed in `adapters`. Any other is a program: `codetrace record -lang X` runs `codetrace-lang-X` from PATH, once for each step, in the traced directory, with the request as JSON on stdin. `testdata/toy` is a small complete one, and `codetrace adapter test DIR` tells whether yours gets it right, see the end.

Without `-lang` the language is the one whose build file is closest to `-dir`, in it or above it. Only built-in adapters are found this way.

## The steps
The core lets the test run twice, untouched and then recorded, and says all that is to be said about the runs: that one failed only while it was recorded, that it was stopped, what it printed. The adapter only runs it.

| Step | Built in | What it does | What it leaves in `out` |
|---|---|---|---|
| `describe` | `language` | says what the language is. It runs in the traced directory as all steps do, but the answer mustn't depend on it | `language.json` |
| `plain` | `begin`, `test(false)` | runs the test untouched, under the language's coverage tool if there is one | `said.json` |
| `record` | `test(true)` | runs it recorded | `said.json`, `events/*.ndjson` |
| `finish` | `finish` | says what the code is, and what the coverage tool counted. It may still rewrite, merge or sort the events | `program.json`, and `coverage.json` if it can |

`{"format": 2, "step": "record", "dir": "/abs/module", "home": "/abs/module", "files": ["a/b.py"], "pkg": "", "run": "TestName", "redact": "regexp", "re2": "regexp", "timeout": 600, "calls": 1000, "check": false, "out": "/tmp/x/out", "work": "/tmp/x/work"}`

- `dir` is what the user gave, not where the build file is. `home` is the same, but for a review: then `dir` is a copy and `home` where the code came from, such as to find an environment beside it.
- `files` are the module's own sources, by the extensions in `syntax`, without generated ones and without what `-skip` leaves out. Record these and no others.
- `pkg` is empty unless given. `run` is as the user wrote it, in your language's way.
- `timeout` is in seconds for one run. When it is over, stop the test with all it started, keep what was recorded and set `late`. The core stops a step that takes a minute longer. `calls` is explained under events.
- `objects` is only there to test the limit of [Objects](#objects-optional): number no more than so many.
- `check` is for `finish`: false when a run was stopped, since a comparison would make no sense.
- `redact` and `re2` are the same regexp for different engines, see Redaction.
- `work` is yours, from the first step to the last. The core deletes both directories, and everything that a step started has to be gone when it ends.

To see what your adapter left, also when it failed or the core refused it, give `codetrace record -raw DIR`: `out` and `work` are made in that new directory and stay. With `-redact` too, so what your adapter fails to hide is in there: use invented data. `codetrace adapter test -raw DIR` keeps one for each `record:`.

Exit with 0, or with another code and the reason on stderr, such as a build error. A failing test is no error, and neither is one that ended its process. Never modify the traced repository. Built-in adapters start programs with `runChild()`, or `runLimited()` when they run the test.

`said.json`: `test` is `"passed"` or `"failed"`, or empty if you can't tell. `late`: the time was over. `failed`: the names of the tests that failed, if you can tell. With them the core names a test that fails only while it is recorded, also when another one of the run fails anyway. `message`: why it failed, in a few lines, which a review shows. `output`: what else it printed, for the terminal. The core holds both back when values are to be redacted.

## language.json: what the language is
- `id`, `name`, `pkgSep` (a package's short name follows the last one: `/` or `.`), `task` (what runs in parallel: goroutine, thread, coroutine), `panicked` (how a call failed, as in "it … at line 3": panicked, threw an exception), `nothing` (its words for no value: `["nil"]`).
- `syntax`, by file extension without the dot, so a trace can mix languages: `keywords`, `line` (starts of line comments), `block` ([start, end] of others), `nested` (blocks nest), `regex` (has literals such as `/a+/`), `strings`. The longest start of a comment wins, so Lua's `--[[` can be next to `--`. Each string has `open` and `close`, and may set `escape` (backslash), `lines` (spans lines), `char` (holds one character, so Rust's `'a` isn't a string) and `holes`: code inside as [start, end], or a single name with an empty end. Kotlin's `"`: `[["${", "}"], ["$", ""]]`.
- `made`: directories that a build makes, whose files aren't source, and that a review doesn't copy if the language is built in: `{"name": "obj", "beside": ["*.csproj"]}` next to such a file, `{"name": "*", "in": ["pyvenv.cfg"]}` with it inside. `apart`: directories whose source isn't the module's. `generated`: a regexp that finds something only in files that a program wrote, and `madeFiles` those of paths, as in `buildFiles`, for such files that only their names tell: `[^/]*\.g\.cs`.
- `buildFiles`, `testFiles`: regexps of paths, matched from the start of a name to the end. `buildTexts`: regexps that find something in a build file, for a build that takes one by any name. They search the text without a byte order mark, and the core knows MSBuild's `<Project` already. In a review the proof can't bring build files and the fix can't change tests, of any language. A program's patterns only add to these rules. Which environment variables a review passes on is only in what is built in (`plainEnv`, `toldEnv`, `env` in `language.go`): others are left out and named, and the user can pass them with `-env`.

A new built-in language is one `Language` value and its adapter, no other file of the core. It can also implement `measurer`, for `codetrace index`: see [INDEX.md](INDEX.md). Without it the index only has what recordings of the language show.

## program.json: what the code is
`format` (2), `module`, `command` (what a person would type), `files` (`{"a/b.py": ""}`: those of the request that you looked at. The core puts in the source as it was before the test), `fns`, `segs`, `loops`, `defs`, `refs`, `notes`. The last four may be missing. Lines and columns start at 1, columns count bytes. Indexes start at 0. The core checks all of it before it uses it and names what is wrong, such as `fns[2] "fail": line 20, body 20, end 99 must rise and be in app/main.toy, which has 23 lines`.

- `fns[]`: `name` (`Type.method`), `pkg` (may be empty), `file`, `line`, `body` (line where the body opens), `end`, `params`, `results` (names, `""` for one without), `seg` (the first segment, which runs on entry), `recv` (params[0] is the receiver), `lit` (lambda or closure) with `of` (name of the named function around it), `defer` (runs on the way out).
  Package short name and `name` together identify a function in notes, so tell overloads apart in `name`.
- `segs[]`: a straight-line piece of a function, `fn`, `a` and `b` as [line, column], `b` exclusive. A position belongs to the segment around it that starts last. Without columns, use whole lines: `[6, 1]` to `[8, 1]`. The first segment needs its columns when the body shares its first line with the signature, as in `fun f(x: Int) = when (x) {`: `a` is right after the `=` or the `{`, and an `a` right after a `{` tells that the closing `}` isn't part of the code.
  Start a new segment after every statement that branches, loops or catches.
  Whether a line ran is asked of the segments that have code on it, so in `} else if (x) {`, `} catch (e) {` or `} while (x)` the `}` of the block before doesn't count. The segment of what follows has to start at or before its code on that line. A line with nothing but structure, such as `} else {` or `case 1:`, goes with the code below it.
  `under` is the index of another segment of the function, for code that can run without a trace of its own, such as a `continue` that the compiler leaves out: if that other one ran and this one didn't start, it is unknown whether this one ran.
- `loops[]`: `fn`, `line`, `body`, `end`, and `seg`, which starts once per round. The last line may close the loop with `}` or `end`, or be part of the round. The condition after a `do { }` is part of the loop: `end` is its last line, and it belongs to the segment of the round. A comprehension or an inlined lambda is a loop too.
  `body` is the last line of the head. What is asked there before each round, such as the parts of a `while (a &&` over several lines, belongs to no round, so nobody can ask for one. A comprehension has no such head: give its first line, so that an element that stands before the `for` belongs to the rounds.
  A tracer that only sees lines knows a round by its first line. If that is a loop itself, the line comes again for each of its rounds: count a new round of the outer loop only when the line comes after the inner loop was left. Leave out a loop whose rounds you can't tell, and say so in `notes`.
  `after` lists the names that the loop assigns between two rounds, if their `v` comes when that is done and not when the next round starts, as in `for ; o.n < 3; o.n++`. A reader then sees the value at the end of a round. Such a `v` comes before the condition is asked again and before the `b` of the next round, so the last round has one, too, unless it left the loop.
  Lines of the head, or of the expression around the loop, belong to the segment that the loop is in. Within a round the core shows such a line as run when the call got that far, not as skipped.
- `defs[]`: `kind` (type, func, field, const, var, param or package, for the colours), `sig`, and `file` + `line` in the module or `url` of its docs. `name` is a short title. `refs[file][]`: [line, column, length, index in defs], at the start of the name.
- `notes[]`: what else a reader should know, in full sentences, such as which code was left out.
- `flow`: what the source says about where values come from, see the next section. Without it all else works, and the page and `codetrace origin` say that this isn't available for the language.
- `objects`: true if values have the numbers of their objects, see Objects. Leave it out otherwise.
- `starts`: true if the marks for what has no known start are right, see From outside. Leave it out otherwise.
- `whole`: true if the log begins with the process, so that it has or counts what ran before the test, too, such as what makes a constant. Without it an inner function can have been made before, and the core places fewer calls.

### flow: where values come from, optional
`codetrace origin` and the page lead from a value back to its inputs. The core does it (`origin.go`), from what was recorded and from these facts about the source. A wrong fact makes a wrong answer that looks right, so say `none` with the reason wherever you aren't sure. A place that can be written without a site for it is such a wrong fact: rather claim a write too many. `flow.go` has every field, `testdata/toy` a small one, `golang_flow.go` that of Go. `at` is [line, column, line, column], the end exclusive. `seg`, `fn` and `loop` are places in the lists above, and `loop` and `call` of a site count from 1.

- An expression has a kind `k`, `at`, its type `t` and what it is made of, `x`: `lit` (`n` is the value if the source writes it another way), `var` (`v`), `op` (all of `x`; `n` can be one of + - * / % for whole numbers, or `len`, if the core shall work out an index such as l[len(l)-1]; `op` is the kind of the operands, one of int, whole, text and bool, and the operator as Go writes it, as in `int +`, and then the core calculates it from what it found and doesn't believe a way that gives another value. int has 64 bits, whole any number of them, and division cuts off), `some` (`x`, but the later ones may not have been looked at), `field` (`n` of x[0], also through a pointer), `star`, `elem` (x[0], at x[1]; x[0] can also be an array), `round` (its number, from 0), `call` (result `r` of call `v`), `make` (`ks` names the field, index or key of each `x`), `append`, `addr`, `zero` (`n` can say why it is empty), `func` (`v`, with its receiver as `x` if it holds one), `cast` (x[0], or empty if it has another type), `lib` (`n`, which isn't recorded, gave it; `p` if that is a list or map that it made new, so that nobody else has it) and `none` (`n` is why nobody can say).
- `types[]`: how the parts of a value are reached, `k` is ptr, struct, list or map. `cell`, `in` and the `c` of a field are *classes*, numbers above 0 for places in memory: a write to one can only change what is read of the same class. Two places that can be the same one need the same class, also those of types that can be converted into each other. A type without `k` that has `el` is an array. `any` is for a type that can hold others, such as an interface, and `named` is a number for each type with a name. `key` is the type of a map's keys, if they lead to something that can be changed.
- `vars[]`: each variable by itself, however many have its name. `box`: an inner function or a pointer can change it, too. `why`: nothing can be said about it. `fixed`: what a variable outside of functions has, if nothing ever changes it or anything that it leads to, tests and code that isn't recorded included. The core then answers from it without looking for writes, so with any doubt give a `why`.
- `sites[]`: each place that writes a variable or memory, or may. `line` and `name` are those of its `v` event. Without them it counts as written whenever its segment ran. For a variable of a loop, `loop` is set, `seg` is the segment that the loop is in, and `next` is where it comes from after the first round. If all rounds share a variable that an inner function or a pointer keeps, give the variable a `why`. `wild` names code that isn't recorded and got the place, `all` says that it can write anything. If it is a call that got a pointer, `to` is what that points to, and what can only be reached from there is a site of its own. `new` says that the pointers, lists and maps it puts there are new ones, as a JSON decoder does. `keeps` has the classes that can be reached through what a site stores, or gives to code that can use it later.
  `step` is the number of a loop, and set instead of `loop` for what is in `after` of it. `seg` is again the one that the loop is in, and `line` and `name` can be those of the site for what the head did before the first round. The core tells the two apart by the rounds, so `seg` has to start each time before the loop does. Without `line` and `name` it was done if another round followed, and may have been after the last one. `some` says that its `v` can be missing, though the step was done. If another site can have the same `line` and `name`, the core says that nobody knows which one a value is of. For a `v` that you log and can't follow, such as what each round of a loop finds in a variable of its head, add a site with its `line` and `name`, a `from` of `none` and no place, so that it is never taken for another one's.
  Log what a head assigned before the rest of the head runs, if you can. But only print a value there if that follows no pointer, list or map, or if it is null: the program can take the lock for what is behind it in the rest of the head or right after it, as in `if d := desk; d.mu.TryLock()`, and to read a map while another thread writes to it can end the program. Such a value can wait until a block of the `if` or a round of the loop begins, if nothing can have assigned it again by then. Otherwise leave it out. A `v` can come later than what it tells, as when the head of an `if` assigns a variable and its body logs that: `seg` is then the one that the statement is in, not that of the body. The core takes what ran in between as at the same time, and says unknown if it can't tell the order. The order of the log is only that of the events themselves: they need one lock, and each has to come after what it tells and before what follows, also between threads.
- `calls[]`: each call, with an `x` for each argument, the receiver first. `to` is the function, -1 if only the run tells which, or -2 if it isn't recorded. `in` has the lines of the statement, as the `cs` of an `e` can name any of them. `some`: the statement can run without it. `now`: it isn't recorded, and calls the functions that it is given only until it returns.
- `rets[]`: each return, with an `x` for each result. `fns[]`: for each function which argument each of its `params` gets (`pos`), and the types. A method says with `of` which type has it, by its `named`, with `ptr` that it gets a pointer to it, and with `part` that an interface can hold something which has that type in it. Without these a receiver behind an interface is unknown.
- `always`: classes that code which isn't recorded can write at any time, 0 for all. `unseen` has a place of such code for each, as `a/gen.py:12`, so that a reader can look. `alias`: classes that can also be written through a pointer to one of their places.

A constant that is to be redacted, or that is declared where nothing is recorded, must not be a `lit` with its value: give `n` as `‹redacted›`, or use `lib`. The same goes for the `ks` of a map and for constants made of such.

The core joins these with calls by their line, function and segment. It says "unknown" where more than one fits, where a value was hidden, and where a copy has another value than its source.

## events/*.ndjson: what happened
One file for each process that recorded, with one object per line. The files are read in the order of their names, so begin these with the time the process started. In each, `q` rises from line to line. `g` is the thread or task it happened on, `id` a function, segment or line. The core gives `q`, `g`, `tok` and `t` new numbers, so processes need to know nothing of each other. Write each line at once: a process can end in the middle of one, which the reader is told.

| k | Meaning | Fields |
|---|---|---|
| e | enter | id fn, in values, cs call sites ("file:line", innermost first), via library function in between as shown, tok if started by a `g`, own or back, see From outside |
| x | return | id fn, out, in (parameters afterwards). cs only if it was cut short: the line it left, such as by a recover. last |
| p | left by panic or exception | id fn, in, cs (first is the line it left), out what was thrown, at most one, as `error("message")`, last |
| b | segment starts | id seg. Not for a function's first one |
| v | values assigned | id line, n names, in values |
| j | jumps: it left a line early, and stayed in the function | id line it left, to the line it goes on at, or nothing if a `b` follows, or -1 if nobody can say what ran until the next `b` |
| g | starts a parallel task | id line, tok |
| s | suspends: leaves its thread, isn't finished | id fn, tok, cs (first is where it awaits), last |
| r | resumes on this thread | id fn, tok |
| d | dropped: suspended, and will never resume, such as a cancelled task | id fn, tok |
| o | calls that were counted, not recorded. Several for the same place are added up | id fn, count, of the `q` of the recorded `e` they happened in (none for calls from outside), cs where that call made them itself, else by: the fn that isn't recorded and did, own, see From outside |
| h | a segment ran in calls that aren't recorded | id seg, count how often, or none if you don't know |
| u | objects that come now have no number, since there are too many, see Objects. Optional | id how many have one |
| t | a text that is used more than once | id above 0, in the text |

**What ran.** A segment that started ran to its end, unless an event says where it was left: `j`, `p`, `x` with cs, or `s`. What lies between the line that was left and the one it went on at didn't run. So when a call throws:

- the caller doesn't catch it: its own `p` says it;
- a handler of the caller catches it: `j` with the line of the call, then the handler's `b`. If the handler has no segment of its own, or after it the function goes on within one that started before: `j` with `to`;
- something in between swallows it, as `assertThrows` does: nothing. The caller just goes on.

Without `j` the core can't know, and shows the lines after the call as run. A tool that knows columns can add `col` to `j`, `p`, `x` and `s`: the place on the line that was left. That of `s` also counts for a call that is dropped or never goes on, so `d` has none. Then only the segments around that place were left, and not one that merely begins later on that line.

An expression can span lines, and what throws in it can be reported at its first one though the arguments below ran. Then `cs` has the line to show, and `last` the last line that ran, which `col` is about. Leave `last` out if they are the same. For `j`, give the last line that ran as `id`.

**Which call.** `b`, `e`, `v`, `j` and `g` belong to the call at the top of their thread. If they are of one further down, `of` is the `q` of its `e`, which has to be open on that thread. A loop over a function needs this: in `for v := range walk` the body runs while `walk` is open, and is the caller's. With recursion the name of a function doesn't tell which call is meant, so keep the number of each.

**From outside.** A call without a recorded one around it and without a tok can still be the work of one: a library ran it on a thread of its own, or an event loop called it back. The core takes a number of calls as a fact only if it can place each of them, so it has to know which starts are sure. Say `"starts": true` in `program.json` if your recorder keeps to these rules. Without it the core trusts no `tok` and no `own` for a count, and refuses those that need one.

- `"own": true`, in an `e` without `tok`, or in an `o` without `of`: code of a test, or the framework that runs the tests, made this call itself, while no recorded call was open there. Each function on the stack in between has to be a test's own and to name what it calls. A function in a variable, a callback and a method that is only called like a test don't count.
- `tok`: only for the thing that the `g` started. A thread of a pool or a timer runs what others give it later, so it has no tok for that. A task that is handed to it can have one of its own.
- `"back": true`: nobody knows who gave it that. It is for what an event loop called back, also below the call that runs the loop, and for a `tok` that can be another's, such as one of a thread that a library goes on using, or of one that begins in a library: what that runs first can have come from anyone. A timer that others can set off again is such a thing, too.
- `cs` where code of the project that isn't recorded, such as a test, called it on this thread, also through a library, and `via` without `cs` where a library's thread did.

Leave a mark out if you aren't sure: then a count is refused. With a wrong one, a count that lacks calls passes as a fact. The core itself looks whether the line of a call or a start names the function, or has the inner function written there. So give the right line. If there is a `flow`, it asks its `calls` instead, where `to` -1 without a `name` is a function that anyone can have given.

**What isn't known.** `j` with `to` -1 says it of what follows in the segments that the line is in. A call that never ended, as the process exited or was stopped, ran up to the line of the open call that it made. If there is none, the core only knows the last line that something was recorded of, and calls what comes after it unknown: neither shown as run nor taken as evidence.

**Limits.** Record the first `calls` calls of each function in one test, count the later ones and all that they call (`o`), and the segments that ran in them (`h`). A call from outside is one of the first in what it calls, too. The core tells the reader. The log has to be right at any time, as a process can end at any time: write a count when it begins and change it in place, or write the counts before the end and from whatever ends the process. A segment with `h` needs an `o` of its function, or an `h` of the function's first segment. `h` counts how often a segment started. The core takes only its first place as run that often, as an exception may have left it after that. A process stops writing at 500 MB, and the core then names the functions that filled the log.

**Long values.** Anywhere in `in`, `out`, `n` and `cs`, the number of an earlier `t` can stand for its text: `{"q": 1, "k": "t", "id": 1, "in": ["a long value"]}`, then `"in": [1, "short"]`.

**Async.** Only the open call at the top of a thread can return or suspend. `s` and `r` are for async functions and coroutines: the call keeps its place, its parent and its values, and what it calls after `r` is its own, on whatever thread. When a chain suspends, the innermost call goes first. It can resume in two ways: from the inside, each caller when what it awaits is done, or the whole stack at once, as with Lua's coroutines or Python's `await`. Then log the outermost `r` first, so that the innermost is at the top. A tok above 0 names one suspended call until it resumes or is dropped. They don't clash with those of `g`.
`r` may be logged before the `s` it answers, when another thread was faster: the core then takes that thread's events after the `s`. The same goes for `e` and its `g`. The other thread can even suspend the call again before the first has logged its `s`, so keep the tok of each for the thread that is still to leave. If the program ends before that thread left it, log the missing `s` before the end, with `of` as the `q` of the call's `e`: other calls can still be open on top of it there. An `e` with a tok belongs to the call that logged the `g`, even on a thread where other calls are open, such as an event loop's.
When a dropped call was itself waiting for others, these are dropped with it. Calls that never end are reported, apart from what differs from the coverage. An async call that suspended first throws where its caller awaits it, not where it was called.

## Values
Text in one grammar, whatever the language: `true`, `12`, `"quoted, with JSON escapes"`, `[a, b]`, `map{k: v}`, `pkg.Type{field: value}`, `error("message")`, `func`, and the language's own word for nothing. Type names are dropped when shown and compared, so `{` must follow them directly. A name has letters, digits, `_`, `$` and dots, and can have types in `<>` or `[]` behind it, `Box<int[]>`. Some languages allow more, such as blanks and single brackets: write `_` for that, or the name isn't dropped and what follows it can't be read. Where only its type tells a value from another, name that as a field: `{tuple: [1, 2]}` isn't `[1, 2]`. A result that starts with `error(` counts as a failure. Cut values end in `…`. Equal neighbours in a list can be written once, `[7 ×5, 8]`. Library objects give their name and what identifies them, `lib.Type{ID: "x", …}`. Never call the traced code to print a value.

## Objects, optional
With `"objects": true` in `program.json`, a value names its object: `shop.Order#12{status: "new"}`, `map#4{"a": 1}`. The number stands right before the `{`. From these the core makes the history of each object: where it was, and between which places its fields changed. It takes the numbers out before it shows or compares anything, and gives those of each process new ones.

A wrong history looks right, so leave out what you can't tell. A value without a number just has no history.

- One object has one number for the whole process, above 0, and no other object ever has it, also not one that gets its address later. An address or an identity hash alone doesn't tell that: keep a weak reference beside it and compare the references. Nothing may be kept alive.
- Never ask `equals`, `hashCode`, `__eq__` or the like of the traced code.
- If you stop at some number of objects, no new one gets a number from then on, also when others are gone: it can have been seen before without one, and would look like a new object. Say so with one `u` in each process where that happens, before the first event with a value that lacks a number. The reader is told that objects are missing, which nobody could know otherwise.
- No number for a copy: a struct that is passed or stored by value, or a box that is made where one is needed.
- If it is an object, but nobody can tell later which one, because there are too many, its class has a finalizer, or nothing weak can point to it, give it the number 0: `shop.Order#0{…}`. It has no history, and the core then knows that two with the same text can be different ones.
- The numbers don't count for the limits on the length of a value, or what is cut depends on them. Don't sort by them. Without the numbers a value has to be the same text that it would be if you gave none.
- That goes for equal neighbours in a list, too: compare them without the numbers, and write all their numbers into the one that stands for them, `[shop.Item#3/4/5/9{n: 1} ×4]`. As many as there are neighbours, or a single one if all have the same. If that would be too long, write 0. Write 0 as well for each in there that already has several, also if it is the same list several times: nobody could tell whose neighbours they are.
- An object whose only field is called like a type, and would look like `{tuple: [1, 2]}`, has the number behind the name of its own type: `shop.Order{Order: #12{tuple: [1, 2]}}`.
- Two fields with the same name can't be told apart, so nothing is said of them. Give one of a base class a name of its own, `Base.id`.
- A weak reference can be empty before a finalizer runs, and then the object would look like a new one there.
- A value has to be of the moment where its event stands. If it was read earlier, such as a result before a `finally` ran, or later than the events that follow it, write it without numbers.
- `lag` in `e`, `x`, `p` and `v`: how many lines were logged since its values began to be read, the ones for its own texts too. If other threads can log in between, the core needs this to tell that nobody knows who looked first. Leave it out if it is 0.
- `set` in `v`: for each of `n` the object and field that this line set, as `12.status`, or `""`. Only where it is certain: the line is an assignment to that field, the value was read right after it, and the statement can't have changed which object the name means. Without it, the change is told as one between two places, and that is never wrong.

## Redaction
`redact` is a regexp that is searched for anywhere in a name. The core has written it out so that it means the same in Java, .NET, Python and JavaScript: compile it as it is, without flags. JavaScript and .NET take a sign above U+FFFF, such as an emoji, for two, and would hide less: there, replace each such pair in the name with U+FFFD before you search. It has both cases of each letter, and lookarounds in place of `^ $ \b`. For engines without these, such as RE2, `re2` has what the user wrote: add `(?i)`, and take care that `$` is the very end and `\w` is ASCII. Both are empty when nothing is to be hidden. The core refuses what can take forever: a repeat within a repeat, such as `(a+)+`, and two that can match the same characters with nothing between that parts them, such as `\w*\w*-key` or `a.*b.*c`. A `.*` at the start or the end says nothing, so it is left out.

A language without regexps can match beforehand: the names are in the sources, so let the program of your adapter try all of them and hand its runtime the list. Keys of maps are only known when it runs, so hide all values under a key that isn't on the list.

It applies to parameters, variables, fields and keys, to a key without its quotes, and to each part of a dotted name as well: `^token$` matches `u.token` and `map{"token": …}`. Write `‹redacted›` for their values, so they never reach the disk.

A function whose name matches, or a part of it as in `Token.read`, hides what it returns (`out`, and variables named in `results`) and what it throws, or what the functions it calls throw. This goes for the `p` of all calls that it goes through, and for variables that catch it. Its type may stay: `error("IOError: ‹redacted›")`. The core repeats all this in the trace, but only your runtime can keep it off the disk.

## coverage.json: the independent witness, optional
`{"tool": "Go's coverage", "blocks": [{"file": "a.go", "line": 3, "cols": [12], "hits": 2, "counts": true}]}` from the untouched run. `tool` is shown to the reader.

A block is a place that the tool knows something about. `cols` are the columns on the line that it speaks of: something ran if any of them did. Without them it is the whole line. `hits` is above 0 if it ran. With `counts` it is how often the first of the `cols` was reached, and must equal that in the recording. Set it only where that is what the tool counts, for each block on its own.

Blocks of files that aren't in `files` are ignored. Leave out blocks the tool is known to get wrong, and lines that it doesn't report. Code that ran in no block is reported as unchecked. Without the file, the trace says that nothing was checked.

**What it doesn't check.** The coverage only vouches for which places ran, and with `counts` for how often. Nothing checks values, what was returned or thrown, call lines, the line in `p`, `x` and `j`, which call made which, the order of things, which round or thread something happened in, and an `h` without a count. A `cs` that was left out, or a `j` with a wrong line, shows lines as run that didn't, or the other way round. The core only sees when these contradict the rest: a line was left that the call never got to, or a call threw and its caller went on without a `j`. Code that isn't recorded, such as a library or what `-skip` leaves out, can have caught it, so say when it is in between: with `via`, or with a `cs` that begins there and not in the caller. A wrong one is shown as a fact, so these are what the scenarios below are for. A count in `o` is compared with that of the function's first segment in `h`, if both are there.

## Is it right? codetrace adapter test
    codetrace adapter test -lang toy testdata/toy/project

It records a project of yours and compares the recording with the comments in its source. `testdata/kit` has them for Go, `testdata/jvm-*` for Java and Kotlin, `testdata/python-kit` for Python: write the same functions in your language.

    # record: -run test_kit -redact ^(token|break_token)$
    # scenario: early return
    def early(n):  # want: calls=1; returns="early"
        if n > 0:
            return "early"  # want: yes
        return "late"  # want: no

- `record:` has the options of the recording that the scenarios after it share, up to the next one: `-run`, `-pkg`, `-redact`, `-timeout`.
- `scenario:` begins one of early return, branches, loop rounds, nested loops, loop in an expression, recursion, closures, thrown, caught, swallowed by a library, cleanup, tasks, async, values, redaction, names to redact, call limits, process exit, timeout, failed test, objects, origins, speed. Each has to be there, but objects only if you number them and origins only if you give `flow`, and asks for certain wants, which the test names if they are missing. In async, something is called after it resumed. `without: async, tasks: why` is for what the language doesn't have.
- `want:` is about its line, several are parted by `; `.
  About the line: `yes` and `no` (some call ran it, or none did for sure), `unknown` (nobody can say, such as after the end of a process), `each` (it ran in every round of the loop around it, and can be asked for in each, so no part of what a `while` asks. If an expression can stand before its loop, as in `[n + 1 for n in ns]`, ask it of such a line, too), `makes=Type.name` (a call of that was made there), `left` (a call was left there by an exception), `waits`, `rounds=N` of the loop that starts there, in each call, or `rounds=2,0,1` for each in their order, `name=value` of a variable or a parameter.
  About the function that starts there: `calls=N` with those that are only counted, `recorded=N`, `under=Type.name` (all its calls are made by that one), `task`, `returns=value`, `throws` or `throws="IOError: text"`. Values are as the page shows them, without type names.
  About objects: `same=p,q` and `other=p,q` of two parameters of the function that starts there, in each call, `between=state="sent"` (a call of it saw that new value first, and nobody knows what set it), `sets=state="sent"` (this line did, for an adapter that gives `set`).
  About where a value came from: `comes=NAME: 3, 4, outside`, for a variable that got its value on this line or a parameter of the function that starts here. It lists where the ways back end, in their order and each once: literals as `codetrace origin` shows them, or `zero`, `made`, `outside` and `unknown`. Some value of the name has to have exactly these.
  About the recording: `late`, `test=failed`, `fast`, and `secret=KIT-+SECRET`: neither the trace nor any file in `out` or `work` has this text. The first + is left out, so that the source doesn't have it, and the code has to put the text together when it runs.
  Ask `yes`, `no`, `unknown` and `each` only of lines with code of their own, not of a `}`.
- `fast` fails when the recorded run took longer than 3 times the untouched one plus 10 seconds, twice in a row. Both times are with the build, and the test prints them. Give it a `record:` of its own with the calls of `busy` in `testdata/kit`: 100,000, of which most are only counted.
- Any difference from the coverage tool, or a recording that contradicts itself, fails the scenarios of that recording, and so does a recording that fails, by the name of its `record:`. The others are still judged. Without coverage, a note says so.
