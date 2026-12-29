# Writing notes for a trace

`codetrace annotate FILE` takes this JSON. Leave out any part you don't need.

    {
      "summary": {"text": "The order was priced at {total} cents.", "evidence": [
        {"as": "total", "call": 4, "line": 57, "name": "order.Total", "value": "8717"}]},
      "functions": [
        {"fn": "pricing.Quote", "text": "Adds up the lines, takes off the coupon and adds shipping."}],
      "notes": [
        {"call": 11, "line": 21, "kind": "fact", "text": "The coupon takes off {discount}.",
         "evidence": [{"call": 11, "line": 21, "name": "discount", "value": "903"}]}],
      "hide": ["api.fields.id", "money.*"]
    }

## Parts
- `summary`: what this request did, in at most three sentences. Checked like a fact.
- `functions`: what a function does in general, true for any input. No values from this run. Reused until its source changes.
- `notes`: what happened in one call (`call` is the ID from `outline`). With `line` the note sits under that line, without it at the top of the call.
- `hide`: functions whose calls, and all that they call, the page leaves out at first. Always give it. The list replaces the one before.

## What to hide
Hide what a reader of this request would skip: parsing and formatting of ids, dates and amounts, getters, conversions between types, nil and zero checks, collecting errors, encoding, small helpers called again and again. `pkg.*` hides a whole package and `pkg.Type.*` a type's methods.
Keep what decides, changes state, talks to a database or another service, or shows a step of the request. Ask of each function: would the story miss a step without it? A hidden call leaves a small link on its line, and one that failed or has a note is shown anyway, so hide freely. Go through `outline` once more afterwards: what is left should read as the steps of the request.

## Kinds of notes
- `fact`: what happened. Needs evidence.
- `why`: the likely reason behind the code. Shown as interpretation.
- `risk`: something that could go wrong. Shown as interpretation. Give evidence where you can.

## Evidence
Each entry has `call` and one of these checks:
- default: `name` had `value`. With `line`, a variable at that line. Without it, an argument.
  Use `return`, or `return.0` and `return.1`, for results, and `after NAME` for an argument once the call ended.
  Fields work: `it.Qty`, `order.Items[0].SKU`, `s.units["filter"]`. In a loop, add `"round": 2` to pin the round.
- `"check": "ran"` or `"not_run"` with `line`
- `"check": "rounds"` with `line` of the loop and `value`
- `"check": "calls"` with `fn` and `value`: how often `fn` ran inside `call`
- `"check": "panicked"`

## Rules the checker applies
- Write values as `{name}` or `{as}`. The tool fills them in from the evidence.
- Any other number in a fact must appear in the evidence or in that function's source.
- At most 320 characters a note.
- A new note replaces the one of the same kind at the same place.

A rejected note comes with the reason and the recorded value. The checker proves values, not wording, so read each sentence once more yourself.
