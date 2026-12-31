package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// madeProject writes files to a new folder, and gives the index a place of its own.
func madeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(err)
	for f, s := range files {
		put1(dir, f, s)
	}
	return dir
}
func put1(dir, file, s string) {
	p := filepath.Join(dir, filepath.FromSlash(file))
	must(os.MkdirAll(filepath.Dir(p), 0o700))
	must(os.WriteFile(p, []byte(s), 0o600))
}

// indexed brings the index up to date, and gives it with the tests that ran.
func indexed(t *testing.T, dir string, change func(*Index, *refresh)) (*Index, []string) {
	t.Helper()
	ix, a, unlock := changing(dir, "", false)
	defer unlock()
	o := refresh{timeout: time.Minute, workers: 4, say: t.Logf}
	if change != nil {
		change(ix, &o)
	}
	must(ix.compare(a))
	n, err := ix.refresh(a, o)
	if err != nil {
		t.Fatal(err)
	}
	ix, err = openIndex(dir) // as everybody else sees it
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, id := range n.ran {
		names = append(names, id[strings.LastIndexAny(id, " :.")+1:])
	}
	slices.Sort(names)
	return ix, names
}

// says is what the index knows of a function, with the tests in their order.
func (ix *Index) says(t *testing.T, name string) string {
	t.Helper()
	fns, err := ix.find(name)
	if err != nil {
		return err.Error()
	}
	if len(fns) != 1 {
		t.Fatalf("%s: %d functions", name, len(fns))
	}
	return ix.reach(fns[0]).says(ix)
}
func (r Reach) says(ix *Index) string {
	s := r.State
	for _, h := range r.Hits {
		n := "?"
		if h.Test >= 0 {
			n = ix.Tests[h.Test].Name
			n = n[strings.LastIndexAny(n, ":.")+1:]
		}
		s += " " + n
		if h.Of > 0 {
			s += fmt.Sprintf(" %d/%d", h.Ran, h.Of)
		}
		if h.Old {
			s += " old"
		}
	}
	return s
}

var libraryFiles = map[string]string{
	"go.mod": "module library\n\ngo 1.25\n",
	"base/base.go": `// Package base runs code before any test does.
package base

var Table = build()

func build() int { return start(1) }

func start(n int) int {
	if n > 5 {
		return 5
	}
	return n
}

func init() { Table++ }

func init() { Table-- }

func Empty() {}
`,
	"loan/loan.go": `package loan

import (
	"errors"

	"library/base"
)

type Desk struct{ out map[string]int }

func (d *Desk) Lend(title string, days int) error {
	if days > 30 {
		return errors.New("too long")
	} else if days == 0 {
		days = 14
	}
	// each title once
	if _, ok := d.out[title]; ok {
		return errors.New("it's lent")
	}
	d.set(title, days*base.Table)
	return nil
}

func (d *Desk) set(title string, days int) {
	func() {
		if d.out == nil {
			d.out = map[string]int{}
		}
	}()
	d.out[title] = days
}

func (d *Desk) Lost(title string) bool {
	_, ok := d.out[title]
	return !ok
}

func Quit() { panic("bye") }
`,
	"loan/loan_test.go": `package loan

import (
	"os"
	"testing"
)

func TestLends(t *testing.T) {
	d := &Desk{}
	if d.Lend("Emma", 0) != nil || d.Lend("Emma", 1) == nil {
		t.Fatal("wrong")
	}
}

func TestTooLong(t *testing.T) {
	t.Parallel()
	if (&Desk{}).Lend("Emma", 31) == nil {
		t.Fatal("wrong")
	}
}

func TestReads(t *testing.T) {
	b, err := os.ReadFile("testdata/title")
	if err != nil {
		t.Fatal(err)
	}
	if (&Desk{}).Lend(string(b)+os.Getenv("LIBRARY_TITLE"), 2) != nil {
		t.Fatal("wrong")
	}
}

func TestFails(t *testing.T) {
	(&Desk{}).set("Emma", 1)
	t.Fatal("as it should")
}
`,
	"loan/testdata/title": "Emma",
	"desk/desk.go": `package desk

import "library/base"

var opened int

func Open() { base.Empty(); opened++ }

func Close() { opened-- }

func Ring() int { return opened }

func Later() int { return 1 }
`,
	"desk/desk_test.go": `package desk

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	Open()
	code := m.Run()
	Close()
	os.Exit(code)
}

func TestRings(t *testing.T) { Ring() }

func TestOpensAgain(t *testing.T) { Open() }

func TestLater(t *testing.T) {
	t.Skip("not yet")
	Later()
}

func ExampleRing() {
	fmt.Println(Ring())
	// Output: 1
}

func ExampleLater() { Later() }
`,
	"odd/odd.go": `package odd

import "math/rand/v2"

func init() {
	for range 1 + rand.IntN(1<<20) {
		step()
	}
}

func step() {}

func Odd() {}
`,
	"odd/odd_test.go": "package odd\n\nimport \"testing\"\n\nfunc TestOdd(t *testing.T) { Odd() }\n",
	"alone/alone.go":  "package alone\n\nfunc Alone() int { return 1 }\n",
}

