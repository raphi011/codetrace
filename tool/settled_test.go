package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Evidence that a line ran is about the round it names, and what a check wouldn't look at is refused.
func TestEvidenceKeys(t *testing.T) {
	p := kt("fun f(n) {\n  for (i in n) {\n    if (i) {\n      a = 1\n    }\n    b = 2\n  }\n}",
		[]Fn{{Name: "f", Line: 1, Body: 1, End: 8, Params: []string{"n"}}}, [][5]int{{0, 1, 11, 8, 1}, {0, 2, 17, 7, 3}, {0, 3, 13, 5, 5}, {0, 5, 6, 7, 3}})
	p.Loops = []Loop{{Fn: 0, Seg: 1, Line: 2, Body: 2, End: 7}}
	tr := played(t, p, nil, event{K: "e", In: []string{"1"}}, event{K: "b", ID: 1}, event{K: "b", ID: 2}, event{K: "b", ID: 3}, event{K: "b", ID: 1}, event{K: "b", ID: 3}, event{K: "x"})
	for _, x := range []struct {
		e    Ev
		want string // of the refusal
	}{
		{Ev{Check: "ran", Line: 4}, ""},
		{Ev{Check: "ran", Line: 4, Round: 1}, ""},
		{Ev{Check: "ran", Line: 4, Round: 2}, "round 2: ran = no"},
		{Ev{Check: "not_run", Line: 4, Round: 2}, ""},
		{Ev{Check: "not_run", Line: 4, Round: 1}, "round 1: ran = yes"},
		{Ev{Check: "ran", Line: 4, Round: 3}, "had 2 rounds"},
		{Ev{Check: "ran", Line: 2, Round: 1}, "isn't in the body of a loop"},
		{Ev{Check: "ran", Line: 5}, "no code of its own"},
		{Ev{Check: "rounds", Line: 2, Value: "2"}, ""},
		{Ev{Check: "rounds", Line: 2, Value: "2", Round: 1}, "round says nothing"},
		{Ev{Check: "ran", Line: 4, Value: "1"}, "value says nothing"},
		{Ev{Check: "ran"}, "needs line"},
		{Ev{Check: "calls", Fn: "f", Line: 4, Value: "0"}, "line says nothing"},
		{Ev{Check: "returned", Name: "n"}, "name says nothing"},
		{Ev{Name: "return", Value: "1", Round: 1}, "round says nothing"},
		{Ev{Name: "n", Value: "1"}, ""},
		{Ev{Name: "n", Value: "1", Fn: "f"}, "fn says nothing"},
		{Ev{Name: "n", Value: "1", Round: 1}, "give that, too"},
	} {
		err := tr.prove(&x.e)
		if got := fmt.Sprint(err); (err == nil) != (x.want == "") || !strings.Contains(got, x.want) {
			t.Errorf("%+v: %s, not %q", x.e, got, x.want)
		}
	}
}

func statuses(tr *Trace, ls ...int) string {
	var s []string
	for _, l := range ls {
		s = append(s, tr.status(0, l, 0, 1<<30))
	}
	return strings.Join(s, " ")
}

func fn(end int) []Fn { return []Fn{{Name: "f", Line: 1, Body: 1, End: end, Params: []string{"n"}}} }

var enter = event{K: "e", In: []string{"1"}}

// What was thrown in the middle of an expression over several lines has two places: where it is reported, and how far it got.
func TestThrownAndReached(t *testing.T) {
	p := kt("fun f(n) {\n  g(one(),\n    two(),\n    bad())\n  z()\n}", fn(6), [][5]int{{0, 1, 11, 6, 1}})
	tr := played(t, p, nil, enter, event{K: "p", CS: []string{"k.kt:2"}, Last: 4, Out: []string{"error(\"x\")"}})
	if got := statuses(tr, 2, 3, 4, 5); got != "yes yes yes no" || tr.Nodes[0].Panic != 2 {
		t.Errorf("%s, thrown at line %d", got, tr.Nodes[0].Panic)
	}
}

