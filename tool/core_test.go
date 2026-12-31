package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
)

// ktLang is what Kotlin would say of itself, for programs that only exist here.
var ktLang = Lang{ID: "kt", Name: "Kotlin", PkgSep: ".", Task: "coroutine", Panicked: "threw an exception", Syntax: map[string]Syntax{"kt": {
	Keywords: []string{"fun", "val", "when", "else", "for"}, Line: []string{"//"},
	Strings: []Quote{{Open: "\"", Close: "\"", Escape: true, Holes: [][2]string{{"${", "}"}, {"$", ""}}}},
}}}

// kt makes a program of one file. A segment is fn, line, column, line, column.
func kt(src string, fns []Fn, segs [][5]int) *Program {
	p := &Program{Format: format, Module: "m", Lang: ktLang, Files: map[string]string{"k.kt": src}, Refs: map[string][][4]int{}, Defs: []Def{}, Loops: []Loop{}, Fns: fns}
	for i := range p.Fns {
		p.Fns[i].File, p.Fns[i].Pkg = "k.kt", "p"
	}
	for _, s := range segs {
		p.Segs = append(p.Segs, Seg{Fn: s[0], A: [2]int{s[1], s[2]}, B: [2]int{s[3], s[4]}})
	}
	return p
}

// played builds the trace of some events, which are numbered here.
func played(t *testing.T, p *Program, cov *Coverage, es ...event) *Trace {
	t.Helper()
	d := t.TempDir()
	var s strings.Builder
	for i, e := range es {
		e.Q = i + 1
		if e.G == 0 {
			e.G = 1
		}
		b, _ := json.Marshal(e)
		s.WriteString(strings.ToLower(string(b[:1])) + string(b[1:]) + "\n")
	}
	tr, err := replay(d, p, cov, s.String())
	if err != nil {
		t.Fatal(err)
	}
	tr.Version, tr.Title = version, "played"
	return tr
}

// replay builds the trace of a log.
func replay(dir string, p *Program, cov *Coverage, log string) (*Trace, error) {
	q := *p
	x := &recording{Program: &q, coverage: cov}
	must(errors.Join(os.Mkdir(filepath.Join(dir, "events"), 0o700), os.WriteFile(filepath.Join(dir, "events", "1.ndjson"), []byte(log), 0o600)))
	if err := x.check(Request{Out: dir, Calls: callLimit}); err != nil {
		return nil, err
	}
	tr, err := build(x.Program, x.events, nil)
	if err != nil {
		return nil, err
	}
	tr.renumber()
	tr.verify(cov)
	return tr, nil
}

func lines(tr *Trace, i int, ls ...int) (s string) {
	for _, l := range ls {
		s += tr.status(i, l, 0, 1<<30) + " "
	}
	return strings.TrimSpace(s)
}

func has(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("no %q in\n%s", w, s)
		}
	}
}

// A text can be written once, and what was left out isn't a mismatch.
func TestTexts(t *testing.T) {
	p := kt("fun f(x: String) {\n  g(x)\n}\nfun g(x: String) {\n  x\n}\n", []Fn{
		{Name: "f", Line: 1, Body: 1, End: 3, Params: []string{"x"}, Seg: 0},
		{Name: "g", Line: 4, Body: 4, End: 6, Params: []string{"x"}, Seg: 1},
	}, [][5]int{{0, 1, 18, 3, 1}, {1, 4, 18, 6, 1}})
	p.Notes = []string{"g was left out."}
	cov := &Coverage{Tool: "cov", Blocks: []Block{{File: "k.kt", Line: 2, Hits: 1}, {File: "k.kt", Line: 5, Hits: 1}}}
	run := func(log string) (*Trace, error) { return replay(t.TempDir(), p, cov, log) }
	tr, err := run(`{"q":1,"g":1,"k":"t","id":7,"in":["\"long\""]}
{"q":2,"g":1,"k":"e","id":0,"in":[7]}
{"q":3,"g":1,"k":"x","id":0,"in":[7]}
{"q":4,"k":"h","id":1}
`)
	if err != nil {
		t.Fatal(err)
	}
	if s := tr.args(0, 60); s != `x="long"` {
		t.Errorf("args: %s", s)
	}
	if len(tr.Check.Mismatches) > 0 {
		t.Errorf("mismatches: %v", tr.Check.Mismatches)
	}
	has(t, strings.Join(tr.Check.gaps("", listed), " "), "g was left out.")
	if _, err := run(`{"q":1,"g":1,"k":"e","id":0,"in":[7]}
`); err == nil || !strings.Contains(err.Error(), "no text 7 before it") {
		t.Errorf("an unknown text: %v", err)
	}
}

// Whether the lines after a call that threw ran is what the adapter says.
func TestThrow(t *testing.T) {
	prog := func() *Program {
		return kt("fun main() {\n    assertThrows(X) { fail() }\n    after()\n    last()\n}\nfun fail() {\n    throw X()\n}\n",
			[]Fn{{Name: "main", Line: 1, Body: 1, End: 5}, {Name: "fail", Line: 6, Body: 6, End: 8, Seg: 1}}, [][5]int{{0, 1, 13, 5, 1}, {1, 6, 13, 8, 1}, {0, 4, 1, 5, 1}})
	}
	in, call := event{K: "e"}, event{K: "e", ID: 1, CS: []string{"k.kt:2"}}
	threw, out := event{K: "p", ID: 1, CS: []string{"k.kt:7"}}, event{K: "x"}
	lib := call
	lib.Via = "junit.assertThrows"
	for _, x := range []struct {
		name, want string
		es         []event
	}{
		{"a library caught it", "yes yes", []event{in, lib, threw, out}},
		{"goes on at the next line", "yes yes", []event{in, call, threw, {K: "j", ID: 2, To: 3}, out}},
		{"goes on further down", "yes no", []event{in, call, threw, {K: "j", ID: 2, To: 4}, out}},
		{"its own handler ran", "yes no", []event{in, lib, threw, {K: "j", ID: 2}, {K: "b", ID: 2}, out}},
		{"it was cut short", "yes no", []event{in, lib, threw, {K: "x", CS: []string{"k.kt:2"}}}},
		{"it threw as well", "yes no", []event{in, lib, threw, {K: "p", CS: []string{"k.kt:2"}}}},
	} {
		tr := played(t, prog(), nil, x.es...)
		if got := lines(tr, 0, 2, 3); got != x.want {
			t.Errorf("%s: lines 2 and 3 ran: %s", x.name, got)
		}
		if ran := strings.Contains(page(t, tr), "  3 |  after()"); ran != (x.want == "yes yes") {
			t.Errorf("%s: the page shows line 3: %v", x.name, ran)
		}
	}
}