// What a Go test reaches is what it runs itself: not what runs before it, and never a guess where the coverage is missing.
func TestIndexGo(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, libraryFiles)
	ix, ran := indexed(t, dir, nil)
	if want := []string{"ExampleRing", "TestFails", "TestLater", "TestLends", "TestOdd", "TestOpensAgain", "TestReads", "TestRings", "TestTooLong"}; !slices.Equal(ran, want) {
		t.Errorf("%v ran", ran)
	}
	for name, want := range map[string]string{
		"base.build":            atStart,
		"base.start":            atStart,
		"base.init":             "library", // see below
		"base.Empty":            "reached TestOpensAgain 1/1",
		"desk.Open":             "reached TestOpensAgain 1/1",
		"desk.Close":            atStart,
		"desk.Ring":             "reached TestRings 1/1 ExampleRing 1/1",
		"desk.Later":            unreached,
		"alone.Alone":           unreached,
		"loan.Desk.Lend":        "reached TestLends 6/7 TestReads 4/7 TestTooLong 2/7",
		"loan.Desk.set":         "reached TestLends 2/2 TestReads 2/2 TestFails 2/2",
		"loan.Desk.set.func1":   "reached TestLends 2/2 TestReads 2/2 TestFails 2/2",
		"library/loan.Desk.set": "reached TestLends 2/2 TestReads 2/2 TestFails 2/2",
		"loan/loan.go:34":       unreached,
		"loan.Quit":             unreached,
		"odd.Odd":               "reached TestOdd 1/1",
		"odd.step":              unknown, // before the test, and nobody can say whether the test did it, too
	} {
		if name == "base.init" { // there are two
			if fns, err := ix.find(name); err != nil || len(fns) != 2 || ix.reach(fns[0]).State != atStart || ix.reach(fns[1]).State != atStart {
				t.Errorf("init: %v %v", fns, err)
			}
		} else if s := ix.says(t, name); s != want {
			t.Errorf("%s: %s, want %s", name, s, want)
		}
	}
	for line, want := range map[int]string{
		9:  unknown, // a type, outside of functions
		11: "reached TestLends TestReads TestTooLong",
		12: "reached TestLends TestReads TestTooLong",
		13: "reached TestTooLong",
		14: "reached TestLends TestReads",
		15: "reached TestLends",
		16: noCode,
		17: noCode,
		19: "reached TestLends",
		22: "reached TestLends TestReads",
		36: unreached,
		99: unknown,
	} {
		r := ix.line("loan/loan.go", line)
		for i := range r.Hits {
			r.Hits[i].Of = 0
		}
		if s := r.says(ix); s != want {
			t.Errorf("line %d: %s (%s), want %s", line, s, r.Why, want)
		}
	}
	if r := ix.reach(must1(ix.find("desk.Later"))[0]); !strings.Contains(r.Why, "TestLater") {
		t.Errorf("nothing says that a test was skipped: %q", r.Why)
	}
	var states []string
	for _, r := range ix.pieces(must1(ix.find("Desk.Lend"))[0]) {
		states = append(states, r.State)
	}
	if slices.Contains(states, unreached) || len(states) != 7 {
		t.Errorf("the pieces of Lend: %v", states)
	}
	if f := ix.Tests[ix.test("./loan TestFails")]; f.Result != "failed" || !strings.Contains(f.Why, "as it should") {
		t.Errorf("TestFails: %+v", f)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 6 {
		t.Errorf("the project has %v", left)
	}

	// A test that takes its program with it, one that hangs, and a package that doesn't build.
	put1(dir, "desk/quit_test.go", "package desk\n\nimport (\n\t\"syscall\"\n\t\"testing\"\n)\n\nfunc TestQuits(t *testing.T) {\n\tLater()\n\tsyscall.Exit(3)\n}\n")
	put1(dir, "alone/alone_test.go", "package alone\n\nimport \"testing\"\n\nfunc TestAlone(t *testing.T) { Alone(1) }\n")
	ix, _ = indexed(t, dir, nil)
	for _, name := range []string{"desk.Later", "alone.Alone", "loan.Quit"} {
		if s := ix.says(t, name); s != unknown {
			t.Errorf("%s with tests that can't tell: %s", name, s)
		}
	}
	if s := ix.says(t, "desk.Ring"); s != "reached TestRings 1/1 ExampleRing 1/1" {
		t.Errorf("Ring: %s", s)
	}
	if g := ix.Groups["library/alone"]; g == nil || !strings.Contains(g.Why, "too many arguments") {
		t.Errorf("alone: %+v", g)
	}
	if q := ix.Tests[ix.test("./desk TestQuits")]; q.Told || q.State != fresh || q.Result != "failed" {
		t.Errorf("TestQuits: %+v", q)
	}
}

