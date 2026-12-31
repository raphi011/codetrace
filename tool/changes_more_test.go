package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A run whose folder is taken away ends with an error, and says nothing of the code.
func TestChangesGone(t *testing.T) {
	if apart(t) {
		return
	}
	file := func(n int) string { return fmt.Sprintf("package p\n\nfunc A() int { return %d }\n", n) }
	for _, when := range []string{"head: building", "recording test 1", "running that"} {
		dir := branch(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "a.go": file(1), "a_test.go": "package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n"}, map[string]string{"a.go": file(2)})
		commitAll(t, dir, "more")
		c := &Changes{Root: dir, Options: ChangeOptions{Tests: 5, Times: 1, Timeout: defaultLimit}}
		gone := false
		err := compareEnds(c, endsOf(dir, "", ""), golang{}, func(f string, a ...any) {
			if strings.Contains(fmt.Sprintf(f, a...), when) {
				gone = true
				must(wipe(must1(changesHome(dir))))
			}
		})
		if !gone || err == nil || !strings.Contains(err.Error(), "was removed while") {
			t.Errorf("at %q: %v, %v", when, gone, err)
		}
	}
}

// Changed versions make all tests count that are built with them.
func TestChangesVersions(t *testing.T) {
	if apart(t) {
		return
	}
	mod := func(at string) string {
		return "module shelf\n\ngo 1.25\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./" + at + "\n"
	}
	files := map[string]string{"go.mod": mod("one"),
		"one/go.mod": "module example.com/dep\n\ngo 1.25\n", "one/dep.go": "package dep\n\nfunc N() int { return 1 }\n",
		"two/go.mod": "module example.com/dep\n\ngo 1.25\n", "two/dep.go": "package dep\n\nfunc N() int { return 2 }\n",
		"a.go":            "package shelf\n\nimport \"example.com/dep\"\n\nfunc A() int { return dep.N() }\nfunc B() int { return 5 }\nfunc C() int { return B() }\n",
		"a_test.go":       "package shelf\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) { B() }\nfunc TestC(t *testing.T) { C() }\nfunc TestTurned(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"not 1\")\n\t}\n}\n",
		"alone/a.go":      "package alone\n\nfunc D() int { return 5 }\n",
		"alone/a_test.go": "package alone\n\nimport \"testing\"\n\nfunc TestD(t *testing.T) { D() }\n"}
	dir := branch(t, files, map[string]string{"go.mod": mod("two")})
	c, said := walked(t, dir, "-times", "1", "-n", "2")
	var l []string
	for _, x := range c.Tests {
		l = append(l, x.ID)
	}
	if fmt.Sprint(l) != "[. TestTurned . TestC]" {
		t.Errorf("recorded: %v", l)
	}
	if !c.fn("shelf.A").has("result: 1 -> 2") {
		t.Errorf("A: %v", c.fn("shelf.A"))
	}
	has(t, said, "go.mod changed, which decides what is built, so any test can differ for that, also those that weren't recorded", "TestTurned fails now", "The tests of 1 package weren't asked")
	if strings.Contains(said, "No test is known") {
		t.Error("tests are known")
	}

	put1(dir, "go.mod", "// A comment.\n"+files["go.mod"])
	c, said = walked(t, dir, "-times", "1")
	if strings.Contains(said, "any function can do something else") {
		t.Error("it says both")
	}
	if has(t, said, "go.mod changed, but all tests are still built with the same versions", "no test is built with anything else for that"); len(c.Tests) > 0 {
		t.Errorf("recorded for a comment: %v", c.Tests)
	}
	if t.Failed() {
		t.Log(said)
	}
}

