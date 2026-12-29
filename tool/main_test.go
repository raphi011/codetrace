package main

import (
	"os"
	"path/filepath"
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
	if s, err := os.Stat(filepath.Join(filepath.Dir(out), "trace.html")); err != nil || s.Size() == 0 {
		t.Errorf("no page: %v", err)
	}
	return tr
}

// The example matches Go's coverage, and its notes still hold.
func TestShop(t *testing.T) {
	tr := recorded(t, "-dir", "../shop", "-pkg", "./api", "-run", "TestCreateOrder")
	if len(tr.Check.Mismatches) > 0 || len(tr.Nodes) == 0 {
		t.Errorf("%d calls, mismatches %v", len(tr.Nodes), tr.Check.Mismatches)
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
		again := &Trace{Module: tr.Module, Files: tr.Files, Fns: tr.Fns, Nodes: tr.Nodes}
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