func must1[T any](x T, err error) T {
	must(err)
	return x
}

// Only what a change can have to do with runs again, and until then nobody says that it's still so.
func TestIndexStale(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, libraryFiles)
	indexed(t, dir, nil)
	loan, tests := libraryFiles["loan/loan.go"], libraryFiles["loan/loan_test.go"]
	all := []string{"ExampleRing", "TestFails", "TestLater", "TestLends", "TestOdd", "TestOpensAgain", "TestReads", "TestRings", "TestTooLong"}
	withBase := slices.DeleteFunc(slices.Clone(all), func(s string) bool { return s == "TestOdd" })
	inLoan := []string{"TestFails", "TestLends", "TestReads", "TestTooLong"}
	for _, c := range []struct {
		what, file, text string
		want             []string
		before           map[string]string // what is known until the tests ran again
	}{
		{"nothing", "loan/loan.go", loan, nil, map[string]string{"Desk.set": "reached TestLends 2/2 TestReads 2/2 TestFails 2/2"}},
		{"a comment and a new line", "loan/loan.go", strings.Replace(loan, "	// each", "	// a\n	// each", 1), nil, map[string]string{"loan/loan.go:20": "reached TestLends 6/7 TestReads 4/7 TestTooLong 2/7"}},
		{"code that no test reaches", "loan/loan.go", strings.Replace(loan, "return !ok", "return ok == false", 1), nil, map[string]string{"Desk.Lost": unreached}},
		{"code that some reach", "loan/loan.go", strings.Replace(loan, "days*base.Table)\n", "days+base.Table)\n", 1), []string{"TestLends", "TestReads", "TestTooLong"},
			map[string]string{"Desk.Lend": "unknown TestTooLong old TestLends old TestReads old", "Desk.set": "reached TestFails 2/2 TestLends 2/2 old TestReads 2/2 old", "Desk.Lost": unknown}},
		{"a literal", "loan/loan.go", strings.Replace(loan, "d.out == nil", "nil == d.out", 1), []string{"TestFails", "TestLends", "TestReads", "TestTooLong"}, nil}, // with Lend as it was before
		{"what is outside of functions", "loan/loan.go", strings.Replace(loan, "type Desk struct{ ", "type Desk struct{ n int; ", 1), inLoan, nil},
		{"back to the start", "loan/loan.go", loan, inLoan, nil},
		{"one test", "loan/loan_test.go", strings.Replace(tests, `"Emma", 31`, `"Emma", 32`, 1), []string{"TestTooLong"}, nil},
		{"a new test", "loan/loan_test.go", tests + "\nfunc TestNew(t *testing.T) { (&Desk{}).Lost(\"a\") }\n", []string{"TestNew", "TestTooLong"}, map[string]string{"Desk.Lost": unknown}},
		{"a helper of the tests", "loan/loan_test.go", tests + "\nfunc help() {}\n", inLoan, nil},
		{"a file that a test reads", "loan/testdata/title", "Persuasion", []string{"TestReads"}, map[string]string{"Desk.set": "reached TestLends 2/2 TestFails 2/2 TestReads 2/2 old"}},
		{"what runs before all tests", "base/base.go", strings.Replace(libraryFiles["base/base.go"], "n > 5", "n > 6", 1), withBase, map[string]string{"desk.Ring": "unknown TestRings 1/1 old ExampleRing 1/1 old"}},
		{"the module", "go.mod", "module library\n\ngo 1.24\n", all, nil},
	} {
		put1(dir, c.file, c.text)
		ix, err := openIndex(dir)
		must(err)
		for name, want := range c.before {
			if s := ix.says(t, name); s != want {
				t.Errorf("%s: %s is %s, want %s", c.what, name, s, want)
			}
		}
		if _, ran := indexed(t, dir, nil); !slices.Equal(ran, c.want) {
			t.Errorf("after a change of %s ran %v, want %v", c.what, ran, c.want)
		}
	}
	t.Setenv("LIBRARY_TITLE", "2")
	if _, ran := indexed(t, dir, nil); !slices.Equal(ran, []string{"TestReads"}) {
		t.Errorf("after a change of a variable ran %v", ran)
	}
	if _, ran := indexed(t, dir, func(_ *Index, o *refresh) { o.failed = true }); !slices.Equal(ran, []string{"TestFails", "TestLater"}) {
		t.Errorf("with -failed ran %v", ran)
	}
	ix, ran := indexed(t, dir, func(ix *Index, o *refresh) {
		ix.Options.Short = true
		o.in = func(t IndexTest) bool { return t.Pkg == "./desk" }
	})
	if !slices.Equal(ran, []string{"ExampleRing", "TestLater", "TestOpensAgain", "TestRings"}) || ix.says(t, "alone.Alone") != unknown {
		t.Errorf("with -short and -pkg ran %v, and Alone is %s", ran, ix.says(t, "alone.Alone"))
	}
}

