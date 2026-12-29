# A story

A **lesson** on how the code works, in the order that makes it clear, which is often not the order it ran in. It goes into the notes file ([notes.md](notes.md)), and is taken when every step holds.

    "story": [
      {"title": "Take the stock before the money", "text": "The units leave the shelf before the gateway hears of the {total} cents.",
       "why": "Giving units back after a refused payment is easier than giving money back.",
       "evidence": [{"as": "total", "call": 4, "line": 57, "name": "order.Total", "value": "8717"}],
       "show": [{"call": 4, "from": 50, "to": 54, "mark": [51]}, {"call": 15, "from": 21, "to": 25}]}]

- 6 to 12 steps. Open with what is asked and what must not go wrong, and come back to that at the end.
- Each step answers one question and raises the next. Say what the code is for and what would break without it: the lines beside the text already show what it does.
- `text`: at most 700 characters, an empty line starts a paragraph. Values need evidence ([evidence.md](evidence.md)), explanation doesn't.
- `why`: a reason that the code or its comments suggest, at most 400 characters. Shown as interpretation.
- `show`: the lines the text talks about, at most 50 in a step. `mark` lifts out the few that matter, so mark lines with code, not a lone brace. Any recorded call works, also one outside the focus. Give a call twice to leave out lines between.
- Say so when a stand-in or a test helper plays a part.

Done when each step was written with its lines from `show ID` in view, and someone who reads only the titles gets the idea.