// Where a recording lacks the type of a value, that no difference was seen doesn't stand alone.
func TestChangesUntyped(t *testing.T) {
	if apart(t) {
		return
	}
	head := `package loose

import (
	"errors"
	"fmt"
)

type Box[V any] struct{ V V }
type Warm float64
type Cold float64
type Pair struct {
	Name string
	V    any
}
type Fresh struct{ N int }

func (f *Fresh) Get() int { return f.N }

var errBase = errors.New("base")

func Num() any             { return int64(1) }
func Kind() any            { return Warm(1) }
func List() any            { return []int64{1} }
func Boxed() any           { return Box[int64]{1} }
func In() Pair             { return Pair{"a", int64(1)} }
func Deep() any            { return []any{"a"}[0].(string) != "" }
func Wrapped() error       { return fmt.Errorf("x: %v", errBase) }
func Plain() (int, string) { return 0 + 1, "a" }
func Known() any           { return Fresh{1} }
func Take(v any) int       { return 0 + 1 }
func Array() [2]any        { return [2]any{Fresh{1}, int64(1)} }
func Two() [1]*Fresh       { return [1]*Fresh{{1}} }
func Made() *Fresh         { return &Fresh{1} }
`
	base := strings.NewReplacer("int64", "int", "Warm(1)", "Cold(1)", "%v", "%w", "0 + 1", "1", "Fresh", "Old", `!= ""`, `> ""`).Replace(head)
	tests := "package loose\n\nimport \"testing\"\n\nfunc TestAll(t *testing.T) {\n\tNum()\n\tKind()\n\tList()\n\tBoxed()\n\tIn()\n\tDeep()\n\tWrapped()\n\tPlain()\n\tKnown()\n\tTake(1)\n\tArray()\n\tTwo()\n\tMade().Get()\n}\n"
	c, said := walked(t, branch(t, map[string]string{"go.mod": "module loose\n\ngo 1.25\n", "a.go": base, "a_test.go": tests}, map[string]string{"a.go": head}), "-times", "1")
	for name, want := range map[string]string{"Num": "type of result,", "Kind": "type of result,", "List": "type of result,", "Boxed": "type of result,", "In": "type of result.V,", "Deep": "type of result,", "Wrapped": "only the text of errors", "Take": "type of v,", "Array": "type of result[1],", "Two": "", "Plain": "", "Known": "", "Made": "", "Fresh.Get": ""} {
		f := c.fn("loose." + name)
		more := strings.Join(f.More, "; ")
		if f.State != sameSeen || want != "" && !strings.Contains(more, want) || want == "" && (strings.Contains(more, "whole type") || strings.Contains(more, "only the text")) {
			t.Errorf("%s: %s %q", name, f.State, more)
		}
	}
	if f := c.fn("loose.Fresh.Get"); f.Was != "loose.Old.Get" {
		t.Errorf("the method was %q", f.Was)
	}
	if strings.Contains(said, ", gone\n") {
		t.Error("something is gone")
	}
	if t.Failed() {
		t.Log(said)
	}
}

// Without the types of the code, the head of a function tells whether something can be of any type.
func TestUntyped(t *testing.T) {
	same := func(t *Trace, i int) string { return "p" + t.Fns[i].Name }
	for _, x := range []struct{ lang, head, call, want string }{
		{"jvm", "Object f() {", "0 F -> 1", "[result]"},
		{"jvm", "int f() {", "0 F -> 1", "[]"},
		{"jvm", "Object f() {", "0 F -> shop.Item{N: 1}", "[]"},
		{"csharp", "object F() {", "0 F -> [1]", "[result]"},
		{"csharp", "object F() {", "0 F -> null", "[]"},
		{"python", "def f():", "0 F -> 1", "[]"},
	} {
		run := func() *Trace {
			tr := madeRun(x.call)
			tr.Lang.ID, tr.Files["f.go"] = x.lang, x.head
			return tr
		}
		c := &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}}
		c.add(0, []*Trace{run()}, []*Trace{run()}, same, same, func(string) map[int]int { return nil })
		if s := fmt.Sprint(c.fns["pF"].bare); s != x.want {
			t.Errorf("%s, %s %s: %s", x.lang, x.head, x.call, s)
		}
	}
}

