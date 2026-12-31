package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The jobs run in goroutines, in the order that MILL_ORDER says.
var mixFiles = map[string]string{
	"go.mod": "module mill\n\ngo 1.25\n",
	"mill/a.go": `package mill

// Job is some work for later.
func Job(n int, out *int) func() {
	return func() {
		g := Grind(n)
		knock()
		*out += g
	}
}

func Grind(n int) int {
	if n > 4 {
		return n * 3
	}
	return n * 2
}

func knock() {
	bell++
}

var bell int

func Stamp(at int64) int64 {
	return at + 1
}
`,
	"mill/a_test.go": `package mill

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestMix(t *testing.T) {
	sum, last := 0, make(chan bool, 1)
	jobs := map[string]func(){"1": Job(1, &sum), "2": Job(2, &sum), "5": Job(5, &sum)}
	last <- true
	for _, n := range strings.Fields(os.Getenv("MILL_ORDER")) {
		before, done := last, make(chan bool, 1)
		go func() {
			<-before
			jobs[n]()
			done <- true
		}()
		last = done
	}
	if <-last; sum != 21 {
		t.Fatal(sum)
	}
	Stamp(time.Now().UnixNano())
}
`,
	"mill/b_test.go": `package mill

import "testing"

// Two that nothing tells apart.
func TestTwins(t *testing.T) {
	out := 0
	Job(2, &out)()
	done := make(chan bool)
	for range 2 {
		go func() { Grind(3); done <- true }()
		<-done
	}
}
`,
	"docs/path.json":  `{"path":1,"title":"The mill","dir":"..","stops":[{"run":"^TestMix$","pkg":"./mill","notes":"s/mix.json","title":"Mixing","teaches":"The order.","why":"It is all there is."}]}`,
	"docs/twins.json": `{"path":1,"title":"The mill","dir":"..","stops":[{"run":"^TestTwins$","pkg":"./mill","notes":"s/twins.json","title":"Twins","teaches":"Nothing.","why":"They are alike."}]}`,
}

// mill is a project whose test is recorded with the goroutines in an order.
type mill struct {
	t         *testing.T
	dir, file string
}

