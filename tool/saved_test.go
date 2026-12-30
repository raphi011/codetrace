package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// loses saves a recording, opens it again, and tells what it then says of a line, a round, a loop or the end of a call that it
// didn't say before, or what the page shows. TestMain asks this of every recording that a test makes.
func loses(a *Trace) string {
	raw, err := json.Marshal(a)
	must(err)
	b := &Trace{}
	if err := json.Unmarshal(raw, b); err != nil {
		return fmt.Sprintf("%s: %v", a.Title, err)
	}
	page := func(t *Trace) string {
		c := *t
		c.Why = oneLine(c.Why) // as what opens a file does
		s, err := json.Marshal(dataOf(&c, nil))
		must(err)
		return string(s)
	}
	if x, y := page(a), page(b); x != y {
		k := 0
		for k < min(len(x), len(y)) && x[k] == y[k] {
			k++
		}
		return fmt.Sprintf("%s: the page has %.200q and then %.200q", a.Title, x[max(0, k-80):], y[max(0, k-80):])
	}
	seen := map[int]int{}
	for i, n := range a.Nodes {
		if seen[n.Fn]++; seen[n.Fn] > 30 {
			continue
		}
		f := a.Fns[n.Fn]
		for l := f.Line; l <= f.End; l++ {
			for r := 0; r < 20; r++ {
				more := false
				for _, c := range []string{"ran", "not_run", "rounds", "panicked", "returned"} {
					x, y := a.prove(&Ev{Check: c, Call: i, Line: l, Round: r}), b.prove(&Ev{Check: c, Call: i, Line: l, Round: r})
					if more = more || c == "ran" && r > 0 && x == nil || r == 0; fmt.Sprint(x) != fmt.Sprint(y) {
						return fmt.Sprintf("%s: %s, line %d of call %d, round %d: %v, and then %v", a.Title, c, l, i, r, x, y)
					}
				}
				if k := a.loopOf(i, l); k < 0 || r > 0 && r >= len(a.rounds(i, a.Loops[k], n.From, n.To+1)) {
					break
				}
			}
		}
	}
	return ""
}

// A column that was left is in the file, and one from before that has none.
func TestSavedColumn(t *testing.T) {
	p := &Program{Files: map[string]string{"a.x": "def f(n):\n  a or b\n  c\n"}, Fns: []Fn{{Name: "f", File: "a.x", Line: 1, Body: 1, End: 3}},
		Segs: []Seg{{A: [2]int{2, 1}, B: [2]int{4, 1}}, {A: [2]int{2, 8}, B: [2]int{2, 9}}}}
	tr := played(t, p, nil, event{K: "e"}, event{K: "b", ID: 1}, event{K: "p", CS: []string{"a.x:2"}, Col: 3})
	if s := loses(tr); s != "" {
		t.Error(s)
	}
	for name, end := range map[string][]event{"never resumed": nil, "dropped": {{K: "d", Tok: 1}}} { // where it waits says how far it got
		tr := played(t, p, nil, append([]event{{K: "e"}, {K: "b", ID: 1}, {K: "s", CS: []string{"a.x:2"}, Col: 3, Tok: 1}}, end...)...)
		if s := loses(tr); s != "" {
			t.Error(s)
		}
		if got := fmt.Sprint(tr.Nodes[0].Stops); !strings.HasSuffix(got, " 2 0 3]]") {
			t.Errorf("%s: %s", name, got)
		}
	}
	b, err := json.Marshal(tr.Nodes[0].Stops)
	must(err)
	if string(b) != "[[3,2,0,3]]" {
		t.Errorf("%s", b)
	}
	var old []stop
	must(json.Unmarshal([]byte("[[3,2,0]]"), &old))
	if b, _ = json.Marshal(old); string(b) != "[[3,2,0]]" {
		t.Errorf("%s", b)
	}
}
