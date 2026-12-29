# Notes

`codetrace annotate FILE` takes this JSON, or any part of it. Read [evidence.md](evidence.md) for `evidence` and `{names}`.

    {
      "summary": {"text": "The order was priced at {total} cents.", "evidence": [
        {"as": "total", "call": 4, "line": 57, "name": "order.Total", "value": "8717"}]},
      "functions": [
        {"fn": "pricing.Quote", "text": "Adds up the lines, takes off the coupon and adds shipping."}],
      "notes": [
        {"call": 10, "line": 21, "kind": "fact", "text": "The coupon takes off {discount}.",
         "evidence": [{"call": 10, "line": 21, "name": "discount", "value": "903"}]}],
      "hide": ["orders.toLines", "stock.*"]
    }

- `summary`: what this request did, in at most three sentences.
- `functions`: what a function does for any input, so without values from this run. Kept for other traces until its source changes. One for each call marked `[explain]`.
- `notes`: what the code alone doesn't tell about one call, at most 320 characters each. It sits under `line`, or at the top of the call without one.
  - `fact`: what happened. Needs evidence.
  - `why`: the likely reason behind the code. Shown as interpretation.
  - `risk`: what could go wrong. Shown as interpretation, stronger with evidence.
- `hide`: the calls that a reader of this request would skip, with all that they call.
- `story`: a guided tour, see [story.md](story.md). The page opens on it.

## What to hide
Ask of each function: would the story miss a step without it? Keep what decides, changes state, talks to a database or another service, or is a step of the request. Hide the rest: parsing and formatting, getters, conversions, nil and zero checks, collecting errors, encoding, small helpers called again and again. `pkg.*` hides a package, `pkg.Type.*` the methods of a type.
Hide freely: a hidden call leaves a link on its line, and one that failed or has a note is shown anyway.

## Changing them
A note replaces the one of the same kind at the same place, `hide` and `story` replace the whole list. `codetrace notes` lists all with IDs, `codetrace annotate -drop ID` removes one, `-clear` all.