// An adapter that can't tell what ran after a line says so, until the next segment starts.
func TestUntold(t *testing.T) {
	p := kt("fun f(n) {\n  a()\n  b()\n  if (n) {\n    c()\n  }\n}", fn(7), [][5]int{{0, 1, 11, 7, 1}, {0, 4, 11, 6, 3}})
	tr := played(t, p, nil, enter, event{K: "j", ID: 2, To: untold}, event{K: "b", ID: 1}, event{K: "x"})
	if got := statuses(tr, 2, 3, 5); got != "yes unknown yes" {
		t.Error(got)
	}
	if err := tr.checkNote(&Note{Call: 0, Line: 3, Kind: "why", Text: "b"}, false); err == nil || !strings.Contains(err.Error(), "may have run or not") {
		t.Error(err)
	}
	has(t, page(t, tr), "may have run")
}

// The first line of a block that a call was in when its process ended was reached, though the block starts on the line before.
func TestEntered(t *testing.T) {
	p := kt("fun f(n) {\n  if (n) {\n    c()\n    d()\n  }\n}", fn(6), [][5]int{{0, 1, 11, 6, 1}, {0, 2, 11, 5, 3}})
	if got := statuses(played(t, p, nil, enter, event{K: "b", ID: 1}), 3, 4); got != "yes unknown" {
		t.Error(got)
	}
}

// With a column, only the parts of an expression around it were left, not one that begins later on that line.
func TestLeftAtColumn(t *testing.T) {
	p := kt("fun f(n) {\n  while (n) x(a(\n    b\n  ), c(\n    d\n  ))\n}", fn(7), [][5]int{{0, 1, 11, 7, 1}, {0, 2, 13, 4, 4}, {0, 4, 6, 6, 4}})
	tr := played(t, p, nil, enter, event{K: "b", ID: 1}, event{K: "b", ID: 2}, event{K: "b", ID: 1}, event{K: "p", CS: []string{"k.kt:4"}, Col: 3})
	if got := statuses(tr, 3, 5); got != "yes yes" {
		t.Error(got)
	}
}

// How often a function was called tells how often it began, not how far those calls got.
func TestCountedLeft(t *testing.T) {
	for hits, want := range map[int]string{1: "", 5: "", 8: "", 9: "trace 1, coverage 9", 0: "trace 1, coverage 0"} {
		p := &Program{Lang: goLanguage.Lang, Files: map[string]string{"a.go": "func f() {\n\tg()\n}\nfunc g() {\n\tx()\n\ty()\n}\n"},
			Fns:  []Fn{{Name: "f", File: "a.go", Line: 1, Body: 1, End: 3}, {Name: "g", File: "a.go", Line: 4, Body: 4, End: 7, Seg: 1}},
			Segs: []Seg{{A: [2]int{1, 11}, B: [2]int{3, 1}}, {Fn: 1, A: [2]int{4, 11}, B: [2]int{7, 1}}}}
		tr, err := replay(t.TempDir(), p, &Coverage{Tool: "t", Blocks: []Block{{File: "a.go", Line: 6, Cols: []int{2}, Hits: hits, Counts: true}}}, `{"q":1,"g":1,"k":"e","id":0}
{"q":2,"g":1,"k":"e","id":1,"cs":["a.go:2"]}
{"q":3,"g":1,"k":"x","id":1}
{"q":4,"g":1,"k":"o","id":1,"of":1,"cs":["a.go:2"],"count":7}
{"q":5,"g":1,"k":"h","id":1}
{"q":6,"g":1,"k":"x","id":0}
`)
		must(err)
		if got := strings.Join(tr.Check.Mismatches, "; "); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%d: %q", hits, got)
		}
		// The calls of g that are only counted ran, too.
		tr.Check.Mismatches, tr.Check.Causes = nil, nil
		for i := range tr.Nodes {
			if tr.Nodes[i].Fn == 1 {
				tr.Nodes[i].Segs = nil
			}
		}
		tr.compare(&Coverage{Tool: "t", Blocks: []Block{{File: "a.go", Line: 6, Cols: []int{2}, Hits: 50, Counts: true}}})
		if s := fmt.Sprint(tr.Check.Causes); !strings.Contains(s, "more often in one of the two runs") {
			t.Error(s)
		}
	}
}