// What only new tests run has nothing to be compared with. That is no trouble.
func TestChangesOnlyNew(t *testing.T) {
	if apart(t) {
		return
	}
	dir := branch(t, map[string]string{"go.mod": "module bag\n\ngo 1.25\n", "a.go": "package bag\n\nfunc A() int { return 1 }\n", "a_test.go": "package bag\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n"},
		map[string]string{"a.go": "package bag\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n", "b_test.go": "package bag\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) { B() }\n"})
	c, said := walked(t, dir, "-times", "1")
	has(t, said, "The recorded test is new and doesn't run with the old code, so there is nothing to compare.", "can't run with the old code: ./b_test.go:5:28: undefined: B\n")
	if c.Warn != nil || strings.Contains(said, "build failed") {
		t.Errorf("warnings: %q\n%s", c.Warn, said)
	}
}

// Several places where two branches parted: what to know before one is chosen, and after.
func TestChangesPlaces(t *testing.T) {
	dir := branch(t, map[string]string{"a.go": "package a\n"}, nil)
	at := func(ref string) string { return strings.TrimSpace(must1(gitOut(dir, "rev-parse", ref))) }
	put1(dir, "w", "w")
	commitAll(t, dir, "by work")
	mine := at("HEAD")
	git(t, dir, "checkout", "-q", "main")
	for _, x := range []string{"1", "2"} {
		put1(dir, "m"+x, x)
		commitAll(t, dir, "by main "+x)
	}
	theirs := at("HEAD")
	git(t, dir, "merge", "-q", "-m", "work into main", "work")
	git(t, dir, "checkout", "-q", "work")
	git(t, dir, "merge", "-q", "-m", "main into work", theirs)
	put1(dir, "more", "more")
	commitAll(t, dir, "more")
	_, _, _, err := bothEnds(dir, "", "", nil)
	if err == nil {
		t.Fatal("it takes one of several")
	}
	has(t, err.Error(), "-base "+mine[:10]+" (by work): 2 commits that both have through "+theirs[:10]+" by main 2", "-base "+theirs[:10]+" (by main 2): 1 commit that both have through "+mine[:10]+" by work")
	_, _, warn, err := bothEnds(dir, theirs[:10], "", nil)
	must(err)
	has(t, strings.Join(warn, "\n"), theirs[:10]+" is only one of 2 places where HEAD and main parted", "1 commit that both have through "+mine[:10])
	if _, _, warn, err = bothEnds(dir, "HEAD~1", "", nil); err != nil || warn != nil {
		t.Errorf("another base: %v %v", warn, err)
	}
}

// develop is a main branch, too, and without any the user hears that commits can be missing.
func TestChangesMains(t *testing.T) {
	dir := branch(t, map[string]string{"a.go": "package a\n"}, nil)
	commit := func(s string) {
		put1(dir, s, s)
		commitAll(t, dir, s)
	}
	is := func(when, want string, warns bool) {
		t.Helper()
		b, _, warn, err := bothEnds(dir, "", "", nil)
		if err != nil {
			b.Name = err.Error()
		}
		if b.Name != want || slices.ContainsFunc(warn, func(s string) bool { return strings.Contains(s, "no main branch here") }) != warns {
			t.Errorf("%s: %s %v", when, b.Name, warn)
		}
	}
	git(t, dir, "checkout", "-q", "-b", "develop")
	commit("on develop")
	is("develop itself", "where HEAD left main", false)
	git(t, dir, "update-ref", "refs/remotes/origin/develop", "HEAD")
	is("develop that was pushed", "where HEAD left main", false)
	git(t, dir, "checkout", "-q", "-b", "topic")
	commit("on topic")
	git(t, dir, "update-ref", "-d", "refs/remotes/origin/develop")
	is("a local develop", "where HEAD left develop", false)
	git(t, dir, "update-ref", "refs/remotes/origin/develop", "develop")
	git(t, dir, "branch", "-q", "-D", "develop")
	is("one elsewhere", "where HEAD left origin/develop", false)
	git(t, dir, "update-ref", "refs/remotes/origin/develop", "HEAD")
	is("all is in develop", "where HEAD left main", false)
	git(t, dir, "update-ref", "-d", "refs/remotes/origin/develop")
	git(t, dir, "branch", "-q", "-D", "main", "work")
	put1(dir, "a.go", "package a // now\n")
	is("nothing to compare with", "HEAD", true)
	git(t, dir, "branch", "-q", "-m", "trunk")
	is("a main branch itself", "HEAD", false)
}