const asyncSrc = "async fun main() {\n    const p = f()\n    step()\n    await p.catch(0)\n    done()\n}\nasync fun f() {\n    await x\n    throw e\n}\n"

func async() *Program {
	return kt(asyncSrc, []Fn{{Name: "main", Line: 1, Body: 1, End: 6}, {Name: "f", Line: 7, Body: 7, End: 10, Seg: 1}}, [][5]int{{0, 1, 19, 6, 1}, {1, 7, 16, 10, 1}})
}

// An async call that fails later throws where it is awaited, and only there its caller is left.
func TestReject(t *testing.T) {
	start := []event{{K: "e"}, {K: "e", ID: 1, CS: []string{"k.kt:2"}}, {K: "s", ID: 1, Tok: 1}}
	fail := []event{{K: "r", ID: 1, Tok: 1}, {K: "p", ID: 1, CS: []string{"k.kt:9"}}, {K: "r", Tok: 2}}
	val := func(l int) event { return event{K: "v", ID: l, N: []string{"y"}, In: []string{"1"}} }
	for _, x := range []struct {
		name, want string
		es         [][]event
	}{
		{"caught", "yes yes yes", [][]event{start, {val(3), {K: "s", Tok: 2}}, fail, {val(5), {K: "x"}}}},
		{"caught, with its place", "yes yes yes", [][]event{start, {{K: "s", Tok: 2, CS: []string{"k.kt:4"}}}, fail, {{K: "j", ID: 4, To: 5}, {K: "x"}}}},
		{"not caught", "yes yes no", [][]event{start, {{K: "s", Tok: 2, CS: []string{"k.kt:4"}}}, fail, {{K: "p", CS: []string{"k.kt:4"}}}}},
		{"awaited at once", "no no no", [][]event{start, {{K: "s", Tok: 2}}, fail, {{K: "p", CS: []string{"k.kt:2"}}}}},
	} {
		tr := played(t, async(), nil, slices.Concat(x.es...)...)
		if got := lines(tr, 0, 3, 4, 5); got != x.want {
			t.Errorf("%s: lines 3 to 5 ran: %s", x.name, got)
		}
	}
}

// Tasks of an event loop start on a thread where the call that started them is open.
func TestLoopThread(t *testing.T) {
	p := kt("fun main() = runBlocking {\n    launch { work(1) }\n    launch { work(2) }\n}\nfun work(n: Int) {\n}\n",
		[]Fn{{Name: "main", Line: 1, Body: 1, End: 4}, {Name: "work", Line: 5, Body: 5, End: 6, Seg: 1, Params: []string{"n"}}}, [][5]int{{0, 1, 27, 4, 1}, {1, 5, 19, 6, 1}})
	tr := played(t, p, nil, event{K: "e"}, event{K: "g", ID: 2, Tok: 1}, event{K: "g", ID: 3, Tok: 2},
		event{K: "e", ID: 1, Tok: 1, In: []string{"1"}}, event{K: "x", ID: 1}, event{K: "e", ID: 1, Tok: 2, In: []string{"2"}}, event{K: "x", ID: 1}, event{K: "x"})
	for i, line := range map[int]int{1: 2, 2: 3} {
		if n := tr.Nodes[i]; !n.Go || n.Up != 0 || n.Line != line {
			t.Errorf("work %d: %+v", i, n)
		}
	}
}

// Another thread resumes and ends calls while the first is still leaving them.
func TestEarlyResume(t *testing.T) {
	tr := played(t, async(), nil, event{K: "e"}, event{K: "e", ID: 1, CS: []string{"k.kt:2"}}, event{K: "s", ID: 1, Tok: 1}, event{G: 2, K: "r", ID: 1, Tok: 1}, event{G: 2, K: "x", ID: 1},
		event{G: 2, K: "r", Tok: 2}, event{G: 2, K: "e", ID: 1, CS: []string{"k.kt:4"}}, event{K: "s", Tok: 2}, event{G: 2, K: "x", ID: 1}, event{G: 2, K: "x"})
	if len(tr.Nodes) != 3 || tr.Nodes[2].Up != 0 || tr.Nodes[2].Line != 4 || tr.Check.Enters != tr.Check.Exits {
		t.Errorf("%+v", tr.Nodes)
	}
	for _, n := range tr.Nodes {
		if n.Open || len(n.Waits) > 0 && n.Waits[0][0] > n.Waits[0][1] {
			t.Errorf("%+v", n)
		}
	}
	in := func(g int, e event) event { e.G = g; return e }
	for name, es := range map[string][]event{
		// Another thread has it twice before the first has left it.
		"twice": {{K: "e"}, in(2, event{K: "r", Tok: 1}), in(2, event{K: "s", Tok: 2}), {K: "s", Tok: 1, CS: []string{"k.kt:2"}}, in(3, event{K: "r", Tok: 2}), in(3, event{K: "x"})},
		"later": {{K: "e"}, in(2, event{K: "r", Tok: 1}), in(3, event{K: "r", Tok: 2}), in(3, event{K: "x"}), in(2, event{K: "s", Tok: 2}), {K: "s", Tok: 1}},
		// The first never leaves it, and has another call open on top.
		"never": {{K: "e"}, {K: "e", ID: 1, CS: []string{"k.kt:2"}}, in(2, event{K: "r", Tok: 1}), in(2, event{K: "s", Tok: 2}), in(2, event{K: "r", Tok: 2}), in(2, event{K: "x"}), {K: "s", Tok: 1, Of: 1}},
	} {
		tr := played(t, async(), nil, es...)
		n := tr.Nodes[0]
		if n.Open || len(n.Waits) != 2 || n.Waits[0][0] > n.Waits[0][1] || n.Waits[0][1] > n.Waits[1][0] || n.Waits[1][0] > n.Waits[1][1] {
			t.Errorf("%s: %+v", name, n)
		}
		if name == "never" && (len(tr.Nodes) != 2 || !tr.Nodes[1].Open || tr.Nodes[1].Up != 0) {
			t.Errorf("%s: %+v", name, tr.Nodes)
		}
	}
	// One that waits for itself is refused.
	es := []event{{Q: 1, K: "e"}, {Q: 2, K: "r", Tok: 1}, {Q: 3, K: "s", Tok: 1}}
	if _, err := build(async(), es, nil); err == nil {
		t.Error("a call that resumes before it is suspended was accepted")
	}
}

