package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
		has(t, said, "is recorded, and nothing is known to have changed since. But whether", "has the story of s/mix.json")
	}
	said, tr := m.record("5 2 1", "-all")
	stays("all", said, tr)
	has(t, said, "1. ./mill TestMix\n    the story doesn't hold on the new recording: ", "\n    So the new recording of ./mill TestMix isn't taken", "Of that one, whether files or variables", numbersDiffer, "codetrace path record -new 1 ")
	if strings.Contains(said, "added") {
		t.Error("nothing was added:", said)
	}
	has(t, strings.Join(m.state().Say, "\n"), "a later run, of ", "doesn't bear out the story: ", "It can be that its calls only have other numbers there")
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
	open, unsure := in.refit(old, &now, func(f string, a ...any) { fmt.Fprintf(&said, f+"\n", a...) })
	has(t, said.String(), "OPEN: call", "2 calls of mill.Grind are as much like it", "it can be ")
	if open != 1 || unsure > 1 || in.Story[0].Show[0].Call != openNumber || in.Story[0].Evidence[1].Call != openNumber || in.Story[0].Show[0].From != openNumber || in.Story[1].Show[0].Call != m.call(old, "mill.Grind", "2", 0) {
		t.Errorf("%d open: %+v\n%s", open, in.Story, said.String())
	}
	if now.refuses(must1(indented(in))) == "" {
		t.Error("a draft with an open call holds")
	}
}

// One call at a time, and what comes of it depends on STALL_ITEMS.
var stallFiles = map[string]string{
	"go.mod": "module stall\n\ngo 1.25\n",
	"a.go": `package stall

func Sell(items []string) (sold int) {
	for _, x := range items {
		sold += wrap(x)
	}
	return sold
}

func wrap(item string) int {
	return 1
}

func Count(n int) int {
	if n == 0 {
		return 0
	}
	return Count(n-1) + 1
}
`,
	"a_test.go": `package stall

import (
	"os"
	"strings"
	"testing"
)

func TestSell(t *testing.T) {
	items := strings.Fields(os.Getenv("STALL_ITEMS"))
	Sell(items)
	if Count(len(items)) > 3 {
		t.Fatal("too many")
	}
}
`,
	"docs/path.json": `{"path":1,"title":"The stall","dir":"..","stops":[{"run":"^TestSell$","pkg":".","notes":"s/mix.json","title":"Selling","teaches":"The order.","why":"It is all there is."}]}`,
}