// What the coverage says of a test is what a recording of it has.
func TestIndexAgrees(t *testing.T) {
	if apart(t) {
		return
	}
	for _, name := range []string{"multi", "flow"} {
		dir := madeProject(t, nil)
		must(os.CopyFS(dir, os.DirFS(filepath.Join("testdata", name))))
		ix, _ := indexed(t, dir, func(_ *Index, o *refresh) {
			o.in = func(t IndexTest) bool { return t.Name != "TestSlow" } // it waits for a minute
		})
		if len(ix.Tests) == 0 {
			t.Fatalf("%s has no tests", name)
		}
		for i, x := range ix.Tests {
			if !x.Told || x.Result != "passed" {
				t.Logf("%s: %s %s", x.ID, x.Result, x.Why)
				continue
			}
			run, pkg := ix.runs(i)
			tr := capture(take{dir: dir, run: run, pkg: pkg, timeout: time.Minute})
			has, says := map[string]bool{}, map[string]bool{}
			for _, f := range tr.digest().Fns {
				if ix.Files[f.File].Why == "" {
					has[f.Key] = true
				}
			}
			ks := ix.keys()
			for _, p := range slices.Concat(x.Ran, ix.Groups[x.Group].Start) {
				says[ks[p[0]]] = true
			}
			for _, p := range x.Maybe {
				delete(has, ks[p[0]])
				delete(says, ks[p[0]])
			}
			if !maps.Equal(has, says) {
				t.Errorf("%s %s: recorded %v\nindexed %v", name, x.ID, slices.Sorted(maps.Keys(has)), slices.Sorted(maps.Keys(says)))
			}
		}
	}
}