// A cancelled call has an end, and an open one isn't a difference from the coverage.
// A chain that suspended can resume from the inside, each caller when what it awaits is done, or all at once from the outside.
func TestResumeOrder(t *testing.T) {
	p := kt("a\nb\nc\nd\n", []Fn{{Name: "out", Line: 1, Body: 1, End: 2, Seg: 0}, {Name: "in", Line: 3, Body: 3, End: 4, Seg: 1}}, [][5]int{{0, 1, 1, 3, 1}, {1, 3, 1, 5, 1}})
	from := []event{{K: "e", ID: 0}, {K: "e", ID: 1, CS: []string{"k.kt:1"}}, {K: "s", ID: 1, Tok: 1, CS: []string{"k.kt:3"}}, {K: "s", ID: 0, Tok: 2, CS: []string{"k.kt:1"}}}
	for name, es := range map[string][]event{
		"inside":  {{K: "r", ID: 1, Tok: 1, G: 2}, {K: "x", ID: 1, G: 2}, {K: "r", ID: 0, Tok: 2, G: 2}, {K: "x", ID: 0, G: 2}},
		"outside": {{K: "r", ID: 0, Tok: 2, G: 2}, {K: "r", ID: 1, Tok: 1, G: 2}, {K: "x", ID: 1, G: 2}, {K: "x", ID: 0, G: 2}},
	} {
		tr := played(t, p, nil, append(slices.Clone(from), es...)...)
		if len(tr.Nodes) != 2 || tr.Nodes[1].Up != 0 || lines(tr, 0, 1, 2) != "yes yes" || lines(tr, 1, 3, 4) != "yes yes" {
			t.Errorf("%s: %+v, %s, %s", name, tr.Nodes, lines(tr, 0, 1, 2), lines(tr, 1, 3, 4))
		}
	}
}

// What reading takes grows with the recording, not with its square, however often a call was left and went on.
func TestWork(t *testing.T) {
	work := func(rounds int) int64 {
		p := kt(strings.Repeat("a\n", 8), []Fn{{Name: "f", Line: 1, Body: 1, End: 8, Seg: 0}}, [][5]int{{0, 1, 1, 9, 1}, {0, 3, 1, 7, 1}, {0, 5, 1, 7, 1}})
		p.Loops = []Loop{{Fn: 0, Line: 2, Body: 2, End: 7, Seg: 1}}
		es := []event{{K: "e", ID: 0}}
		for range rounds {
			es = append(es, event{K: "b", ID: 1}, event{K: "j", ID: 3}, event{K: "b", ID: 2})
		}
		tr := played(t, p, &Coverage{Tool: "t", Blocks: []Block{{File: "k.kt", Line: 3, Hits: 1}}}, append(es, event{K: "x", ID: 0})...)
		if s := printed(t, func() { tr.print(0, 0, false) }); !strings.Contains(s, "round 1 of") {
			t.Fatal(s)
		}
		return looks.Load()
	}
	looks.Store(0)
	a := work(400)
	looks.Store(0)
	if b := work(1600); a == 0 || b > 6*a {
		t.Errorf("400 rounds take %d steps, 1600 take %d", a, b)
	}
}

// liar gives other source than there is.
type liar struct {
	adapter
	lie func(*Program)
}
type lying struct {
	session
	lie func(*Program)
}

func (a liar) begin(r Request) (session, error) {
	s, err := a.adapter.begin(r)
	return lying{s, a.lie}, err
}

func (s lying) finish(check bool) (*Program, *Coverage, error) {
	p, c, err := s.session.finish(check)
	if err == nil {
		s.lie(p)
	}
	return p, c, err
}

// The source that a reader sees is the one on disk, whatever an adapter says.
func TestSource(t *testing.T) {
	if apart(t) {
		return
	}
	defer func(a []adapter) { adapters = a }(adapters)
	from := func(lie func(*Program)) (*Trace, error) {
		adapters = []adapter{liar{golang{}, lie}}
		return take{lang: "go", dir: "testdata/kit", run: "^TestKitFails$"}.trace()
	}
	tr, err := from(func(p *Program) { p.Files["kit.go"] = "a lie" })
	must(err)
	b, err := os.ReadFile("testdata/kit/kit.go")
	must(err)
	if tr.Files["kit.go"] != string(b) {
		t.Errorf("it shows %q", cut(tr.Files["kit.go"], 100))
	}
	if _, err := from(func(p *Program) { p.Files["more.go"] = "a lie" }); err == nil || !strings.Contains(err.Error(), "more.go") {
		t.Errorf("a file that the request doesn't have: %v", err)
	}
}

