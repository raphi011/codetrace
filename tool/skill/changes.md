# What a branch changes

`codetrace changes` runs a few tests before and after a change, in copies, and compares what each changed function did.

1. **Ask first** if the code is somebody else's: tests are programs that can do all the user can. For such a head it tells what it would run, asks, and refuses where nobody can answer. Read the changes, tell the user what the tests do, and give `-yes` only after the user agreed.
2. **Run** it: `codetrace changes`, or with `-base main -head feature`. The first lines say what is compared: check that it's what the user means. For a language other than Go and Python, name a test with `-run OrderTest.places`, as in [record.md](record.md).
3. **Read** it: `codetrace changes show -lines`. Look at a call with `codetrace show ID -t 'changes.json#1/before'` and the same with `/after`, where 1 is the number of the test.
4. **Add words**, if the reader needs more than the differences: `codetrace changes annotate words.json`. A rejection says what was recorded instead.
5. **Show** it: `codetrace changes view`, with `-no-open` only to write the page.

## What to tell the user
- `->`: the same in all runs of each side, and different between them. The change did it, in this test.
- `varies between runs of the same code`: chance, such as a time or a random ID. It says nothing about the change.
- `inside it`: it calls a function that is new, or no longer one that is gone. That is how it's made, not what it does.
- `No difference was seen`: in these calls. Never call it "no difference" or "safe". Say which tests, and which changed lines they didn't run.
- `No test runs it`, and the changed lines that no test ran: nobody knows what they do. Often this is the most useful part. Offer to write a test.
- `can't be matched`, `not matched` and `unknown`: say so, don't guess.
- `NOT CHANGED, BUT DIFFERENT`: what the change does to code that it doesn't touch.

`-run '^TestName$' -pkg ./api` takes a test that shows more than the chosen ones. `-times 5` tells chance from change more surely. `-redact` hides values, and what is hidden isn't compared. What was redacted before stays so: never give `-redact ''` without asking the user.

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
