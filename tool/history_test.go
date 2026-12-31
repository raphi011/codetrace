package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// story is a history in short: how each entry came, and with what. The line of a change is only there if it is proven.
func (o *Object) story() (s []string) {
	for _, e := range o.Entries {
		x := e.Kind
		if e.Field != "" {
			x += fmt.Sprintf(" %s %s -> %s", e.Field, tidy(e.Old), tidy(e.New))
		} else {
			x += " " + e.How
		}
		if e.Kind == "set" {
			x += fmt.Sprintf(" @%d", e.Line)
		}
		if e.Mixed {
			x += " mixed"
		}
		if e.Blind {
			x += " blind"
		}
		if e.Kind != "last" && e.Kind != "inside" {
			s = append(s, x)
		}
	}
	return
}

// where the line with a text is in the example, which no other line has.
func shopLine(t *testing.T, text string) int {
	t.Helper()
	b, err := os.ReadFile("testdata/objects/shop.go")
	must(err)
	at := 0
	for i, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, text) {
			if at > 0 {
				t.Fatalf("%q is there twice", text)
			}
			at = i + 1
		}
	}
	return at
}

// all objects of a type.
func (t *Trace) objectsOf(typ string) (os []*Object) {
	for i := range t.Objects.List {
		if o := &t.Objects.List[i]; strings.HasSuffix(o.Type, typ) {
			os = append(os, o)
		}
	}
	return
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n  %s\nwant\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestHistoryGo(t *testing.T) {
	if apart(t) {
		return
	}
	at := func(text string) int { return shopLine(t, text) }
	tr := func(name string) *Trace {
		return recorded(t, "-dir", "testdata/objects", "-skip", "ledger", "-redact", "^token$", "-run", "^Test"+name+"$")
	}
	set := func(field, old, now, line string) string {
		return fmt.Sprintf("set %s %s -> %s @%d", field, old, now, at(line))
	}

	life := tr("Life").objectsOf("Order")
	same(t, "from new to paid", life[0].story(), "first out", "passed in",
		"set Items nil -> [Item #4]"+fmt.Sprintf(" @%d", at("o.Items = append")), set("Total", "0", "10", "o.Total += price"),
		"passed in", "passed in", set("Status", `"new"`, `"paid"`, "o.Status = \"paid\""), "returned out")

	twins := tr("Twins").objectsOf("Order")
	if len(twins) != 2 {
		t.Fatalf("%d orders, want two that are equal", len(twins))
	}
	same(t, "a twin", twins[0].story(), "first out", "passed in", "passed in")
	same(t, "the other one", twins[1].story(), "first out", "passed in", set("Status", `"new"`, `"paid"`, "b.Status = \"paid\""), "passed in")

	copies := tr("Copies").objectsOf("Order")
	if len(copies) != 3 {
		t.Fatalf("%d orders, want one and two copies", len(copies))
	}
	same(t, "what was copied", copies[0].story(), "first at", "passed in")
	same(t, "the copy", copies[1].story(), "first at", set("Status", `"new"`, `"copy"`, "not a's"), "passed in")
	same(t, "a parameter", copies[2].story(), "first at", set("Status", "", `"changed in the copy"`, "changed in the copy"), "passed in")

	same(t, "a variable", tr("Variable").objectsOf("Order")[0].story(), "first at", "passed in", set("Total", "0", "7", "o.Total = 7"),
		set("Status", `"new"`, `"done"`, "= \"done\""), "passed in")

	x := tr("Aliases")
	same(t, "an alias", x.objectsOf("Order")[0].story(), "first out", set("Status", `"new"`, `"by alias"`, "= \"by alias\""), "passed in", "passed in",
		set("Ship.City", `""`, `"Rome"`, "= \"Rome\""), set("Customer", "Customer #2", "Customer #4", "equal to the one before"), "passed in")
	same(t, "what is in it", x.objectsOf("Customer")[0].story(), "first out", set("Name", `"Ada"`, `"Grace"`, "c.Name ="), set("Home.City", `""`, `"Paris"`, "c.Home.City ="))

	x = tr("Maps")
	same(t, "a map", x.objectsOf("map")[0].story(), "first at", "passed in", `changed ["jam"]  -> 1`, `changed ["tea"] 1 -> 2`, "passed in", `changed ["tea"] 2 -> `, "passed in")
	list := x.objectsOf("Order")
	same(t, "an element", list[0].story(), "first at", "passed in", "passed in")
	same(t, "its copy in the longer list", list[1].story(), "first in", `changed Status "new" -> "moved"`, "passed in")

	items := tr("Reuse").objectsOf("Item")
	if len(items) != 200 {
		t.Errorf("%d items, want 200: one that is gone isn't the next one at its address", len(items))
	}
	for _, o := range items {
		same(t, "one of many", o.story(), "first in", set("N", "1", "2", "i.N++"))
	}

	fewObjects(t, 3, func() *Trace { return tr("Reuse") })

	x = tr("Hidden")
	same(t, "changed in a file that is left out", x.objectsOf("Entry")[0].story(), "first at", "passed in", `changed State "open" -> "closed"`, "passed in", "passed in")
	same(t, "through a pointer to a field", x.objectsOf("Order")[0].story(), "first out", "passed in", set("Status", `"new"`, `"booked"`, "o.Status = s"), "passed in",
		set("Notes", "nil", `["a"]`, "o.Notes, \"a\")"), `changed Status "booked" -> "reset"`, "passed in")

	n := 0
	for _, e := range tr("Together").objectsOf("Order")[0].Entries {
		if e.Field == "" {
			continue
		}
		if n++; e.Kind != "set" || e.Mixed || e.New != fmt.Sprint(n) || e.Old != fmt.Sprint(n-1) {
			t.Errorf("with a lock each step is known, but %d is %+v", n, e)
		}
	}
	if n != 80 {
		t.Errorf("%d changes in all goroutines, want 80", n)
	}

	nodes := tr("Links").objectsOf("node")
	same(t, "lines that change what they go through", nodes[0].story(), "first at", fmt.Sprintf("set next nil -> node #1 @%d", at("a.next = a")), "changed next node #1 -> node #2",
		"changed val 1 -> 7", "passed in", "changed val 7 -> 9", "passed in")
	same(t, "the other one", nodes[1].story(), "first at", set("val", "2", "5", "a.next.val = 5"), "passed in", "passed in")

	x = tr("Cut")
	o := x.objectsOf("Order")[0]
	same(t, "what is blind", o.Blind, "Notes", "Token")
	if i := slices.IndexFunc(o.Entries, func(e Entry) bool { return e.Field == "Token" }); i < 0 || !o.Entries[i].Blind || o.Entries[i].New != redacted {
		t.Errorf("a line set the token, which is redacted: %+v", o.Entries)
	}
	b, _ := json.Marshal(x.Objects)
	if strings.Contains(string(b), `"two`) || strings.Contains(string(b), "changed behind") {
		t.Error("a history has what is hidden")
	}

	said := printed(t, func() { x.printHistory(o, false) })
	has(t, said, "so whether it changed is unknown", "changes can be missing: Notes, Token")
}

// What threads read at the same time has no order, and what is cut says nothing.
func TestHistory(t *testing.T) {
	p := func() *Program {
		p := kt("fun a(o) {\n  x\n  y\n}\n", []Fn{{Name: "a", Line: 1, Body: 1, End: 4, Params: []string{"o"}, Results: []string{""}}}, [][5]int{{0, 1, 11, 4, 1}})
		p.Objects = true
		return p
	}
	play := func(t *testing.T, es ...event) *Trace {
		tr := played(t, p(), nil, es...)
		tr.follow()
		return tr
	}
	in := func(g int, v string) event { return event{K: "e", G: g, In: []string{v}} }
	out := func(g int, v string) event { return event{K: "x", G: g, In: []string{v}} }
	val := func(g int, v string) event { return event{K: "v", G: g, ID: 2, N: []string{"o"}, In: []string{v}} }
	sets := func(g int, v string) event {
		return event{K: "v", G: g, ID: 3, N: []string{"o.s"}, In: []string{v}, Set: []string{"1.s"}}
	}
	lag := func(n int, e event) event { e.Lag = n; return e }

	for _, c := range []struct {
		what string
		es   []event
		want []string
	}{
		{"one after another", []event{in(1, "T#1{s: 1}"), in(2, "T#1{s: 1}"), sets(1, "2"), val(2, "T#1{s: 2}"), out(1, "T#1{s: 2}"), out(2, "T#1{s: 3}")},
			[]string{"first in", "passed in", "set s 1 -> 2 @3", "changed s 2 -> 3"}},
		{"an old value that was logged late", []event{in(1, "T#1{s: 1}"), in(2, "T#1{s: 1}"), sets(1, "2"), lag(1, val(2, "T#1{s: 1}")), out(1, "T#1{s: 2}")},
			[]string{"first in", "passed in", "set s 1 -> 2 @3", "changed s 2 -> 1 mixed", "changed s 1 -> 2 mixed"}},
		{"another number is another object", []event{in(1, "T#1{s: 1}"), val(1, "T#2{s: 2}"), out(1, "T#1{s: 1}")}, []string{"first in"}},
		{"no number", []event{in(1, "T#1{s: 1}"), val(1, "T{s: 2}"), out(1, "T#1{s: 1}")}, []string{"first in"}},
		{"in a text", []event{in(1, "T#1{s: \"T#1{s: 2}\"}"), out(1, "T#1{s: \"T#1{s: 2}\"}")}, []string{"first in"}},
		{"cut", []event{in(1, "T#1{s: [1, 2, … 9 more]}"), val(1, "T#1{s: …}"), out(1, "T#1{s: [1, 2, … 9 more]}")}, []string{"first in"}},
		{"cut, but longer", []event{in(1, "T#1{s: [1, 2, … 9 more]}"), out(1, "T#1{s: [1, 2, … 10 more]}")}, []string{"first in", "changed s [1, 2, … 9 more] -> [1, 2, … 10 more]"}},
		{"cut, but it begins differently", []event{in(1, `T#1{s: "ab"…}`), out(1, `T#1{s: "ac"…}`)}, []string{"first in", `changed s "ab"… -> "ac"…`}},
		{"the rest of a text", []event{in(1, `T#1{s: "ab"…}`), out(1, `T#1{s: "abc"}`)}, []string{"first in"}},
		{"redacted", []event{in(1, "T#1{s: ‹redacted›}"), sets(1, "‹redacted›"), out(1, "T#1{s: ‹redacted›}")}, []string{"first in", "set s ‹redacted› -> ‹redacted› @3 blind"}},
		{"a key that may be behind the cut", []event{in(1, "map#1{1: 1, … 3 more}"), val(1, "map#1{1: 1, 2: 2, 3: 3, 4: 4}"), out(1, "map#1{1: 1}")},
			[]string{"first in", "changed [2] 2 -> ", "changed [3] 3 -> ", "changed [4] 4 -> "}},
		{"a struct in it that has another type", []event{in(1, "T#1{s: A{x: 1}}"), val(1, "T#1{s: B{x: 1}}"), out(1, "T#1{s: null}")},
			[]string{"first in", "changed s {x: 1} -> {x: 1}", "changed s {x: 1} -> null"}},
		{"what is in it is an object, too", []event{in(1, "T#1{s: U#2{n: 1}}"), out(1, "T#1{s: U#2{n: 2}}")}, []string{"first in"}},
	} {
		tr := play(t, c.es...)
		same(t, c.what, tr.Objects.find(1).story(), c.want...)
	}

	tr := play(t, in(1, `T#1{s: U#2{n: "#3{"}, l: [U#4{n: 1} ×5, 6], m: map#5{K#6{a: 1}: 2}}`), out(1, "null"))
	if v := tr.Nodes[0].In[0]; v != `T{s: U{n: "#3{"}, l: [U{n: 1} ×5, 6], m: map{K{a: 1}: 2}}` {
		t.Errorf("the numbers aren't a part of the value: %s", v)
	}
	if e := tr.Objects.List[0].Entries[0]; e.New != `T{s: U #2, l: [U #4 ×5, 6], m: map #5}` {
		t.Errorf("what is an object is only named: %s", e.New)
	}
	for _, v := range []string{"T{", "T#1{s", "T#1{s: [1, 2", "{}}", "struct { A int }{A: 1}", "chan struct {}", "[[}", "[1} 2]", "map#1{", "error(\"a#1{\")", "#1{", ", ", "T#1{s: 1}, 2", "a: b{"} {
		if x := objectsIn(v); tagged.ReplaceAllString(v, "") != x.text && strings.ReplaceAll(v, "#1{", "{") != x.text {
			t.Errorf("%q is read as %q", v, x.text)
		}
	}
	for _, e := range []event{{K: "v", ID: 2, N: []string{"a"}, In: []string{"1"}, Set: []string{"s"}}, {K: "v", ID: 2, N: []string{"a"}, In: []string{"1"}, Set: []string{"", "1.s"}},
		{K: "v", ID: 2, N: []string{"a"}, In: []string{"1"}, Set: []string{"0.s"}}, {K: "v", ID: 2, N: []string{"a"}, In: []string{"1"}, Lag: 9}} {
		b, _ := json.Marshal(e)
		if _, err := p().event([]byte(regexp.MustCompile(`"Q":0`).ReplaceAllString(string(b), `"q":3`)), texts{}); err == nil {
			t.Errorf("%s is taken", b)
		}
	}
}

// What is left out is counted by its reason: that an object never changed is only said of those that were compared.
func TestHistoryLimits(t *testing.T) {
	p := kt("fun a(o) {\n  x\n}\n", []Fn{{Name: "a", Line: 1, Body: 1, End: 3, Params: []string{"o"}, Results: []string{""}}}, [][5]int{{0, 1, 11, 3, 1}})
	p.Objects = true
	es := []event{{K: "e", In: []string{"T#1{s: 1, in: U#2{n: 1}}"}}, {K: "v", ID: 2, N: []string{"o.s"}, In: []string{"2"}, Set: []string{"900000.s"}}}
	for i := range maxInside + 4 {
		es = append(es, event{K: "e", In: []string{fmt.Sprintf("[%d, T#1{s: 1, in: U#2{n: 1}}]", i)}}, event{K: "x"})
	}
	for i := range maxObjects + 1 { // two of them have no place, after the first one and the one without a type
		s := strconv.Itoa(i + 3)
		es = append(es, event{K: "v", ID: 2, N: []string{"o"}, In: []string{"T#" + s + "{s: 1}"}}, event{K: "v", ID: 2, N: []string{"o"}, In: []string{"T#" + s + "{s: 2}"}})
	}
	tr := played(t, p, nil, append(es, event{K: "x"})...)
	tr.follow()
	if o := tr.Objects; len(o.List) != maxObjects || o.More != 1 || o.Over != 3 {
		t.Fatalf("%d objects, %d only inside, %d over the limit", len(o.List), o.More, o.Over)
	}
	same(t, "one that no value showed", tr.Objects.find(900000).story(), "first at", "set s  -> 2 @2")
	if s := tr.Objects.find(900000).name(); s != "unknown #900000" {
		t.Error(s)
	}
	said := printed(t, func() { tr.listObjects("", true) })
	has(t, said, "1 more was only seen inside others and never seen to change", "3 more objects were left out, whatever their type", "Nothing here tells whether they changed.", "(4 places where it was a part of something else left out)")
	said = printed(t, func() { tr.printHistory(tr.Objects.find(1), false) })
	has(t, said, "It was passed 34 times as a part of something else", "Left out: 4 more places where it was only a part")
}

// Each process counts its objects from 1.
func TestHistoryProcesses(t *testing.T) {
	p := kt("fun a(o) {\n  x\n}\n", []Fn{{Name: "a", Line: 1, Body: 1, End: 3, Params: []string{"o"}}}, [][5]int{{0, 1, 11, 3, 1}})
	p.Objects = true
	d := t.TempDir()
	must(os.Mkdir(filepath.Join(d, "events"), 0o700))
	for i := range 2 {
		must(os.WriteFile(filepath.Join(d, "events", fmt.Sprint(i, ".ndjson")), []byte(fmt.Sprintf(`{"q":1,"g":1,"k":"e","id":0,"in":["T#1{s: %d, u: U#2{}}"]}
{"q":2,"g":1,"k":"v","id":2,"n":["o.s"],"in":["5"],"set":["1.s"]}
{"q":3,"g":1,"k":"x","id":0,"in":["T#1{s: 5, u: U#2{}}"]}
`, i)), 0o600))
	}
	x := &recording{Program: p}
	must(x.check(Request{Out: d, Calls: callLimit}))
	tr, err := build(p, x.events, nil)
	must(err)
	tr.renumber()
	tr.follow()
	same(t, "the first", tr.Objects.find(1).story(), "first in", "set s 0 -> 5 @2")
	same(t, "that of the other process", tr.Objects.find(3).story(), "first in", "set s 1 -> 5 @2")
	if s := tr.Objects.find(3).Entries[0].New; s != "T{s: 1, u: U #4}" {
		t.Error(s)
	}
}

// A process says when it had no number for an object any more, which is optional. The calls are the same with or without.
func TestHistoryFull(t *testing.T) {
	read := func(objects bool, lines string) (*recording, error) {
		p := kt("fun a(o) {\n  x\n}\n", []Fn{{Name: "a", Line: 1, Body: 1, End: 3, Params: []string{"o"}}}, [][5]int{{0, 1, 11, 3, 1}})
		p.Objects = objects
		d := t.TempDir()
		must(os.Mkdir(filepath.Join(d, "events"), 0o700))
		must(os.WriteFile(filepath.Join(d, "events", "1.ndjson"), []byte(strings.ReplaceAll(lines, "|", "\n")), 0o600))
		x := &recording{Program: p}
		return x, x.check(Request{Out: d, Calls: callLimit})
	}
	const start, end = `{"q":1,"g":1,"k":"e","id":0,"in":["T#1{s: 1}"]}|`, `{"q":3,"g":1,"k":"x","id":0,"in":["T{s: 2}"]}|`
	x, err := read(true, start+`{"q":2,"g":0,"k":"u","id":1}|`+end)
	if err != nil || x.full != 1 || len(x.events) != 2 {
		t.Errorf("%d, %d events, %v", x.full, len(x.events), err)
	}
	if x, err := read(true, start+end); err != nil || x.full != 0 {
		t.Errorf("without it: %d, %v", x.full, err)
	}
	if _, err := read(true, start+`{"q":2,"g":0,"k":"u"}|`+end); err == nil {
		t.Error("it says after how many")
	}
	if _, err := read(false, start+`{"q":2,"g":0,"k":"u","id":1}|`+end); err == nil {
		t.Error("an adapter without objects has no such event")
	}
}

// The index keeps a whole recording. What it compares are the calls, and the numbers of objects are none of theirs.
func TestHistoryInIndex(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, nil)
	must(os.CopyFS(dir, os.DirFS("testdata/objects")))
	objectLimit = 1
	defer func() { objectLimit = 0 }()
	out := filepath.Join(t.TempDir(), "trace.json")
	record([]string{"-dir", dir, "-run", "^TestTwins$", "-o", out})
	tr, _, _ := open("test", []string{"-t", out}, nil)
	printed(t, func() { indexAdd([]string{"-dir", dir, out}) })
	ix := must1(openIndex(dir))
	back := must1(ix.trace(0))
	if a, b := jsonText(tr.Objects), jsonText(back.Objects); a != b || back.Objects.Full != 1 || len(back.Objects.List) == 0 {
		t.Errorf("the index has\n%s\nof\n%s", b, a)
	}
	was := jsonText(tr.digest())
	for i := range tr.Objects.List {
		tr.Objects.List[i].ID += 7
	}
	if now := jsonText(tr.digest()); now != was {
		t.Errorf("other numbers make it another recording:\n%s\n%s", was, now)
	}
	tr.Objects = nil // as an older codetrace made it
	if now := jsonText(tr.digest()); now != was {
		t.Errorf("without objects it is another recording:\n%s\n%s", was, now)
	}
}