// Python's marks for types are fields to the core, and stay apart from a list.
func TestMarks(t *testing.T) {
	p := kt("a\nb\n", []Fn{{Name: "f", Line: 1, Body: 1, End: 2, Seg: 0}}, [][5]int{{0, 1, 1, 3, 1}})
	tr := played(t, p, nil, event{K: "e", ID: 0}, event{K: "v", ID: 2, N: []string{"a", "b"}, In: []string{"{tuple: [1, 2]}", "{set: [1, 2]}"}}, event{K: "x", ID: 0, Out: []string{"{tuple: [1, {set: [2]}]}"}})
	for _, s := range []string{printed(t, func() { tr.print(0, 0, false) }), page(t, tr)} {
		has(t, s, "{tuple: [1, 2]}", "{set: [1, 2]}", "{tuple: [1, {set: [2]}]}")
	}
}

// What an adapter's language calls a test is one for the evidence too, and patterns only add to those built in.
func TestTests(t *testing.T) {
	l := Lang{Tests: []string{"checks/.*"}}
	for f, want := range map[string]bool{"checks/a.toy": true, "a/checks/b.toy": true, "a/recheck/b.toy": false, "a_test.go": true, "a.toy": false} {
		if l.tests(f) != want {
			t.Errorf("%s: not %v", f, want)
		}
	}
	if (Lang{Tests: []string{"("}}).check() == nil {
		t.Error("a broken pattern is taken")
	}
}

func TestDropped(t *testing.T) {
	cov := &Coverage{Tool: "Cov", Blocks: []Block{{File: "k.kt", Line: 3, Hits: 1}, {File: "k.kt", Line: 8, Hits: 1}, {File: "k.kt", Line: 9}}}
	es := []event{{K: "e"}, {K: "e", ID: 1, CS: []string{"k.kt:2"}}, {K: "s", ID: 1, Tok: 1, CS: []string{"k.kt:8"}}, {K: "x"}}
	tr := played(t, async(), cov, es...)
	if c := tr.Check; len(c.Mismatches) > 0 || c.Open != 1 {
		t.Errorf("open: %+v", c)
	}
	has(t, tr.Check.verdict(), "agrees with Cov", "1 call hadn't returned")
	tr = played(t, async(), cov, append(es, event{K: "d", ID: 1, Tok: 1})...)
	if n := tr.Nodes[1]; !n.Dropped || n.Open || tr.Check.Open != 0 || len(tr.Check.Mismatches) > 0 || lines(tr, 1, 8, 9) != "yes no" {
		t.Errorf("dropped: %+v %+v %s", n, tr.Check, lines(tr, 1, 8, 9))
	}
	has(t, page(t, tr), "p.f [cancelled while it waited]")
	// What it waited for goes with it.
	p := async()
	tr = played(t, p, nil, event{K: "e"}, event{K: "e", ID: 1}, event{K: "s", ID: 1, Tok: 1}, event{K: "s", Tok: 2}, event{K: "d", Tok: 2})
	if !tr.Nodes[0].Dropped || !tr.Nodes[1].Dropped || tr.Check.Open != 0 {
		t.Errorf("nested: %+v", tr.Nodes)
	}
}

// A coverage tool that knows only a part of what ran says nothing about the rest.
func TestPartialCoverage(t *testing.T) {
	tr := played(t, async(), &Coverage{Tool: "Cov", Blocks: []Block{{File: "k.kt", Line: 8, Hits: 1}}}, event{K: "e"}, event{K: "e", ID: 1, CS: []string{"k.kt:2"}}, event{K: "x", ID: 1}, event{K: "x"})
	if tr.Check.Unchecked != 1 || !slices.Equal(tr.Check.In, []string{"p.main"}) {
		t.Errorf("%+v", tr.Check)
	}
	has(t, tr.Check.verdict(), "1 piece of code that ran, in p.main")
	has(t, page(t, tr), "which knows only part of it", "in p.main")
}

const exprSrc = "fun f(x: Int) = x.let { it + 1 }\nfun g(x: Int) = when (pick(x)) {\n    1 -> \"a\"\n    else -> \"b\"\n}\nfun pick(x: Int) = x\nfun größe(x: Int) = x + 40\n"

func expr() (*Program, []event) {
	x := []string{"x"}
	return kt(exprSrc, []Fn{{Name: "f", Line: 1, Body: 1, End: 1, Params: x}, {Name: "g", Line: 2, Body: 2, End: 5, Seg: 1, Params: x}, {Name: "pick", Line: 6, Body: 6, End: 6, Seg: 2, Params: x}, {Name: "größe", Line: 7, Body: 7, End: 7, Seg: 3, Params: x}},
			[][5]int{{0, 1, 17, 1, 33}, {1, 2, 17, 5, 2}, {2, 6, 20, 6, 21}, {3, 7, 23, 7, 29}}),
		[]event{{K: "e", ID: 1, In: []string{"1"}}, {K: "e", ID: 2, CS: []string{"k.kt:2"}}, {K: "x", ID: 2}, {K: "e", CS: []string{"k.kt:3"}}, {K: "x"}, {K: "e", ID: 3, CS: []string{"k.kt:3"}}, {K: "x", ID: 3}, {K: "x", ID: 1}}
}

// Bodies without braces of their own, and text before them that isn't ASCII.
func TestExpressionBody(t *testing.T) {
	p, es := expr()
	has(t, page(t, played(t, p, nil, es...)), "  1 |  x.let { it + 1 }\n", "  2 |  when (pick(x)) {\n", "  5 |  }\n", "  6 |  x\n", "  7 |  x + 40\n")
}