// What was measured once says nothing of code that can't be built any more, whether a test reaches what broke or not.
func TestChangesBroken(t *testing.T) {
	if apart(t) {
		return
	}
	src := func(a, b string) string {
		return "package p\n\nfunc A() int {\n\treturn " + a + "\n}\n\nfunc B() int {\n\treturn " + b + "\n}\n"
	}
	dir := branch(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "a.go": src("1", "1"), "a_test.go": "package p\n\nimport \"testing\"\n\nfunc TestV(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"not 1\")\n\t}\n}\n"}, map[string]string{"a.go": src("2", "1")})
	has(t, second(walked(t, dir, "-times", "1")), "TestV fails now, and at the base it passes: a_test.go:7: not 1")
	for _, x := range [][2]string{{"what no test reaches", src("2", "nope")}, {"what the test reaches", src("nope", "1")}} { // the first right after a run that knows all
		what := x[0]
		put1(dir, "a.go", x[1])
		for range 2 { // the second time all of it is cached
			c, said := walked(t, dir, "-times", "1")
			has(t, said, "In the head, the tests of p can't run: ", "undefined: nope", "TestV passes at the base, and nobody knows what it does now: its program can't be built or can't run now")
			if slices.ContainsFunc(c.Tests, func(x ChangedTest) bool { return strings.Contains(x.Why, "result") }) || strings.Contains(said, "fails now") || strings.Contains(said, "not 1") || strings.Contains(said, `\n`) {
				t.Errorf("%s: %v\n%s", what, c.Tests, said)
			}
		}
	}
	put1(dir, "a.go", src("2", "1"))
	c, said := walked(t, dir, "-times", "1")
	has(t, said, "TestV fails now", "1 call,")
	if c.Warn != nil || len(c.Tests) != 1 || strings.Contains(said, "1 calls") {
		t.Errorf("it builds again: %q %v", c.Warn, c.Tests)
	}
}

func second(_ *Changes, said string) string { return said }

// A test that was stopped gets another try with another limit.
func TestChangesStopped(t *testing.T) {
	if apart(t) {
		return
	}
	file := func(n string) string {
		return "package p\n\nimport \"time\"\n\nfunc A() int {\n\ttime.Sleep(3 * time.Second)\n\treturn " + n + "\n}\n"
	}
	dir := branch(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "a.go": file("1"), "a_test.go": "package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n"}, map[string]string{"a.go": file("2")})
	has(t, second(walked(t, dir, "-times", "1", "-timeout", "1s")), "it was stopped after 1s, the time limit")
	c, said := walked(t, dir, "-times", "1", "-timeout", "1m")
	if strings.Contains(said, "it was stopped") || c.fn("p.A").State != unlike {
		t.Errorf("%s\n%s", c.fn("p.A").State, said)
	}
}