// A caller that goes on after a call threw left a line, and a line that was left is one that it got to.
func TestContradicts(t *testing.T) {
	two := func() *Program {
		return kt("fun f(n) {\n  g()\n  h()\n}\nfun g() {\n  throw x\n}", append(fn(4), Fn{Name: "g", Line: 5, Body: 5, End: 7, Seg: 1}), [][5]int{{0, 1, 11, 4, 1}, {1, 5, 10, 7, 1}})
	}
	block := kt("fun f(n) {\n  if (n) {\n    g()\n  }\n}", fn(5), [][5]int{{0, 1, 11, 2, 11}, {0, 2, 11, 4, 3}})
	thrown := []event{enter, {K: "e", ID: 1, CS: []string{"k.kt:2"}}, {K: "p", ID: 1, CS: []string{"k.kt:6"}}}
	for _, x := range []struct {
		p    *Program
		es   []event
		want string
	}{
		{two(), append(thrown[:3:3], event{K: "x"}), "g threw at line 2, and no event says that it left that line, or that code which isn't recorded is in between"},
		{two(), append(thrown[:3:3], event{K: "j", ID: 2, To: 3}, event{K: "x"}), ""},
		{two(), append(thrown[:3:3], event{K: "p", CS: []string{"k.kt:2"}}), ""},
		{two(), []event{enter, {K: "e", ID: 1, CS: []string{"skipped.kt:7", "k.kt:2"}}, thrown[2], {K: "x"}}, ""},
		{two(), []event{enter, {K: "e", ID: 1, CS: []string{"k.kt:2"}, Via: "lib"}, thrown[2], {K: "x"}}, ""},
		{block, []event{enter, {K: "p", CS: []string{"k.kt:3"}}}, "left line 3 early, which it never got to"},
	} {
		if got := strings.Join(played(t, x.p, nil, x.es...).odd, "; "); !strings.Contains(got, x.want) || x.want == "" && got != "" {
			t.Errorf("%q, not %q", got, x.want)
		}
	}
}

// What a round left early isn't what the round before did, though its last segment is on that line.
func TestLeftInRound(t *testing.T) {
	p := kt("fun f(n) {\n  while (n) {\n    x(n &&\n      a())\n    b()\n  }\n}", fn(7), [][5]int{{0, 1, 11, 7, 1}, {0, 2, 13, 6, 3}, {0, 4, 7, 6, 3}})
	p.Loops = []Loop{{Line: 2, Body: 2, End: 6, Seg: 1}}
	tr := played(t, p, nil, enter, event{K: "b", ID: 1}, event{K: "b", ID: 2}, event{K: "b", ID: 1}, event{K: "p", CS: []string{"k.kt:3"}, Last: 4})
	for round, want := range []string{"", "yes", "no"} {
		if round > 0 && (tr.prove(&Ev{Check: "ran", Line: 5, Round: round}) == nil) != (want == "yes") {
			t.Errorf("round %d: not %s", round, want)
		}
	}
}

// A part of what a loop asks belongs to no round: it is asked once more than the loop goes round.
func TestLoopHead(t *testing.T) {
	p := kt("fun f(n) {\n  while (n &&\n      a()) {\n    b()\n  }\n}", fn(6), [][5]int{{0, 1, 11, 6, 1}, {0, 3, 12, 5, 3}, {0, 3, 7, 3, 10}})
	p.Loops = []Loop{{Line: 2, Body: 3, End: 5, Seg: 1}}
	tr := played(t, p, nil, enter, event{K: "b", ID: 2}, event{K: "b", ID: 1}, event{K: "x"})
	if err := tr.prove(&Ev{Check: "ran", Line: 3, Round: 1}); err == nil || !strings.Contains(err.Error(), "isn't in the body of a loop") {
		t.Error(err)
	}
	if err := tr.prove(&Ev{Check: "ran", Line: 3}); err != nil || tr.status(0, 3, 3, 9) != "yes" {
		t.Error(err)
	}
}