// A call from one function to another is only shown where a recording has it.
func TestIndexEdges(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, libraryFiles)
	ix, _ := indexed(t, dir, nil)
	if len(ix.edges()) > 0 {
		t.Error("there are edges without a recording")
	}
	out := filepath.Join(t.TempDir(), "trace.json")
	record([]string{"-dir", dir, "-run", "TestLends", "-pkg", "./loan", "-o", out})
	s := printed(t, func() { indexAdd([]string{"-dir", dir, out}) })
	if !strings.Contains(s, "./loan TestLends") {
		t.Errorf("add said %s", s)
	}
	indexAdd([]string{"-dir", dir, out}) // again changes nothing
	must(os.Remove(out))
	ix, err := openIndex(dir)
	must(err)
	list := func() (l []string) {
		for _, e := range ix.edges() {
			from := "outside"
			if e.From >= 0 {
				from = ix.fname(e.From)
			}
			l = append(l, fmt.Sprintf("%s>%s:%d×%d old=%v", from, ix.fname(e.To), e.Seen[0].Line, e.Seen[0].N, e.Seen[0].Old))
		}
		return
	}
	want := []string{"outside>loan.Desk.Lend:0×2 old=false", "loan.Desk.Lend>loan.Desk.set:21×1 old=false", "loan.Desk.set>loan.Desk.set.func1:30×1 old=false"}
	l := slices.DeleteFunc(list(), func(s string) bool { return strings.Contains(s, "base.") })
	if !slices.Equal(l, want) {
		t.Errorf("edges %v", l)
	}
	if len(ix.Recordings) != 1 || len(ix.packageEdges()) != 0 {
		t.Errorf("%d recordings, edges between packages %v", len(ix.Recordings), ix.packageEdges())
	}
	// Each names the call that proves it.
	tr, err := ix.trace(0)
	must(err)
	for _, e := range ix.edges() {
		for _, p := range e.Seen {
			n := tr.Nodes[p.Call]
			if tr.fname(tr.Fns[n.Fn]) != ix.fname(e.To) || e.From >= 0 && tr.name(n.Up) != ix.fname(e.From) || n.Line != p.Line {
				t.Errorf("%+v isn't in the recording", p)
			}
		}
	}
	lend := must1(ix.find("Desk.Lend"))[0]
	if s := ix.recordingsOf(lend); len(s) != 1 || s[0].Calls != 2 || s[0].Old || tr.Nodes[s[0].First].Fn != s[0].Fn {
		t.Errorf("recordings of Lend: %+v", s)
	}
	if h := ix.reach(lend).Hits; h[0].Recording != 0 || h[1].Recording != -1 {
		t.Errorf("hits of Lend: %+v", h)
	}
	put1(dir, "loan/loan.go", strings.Replace(libraryFiles["loan/loan.go"], "d.out[title] = days", "d.out[title] = days + 0", 1))
	if ix, err = openIndex(dir); err != nil {
		t.Fatal(err)
	}
	if l := list(); slices.Contains(l, want[1]) || !slices.Contains(l, strings.Replace(want[1], "false", "true", 1)) || !slices.Contains(l, want[0]) {
		t.Errorf("edges after a change of set: %v", l)
	}
	if !slices.Equal(ix.Recordings[0].Changed, []string{"loan/loan.go"}) {
		t.Errorf("changed: %v", ix.Recordings[0].Changed)
	}
}

