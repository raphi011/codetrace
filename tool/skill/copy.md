# When a run in the copy fails

A proof runs in a copy of the repository, with all files that git tracks or would add, and submodules. What differs from a normal run:

| Missing in the copy | Do |
|---|---|
| ignored files, such as generated code | `-with gen/api.go` |
| a directory beside the repository, as in `replace lib => ../lib` | `-copy PARENT`, which copies that directory instead |
| a link's target outside of the copy | `-with` the link |
| environment variables, but for those that programs and builds need, and all of `GOFLAGS` but `-tags` | `-env SHOP_URL`. Its value isn't stored |
| `.git` | choose a test that doesn't call git on the project. In a repository that it makes, commits aren't signed |

Without git, or in a module that git ignores, only the module is copied, with everything in it. In a huge repository, `-copy` a smaller directory.

What the proof may contain:
- `-add`: new files, other than build files such as `go.mod` or `vendor/`.
- `-fix`: new and changed files, other than tests and `testdata`. It can't delete one. The test must pass with it.
- The test writes to a temporary directory. A run that changes files of the code is refused.
- The page tells the reader if an added Go file has an `init`, a `TestMain`, `go:linkname` or types with methods, or sets variables of the code. In other languages, tell it in the story.
- `-redact` hides recorded values. Literals in the source, the test and the fix stay readable.

`-skip`, `-focus` and `-lang` work as in [record.md](record.md).