// A file is only written over if codetrace made it and git doesn't have it.
func TestMayWrite(t *testing.T) {
	made, js := changesFileOf(t)
	dir := branch(t, map[string]string{"a.go": "package a\n", "kept.json": string(js), "gone.json": string(js)}, map[string]string{
		"theirs.json": `{"changes": ["one"]}`, "number.json": `{"changes": 1, "title": "Ours"}`, "ours.json": string(js), "page.html": "<h1>Mine</h1>", "ours.html": must1(pageFrom(viewer, "T", nil, nil)), "deep/x": ""})
	must(os.Remove(filepath.Join(dir, "gone.json")))
	must(os.Symlink(made, filepath.Join(dir, "link.json")))
	for _, x := range []struct {
		file string
		ours func([]byte) bool
		want string
	}{
		{"new.json", ourChanges, ""}, {"ours.json", ourChanges, ""}, {"ours.html", ourPage, ""},
		{"theirs.json", ourChanges, "isn't a file that codetrace made"}, {"number.json", ourChanges, "isn't a file that codetrace made"}, {"page.html", ourPage, "isn't a file that codetrace made"},
		{"ours.html", nil, "exists"}, {"kept.json", ourChanges, "is tracked"}, {"gone.json", ourChanges, "is tracked"}, {"link.json", ourChanges, "is a link"}, {"deep", ourChanges, "is no file"},
	} {
		if err := mayWrite(filepath.Join(dir, x.file), x.ours, "-t"); fmt.Sprint(err) != "<nil>" && (x.want == "" || !strings.Contains(err.Error(), x.want) || !strings.Contains(err.Error(), "with -t")) || err == nil && x.want != "" {
			t.Errorf("%s: %v", x.file, err)
		}
	}
}

// Each command that writes where the user says asks for that first, and leaves what it finds as it was.
func TestWritesNothingOver(t *testing.T) {
	if apart(t) {
		return
	}
	const theirs = `{"changes": ["the first one"]}`
	dir := branch(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "a.go": "package p\n\nimport \"os\"\n\nfunc A() int {\n\tb, _ := os.ReadFile(\"changes.html\")\n\treturn len(b)\n}\n", "a_test.go": "package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n"},
		map[string]string{"changes.json": theirs, "changes.html": "mine", "mine.html": "mine", "pages/index.html": "mine", "a_test.go": "package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { A() }\n\nfunc TestB(t *testing.T) {}\n"})
	t.Chdir(dir)
	no := func(want string, args ...string) {
		t.Helper()
		if s := refused(t, args...); !strings.Contains(s, "isn't a file that codetrace made") && !strings.Contains(s, "exists, so") || !strings.Contains(s, want) || strings.Contains(s, "building") {
			t.Errorf("%q: %s", args, s)
		}
	}
	no("with -t", "changes")
	printed(t, func() { changesCommand([]string{"-t", "mine.json", "-times", "1"}) })
	c := openChanges("mine.json")
	if !slices.ContainsFunc(c.Files, func(f ChangedFile) bool { return f.File == "mine.html" && f.Is == "new" }) {
		t.Errorf("mine.html is a file of the head: %+v", c.Files)
	}
	must(os.Rename("mine.json", "own.json"))
	put1(dir, "own.html", "mine")
	no("with -o", "changes", "view", "-t", "own.json", "-no-open")
	printed(t, func() { indexCommand(nil) })
	printed(t, func() { indexCommand([]string{"record", "-run", "TestA"}) })
	no("with -o", "atlas", "-no-open", "-o", "changes.html")
	no("with -o", "behaviour", "A", "-view", "-no-open", "-o", "changes.html")
	no("with -o", "path", "propose", "-o", "changes.json")
	printed(t, func() { pathCommand([]string{"propose", "-o", "path.json"}) })
	printed(t, func() { pathCommand([]string{"record", "path.json"}) })
	no("with -o", "path", "view", "path.json", "-no-open", "-o", "pages")
	for f, want := range map[string]string{"changes.json": theirs, "changes.html": "mine", "own.html": "mine", "pages/index.html": "mine"} {
		if s := string(must1(os.ReadFile(f))); s != want {
			t.Errorf("%s was written over: %.100s", f, s)
		}
	}
}

// refused is what a command says when it gives up, in a process of its own.
func refused(t *testing.T, args ...string) string {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestRefused$")
	c.Env = append(os.Environ(), "CODETRACE_REFUSED="+strings.Join(args, "\n"))
	out, err := c.CombinedOutput()
	if err == nil {
		t.Errorf("%q is done", args)
	}
	return string(out)
}

func TestRefused(t *testing.T) {
	if a := os.Getenv("CODETRACE_REFUSED"); a != "" {
		os.Args = append([]string{"codetrace"}, strings.Split(a, "\n")...)
		main()
	}
}