// Calls that were only counted are an edge, too, and one that was placed by time isn't.
// A Go recording doesn't have its test, and none has what is outside of functions. That this changed is known all the same.
func TestIndexSince(t *testing.T) {
	if apart(t) {
		return
	}
	test := "package jar\n\nimport \"testing\"\n\nfunc TestFills(t *testing.T) { help(1) }\n\nfunc TestOther(t *testing.T) {}\n\nfunc help(n int) { Fill(n) }\n"
	code := "package jar\n\nconst size = 3\n\nfunc Fill(n int) int { return min(n, size) }\n"
	dir := madeProject(t, map[string]string{"go.mod": "module jar\n\ngo 1.25\n", "jar.go": code, "jar_test.go": test})
	indexRecord([]string{"-dir", dir, "-run", "TestFills", "-pkg", "."})
	say := func() string {
		r := must1(openIndex(dir)).Recordings[0]
		return fmt.Sprint(struct{ Known, Test, With bool }{r.Since.Known, r.Since.Test, r.Since.With}, r.Changed)
	}
	if s := say(); s != "{true false false} []" {
		t.Error("at once:", s)
	}
	for _, x := range [][3]string{
		{"jar_test.go", strings.Replace(test, "TestOther(t *testing.T) {}", "TestOther(t *testing.T) { t.Log() }", 1), "{true false false} []"},
		{"jar_test.go", strings.Replace(test, "help(1)", "help(2)", 1), "{true true false} []"},
		{"jar_test.go", strings.Replace(test, "Fill(n) }", "Fill(n + 1) }", 1), "{true false true} []"},
		{"jar.go", strings.Replace(code, "size = 3", "size = 4", 1), "{true false true} [jar.go]"},
	} {
		put1(dir, "jar_test.go", test)
		put1(dir, "jar.go", code)
		put1(dir, x[0], x[1])
		if s := say(); s != x[2] {
			t.Errorf("%s: %s, want %s", x[1], s, x[2])
		}
	}
	put1(dir, "jar.go", code)
	ix := must1(openIndex(dir))
	indexAdd([]string{"-dir", dir, must1(ix.recording(0))})
	if s := say(); s != "{true false false} []" {
		t.Error("the same again:", s)
	}
	tr := must1(ix.trace(0))
	tr.Date = "2020-01-01 10:00"
	out := filepath.Join(t.TempDir(), "trace.json")
	tr.save(out)
	indexAdd([]string{"-dir", dir, out})
	if s := say(); s != "{false false false} []" {
		t.Error("nobody knows what the test was then:", s)
	}
	ix = must1(openIndex(dir))
	ix.Options.Skip = "jar.go"
	must(ix.save())
	if s := say(); s != "{false false false} []" {
		t.Error("left out isn't changed:", s)
	}
}

func TestDigest(t *testing.T) {
	tr := calling(&Trace{Lang: goLanguage.Lang}, 3)
	tr.Fns = append(tr.Fns, Fn{Name: "g", File: "f.go", Line: 1, End: 1}, Fn{Name: "h", File: "f.go", Line: 1, End: 1})
	tr.Nodes[1] = Node{Up: 0, Fn: 1, Line: 1, Rest: []Rest{{Fn: 2, By: -1, Line: 1, N: 7}, {Fn: 0, By: 2, N: 2}}}
	tr.Nodes[2] = Node{Up: 0, Fn: 2, Bg: true}
	r := tr.digest()
	want := []recordedEdge{{From: -1, To: 0, N: 1}, {From: 0, To: 1, Call: 1, Line: 1, N: 1}, {From: 1, To: 2, Call: 1, Line: 1, Counted: true, N: 7}, {From: 2, To: 0, Call: 1, Counted: true, N: 2}}
	if !slices.Equal(r.Edges, want) {
		t.Errorf("%+v", r.Edges)
	}
	if h := r.Fns[2]; h.Calls != 1 || h.Counted != 7 {
		t.Errorf("%+v", h)
	}
}

