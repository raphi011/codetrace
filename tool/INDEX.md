# The index of a project

`codetrace index` finds out which tests reach which functions and lines, and `codetrace index record` and `index add` give it recordings, which show which function called which. This is what the code in `index*.go` offers to other features, and what is on the disk.

It never mixes three things: what the **coverage** of a test says, what a **recording** saw, and what is **unknown**. Every answer has a word for the last, and `Why` says what is missing. Show it, don't leave it out: "no test reaches it" is only true for `unreached`.

## Asking
All is in package `main`. `index_command.go` and `index_test.go` have examples. Functions, tests and recordings are numbers, the place in `ix.Fns`, `ix.Tests` and `ix.Recordings`. They hold until the next `openIndex`, so don't store them: `Test.ID` and file and name of a function stay.

    ix, err := openIndex(dir)          // errNoIndex if there is none. Compares it with the code as it is now, runs no test, writes nothing
    fns, err := ix.find("Service.Create")   // or "orders/orders.go:40"
    r := ix.reach(fns[0])              // r.State, r.Why, r.Hits: the tests, best first

| Call | What it says |
|---|---|
| `ix.reach(fn)` | `State` of a function, and the tests that reach it |
| `ix.line(file, line)` | the same for a line of the code as it is now, and its function in `Fn`. A line of the signature answers as the function |
| `ix.pieces(fn)` | the same for each piece of a function in the order of `ix.Fns[fn].Pieces`, such as a branch that no test runs |
| `ix.edges()`, `ix.packageEdges()` | the calls that recordings have, each with all places where it was seen |
| `ix.recordingsOf(fn)` | the recordings that have calls of a function, with the number of the first call, and `Fn` for `Node.Fn` in the trace |
| `ix.recording(i)`, `ix.trace(i)` | the path of a recording, for `-t` and `serve`, and the trace itself |
| `ix.runs(test)` | what to give `record` as `-run` and `-pkg` |
| `ix.fname(fn)` | a function's name as recordings and notes have it |
| `r.tests(ix)` | how many tests reach a place as it is now, and how many recordings have it without telling of which test they are |
| `ix.dark()`, `ix.notes()`, `ix.Unlisted` | files that nothing is known of, what else to tell the reader, such as tests that aren't known, and whether files with tests have changed |

`State` is one of:

| | A function | A line or a piece |
|---|---|---|
| `reached` | a test that is up to date runs it | a test began the piece of code that it is in |
| `start` | it only runs before or after the tests: `init`, `TestMain`, an import | the same |
| `unreached` | all tests that could reach it are known and up to date, none runs it, and none starts a program that could. `Why` names those that were skipped | the same |
| `no code` | | a comment, a bracket, a blank line |
| `unknown` | anything else | the same, and code outside of functions |

- `Hits` also has tests with `Old`: they reached it before something changed. With `Gone`, too, only a recording has it, and the coverage of the same test, which is up to date, doesn't. `reached` doesn't count them, and neither should you. `Maybe` lists tests for which nobody can tell, such as when something in the background runs it.
- **A coverage that is up to date outvotes a recording.** If nothing is known to have changed in between, the two contradict each other, and the function is `unknown`.
- `Hit.Ran` of `Hit.Of` pieces of the function ran. Both are 0 if only a recording tells. `Hit.Recording` and `Hit.Call` lead to a call of the function by this test, or are -1.
- The order of `Hits` is `better`: up to date and passed, then most of the function run, then the fewest other functions. `betterSays` has it in words, for the reader.
- **A piece that began needn't have come to its end.** A panic, `t.Fatal` or `runtime.Goexit` can leave it before the line you ask about. Only a recording tells: `Trace.status`.
- `Edge.From` is -1 for a call from code that isn't recorded, such as the test. `Sighting.Call` is the ID of the call in the recording, or with `Counted` of the recorded call in which the call was counted. With `Line` 0 the caller's line isn't known, so other code can be in between. With `Go` it was started, not called. `Old`: one of the two functions has changed since, or a type or the like that both can depend on. A call that `-focus` placed by its time is no edge.
- **No edge says nothing.** It only means that no recording has it. The same goes for a function without recordings.
- `Recording.Test` is empty if it isn't sure which single test it is of. `Recording.Age` says whether anything has changed that its test ran or depends on, in words that all pages use, and what nobody can tell. `Seen.Old` and `Why` say it of what one function did there, `Sighting.Old` of a call from one function to another. `index_age.go` decides all of these. Don't compare hashes elsewhere, or two pages say something else about the same change. `Differs` is how often it differed from the coverage, and `Lost` how many of its functions are gone. Values, results and errors aren't in the index: open the recording with `ix.trace`, and go through `Node.Fn`.
- In Python the files with tests are part of the code, as in its recordings: `ix.Lang.tests(file)` tells. In Go they aren't.