// What a later run showed isn't forgotten, and a story isn't moved to other calls without a word.
func TestPathAgainst(t *testing.T) {
	if apart(t) {
		return
	}
	step := func(title string, call, line int, evidence string) string {
		return fmt.Sprintf(`{"story":[{"title":%q,"text":"It is so.","show":[{"call":%d,"from":%d,"to":%d}],"evidence":[%s]}]}`, title, call, line, line, evidence)
	}
	start := func(t *testing.T, notes func(m mill, tr *Trace) string) (m mill, record func(items string, args ...string) (string, *Trace)) {
		dir := madeProject(t, stallFiles)
		put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
		m = mill{t, dir, filepath.Join(dir, "docs", "path.json")}
		record = func(items string, args ...string) (string, *Trace) {
			t.Setenv("STALL_ITEMS", items)
			said := printed(t, func() { recordPath(append(args, m.file)) })
			return said, must1(must1(openIndex(dir)).trace(0))
		}
		_, tr := record("tea cake")
		put1(dir, "docs/s/mix.json", notes(m, tr))
		return
	}
	tea := func(m mill, tr *Trace) string {
		return step("The tea is wrapped", m.call(tr, "stall.wrap", `"tea"`, 0), 11, "")
	}
	two := func(m mill, tr *Trace) string {
		c := m.call(tr, "stall.Count", "2", 0)
		return step("It counts two", c, 15, fmt.Sprintf(`{"call":%d,"name":"n","value":"2"}`, c))
	}
	refit := func(m mill) string { return printed(t, func() { pathRefit([]string{m.file, "1"}) }) }

	t.Run("evidence", func(t *testing.T) {
		m, record := start(t, two)
		record("tea cake")
		said, _ := record("tea", "-all")
		has(t, said, "the story doesn't hold on the new recording", "\n    So the new")
		if strings.Contains(said, "goroutines") {
			t.Error("there is only one:", said)
		}
		x := m.state()
		if x.State != stopDoubt || !x.told() || x.good() || !strings.HasPrefix(x.Say[0], "a later run, of ") {
			t.Errorf("%s %v", x.State, x.Say)
		}
		r := must1(must1(loadPath(m.file)).report())
		has(t, printed(t, func() {
			if r.print() {
				t.Error("all is well")
			}
		}), "A LATER RUN DOESN'T BEAR IT OUT")
		if said, _ = record("tea"); !strings.Contains(said, "But a later run, of ") {
			t.Error(said)
		}
		said, tr := record("tea", "-new", "1")
		if m.aside() != 1 || len(tr.Notes.Story) > 0 || tr.Against != nil {
			t.Error(said)
		}
		if strings.Contains(said, "goroutines") {
			t.Error("there is only one:", said)
		}
		record("tea cake jam", "-new", "1")
		has(t, refit(m), "was called by nobody that is recorded, is called by stall.Count", "DECIDE", "Of 1 call only you can tell")
	})
	t.Run("failed", func(t *testing.T) {
		m, record := start(t, tea)
		record("tea cake")
		said, tr := record("tea cake jam nuts", "-all")
		has(t, said, "1. . TestSell\n    the test failed now, and it passed in the recording that is here\n")
		if x := m.state(); tr.Test != "passed" || x.State != stopDoubt || !strings.HasPrefix(x.Say[0], "the test failed when it ran again on ") {
			t.Errorf("%s: %s %v", tr.Test, x.State, x.Say)
		}
	})
	t.Run("other calls", func(t *testing.T) {
		m, record := start(t, tea) // its first story, and the same command records again
		said, tr := record("cake tea", "-all")
		has(t, said, "not for the same calls: ", `item was "tea", is "cake"`, "isn't taken")
		if x := m.state(); len(tr.Notes.Story) != 1 || x.State != stopReady || !strings.HasPrefix(x.Say[0], "a later run, of ") {
			t.Errorf("%d steps, %s %v", len(tr.Notes.Story), x.State, x.Say)
		}
		said, tr = record("cake tea", "-new", "1")
		has(t, said, "LOOK: the story was written for a recording of ", "nobody knows whether for the same calls", "-looked 1 ")
		if len(tr.Notes.Story) != 1 || m.aside() != 1 {
			t.Errorf("%d steps, %d set aside", len(tr.Notes.Story), m.aside())
		}
		has(t, refit(m), `call `+fmt.Sprint(m.call(tr, "stall.wrap", `"cake"`, 0))+` stall.wrap(item="tea") -> `+fmt.Sprint(m.call(tr, "stall.wrap", `"tea"`, 0)), "was the 1st of 2 that stall.Sell called, is the 2nd of 2", "DECIDE")
	})
	const u1, u3, u4, u5 = "0d5a7c93-6e1f-4b28-a9d4-81f3c6e2b750", "1c9e6679-7425-40de-944b-e07fc1f90ae7", "e2a90d47-58bb-4f16-8c03-5d7e1b94f6a2", "4b8d2f60-a1c7-49e5-9f38-06ce7ad1532b"
	wraps := func(n int) func(m mill, tr *Trace) string { // a step for each of the first calls of wrap
		return func(m mill, tr *Trace) string {
			var l []string
			for i := range tr.Nodes {
				if tr.name(i) == "stall.wrap" && len(l) < n {
					l = append(l, fmt.Sprintf(`{"title":"Wrap %d","text":"It is so.","show":[{"call":%d,"from":11,"to":11}]}`, len(l)+1, i))
				}
			}
			return `{"story":[` + strings.Join(l, ",") + `]}`
		}
	}
	t.Run("levels", func(t *testing.T) { // what is another one in each run says little, a number says something
		m, record := start(t, tea)
		_, tr := record(u1+" left=2", "-new", "1")
		count := fmt.Sprintf(`{"story":[{"title":"Two are counted","text":"It is so.","show":[{"call":%d,"from":15,"to":15}]},`, m.call(tr, "stall.Count", "2", 0))
		put1(m.dir, "docs/s/mix.json", strings.Replace(wraps(2)(m, tr), `{"story":[`, count, 1))
		_, old := record(u1 + " left=2")
		said, now := record(u3+" left=2", "-new", "1")
		has(t, said, "1 call of the story has other times or random IDs than before, and nothing else differs")
		if m.aside() != 0 || m.state().State != stopReady {
			t.Error("nothing is left to look at:", said)
		}
		in, out := &notesDraft{}, strings.Builder{}
		must(json.Unmarshal([]byte(m.read("mix.json")), in))
		in.refit(old, now, func(f string, a ...any) { fmt.Fprintf(&out, f+"\n", a...) })
		has(t, out.String(), "2 calls differ only in times or IDs, 1 is as it was", ". Only times or IDs differ")
		if strings.Contains(out.String(), "DECIDE") {
			t.Error(out.String())
		}
	})
	t.Run("a number", func(t *testing.T) {
		m, record := start(t, tea)
		_, tr := record(u1+" left=2", "-new", "1")
		count := fmt.Sprintf(`{"story":[{"title":"Two are counted","text":"It is so.","show":[{"call":%d,"from":15,"to":15}]},`, m.call(tr, "stall.Count", "2", 0))
		put1(m.dir, "docs/s/mix.json", strings.Replace(wraps(2)(m, tr), `{"story":[`, count, 1))
		record(u1 + " left=2")
		record(u3+" left=1", "-new", "1")
		said := refit(m)
		has(t, said, "2 calls are for you to DECIDE, 1 is as it was", `stall.wrap(item="left=2")`, "Of 2 calls only you can tell", "DECIDE: see above")
		if first := strings.Index(said, "DECIDE: the arguments differ in more than times and IDs"); first < 0 || first > strings.Index(said, `step 1, "Two are counted"`) {
			t.Error("it isn't at the top:", said)
		}
	})
	t.Run("an ID that became two", func(t *testing.T) {
		m, record := start(t, tea)
		_, tr := record(u1+" "+u1, "-new", "1")
		put1(m.dir, "docs/s/mix.json", wraps(2)(m, tr))
		record(u1 + " " + u1)
		record(u3+" "+u4, "-new", "1")
		has(t, refit(m), "2 calls are for you to DECIDE", "has the same caller and the same arguments, too, but for times and IDs")
	})
	t.Run("one of two with IDs", func(t *testing.T) { // the first one served can be somebody else
		m, record := start(t, tea)
		_, tr := record(u1+" tea "+u3, "-new", "1")
		put1(m.dir, "docs/s/mix.json", wraps(1)(m, tr))
		record(u1 + " tea " + u3)
		said, _ := record(u4+" tea "+u5, "-new", "1")
		has(t, said, "LOOK: ")
		has(t, refit(m), "1 call is for you to DECIDE", "DECIDE: call 3 has the same caller")
	})
	t.Run("redacted", func(t *testing.T) {
		m, record := start(t, tea)
		record("tea cake")
		put1(m.dir, "docs/path.json", strings.Replace(stallFiles["docs/path.json"], `"notes"`, `"redact":"^item","notes"`, 1))
		said, _ := record("tea cake") // what it showed before is gone
		has(t, said, "LOOK: ", "so nobody can compare all of it")
		if x := m.state(); x.State != stopLook || m.aside() != 0 {
			t.Error(x.State, x.Say)
		}
		record("tea cake", "-looked", "1")
		if x := m.state(); x.State != stopReady {
			t.Error(x.State, x.Say)
		}
		said, _ = record("cake tea", "-new", "1")
		has(t, said, "LOOK: ", "its arguments are redacted, so nobody can compare them")
		has(t, refit(m), "1 call is for you to DECIDE", "DECIDE: its arguments are redacted")
	})
	t.Run("looked", func(t *testing.T) { // it's said until somebody has looked, and that doesn't get stuck
		m, record := start(t, tea)
		look := func(when string) {
			t.Helper()
			if x := m.state(); x.State != stopLook || x.good() || !x.told() || !strings.Contains(x.Say[0], "codetrace path record -looked 1 ") || m.aside() != 1 {
				t.Errorf("%s: %s %v, %d set aside", when, x.State, x.Say, m.aside())
			}
		}
		ready := func(when string) {
			t.Helper()
			if x := m.state(); x.State != stopReady || m.aside() != 0 {
				t.Errorf("%s: %s %v, %d set aside", when, x.State, x.Say, m.aside())
			}
		}
		record("tea cake")
		put1(m.dir, "a.go", stallFiles["a.go"]+"\nvar till int\n")
		record("cake tea")
		look("the code changed")
		has(t, printed(t, func() { must1(must1(loadPath(m.file)).report()).print() }), "LOOK: IT CAN BE ABOUT OTHER CALLS")
		said, _ := record("cake tea")
		has(t, said, "LOOK: ")
		look("again")
		record("cake tea", "-new", "1")
		look("a new one is like the last, and that one was in doubt")
		put1(m.dir, "a.go", stallFiles["a.go"]+"\nvar till, bell int\n")
		record("cake tea")
		look("the code changed again")
		record("tea cake", "-new", "1")
		ready("it's the call of before again")
		record("cake tea", "-new", "1")
		look("and another one")
		said, _ = record("cake tea", "-looked", "1")
		has(t, said, "its story counts as written for the recording of")
		ready("somebody looked")
		record("cake tea")
		ready("and that stays")
		if said = printed(t, func() {
			if recordPath([]string{"-looked", "1", m.file}) != 1 {
				t.Error("there was nothing to look at")
			}
		}); !strings.Contains(said, "there is nothing to look at") {
			t.Error(said)
		}
		_, tr := record("tea cake", "-new", "1")
		look("once more")
		put1(m.dir, "docs/s/mix.json", step("The cake is wrapped", m.call(tr, "stall.wrap", `"cake"`, 0), 11, ""))
		has(t, printed(t, func() { recordPath([]string{"-looked", "1", m.file}) }), "has another story than the recording")
		record("tea cake")
		ready("it was written anew")
	})
	t.Run("stale", func(t *testing.T) {
		m, record := start(t, tea)
		put1(m.dir, "a.go", stallFiles["a.go"]+"\nvar till int\n")
		said, _ := record("cake tea")
		has(t, said, "LOOK: ", `item was "tea", is "cake"`)
		if m.aside() != 1 {
			t.Error("the one that it was written for is gone")
		}
	})
	t.Run("hidden", func(t *testing.T) {
		m, record := start(t, func(m mill, tr *Trace) string {
			c := m.call(tr, "stall.wrap", `"tea"`, 0)
			return step("The tea is wrapped", c, 11, fmt.Sprintf(`{"call":%d,"name":"item","value":"\"tea\""}`, c))
		})
		record("tea cake")
		put1(m.dir, "docs/path.json", strings.Replace(stallFiles["docs/path.json"], `"notes"`, `"redact":"^item$","notes"`, 1))
		said, _ := record("tea cake")
		has(t, said, "redact or skip of the stop hides more now", "path refit can't help here")
		if strings.Contains(said, cantLast) || m.aside() != 0 {
			t.Error(said)
		}
	})
	t.Run("the same", func(t *testing.T) {
		m, record := start(t, tea)
		record("tea cake")
		said, tr := record("tea cake", "-all")
		if strings.Contains(said, "taken") || len(tr.Notes.Story) != 1 || tr.Against != nil || m.aside() != 0 || m.state().State != stopReady {
			t.Error(said)
		}
	})
}

