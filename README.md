# codetrace

Records what one test really did, lets an agent explain it with checked notes, and shows it as one readable page. Your repository is never modified, and the page loads nothing from the network.

    cd tool && go install . && cd ..
    codetrace record -dir shop -pkg ./api -run TestCreateOrder -title "POST /orders"
    codetrace annotate notes.json
    codetrace view

Go, Java, Kotlin, Python and C# are built in, and the build file tells the language. Another one needs an adapter, a program named `codetrace-lang-NAME` in your PATH, and `record -lang NAME`. [tool/ADAPTERS.md](tool/ADAPTERS.md) describes what it has to write, and `codetrace adapter test` checks that it does.

In your own module, leave out `-dir`. Add `trace.json` and `trace.html` to `.gitignore`: they hold your source and real values.

## What do you want to know?
| Question | Start with | Where it says more |
|---|---|---|
| What did this test really do? | `codetrace record -run TestName -view` | [Reading the page](#reading-the-page) |
| Where did this value come from? What happened to this object? | a press on the value, `origin`, `history` | [Reading the page](#reading-the-page), [Follow an object](#follow-an-object) |
| What is in this project, and where do I start? | `codetrace index`, then `codetrace atlas` | [A whole project](#a-whole-project), [The map of a project](#the-map-of-a-project) |
| What does this function do, and which tests reach it? | `codetrace behaviour FUNCTION`, `codetrace find FUNCTION` | [What one function did](#what-one-function-did) |
| How do I introduce somebody to it? | `codetrace path propose` | [A path for someone new](#a-path-for-someone-new) |
| What does this branch do differently? | `codetrace changes` | [What a branch changes](#what-a-branch-changes) |
| Is this really a fault? | `codetrace review` | [Reviews](#reviews) |
| All of it in one place, with an agent to ask | `codetrace serve` | [Ask an agent](#ask-an-agent) |

A few words mean the same everywhere. A **recording** is what one test did. A **story** explains one recording, in steps. The **index** knows which tests reach which code of a project, and keeps recordings. The **map** is made from it. A **path** is some stories in an order. **Changes** compare recordings from before and after. A **review** has findings, each with recordings that prove it. "Unknown" means that nobody knows it, never that there is nothing.

| Command | What it does |
|---|---|
| `record -run TestName` | runs the test twice, once for the language's own coverage and once recorded, and compares them |
| `view` | writes and opens the page |
| `outline`, `show ID` | the recording as text, for an agent or the terminal |
| `origin ID NAME` | where a value came from, back to its inputs (experimental) |
| `history`, `history ID` | the objects that changed, and what happened to one of them |
| `annotate FILE` | checks notes against the recording and adds the valid ones |
| `notes` | lists the notes, `annotate -drop ID` removes one |
| `index` | which tests reach which code of the whole project |
| `atlas` | the map of the whole project |
| `find FUNCTION` | the tests that reach a function, best first |
| `behaviour FUNCTION` | what a function was given and what came of it, in all recordings of the index |
| `path` | stories in an order that introduces the project to someone new |
| `changes` | what a branch changes in behaviour, beside its diff |
| `review` | findings about the code that were run |
| `serve` | the projects, recordings, paths, changes and reviews of a folder in one place, with a chat |
| `guide` | the skill for agents, `guide notes` one part of it |

## Reading the page
`codetrace outline` lists only the focus of a trace that has one; `outline -all` lists every call.

If the notes have a story, the page opens on it: a guided tour in one column, read from top to bottom, with the lines each step talks about below its words. Scroll, or go from step to step with the arrow keys, open any of the code in **Read**, and come back with **Story** to where you left it. The links at the edges of a snippet show ten more lines above or below it. What isn't part of the call is marked as context. `codetrace guide` tells an agent how to write one.

The icon beside the title says how the recording was checked: grey when nothing differs, amber when all that differs has a likely reason, such as the timing of goroutines, and red when something has none. Hover it for the details and the commit.

The page and `outline` name the commit that was checked out, and say when the traced directory had uncommitted changes, because then the commit alone isn't what ran.

**Where did this value come from?** Press a value in **Values** or beside a line, and the panel shows the way back: which assignment, which call's result, which argument of which caller, down to a literal or to what came from outside, such as the test. Each step leads to its line, in the round of its loop. Where several went into a value, as in a sum, all are shown. `codetrace origin 4 order.Total` tells the same in the terminal, and `-line` and `-round` pick one of several values. This is experimental: it is worked out from the recording and the source and can still be wrong, so check the lines it names.

It is worked out from the source and the calls that were recorded, never from values that look alike. Where that isn't enough, it says "unknown" and why: a write through a pointer that could have been to another place, a call that was only counted, code that isn't recorded and could have changed it, another goroutine, a channel, an element of an array. A place with an equal value is then at most named as "same value, not proven". The conditions that led to a line aren't part of the way. This is only there for Go so far, and for recordings made since it exists.

The sidebar beside the code has a tab for each thing it can show, and they stay in reach when it's collapsed. **Values** has the arguments and results of the call you are reading, and follows it. **Code** is the file or definition you opened last, by a click on a name, or else the current function in its file. **Calls** lists all calls of the current function with what they were given and returned, and each leads to its place in **Read**. **Objects** follows one object through the run, see below. **Hidden** lists the functions to hide. A press on the open tab collapses the sidebar, and `v` shows or hides the values.

The agent's notes also say which functions are noise, such as id parsing, and the page hides their calls. Hover a call and press **Hide**, or press `h`, to hide more; **Options** lists every function. A hidden call leaves a small link on its line. Your choices stay in the browser.

Press `Ctrl K` or `/` to find a call, a value or an action, and `n` to go on to the next match. `j` and `k` step through the calls, `b` goes back to where you jumped from. The browser's back and forward do the same for every click, with the panel and the scroll position, and the address can be reloaded or copied: it holds numbers, no code or values. Calls you step through quickly are one step back. The timeline shows the calls in the order of events: scroll to zoom, drag to move.

`z` lets the part of the page that has the focus fill the window, or else the one under the pointer. So does the button in its corner. `Escape` puts it back. It closes by itself when a click leads to something it can't show.

The button with an editor's name opens the line there, and the arrow beside it lists the editors that `view` found on this machine. A page can only follow links, so VS Code, VSCodium, Cursor, Windsurf and Zed open directly. For the others, such as Helix, Vim and the JetBrains ones, it copies the command. Under `codetrace serve` all of them open directly, those for the terminal in a new window. When a file wasn't as recorded at the time the page was made, the button says so first. The page names your editors and has a checksum of each file that is still as recorded, which you may want to know before you pass it on.

Notes on functions are kept in your user cache folder and reused until the function's source changes. Set `CODETRACE_CACHE` to use another file.

In a large module, `record -skip REGEXP` leaves out files such as test helpers, and `record -focus api.server.Create` opens the page on that call. Work that older goroutines did while it ran is shown inside it, marked as background: it was placed by time, so it isn't proven to belong to the call.

A run of the test is stopped after 10 minutes, with the build that runs it. `record -timeout 30m` allows more. What it did until then is recorded, and the page says that it was stopped. The test runs twice, each time with this limit.

`record -redact 'iban|token'` hides the values of fields and variables with a matching name, and what a function with a matching name returns, throws or panics with. For a method the name of its type counts too. When it is given, what a failing test prints is held back.

The regexp is one of [Go's](https://pkg.go.dev/regexp/syntax), ignores case and means the same in every language: `\w`, `\d` and `\b` are about ASCII, and `$` is the very end. `record` refuses what can take forever: a repeat within a repeat, such as `(a+)+`, and two that can match the same characters, such as `\w*\w*`. A `.*` at its start or end says nothing and is dropped. It also refuses signs above U+FFFF.

It goes by names, so the same value stays readable under another one: in an argument of such a function or in what it stores elsewhere, in another function's parameter or result, inside a longer string, or in a recovered panic that became another error. Go hides it in the variable that a call's result or a `recover` is assigned to, but not if the function was called through a variable with another name. Use test data.

## Follow an object
The tab **Objects** and `codetrace history` list the objects that were seen to change, such as `Order #6`. Pick one, there or below the values of a call, and read what happened to it from `new` to `paid`: where it was seen first, each field that changed, with the old and the new value, and which calls got or returned it. Each entry leads to its place in **Read**, in the right round of a loop.

    codetrace history -type Order
    codetrace history 6

Two orders with equal fields are two objects. The number is the object's own for all of the recording. An address that is used again isn't taken for the old object, no `equals`, `GetHashCode` or `__eq__` is called, and nothing is kept alive. In Python the weak reference that this takes counts for `weakref.getweakrefcount`.

An object is only seen where a call begins or ends and where a line sets a variable. So there are two kinds of changes:

- **Set by line 50**: the line is an assignment to that field of that object, and this is the value it left there. What stands beside it as **last seen as** is what the field had when anyone looked before. Something else can have changed it between, so the line didn't always replace that value. Only Go tells this.
- **Changed by unknown code between** two places: something in between did it. That can be a line of yours, a library, code that isn't recorded, or another thread. It is never put down to the line that saw it next. A change that was undone before anyone looked again isn't seen at all.

What it can't know, it says:

- Two threads looked at the same time: then which value came first is unknown. In a program with a data race, the value beside a line that set a field can be one that another thread wrote right then.
- A value is cut, redacted or looks like others: then that nothing changed isn't known either, and the history names those fields. Functions, channels and Go's pointers to plain values look alike. So do two fields or keys with the same text, such as `1` and `int64(1)` in a `map[any]int`. A cut list or map can hide changes.
- What isn't an object is compared by what it shows. That a list was replaced by an equal one isn't seen.
- A key of a map that is an object is that object, whatever is in it. If the key changes, the map is as it was.
- An object inside another one is only named there: a change of `order.Customer` to another customer is the order's, and a new name of that customer is the customer's.
- Of the places where it was only a part of what was passed, the first 30 are kept, and of its changes the first 1000. The history says how many more there were.
- Equal neighbours in a list are written once, with a count. They are still told apart, unless there are so many that writing them out would take more than 20,000 characters: then nobody knows which objects those were.
- A recording keeps the histories of 20,000 objects. The page and `history` say how many more there were, and nothing of whether they changed.
- A process numbers about a million objects at once, in C# two million in all. After the first one that is too many, no new one gets a number, so those have no history, and nothing counts them. The page and `history` say when that happened.

| Language | What has a history |
|---|---|
| Go | structs of your module behind a pointer, variables with such a struct that a pointer or a closure shares, and maps. It needs Go 1.26. A struct that is passed or stored by value is a copy, so it has none, and neither has a slice. What a finalizer (`runtime.SetFinalizer`) gets has a new number there, so its history ends before and another begins |
| Java, Kotlin | objects of your classes. Collections, arrays, lambdas, Kotlin's value classes and classes with a `finalize` have none. A field with the name of one in a base class is told apart: `Base.id` |
| Python | objects of your classes. A `dict`, a `list`, named tuples, classes with a `__del__` and those with `__slots__` but no `__weakref__` have none. An attribute that wasn't there before is a change, but not those that `__init__` sets first |
| C# | objects of your classes and record classes. Structs, collections and anonymous types have none |

Others need an adapter that numbers objects. A recording without them, also an older one, says so.

## A whole project
    codetrace index -dir shop
    codetrace find Store.Reserve -dir shop
    codetrace index record -dir shop -run '^TestCreateOrder$' -pkg ./api

`index` runs each test on its own under the language's coverage, without recording it, and notes which functions and lines it reaches. Run it again after a change: only those tests run that the change can have to do with. `find` lists the tests of a function, best first: those that are up to date and passed, then those that run most of it, then those that reach the fewest other functions. It takes a name such as `Store.Reserve` or a place such as `stock/stock.go:21`, and `-record` records the first test right away.

Coverage doesn't tell which function called which. Only recordings do, so `index record` makes one for the index, and `index add trace.json` copies one that you have. `codetrace index status` says what is known and what isn't up to date, and runs nothing.

- What nobody knows is called unknown. A test that ends its process or is stopped leaves no coverage, and while there is one, no function counts as reached by none.
- That a test reaches a line means that it began the piece of code with it. If a panic left it before the line, only a recording shows that.
- It works for Go, and for Python with pytest or unittest. For Java, Kotlin, C# and other adapters `index` refuses: there the index only has what recordings show.
- Each test has a process of its own, so a large suite takes longer than usual the first time. `-pkg` and `-run` choose some tests, `-short` is that of `go test`. Tests of one Go package never run at once, and `-p 1` also keeps packages apart, such as for a database that they share.
- Go: `init` functions and `TestMain` run for every test, so they count for none. Files with cgo or `//line` comments aren't looked at.
- Nobody sees what other programs do that a test starts. A function that only such a program could run is counted apart, with "no test reaches it in its own process" and the names of these tests. A program that Go built from known packages, such as with `go run PACKAGE`, can only run what is in it, unless something in it could start programs in turn.
- A function is "unknown", not "reached by none", while there are tests that can't run here, such as those behind a build tag, in another module or, in Python, in a file that can't be loaded. Nor does anybody see when something changes outside of the repository. `index -all` runs all tests again.
- A test that is recorded again keeps the `-skip` of its recording. What one recording of the index has redacted, all new ones do, whatever test they are of. Only `-redact ''` records the hidden values.

The index is in your user cache folder and holds names, source and real values. `index remove` deletes it. [tool/INDEX.md](tool/INDEX.md) describes the file and what other code can ask it.

### What one function did
    codetrace behaviour Store.Reserve -dir shop
    codetrace behaviour Store.Reserve -dir shop -view

`behaviour` goes through all recordings of the index and shows what the function was given and what it returned, how it failed, who called it and what it called. `-view` writes that as a page, on which each example leads to its call in its recording. `serve` has the same page for each function of an indexed project, and the project's map leads there. `behaviour NAME -t trace.json` looks at one recording, without an index.

It is what was seen, not a specification, so it says in how many calls, recordings and tests, and which tests reach the function without a recording, with the command that makes one.

- Many calls become a few **ways through the function**: calls went the same way if the same pieces of its code began, however often, and if they ended alike, with a result, an error or a panic. The example of each is the call with the shortest values, if there is one of which none was cut or hidden.
- **The same arguments, another result** is shown with whether the receiver was recorded the same, and without a reason: nobody knows it. Where the recording tells objects apart, it also says if one object was the receiver with each of these results, or if none was for two of them. That only holds within one recording. Results that were cut or redacted can be the same, so they don't count. Arguments that weren't recorded in full are named, and in Go also those whose type is an interface or has a pointer: `1` as an `int` and as an `int64`, or two errors with one text, are written alike and aren't the same.
- Recordings from before a change are kept apart, also when only something that the function called has changed, or a type, a variable or a library. If only the test has changed, its calls stay, and the test is listed as one to record again.
- **Never ran** are lines that no test runs, by the index, which is only said when all tests are known and up to date. For others it says "unknown" and why.
- Calls over the limit of a recording are counted. What they did, nobody has seen.

## The map of a project
    codetrace atlas -dir shop -record 5
    codetrace atlas -dir shop -text
    codetrace atlas -dir shop orders Service.Place

It is made from the index, runs no test without `-record`, and opens a page that says what is here and where to start:

- **Map:** the packages and which call each other, callers above, or from left to right where they call each other in a long chain. Many packages are put together by their folder. A click on a package narrows to it, down to its files and functions. A line leads to its calls.
- **Where to start:** the paths that were made for the project, what its branches change, functions named `main`, and the main flows: the calls from outside that ran the most different functions, with what they called in other packages.
- **Hot spots:** the functions that the most tests reach, that the most others call, or that were called most. The page says what it counts.
- **What no test reaches,** and apart from it what only a program could that a test starts, and what isn't known, by the reason.

A function shows its tests, its callers, whom it calls, its recordings and its source, and leads to what it was given and what came of it. With `-text`, or the name of a package or function, all of this is printed.

Only recordings show who calls whom, so the page says how many functions they have. Where there is no line, no recording has a call, which doesn't prove that there is none. Each line names the recording and the call that show it. A call that was seen before one of the two functions changed is marked, and isn't counted. A recording says what has changed since, or that nobody can tell. Paths, the page of a function and `index status` go by the same rule. The code of tests isn't on the map.

`-record 5` first records up to five tests into the index: each time the one that passed and reaches the most functions of which no recording has a call yet. For a language whose tests `index` can't measure there is nothing to choose by, so record those that you know with `index record`.

In `codetrace serve` the map is the home of the project: the start page has one entry for each project with an index, and all else that is known of it is reached from its map. Its recordings, paths and changes have a link back to it. It is made anew each time you open it, and a call opens in its recording. The page of `codetrace atlas` is a file, so there it shows the commands instead: for a call, a path and the page of a function. The file is beside the index in your user cache folder, or where `-o` says. It holds source and names, so keep it out of the repository, as `trace.html`.

## A path for someone new
    codetrace path propose -dir shop -o shop/path.json
    codetrace path record shop/path.json
    codetrace path check shop/path.json
    codetrace path view shop/path.json

A path is some tests in an order, each told as a story. `propose` picks them from the index: first a simple main flow, then always the test that runs the most functions that no stop before ran, and at the end up to two that sound like a failure. It says how it chose, and why each one. What the tests mean it can't know, so change the file as you like, or let an agent do it: `codetrace guide path` tells it how. codetrace itself asks no model.

`record` records the stops that aren't recorded yet or whose code has changed, into the index, and adds the stories if all they say holds. `check` runs nothing. It says which stops have no recording, no story or one that doesn't hold, which are out of date and what changed, and which packages no story reaches. It fails if something has to be done, so a build can run it where the recordings are.

The page has the stops with what each teaches, what to know before it and why it's there. Those are the author's words, and what was recorded stands apart from them. What you have read is kept in your browser: a stop counts once you reach the last step of its story, and you can change that. In a story, `[` and `]` go to the previous and next stop. `codetrace serve` lists the path files that it finds at their project, or before the recordings if that has no index.

**The path file can be in the repository**, so that a team shares it. It names tests and has no source and no recording. The stories are in files of their own, which the stops name in `notes`, and can be there, too: they have the words, numbers of lines and the values that the evidence names, so look at those first. Everybody else runs `codetrace index` once for Python, then `path record`, which records the tests on their machine and checks the stories against that. A story about a value that is another one in each run, such as a random ID, is rejected then, and so can be one about a test with goroutines, threads or tasks, whose calls have other numbers in each recording. The recordings and the pages stay in your cache, as they hold source and real values.

- Whether a stop is out of date goes by the functions that ran, the test itself, all that is outside of functions, such as types and helpers of the tests, and the files and variables that the test read. Those are only known if `codetrace index` ran the test before it was recorded, and else the page says so. After `index add` nobody knows what the test was, either. What a test gets from other programs or the network isn't looked at.
- A stop with another `skip` or `redact` than its recording counts as not recorded, and `path record` records it again. More may be redacted in the recording than the stop says.
- **A story that holds isn't lost while its code hasn't changed.** `path record` and `index record` then keep the recording that has it. If one is made anew all the same, as with `-all`, it is only taken if the whole story holds on it, too, and for the same calls: with the same callers, arguments, results and lines. Else the old one stays, the output says why, and `path check` and the page say it until a new one is taken. If the test failed that time, or what the story says didn't hold though no calls ran at the same time, the stop isn't ready. `path record -new STOP` or `index record -new` takes the new one whatever becomes of the story. A recording that shows what `-redact` or `-skip` now hides never stays.
- When a new recording took the place of one whose story doesn't hold on it, the old one is set aside, and `codetrace path refit path.json [STOP]` compares both. It writes a draft of the notes with the new numbers beside the file and says for each call why it proposes it and what differs. Those where only you can decide come first; those that differ only in times or random IDs, with no other call that it can be, are just counted and named. It adds no story: read the draft, correct it, and `path record` checks it as always.
- If the story holds on the new one by its numbers, but not for the same calls, or nobody can compare them as something is redacted, `path record` says LOOK. `path check` and the page say it, too, and the stop isn't ready, until you correct the story or say that it's right: `codetrace path record -looked STOP path.json`.
- A story that holds can still be out of date in its words: only its values and lines are checked.
- For languages that `index` can't measure, name the tests yourself. What the path leaves out is then unknown.

## What a branch changes
    codetrace changes
    codetrace changes -base main -head feature
    codetrace changes view

`changes` runs a few tests before and after a change and tells, for each changed function, what it does differently: arguments, results, errors, the lines it takes, and the calls it makes. The head is the working tree, or `HEAD` if all is committed. The base is where the head left the main branch, or `HEAD` for a working tree on that branch. Main branches are the default one of `origin` and `upstream`, and `main`, `master`, `develop`, `development` and `trunk`, here or there: the one that the head left last counts. The first lines say which it is, and warn where that is doubtful, such as without any main branch. In a shallow clone that lacks the place, or after merges in both directions, there is no single base, so it asks for one with `-base` and says what each choice tells beside what the head did.

- **Tests.** Each side is copied and gets an index of its own, since deleted lines only ran at the base and added ones only at the head. Chosen are few tests that together run every changed line that any test runs and read every changed file, such as test data, that any test reads. Tests whose result turned come first, then those that are there on both sides, as a new test can't show what the old code did. If `go.mod` or the like changes the versions that a test is built with, any test can differ, so more are added up to `-n`, and it says that the others can differ, too. In Python both sides run with the packages that are installed. `-n` limits their number, and `-run` with `-pkg` names one instead. A new test also runs on the old code, with the head's test files in place of its own.
- **Chance.** Each side is recorded three times, or as `-times` says, and tests that show a difference seven times. A difference is what was the same in all runs of each side and isn't the same between them. Times, random IDs and the like are named as varying. Chance can still look like a change: something that comes out like a coin does it once in 8192 times.
- **The same call.** Functions are matched by name and place, then by their code, and calls by their caller, their function and their arguments. Where that leaves a choice, they aren't matched, and it says so.
- **What it doesn't know.** Changed lines that no test ran are listed, and so are those of which nobody knows it. Code outside of functions, such as a constant, isn't counted, but the functions that name it are looked at. "No difference seen" is about the calls in the tests that are named, not about all inputs. Another type is a difference where the recording has its name, unless the type only has another name now. For Go, Java, Kotlin and C# it has none for numbers, texts, lists and maps, nor for what a generic type was made for. So where the code allows any type, such as with `any` or `Object`, `int` can have become `int64` unseen, and a note at the function says which values that goes for. In Java, Kotlin and C# only the head of the function tells where any type can be, so a field that takes any goes unnoticed. Of Go's errors only the text is compared. Of a function with very many calls in a test only the first are recorded, and it says how many are missing. Where not all tests are known, such as those behind a build tag, a line that no known test ran is unknown, with the reason.

The page has the differences beside the diff, with a sign at each changed line for whether it ran. Each difference opens its call in the recording before or after, and **Before** and **After** switch between them. `changes show -lines` tells the same as text, and `outline`, `show` and `view` take one run with `-t 'changes.json#1/after'`. An agent can add checked words with `changes annotate`, and `serve` lists the file at its project, so far without a chat. The map is linked from there. It shows the code as it is now, which can be neither the base nor the head, and the page says so.

It works for Go and Python. For Java, Kotlin, C# and other adapters nobody knows which tests run a line, so there you name one with `-run`, and which other tests run the changed lines stays unknown.

Your repository, its branches and your own index stay as they are. But tests are programs that can do all that you can. If the head or the base isn't in what is checked out, or if commits are by somebody else, it first tells what it would run and asks. Read it, then answer, or give `-yes` in a script. Who wrote a commit is only what the commit says. A file that this machine didn't make says so. What was redacted in the file before, or in recordings of the index, is redacted again, unless you say `-redact ''`. What is redacted can't be compared, and the page says of how many functions. It holds source and real values: add `changes.json` and `changes.html` to `.gitignore`. A file with such a name that codetrace didn't make, or that git tracks, is never written over: name another one with `-t` or `-o`.

What was measured of both sides stays in the folder `codetrace-changes` of your user cache, or beside the file that `CODETRACE_CACHE` names, so that the next time is faster. That holds names, source and what failed tests said, without the latter if you give `-redact`. `changes clean` removes it, with `-all` for all projects, and what wasn't used for 30 days goes away by itself. Only folders that `changes` made and marked are removed, and none that another run uses.

## Reviews
A finding is a story of its own, and codetrace only takes it when a recording shows what it claims:

    codetrace review start -dir shop -title "Review of the shop"
    codetrace review run stock-leak -run TestStockComesBack -pkg ./orders -add tool/testdata/review/leak/add -fix tool/testdata/review/leak/fix
    codetrace review add tool/testdata/review/leak.json
    codetrace review view

`run` copies the repository without ignored files, adds the test from `-add` and records it three times, then again with the files from `-fix`, each time in a fresh copy. `add` checks the claim: what was recorded, what was expected, and with a fix that the same call now gives it and the test passes. An improvement must also show a result that stayed the same. The same call is found in another run by its arguments, and its receiver may differ. `"ignore": ["requestID"]` in a finding lets a field differ too, unless it is what was measured. The list and the page tell the reader, and name what wasn't found again in which run. `tool/testdata/review` has two complete findings.

The page opens on all findings, with what isn't proven apart from them. Each one has a page with the reviewer's words on one side and what was measured on the other, the fix and the test that was added, and then its story. **Read** and **Call tree** switch between the code as it is and with the fix, and mark what isn't in the repository. `[` and `]` go to the previous and next finding, `Escape` and the browser's back to all of them.

The list and the page tell what was measured from what the reviewer says. They also say who expected it, a line of the repository or only the reviewer, what an added test does besides testing, how often a finding was run, and whether the code has changed since. `codetrace review verify` runs all proofs again.

A review file from someone else can be made up, results and recordings too. So the list, the page and the chat say "not checked here" for each finding that this machine didn't run as it is in the file. `run` and `verify` note what they ran in the user's cache, next to `functions.json`. `verify` checks such a review by running the tests in it, which are programs that can do all that you can. It first tells what it would run: the code, the test, the options, the adapter and the files it adds. Read those first, then answer its question, or give `-yes` in a script. What the page shows of a test or a fix is always worked out from what would run.

A review holds your source, real values and the names of uncommitted files. Add `review.json` and `review.html` to `.gitignore`.

## Ask an agent
    codetrace serve
    codetrace serve -t review.json

The first has an entry for each project with an index, with its map, its paths and its changes, and below them the recordings and reviews in this folder and four levels below, the newest first, with what is in them and whether the code has changed since. Type to filter, and use the arrow keys and `Enter`. The arrow keys go through the projects, too. `serve FOLDER` or several files list those instead. Files are recognised by what is in them, if their name ends in `.json`. Links and folders such as `node_modules`, `vendor` and `build` are left out. What can't be opened is listed apart, with the reason and mostly the command that records it again. A new recording is there when you open the list again.

`-t FILE` opens one directly. The books button in the top bar leads to the list, and `Ctrl K` to the other recordings. The browser's back returns to where you were in each.

Each page has a chat that asks Claude Code (`claude`), which has to be installed and logged in. Select lines by their numbers, with a click, a drag, or a click and another one with shift, or with `s` and shift with the arrows, and press `c` to ask about them. Without a selection `c` takes the current call or step. Values, notes, rounds of a loop, functions and packages have a small button for the same. In a review so do a finding, what was measured, a change and each changed line, and the agent is told which words are the reviewer's. Places and calls in an answer lead to the code, and the browser's back returns to where you were, with the chat still open.

A question sends the call tree or the list of findings, what you added and what the agent reads to the agent's provider. Claude Code also sends your git user name, the branch, the status and the last commits. Nothing is sent before you ask. The agent can read secrets in the project, such as a `.env` file, even if you recorded with `-redact`. `.git` is closed to Claude Code and Antigravity, as it can hold passwords. A conversation is about one recording: it ends when you go to another one or reload the page, so open the other one in a new tab to keep it; the agents keep their own history on this machine.

Claude Code has three tools that read files in the traced folder, and codetrace's own for the recording that the chat is about: its call tree, its calls, and what one function did in it. Hooks, MCP servers and settings, yours and the project's, are off. The other agents can do more, so you have to ask for them, as in `-agents claude,agy`:

- **Antigravity** (`agy`) runs the hooks and MCP servers of the folder it is started in. So it starts in an empty one, and reads the project only through codetrace. Writing, commands and opening web pages are denied. It can still search the web, and so send out what it has read, and your own hooks, plugins, rules and MCP servers for it load.
- **Codex** (`codex`) reads by running commands in its read-only sandbox, which can see files outside the project. This follows its documentation and is untested, and so is what a project can make it do.

Agents may read the folder that was recorded, for each recording its own, and only if it is in the repository where you started the command, or in that folder if there is no repository. Others in the list can be read, but have no chat and no editors, and say why. For one of those, start the command in its project, or name the folder with `-t FILE -dir FOLDER`, also if the source has moved. Your home folder and `/` are refused. If files have changed since the recording, the chat names them and tells the agent. After a new recording, reload the page.

The server listens on 127.0.0.1 at a random port and stops with `Ctrl C`. The agents and all they started end with it, also when it is killed. On macOS a program that left the agent's process group stays, and on Windows an agent can. Its address holds a random key, so don't share it: whoever has it can ask the agent and open your editors. A page from `codetrace view` has no chat, but its lines can be selected and copied in the same way.

## The skill
`tool/skill` is a skill for coding agents: recording, notes, stories, paths, reviews and changes. `codetrace guide` prints the same files. To have it in every repository, link it once, for Claude Code with

    ln -s "$PWD/tool/skill" ~/.claude/skills/codetrace

## Java and Kotlin
    codetrace record -run CheckoutTest.pays
    codetrace record -pkg :core -run 'a cart describes itself'

`-run` takes `TestClass`, `TestClass.method` or a method. Kotest has no methods, so give the class. `-pkg` names a module: `:core` for Gradle, `core` for Maven. The project's wrapper is used, or else `gradle` or `mvn` from your PATH.

- An agent records the test while it runs, and a second run under JaCoCo checks it. JaCoCo only tells whether a line ran. It is fetched once from Maven Central, or from the mirror in `CODETRACE_MAVEN`, into your user cache folder. Without it nothing is checked.
- Gradle builds into the user cache folder, and your project stays as it is, also with a `buildSrc` or included builds. Only a build script that works with a fixed path instead of `layout.buildDirectory` still writes there. Maven has no such switch, so it writes to `target/` as always.
- Calls to an `inline` function aren't shown, but a lambda passed to one is shown as part of the code around it. Field initializers aren't recorded.
- A coroutine started with `withContext` or `async` is shown as work of its own, below the call that started it.
- Where the compiled code doesn't tell the rounds of two nested loops apart, which a `break` or `continue` out of a `try` with `finally` can cause, the rounds aren't recorded, and the page names the loop.
- Recording slows threads down, so it can bring out a race that the test rarely shows on its own.
- When a test handles very much, later values are cut to a few words.
- The lambda of a `sortedBy` runs for both sides of a comparison, and is shown as two calls.
- `-redact` also covers accessors such as `getToken`, and all that a function with a matching name handles, its arguments and variables too. What such a function threw, or what it calls, is hidden wherever it goes, also in the temporary raw recording. The text of other exceptions stays readable, and so does one that another function caught, read and put into a text of its own.
- After a change to `tool/jvm/src`, run `tool/jvm/build.sh`: the agent in the binary is built from it.

## Python
    codetrace record -run test_adds
    codetrace record -run 'tests/test_cart.py::TestLimits::test_refuses'
    codetrace record -pkg tests/api -run 'test_adds[three]'

`-run` takes `test_name`, `TestClass`, `TestClass.test_name` or `module.TestClass.test_name`, or a pytest ID. A name without `[…]` runs all its parameters. `-pkg` is a directory, a file or a dotted package, to look in for the test.

- It needs Python 3.12 or later, the first with `sys.monitoring`. Tested with 3.12 to 3.15.
- The project's own environment is used, and nothing is installed or written: `UV_PROJECT_ENVIRONMENT` or `VIRTUAL_ENV`, then `.venv`, `venv` or `env` up to the root of the repository, PDM's or Poetry's, Conda's, or else `python3` from your PATH. Without a repository the search ends at the folder with the build file. `record` prints which Python it took. A file of the project can only name one that is in an environment, not another program. The test runs with pytest if that Python has it, and with unittest if not.
- Python itself reports the calls, and marks put into the code in memory tell which pieces of it start. A second run of the untouched code under the standard library's `trace` checks it: which lines ran, and how often for those where the line alone tells.
- Printing a value runs none of your code: no `__repr__`, property or `__getattr__`, and no lazy field of an ORM is loaded. An iterator isn't consumed. So a value shows its fields, not what `print` would show. A `list`, `dict`, text or number stands for itself. What only looks like one tells its type: `{tuple: [1, 2]}`, `{set: [1, 2]}`, `{PosixPath: "a"}`, `{Decimal: 1.10}`. In evidence `.tuple[0]` is the first element.
- `while x := next()`: the value of the last test, after which no round follows, is shown as `x at the end`.
- Recording starts with the test and its fixtures. What an import runs isn't recorded, nor is the body of a class outside of functions. Within a function it is a part of that, without the values of its variables. Comprehensions and generator expressions are shown as part of the code around them, also when another call runs them. Code that runs as `__main__`, such as through `runpy`, isn't recorded.
- A test can find out that it is recorded: `builtins` has four names that start with `__codetrace_`, which are also in the `co_names` and the bytecode of your functions, tool 4 of `sys.monitoring` is taken, also in the untouched run, and `codetrace_run` is in `sys.modules`. A test that sets a tracer of its own takes the place of the one that checks, so mismatches are reported.
- A test that ends its process, such as with `os._exit`, counts as failed. What it did until then is recorded, but nothing checks it, since the untouched run ends the same way.
- pytest runs in one process, without `pytest-xdist` and `pytest-cov`. What a process that the test starts does isn't recorded.
- Threads, pools, asyncio tasks and greenlets are shown below the call that started them. A Trio task is recorded, but not below what started it.
- Methods that `dataclass` and the like write, and code from `exec`, have no source to show, so they are left out.
- After 100 MB of recording, later values are cut to a few words.
- Close to Python's limit for recursion some events can't be recorded. The page says how many.
- `-redact` also hides what a function with a matching name returns, yields or raises, and what an `AssertionError` says, as pytest puts the compared values there. Of what such a function raised, or what it calls, only the type is shown, wherever it goes. The same value under another name stays.
- In a review, an environment that leads to your repository, as after `pip install -e`, is led to the copy. If code still comes from the repository, the run is refused.

## C#
    codetrace record -run CartTests.Pays
    codetrace record -pkg Shop.Tests@net8.0 -run CartTests

It needs the .NET SDK 8 or later. xUnit, NUnit and MSTest work, under VSTest and Microsoft.Testing.Platform. `-run` takes `TestClass`, `TestClass.Method` or a method, all cases of a theory at once. `-pkg` names the test project by its name or path, and what follows an `@` picks one of its targets, or else it is the newest one with a runtime here. Without `-pkg` the project is the one whose source has the test. If no solution or project is in the folder or above it, `-lang csharp` says what it is. `Configuration=Release codetrace record …` records the optimized build.

- The compiler of your own SDK builds the project a second time, from sources with calls to a small recorder in them. If a function doesn't compile with them, it gets fewer or none, and the page names it. Only fields are read, never a property with code, `ToString` or a sequence that nobody asked for yet. An assignment shows the value that was assigned. If a setter with code gets it, the page says `(assigned)`, and what is kept shows inside the setter. Fields that a deconstruction or `?.` assigns aren't shown.
- What dotnet needs for a build and isn't on your machine yet, it fetches from the project's package sources, as your own `dotnet test` would. A line on the terminal says so before the first build. Like every dotnet command it may write to `~/.dotnet` and `~/.nuget`.
- Both builds are in the user cache folder, with links to your project, which stays as it is. A second recording of the same project waits for the first. Builds of projects that nobody recorded for 30 days are removed, and so are all but the 20 latest. A build script that writes to a fixed path of its own is stopped with an error, or still writes there if MSBuild can't see it.
- Coverlet (MIT) counts in the untouched run how often each statement ran, and the recording is compared with that. It is fetched once from nuget.org, or from the mirror in `CODETRACE_NUGET`. Without it nothing is checked. Of a `switch` expression, `? :` and the like it counts only the whole.
- Generated code isn't recorded, such as that of a source generator, and neither are field initializers, nor code of a project in F# or Visual Basic, nor an assembly with interceptors.
- An iterator is one call, from its first `MoveNext` to its end. LINQ calls its lambdas when somebody asks for the values, and there they are shown.
- A filter (`catch … when`) runs before the `finally` of the calls that threw. What it calls is shown as work of its own, below the function with the `try` and after the call that threw. If the filter is a library's, it is shown under the call that threw.
- Of code over several lines, the page knows for each line whether it ran, except where the compiled code can't tell it, as inside a query or a pattern. There it says so.
- The program can notice some things: lambdas have other compiler-made names, the assembly has a few more compiler-made types, which a test that lists all types sees, `StackTrace` shows the recorder's lambdas before .NET 6 or C# 10, code runs slower, and an awaited struct is kept in an object.
- A test that ends its process, by `Environment.Exit`, `Environment.FailFast` or endless recursion, is a failed one. The recording has what ran until then, and isn't checked against Coverlet.
- NUnit makes the cases of all tests before it runs one. Of code that no chosen test called, only the first part is recorded, and the page says so.
- The first 1000 calls of a function, the limit on size, `-redact` and slower threads are as with Java and Kotlin. What a function with a matching name returns and throws is hidden. A program doesn't know the names in a tuple type, so if one matches, that item is hidden in all tuples with as many items and the same type there.
- After a change to `tool/csharp`, run `tool/csharp/build.sh`.

## Limits
- Works on tests, not on a running server yet.
- How sure a recording is depends on the coverage tool. Go's counts, another may only tell what ran, and without one nothing is checked. The page says which it was.
- A test records a function's first 1000 calls. Later ones and all they call are counted, not recorded: the numbers stay true, and `show`, the call tree and the page say at the line how many are missing. Leave out hot files with `-skip` to see more of the rest. A recording stops at 500 MB for each process and names the largest functions.
- When the test passes alone and fails while it is recorded, `record` and the page say so.
- What follows about goroutines and cgo is about Go.
- Only calls into your module are recorded. Generated files and files that use cgo are skipped.
- `go f(x)` from the same line is matched by order, `go func() {...}()` is exact.
- Large values are cut and marked with `…`. Of a library's struct only the name, identifying strings and what it carries of your module are recorded, such as the message in a `connect.Request`.
- The order between goroutines is the order events were logged.
- What a statement assigns is read right after it, with all that it points to. After `d := desk`, on the line before `if d.mu.TryLock()`, that is without the lock. So the value can be one that never was, and if another goroutine writes to a map in it at that moment, Go ends the program. The same goes for arguments and results. Of what the head of an `if`, `switch` or `for` assigns, a value that leads on through a pointer, map, slice or interface is only read where a block of the `if` or a round of the loop begins, which can be before the lock, too. Elsewhere it is left out, unless it is nil.
- A finding is proven for the test that was run, not for every input. How bad it is and what was expected without a source are the reviewer's judgement.
- The copy for a review has no `.git` and no ignored files, a build that needs them wants `-with` or fails. Only environment variables that programs and builds need are passed on.
- The copy isn't a sandbox. A test that names an absolute path, or keeps files in your home directory, reaches them.
- A test can still make the code look bad: with mocks, a strange setup or files outside of the copy. The review shows its source, and names what it can see in Go. Numbers written as words aren't checked.
- The checker proves the values in a fact or a story, not the wording. Reasons and possible problems are the agent's opinion.
- If a test behaves differently from run to run, the coverage comparison can report a mismatch.

Tests: `cd tool && go test ./...`. `testdata/flow` holds what a recording got wrong once, `testdata/toy` an adapter for a language that doesn't exist, `testdata/kit` what every adapter has to get right. The tests of `testdata/jvm-*` need JDK 21 with Maven and Gradle, those of `testdata/python-*` Python 3.12, with pytest in it or in the environment that `CODETRACE_PYTEST` names, those of `testdata/csharp` the .NET SDK 10, and those of the page need Node and `pnpm install` in `tool/viewer`. They are skipped without.

The viewer is a Svelte app in `tool/viewer`, built into the one file `dist/index.html`, which is checked in so that `go install` needs no Node. To work on it:

    cd tool/viewer && pnpm install
    TRACE=/path/to/trace.html pnpm dev
    pnpm check && pnpm build

The tests fail when `dist/index.html` is older than its source. `test/page.ts` prints what the page says of a trace, for the tests in `tool`.

## Works of others
The page contains Svelte, Bits UI, virtua, Tailwind CSS and smaller packages (MIT), Lucide (ISC) and IBM Plex (SIL Open Font License 1.1). [tool/viewer/dist/THIRD-PARTY-NOTICES.txt](tool/viewer/dist/THIRD-PARTY-NOTICES.txt) names all with their licences. `pnpm build` writes it from what is really in the page, and stops at a package without a licence.

`tool/jvm/agent.jar` contains ASM (BSD-3-Clause), see [tool/jvm/LICENSE-ASM.txt](tool/jvm/LICENSE-ASM.txt). JaCoCo (Eclipse Public License 2.0) isn't part of codetrace: the first recording of Java or Kotlin downloads it from Maven Central, to check against.
