package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// toy puts the adapter of testdata/toy in PATH.
func toy(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	c := exec.Command("go", "build", "-o", filepath.Join(dir, "codetrace-lang-toy"), ".")
	c.Dir = "testdata/toy/adapter"
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A language the core has never heard of, with suspended calls, an exception that is
// caught, spaces and tabs, and a coverage tool that doesn't count.
func TestExternal(t *testing.T) {
	toy(t)
	tr := recorded(t, "-lang", "toy", "-dir", "testdata/toy/project", "-run", "main", "-redact", "secret")
	if c := tr.Check; len(c.Mismatches) > 0 || c.Tool != "toycov" || c.Counts || c.Blocks != 10 {
		t.Errorf("check: %+v", c)
	}
	var names []string
	for i, n := range tr.Nodes {
		names = append(names, tr.name(i))
		if n.Open || (n.Up >= 0) != (n.Line > 0) {
			t.Errorf("%s: %+v", tr.name(i), n)
		}
	}
	if want := []string{"app.main", "app.fetch", "lib.read", "app.fetch", "lib.read", "app.fail"}; !slices.Equal(names, want) {
		t.Fatalf("calls %v", names)
	}
	// The first task ends last, on another thread, and is still the caller of its own read.
	a, b := tr.Nodes[1], tr.Nodes[3]
	if tr.Nodes[2].Up != 1 || tr.Nodes[4].Up != 3 || a.Out[0] != "11" || b.Out[0] != "21" || a.Vals[0].V[0] != "10" || len(a.Waits) != 1 || a.To < b.To {
		t.Errorf("fetch: %+v, %+v", a, b)
	}
	if in := tr.Nodes[2].In[1]; in != `toy.Token{user: "ada", secret: ‹redacted›}` {
		t.Errorf("the adapter ignored -redact, and so did the core: %s", in)
	}
	for line, want := range map[int]string{3: "yes", 6: "yes", 9: "yes", 11: "yes", 12: "yes"} {
		if got := tr.status(0, line, 0, 1<<30); got != want {
			t.Errorf("line %d ran: %s", line, got)
		}
	}
	if tr.status(5, 22, 0, 1<<30) != "no" {
		t.Error("the line after the throw ran")
	}
	if err := tr.prove(&Ev{Call: 5, Name: "threw", Value: "two\n    lines {not code}"}); err != nil {
		t.Error(err)
	}
	if err := tr.prove(&Ev{Call: 1, Check: "panicked"}); err == nil || !strings.Contains(err.Error(), "never threw") {
		t.Errorf("panicked: %v", err)
	}
}

// The toy's runtime logs what every function gives. The core hides that of those whose names match,
// also what they throw, in the calls that it goes through.
func TestExternalRedact(t *testing.T) {
	toy(t)
	tr := recorded(t, "-lang", "toy", "-dir", "testdata/toy/project", "-run", "main", "-redact", "^(fetch|fail)$")
	for i, want := range []string{"[] ", "[‹redacted›] ", "[10] ", "[‹redacted›] ", "[20] ", "[] ‹redacted›"} {
		if got := fmt.Sprint(tr.Nodes[i].Out, " ", tr.Nodes[i].Threw); got != want {
			t.Errorf("call %d, %s: %s, not %s", i, tr.name(i), got, want)
		}
	}
	fn := func(name string) Fn {
		return Fn{Name: name, File: "a", Line: 1, Body: 1, End: 9, Results: []string{"r"}}
	}
	p := &Program{Files: map[string]string{"a": strings.Repeat("\n", 9)}, Fns: []Fn{fn("top"), fn("Token.read"), fn("deep")}, Segs: []Seg{{}, {}, {}}}
	boom, cs := []string{`error("boom")`}, []string{"a:2"}
	es := []event{{K: "e", ID: 0}, {K: "e", ID: 1}, {K: "v", ID: 2, N: []string{"r"}, In: []string{"1"}}, {K: "e", ID: 2}, {K: "p", ID: 2, Out: boom, CS: cs}, {K: "p", ID: 1, Out: boom, CS: cs}, {K: "p", ID: 0, Out: boom, CS: cs}}
	for i := range es {
		es[i].Q, es[i].G = i+1, 1
	}
	tr, err := build(p, es, regexp.MustCompile("(?i)token"))
	must(err)
	if b, _ := json.Marshal(tr.Nodes); strings.Contains(string(b), "boom") || tr.Nodes[1].Vals[0].V[0] != redacted {
		t.Errorf("%s", b)
	}
}

// Each broken recording is refused with the reason, or reported as a mismatch.
func TestMalformed(t *testing.T) {
	toy(t)
	dir, err := filepath.Abs("testdata/toy/project")
	must(err)
	good := t.TempDir()
	a, err := pick("toy", dir)
	must(err)
	must(a.record(Request{Format: format, Dir: dir, Run: "main", Out: good}))
	const program, evs, cov = "program.json", "events.ndjson", "coverage.json"
	const first = `{"q":1,"g":1,"k":"e","id":0}` + "\n"
	for _, x := range []struct{ file, old, new, want string }{
		{program, "", "{", "program.json: unexpected end"},
		{program, `"format":1`, `"format":9`, "format 9"},
		{program, `"task":"fiber"`, `"task":""`, "lang needs"},
		{program, `"app/main.toy":"#`, `"../main.toy":"#`, "isn't a path inside"},
		{program, `"end":23`, `"end":99`, "fns[2]"},
		{program, `"seg":5`, `"seg":0`, "fns[1] fetch: seg 0"},
		{program, `"b":[23,1],"fn":2`, `"b":[23,1],"fn":8`, "seg 6 isn't one of its segments"},
		{program, `"b":[23,1]`, `"b":[3,1]`, "segs[6]"},
		{program, `"seg":1}`, `"seg":6}`, "loops[0]"},
		{program, `[16,21,4,0]`, `[16,21,4,7]`, "no defs[7]"},
		{program, `[16,21,4,0]`, `[160,21,4,0]`, "no line 160"},
		{program, `"line":3,"sig":"let`, `"line":300,"sig":"let`, "defs[1]"},
		{evs, "", "", "nothing was recorded"},
		{evs, "", "nonsense", "events.ndjson:1"},
		{evs, `"q":5}`, `"q":2}`, "q must rise"},
		{evs, `{"g":1,"id":0,"k":"e"`, `{"g":1,"id":44,"k":"e"`, "no fns[44]"},
		{evs, `{"g":1,"id":2,"k":"b"`, `{"g":1,"id":44,"k":"b"`, "no segs[44]"},
		{evs, `{"g":1,"id":2,"k":"b"`, `{"g":1,"id":2,"k":"z"`, "unknown kind"},
		{evs, `"n":["text"]`, `"n":[]`, "0 names for 1 values"},
		{evs, `"id":16,`, `"id":160,`, "no line 160"},
		{evs, `"k":"r","q":15,"tok":12`, `"k":"r","q":15,"tok":77`, "nothing is suspended as tok 77"},
		{evs, `"k":"r","q":15,"tok":12`, `"k":"r","q":15,"tok":22`, "stands for app.fetch"},
		{evs, `"k":"s","q":14,"tok":22`, `"k":"s","q":14,"tok":21`, "already stands for"},
		{evs, `"g":1,"id":2,"in"`, `"g":3,"id":2,"in"`, "app.fail ends, but app.main is open"},
		{evs, `{"g":1,"id":0,"k":"x"`, `{"g":7,"id":0,"k":"x"`, "no call is open"},
		{evs, `"cs":["app/main.toy:9"]`, `"cs":["nowhere"]`, ""},
		{evs, "", first + `{"q":2,"k":"o","id":44,"count":1}`, "no fns[44]"},
		{evs, "", first + `{"q":2,"k":"o","id":1}`, "a count above 0"},
		{evs, "", first + `{"q":2,"k":"o","id":1,"count":1,"of":2}`, "of an earlier e"},
		{evs, "", first + `{"q":3,"k":"o","id":1,"count":1,"of":2}`, "no call started at event 2"},
		{cov, `"tool":"toycov"`, `"tool":""`, "doesn't name its tool"},
		{cov, `"line":21`, `"line":210`, "no line 210"},
		{cov, `{"file":"app/main.toy","hits":0,"line":22}`, `{"file":"app/main.toy","hits":1,"line":22}`, "mismatch: app/main.toy:22 didn't run in the trace"},
		{cov, `"line":21`, `"line":22`, "mismatch: app/main.toy:22 didn't run in the trace"},
	} {
		d := t.TempDir()
		must(os.CopyFS(d, os.DirFS(good)))
		b, err := os.ReadFile(filepath.Join(d, x.file))
		must(err)
		s := x.new
		if x.old != "" {
			if !strings.Contains(string(b), x.old) {
				t.Fatalf("%s has no %s:\n%s", x.file, x.old, b)
			}
			s = strings.Replace(string(b), x.old, x.new, 1)
		}
		must(os.WriteFile(filepath.Join(d, x.file), []byte(s), 0o600))
		got := ""
		p, es, c, err := load(d)
		if err == nil {
			var tr *Trace
			if tr, err = build(p, es, nil); err == nil {
				tr.renumber()
				tr.verify(c)
				got = "mismatch: " + strings.Join(tr.Check.Mismatches, "; ")
			}
		}
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, x.want) || x.want == "" && err != nil {
			t.Errorf("%s with %s: got %q, want %q", x.file, x.new, got, x.want)
		}
	}
}