// If in doubt, it isn't an ID.
func TestSameButIDs(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"left=2", "left=1", false},
		{"941 bytes", "940 bytes", false},
		{"ledger 736482915", "ledger 581937264", false}, // nothing shows that it was drawn
		{"port 40123", "port 51877", false},
		{"2031-02-03T04:05:06.123456Z", "2031-02-03T04:05:07.654321Z", true},
		{"2031-02-03T00:00:00Z", "2031-02-04T00:00:00Z", false}, // one that somebody wrote
		{"2031-02-03", "2031-02-04", false},
		{"id 1c9e6679-7425-40de-944b-e07fc1f90ae7", "id e2a90d47-58bb-4f16-8c03-5d7e1b94f6a2", true},
		{"id 1c9e6679-7425-40de-944b-e07fc1f90ae7 of 2", "id e2a90d47-58bb-4f16-8c03-5d7e1b94f6a2 of 3", false},
		{"00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", false}, // counted
		{"{Hi: 283746510293847561, Lo: 9182736450192837465}", "{Hi: 564738291027364518, Lo: 1029384756564738291}", true},
		{"1000000000000001", "1000000000000002", false},
		{"0xc000123450", "0xc000678900", true},
		{"customerWithALongName1", "customerWithOtherName2", false},
		{"q7Zp2Lx9Vb4Nc8Rt1K", "h3Wd6Ym5Js0Gf2Ta9E", true},
		{"q7Zp2Lx9Vb4Nc8Rt1K", "nil", false},
		{"nil", "an error", false},
	} {
		if _, same := sameButIDs(c.a, c.b, nil); same != c.same {
			t.Errorf("%s and %s: %v", c.a, c.b, same)
		}
	}
}

