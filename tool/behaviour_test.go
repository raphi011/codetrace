package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// observedIn is what one recording shows of its first function.
func observedIn(tr *Trace) *Behaviour {
	return lone(tr).behaviour(0, true, func(int) (*Trace, error) { return tr, nil }, func(int) string { return "r.json" })
}

// calls makes a recording of f(a, b), a method of r if there is one.
func callsOf(recv bool, l ...Node) *Trace {
	tr := calling(&Trace{Version: version, Lang: goLanguage.Lang}, len(l))
	f := &tr.Fns[0]
	f.Pkg, f.Params, f.Results = "p", []string{"a", "b"}, []string{"", "err"}
	if recv {
		f.Params, f.Recv = []string{"r", "a"}, true
	}
	for i := range l {
		l[i].Up, l[i].Segs = -1, [][2]int{{0, i}}
	}
	tr.Nodes = l
	return tr
}
func gave1(in, out string) Node {
	return Node{In: strings.Split(in, "|"), Out: strings.Split(out, "|")}
}

// Results are only told apart where they were recorded in full, and arguments that may differ are named.
func TestBehaviourOdd(t *testing.T) {
	const long = `"aaaaaaaa…(+90 bytes)"`
	if whole(long) {
		t.Skip("another mark of a cut value")
	}
	for _, x := range []struct {
		name, want string
		recv       bool
		l          []Node
	}{
		{"another result", "[1|2] recv= loose=[]", false, []Node{gave1(`1|"x"`, "1|nil"), gave1(`1|"x"`, "2|nil"), gave1(`1|"x"`, "1|nil"), gave1(`2|"x"`, "3|nil")}},
		{"an error once", "[0|1] recv= loose=[]", false, []Node{gave1(`1|"x"`, `0|error("no")`), gave1(`1|"x"`, "1|nil")}},
		{"the same", "", false, []Node{gave1(`1|"x"`, "1|nil"), gave1(`1|"x"`, "1|nil")}},
		{"cut results can be the same", "", false, []Node{gave1(`1|"x"`, long+"|nil"), gave1(`1|"x"`, `"b"|nil`)}},
		{"cut arguments", "[1|2] recv= loose=[a]", false, []Node{gave1(long+"|1", "1|nil"), gave1(long+"|1", "2|nil")}},
		{"hidden arguments", "[1|2] recv= loose=[b]", false, []Node{gave1("1|"+redacted, "1|nil"), gave1("1|"+redacted, "2|nil")}},
		{"a hidden result", "", false, []Node{gave1("1|1", redacted+"|nil"), gave1("1|1", "2|nil")}},
		{"an error that can be hidden", "", false, []Node{gave1("1|1", "0|"+redacted), gave1("1|1", `0|error("no")`)}},
		{"the same receiver", "[1|2] recv=same loose=[]", true, []Node{gave1("{n: 1}|1", "1|nil"), gave1("{n: 1}|1", "2|nil")}},
		{"another receiver", "[1|2] recv=other loose=[]", true, []Node{gave1("{n: 1}|1", "1|nil"), gave1("{n: 2}|1", "2|nil")}},
		{"a receiver that was cut", "[1|2] recv=unknown loose=[]", true, []Node{gave1(long+"|1", "1|nil"), gave1(long+"|1", "2|nil")}},
		{"no result yet", "", false, []Node{gave1("1|1", "1|nil"), {In: []string{"1", "1"}, Open: true}}},
	} {
		b := observedIn(callsOf(x.recv, x.l...))
		got := ""
		for _, o := range b.Now.Odd {
			var l []string
			for _, s := range o.Shots {
				l = append(l, s.Gave[0])
			}
			got += fmt.Sprintf("[%s] recv=%s loose=%v", strings.Join(l, "|"), o.Recv, o.Loose)
		}
		if got != x.want {
			t.Errorf("%s: %s, not %s", x.name, got, x.want)
		}
	}
}