// Calls that were only counted are part of a count, and one that isn't known refuses it.
func TestCounted(t *testing.T) {
	p := &Program{Lang: goLang, Files: map[string]string{"a.go": "func f() {\n\tg()\n}\nfunc g() {}\nfunc h() {}\n"}, Silent: []int{2},
		Fns:  []Fn{{Name: "f", File: "a.go", Line: 1, Body: 1, End: 3}, {Name: "g", File: "a.go", Line: 4, Body: 4, End: 4, Seg: 1}, {Name: "h", File: "a.go", Line: 5, Body: 5, End: 5, Seg: 2}},
		Segs: []Seg{{A: [2]int{1, 11}, B: [2]int{3, 1}}, {Fn: 1, A: [2]int{4, 11}, B: [2]int{4, 11}}, {Fn: 2, A: [2]int{5, 11}, B: [2]int{5, 11}}}}
	tr, err := build(p, []event{{Q: 1, G: 1, K: "e", By: -1}, {Q: 2, G: 1, K: "b", By: -1}, {Q: 3, G: 1, K: "e", ID: 1, CS: []string{"a.go:2"}, By: -1}, {Q: 4, G: 1, K: "x", ID: 1, By: -1},
		{Q: 5, G: 1, K: "o", ID: 1, Of: 1, CS: []string{"a.go:2"}, By: -1, Count: 7}, {Q: 6, G: 1, K: "x", By: -1}}, nil)
	must(err)
	if err := tr.prove(&Ev{Call: 0, Check: "calls", Fn: "g", Value: "8"}); err != nil {
		t.Error(err)
	}
	if err := tr.prove(&Ev{Call: 0, Check: "calls", Fn: "g", Value: "1"}); err == nil {
		t.Error("only what was recorded counts")
	}
	if err := tr.prove(&Ev{Call: 0, Check: "calls", Fn: "h", Value: "0"}); err == nil || !strings.Contains(err.Error(), "count") {
		t.Errorf("calls that weren't counted: %v", err)
	}
	has(t, printed(t, func() { tr.print(0, 0, false) }), "+ 7 more calls of g at line 2, counted but not recorded")
	has(t, page(t, tr), "+ 7 more calls of g, counted but not recorded")
}

