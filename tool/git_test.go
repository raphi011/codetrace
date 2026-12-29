package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The trace names the commit, and says when that alone isn't what ran.
func TestCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(err)
	git := func(args ...string) string {
		t.Helper()
		b, err := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	put := func(name string) {
		must(os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700))
		must(os.WriteFile(filepath.Join(root, name), []byte(name), 0o600))
	}
	dir := filepath.Join(root, "module")
	put("module/a.go")
	if g := commit(dir); g != nil {
		t.Errorf("no repository, but %+v", g)
	}
	git("init", "-q", "-b", "topic")
	if g := commit(dir); g != nil {
		t.Errorf("no commit yet, but %+v", g)
	}
	git("add", ".")
	git("commit", "-q", "-m", "Say: hello", "-m", "And why.")
	want := Git{git("rev-parse", "HEAD"), "topic", "Say: hello", false}
	check := func(what string, but ...string) {
		t.Helper()
		if g := commit(dir, but...); g == nil || *g != want {
			t.Errorf("%s: %+v, not %+v", what, g, want)
		}
	}
	check("clean")
	index, err := os.Stat(filepath.Join(root, ".git", "index"))
	must(err)
	put("elsewhere/b.go")
	check("a change outside the traced directory")
	out := filepath.Join(dir, "my [1] trace.json")
	put("module/my [1] trace.json")
	check("only the trace itself", out)
	want.Dirty = true
	check("an untracked file")
	must(os.Remove(out))
	must(os.WriteFile(filepath.Join(dir, "a.go"), []byte("changed"), 0o600))
	check("a changed file", out)
	if now, err := os.Stat(filepath.Join(root, ".git", "index")); err != nil || !now.ModTime().Equal(index.ModTime()) {
		t.Error("the index was written")
	}
	git("checkout", "-q", "--detach")
	want.Branch = ""
	check("no branch")
	if s := want.String(); !strings.Contains(s, "(Say: hello) with uncommitted changes") {
		t.Error(s)
	}
	t.Setenv("PATH", "")
	if g := commit(dir); g != nil {
		t.Errorf("no git, but %+v", g)
	}
}

// The page shows the commit, and traces from before it was recorded still work.
func TestCommitShown(t *testing.T) {
	tr := played(t, kt("fun f() {\n}\n", []Fn{{Name: "f", Line: 1, Body: 1, End: 2}}, [][5]int{{0, 1, 10, 2, 1}}), nil, event{K: "e"}, event{K: "x"})
	if s := page(t, tr); strings.Contains(s, "commit") {
		t.Error("a commit from nowhere")
	}
	tr.Git = &Git{"0123456789abcdef", "topic", "Say hello", true}
	has(t, page(t, tr), "commit 0123456, with uncommitted changes - Commit 0123456789abcdef on topic: Say hello. The traced directory had uncommitted changes")
}

// Snippets grow to the ends of their file and never show a line twice. What is around the
// call is told apart, and all of it goes away again.
func TestAround(t *testing.T) {
	src := "package p\n\nfun a() {\n    one()\n    two()\n    three()\n    four()\n    five()\n}\n\nfun other() {\n    six()\n}\n"
	tr := played(t, kt(src, []Fn{{Name: "a", Line: 3, Body: 3, End: 9}}, [][5]int{{0, 3, 10, 9, 1}}), nil, event{K: "e"}, event{K: "x"})
	tr.Notes.Story = []Step{{Title: "A", Text: "a", Show: []Show{{Call: 0, From: 4, To: 4}, {Call: 0, From: 7, To: 7}}}}
	s := page(t, tr, "grow")
	told, rest, _ := strings.Cut(s, "== grown\n")
	grown, back, _ := strings.Cut(rest, "== back\n")
	if back != told {
		t.Errorf("before\n%safter\n%s", told, back)
	}
	has(t, told, "-- 0 ↑ 3 lines above ↓ 2 lines below", "-- 1 gap ↑ 2 lines above ↓ 6 lines below")
	has(t, grown, "0 1 around | package p", "0 2 around | ", "0 3 | fun a() {", "0 6 | three()", "-- 1  \n1 7 | four()", "1 9 | }", "1 10 around | ", "1 12 around | six()", "1 13 around | }")
	if n := strings.Count(grown, " | "); n != 13 {
		t.Errorf("%d lines of 13:\n%s", n, grown)
	}
	// Two calls of one function are two stories about the same lines.
	tr = played(t, kt(src, []Fn{{Name: "a", Line: 3, Body: 3, End: 9}}, [][5]int{{0, 3, 10, 9, 1}}), nil, event{K: "e"}, event{K: "x"}, event{K: "e"}, event{K: "x"})
	tr.Notes.Story = []Step{{Title: "A", Text: "a", Show: []Show{{Call: 0, From: 4, To: 5}, {Call: 1, From: 4, To: 5}}}}
	if n := strings.Count(page(t, tr, "grow"), " | "); n != 4+26+4 {
		t.Errorf("%d lines", n)
	}
}