// Of a language whose tests can't be measured the index says what recordings show, and that the rest is unknown.
func TestIndexRecordingsOnly(t *testing.T) {
	if apart(t) {
		return
	}
	ix := &Index{Version: indexVersion, Dir: madeProject(t, map[string]string{"a.kt": "fun f() {\n}\n"}), Groups: map[string]*TestGroup{}}
	must(ix.compare(jvm{}))
	if _, err := ix.refresh(jvm{}, refresh{}); err == nil || !strings.Contains(err.Error(), "can't measure") {
		t.Errorf("a refresh gave %v", err)
	}
	if _, err := ix.find("f"); err == nil || !strings.Contains(err.Error(), "only those of its recordings") {
		t.Errorf("find gave %v", err)
	}
	if ix.testOf("ATest.f", "") != "ATest.f" {
		t.Error("the test of a recording isn't what was asked for")
	}
	tr := &Trace{Version: version, Root: ix.Dir, Lang: jvmLang(), Files: map[string]string{"a.kt": ix.text["a.kt"]}, Fns: []Fn{{Name: "f", File: "a.kt", Line: 1, Body: 1, End: 2}, {Name: "g", File: "a.kt", Line: 1, End: 1}}, Nodes: []Node{{Up: -1}}}
	_, err := ix.keepRecording(tr, "ATest.f", true)
	must(err)
	if ix, err = openIndex(ix.Dir); err != nil {
		t.Fatal(err)
	}
	r := ix.reach(must1(ix.find("f"))[0])
	if r.State != reached || len(r.Hits) != 1 || r.Hits[0].Recording != 0 || len(ix.Fns) != 1 {
		t.Errorf("%+v", r)
	}
	if r := ix.line("a.kt", 1); r.State == unreached {
		t.Errorf("line 1: %+v", r)
	}
	put1(ix.Dir, "a.kt", "\nfun f() {\n}\n")
	ix, err = openIndex(ix.Dir)
	must(err)
	if r := ix.reach(must1(ix.find("f"))[0]); r.State != unknown || !r.Hits[0].Old {
		t.Errorf("after a change: %+v", r)
	}

	// The same for a language that isn't built in.
	toy(t)
	s := printed(t, func() {
		indexCommand([]string{"record", "-lang", "toy", "-dir", "testdata/toy/project", "-run", "main"})
		indexCommand([]string{"status", "-dir", "testdata/toy/project"})
	})
	if !strings.Contains(s, "only what recordings show") || !strings.Contains(s, "1 recording, with calls between ") || strings.Contains(s, "between 0") {
		t.Errorf("the toy: %s", s)
	}
}

func jvmLang() Lang { l, _ := jvm{}.language(); return l.Lang }

