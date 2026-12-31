package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func recorded(t *testing.T, args ...string) *Trace {
	t.Helper()
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	out := filepath.Join(t.TempDir(), "trace.json")
	record(append(args, "-o", out))
	tr, _, _ := open("test", []string{"-t", out}, nil)
	view([]string{"-t", out, "-no-open"})
	page, err := os.ReadFile(filepath.Join(filepath.Dir(out), "trace.html"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(page); !strings.Contains(dataIn(t, s), `"runs":[{"version":`) || strings.Contains(s, ">%TRACE%<") || strings.Contains(s, "<title>%TITLE%") {
		t.Error("the page doesn't hold the trace")
	}
	unnumbered(t, tr)
	uprooted(t, tr)
	return tr
}

// The example matches Go's coverage, and its notes still hold.
func TestShop(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "../shop", "-pkg", "./api", "-run", "TestCreateOrder")
	if len(tr.Check.Mismatches) > 0 || len(tr.Nodes) == 0 {
		t.Errorf("%d calls, mismatches %v", len(tr.Nodes), tr.Check.Mismatches)
	}
	// So do the examples in the skill, which are about the same recording.
	dir := t.TempDir()
	trace, notes := filepath.Join(dir, "trace.json"), filepath.Join(dir, "notes.json")
	for file, example := range map[string]func(string) string{
		"notes.md": func(s string) string { return s },
		"story.md": func(s string) string { return "{" + s + "}" },
	} {
		tr.save(trace)
		b, err := skill.ReadFile("skill/" + file)
		must(err)
		m := regexp.MustCompile(`(?m)(^    .*\n)+`).FindString(string(b))
		must(os.WriteFile(notes, []byte(example(m)), 0o600))
		if s := printed(t, func() { annotate([]string{"-t", trace, notes}) }); !strings.Contains(s, " 0 rejected") || strings.Contains(s, "warning") {
			t.Errorf("the example in %s: %s", file, s)
		}
	}
}

// What the notes hide is kept for the next recording, until they say otherwise.
func TestHide(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	dir := t.TempDir()
	trace, notes := filepath.Join(dir, "trace.json"), filepath.Join(dir, "notes.json")
	tr.save(trace)
	for _, hide := range []string{"flow.note", ""} {
		os.WriteFile(notes, []byte(`{"hide": [`+strings.TrimSuffix(strconv.Quote(hide), `""`)+`]}`), 0o600)
		annotate([]string{"-t", trace, notes})
		tr, _, _ := open("test", []string{"-t", trace}, nil)
		again := &Trace{Module: tr.Module, Lang: tr.Lang, Files: tr.Files, Fns: tr.Fns, Nodes: tr.Nodes}
		again.fromCache()
		if tr.hides("flow.note") != (hide != "") || again.hides("flow.note") != (hide != "") || tr.hides("flow.book") {
			t.Errorf("hide %q: %v, from the cache %v", hide, tr.Notes.Hide, again.Notes.Hide)
		}
	}
}

// An enum with a String of its own, a number and an id in unexported fields, an empty
// function, trimmed paths, and work on a goroutine from before the focus.
func TestFlow(t *testing.T) {
	t.Setenv("GOFLAGS", "-trimpath")
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	if len(tr.Check.Mismatches) > 0 {
		t.Errorf("mismatches %v", tr.Check.Mismatches)
	}
	at := func(name string) int {
		i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.fname(tr.Fns[n.Fn]) == name })
		if i < 0 {
			t.Fatalf("%s wasn't recorded", name)
		}
		return i
	}
	pay, book := tr.Nodes[at("flow.Bank.Pay")], tr.Nodes[at("flow.book")]
	if !pay.Main || !slices.Equal(pay.Out, []string{"1"}) || !slices.Equal(pay.In[1:], []string{"01020000-0000-0000-0000-0000000000ff", "30"}) {
		t.Errorf("Pay: %+v", pay)
	}
	if !book.Bg || book.Up != at("flow.Bank.Pay") || book.Line == 0 || !slices.Equal(book.In, []string{"flow.Amount{i: 30}"}) {
		t.Errorf("book: %+v", book)
	}
	if n := tr.Nodes[at("flow.receive")]; !slices.Equal(n.In, []string{"wrap.Request{Msg: &flow.Amount{i: 30}, …}"}) {
		t.Errorf("receive: %v", n.In)
	}
	if n := tr.Nodes[at("flow.note")]; n.Line != 55 {
		t.Errorf("note was called at line %d", n.Line)
	}
}

// A story step shows lines of its call, and its values are checked.
func TestStory(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return n.Main })
	f := tr.Fns[tr.Nodes[i].Fn]
	step := func(change func(*Step)) error {
		s := Step{Title: "Pay", Text: "It returned {out}.", Evidence: []Ev{{As: "out", Call: i, Name: "return", Value: "1"}},
			Show: []Show{{Call: i, From: f.Line, To: f.Line + 1, Mark: []int{f.Line}}}}
		change(&s)
		return tr.checkStep(&s)
	}
	if err := step(func(s *Step) {
		s.Show[0].Text = "Here {out} is made."
	}); err != nil {
		t.Error(err)
	}
	for what, change := range map[string]func(*Step){
		"a wrong value":           func(s *Step) { s.Evidence[0].Value = "2" },
		"a number from nowhere":   func(s *Step) { s.Text = "It took 98765 tries." },
		"a hole without evidence": func(s *Step) { s.Why = "{gone}" },
		"a number below the text": func(s *Step) { s.Show[0].Text = "It took 98765 tries." },
		"a hole below the text":   func(s *Step) { s.Show[0].Text = "{gone}" },
		"a long text in between":  func(s *Step) { s.Show[0].Text = strings.Repeat("a", 801) },
		"no code":                 func(s *Step) { s.Show = nil },
		"another function's line": func(s *Step) { s.Show[0].To = f.End + 1 },
		"a mark outside":          func(s *Step) { s.Show[0].Mark[0] = f.End },
		"no such call":            func(s *Step) { s.Show[0].Call = len(tr.Nodes) },
	} {
		if step(change) == nil {
			t.Errorf("%s was accepted", what)
		}
	}
}

// calling is the trace with n calls of a function in its first file, the least that holds together.
func calling(tr *Trace, n int) *Trace {
	if tr.Files == nil {
		tr.Files = map[string]string{"f.go": "func f() {}"}
	}
	in := slices.Sorted(maps.Keys(tr.Files))[0]
	tr.Fns = []Fn{{Name: "f", File: in, Line: 1, Body: 1, End: 1}}
	tr.Segs = []Seg{{A: [2]int{1, 1}, B: [2]int{1, 2}}}
	tr.Nodes = slices.Repeat([]Node{{Up: -1}}, n)
	return tr
}