func newMill(t *testing.T) mill {
	dir := madeProject(t, mixFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	return mill{t, dir, filepath.Join(dir, "docs", "path.json")}
}

// record gives what path record says, and the recording with its story.
func (m mill) record(order string, args ...string) (string, *Trace) {
	m.t.Helper()
	m.t.Setenv("MILL_ORDER", order)
	said := printed(m.t, func() { recordPath(append(args, m.file)) })
	return said, must1(must1(openIndex(m.dir)).trace(0))
}

// write puts the story there, with the numbers of a recording.
func (m mill) write(tr *Trace) {
	five, two := m.call(tr, "mill.Grind", "5", 0), m.call(tr, "mill.Grind", "2", 0)
	put1(m.dir, "docs/s/mix.json", fmt.Sprintf(`{"summary":{"text":"Two became {r}.","evidence":[{"as":"r","call":%d,"name":"return","value":"4"}]},
"notes":[{"call":%d,"line":14,"kind":"why","text":"It is large."}],
"story":[
{"title":"A goroutine","text":"This one has {n}.","show":[{"call":%d,"from":5,"to":6}],"evidence":[{"call":%d,"name":"n","value":"5"}]},
{"title":"A small one","text":"It is doubled.","show":[{"call":%d,"from":16,"to":16,"mark":[16]}],"evidence":[{"call":%d,"check":"ran","line":16}]}]}`, two, five, tr.Nodes[five].Up, five, two, two))
}

// right tells whether the notes of a recording are about the calls that write means.
func (m mill) right(tr *Trace) {
	m.t.Helper()
	five, two := m.call(tr, "mill.Grind", "5", 0), m.call(tr, "mill.Grind", "2", 0)
	n := tr.Notes
	if n.Summary == nil || len(n.List) != 1 || len(n.Story) != 2 {
		m.t.Fatalf("%+v", n)
	}
	got := []int{n.Summary.Evidence[0].Call, n.List[0].Call, n.Story[0].Show[0].Call, n.Story[0].Evidence[0].Call, n.Story[1].Show[0].Call}
	if want := []int{two, five, tr.Nodes[five].Up, five, two}; !slices.Equal(got, want) {
		m.t.Errorf("calls %v, not %v", got, want)
	}
}

// aside is the number of recordings that were set aside.
func (m mill) aside() int {
	l, _ := filepath.Glob(filepath.Join(must1(indexHome(must1(realDir(m.dir)))), earlierFolder, "*.json"))
	return len(l)
}
func (m mill) state() StopReport { return must1(must1(loadPath(m.file)).report()).Stops[0] }
func (m mill) read(file string) string {
	b, _ := os.ReadFile(filepath.Join(m.dir, "docs", "s", file))
	return string(b)
}

// call finds a call by its name and its arguments, or the one that made that.
func (m mill) call(tr *Trace, name, args string, up int) int {
	m.t.Helper()
	i := slices.IndexFunc(tr.Nodes, func(n Node) bool {
		return tr.fname(tr.Fns[n.Fn]) == name && strings.Join(n.In, ", ") == args
	})
	for ; i >= 0 && up > 0; up-- {
		i = tr.Nodes[i].Up
	}
	if i < 0 {
		m.t.Fatalf("no %s(%s)", name, args)
	}
	return i
}

// A story that holds isn't lost to a recording that only numbers its calls differently.
func TestPathKeeps(t *testing.T) {
	if apart(t) {
		return
	}
	m := newMill(t)
	_, tr := m.record("1 2 5")
	m.write(tr)
	_, first := m.record("1 2 5")
	m.right(first)
	stays := func(when, said string, tr *Trace) {
		t.Helper()
		m.right(tr)
		if tr.Nodes[m.call(tr, "mill.Grind", "5", 0)].At != first.Nodes[m.call(first, "mill.Grind", "5", 0)].At || callsSum(tr) != callsSum(first) {
			t.Errorf("%s: it isn't the recording of before", when)
		}
		if m.aside() != 0 {
			t.Errorf("%s: one was set aside", when)
		}
		if x := m.state(); x.State != stopReady || !strings.Contains(strings.Join(x.Say, " "), "read have changed since isn't known") {
			t.Errorf("%s: %s %v", when, x.State, x.Say)
		}
	}
	for range 2 {
		said, tr := m.record("5 2 1")
		stays("again", said, tr)
		has(t, said, "is recorded, and nothing is known to have changed since. But whether", "notes and steps added")
	}
	said, tr := m.record("5 2 1", "-all")
	stays("all", said, tr)
	has(t, said, "the new recording of ./mill TestMix isn't taken: the story doesn't hold on it (", "stays with its story. Of that one, whether files or variables", numbersDiffer, "codetrace path record -new 1 ", "4 notes and steps added")
	index := []string{"-dir", m.dir, "-run", "^TestMix$", "-pkg", "./mill"}
	said = printed(t, func() { indexRecord(index) })
	stays("index record", said, must1(must1(openIndex(m.dir)).trace(0)))
	has(t, said, "isn't taken", "codetrace index record -new -dir ")

	// The whole story holds, so the new one can come.
	t.Setenv("MILL_ORDER", "1 2 5")
	said = printed(t, func() { indexRecord(index) })
	if strings.Contains(said, "isn't") || m.aside() != 0 {
		t.Error(said)
	}
	m.right(must1(must1(openIndex(m.dir)).trace(0)))

	// The index knows what the test reads, so nothing is open.
	printed(t, func() { indexCommand([]string{"-dir", m.dir}); indexRecord(index) })
	said = printed(t, func() { indexRecord(index) })
	has(t, said, "./mill TestMix isn't recorded again: its recording has a story, and nothing has changed since")

	// What is to be hidden now goes with its story, also where it was set aside.
	printed(t, func() { indexRecord(append(index, "-new")) })
	if tr := must1(must1(openIndex(m.dir)).trace(0)); len(tr.Notes.Story) > 0 || m.aside() != 1 {
		t.Errorf("-new: %d steps, %d set aside", len(tr.Notes.Story), m.aside())
	}
	printed(t, func() { indexRecord(append(index, "-redact", "^n$")) })
	if m.aside() != 0 {
		t.Error("a recording with values that are hidden now was kept")
	}
}

// A new -redact wins over a story, and nothing of the old recording stays.
func TestPathKeepsNoSecret(t *testing.T) {
	if apart(t) {
		return
	}
	m := newMill(t)
	_, tr := m.record("1 2 5")
	m.write(tr)
	m.record("1 2 5")
	put1(m.dir, "docs/path.json", strings.Replace(mixFiles["docs/path.json"], `"notes"`, `"redact":"^n$","notes"`, 1))
	said, tr := m.record("1 2 5")
	if has(t, said, "rejected"); len(tr.Notes.Story) > 0 || m.aside() != 0 {
		t.Errorf("%d steps, %d set aside: %s", len(tr.Notes.Story), m.aside(), said)
	}
	home := must1(indexHome(must1(realDir(m.dir))))
	if l := must1(filepath.Glob(filepath.Join(home, "recordings", "*.json"))); len(l) != 1 {
		t.Error(l)
	}
	for _, n := range tr.Nodes {
		if tr.fname(tr.Fns[n.Fn]) == "mill.Grind" && n.In[0] != redacted {
			t.Error(n.In)
		}
	}
}

// The draft has the numbers of the same calls, and only a person takes it.
func TestPathRefit(t *testing.T) {
	if apart(t) {
		return
	}
	m := newMill(t)
	_, tr := m.record("1 2 5")
	m.write(tr)
	m.record("1 2 5")
	notes := m.read("mix.json")
	refit := func() string { return printed(t, func() { pathRefit([]string{m.file, "1"}) }) }
	has(t, refit(), "the story holds on the recording that is there")
	draft := func() string {
		b := m.read("mix.draft.json")
		os.Remove(filepath.Join(m.dir, "docs/s/mix.draft.json"))
		return b
	}

	said, tr := m.record("5 1 2", "-new", "1")
	has(t, said, "rejected", numbersDiffer, "codetrace path refit "+m.file+" 1 can propose the new numbers")
	if len(tr.Notes.Story) > 0 || m.aside() != 1 {
		t.Fatalf("%d steps, %d set aside", len(tr.Notes.Story), m.aside())
	}
	has(t, refit(), `step 1, "A goroutine"`, " mill.Grind(n=5) -> ", "of 3 calls of mill.Grind", "it holds with these numbers", "These are proposals")
	if m.read("mix.json") != notes || len(must1(must1(openIndex(m.dir)).trace(0)).Notes.Story) > 0 {
		t.Error("refit took its own proposal")
	}
	if err := must1(loadPath(m.file)).refit(must1(openIndex(m.dir)), must1(loadPath(m.file)).Stops[0], m.state(), "", ""); err == nil || !strings.Contains(err.Error(), "stays as it is") {
		t.Error("a draft that somebody can have changed was replaced:", err)
	}
	put1(m.dir, "docs/s/mix.json", draft())
	_, tr = m.record("5 1 2")
	if m.right(tr); m.aside() != 0 {
		t.Error("what was set aside is still there")
	}

	// The code changes: lines move, one of them is another now.
	a := strings.Replace(mixFiles["mill/a.go"], "func Grind(n int) int {\n", "func Grind(n int) int {\n\tknock()\n", 1)
	put1(m.dir, "mill/a.go", strings.Replace(a, "return n * 2", "return n + n", 1))
	said, tr = m.record("2 5 1")
	if has(t, said, "rejected"); m.aside() != 1 {
		t.Error("nothing was set aside")
	}
	has(t, refit(), "line 14 of mill.Grind is line 15 now", "OPEN: line 16 of mill.Grind has changed or is gone: return n * 2", "the code of the function has changed", "1 number is -1")
	put1(m.dir, "docs/s/mix.json", draft())
	if said, tr = m.record("2 5 1"); len(tr.Notes.Story) > 0 {
		t.Error("a story with an open line was taken")
	}
	has(t, said, "rejected story[1]")

	// A value that can't last.
	put1(m.dir, "docs/s/mix.json", fmt.Sprintf(`{"story":[{"title":"A stamp","text":"It is late.","show":[{"call":%d,"from":28,"to":28}],"evidence":[{"call":%d,"name":"at","value":"7"}]}]}`, len(tr.Nodes)-1, len(tr.Nodes)-1))
	said, _ = m.record("2 5 1")
	has(t, said, "rejected story[0]", ", not 7", cantLast)

	// On another machine there is nothing to compare with.
	put1(m.dir, "mill/a.go", mixFiles["mill/a.go"])
	put1(m.dir, "docs/s/mix.json", notes)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	said, _ = m.record("2 5 1")
	has(t, said, "rejected", numbersDiffer+", so a story about one can be right and not hold on another")
	if err := must1(loadPath(m.file)).refit(must1(openIndex(m.dir)), must1(loadPath(m.file)).Stops[0], m.state(), "", ""); err == nil || !strings.Contains(err.Error(), "isn't here, so there is nothing to compare with") {
		t.Error(err)
	}
}

// Where two calls are alike in all that is recorded, a person has to choose.
func TestPathRefitTwins(t *testing.T) {
	if apart(t) {
		return
	}
	m := newMill(t)
	m.file = filepath.Join(m.dir, "docs", "twins.json")
	_, old := m.record("")
	three := m.call(old, "mill.Grind", "3", 0)
	put1(m.dir, "docs/s/twins.json", fmt.Sprintf(`{"story":[
{"title":"One of two","text":"It is doubled.","show":[{"call":%d,"from":16,"to":16}],"evidence":[{"call":%d,"check":"returned"},{"call":%d,"name":"return","value":"6"}]},
{"title":"The only one","text":"It is doubled.","show":[{"call":%d,"from":16,"to":16}]}]}`, three, three, three, m.call(old, "mill.Grind", "2", 0)))
	_, old = m.record("")
	in, now := &notesDraft{}, *old
	must(json.Unmarshal([]byte(m.read("twins.json")), in))
	now.Notes = Notes{}
	var said strings.Builder
	open := in.refit(old, &now, func(f string, a ...any) { fmt.Fprintf(&said, f+"\n", a...) })
	has(t, said.String(), "OPEN: call", "2 calls of mill.Grind are as much like it", "it can be ")
	if open != 1 || in.Story[0].Show[0].Call != openNumber || in.Story[0].Evidence[1].Call != openNumber || in.Story[0].Show[0].From != openNumber || in.Story[1].Show[0].Call != m.call(old, "mill.Grind", "2", 0) {
		t.Errorf("%d open: %+v\n%s", open, in.Story, said.String())
	}
	if now.refuses(must1(indented(in))) == "" {
		t.Error("a draft with an open call holds")
	}
}
