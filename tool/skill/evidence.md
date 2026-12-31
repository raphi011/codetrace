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
- A number is only accepted if each call of `fn` in the recording is known to be inside `call` or known not to be. One that began before `call` isn't inside, nor is one that leads back, by calls and starts that the code names, to something else. If one can't be placed, no number is accepted, 0 neither, and the rejection names it.
- These can't be placed, so expect a refusal for all that ran before them and could have given them the work: a function that is called through a variable, such as a job from a queue, what a library calls on a thread of its own or later (`WaitGroup.Go`, `t.Cleanup`, a timer, a server's handler, `launchIn`, `invokeOnCompletion`, `add_done_callback`, `call_later`, `OnCompleted`), and what a completed future calls inside the call that completes it. Say what they did with evidence on those calls themselves: `show` lists what `ran meanwhile`.
- 0 only says that `call` didn't call `fn`, and started nothing that did. It can still be the cause: a worker that gets an object from a queue and calls a method of it by name, such as `job.Run()`, or that gets plain data and calls `fn` for it, made that call itself, and so did one that calls a field of the same name as `fn`. So where a queue, a channel or a field got something, don't write "nothing is sent", but "Submit doesn't send it itself", and look at the worker's calls.
- Except in Go, codetrace reads the line of a call to see whether it names `fn`. If the line also calls something else that can be a function in a variable, no number is accepted. It can't see that a method named there belongs to another class with a method of the same name.
- A recording from before `starts` was in it, or of an adapter that doesn't give it, has numbers only for what needs no goroutine, thread or task. Record it again.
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
