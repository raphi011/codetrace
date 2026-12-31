package main

import (
	"slices"
	"strings"
	"testing"
)

// TestJVMEarly records coroutines that go on in another thread before the first has left them. The example makes it wait,
// so this comes in the same order each time.
func TestJVMEarly(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	// The lines have a comment that says which one it is.
	dir := jvmProject(t, "jvm-kotlin", "gradle")
	for _, c := range []struct {
		name string
		want []string // each call, what it returned, and where it waited
	}{
		{"again", []string{"again 3 | first | then | once more"}},
		{"twice", []string{"twiceHanded 12 | outer | inner"}},
		{"calls", []string{"calls 6 | hands on | then", "handsOn 5 | it leaves"}},
		{"left", []string{"left.lambda1 7 | ?", "stays 7 | ?", "idle  open"}}, // where it waited was never told
	} {
		tr := recorded(t, "-dir", dir, "-pkg", ":core", "-run", "EarlyTest."+c.name)
		if tr.Test != "passed" || len(tr.Check.Mismatches) > 0 {
			t.Errorf("%s: %v", c.name, tr.Check.Mismatches)
		}
		var got []string
		for i, n := range tr.Nodes {
			s := strings.TrimPrefix(tr.name(i), "shop.") + " " + strings.Join(n.Out, "")
			for _, w := range n.Waits {
				if w[0] > w[1] {
					t.Errorf("%s: %s waited from %d to %d", c.name, s, w[0], w[1])
				}
				at := "?"
				if w[2] > 0 {
					_, at, _ = strings.Cut(tr.lines(tr.Fns[n.Fn].File).raw[w[2]-1], "// ")
				}
				s += " | " + at
			}
			if n.Open {
				s += " open"
			}
			got = append(got, s)
		}
		if c.name == "calls" { // what handed its continuation on ends when its caller goes on, and not with the recording
			at := func(name string) Node {
				return tr.Nodes[slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.Fns[n.Fn].Name == name })]
			}
			if a, b := at("handsOn"), at("calls"); a.To > b.Waits[1][0] {
				t.Errorf("handsOn ended at %d, after its caller waited again at %d", a.To, b.Waits[1][0])
			}
		}
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: no %q in\n%s", c.name, w, strings.Join(got, "\n"))
			}
		}
	}
}
