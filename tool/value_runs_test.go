package main

import "testing"

// 7 ×5 in a list stands for five elements.
func TestRuns(t *testing.T) {
	for _, x := range []struct{ v, path, want string }{
		{"[7 ×5, 8]", "[1]", "7"}, {"[7 ×5, 8]", "[4]", "7"}, {"[7 ×5, 8]", "[5]", "8"}, {"[7 ×5, 8]", "[6]", ""},
		{"[[1, 2] ×4]", "[3][1]", "2"}, {`[{a: "x"} ×4]`, "[2].a", `"x"`},
		{`["x ×5", 1]`, "[1]", "1"}, {`["a" NUL ×90, 1]`, "[0]", `"a" NUL ×90`}, {`["a" NUL ×90, 1]`, "[1]", "1"}, {`["a" NUL ×90 ×4, 1]`, "[3]", `"a" NUL ×90`},
		{"map{k: [0 ×9, 1]}", `.k[9]`, "1"}, {`map{"k": [0 ×9]}`, `["k"][8]`, "0"},
		{"[1, 2, … 98 more]", "[1]", "2"}, {"[1, 2, … 98 more]", "[2]", ""},
	} {
		if got, ok := field(x.v, x.path); got != x.want || ok != (x.want != "") {
			t.Errorf("%s%s is %s, %v", x.v, x.path, got, ok)
		}
	}
	for _, x := range []struct {
		a, b string
		same bool
	}{
		{"[7 ×5, 8]", "[7, 7, 7, 7, 7, 8]", true}, {"[7 ×5, 8]", "[7 ×4, 8, 8]", false}, {"[7 ×5]", "[7 ×6]", false},
		{"[1.0 ×2, 1.00 ×2]", "[1 ×4]", true}, {"[]", "[1]", false}, {"[1 ×5, 2 ×5]", "[1 ×4, 1, 2, 2 ×4]", true},
	} {
		if got := equal(x.a, x.b, false); got != x.same {
			t.Errorf("%s and %s: %v", x.a, x.b, got)
		}
	}
	if s := differ("[7 ×5]", "[7 ×6]", false, nil).String(); s != " was 5 elements, there 6 elements" {
		t.Error(s)
	}
}