To bring it up to date from code, do as `indexRefresh` does: `changing`, `ix.compare`, `ix.refresh`, `unlock`. To record on demand: `ix.record`.

## For the features that build on it
- **All packages:** `ix.atlas("")` in `atlas.go` has all of this at once, as the page and the text of `codetrace atlas` do: functions, edges with their proofs, main flows, and `ix.cover(n, nil)` with the tests to record next. Else `ix.Fns` with `Pkg`, `ix.reach` for unreached code, `ix.packageEdges()`. How many tests reach a function is `Reach.tests`, not the number of `Hits`: a recording of a part of a test is one, too. How often it was called `Calls` in `recordingsOf`.
- **A path to learn the code:** `ix.propose(n)` in `path_propose.go` picks the tests, and `pathSays` says how. `loadPath(file)` and its `report()` say of each stop whether it can be read, and of each package how much the stories reach.
- **Something to read about the project:** give it to the map as an `atlasPage` with a kind of its own, and name the kind in `AtlasHome.svelte`. Paths do that in `atlas.addPaths`. The start page of `serve` has one entry for each project, which leads to its map, so nothing needs a link of its own there. A walkthrough of a pull request belongs there.
- **A pull request:** refresh the index on the new code, then `ix.line` for each line that was added or changed. For lines that were deleted, ask an index of the old code: it is of another folder, so a worktree of the base has its own.
- **One function everywhere:** `ix.observe(fn)` in `behaviour.go` has it: the ways through the function, errors, callers and callees, lines, and the tests without a recording. It opens all recordings of the function, so ask for one function at a time. In `serve` its page is `behaviour/ID/?fn=KEY` below the server's key, with `ID` from `server.projects()`, as the map has at `map-ID/`, and `KEY` from `ix.keys()`, query-escaped. Without `fn` it lists all functions.

## Where it is
In the user's cache, never in the project: `~/.cache/codetrace/index/NAME-HASH/`, by the path of the module. With `CODETRACE_CACHE` it is next to that file. `index.json` has names, paths and what failing tests said, `recordings/*.json` source and real values. All files can only be read by the user. `codetrace index remove` deletes them. `codetrace serve` lists the recordings when it is given that folder.

A recording that is added is copied, so an edge still has its proof when `trace.json` is written anew. One recording is kept for each test, the last. Notes can be added to it with `annotate -t`. The histories of its objects are in it, too. The number of an object says nothing outside of its recording: in another one of the same test it can be another object's. So compare values, which have no numbers, and never the numbers. If its calls are others than the index knows, `ix.trace` refuses it.

## index.json
`index` is the version, now 2. Of version 1, which measured less, only the recordings and the options are taken over, and all tests have to run again. Other versions are refused, and `codetrace index -all` starts anew.

