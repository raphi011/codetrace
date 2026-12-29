# codetrace

Records what one Go test really did, lets an agent explain it with checked notes, and shows it as one readable page. Your repository is never modified, and the page loads nothing from the network.

    cd tool && go install . && cd ..
    codetrace record -dir shop -pkg ./api -run TestCreateOrder -title "POST /orders"
    codetrace annotate notes.json
    codetrace view

In your own module, leave out `-dir`. Add `trace.json` and `trace.html` to `.gitignore`: they hold your source and real values.

| Command | What it does |
|---|---|
| `record -run TestName` | runs the test twice, once for Go's coverage counts and once recorded, and compares them |
| `view` | writes and opens the page |
| `outline`, `show ID` | the trace as text, for an agent or the terminal |
| `annotate FILE` | checks notes against the recording and adds the valid ones |
| `notes` | lists the notes, `annotate -drop ID` removes one |
| `guide` | the note format |

`codetrace outline` lists only the focus of a trace that has one; `outline -all` lists every call.

If the notes have a story, the page opens on it: a guided tour in short steps, with the lines each one talks about beside it. Go on with the arrow keys, open any of the code in **Read**, and come back with **Back to story**. `codetrace guide` tells an agent how to write one.

Arguments and results are in the **Values** panel beside the code, which follows the call you are reading.

The agent's notes also say which functions are noise, such as id parsing, and the page hides their calls. Hover a call and press **Hide**, or press `h`, to hide more; **Options** lists every function. A hidden call leaves a small link on its line. Your choices stay in the browser.

Press `Ctrl K` or `/` to find a call, a value or an action, and `n` to go on to the next match. `j` and `k` step through the calls, `b` goes back to where you jumped from. The timeline shows the calls in the order of events: scroll to zoom, drag to move.

Notes on functions are kept in your user cache folder and reused until the function's source changes. Set `CODETRACE_CACHE` to use another file.

In a large module, `record -skip REGEXP` leaves out files such as test helpers, and `record -focus api.server.Create` opens the page on that call. Work that older goroutines did while it ran is shown inside it, marked as background: it was placed by time, so it isn't proven to belong to the call.

`record -redact 'iban|token'` hides matching field and variable names. Values inside other strings are not caught, so use test data.

## Limits
- Works on tests, not on a running server yet.
- Only calls into your module are recorded. Generated files and files that use cgo are skipped.
- `go f(x)` from the same line is matched by order, `go func() {...}()` is exact.
- Large values are cut and marked with `…`. Of a library's struct only the name, identifying strings and what it carries of your module are recorded, such as the message in a `connect.Request`.
- The order between goroutines is the order events were logged.
- The checker proves the values in a fact or a story, not the wording. Reasons and possible problems are the agent's opinion.
- If a test behaves differently from run to run, the coverage comparison can report a mismatch.

Tests: `cd tool && go test ./...`. `testdata/flow` holds what a recording got wrong once.

The viewer is a Svelte app in `tool/viewer`, built into the one file `dist/index.html`, which is checked in so that `go install` needs no Node. To work on it:

    cd tool/viewer && pnpm install
    TRACE=/path/to/trace.json pnpm dev
    pnpm check && pnpm build

Includes Svelte, Bits UI and virtua (MIT), Lucide (ISC) and IBM Plex (SIL Open Font License 1.1).