// What a Python test reaches: a process for each, and nothing of what an import runs.
func TestIndexPython(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-shop", false)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	dir = must1(realDir(dir))
	ix, ran := indexed(t, dir, nil)
	all := []string{"test_fails", "test_gives_back", "test_pays"}
	if !slices.Equal(ran, all) {
		t.Fatalf("%v ran", ran)
	}
	place := "Checkout.place"
	if s := ix.says(t, place); s != "reached test_pays 11/16 test_gives_back 9/16 test_fails 9/16" {
		t.Errorf("place: %s", s)
	}
	if s := ix.says(t, "Stock.empty"); s != unreached {
		t.Errorf("empty: %s", s)
	}
	for i, x := range ix.Tests {
		run, pkg := ix.runs(i)
		tr := capture(take{dir: dir, run: run, pkg: pkg, timeout: time.Minute})
		var has, says []string
		for _, f := range tr.digest().Fns {
			has = append(has, f.Key)
		}
		ks := ix.keys()
		for _, p := range x.Ran {
			says = append(says, ks[p[0]])
		}
		slices.Sort(has)
		slices.Sort(says)
		if !slices.Equal(has, says) {
			t.Errorf("%s: recorded %v\nindexed %v", x.ID, has, says)
		}
	}
	stock := string(must1(os.ReadFile(filepath.Join(dir, "src/shop/stock.py"))))
	tests := string(must1(os.ReadFile(filepath.Join(dir, "tests/test_checkout.py"))))
	for _, c := range []struct {
		what, file, text string
		want             []string
	}{
		{"nothing", "src/shop/stock.py", stock, nil},
		{"a comment", "src/shop/stock.py", "# more\n" + stock, nil},
		{"what is outside of functions", "src/shop/stock.py", stock + "\nLIMIT = 3\n", all},
		{"a generated file", "src/shop/made.py", "# made by hand, do not edit\nLIMIT = 3\n", all},
		{"a change in it", "src/shop/made.py", "# made by hand, do not edit\nLIMIT = 4\n", all},
		{"a new test", "tests/test_checkout.py", strings.Replace(tests, "    def test_pays(", "    def test_new(self):\n        pass\n\n    def test_pays(", 1), []string{"test_new"}},
	} {
		put1(dir, c.file, c.text)
		if _, ran := indexed(t, dir, nil); !slices.Equal(ran, c.want) {
			t.Errorf("after a change of %s ran %v, want %v", c.what, ran, c.want)
		}
	}
}

// With pytest a test counts once for all its parameters, with its fixtures, and one that was skipped ran nothing.
func TestIndexPytest(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-pytest", true)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	dir = must1(realDir(dir))
	ix, _ := indexed(t, dir, nil)
	i := ix.test("tests/test_cart.py::test_adds")
	if i < 0 || ix.Tests[i].Result != "passed" || !ix.Tests[i].Told {
		t.Fatalf("%d of %+v", i, ix.Tests)
	}
	if s := ix.says(t, "test_cart.cart"); !strings.HasPrefix(s, reached) && !strings.Contains(s, "no function") {
		t.Errorf("the fixture: %s", s)
	}
	if s := ix.says(t, "Cart.add"); !strings.Contains(s, "test_adds") || !strings.Contains(s, "test_refuses") || strings.Contains(s, "test_env") {
		t.Errorf("add: %s", s)
	}
	if x := ix.Tests[ix.test("tests/test_cart.py::TestLimits::test_later")]; x.Result != "skipped" {
		t.Errorf("test_later: %+v", x)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*cache*")); left != nil {
		t.Errorf("it left %v", left)
	}
}

// The commands, on the example.
func TestIndexCommands(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, nil)
	must(os.CopyFS(dir, os.DirFS("../shop")))
	s := printed(t, func() {
		indexCommand([]string{"-dir", dir})
		find([]string{"Store.Reserve", "-dir", dir, "-record"})
		find([]string{"stock/stock.go:21", "-dir", dir})
		indexCommand([]string{"status", "-dir", dir})
	})
	for _, want := range []string{"1 test run, 0 up to date", "25 functions: 22 reached by a test", "by none: ", "stock.Store.Reserve (stock/stock.go:21): reached by 1 test\n", "./api TestCreateOrder: runs 3 of its 4 pieces, 22 functions in all",
		"codetrace record -run '^TestCreateOrder$' -pkg ./api", "0 mismatches ->", "recorded: codetrace show -t ", "1 recording, with calls between "} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	home := must1(indexHome(dir))
	shelf := (&server{here: dir, places: []string{home}, files: map[string]*chat{}, known: map[string]glanced{}, reads: map[string]*reading{}}).list()
	if len(shelf.Cards) != 1 || shelf.Cards[0].Bad != "" || shelf.Cards[0].Closed != "" || shelf.Cards[0].Calls == 0 {
		t.Errorf("serve lists %+v", shelf.Cards)
	}
	if s := printed(t, func() { indexCommand([]string{"remove", "-dir", dir}) }); !strings.Contains(s, home) || exists(home, "index.json") {
		t.Errorf("remove said %s", s)
	}
}
