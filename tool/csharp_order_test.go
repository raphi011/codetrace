package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The program has to do the same as without a recorder, and in the same order. Its tests look closely.
func TestCSharpOrder(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	tr := recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "OrderTest")
	if c := tr.Check; tr.Test != "passed" || c.Tool != "Coverlet" || len(c.Mismatches) > 0 || c.Open > 0 {
		t.Errorf("%s %+v", tr.Test, c)
	}
	for _, n := range tr.Check.Notes {
		if strings.Contains(n, "isn't recorded") {
			t.Error(n)
		}
	}
	_, _, _, at := tr.shows("Traps.OrderTest.Assigning")
	got := map[string][]string{}
	for _, v := range tr.Nodes[at[0]].Vals {
		for i, n := range v.N {
			got[n] = append(got[n], v.V[i])
		}
	}
	for name, want := range map[string]string{
		"tail.Next": "{V: 2, Next: null}, {V: 3, Next: null}", "a[pos]": "7, 7, 1, 8", "a[pos--]": "9", "a[At()]": "", "node.V": "5",
		"Discount (assigned)": "150, 101, 99", "this[2] (assigned)": "5", "all[0]": "\"now\"", "s": "null, \"now\"",
	} {
		if s := strings.ReplaceAll(strings.Join(got[name], ", "), "Traps.OrderTest.Node", ""); s != want {
			t.Errorf("%s: %s, want %s", name, s, want)
		}
	}
	_, _, _, at = tr.shows("Traps.OrderTest.Filtering")
	var b strings.Builder
	tr.tree(at[0], 0, &b)
	for _, s := range []string{"OrderTest.Ask(s=\"no\", yes=false) -> false", "OrderTest.Counts() THREW AN EXCEPTION: \"Exception: count\"", "OrderTest.Inner(s=\"c\") THREW AN EXCEPTION: \"Exception: c\""} {
		if !strings.Contains(b.String(), "\n  "+s) {
			t.Errorf("Filtering doesn't show %s:\n%s", s, b.String())
		}
	}

	tr = recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "HidingTest", "-redact", "(?i)password|token|secret")
	tr.Files = nil // the source has them
	j, err := json.Marshal(tr)
	must(err)
	if s := string(j); tr.Test != "passed" || strings.Contains(s, "sesame") {
		t.Errorf("%s, and a secret is in the recording: %s", tr.Test, around(s, "sesame"))
	}
}

func around(s, x string) string {
	i := strings.Index(s, x)
	if i < 0 {
		return ""
	}
	return s[max(0, i-200):min(len(s), i+100)]
}
