# What a branch changes

`codetrace changes` runs a few tests before and after a change, in copies, and compares what each changed function did.

1. **Ask first** if the code is somebody else's: tests are programs that can do all the user can. For such a head or base it tells what it would run, asks, and refuses where nobody can answer. Read the changes, tell the user what the tests do, and give `-yes` only after the user agreed.
2. **Run** it: `codetrace changes`, or with `-base main -head feature`. The first lines say what is compared: check that it's what the user means. For a language other than Go and Python, name a test with `-run OrderTest.places`, as in [record.md](record.md).
3. **Read** it: `codetrace changes show -lines`. Look at a call with `codetrace show ID -t 'changes.json#1/before'` and the same with `/after`, where 1 is the number of the test.
4. **Add words**, if the reader needs more than the differences: `codetrace changes annotate words.json`. A rejection says what was recorded instead.
5. **Show** it: `codetrace changes view`, with `-no-open` only to write the page.

## What to tell the user
- `->`: the same in all runs of each side, and different between them. Most likely the change did it, in this test. Chance can look like that too, and the first lines say how rarely. Before you build on a surprising one, find the line that explains it, or run again with `-times 10`.
- `WARNING`: something can make all of it wrong, such as a doubtful base. Tell the user first.
- `so`, below lines that ran or didn't: that has to follow from it, as the calls were only made in these lines. Nothing else in the list is known to have the same cause, also if it has the same values.
- `the type of`: the value is of another type now, even if its fields are the same.
- `the recording doesn't tell the whole type` and `only the text of errors is compared`: `int` can have become `int64` there, or an error another one with the same text. Look at the diff for that.
- `any test can differ for that`: a changed `go.mod` or the like. Name what wasn't recorded, or take more tests with `-n`.
- `varies between runs of the same code`: chance, such as a time or a random ID. It says nothing about the change.
- `inside it`: it calls a function that is new, or no longer one that is gone. That is how it's made, not what it does.
- `No difference was seen`: in these calls. Never call it "no difference" or "safe". Say which tests, and which changed lines they didn't run.
- `No test runs it`, and the changed lines that no test ran: nobody knows what they do. Often this is the most useful part. Offer to write a test.
- `can't be matched`, `not matched` and `unknown`: say so, don't guess.
- `NOT CHANGED, BUT DIFFERENT`: what the change does to code that it doesn't touch.

`-run '^TestName$' -pkg ./api` takes a test that shows more than the chosen ones. `-redact` hides values, and what is hidden isn't compared. What was redacted before stays so: never give `-redact ''` without asking the user. Where there is no single base, it refuses: show the user what it says of each commit, ask which one is meant, and give it with `-base`.

## Words
```json
{
  "summary": {"test": 1, "text": "Members now get {now} off instead of {was}.", "evidence": [
    {"call": 3, "name": "return", "value": "265", "as": "was"},
    {"in": "after", "call": 4, "name": "return", "value": "530", "as": "now"}]},
  "functions": [{"fn": "orders.Quote", "test": 1, "text": "…", "evidence": […]}]
}
```

- `test` is the number of the recorded test, from 1. [Evidence](evidence.md) is about its run before, or with `"in": "after"` the one after, whose call IDs differ.
- `fn` is a name from `changes show`. With several of that name give `file`, too.
- Each text needs evidence, and every number in it must be there. At most 800 characters for the summary and 500 for a function.
- Say what the change does to the behaviour. The diff is beside it, so don't retell it.