// Equal values are equal whatever the numbers of their objects are, and which object it was is only said within a recording.
func TestBehaviourObjects(t *testing.T) {
	made := func(calls ...[3]string) *Trace { // the receiver, the argument and the result
		p := kt("class T { fun f(a) {\n  x\n} }\n", []Fn{{Name: "T.f", Line: 1, Body: 1, End: 3, Params: []string{"r", "a"}, Recv: true, Results: []string{""}}}, [][5]int{{0, 1, 21, 3, 1}})
		p.Objects = true
		var es []event
		for _, c := range calls {
			es = append(es, event{K: "e", G: 1, In: []string{c[0], c[1]}}, event{K: "x", G: 1, Out: []string{c[2]}})
		}
		tr := played(t, p, nil, es...)
		tr.follow()
		return tr
	}
	says := func(ts ...*Trace) string {
		t.Helper()
		ix := lone(ts[0])
		for i, tr := range ts[1:] {
			r := tr.digest()
			r.at, r.Title = make([]int, len(r.Fns)), fmt.Sprint(i)
			ix.Recordings = append(ix.Recordings, r)
		}
		b := ix.behaviour(0, true, func(i int) (*Trace, error) { return ts[i], nil }, func(int) string { return "r" })
		s := fmt.Sprintf("%d values", len(b.Now.Ways[0].Others)+1)
		for _, o := range b.Now.Odd {
			s += fmt.Sprintf(", %d results, recv %s, apart %v", len(o.Shots), o.Recv, o.Apart)
			if o.Object != nil {
				s += fmt.Sprintf(", %s in %d", o.Object.Name, o.Object.Recording)
			}
		}
		return s
	}
	for _, x := range []struct {
		what, want string
		of         []*Trace
	}{
		{"equal arguments of other objects", "1 values", []*Trace{made([3]string{"T#1{n: 1}", "A#2{k: 1}", "R#3{}"}, [3]string{"T#4{n: 1}", "A#5{k: 1}", "R#6{}"})}},
		{"and in another recording", "1 values", []*Trace{made([3]string{"T#1{n: 1}", "A#2{k: 1}", "1"}), made([3]string{"T#9{n: 1}", "A#8{k: 1}", "1"})}},
		{"one object that changed", "2 values, 2 results, recv other, apart false, T #1 in 0", []*Trace{made([3]string{"T#1{n: 1}", "A#2{k: 1}", "1"}, [3]string{"T#1{n: 2}", "A#3{k: 1}", "2"})}},
		{"two that are equal", "2 values, 2 results, recv same, apart true", []*Trace{made([3]string{"T#1{n: 1}", "A#2{k: 1}", "1"}, [3]string{"T#3{n: 1}", "A#2{k: 1}", "2"})}},
		{"the same number in two recordings is no proof", "2 values, 2 results, recv same, apart false", []*Trace{made([3]string{"T#1{n: 1}", "A#2{k: 1}", "1"}), made([3]string{"T#1{n: 1}", "A#2{k: 1}", "2"})}},
		{"one without a number", "2 values, 2 results, recv same, apart false", []*Trace{made([3]string{"T#1{n: 1}", "1", "1"}, [3]string{"T{n: 1}", "1", "2"})}},
	} {
		if got := says(x.of...); got != x.want {
			t.Errorf("%s: %s, not %s", x.what, got, x.want)
		}
	}
	tr := made([3]string{"T#1{n: 1}", "1", "1"}, [3]string{"T#1{n: 2}", "1", "2"})
	has(t, printed(t, func() { observedIn(tr).print(telling{ways: 9, others: 9}) }), "the receiver wasn't recorded the same; T #1 was the receiver with each of these results")
}