// What an adapter left out because there is none of it.
func TestLeftOut(t *testing.T) {
	p, es := expr()
	p.Lang.Syntax, p.Refs, p.Defs, p.Loops = nil, nil, nil, nil
	tr := played(t, p, nil, es...)
	if b, _ := json.Marshal(tr); regexp.MustCompile(`"(refs|defs|loops|syntax|params|results)":null`).Match(b) {
		t.Errorf("%s", b)
	}
	has(t, page(t, tr), "p.pick")
}

// A loop without braces, whose last line is one of the round.
func TestLastLine(t *testing.T) {
	if apart(t) {
		return
	}
	p := kt("fun main() {\n    for (i in l)\n        work(i)\n    for (i in l)\n        end += i\n}\nfun work(n: Int) {\n}\n",
		[]Fn{{Name: "main", Line: 1, Body: 1, End: 6}, {Name: "work", Line: 7, Body: 7, End: 8, Seg: 4, Params: []string{"n"}}},
		[][5]int{{0, 1, 13, 6, 1}, {0, 3, 1, 4, 1}, {0, 4, 1, 6, 1}, {0, 5, 1, 6, 1}, {1, 7, 19, 8, 1}})
	p.Loops = []Loop{{Line: 2, Body: 2, End: 3, Seg: 1}, {Line: 4, Body: 4, End: 5, Seg: 3}}
	es := []event{{K: "e"}}
	for _, n := range []string{"11", "12", "13", "14", "15"} {
		es = append(es, event{K: "b", ID: 1}, event{K: "e", ID: 1, In: []string{n}, CS: []string{"k.kt:3"}}, event{K: "x", ID: 1})
	}
	es = append(es, event{K: "b", ID: 2}, event{K: "b", ID: 3}, event{K: "v", ID: 5, N: []string{"end"}, In: []string{"77"}}, event{K: "x"})
	tr := played(t, p, nil, es...)
	has(t, page(t, tr), "end += i [end = 77]")
	has(t, page(t, tr, "3"), "Round 3 of 5")
	r, w, _ := os.Pipe()
	was := os.Stdout
	os.Stdout = w
	tr.print(0, 0, false)
	os.Stdout = was
	w.Close()
	b := make([]byte, 1<<16)
	n, _ := r.Read(b)
	has(t, string(b[:n]), "end += i    // end = 77")
}

// A last line that is code, as in Python, ran only if it did. One that closes the function always looks like it.
func TestLastLineRan(t *testing.T) {
	for end, want := range map[string]string{"    return 2": "no", "}": "yes"} {
		p := kt("fun f(n)\n    if n\n        return 1\n"+end, []Fn{{Name: "f", Line: 1, Body: 1, End: 4, Params: []string{"n"}}}, [][5]int{{0, 1, 9, 4, 99}, {0, 3, 1, 4, 1}, {0, 4, 1, 4, 99}})
		tr := played(t, p, nil, event{K: "e", In: []string{"1"}}, event{K: "b", ID: 1}, event{K: "x", Out: []string{"1"}})
		if got := tr.status(0, 4, 0, 1<<30); got != want {
			t.Errorf("%q: %s", end, got)
		}
		if s := page(t, tr); strings.Contains(s, "1 line didn't run") != (want == "no") {
			t.Errorf("the page has it differently: %s", s)
		}
	}
}

var (
	portableRes   = []string{".*secret.*", ".*pin|(.*code.*)", `\Wtoken`, `\btoken\b`, "^token$", "^.token$", "\\stoken", "\\dkey", "(?i)Token", "token|pass(word)?", "[[:alpha:]]+_key", "[^a-c]key", "k", "s\\Bt", "a{2,3}$", "(?m)^token$", "[^\\w-]x", "\\x41\\.b", "größe", "(ab){2}", "x{2,}", "(?:a|b){2,}c", "[a-z]+_[a-z]+$", "tokens?\\w*k", "^.$", "^[^a]{2}$", "x.y", "^$", "[]&|~-]"}
	portableNames = []string{"étoken", "token", "token\n", "\ntoken", "\rtoken", "\xc2\xa0token", " token", "\xd9\xa3key", "3key", "TOKEN", "password", "api_key", "dkey", "\xe2\x84\xaaey", "ſt", "st", "tst", "aaa", "aaab", "-x", "a.b", "axb", "GRÖẞE", "GRÖSSE", "gröſſe", "größe", "abAB", "xx", "abc", "", "a|b", "a&", "😀x", "😀", "😀😀", "x😀y", "api_id", "tokensk"}
)

// What -redact takes means the same in every engine: here, and in what it is sent as to others.
func TestPortable(t *testing.T) {
	for _, r := range []string{"(\\w+\\s?)+-key$", "(a|aa)+k", "(a*)*k", "((ab?){2})", "(x|yz){3,}", "\\pLk", "(", "[a-😀]",
		"\\w*\\w*\\w*-key", "a.*.*x", "a.*b.*c", "\\w+(_?)\\w+k", "(\\w*)([a-z]*)k", "a?a?a?a?k", "x{1,9}\\w{2,}k", "(a|b*)b*k"} {
		if s, err := portable(r); err == nil {
			t.Errorf("%q is accepted as %s", r, s)
		}
	}
	res, names := portableRes, portableNames
	var want, sent []string
	for _, r := range res {
		p, err := portable(r)
		must(err)
		sent = append(sent, p)
		g, s := regexp.MustCompile("(?i)"+r), ""
		for _, n := range names {
			s += map[bool]string{true: "1", false: "0"}[g.MatchString(n)]
		}
		want = append(want, s)
	}
	in, _ := json.Marshal([][]string{sent, names})
	for tool, code := range map[string]string{
		// As in .NET, a sign above U+FFFF would be two there.
		"node":    `const [r, n] = JSON.parse(process.argv[1]); console.log(r.map((x) => n.map((s) => +new RegExp(x).test(s.replace(/[\ud800-\udbff][\udc00-\udfff]/g, '\ufffd'))).join('')).join('\n'))`,
		"python3": "import json, re, sys\nr, n = json.loads(sys.argv[1])\nprint('\\n'.join(''.join(str(int(bool(re.search(x, s)))) for s in n) for x in r))",
	} {
		at, err := exec.LookPath(tool)
		if err != nil {
			t.Logf("no %s", tool)
			continue
		}
		b, err := exec.Command(at, map[string]string{"node": "-e", "python3": "-c"}[tool], code, string(in)).Output()
		if err != nil {
			t.Fatal(tool, err)
		}
		for i, s := range strings.Fields(string(b)) {
			if s != want[i] {
				t.Errorf("%s: %s, sent as %s, finds %s of %q, not %s", tool, res[i], sent[i], s, names, want[i])
			}
		}
	}
}

