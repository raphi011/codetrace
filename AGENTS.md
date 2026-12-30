# Working on codetrace

The worst fault is a recording that is wrong but looks right. When the tool can't know something, it says "unknown", which is always better than a guess.

## Tests
Run these in `tool`:

1. While you work, only the test at hand: `go test -run 'TestName$' .`
2. Before you hand over a change, the quick run: `go test -short ./...`. It skips all that runs Gradle, Maven, .NET or Python, and `-v` names what was skipped.
3. Once before a merge, or after a change to how a language is recorded, the full run: `go test ./...`

- The full run needs JDK 21 or later, `gradle`, `mvn` and the .NET SDK 10 in the PATH, and Python 3.12 or later with pytest, or `CODETRACE_PYTEST` with the path of an environment that has it. Tests whose tool is missing are skipped and the run still passes, so check with `-v` that they ran.
- Slow tests begin with `apart(t)`, `apartJVM(t, tool)` for Gradle and Maven, or `apartDotnet(t)`, and run beside the others in processes of their own. Do the same in a new test that takes over a second. `-parallel 1` runs all in one process, for a debugger.
- In scripts and tests, give `codetrace view` and `codetrace review view` the option `-no-open`. They open the user's browser otherwise.

## Built files that are checked in
Commit them with their source:

- `tool/viewer/dist` comes from `tool/viewer/src`: `pnpm build` in `tool/viewer`. `TestDist` fails when it is older.
- `tool/jvm/agent.jar` comes from `tool/jvm/src`: `tool/jvm/build.sh`. `TestAgent` fails when it is older.
- `tool/csharp/*.dll` come from `tool/csharp/rt` and `tool/csharp/weave`: `tool/csharp/build.sh`. `TestCSharpAssemblies` fails when they are older.

## Languages
Read `tool/ADAPTERS.md` before you change anything about a language: it is the contract between the core and the adapters. `codetrace adapter test` checks an adapter against it, its speed too.

## The repository is public
Use made-up names, paths and values in code, tests, examples and commits. Recordings of other projects stay out: they hold source and real values.

## Worktrees
Put them in `.worktrees/`, which git ignores: `git worktree add .worktrees/NAME -b NAME`. Remove one once its branch is in `main`.
