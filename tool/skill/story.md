# A story

A **lesson** on how the code works, in the order that makes it clear, which is often not the order it ran in. It goes into the notes file ([notes.md](notes.md)), and is taken when every step holds.

    "story": [
      {"title": "Take the stock before the money",
       "text": "An order touches two things that can run out: the units on the shelf and the money on the card. Only one of them can be taken first, and if the second fails, the first has to be given back.\n\nThis service takes the units first. The gateway hears of the {total} cents only when every line of the order has its units.",
       "show": [{"call": 4, "from": 50, "to": 54, "mark": [51]},
                {"text": "Reserve doesn't look first and take later. It does both under one lock, so two orders can't both see the last unit.", "call": 15, "from": 21, "to": 25}],
       "why": "Giving units back after a refused payment is easier than giving money back.",
       "evidence": [{"as": "total", "call": 4, "line": 57, "name": "order.Total", "value": "8717"}]}]

The page is one column, read from top to bottom: the title, `text`, then each entry of `show` with its own `text` above its lines, and `why` at the end. The next step follows below.

- 6 to 12 steps. Open with what is asked and what must not go wrong, and come back to that at the end.
- Write for someone who knows the language but not this code. Introduce each type, service and term of the domain when it first comes up, in a sentence.
- Each step answers one question and raises the next. Say what the situation is, what the code decides here and on what grounds, what would break without it, and what that means for what comes next. Don't retell the lines: they stand right below.
- `text`: two or three short paragraphs as a rule, at most 1200 characters, an empty line starts a paragraph. Values need evidence ([evidence.md](evidence.md)), explanation doesn't.
- `text` in `show`: one to three sentences that lead from the lines above to these, at most 800 characters. Give one to each entry after the first, unless it only goes on with the same call. It uses the evidence of its step.
- Choose the place by what the words are about: the whole question in `text`, how one block leads to the next in the `text` of `show`. Never say it twice.
- Longer has to mean more to learn: another case, the reason for the order, what the caller relies on. Cut what repeats the title or the code.
- `why`: a reason that the code or its comments suggest, at most 600 characters. Shown as interpretation.
- `show`: the lines the text talks about, at most 50 in a step. `mark` lifts out the few that matter, so mark lines with code, not a lone brace. Any recorded call works, also one outside the focus. Give a call twice to leave out lines between, or to say something between them.
- All of it is plain text: no Markdown, so no backticks around names.
- Say so when a stand-in or a test helper plays a part.

Done when each step was written with its lines from `show ID` in view, someone who reads only the titles gets the idea, and someone who reads it all needs no other file open.