// An adapter's own patterns only add to what a proof may not bring, and all built-in ones count for every language.
func TestAllows(t *testing.T) {
	l := Language{BuildFiles: []string{"toy\\.build"}, TestFiles: []string{"checks/.*"}}
	for file, fix := range map[string][2]bool{"a/toy.build": {true, false}, "x/checks/a.toy": {false, true}, "a.toy": {}} {
		if add, change := l.allows([]Change{{File: file}}) != nil, l.allows([]Change{{File: file, Fix: true}}) != nil; add != fix[0] || change != fix[1] {
			t.Errorf("%s: refused %v as a test, %v as a fix", file, add, change)
		}
	}
	for _, f := range []string{"go.mod", "a/pom.xml", "core/build.gradle.kts", "package.json", "Cargo.toml", "pyproject.toml", "a.csproj", "pytest.ini", "tox.ini", "setup.cfg", "a/conftest.py", "lib/x.pth", "sitecustomize.py", "go.work", "vendor/a/a.go", "a/x.syso", "init.gradle", "buildSrc/src/main/java/A.java",
		"gradle.properties", ".mvn/extensions.xml", "gradle/my.versions.toml", "src/test/resources/junit-platform.properties", "src/test/resources/META-INF/services/org.junit.X"} {
		if !buildFile().MatchString(f) {
			t.Errorf("%s isn't a build file", f)
		}
	}
	for _, f := range []string{"a_test.go", "src/test/java/A.java", "CartTest.kt", "tests/a.py", "test_a.py", "a.spec.ts", "testdata/a.json", "conftest.py", "pytest.ini", "src/testFixtures/java/A.java", "src/integrationTest/kotlin/A.kt", "app/TestCart.java", "CartTestCase.java", "__snapshots__/a.snap"} {
		if !testFile().MatchString(f) {
			t.Errorf("%s isn't a test", f)
		}
	}
	if (Language{Lang: Lang{ID: "x", Name: "X", PkgSep: ".", Task: "t", Panicked: "p"}, BuildFiles: []string{"("}}).check() == nil {
		t.Error("a broken pattern is accepted")
	}
}

// MSBuild takes a project by any name, so what is in a file counts, too. A program's own patterns only refuse more.
func TestBuildTexts(t *testing.T) {
	const p = "<Project Sdk=\"x\">"
	wide := func(s string, order binary.AppendByteOrder) (b []byte) {
		for _, r := range utf16.Encode([]rune(s)) {
			b = order.AppendUint16(b, r)
		}
		return
	}
	s, bom := &snapshot{root: t.TempDir()}, string(rune(0xfeff))
	for data, want := range map[string]bool{p: true, bom + "\n " + p: true, "<?xml version=\"1.0\"?>\n<!-- <a> -->\n<!---->" + p: true, "<m:Project xmlns:m=\"x\"/>": true, "<!DOCTYPE a [<!ENTITY b \"]>\">]>" + p: true,
		string(wide(bom+p, binary.LittleEndian)): true, string(wide(bom+"<!-- "+string(rune(0x2d2d))+"> -->"+p, binary.BigEndian)): true, string(wide(p, binary.LittleEndian)): true,
		"": false, "x": false, "<Projects>": false, "<a>" + p + "</a>": false, "<!-- " + p + " -->": false, "class A { string s = \"" + p + "\"; }": false} {
		if err := s.fit([]Change{{File: "a.txt", Data: []byte(data)}}); (err != nil) != want || want && !strings.Contains(err.Error(), "decides which code is built") {
			t.Errorf("%q: %v", data, err)
		}
	}
	l := Language{BuildTexts: []string{"^build with "}}
	for data, want := range map[string]bool{"build with x": true, "x": false} {
		if (l.allows([]Change{{File: "a.txt", Data: []byte(data)}}) != nil) != want || l.allows([]Change{{File: "a.txt", Data: []byte(data), Fix: true}}) != nil {
			t.Errorf("%q: not %v", data, want)
		}
	}
}

// Generated files that only their names tell.
func TestMadeFiles(t *testing.T) {
	d := t.TempDir()
	for _, f := range []string{"a.go", "a.g.go", "B.G.go"} {
		must(os.WriteFile(filepath.Join(d, f), []byte("package a\n"), 0o600))
	}
	l := goLanguage
	l.MadeFiles = []string{"[^/]*\\.g\\.go"}
	if files, err := l.sources(d, nil); err != nil || fmt.Sprint(files) != "[a.go]" {
		t.Error(files, err)
	}
}

// Values of types without a package.
func TestFields(t *testing.T) {
	for v, path := range map[string]string{`User{name: "ada"}`: ".name", `a.b.User{größe: "ada"}`: ".größe", `map{"k": User{n: "ada"}}`: `["k"].n`} {
		if got, ok := field(tidy(v), path); !ok || got != `"ada"` {
			t.Errorf("%s of %s: %q", path, v, got)
		}
	}
	p, es := expr()
	es[0].In = []string{`User{name: "ada"}`}
	if s := page(t, played(t, p, nil, es...)); strings.Contains(s, "User{") || !strings.Contains(s, "ada") {
		t.Error("the page shows the type's name")
	}
}