// The example is a call that can be read in full, and one that panicked, never ended or failed is no other's.
func TestBehaviourWays(t *testing.T) {
	const long = `"aaaaaaaa…(+90 bytes)"`
	l := []Node{gave1(long+"|1", "1|nil"), gave1(redacted+"|1", "1|nil"), gave1(`"a rather long text that is whole"|1`, "1|nil"), gave1(`"x"|1`, `0|error("no")`),
		{In: []string{"1", "1"}, Panic: 1, Threw: `"bad"`}, {In: []string{"1", "1"}, Panic: 1}, {In: []string{"1", "1"}, Open: true}, {In: []string{"1", "1"}, Dropped: true}}
	tr := callsOf(false, l...)
	tr.Rest = []Rest{{Fn: 0, By: -1, N: 7}}
	b := observedIn(tr)
	var ways []string
	for _, w := range b.Now.Ways {
		ways = append(ways, fmt.Sprintf("%s %d #%d", w.End, w.Calls, w.Example.At.Call))
	}
	if want := []string{"returned 3 #2", "panicked 2 #5", "error 1 #3", "open 1 #6", "dropped 1 #7"}; !slices.Equal(ways, want) {
		t.Errorf("ways %q", ways)
	}
	if b.Now.Calls != 8 || b.Now.Counted != 7 {
		t.Errorf("%d calls, %d counted", b.Now.Calls, b.Now.Counted)
	}
	if e := b.Now.Errors; len(e) != 3 || e[0].Text+e[1].Text+e[2].Text == "" {
		t.Errorf("errors %+v", e)
	}
	s := printed(t, func() { b.print(telling{ways: 9, others: 9}) })
	has(t, s, "Seen in this recording, not promised: 8 calls.", "7 more were only counted, so nobody has seen what they did", "the recording doesn't tell what", redacted, "panicked")
	for _, never := range []string{"always", "never fails", "Never ran"} {
		if strings.Contains(s, never) {
			t.Errorf("it says %q:\n%s", never, s)
		}
	}
	if s := printed(t, func() { b.print(telling{ways: 1, others: 1}) }); !strings.Contains(s, "4 more ways, -n shows them") {
		t.Error(s)
	}
}

var tillFiles = map[string]string{
	"go.mod": "module shop\n\ngo 1.25\n",
	"till/till.go": `package till

import "errors"

type Till struct{ coins int }

func (t *Till) Pay(amount int, note string) (left int, err error) {
	if amount < 0 {
		panic("negative")
	}
	if amount > t.coins {
		return t.coins, errors.New("too much")
	}
	if note == "gift" {
		return 0, nil
	}
	t.take(amount)
	return t.coins, nil
}

func (t *Till) take(n int) { t.coins -= n }

func Map[T, U any](l []T, f func(T) U) (out []U) {
	for _, x := range l {
		out = append(out, f(x))
	}
	return
}

func Twice(l []int) []int {
	return Map(l, func(n int) int {
		if n > 100 {
			return 0
		}
		return 2 * n
	})
}
`,
	"till/till_test.go": `package till

import "testing"

func TestPays(t *testing.T) {
	x := &Till{coins: 5}
	x.Pay(3, "a")
	x.Pay(3, "a")
	x.Pay(1, "b")
	Twice([]int{1, 2})
}

func TestPanics(t *testing.T) {
	defer func() { recover() }()
	(&Till{}).Pay(-1, "")
}

func TestMany(t *testing.T) {
	x := &Till{coins: 5000}
	for range 1200 {
		x.Pay(1, "m")
	}
}
`,
}

func sayAll(l []Place) (s []string) {
	for _, p := range l {
		s = append(s, fmt.Sprintf("%d-%d", p.From, p.To))
	}
	return
}

