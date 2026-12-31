---
name: codetrace
description: Records what one test really did (every call, value, branch and error) and turns it into a page that explains the code, or into a code review whose findings were run and proven. Use when asked how code behaves or works end to end, to trace or explain a test or a request, to write a code story, to make an onboarding path through a codebase, or to review code with proof. Go, Java, Kotlin, Python and C#, others through adapters.
---

# codetrace

A **recording** is what one test really did. Everything you tell the reader rests on it: you name a value, codetrace checks it against the recording, and rejects what wasn't recorded. The repository stays as it is.

Four jobs start here. To **explain** code, go on below. To **introduce** someone to a whole codebase, follow [path.md](path.md): some stories in an order that teaches it. To **review** code, follow [review.md](review.md): each finding is a claim with a run that proves it. To tell what a **branch** or an uncommitted change does differently, follow [changes.md](changes.md).

If `codetrace` isn't in PATH, this file is in the codetrace repository at `tool/skill/SKILL.md` (follow the link if it is one): run `go install .` in `tool`. If you can't find the repository, ask the user where it is.

## Explain code
To get to know a **whole project** first, `codetrace index` measures its tests and `codetrace atlas -text` prints a map of it, and `codetrace behaviour FUNCTION` what one function was given and what came of it ([record.md](record.md)).

1. **Pick** one passing test that goes through all the user asks about. In Go and Python `codetrace index` finds out which tests reach what, and `codetrace find Service.Create` lists those of a function, best first ([record.md](record.md)). With no such test, say so and offer to write one. If the repository has its own way to run tests, such as a make target or a script that starts a database, put codetrace where it calls the test command ([record.md](record.md)).
2. **Record** it: `codetrace record -run TestName -pkg ./api -title "POST /orders"`. For another language, a large module, secrets or mismatches, read [record.md](record.md). Done when it prints the number of calls and `0 mismatches`, or you can say what each mismatch or missing check means for the reader.
3. **Hide** the noise first, or you read hundreds of calls that no reader will see: `codetrace outline` lists the calls with their IDs. Write `hide` from it ([notes.md](notes.md)), `codetrace annotate` it, and look at the outline again. Done when what isn't `[hidden]` reads as the steps of the request.
4. **Read** the rest: `codetrace show ID`. Long values are cut, `-full` shows them whole. To follow one object, such as an order from new to paid: `codetrace history` lists those that changed, and `codetrace history ID` says what happened to one. `changed` means that nobody knows which code did it: never name a line or a call for it. `set` names the line and the value that it set, while `last seen as` is only what was seen before: don't write that the line replaced that value. Fields after `Changes can be missing` may have changed without a word. Done when you have read every call still marked `[explain]`, and every one you will write about. `codetrace origin ID NAME` leads a value back to its inputs. It is experimental: worked out from the recording and the source, it can still be wrong, so check each line it names with `codetrace show`. Write "comes from" only for what it shows as a step: "unknown" and "same value, not proven" are no evidence.
5. **Write** `notes.json`: notes for a reader who will look around in the code ([notes.md](notes.md)), and a story if they should learn how it works ([story.md](story.md)).
6. **Check** it: `codetrace annotate notes.json`. A rejection says what was recorded instead: correct the sentence, not only the number. Done when nothing is rejected or warned about, and `codetrace outline` has no `[explain]` left.
7. **Show** it: `codetrace view` writes the page and opens it, `-no-open` only writes it. Tell the user where it is, and what the recording can't vouch for. For more than one page, the user can run `codetrace serve` in the project: it has the map, the paths, the changes, the reviews and all recordings in one place, and keeps running.

## Files
`trace.json`, `review.json`, `changes.json` and their pages hold source and recorded values, so they stay with the user: write them outside the repository (`-o` for record, `-t` for all other commands), or where git ignores them.

`codetrace guide` prints this file, `codetrace guide notes` another one. `-h` after a command lists its options.