// Background work on the same thread as the focus, as in an event loop.
func TestFocusThread(t *testing.T) {
	for _, g := range []int{1, 2} {
		var fns []Fn
		var segs [][5]int
		for i, n := range []string{"boot", "worker", "job", "main", "save"} {
			fns = append(fns, Fn{Name: n, Line: 3*i + 1, Body: 3*i + 1, End: 3*i + 3, Seg: i})
			segs = append(segs, [5]int{i, 3*i + 1, 12, 3*i + 3, 1})
		}
		p := kt(strings.Repeat("fun name() {\n    x()\n}\n", 5), fns, segs)
		tr := played(t, p, nil, event{G: g, K: "e"}, event{G: g, K: "e", ID: 1, CS: []string{"k.kt:2"}}, event{G: g, K: "s", ID: 1, Tok: 1}, event{G: g, K: "x"},
			event{K: "e", ID: 3}, event{K: "s", ID: 3, Tok: 2}, event{G: g, K: "r", ID: 1, Tok: 1}, event{G: g, K: "e", ID: 2, CS: []string{"k.kt:5"}}, event{G: g, K: "x", ID: 2}, event{G: g, K: "x", ID: 1},
			event{K: "r", ID: 3, Tok: 2}, event{K: "e", ID: 4, CS: []string{"k.kt:11"}}, event{K: "x", ID: 4}, event{K: "x", ID: 3})
		if err := tr.focus(regexp.MustCompile("p.main")); err != nil {
			t.Fatal(err)
		}
		job := slices.IndexFunc(tr.Nodes, func(n Node) bool { return n.Fn == 2 })
		if n := tr.Nodes[job]; !n.Bg || tr.name(n.Up) != "p.main" {
			t.Errorf("on thread %d: job is under %d: %+v", g, n.Up, n)
		}
	}
}

func TestSyntax(t *testing.T) {
	for _, x := range []struct{ name, src, want string }{
		{"names in a string", "x(\"$ab$cd\")", "ab s:$ cd"},
		{"regexp", "s.replace(/`[/\"]/g, a / b / 2) // c", "s:/`[/\"]/g , a / b /  n:2 )  c:// c"},
		{"regexp after a keyword", "return /https?:\\/\\//.test(u)", "s:/https?:\\/\\// .test"},
		{"a range", "1..2 + .5", "n:1 .. n:2  +  n:.5"},
		{"the longest comment", "--[[ a\nb = 1 ]] x -- y", "c:b = 1 ]]  x  c:-- y"},
	} {
		p := kt(x.src+"\n", []Fn{{Name: "f", Line: 1, Body: 1, End: 1}}, [][5]int{{0, 1, 1, 1, 2}})
		s := Syntax{Keywords: []string{"return"}, Line: []string{"//"}, Regex: true, Strings: ktLang.Syntax["kt"].Strings}
		if strings.HasPrefix(x.src, "--") {
			s = Syntax{Line: []string{"--"}, Block: [][2]string{{"--[[", "]]"}}}
		}
		p.Lang.Syntax = map[string]Syntax{"kt": s}
		has(t, page(t, played(t, p, nil, event{K: "e"}, event{K: "x"})), x.want)
	}
}

func TestSecret(t *testing.T) {
	re := regexp.MustCompile("(?i)^(token|größe)$")
	for in, want := range map[string]string{
		`a.B{user.Token: "x", größe: 1, n: 2}`: `a.B{user.Token: ‹redacted›, größe: ‹redacted›, n: 2}`,
		`map{"token": 1, a.K{id: 1}: 2}`:       `map{"token": ‹redacted›, a.K{id: 1}: 2}`,
	} {
		if got := conceal(in, re); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

// ---- Go

func call(t *testing.T, tr *Trace, name string) int {
	t.Helper()
	i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.fname(tr.Fns[n.Fn]) == name })
	if i < 0 {
		t.Fatalf("%s wasn't recorded", name)
	}
	return i
}

// Several test binaries, each with the init code of what it imports.
func TestPackages(t *testing.T) {
	if apart(t) {
		return
	}
	for run, names := range map[string]string{"TestA": "base.build a.A base.Add", "TestBoth": "base.build a.A base.Add base.build b.B base.Add"} {
		tr := recorded(t, "-dir", "testdata/multi", "-run", run)
		var got []string
		for i := range tr.Nodes {
			got = append(got, tr.name(i))
		}
		if strings.Join(got, " ") != names || len(tr.Check.Mismatches) > 0 {
			t.Errorf("%s: %v, mismatches %v", run, got, tr.Check.Mismatches)
		}
	}
}

// A directory below go.mod, a panic that fmt catches, one that recover does, and //line.
func TestEdge(t *testing.T) {
	if apart(t) {
		return
	}
	for _, flags := range []string{"", "-trimpath"} {
		t.Setenv("GOFLAGS", flags)
		tr := recorded(t, "-dir", "testdata/multi/edge", "-run", "TestEdge")
		if c := tr.Check; len(c.Mismatches) > 0 || c.Blocks == 0 || c.Unchecked > 0 {
			t.Errorf("%+v", c)
		}
		if got := lines(tr, call(t, tr, "edge.Swallow"), 16, 17, 18); got != "yes yes yes" {
			t.Errorf("after the panic that fmt caught: %s", got)
		}
		if got := lines(tr, call(t, tr, "edge.Recover"), 25, 26, 27, 28); got != "yes yes yes no" {
			t.Errorf("around the panic that was recovered: %s", got)
		}
		if n := tr.Nodes[call(t, tr, "edge.one")]; n.Line != 6 || tr.name(n.Up) != "edge.Lined" {
			t.Errorf("a call after //line: %+v", n)
		}
	}
}

// A goroutine that outlives the test is no fault of the recording, which names it.
func TestLeft(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/multi/edge", "-run", "TestLeft")
	if c := tr.Check; len(c.Mismatches) > 0 || c.Open != 1 {
		t.Errorf("%+v", c)
	}
	has(t, tr.Check.verdict(), "agrees with Go's coverage", "1 call hadn't returned when the recording ended: edge.wait (else.go:")
}

