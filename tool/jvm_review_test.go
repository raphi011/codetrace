package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A review of a module without git: its build directory is no change, true counts are proven and
// what the recording lacks is told, as is a failure that has nothing to do with the finding.
func TestJVMReview(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	must(os.MkdirAll(filepath.Join(dir, "target", "classes"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "target", "classes", "x"), nil, 0o600))
	add := t.TempDir()
	const file = "src/test/java/traps/DriveTest.java"
	must(os.MkdirAll(filepath.Join(add, filepath.Dir(file)), 0o700))
	must(os.WriteFile(filepath.Join(add, file), []byte("package traps;\n\nclass DriveTest {\n    @org.junit.jupiter.api.Test void drives() {\n        Many.drive(2000);\n        throw new IllegalStateException(\"nothing to do with it\");\n    }\n}\n"), 0o600))
	f := filepath.Join(t.TempDir(), "review.json")
	review([]string{"start", "-t", f, "-dir", dir})
	said := printed(t, func() {
		review([]string{"run", "often", "-t", f, "-run", "DriveTest.drives", "-add", add, "-times", "1", "-timeout", "5m"})
	})
	has(t, said, "nothing to do with it", "are counted, not recorded")
	r := openReview(f)
	x := r.find("often")
	_, _, _, c := x.Proof.Before[0].shows("traps.Many.drive")
	line := x.Proof.Before[0].Fns[x.Proof.Before[0].Nodes[c[0]].Fn].Line
	claim := func(n, want string) error {
		x.Claims = Claims{ID: "often", Kind: "bug", Severity: "low", Title: "It steps often", Claim: "It called step too often.", Actual: &Ev{Call: c[0], Check: "calls", Fn: "traps.Many.step", Value: text(n)},
			Expected: Expected{Value: text(want), Direction: "fewer"}, Story: []Step{{Title: "Drive", Text: "It drives.", Show: []Show{{Call: c[0], From: line, To: line + 3}}}}}
		return x.check(r.Root)
	}
	if err := claim("1000", "5"); err == nil {
		t.Error("the number of recorded calls passes")
	}
	if err := claim("2000", "5"); err != nil {
		t.Fatal(err)
	}
	has(t, printed(t, r.list), "often  bug", "2000 times", "it failed with: IllegalStateException: nothing to do with it", "are counted, not recorded")
	has(t, pageOf(t, r.page(f), nil), "nothing to do with it", "are counted, not recorded")
}

func TestUnits(t *testing.T) {
	for in, want := range map[string]string{"": "\"\"", " ": "\" \"", "a\n": "\"a\\n\"", "a b": "a b"} {
		if got := units(Ev{}, in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
	if s := why("=== RUN   TestX\n    x_test.go:3: got 1\n--- FAIL: TestX (0.00s)\nFAIL\nFAIL\tm\t0.1s\n"); s != "x_test.go:3: got 1" || strings.Contains(s, "FAIL") {
		t.Error(s)
	}
}