// Without coverage, or with calls that never end, the trace says so.
func TestUnchecked(t *testing.T) {
	p := &Program{Lang: goLang, Files: map[string]string{"a.go": "func f() {\n}"}, Fns: []Fn{{Name: "f", File: "a.go", Line: 1, Body: 1, End: 2}}, Segs: []Seg{{A: [2]int{1, 11}, B: [2]int{2, 1}}}}
	tr, err := build(p, []event{{Q: 1, G: 1, K: "e"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tr.verify(nil)
	if v := tr.Check.verdict(); !strings.Contains(v, "No independent tool") || !strings.Contains(v, "1 call hadn't returned when the recording ended: f (a.go:1).") || tr.name(0) != "f" {
		t.Error(tr.name(0), v)
	}
}

func TestPick(t *testing.T) {
	dir, err := filepath.Abs("testdata/flow/wrap")
	must(err)
	if a, err := pick("", dir); err != nil || a.name() != "go" {
		t.Error(a, err)
	}
	for _, lang := range []string{"nosuch", "../x"} {
		if _, err := pick(lang, dir); err == nil {
			t.Errorf("-lang %s was found", lang)
		}
	}
	if _, err := pick("", t.TempDir()); err == nil {
		t.Error("an empty directory has a language")
	}
}

func TestConceal(t *testing.T) {
	re := regexp.MustCompile("(?i)token|pin")
	for in, want := range map[string]string{
		`a.B{token: "x, y}", n: 1}`:            `a.B{token: ‹redacted›, n: 1}`,
		`map{"pin": [1, 2], "note": "pin: 3"}`: `map{"pin": ‹redacted›, "note": "pin: 3"}`,
		`[a.B{Token: c.D{x: 1}}, "z`:           `[a.B{Token: ‹redacted›}, "z`,
		`"{token: 1}"`:                         `"{token: 1}"`,
	} {
		if got := conceal(in, re); got != want || conceal(got, re) != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

// What the page shows of the toy's trace.
func TestPage(t *testing.T) {
	toy(t)
	has(t, page(t, recorded(t, "-lang", "toy", "-dir", "testdata/toy/project", "-run", "main")),
		"Recording agrees with toycov",
		"  6 |  fetch(n)",
		"s:    lines {not code}\"\"\"",
		"k:return  n *  n:10   c:-- slow",
		"s:\"caught ${ e s:} of $ text s:\"", // code in a string is code
		"app.fetch [suspended once]",
		"app.fail [threw]",
		"Threw at line 21",
		"1 line didn't run",
	)
}