func TestHowMuchApart(t *testing.T) {
	m := newMatcher(&Trace{}, &Trace{})
	m.drawn = map[idPair]bool{{"736482915", "581937264"}: true}
	for _, c := range []struct {
		a, b string
		how  int
	}{
		{"{Body: []uint8(94 bytes…), left: 2}", "{Body: []uint8(93 bytes…), left: 2}", apartLengths},
		{"{Body: []uint8(94 bytes…), left: 2}", "{Body: []uint8(93 bytes…), left: 1}", apartMore},
		{"94 bytes", "93 bytes", apartMore},
		{"ledger 736482915", "ledger 581937264", apartIDs}, // it was shown to be drawn
		{"same", "same", apartIDs},
	} {
		if how := m.closeAll([]string{c.a}, []string{c.b}); how != c.how {
			t.Errorf("%s and %s: %d", c.a, c.b, how)
		}
	}
}

// What is shown of two long values is what makes it doubtful, not the first ID.
func TestTelling(t *testing.T) {
	m := newMatcher(&Trace{}, &Trace{})
	p, q := m.telling("{id: 1c9e6679-7425-40de-944b-e07fc1f90ae7, left: 2}", "{id: e2a90d47-58bb-4f16-8c03-5d7e1b94f6a2, left: 1}")
	if !strings.HasSuffix(p, "left: 2}") || !strings.HasSuffix(q, "left: 1}") || strings.Contains(q, "e2a90d47") {
		t.Error(p, q)
	}
}

// An ID that the other recording has, too, or its code, is that of something else.
func TestMayBe(t *testing.T) {
	const u, v = "1c9e6679-7425-40de-944b-e07fc1f90ae7", "e2a90d47-58bb-4f16-8c03-5d7e1b94f6a2"
	one := func(in, code string) *Trace {
		return &Trace{Fns: []Fn{{Name: "give", File: "a.go", Line: 1, End: 1}}, Nodes: []Node{{Up: -1, In: []string{strconv.Quote(in)}}}, Files: map[string]string{"a.go": code}}
	}
	for _, c := range []struct {
		old, now *Trace
		may      bool
	}{{one(u, ""), one(v, ""), true}, {one(u, ""), one(v, "id := "+u), false}, {one(u, "id := "+v), one(v, ""), false}} {
		m := newMatcher(c.old, c.now)
		if how := m.closeArgs(0, 0); (how == apartIDs) != c.may {
			t.Error(how, c.may)
		}
	}
}