// One project from its first recording to a change of what the function calls, and its pages.
func TestBehaviourIndex(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, tillFiles)
	ix, _ := indexed(t, dir, nil)
	pay := func() *Behaviour {
		t.Helper()
		var err error
		ix, err = openIndex(dir)
		must(err)
		return ix.observe(must1(ix.find("Till.Pay"))[0])
	}
	b := pay()
	if b.Now != nil || len(b.Missing) != 3 || !strings.Contains(b.Missing[0].Do, "codetrace index record -run '^Test") || !slices.Equal(sayAll(b.Never), []string{"15-15"}) {
		t.Errorf("without a recording: %+v never %v", b.Missing, sayAll(b.Never))
	}
	record := func(name string) {
		t.Helper()
		printed(t, func() { indexCommand([]string{"record", "-dir", dir, "-run", "^" + name + "$", "-pkg", "./till"}) })
	}
	record("TestPays")
	b = pay()
	o := b.Now
	if o == nil || o.Calls != 3 || o.Recordings != 1 || len(o.Tests) != 1 || len(b.Missing) != 2 || b.Reached != 3 {
		t.Fatalf("%+v missing %+v", o, b.Missing)
	}
	// Those without any recording come before those whose recording says nothing about it.
	if slices.ContainsFunc(b.Missing, func(m Missing) bool { return m.Has }) {
		t.Errorf("a test without a recording has one: %+v", b.Missing)
	}
	has(t, printed(t, func() { b.print(telling{ways: 9, others: 9}) }), "2 tests reach the function and have no recording. To record:")
	if len(o.Ways) != 2 || o.Ways[0].Calls != 2 || o.Ways[1].End != endError || o.Ways[1].Example.Gave[0] != "2" {
		t.Errorf("ways %+v", o.Ways)
	}
	if len(o.Odd) != 1 || o.Odd[0].Recv != "other" {
		t.Errorf("odd %+v", o.Odd)
	}
	if s := sayAll(o.Ways[0].Skipped); !slices.Equal(s, []string{"9-9", "12-12", "15-15"}) {
		t.Errorf("the first way skipped %v", s)
	}
	is := map[int]string{}
	for _, l := range b.Code {
		is[l.N] = l.Is
	}
	if is[17] != "seen" || is[9] != reached || is[15] != unreached || is[10] != "no code" {
		t.Errorf("lines %v", is)
	}
	if len(b.Callees) != 1 || b.Callees[0].Name != "till.Till.take" || b.Callees[0].Line != 17 || b.Callees[0].Calls != 2 || b.Callees[0].Key == "" {
		t.Errorf("callees %+v", b.Callees)
	}
	f := ix.observe(must1(ix.find("Twice.func1"))[0])
	if f.Of == "" || f.Now.Calls != 2 || len(f.Now.Ways) != 1 || !slices.Equal(sayAll(f.Never), []string{"33-33"}) || f.Callers[0].Name != "till.Map" {
		t.Errorf("a closure: %+v %+v never %v", f, f.Callers, sayAll(f.Never))
	}
	if g := ix.observe(must1(ix.find("till.Map"))[0]); g.Now.Calls != 1 || g.Callers[0].Name != "till.Twice" || g.Now.Ways[0].Example.Gave[0] == "" {
		t.Errorf("a generic function: %+v", g.Now)
	}

	record("TestMany")
	record("TestPanics")
	if b = pay(); b.Now.Calls != 1004 || b.Now.Counted != 200 || len(b.Missing) != 0 {
		t.Errorf("%d calls, %d counted, missing %+v", b.Now.Calls, b.Now.Counted, b.Missing)
	}
	tr := must1(ix.trace(0))
	if m := strings.TrimSpace(page(t, tr, "mark")); m != pageMark(tr) {
		t.Errorf("the page of the recording has the mark %q, not %q", m, pageMark(tr))
	}
	s := pageOf(t, map[string]any{"fn": b, "lang": ix.Lang, "served": true}, nil, "behaviour")
	has(t, s, "till.Till.Pay: 1,004 calls in 3 recordings of 3 tests. 200 more were only counted", "3 tests reach it", "Panicked at line 9", `amount = 3, note = "a" → 2, nil`, `amount = 3, note = "a" → 2, "too much"`, "never 15", "page ?fn=till%2Ftill.go%7CTill.take")
	other := *b
	other.State, other.Apart, other.Why = unknown, true, apartFirst+"1 test starts one"
	has(t, pageOf(t, map[string]any{"fn": &other, "lang": ix.Lang, "served": true}, nil, "behaviour"), ". No test reaches it in its own process. 1 test starts one.")

	// Serve has the same, and a call leads into its recording.
	d, _, get := shelfOf(t)
	d.here = dir
	all := d.projects()
	if len(all) != 1 || all[0].Dir != dir {
		t.Fatalf("projects %+v", all)
	}
	at := "behaviour/" + all[0].ID + "/"
	if code, s := get(""); code != 200 || !strings.Contains(s, all[0].ID) {
		t.Errorf("the start page has no way there: %d", code)
	}
	if code, s := get(at); code != 200 || !strings.Contains(s, "Till.Pay") {
		t.Errorf("the list: %d", code)
	}
	code, s := get(at + "?fn=" + url.QueryEscape(b.Key))
	_, s, _ = strings.Cut(s, `id="behaviour">`)
	var got struct{ Fn Behaviour }
	if err := json.NewDecoder(strings.NewReader(s)).Decode(&got); err != nil || code != 200 || len(got.Fn.Recordings) != 3 {
		t.Fatalf("%d %v", code, err)
	}
	if code, s := get(strings.TrimPrefix(got.Fn.Recordings[0].Href, "../../")); code != 200 || !strings.Contains(s, "Pay") {
		t.Errorf("the recording: %d", code)
	}
	for _, p := range []string{at + "?fn=other", "behaviour/0123456789ab/", "behaviour/../"} {
		if code, _ := get(p); code != http.StatusNotFound {
			t.Errorf("%s: %d", p, code)
		}
	}
	d.here = t.TempDir()
	if code, _ := get(at); code != http.StatusNotFound {
		t.Errorf("a project elsewhere: %d", code)
	}

	// The test can give it something else now, but the function is the same.
	src, test := tillFiles["till/till.go"], tillFiles["till/till_test.go"]
	put1(dir, "till/till_test.go", strings.Replace(test, `x.Pay(1, "b")`, `x.Pay(2, "b")`, 1))
	if b = pay(); b.Now.Calls != 1004 || len(b.Missing) != 1 || b.Missing[0].Why != "the test has changed since its recording" || !b.Missing[0].Has || !strings.HasSuffix(b.Missing[0].Test, "TestPays") {
		t.Errorf("after a change of a test: %+v missing %+v", b.Now, b.Missing)
	}
	put1(dir, "till/till_test.go", test)
	put1(dir, "till/till.go", strings.Replace(src, "coins int }", "coins int64 }", 1))
	if b = pay(); b.Now != nil || len(b.Older) != 1 || !strings.Contains(b.Older[0].Why, "a type, a variable") || len(b.Missing) != 3 {
		t.Errorf("after a change of a type: now %+v older %+v", b.Now, b.Older)
	}

	// A change of what it calls is one of what it does.
	put1(dir, "till/till.go", strings.Replace(src, "t.coins -= n", "t.coins -= n + 0", 1))
	b = pay()
	if b.Now == nil || b.Now.Calls != 1 || len(b.Older) != 1 || !strings.Contains(b.Older[0].Why, "till.Till.take") || b.Older[0].Calls != 1003 {
		t.Errorf("after a change below: now %+v older %+v", b.Now, b.Older)
	}
	if len(b.Never) != 0 || len(b.Unknown) == 0 || b.Unknown[0].Why == "" {
		t.Errorf("never %v unknown %+v", b.Never, b.Unknown)
	}
	put1(dir, "till/till.go", strings.Replace(src, `note == "gift"`, `note == "a gift"`, 1))
	b = pay()
	if b.Now != nil || len(b.Older) != 1 || b.Older[0].Why != "the function was different then" || !strings.Contains(strings.Join(b.Older[0].Source, "\n"), `"gift"`) || len(b.Missing) != 3 || !b.Callees[0].Old {
		t.Errorf("after a change: now %+v older %+v missing %+v", b.Now, b.Older, b.Missing)
	}
	if !slices.ContainsFunc(b.Missing, func(m Missing) bool { return m.Has }) {
		t.Errorf("no test has a recording of older code: %+v", b.Missing)
	}
	has(t, printed(t, func() { b.print(telling{ways: 2, others: 2, show: true}) }), "they have one that doesn't count any more. To record:", "No recording has a call of it as it is now", "Before a change. This says nothing about the function as it is now", "Unknown whether they ran", "its recording is of older code")
}

