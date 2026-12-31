# Evidence

One recorded fact that a sentence rests on. Notes, stories and findings all use it.

    {"as": "total", "call": 4, "line": 57, "name": "order.Total", "value": "8717"}

`call` is the ID from `outline`. Copy names and values as `show` prints them, in every language. An empty text is `"\"\""`.

| To say that | give |
|---|---|
| a variable had a value at a line | `line`, `name`, `value` |
| an argument had a value | `name`, `value` |
| a call gave a result | `"name": "return"`, or `return.0`, `return.1`, and `value` |
| an argument was changed by the call | `"name": "after s.units[\"filter\"]"`, `value` |
| a line ran, or didn't | `"check": "ran"` or `"not_run"`, `line` |
| a loop had so many rounds | `"check": "rounds"`, `line` of the loop, `value` |
| a function was called so often inside `call`, or never | `"check": "calls"`, `fn`, `value` |
| a call ended normally | `"check": "returned"` |
| a panic or an exception left it | `"check": "panicked"`. The name `threw` has its value, where it was recorded |

- Fields work in any name: `it.Qty`, `order.Items[0].SKU`.
- In a loop, `"round": 2` picks the round of the innermost loop around `line`, for a value and for `ran` and `not_run`. `"ran"` needs a line with code of its own, not a `}`.
- `calls` counts the calls of `fn` that `call` made, those that these made and so on, and those in each goroutine, thread or task that any of them started, also after `call` returned, up to the end of the recording. Calls that were only counted are in it, also those that the page hides. A rejection lists them with their goroutine. If you mean only some, say in the sentence which: "Submit itself never calls Send, the goroutine that it starts does".
- Some work has no known start: what a library runs on a thread of its own (`WaitGroup.Go`, a timer), a callback of an event loop, or an inner function that was handed to a worker. If `fn` ran in some that can belong to `call`, no number is accepted, 0 neither, and the rejection names those calls. Give evidence on them: `show` lists what `ran meanwhile`.
- `calls` doesn't count what a worker that ran before did for `call`, such as with a job from a queue. So don't write "nothing was sent" where a queue got a job, but "Submit doesn't send it", and look at the worker's calls.
- A call that was still running when the time limit stopped the test has no number of `calls` or `rounds`.
- Give no other keys than those in the table: codetrace refuses what a check wouldn't look at.
- `show` cuts long values: `-full` has the field you need, and naming that field is shorter for the reader than the whole value.
- A type that wraps a number or a text shows it in a field: read it with that name, such as `amount.i`.
- A variable that a library fills through a pointer, such as by `json.Decode(&req)`, has no value at that line. Take the argument of the next call that gets it.
- An inner function (a closure, a lambda) is a call of its own: its lines and variables are evidence under its ID, which `outline` lists below the call that ran it.
- Write a value into the text as `{as}`, or `{name}` when there is no `as`: codetrace fills it in. Any other number has to be in the evidence or in the function's source.
- A number can mean another call in the next recording. Only evidence of that call notices it, so give each call an argument or a result that no other has.
- Don't cite what is another value in each run: a time, a duration, a random ID, a port, a temporary path, or how often something was polled. It holds for this recording only, and the story is rejected on the next one. Cite what stays the same, such as a status, an amount or a name that the test gives.

codetrace checks the values, and the words are yours: read each sentence again and ask whether its evidence shows it.