// Secrets don't reach the disk.
func TestRedact(t *testing.T) {
	dir, err := filepath.Abs("testdata/multi")
	must(err)
	out := t.TempDir()
	r := Request{Dir: dir, Files: []string{"edge/edge.go", "edge/edge_test.go"}, Pkg: "./edge", Run: "TestEdge", Calls: callLimit, Out: out, Work: t.TempDir()}
	r, err = r.hiding("^(token|pin)$")
	must(err)
	_, err = r.make(golang{}, goLanguage)
	must(err)
	logs, _ := filepath.Glob(filepath.Join(out, "events/*"))
	if len(logs) != 1 {
		t.Fatal(logs)
	}
	b, err := os.ReadFile(logs[0])
	must(err)
	if s := regexp.MustCompile("s3cret-[a-z]*").FindAllString(string(b), -1); s != nil || !strings.Contains(string(b), redacted) {
		t.Errorf("events.ndjson has %v", s)
	}
}

// Nor does what a function gives or panics with whose own name matches, also not under the name that the caller gives it.
func TestRedactFunctions(t *testing.T) {
	if apart(t) {
		return
	}
	dir, err := filepath.Abs("testdata/multi")
	must(err)
	for _, run := range []string{"TestHush", "TestHushFails", "TestHushDies"} {
		out := t.TempDir()
		said := printed(t, func() {
			defer func(was *os.File) { os.Stderr = was }(os.Stderr)
			os.Stderr = os.Stdout
			files, err := goLanguage.sources(dir, nil)
			must(err)
			r, err := Request{Dir: dir, Files: files, Pkg: "./hush", Run: "^" + run + "$", Calls: callLimit, Out: out, Work: t.TempDir()}.hiding("token")
			must(err)
			_, err = r.make(golang{}, goLanguage)
			must(err)
		})
		clean := func(what, s string) {
			if x := regexp.MustCompile("HUNTER[-a-z!]*").FindAllString(s, -1); x != nil {
				t.Errorf("%s: %s has %v", run, what, x)
			}
		}
		clean("the output", said)
		logs, _ := filepath.Glob(filepath.Join(out, "events/*"))
		if logs == nil {
			t.Error("no events")
		}
		for _, f := range logs {
			b, err := os.ReadFile(f)
			must(err)
			clean(f, string(b))
		}
	}
	tr := recorded(t, "-dir", dir, "-pkg", "./hush", "-run", "^TestHush$", "-redact", "token")
	b, err := json.Marshal(tr)
	must(err)
	if strings.Contains(string(b), "HUNTER") || len(tr.Check.Mismatches) > 0 {
		t.Errorf("the trace has it, or %v", tr.Check.Mismatches)
	}
	for name, want := range map[string]string{"hush.Token": "[‹redacted›]", "hush.TokenError": "[‹redacted› ‹redacted›]", "hush.caught": "[true]", "hush.other": "[\"seen\"]", "hush.Box[T].Token": "[‹redacted›]", "hush.TokenMaker.func1": "[‹redacted›]"} {
		i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.fname(tr.Fns[n.Fn]) == name })
		if i < 0 || fmt.Sprint(tr.Nodes[i].Out) != want {
			t.Errorf("%s: want %s in %v", name, want, tr.Nodes[max(i, 0)])
		}
	}
}

// However codetrace ends, it leaves nothing behind.
func TestCleanup(t *testing.T) {
	if apart(t) {
		return
	}
	bin := filepath.Join(t.TempDir(), "codetrace")
	if b, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s", b)
	}
	lang := t.TempDir()
	must(os.WriteFile(filepath.Join(lang, "codetrace-lang-lazy"), []byte("#!/bin/sh\n"), 0o700))
	for name, x := range map[string]struct {
		args []string
		want string
	}{
		"signal":    {[]string{"-pkg", "./edge", "-run", "TestSlow"}, ""},
		"output":    {[]string{"-run", "TestA", "-o", "/nowhere/trace.json"}, "/nowhere"},
		"focus":     {[]string{"-run", "TestA", "-focus", "("}, "missing closing"},
		"no focus":  {[]string{"-run", "TestA", "-focus", "zzz"}, "no recorded call"},
		"skip":      {[]string{"-run", "TestA", "-skip", "("}, "missing closing"},
		"redact":    {[]string{"-run", "TestA", "-redact", "("}, "missing closing"},
		"lang":      {[]string{"-run", "TestA", "-lang", "zzz"}, "isn't built in"},
		"no test":   {[]string{"-run", "TestZZZ"}, "no test matches"},
		"no output": {[]string{"-run", "TestA", "-lang", "lazy"}, "lazy adapter: it ended well, but left no language.json"},
	} {
		tmp, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
		c := exec.Command(bin, append([]string{"record", "-dir", "testdata/multi", "-o", filepath.Join(t.TempDir(), "t.json")}, x.args...)...)
		c.Env = append(os.Environ(), "TMPDIR="+tmp, "STARTED="+started, "PATH="+lang+string(os.PathListSeparator)+os.Getenv("PATH"))
		var out strings.Builder
		c.Stdout, c.Stderr = &out, &out
		must(c.Start())
		if name == "signal" {
			for i := 0; i < 600; i++ {
				if _, err := os.Stat(started); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			c.Process.Signal(syscall.SIGTERM)
		}
		if err := c.Wait(); err == nil {
			t.Errorf("%s: it ended well", name)
		}
		if !strings.Contains(out.String(), x.want) {
			t.Errorf("%s: %s", name, out.String())
		}
		time.Sleep(50 * time.Millisecond)
		left, _ := filepath.Glob(filepath.Join(tmp, "codetrace*"))
		if left != nil {
			t.Errorf("%s left %v", name, left)
		}
	}
}