// Generators give values on the way, and coroutines are functions like others.
func TestBehaviourPython(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	tr := recorded(t, "-dir", dir, "-run", "test_flow.py::FlowTest::test_generators")
	ix := lone(tr)
	of := func(name string) *Behaviour {
		return ix.behaviour(must1(ix.find(name))[0], true, func(int) (*Trace, error) { return tr, nil }, func(int) string { return "r" })
	}
	b := of("flow.count")
	if b.Now.Calls != 4 || len(b.Now.Odd) != 0 || !slices.Equal(b.Now.Ways[1].Example.Yields, []string{"0", "1"}) {
		t.Errorf("%+v", b.Now)
	}
	if b = of("flow.broken"); b.Now.Ways[0].End != endPanicked || !strings.Contains(b.Now.Errors[0].Text, "ValueError") {
		t.Errorf("%+v", b.Now)
	}
	has(t, printed(t, func() { b.print(telling{ways: 2, others: 2}) }), b.Panicked)
}

// The agent of a chat sees this recording and no other, and can't give options.
func TestBehaviourTool(t *testing.T) {
	ask := func(review bool, args string) (ran [][]string) {
		in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"behaviour","arguments":` + args + "}}\n"
		var out bytes.Buffer
		mcpLoop(strings.NewReader(in), &out, nil, review, func(of string, a ...string) string {
			ran = append(ran, append(a, of))
			return ""
		})
		return
	}
	if r := ask(false, `{"function":"Till.Pay"}`); len(r) != 1 || !slices.Equal(r[0], []string{"behaviour", "Till.Pay", ""}) {
		t.Errorf("%q", r)
	}
	if r := ask(true, `{"function":"Till.Pay","finding":"stock","run":"after"}`); len(r) != 1 || r[0][2] != "#stock/after" {
		t.Errorf("%q", r)
	}
	for _, s := range []string{"", "-view", "-o=/tmp/x", "--"} {
		if r := ask(false, `{"function":`+jsonText(s)+`}`); r != nil {
			t.Errorf("%q ran %q", s, r)
		}
	}
	// The command looks at the file it was given, not at the index.
	f := filepath.Join(t.TempDir(), "r.json")
	writeTrace(t, f, callsOf(false, gave1("1|2", "3|nil")))
	has(t, printed(t, func() { behaviourCommand([]string{"p.f", "-t", f}) }), "Seen in this recording, not promised: 1 call.", "f(a=1, b=2) -> 3, nil")
}

// A closure has one name everywhere, which can be given back to codetrace, and what is the same for all matches is said once.
func TestBehaviourNames(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{"go.mod": "module yard\n\ngo 1.25\n", "a/a.go": `package a

func Lift(n int) int {
	f := func(k int) int { return k + 1 }
	return f(n)
}
`, "b/b.go": `package b

func Lift(n int) int { return n * 2 }
`, "all_test.go": `package yard

import (
	"testing"

	"yard/a"
	"yard/b"
)

func TestAll(t *testing.T) { a.Lift(1); b.Lift(2) }
`})
	indexed(t, dir, nil)
	printed(t, func() { indexCommand([]string{"record", "-dir", dir, "-run", "^TestAll$"}) })
	ix := must1(openIndex(dir))
	tr := must1(ix.trace(0))
	names := 0
	for i := range tr.Nodes {
		if fns, err := ix.find(tr.name(i)); err != nil || len(fns) != 1 || ix.fname(fns[0]) != tr.name(i) {
			t.Errorf("%s: %v %v", tr.name(i), fns, err)
		} else if tr.name(i) == "a.Lift.func1" {
			names++
		}
	}
	if names != 1 {
		t.Error("no closure was recorded")
	}
	s := printed(t, func() { behaviourCommand([]string{"-dir", dir, "Lift"}) })
	if strings.Count(s, "Seen, not promised") != 2 || strings.Count(s, waySays) != 1 || strings.Count(s, "R1#4 is call 4") != 1 {
		t.Error(s)
	}
}
