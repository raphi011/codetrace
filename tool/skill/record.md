# Recording a test

The test runs twice, once untouched under the language's coverage tool and once recorded, and the two are compared.

| Language | Found by | `-run` | `-pkg` |
|---|---|---|---|
| Go | `go.mod` | regexp, as in `go test -run` | `./api` |
| Java, Kotlin | Gradle or Maven build file | `OrderTest`, `OrderTest.places`, or the method | `:module` for Gradle, `module` for Maven |
| Python 3.12+ | `pyproject.toml`, `setup.py`, `setup.cfg`, `pytest.ini`, `tox.ini`, `requirements.txt` or `Pipfile` | `test_places`, `TestOrder.test_places`, `tests/test_order.py::test_places[two]` | `tests/api`, a file or a package |
| C# | `.csproj`, `.sln`, `.slnx` or `global.json` | `OrderTests`, `OrderTests.Places`, or the method | the test project: its name or path, with a target as `Shop.Tests@net8.0` |
| other | `-lang NAME` | as its adapter `codetrace-lang-NAME` takes it | as its adapter takes it |

- **Large module:** `-focus api.server.Create` makes that call the main one, with what background work did meanwhile. It is a regexp on the names from `outline`, and the first call that matches is taken. `-skip 'testutil/|_mock\.go$'` leaves out files, such as test helpers: a regexp on paths from the module's root, with `/`.
- **Several requests in one test:** focus on the one the page is about. The others are recorded too: `outline -all` lists them, and notes and story steps can use any of those calls, such as the request that set things up.
- **The repository's own way to run tests:** when a make target or a script sets up what the tests need, run codetrace through it, in place of its `go test`, `gradle test` or `pytest`, or with the same variables set. For a test that needs a database, start that the usual way first. The test runs twice, so it must find what it needs the second time as well: its own schema, or data that it cleans up.
- **Secrets:** record tests with invented data. `-redact 'iban|token'` hides fields and variables with such names, and what functions with such names return or throw. It takes a regexp of Go's, and refuses one that can take forever: a repeat within a repeat, or two that can match the same characters, such as `\w*\w*`. The same value under another name or inside another string stays. In the index a test keeps its `-redact` when it is recorded again. `-redact ''` takes it away: only do that when the user says so.
- **Slow or hanging test:** each run is stopped after 10 minutes. `-timeout 30m` allows more, and `-timeout 1m` is enough to see where a test hangs: what it did until then is recorded, and the call that hangs is still open.
- **Failing test:** it is recorded as well. A build error is printed instead.

## Which test to record
`codetrace index` runs every test of a Go or Python project once, on its own and unrecorded. Ask the user first if the suite is large or needs a database, or narrow it with `-pkg ./api`. After a change it only runs what has to run again. It writes to the user's cache, not to the project.

- `codetrace find Service.Create`, or `find orders/orders.go:40`: the tests that reach it, best first, with the command that records the first one. A test that runs most of the function and little else explains it best.
- `no test reaches it` is a fact. `unknown` isn't: the line says what is missing, such as a test that was stopped or that a build tag leaves out. `no test reaches it in its own process` isn't either: the tests that it names start programs, and nobody saw whether those run it. Say so, and don't call the function untested.
- Which function calls which only recordings show: `codetrace index record -run '^TestCreate$' -pkg ./api` makes one for the index, `index add trace.json` copies one. Where no recording has a call, nobody looked: it's no proof that there is none.
- `codetrace behaviour Service.Create` shows what a function was given and what came of it over all recordings of the index, one example for each way through it, and `behaviour NAME -t trace.json` the same for one. It is what was seen: write "in the 12 recorded calls", never "always". `R1#4` is call 4 of the first recording that it lists.
- For other languages `index` refuses. `index record` works, and all else stays unknown.

## A map of the project
`codetrace atlas -text` prints what the index knows of the whole project: packages with whom they call, main flows, what the most tests reach, what none reaches and what isn't known. `codetrace atlas orders Service.Place` tells more of a package or function, each call with the recording and the number that `show` takes. `codetrace atlas -no-open` only writes the page for the user, who can also open it in `codetrace serve`.

- Read its first lines before you use the rest: they say how many functions have a recorded call. With few, tell the user, and offer `codetrace atlas -record 5`. It records the tests that add the most, with real values, so ask first.
- `before a change` isn't true of the code as it is now. Record that test again.
- A flow is what one call did in one recording. Two calls of two recordings don't make a longer one.

## How far to trust it
- `0 mismatches`: the recording has all that the coverage tool saw.
- Mismatches are grouped by what is known of their cause, `codetrace outline -mismatches` lists all. Record once more: what only a first run does, such as setup, is gone then. Goroutines and threads can do more in one run than in the other. For a function that is still named, find out why before you explain it, and tell the reader how many are left.
- `not checked`, or checked only for whether code ran: tell the reader.
- `N more calls of X, counted but not recorded`: with many calls only the first are recorded. Their number is true and can be evidence, but what they did is unknown.
- Calls that hadn't returned when the recording ended have no result, so the end of their story is unknown.
- It has the module's own calls. Libraries are left out, and the test itself may be.
- Events of different goroutines or threads are in the order they were logged. Time isn't measured: compare calls and rounds.