// A recording from before has no history, and a made up one is refused.
func TestHistoryFiles(t *testing.T) {
	p := kt("fun a(o) {\n  x\n}\n", []Fn{{Name: "a", Line: 1, Body: 1, End: 3, Params: []string{"o"}}}, [][5]int{{0, 1, 11, 3, 1}})
	es := []event{{K: "e", In: []string{"T#1{s: 1}"}}, {K: "x", In: []string{"T#1{s: 1}"}}}
	old := played(t, p, nil, es...)
	if old.Objects != nil || old.Nodes[0].In[0] != "T#1{s: 1}" {
		t.Error("an adapter that doesn't say that it has objects has none")
	}
	p.Objects = true
	tr := played(t, p, nil, es...)
	tr.follow()
	b, err := json.Marshal(tr)
	must(err)
	back := &Trace{}
	must(json.Unmarshal(b, back))
	if x, y := fmt.Sprintf("%+v", back.Objects), fmt.Sprintf("%+v", tr.Objects); x != y {
		t.Errorf("%s\nis read as\n%s", y, x)
	}
	for what, change := range map[string][2]string{
		"no such call": {`"call":0,"how":"in"`, `"call":7,"how":"in"`},
		"no such line": {`"how":"in"`, `"how":"in","line":99`},
		"no such kind": {`"kind":"first"`, `"kind":"last seen"`},
		"no place":     {`"kind":"first"`, `"kind":"changed"`},
		"no number":    {`"list":[{"id":1`, `"list":[{"id":0`},
	} {
		s := strings.Replace(string(b), change[0], change[1], 1)
		if s == string(b) {
			t.Fatalf("%s: nothing to change in %s", what, b)
		}
		if json.Unmarshal([]byte(s), &Trace{}) == nil {
			t.Errorf("%s is taken", what)
		}
	}
}
