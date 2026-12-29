# A review with findings that were run

A **finding** is one bug or one improvement, **proven**: a recording shows what the code did, what was expected, and what it does with the fix. Each has a story of its own. The page shows what was measured apart from your words, so keep to what the runs show.

## Steps
1. **Start:** `codetrace review start -dir MODULE -title "Review of the shop" -t FILE`. Give the same `-t` to all other commands, the default is `review.json`.
2. **Suspect:** read the code or the change, and list what looks wrong. Done when every changed or named file is read. Each suspicion goes through 3 to 6.
3. **Write the proof:** a test that shows it, in a directory outside the repository, at the path it would have in the module: `/tmp/leak/add/orders/leak_test.go`. If you have a fix, put the changed files, whole, in another directory the same way: `/tmp/leak/fix/orders/orders.go`. An existing test that shows it needs no `-add`.
4. **Run it:** `codetrace review run stock-leak -run TestStockComesBack -pkg ./orders -add /tmp/leak/add -fix /tmp/leak/fix`
   Three runs, and three more with the fix (`-times`), each in a fresh copy of the repository. A run that fails to build or to record changes nothing: the recording from before stays. When a run fails for another reason than the finding, read [copy.md](copy.md).
5. **Look:** `codetrace outline -t 'review.json#stock-leak'`, and `codetrace show 1 -t 'review.json#stock-leak/after'` for the run with the fix. If the code did what it should, the suspicion was wrong: `codetrace review drop stock-leak`.
6. **Claim:** write the finding as below, then `codetrace review add stock-leak.json`. A rejection says what the runs show instead: change the claim to that, or drop it. Each attempt is counted and shown.
7. **Show:** `codetrace review` lists all findings, `codetrace review view` writes and opens the page. Done when every suspicion from 2 is proven, dropped, or told to the user as not proven, with the reason.

## Format

    {
      "id": "stock-leak", "kind": "bug", "severity": "high",
      "title": "A failed order keeps the stock it already took",
      "claim": "The order failed on the desks, but the lamps before it were gone: {actual} of {start} were left.",
      "evidence": [{"as": "start", "call": 1, "name": "s.Stock.units[\"lamp\"]", "value": "5"}],
      "actual": {"call": 1, "name": "after s.Stock.units[\"lamp\"]", "value": "3"},
      "expected": {"value": "5", "source": {"file": "stock/stock.go", "line": 20, "quote": "or fails without changing anything"}},
      "fixed": {"call": 1, "name": "after s.Stock.units[\"lamp\"]", "value": "5"},
      "same": [{"before": {"call": 1, "name": "return.0", "value": "nil"}, "after": {"call": 1, "name": "return.0", "value": "nil"}}],
      "impact": "Items that are on the shelf look sold until a restart.",
      "story": [{"title": "The lamps are taken first", "text": "...", "show": [{"call": 1, "from": 50, "to": 54, "mark": [51]}]},
                {"title": "With the fix, they come back", "text": "...", "show": [{"in": "after", "call": 1, "from": 50, "to": 55}]}]
    }

What was measured, as [evidence](evidence.md):
- `actual`: what went wrong, in a function of the repository. It must be something the code did: a result, a changed argument, a call, not what the test passed in. Name a field when the value is cut or redacted.
- `expected.value`: what it should have been. For `panicked`, `returned`, `ran` and `not_run` the opposite is meant, so leave it out. For `calls` and `rounds` give `expected.direction`, `fewer` or `more`, and `value` if you know it.
- `expected.source`: the line of the repository that says so: a comment, a doc, an existing test. Look for one, as without it the review says "only the reviewer's judgement". `returned`, `ran` and `not_run` need one.
- `fixed`: the same thing in the same call, in the run with the fix. Needed with `-fix`. IDs and lines can differ there, so look them up in `#ID/after`.
- `same`: results of that call that the fix left as they were: `return`, `threw` or `after NAME`. An improvement needs one, and a `-fix`.

Your words:
- `claim`: what happened in this run, at most 320 characters. `{actual}`, `{expected}` and `{fixed}` are filled in. One run shows one case, and counts, not time.
- `impact`: what it means beyond this run, at most 400 characters. Shown as opinion.
- `title`: at most 80 characters. `kind`: `bug` or `improvement`. `severity`: `high`, `medium` or `low`.
- `story`: as in [story.md](story.md), in 2 to 5 steps: what the test does, where it goes wrong, why, and what the fix changes. `"in": "after"` in `show` and evidence means the run with the fix. One step shows the call of `actual`, and with a fix one shows that run.
- `hide`: as in [notes.md](notes.md).

## The same call in every run
Whether a finding holds in each run, and what the fix changed, is compared call by call. A call is **the same** when it has the same function and the same arguments, in the same order among calls like it. What its receiver holds can differ, such as a number from a database, as long as both runs have as many such calls from the same callers: the reader is told.

So make the test give fixed arguments. When `add` says which field differed, take the first of these that works:
1. Set the value in the test: a fixed key, name or date.
2. A service that refuses old dates or keys: give it today's date without the time, or a time counted from the start of today. All runs of a day are then the same. `verify` on another day calls it with another date, so let that field differ as well.
3. Let a field or an argument differ by its name: `"ignore": ["requestID", "createdAt"]` in the finding. It only counts for finding the same call, and the page tells the reader. What `actual`, `fixed` and `same` measure can't be in it.

`-redact` isn't meant for this: values that nobody can see can't be compared, and the page says so.

## Later
- After the code changed, `codetrace review verify` runs all proofs again with the tests and fixes that the review keeps, `verify stock-leak` one. If a file of the fix has changed, make the fix again and go back to 4.
- A review file from someone else can be made up. The list says "NOT CHECKED HERE" for what this machine didn't run: tell the user so, and don't repeat it as measured. `verify` checks it by running the tests in the file, with all that the user may do. It lists what it would run, asks, and refuses where nobody can answer. Read the tests, tell the user what they do and which program or adapter runs them, and give `-yes` only after the user agreed.
- Write titles, claims and impact as one line of plain text: control characters are refused.
- "held in 2 of 3 runs": the lines below it name what wasn't found again, in which run, and why. When it is what was measured, that is a race, and may be the finding. When it is other evidence or a call of the story, as in "and what was measured in 3", make that call the same in every run, or use another one.
- "can't be found again", from `verify`: the code or the test now makes other calls than those the finding names. The review keeps the old runs. If the finding is still true, record it with `review run` and add it anew.
