# A path

About 5 to 8 stories in an order that introduces a codebase to someone new. The path is a file with names of tests and your words. It can be in the repository: whoever has the code records the tests again, and codetrace checks each story against the new recording.

1. **Index**: `codetrace index` ([record.md](record.md)). Done when `codetrace index status` has nothing to run, or you can say why not.
2. **Propose**: `codetrace path propose -o docs/path.json`. It picks a main flow, then what adds the most that is new, then failures, and says how. It knows what each test runs, not what it means, and a failure only by the name of its test: one called `test_gives_back` can end up as the main flow. So read the README and the tests that it names, and change the list: take out what a newcomer needn't know, such as helpers that only happen to run much, and put in what the project is about. `codetrace find FUNCTION` has the tests of a function that is missing.
3. **Record**: `codetrace path record docs/path.json`. It prints where each recording is. Tests with secrets need `redact` in their stop.
4. **Write the stories**, one after the other in the order of the path, each as in [SKILL.md](SKILL.md) from step 3 on, with `-t` and the recording. Write each to the file that its stop names in `notes`, not with `annotate`, then run `path record` again: it takes the story when all of it holds, and says what doesn't.
5. **Fill in the words** of the path, last, when you know what each story tells.
6. **Check**: `codetrace path check docs/path.json`. Done when it exits with 0, and you have told the user which packages the path leaves out, and whether that is on purpose.
7. **Show** it: `codetrace path view docs/path.json`, or `codetrace serve`, which lists it at its project. `-no-open` only writes the pages.

## The file

    {
      "path": 1,
      "title": "How the shop works",
      "about": "Five orders, from one that goes well to one that has to be undone.",
      "dir": "..",
      "stops": [
        {"run": "^TestCreateOrder$", "pkg": "./api", "notes": "path-stories/TestCreateOrder.json",
         "title": "One order from end to end",
         "teaches": "Which package does what in an order, and why in that sequence.",
         "before": "Go, and that a coupon takes something off the price.",
         "why": "It goes through every package but the reports, and nothing goes wrong in it."}
      ]
    }

- `"path": 1` comes first. `dir` is the module, from the folder of the file, and `notes` a file below that folder.
- `run`, `pkg`, `skip` and `redact` are those of `record`. A `run` names one test alone, so in Go it has `^` and `$`.
- `title`: at most 60 characters. The situation, not the name of the test.
- `teaches`: what the reader knows afterwards that they didn't before, at most 300 characters, as `before` and `why`.
- `before`: what the story takes for granted. If an earlier stop taught it, name that stop. If none did, tell it in the story.
- `why`: why this one, and why at this place.
- `about`: at most 600 characters.
- All of these are your words, and the page says so. Don't write what a recording has to prove, such as an amount: that belongs in the story.

## The stories of a path
- The first one introduces the packages and terms that all others use. Give it the most steps.
- A later one starts where the reader is: it doesn't explain again what an earlier stop did, and 3 to 6 steps can be enough. Show what is new and leave out the way to it.
- For a failure, tell what was already done when it happened, and what is undone.
- End with what the next stop takes up.

## When the code changes
`path check` says which stops are out of date and why. `path record` records those again and puts the stories to the test. What is rejected describes what the code did before: read the new recording and tell what it does now. A story that still holds can be out of date in its words, as only values and lines are checked. So read it again beside the function that changed.

## When the numbers change
In a test with goroutines, threads or tasks a call has another number in each recording, and a story names calls by number. So a recording whose story holds stays while its code hasn't changed: `path record -all` and `index record` take a new one only if the whole story holds on that, too, and for the same calls: with the same callers, arguments, results and lines. Else they say what differs, and `path check` and the page say it from then on, until a new recording is taken. If the test failed, or the evidence doesn't hold and no calls ran at the same time, the stop isn't ready any more: something that the test depends on is different, so find out what. One with values that `redact` or `skip` now hides never stays.

When the code changed, or you want the new recording all the same (`path record -new STOP path.json`), the old one is set aside and the story can be rejected. Then:

1. `codetrace path refit docs/path.json STOP` compares both recordings and writes a draft beside the notes, `NAME.draft.json`. For each call it says which one it proposes and why, and what differs. It begins with those marked DECIDE: they can be another call, as the caller, the place, the lines that ran, or more than a time or a random ID in the arguments or the result differs, something is redacted, or another call got the same. Read these first. Then come those where all that tells is the length of bytes that the recording doesn't hold. Where only times or random IDs differ, and no other call got the same, it says no more than that. OPEN is one that it couldn't find, with those that it can be: its number is -1 in the draft, which no recording takes.
2. Read each step beside the new recording, with `show`. A proposal is a guess by likeness: two calls can look alike and mean something else, and a text can be wrong about a call that is right.
3. Put the corrected draft in place of the notes, delete it, and run `path record`, which checks it as any story. Don't commit the draft.

After a new `redact` or `skip` there is nothing to compare with, as the old recording showed what is hidden now. Read the new one.

**A number can mean another call in the next recording.** Only evidence of that call notices it, so give each call an argument or a result that no other has.

**Don't cite what is another value in each run**, such as a time or a random ID: see [evidence.md](evidence.md).

LOOK means that the story holds on the new recording by its numbers, but that these can be other calls than the author meant. `path check` says it until that's settled. Read each step of the story beside the recording. If a step is about another call, correct the notes, for which `path refit` proposes the numbers, and run `path record`. Only if all of it is right as it is: `codetrace path record -looked STOP docs/path.json`. Never do that unread.

On another machine a story is checked by its numbers as they are in the file. If a concurrent test is rejected there, that can be all that is wrong. It needs a refit there, with the recording that the story was written for: `-from FILE`.

A notes file has the values that its evidence names. Look at them before you commit it.