// The element of a comprehension belongs to its rounds, though it stands before what begins them.
func TestLoopElement(t *testing.T) {
	p := kt("fun f(n) {\n  a([\n    n + 1\n    for (n in x)\n    if (n)\n  ])\n}", fn(7), [][5]int{{0, 1, 11, 7, 1}, {0, 3, 5, 3, 10}, {0, 3, 10, 4, 17}, {0, 5, 1, 5, 11}})
	p.Loops = []Loop{{Line: 2, Body: 2, End: 6, Seg: 3}}
	tr := played(t, p, nil, enter, event{K: "b", ID: 2}, event{K: "b", ID: 3}, event{K: "b", ID: 1}, event{K: "b", ID: 3}, event{K: "x"})
	for _, x := range []struct {
		check       string
		line, round int
	}{{"ran", 3, 1}, {"not_run", 3, 2}, {"ran", 5, 1}, {"ran", 5, 2}} {
		if err := tr.prove(&Ev{Check: x.check, Line: x.line, Round: x.round}); err != nil {
			t.Errorf("%+v: %v", x, err)
		}
	}
}

// Code that isn't recorded may catch what a function throws that it was given.
func TestCaughtBySkipped(t *testing.T) {
	d := t.TempDir()
	for name, s := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "a.go": "package m\n\nfunc f() int {\n\tsafe(func() { panic(1) })\n\treturn 2\n}\n",
		"safe.go": "package m\n\nfunc safe(g func()) {\n\tdefer func() { recover() }()\n\tg()\n}\n", "a_test.go": "package m\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { f() }\n"} {
		must(os.WriteFile(filepath.Join(d, name), []byte(s), 0o600))
	}
	tr := recorded(t, "-dir", d, "-run", "TestF", "-skip", "safe.go")
	if len(tr.Nodes) != 2 || tr.Nodes[1].Panic == 0 || tr.Check.Mismatches == nil || len(tr.Check.Mismatches) > 0 {
		t.Errorf("%d calls, %v", len(tr.Nodes), tr.Check.Mismatches)
	}
}

// One test that fails anyway doesn't hide that another one fails only while it is recorded, or only when it isn't.
func TestFailsWhenRecorded(t *testing.T) {
	d := t.TempDir()
	for name, s := range map[string]string{"go.mod": "module two\n\ngo 1.24\n", "a.go": "package two\n\nfunc f() int { return 1 }\n",
		"a_test.go": "package two\n\nimport \"testing\"\n\nfunc TestAlways(t *testing.T) { t.Fatal(f()) }\nfunc TestTraced(t *testing.T) {\n\tif testing.CoverMode() == \"\" {\n\t\tt.Fatal(f())\n\t}\n}\nfunc TestTracedToo(t *testing.T) { TestTraced(t) }\nfunc TestAlone(t *testing.T) {\n\tif testing.CoverMode() != \"\" {\n\t\tt.Fatal(f())\n\t}\n}\n"} {
		must(os.WriteFile(filepath.Join(d, name), []byte(s), 0o600))
	}
	for redact, want := range map[string][2]string{"": {"The tests TestTraced, TestTracedToo passed on their own and failed while they were recorded", "The test TestAlone failed on its own and passed while it was recorded"},
		"x": {"2 of the tests passed on their own and failed", "1 of the tests failed on its own and passed"}} {
		tr, err := take{lang: "go", dir: d, run: "Test", redact: redact}.trace()
		must(err)
		has(t, strings.Join(tr.Check.Notes, "\n"), want[0])
		has(t, strings.Join(tr.Check.Notes, "\n"), want[1])
	}
}

// A test that commits in a review's copy doesn't ask for the user's key.
func TestNoSigning(t *testing.T) {
	home := t.TempDir()
	must(os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[commit]\n\tgpgSign = true\n[gpg]\n\tprogram = false\n"), 0o600))
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	_, _, undo := confine(t.TempDir(), "")
	defer undo()
	d := t.TempDir()
	git(t, d, "init", "-q")
	git(t, d, "commit", "-q", "--allow-empty", "-m", "a")
}
