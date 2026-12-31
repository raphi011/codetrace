package main

import (
	"fmt"
	"strings"
	"testing"
)

// More calls than are recorded are counted, each with who made it, and shown where they were made.
func TestJavaCounts(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	tr := recorded(t, "-dir", dir, "-run", "ManyTest")
	checkJVM(t, tr, 4, nil)
	at := func(name string, k int) int {
		_, _, _, calls := tr.shows("traps.Many." + name)
		if len(calls) <= k {
			t.Fatalf("%s has %d calls", name, len(calls))
		}
		return calls[k]
	}
	for _, x := range []struct {
		in     string
		k      int
		fn     string
		n      int
		refuse int
	}{
		{"drive", 0, "step", 2000, 1000},
		{"drive", 0, "rare", 500, 0},
		{"drive", 1, "step", 3, 0},
		{"pass", 0, "check", 1101, 1000},
		{"pass", 0, "guarded", 0, 1},
		{"threads", 0, "spawn", 1005, 1000},
		{"threads", 0, "leaf", 1005, 1000},
	} {
		e := Ev{Call: at(x.in, x.k), Check: "calls", Fn: "traps.Many." + x.fn, Value: text(fmt.Sprint(x.n))}
		if err := tr.prove(&e); err != nil {
			t.Errorf("%s in %s: %v", x.fn, x.in, err)
		}
		if e.Value = text(fmt.Sprint(x.refuse)); tr.prove(&e) == nil {
			t.Errorf("%s in %s: %d passes too", x.fn, x.in, x.refuse)
		}
	}
	// A method reference is called later, and threads that are only counted can go on.
	for in, x := range map[string][2]string{"guarded": {"check", "1200"}, "late": {"leaf", "1"}} {
		for _, n := range []text{"0", "1", "2", text(x[1])} {
			if err := tr.prove(&Ev{Call: at(in, 0), Check: "calls", Fn: "traps.Many." + x[0], Value: n}); err == nil && string(n) != x[1] {
				t.Errorf("%s in %s: %s passes, and it was %s", x[0], in, n, x[1])
			}
		}
	}
	if _, _, _, c := tr.shows("traps.Many.leaf"); tr.Nodes[c[len(c)-1]].Up != at("late", 0) {
		t.Error("the calls of an earlier test count for a later one")
	}
	d := at("drive", 0)
	line := tr.Fns[tr.Nodes[d].Fn].Line + 3
	s := printed(t, func() { tr.print(d, 1500, false) })
	for _, w := range []string{
		fmt.Sprintf("s += step(i);\n         => + 1 more call of traps.Many.step at line %d, counted but not recorded", line),
		"round 1500 of 2000",
		"+ 500 more calls of traps.Many.rare inside of such calls, counted but not recorded",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("show has no %q in\n%s", w, s)
		}
	}
	for _, e := range []Ev{ // what came after the call that threw
		{Call: at("pass", 0), Check: "not_run", Line: tr.Fns[tr.Nodes[at("pass", 0)].Fn].End - 1},
		{Call: at("guarded", 0), Check: "ran", Line: tr.Fns[tr.Nodes[at("guarded", 0)].Fn].Line + 8},
		{Call: at("pass", 0), Check: "panicked"},
	} {
		if err := tr.prove(&e); err != nil {
			t.Error(err)
		}
	}
	if s := strings.Join(tr.uncalled(tr.Nodes[d].Rest, 0, 1<<40), "\n"); s != fmt.Sprintf("+ 1000 more calls of traps.Many.step at line %d, counted but not recorded\n+ 500 more calls of traps.Many.rare inside of such calls, counted but not recorded", line) {
		t.Errorf("outline: %s", s)
	}
}