- `files`: `hash` of the text, `shared` of all that isn't in the body of a function, `why` nothing is known of it.
- `fns`: `name`, `pkg`, `file`, `line`, `body`, `end`, `lit` and `of` as in [ADAPTERS.md](ADAPTERS.md), `hash` of the code without its comments, and `pieces`: [line, column, line, column] with the end exclusive.
- `tests`: `id`, `name`, `pkg`, `file`, `line`, `group`, `result` (passed, failed, skipped), `told` (it left a coverage), `why`, `date`, `took` in milliseconds. `ran` has for each function that it reached [function, piece, piece, …], or only [function] if all its pieces ran. `maybe` is the same for what nobody can tell. `was` are functions that it reached and that have changed since. `starts` are programs that it started and that can run code of the project, `itself` a copy of the test program. With `twins`, a package and its `x_test` both have a test with this name, and Go only runs them together.
- `groups`: tests with one program, in Go a package. `start` is what runs without a test, `unsure` what of it isn't the same each time, `why` that it can't be built, `blind` that nobody knows what it read before its tests.
- `gaps`: tests that aren't in `tests`, `why`, and in `pkgs` the only packages that they can reach. Without `pkgs` that can be all.
- `sum`, `with`, `inputs`, `touch`: what a test or a group depends on, see below.
- `recordings`: what they are, their functions with the number of `calls` and the `first`, `edges` between these, `below`: for each function those that ran below its calls, and `flows`: the calls from outside that ran the most functions, with their calls into other packages. The edges alone don't tell what followed from one call. `skip` and `redact` are the options that it was made with, or `unsaid` that it doesn't tell. `reads` is what its test read, with the hashes of then, and `cover` all functions that it reached by its coverage, both null if the test wasn't measured then. `left` has the hashes of what `skip` left out.

## When a test runs again
Each test has the hash of what it depends on. It is up to date while that is the same:

- the code of all functions that it reached, and its own
- all code outside of functions, and the code that runs before the tests, in everything its program is made of
- the versions of the language and of libraries, and the options
- the files in the repository that it opened, those whose size or time it asked for, and the environment variables that it read. That goes for what the program read before its tests, too, such as in `TestMain` or a variable of a package
- what an example has to print

So a change in a function runs only the tests that reach it, and a comment none. A changed type, variable, signature or helper in a file with Go tests runs all tests of the packages that have to do with it. A test without coverage depends on all code. Failed tests don't run again on their own: `-failed` does that, and `-all` runs everything.

What nobody sees: other programs that a test starts, with what they run and read, the network, the time, and files outside of the repository. In Python also whether a file only was looked for. After such a change use `-all`. A function that no test reaches is `unknown` while a test starts a program that could run it. Programs such as `git` and `ls`, listed in `runsNothing`, don't count, and a copy of a Go test program can only run the packages that are in it.

## What else isn't known
- **Tests that aren't run here:** in Go those behind a build constraint, those that can't be read, and those of a module below this one. In Python files that can't be loaded, doctests and other things that aren't functions, and what pytest's own options leave out. In Go only the functions become `unknown` that such a test could reach by its imports.
- **pytest is missing:** `index` refuses a project that uses it. unittest would find other tests.

## Recording again
A test is recorded again with the `-skip` and `-redact` of its recording, by all commands that record into the index, and the commands that are shown have them. What was redacted stays so: another `-redact` is added to the one before, and only `-redact ''` takes it away. Where a recording doesn't tell with what it was redacted, `index record` asks for it. `index add` refuses a recording that has less redacted than the one that it would replace. In code, use `ix.takeIn` or `ix.record`, and `ix.optionsFor(test)` for a command.

## Languages

| Language | Which test reaches what |
|---|---|
| Go | One program for each package, built with `-coverpkg=./...`, and run once for each test, example and fuzz test with its seeds. It also runs twice without a test, and what that does is subtracted, by how often each piece ran. If something runs in the background by then, it is watched for as long as the tests take, and what it does counts for no test. Go's package `internal/testlog` is replaced in these programs by `testlog.go.txt`, which also notes what is read before the tests. So the first index with a version of Go builds its library once more. |
| Python | pytest or unittest lists the tests. Each runs in a process of its own under the standard library's `trace`, all its parameters at once. Counting starts after the imports. |
| Java, Kotlin, C#, other adapters | Not measured. `codetrace index` refuses, and all that isn't in a recording is unknown. |

Each test runs in a process of its own, since what one leaves behind, such as a filled cache, changes what the next one reaches. So a test that only works after another one fails here.

An adapter that can do it implements `measurer` in `index_update.go`: `survey` reads the code and runs nothing, `program` runs tests. For Java and Kotlin, JaCoCo's agent could write one file for each test, with a listener that resets it in between. For C#, Coverlet would need one run for each test. In both, tests would share a process, or each start would cost seconds.
