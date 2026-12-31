package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What is hidden stays so, what nobody sees is said, and what isn't from codetrace isn't touched.

var secretFiles = map[string]string{
	"go.mod":      "module till\n\ngo 1.25\n",
	"a.go":        "package till\n\nfunc Login(name, password string) bool { return len(password) > 3 }\n\nfunc Open(password string) bool { return password != \"\" }\n",
	"a_test.go":   "package till\n\nimport \"testing\"\n\nfunc TestAll(t *testing.T) { Login(\"ann\", \"hunter2-made-up\") }\n",
	"b_test.go":   "package till\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) {\n\tt.Run(\"a\", func(t *testing.T) { Open(\"hunter2-made-up\") })\n}\n",
	"bad_test.go": "package till\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { t.Error(\"got hunter2-made-up\") }\n",
}

// leaks looks for the made-up secret in all files of an index.
func leaks(home string) (in []string) {
	must(filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(string(must1(os.ReadFile(p))), "hunter2") {
			in = append(in, filepath.Base(p))
		}
		return err
	}))
	return
}

// What one recording of the index hides, all later ones do, whatever test they are of, unless the user says so. Neither does the index
// keep what a failing test printed.
func TestRedactAll(t *testing.T) {
	if apart(t) {
		return
	}
	files := map[string]string{}
	for f, s := range secretFiles { // the source stays readable, so the secret isn't in one piece there
		files[f] = strings.ReplaceAll(s, `hunter2-made-up`, `hunter" + "2-made-up`)
	}
	dir := madeProject(t, files)
	home := must1(indexHome(dir))
	hidden := func(when string) {
		t.Helper()
		if l := leaks(home); l != nil {
			t.Errorf("%s: the secret is in %v", when, l)
		}
	}
	record := func(run string, more ...string) string {
		return printed(t, func() { indexRecord(append([]string{"-dir", dir, "-pkg", ".", "-run", run}, more...)) })
	}
	indexed(t, dir, nil)
	if l := leaks(home); !slices.Equal(l, []string{"index.json"}) {
		t.Fatalf("nothing is redacted yet, and what TestBad said is in %v", l)
	}
	record("^TestAll$", "-redact", "password")
	hidden("the first recording")
	put1(dir, "a_test.go", strings.Replace(files["a_test.go"], "TestAll", "TestWhole", 1))
	indexed(t, dir, func(_ *Index, o *refresh) { o.all = true })
	hidden("what failed ran again")
	has(t, printed(t, func() { atlasCommand([]string{"-dir", dir, "-record", "5", "-no-open"}) }), "with -redact password, as recordings in the index had that")
	hidden("the test has another name")
	record("Test(Whole|Open)")
	hidden("two tests")
	record("TestOpen/a")
	hidden("a subtest")
	if s := must1(openIndex(dir)).optionsFor(". TestOpen"); s != " -redact password" {
		t.Errorf("the command for another test has %q", s)
	}

	// The recordings are still there when the index is damaged.
	must(os.WriteFile(filepath.Join(home, "index.json"), []byte(`{"index":3,"dir":`), 0o600))
	printed(t, func() { indexRefresh([]string{"-dir", dir, "-all"}) })
	hidden("made anew")
	printed(t, func() { atlasCommand([]string{"-dir", dir, "-record", "5", "-no-open"}) })
	hidden("made anew, and recorded")
	if ix := must1(openIndex(dir)); len(ix.Recordings) == 0 || !strings.HasPrefix(ix.Tests[ix.test(". TestBad")].Why, "(What the test printed is held back") {
		t.Errorf("%d recordings, %+v", len(ix.Recordings), ix.Tests)
	}
	has(t, record("^TestWhole$", "-redact", ""), "this one has them, as -redact '' says")
	if leaks(home) == nil {
		t.Error("the user said that it needn't be redacted")
	}
}

func TestCovers(t *testing.T) {
	for _, x := range []struct {
		l    []string
		s    string
		want bool
	}{{nil, "", true}, {nil, "a", false}, {[]string{"a", "b", "c"}, "b", true}, {[]string{"a", "b", "c"}, "c|a", true}, {[]string{"a|b"}, "a|b", true}, {[]string{"a", "b"}, "a|x", false}, {[]string{"a"}, "ab", false}} {
		if covers(x.l, x.s) != x.want {
			t.Errorf("%q in %q isn't %v", x.s, x.l, x.want)
		}
	}
	for why, want := range map[string]string{
		"it was stopped after 5 minutes, the time limit":              "it was stopped after 5 minutes, the time limit",
		"it left no coverage, as the program ended too early: pin 12": "it left no coverage, as the program ended too early: " + heldBack,
		"a_test.go:3: pin 12": heldBack,
		"":                    "",
	} {
		if s := held(why); s != want {
			t.Errorf("%q becomes %q", why, s)
		}
	}
	if s := heldGroup("the tests can't be listed: exit status 1\npin 12"); strings.Contains(s, "pin") {
		t.Error(s)
	}
}

// Go refuses to replace its own files where it downloaded them. What was read before the tests still is known.
func TestIndexDownloadedGo(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nimport \"os\"\n\nvar mode = os.Getenv(\"YARD_MODE\")\n\nfunc Loud() bool { return mode == \"loud\" && shout() }\n\nfunc shout() bool { return true }\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestMode(t *testing.T) { Loud() }\n",
	})
	see := func(what string) {
		t.Helper()
		t.Setenv("YARD_MODE", "")
		ix, _ := indexed(t, dir, func(_ *Index, o *refresh) { o.all = true })
		if s := ix.says(t, "shout"); s != unreached || ix.Groups["yard"].Blind {
			t.Fatalf("%s: shout is %s, %+v", what, s, ix.Groups["yard"])
		}
		t.Setenv("YARD_MODE", "loud")
		if ix, ran := indexed(t, dir, nil); len(ran) != 1 || !strings.HasPrefix(ix.says(t, "shout"), reached) {
			t.Errorf("%s: %v ran, and shout is %s", what, ran, ix.says(t, "shout"))
		}
	}
	user := filepath.Join(t.TempDir(), "overlay.json")
	must(os.WriteFile(user, []byte(`{"Replace": {"none.go": ""}}`), 0o600))
	t.Setenv("GOFLAGS", "-overlay="+user)
	see("with an overlay of the user")
	t.Setenv("GOFLAGS", "")

	root := strings.TrimSpace(string(must1(exec.Command("go", "env", "GOROOT").Output())))
	mods := t.TempDir() // as if Go had been downloaded there
	if err := os.Symlink(root, filepath.Join(mods, "go")); err != nil {
		t.Skip(err)
	}
	t.Setenv("GOMODCACHE", mods)
	t.Setenv("GOROOT", filepath.Join(mods, "go"))
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("PATH", filepath.Join(mods, "go", "bin")+string(filepath.ListSeparator)+os.Getenv("PATH"))
	see("with a downloaded Go")

	// Where it still can't be known, it is said, and the tests run each time.
	unlock := must1(owning(must1(indexHome(dir))))
	ix := must1(loadIndex(dir))
	ix.Groups["yard"].Blind = true
	must(ix.save())
	unlock()
	put1(dir, "b.go", "package yard\n\nfunc None() {}\n")
	if r := must1(openIndex(dir)).reach(must1(must1(openIndex(dir)).find("None"))[0]); r.State != unknown {
		t.Errorf("None: %+v", r)
	}
	if _, ran := indexed(t, dir, nil); len(ran) != 1 {
		t.Errorf("%v ran", ran)
	}
}

// What nobody knows before the tests keeps everything unknown that no test reaches.
func TestIndexBlind(t *testing.T) {
	ix := &Index{Tool: "made up", Files: map[string]IndexFile{}, Groups: map[string]*TestGroup{"yard": {Blind: true}},
		Fns: []IndexFn{{Name: "None", Pkg: "yard", File: "a.go", Pieces: [][4]int{{1, 1, 1, 2}}}}, Tests: []IndexTest{{ID: "T", Group: "yard", Told: true, State: fresh}}}
	if r := ix.reach(0); r.State != unknown || !strings.Contains(r.Why, "read before their tests") {
		t.Errorf("%+v", r)
	}
	ix.Groups["yard"].Blind = false
	ix.changed()
	if r := ix.reach(0); r.State != unreached {
		t.Errorf("%+v", r)
	}
}

// Whatever a test starts is seen at that moment, and only what surely is a program of the system doesn't count.
func TestIndexStartsAll(t *testing.T) {
	if apart(t) {
		return
	}
	head := "package %s\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"syscall\"\n\t\"testing\"\n)\n\nvar _, _, _ = os.Args, exec.Command, syscall.Exec\n\nfunc TestIt(t *testing.T) {\n%s}\n"
	for name, x := range map[string]struct{ code, what string }{
		"copied": {"\tb, _ := os.ReadFile(\"../run.sh\")\n\tp := t.TempDir() + \"/true\"\n\tos.WriteFile(p, b, 0o700)\n\tif err := exec.Command(p).Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n", "true"},
		"folder": {"\tc := exec.Command(\"./run.sh\")\n\tc.Dir = \"..\"\n\tif err := c.Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n", "run.sh"},
		"named":  {"\tif err := exec.Command(\"../bin/wc\").Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n", "wc"},
		"lower":  {"\tpid, err := syscall.ForkExec(\"/bin/sh\", []string{\"sh\", \"-c\", \"true\"}, nil)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\tvar s syscall.WaitStatus\n\tsyscall.Wait4(pid, &s, 0, nil)\n", "sh"},
		"plain":  {"\tif err := exec.Command(\"true\").Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := madeProject(t, map[string]string{"go.mod": "module yard\n\ngo 1.25\n", ".git/HEAD": "ref: refs/heads/main\n", "a.go": "package yard\n\nfunc None() {}\n", "it/it_test.go": fmt.Sprintf(head, "it", x.code), "run.sh": "#!/bin/sh\ntrue\n", "bin/wc": "#!/bin/sh\ntrue\n"})
			must(errors.Join(os.Chmod(filepath.Join(dir, "run.sh"), 0o700), os.Chmod(filepath.Join(dir, "bin/wc"), 0o700)))
			ix, _ := indexed(t, dir, nil)
			if ix.Tests[0].Result != "passed" {
				t.Fatalf("%+v", ix.Tests[0])
			}
			r := ix.reach(must1(ix.find("None"))[0])
			if x.what == "" && (r.State != unreached || r.Apart) || x.what != "" && (r.State != unknown || !r.Apart || !strings.Contains(r.Why, "./it TestIt ("+x.what+")")) {
				t.Errorf("%+v", r)
			}
		})
	}
}

// Python tells what it starts by its path, too.
func TestIndexPythonStarts(t *testing.T) {
	if apart(t) {
		return
	}
	if _, err := interpreter("."); err != nil {
		t.Skip(err)
	}
	test := "import subprocess\nimport unittest\n\n\nclass TestIt(unittest.TestCase):\n    def test_it(self):\n        subprocess.run([%s], check=True)\n"
	dir := madeProject(t, map[string]string{"pyproject.toml": "", ".git/HEAD": "ref: refs/heads/main\n", "yard.py": "def none():\n    return 1\n", "test_yard.py": fmt.Sprintf(test, `"bin/wc"`), "bin/wc": "#!/bin/sh\ntrue\n"})
	must(os.Chmod(filepath.Join(dir, "bin/wc"), 0o700))
	ix, _ := indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("none"))[0]); !r.Apart || !strings.Contains(r.Why, "(wc)") {
		t.Errorf("a program of the project: %+v, %+v", r, ix.Tests)
	}
	put1(dir, "test_yard.py", fmt.Sprintf(test, `"true"`))
	ix, _ = indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("none"))[0]); r.State != unreached {
		t.Errorf("one of the system: %+v", r)
	}
}

// A recording that nobody knows the age of doesn't make a function reached, unless a coverage does.
func TestIndexUndated(t *testing.T) {
	if apart(t) {
		return
	}
	test := "package yard\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) {\n\tt.Run(\"a\", func(t *testing.T) { Go(%d) })\n\tt.Run(\"b\", func(t *testing.T) {})\n}\n"
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc Go(n int) {\n\tif n > 1 {\n\t\tDeep()\n\t}\n}\n\nfunc Deep() {}\n",
		"a_test.go": fmt.Sprintf(test, 2),
	})
	file := filepath.Join(t.TempDir(), "r.json")
	printed(t, func() { record([]string{"-dir", dir, "-pkg", ".", "-run", "^TestIt$", "-o", file}) })
	put1(dir, "a_test.go", fmt.Sprintf(test, 1)) // it calls Go in another way now, and nothing else tells
	printed(t, func() { indexAdd([]string{"-dir", dir, file}) })
	ix := must1(openIndex(dir))
	deep := must1(ix.find("Deep"))[0]
	r := ix.reach(deep)
	if n, others := r.tests(ix); r.State != unknown || n+others != 0 || !strings.Contains(r.Why, "nobody knows whether something changed") {
		t.Errorf("after index add: %+v", r)
	}
	has(t, printed(t, func() { ix.found(deep, 9) }), "nobody knows whether something changed since")
	if ix, _ = indexed(t, dir, nil); ix.reach(deep).State != unreached || !strings.HasPrefix(ix.says(t, "Go"), reached) {
		t.Errorf("with a coverage: %+v", ix.reach(deep))
	}

	// One of a subtest is of its test.
	put1(dir, "a_test.go", fmt.Sprintf(test, 2))
	indexed(t, dir, nil)
	has(t, printed(t, func() { indexRecord([]string{"-dir", dir, "-pkg", ".", "-run", "^TestIt$/^a$"}) }), "a part of . TestIt")
	ix = must1(openIndex(dir))
	if n, others := ix.reach(deep).tests(ix); n != 1 || others != 0 {
		t.Errorf("%d tests and %d others", n, others)
	}
	put1(dir, "a_test.go", fmt.Sprintf(test, 1))
	if r := must1(openIndex(dir)).reach(deep); r.State != unknown {
		t.Errorf("the test changed: %+v", r)
	}
	if ix, _ = indexed(t, dir, nil); ix.reach(deep).State != unreached {
		t.Errorf("the coverage lacks it: %+v", ix.reach(deep))
	}
}

// What only a program could run that a test starts stands apart, and what go builds only has what it links.
func TestIndexApart(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":         "module yard\n\ngo 1.25\n",
		"cmd/ring/m.go":  "package main\n\nimport \"yard/bell\"\n\nfunc main() { bell.Ring() }\n",
		"bell/a.go":      "package bell\n\nfunc Ring() {}\n",
		"shed/a.go":      "package shed\n\nfunc None() {}\n",
		"it/it_test.go":  "package it\n\nimport (\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nfunc TestBuilt(t *testing.T) {\n\tp := filepath.Join(t.TempDir(), \"app\")\n\tif b, err := exec.Command(\"go\", \"build\", \"-o\", p, \"../cmd/ring\").CombinedOutput(); err != nil {\n\t\tt.Fatal(string(b))\n\t}\n\tif err := exec.Command(p).Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n\nfunc TestRun(t *testing.T) {\n\tif b, err := exec.Command(\"go\", \"run\", \"yard/cmd/ring\").CombinedOutput(); err != nil {\n\t\tt.Fatal(string(b))\n\t}\n}\n",
		"it2/it_test.go": "package it2\n",
	})
	ix, _ := indexed(t, dir, nil)
	for i, x := range ix.Tests {
		if x.Result != "passed" {
			t.Fatalf("%+v", ix.Tests[i])
		}
	}
	r := ix.reach(must1(ix.find("Ring"))[0])
	if !r.Apart || !strings.Contains(r.Why, "2 tests start programs that could: ./it TestBuilt (app), ./it TestRun (go run yard/cmd/ring)") {
		t.Errorf("Ring: %+v", r)
	}
	if s := ix.says(t, "None"); s != unreached {
		t.Errorf("None: %s", s)
	}
	if a := ix.atlas(""); a.Known.States[apartly] != 2 || a.Known.States[unknown] != 0 || a.Known.States[unreached] != 1 {
		t.Errorf("the map has %v", a.Known.States)
	}
	has(t, printed(t, func() { ix.summary() }), "1 reached by none, 2 by none in its own process while tests start programs that could, 0 unknown")
	has(t, printed(t, func() { find([]string{"-dir", dir, "Ring"}) }), "): no test reaches it in its own process. 2 tests start programs that could")
	has(t, printed(t, func() { behaviourCommand([]string{"-dir", dir, "Ring"}) }), "No test reaches it in its own process. 2 tests start")
}

func TestGoRun(t *testing.T) {
	for _, x := range []struct {
		dir, args string
		want      goRan
	}{
		{"/w", "go version", goRan{say: "go version"}},
		{"/w", "go test ./x", goRan{runs: true, say: "go test"}},
		{"/w", "go build", goRan{say: "go build .", pkgs: []string{"."}, to: "/w/w"}},
		{"/w", "go build -o app -v ./x", goRan{say: "go build ./x", pkgs: []string{"./x"}, to: "/w/app"}},
		{"/w", "go build -tags=y -o /t/app ./x", goRan{say: "go build ./x", to: "/t/app"}}, // other files can be in it
		{"/w", "go build -toolexec ./t ./x", goRan{runs: true, say: "go build ./x", to: "/w/x"}},
		{"/w", "go run -v a.go b.go c", goRan{runs: true, say: "go run a.go b.go", pkgs: []string{"a.go", "b.go"}}},
		{"/w", "go build -race ./x", goRan{say: "go build ./x", to: "/w/x"}}, // which sets a tag
		{"/w", "go build -mod=mod ./x", goRan{say: "go build ./x", to: "/w/x"}},
		{"/w", "go build -modfile other.mod ./x", goRan{say: "go build ./x", to: "/w/x"}},
		{"/w", "go run -overlay o.json ./x", goRan{runs: true, say: "go run ./x"}},
		{"/w", "go run ./x -o y", goRan{runs: true, say: "go run ./x", pkgs: []string{"./x"}}},
	} {
		if g := goRun(started{Dir: x.dir, Args: strings.Fields(x.args)}); jsonText([]any{g.runs, g.say, g.pkgs, g.to}) != jsonText([]any{x.want.runs, x.want.say, x.want.pkgs, x.want.to}) {
			t.Errorf("%s: %+v", x.args, g)
		}
	}
}

func TestSameBuilds(t *testing.T) {
	for _, x := range []struct {
		a, b string
		same bool
	}{
		{"", "", true},
		{"GOFLAGS=", "HOME=/h", true},
		{"GOFLAGS=-tags=full", "", false},
		{"", "GOFLAGS=-tags=full", false},
		{"GOFLAGS=-tags=full GOOS=plan9", "GOOS=plan9 GOFLAGS=-tags=full", true},
		{"GOWORK=off", "", false},
		{"GOARCH=arm GOARCH=arm64", "GOARCH=arm64", false},
	} {
		if is := sameBuilds(strings.Fields(x.a), strings.Fields(x.b)); is != x.same {
			t.Errorf("%q and %q: %v", x.a, x.b, is)
		}
	}
	for _, k := range goBuilds {
		if !strings.Contains(string(goStarts), strconv.Quote(k)) {
			t.Errorf("nobody notes %s", k)
		}
	}
}

// What a test has go build with other settings can have code that isn't in the build of the index.
func TestIndexOtherBuild(t *testing.T) {
	if apart(t) {
		return
	}
	test := func(name, env, args string) string {
		return "func " + name + "(t *testing.T) {\n\tc := exec.Command(\"go\", " + args + ")\n\tc.Env = append(os.Environ(), " + env + ")\n\tif b, err := c.CombinedOutput(); err != nil {\n\t\tt.Fatal(string(b))\n\t}\n}\n"
	}
	files := map[string]string{
		"go.mod":            "module yard\n\ngo 1.25\n",
		"bell/bell.go":      "package bell\n\nfunc Ring() {}\n",
		"cmd/ring/main.go":  "package main\n\nfunc main() {}\n",
		"cmd/ring/full.go":  "//go:build full\n\npackage main\n\nimport \"yard/bell\"\n\nfunc init() { bell.Ring() }\n",
		"it/it.go":          "package it\n",
		"bell/bell_test.go": "package bell\n\nimport \"testing\"\n\nfunc TestNone(t *testing.T) {}\n",
	}
	head := "package it\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"testing\"\n)\n\n"
	for _, x := range []struct{ env, args, state string }{
		{`"YARD=1"`, `"run", "yard/cmd/ring"`, unreached},
		{`"GOFLAGS=-tags=full"`, `"run", "yard/cmd/ring"`, unknown},
		{`"YARD=1"`, `"run", "-tags=full", "yard/cmd/ring"`, unknown},
	} {
		files["it/it_test.go"] = head + test("TestRun", x.env, x.args)
		dir := madeProject(t, files)
		ix, _ := indexed(t, dir, nil)
		if r := ix.Tests[ix.test("./it TestRun")]; r.Result != "passed" {
			t.Fatalf("%+v", r)
		}
		r := ix.reach(must1(ix.find("Ring"))[0])
		if is := r.State == unreached && !r.Apart; is != (x.state == unreached) {
			t.Errorf("with %s and %s Ring is %s: %s", x.env, x.args, r.State, r.Why)
		}
	}
}

// A timer that init set runs without anything to show for it before the tests.
func TestIndexTimer(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nimport \"time\"\n\nfunc init() { time.AfterFunc(400*time.Millisecond, flush) }\n\nfunc flush() {}\n\nfunc Wait() { time.Sleep(700 * time.Millisecond) }\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestWaits(t *testing.T) { Wait() }\n",
	})
	ix, _ := indexed(t, dir, nil)
	if s := ix.says(t, "flush"); strings.HasPrefix(s, reached) {
		t.Errorf("flush: %s", s)
	}
	if s := ix.says(t, "Wait"); !strings.HasPrefix(s, reached) {
		t.Errorf("Wait: %s", s)
	}
}

// The folder of an index can have more in it than what codetrace made, and that stays.
func TestIndexRemoveOwn(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, billFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	home := must1(indexHome(dir))
	mine := t.TempDir()
	put1(mine, "recording-mine.html", "mine")
	put1(mine, "mine.json", `{"version": 1}`)
	indexed(t, dir, nil)
	recordIn(t, dir, "TestAdds")
	printed(t, func() { behaviourCommand([]string{"-dir", dir, "-view", "-no-open", "Check"}) })
	printed(t, func() { atlasCommand([]string{"-dir", dir, "-no-open"}) })
	put1(home, "behaviour/recording-mine.html", "mine")
	put1(home, "recordings/mine.json", `{"nodes": []}`)
	put1(home, "notes/a.txt", "mine")
	must(os.Symlink(mine, filepath.Join(home, "pages")))
	must(os.Symlink(filepath.Join(mine, "recording-mine.html"), filepath.Join(home, "behaviour", "recording-link.html")))
	printed(t, func() { behaviourCommand([]string{"-dir", dir, "-view", "-no-open", "Check"}) })
	if !exists(home, "behaviour/recording-mine.html") || !exists(home, "behaviour/recording-link.html") {
		t.Error("a page of the user was tidied away")
	}
	recordIn(t, dir, "TestAdds") // the old one goes
	if l := must1(filepath.Glob(filepath.Join(home, "recordings", "*.json"))); len(l) != 2 {
		t.Errorf("recordings: %v", l)
	}
	has(t, printed(t, func() { indexRemove([]string{"-dir", dir}) }), "this isn't from codetrace, so it stays:")
	var left []string
	must(filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			left = append(left, filepath.ToSlash(must1(filepath.Rel(home, p))))
		}
		return err
	}))
	if want := []string{indexMarker, "behaviour/recording-link.html", "behaviour/recording-mine.html", "notes/a.txt", "pages", "recordings/mine.json"}; !slices.Equal(left, want) {
		t.Errorf("left are %v, want %v", left, want)
	}
	if !exists(mine, "recording-mine.html") || !exists(mine, "mine.json") {
		t.Error("it went through a link")
	}

	// A file that isn't an index is neither deleted nor written over.
	for _, x := range []string{`{"name": "mine"}`, "mine"} {
		put1(home, "index.json", x)
		if kept, err := removeIndex(home); err != nil || !slices.Contains(kept, filepath.Join(home, "index.json")) {
			t.Errorf("removed, but for %v: %v", kept, err)
		}
		if _, err := loadIndex(dir); !errors.Is(err, errNotOurs) {
			t.Errorf("%q: %v", x, err)
		}
	}

	// path view deletes and replaces only pages of its own.
	must(os.Remove(filepath.Join(home, "index.json")))
	indexed(t, dir, nil)
	out := t.TempDir()
	put1(out, "stop-1.html", "mine")
	put1(dir, "docs/path.json", billFiles["docs/path.json"])
	page := filepath.Join(out, "stop-1.html")
	printed(t, func() { pathView([]string{"-o", out, "-no-open", filepath.Join(dir, "docs/path.json")}) })
	if s := string(must1(os.ReadFile(page))); s != "mine" {
		t.Error("the user's file stop-1.html is another one now")
	}
	if err := putPage(page, "x"); err == nil {
		t.Error("the user's page was replaced")
	}
	if !ownPage(filepath.Join(out, "index.html")) {
		t.Error("its own page isn't known")
	}
}

// Folders and links of the user aren't taken for those of an index, whatever their names are.
func TestIndexHome(t *testing.T) {
	name := "yard-0123456789ab"
	index := `{"index":3,"dir":""}`
	files := func(dir string) (out []string) {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			out = append(out, e.Name())
		}
		return
	}
	for what, make := range map[string]func(all string) (kept string){
		"a folder of the user": func(all string) string {
			put1(all, name+"/index.json", index)
			return filepath.Join(all, name)
		},
		"a marker with something else": func(all string) string {
			put1(all, name+"/index.json", index)
			put1(all, name+"/"+indexMarker, "mine")
			return filepath.Join(all, name)
		},
		"a link to a folder": func(all string) string {
			to := t.TempDir()
			put1(to, "index.json", index)
			put1(to, indexMarker, indexMarks)
			must(errors.Join(os.Mkdir(all, 0o700), os.Symlink(to, filepath.Join(all, name))))
			return to
		},
		"a link to all": func(all string) string {
			to := t.TempDir()
			put1(to, name+"/index.json", index)
			put1(to, name+"/"+indexMarker, indexMarks)
			must(os.Symlink(to, all))
			return filepath.Join(to, name)
		},
	} {
		all := filepath.Join(t.TempDir(), "codetrace-index")
		kept := make(all)
		before := files(kept)
		if _, err := removeIndex(filepath.Join(all, name)); err == nil {
			t.Errorf("%s: removed", what)
		}
		if _, err := ownFolder(filepath.Join(all, name)); err == nil {
			t.Errorf("%s: taken for an index", what)
		}
		if after := files(kept); !slices.Equal(before, after) {
			t.Errorf("%s: %v became %v", what, before, after)
		}
	}
	home := filepath.Join(t.TempDir(), "codetrace-index", name)
	must1(ownFolder(home, "recordings"))
	put1(home, "index.json", index)
	if kept, err := removeIndex(home); err != nil || kept != nil || realFolder(home) {
		t.Errorf("our own stays: %v, %v", kept, err)
	}
}

// An index that somebody edited can't lead to other files.
func TestIndexNames(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, billFiles)
	indexed(t, dir, nil)
	recordIn(t, dir, "TestAdds")
	home := must1(indexHome(dir))
	ix := must1(openIndex(dir))
	file := ix.Recordings[0].File
	recording := string(must1(os.ReadFile(filepath.Join(home, file))))
	out := filepath.Join(filepath.Dir(home), "mine.json")
	must(os.WriteFile(out, []byte(recording), 0o600))
	whole := must1(readText(home, "index.json"))
	for _, name := range []string{"../mine.json", "recordings/../../mine.json", filepath.ToSlash(out)} {
		put1(home, "index.json", strings.Replace(whole, file, name, 1))
		if _, err := openIndex(dir); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Errorf("%s: %v", name, err)
		}
		drop(home, Recording{File: name})
		if !exists(filepath.Dir(home), "mine.json") {
			t.Fatalf("%s: the other file is gone", name)
		}
	}
	put1(home, "index.json", whole)
	must(errors.Join(os.Remove(filepath.Join(home, file)), os.Symlink(out, filepath.Join(home, file))))
	if ix := must1(openIndex(dir)); len(ix.Recordings) != 0 {
		t.Error("a link is read as a recording")
	}
	recordIn(t, dir, "TestAdds")
	if s := string(must1(os.ReadFile(out))); s != recording {
		t.Error("the other file was written through a link")
	}
}

// What a test did before a change isn't told as of now when it can't be built or doesn't come to its end any more.
func TestIndexBroken(t *testing.T) {
	if apart(t) {
		return
	}
	files := map[string]string{
		"go.mod":        "module yard\n\ngo 1.25\n",
		"a.go":          "package yard\n\nfunc Go() int { return deep() }\n\nfunc deep() int { return 1 }\n\nfunc Other() int { return 1 }\n",
		"a_test.go":     "package yard\n\nimport \"testing\"\n\nfunc TestGoes(t *testing.T) { Go() }\n\nfunc TestFails(t *testing.T) {\n\tif Go() == 1 {\n\t\tt.Error(\"one\")\n\t}\n}\n",
		"far/a.go":      "package far\n\nfunc Far() {}\n",
		"far/a_test.go": "package far\n\nimport \"testing\"\n\nfunc TestFar(t *testing.T) { Far() }\n",
	}
	dir := madeProject(t, files)
	indexed(t, dir, nil)
	recordIn(t, dir, "TestGoes")
	good := func(when string) {
		t.Helper()
		ix, _ := indexed(t, dir, nil)
		if a, b := ix.Tests[ix.test(". TestGoes")], ix.Tests[ix.test(". TestFails")]; a.Result != "passed" || b.Result != "failed" || b.Why == "" || !strings.HasPrefix(ix.says(t, "Go"), reached) {
			t.Errorf("%s: %+v, %+v", when, a, b)
		}
	}
	good("at first")
	for what, x := range map[string][3]string{
		"what they reach":     {"a.go", "return deep()", "return \"x\""},
		"what none reaches":   {"a.go", "func Other() int { return 1 }", "func Other() int { return \"x\" }"},
		"another test":        {"a_test.go", "TestGoes(t *testing.T) { Go() }", "TestGoes(t *testing.T) { Go(1) }"},
		"what runs before it": {"a.go", "func Other()", "func init() { panic(1) }\n\nfunc Other()"},
	} {
		put1(dir, x[0], strings.Replace(files[x[0]], x[1], x[2], 1))
		ix, ran := indexed(t, dir, nil)
		for _, id := range []string{". TestGoes", ". TestFails"} {
			if y := ix.Tests[ix.test(id)]; y.State == fresh || y.Result != "" || !strings.Contains(y.Why, "can't be built or can't run now") {
				t.Errorf("%s: %+v", what, y)
			}
		}
		if y := ix.Tests[ix.test("./far TestFar")]; y.Result != "passed" || len(ran) > 0 {
			t.Errorf("%s: %+v, %v ran", what, y, ran)
		}
		r := ix.reach(must1(ix.find("yard.Go"))[0])
		if n, others := r.tests(ix); r.State != unknown || n+others > 0 {
			t.Errorf("%s: Go: %+v", what, r)
		}
		s := printed(t, func() {
			indexStatus([]string{"-dir", dir})
			find([]string{"-dir", dir, "yard.Go"})
			atlasCommand([]string{"-dir", dir, "-text"})
			behaviourCommand([]string{"-dir", dir, "yard.Go"})
		})
		if strings.Contains(s, `\n`) {
			t.Errorf("%s: the breaks of lines are spelled out:\n%s", what, s)
		}
		has(t, s, "The tests of yard can't be built or can't run now", "its test can't be built or can't run with the code as it is now", "2 functions in all, before a change")
		if strings.Contains(s, "TestFails: failed") || strings.Contains(s, "Reached by") {
			t.Errorf("%s: an old result is told:\n%s", what, s)
		}
		for _, x := range ix.atlas("").Tests {
			if strings.HasPrefix(x.ID, ". ") && x.Result != "" {
				t.Errorf("%s: the map has %+v", what, x)
			}
		}
		put1(dir, x[0], files[x[0]])
		if y := must1(openIndex(dir)); what == "what none reaches" && y.Tests[y.test(". TestFails")].Result != "failed" {
			t.Errorf("%s: as it was, and not run: %+v", what, y.Tests)
		}
		good("after " + what)
	}

	// Stopped: what it did before is gone, too.
	put1(dir, "a.go", strings.Replace(files["a.go"], "return deep()", "select {}", 1))
	ix, _ := indexed(t, dir, func(_ *Index, o *refresh) { o.timeout = 2 * time.Second })
	if x := ix.Tests[ix.test(". TestGoes")]; x.Result == "passed" || x.Told || !strings.Contains(x.Why, "stopped after") {
		t.Errorf("stopped: %+v", x)
	}
	if r := ix.reach(must1(ix.find("deep"))[0]); r.State != unknown {
		t.Errorf("stopped: deep: %+v", r)
	}
}

// A program that a test starts can start another one. Then it can run anything, however little is in it.
func TestIndexNested(t *testing.T) {
	if apart(t) {
		return
	}
	pass := "package main\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\n\nfunc main() {\n\tif exec.Command(os.Args[1]).Run() != nil {\n\t\tos.Exit(1)\n\t}\n}\n"
	test := func(also, how string) string {
		return "package main\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\n" + also +
			"\nfunc TestPass(t *testing.T) {\n\tdir := t.TempDir()\n\tbell := filepath.Join(dir, \"bell\")\n\tmake := func(to, pkg string) {\n\t\tif b, err := exec.Command(\"go\", \"build\", \"-o\", to, pkg).CombinedOutput(); err != nil {\n\t\t\tt.Fatal(string(b))\n\t\t}\n\t}\n\tmake(bell, \"../bell\")\n" + how +
			"\tc.Env = append(os.Environ(), \"AS_PASS=1\")\n\tif b, err := c.CombinedOutput(); err != nil {\n\t\tt.Fatal(string(b))\n\t}\n}\n"
	}
	dir := madeProject(t, map[string]string{
		"go.mod":            "module yard\n\ngo 1.25\n",
		"lib/a.go":          "package lib\n\nfunc Ring() int { return 1 }\n",
		"bell/m.go":         "package main\n\nimport \"yard/lib\"\n\nfunc main() { lib.Ring() }\n",
		"built/m.go":        pass,
		"built/m_test.go":   test("", "\tpass := filepath.Join(dir, \"pass\")\n\tmake(pass, \".\")\n\tc := exec.Command(pass, bell)\n"),
		"again/m.go":        pass,
		"again/m_test.go":   test("func TestMain(m *testing.M) {\n\tif os.Getenv(\"AS_PASS\") != \"\" {\n\t\tmain()\n\t\tos.Exit(0)\n\t}\n\tos.Exit(m.Run())\n}\n", "\tc := exec.Command(os.Args[0], bell)\n"),
		"goes/m.go":         pass,
		"goes/m_test.go":    test("", "\tc := exec.Command(\"go\", \"run\", \".\", bell)\n"),
		"one/m.go":          pass,
		"one/m_test.go":     test("", "\tc := exec.Command(\"go\", \"run\", \"m.go\", bell)\n"),
		"through/m.go":      "package main\n\nimport \"yard/through/own\"\n\nfunc main() { own.Pass() }\n",
		"through/own/a.go":  "package own\n\nimport \"os\"\n\nfunc Pass() {\n\tp, err := os.StartProcess(os.Args[1], os.Args[1:], &os.ProcAttr{})\n\tif err != nil {\n\t\tos.Exit(1)\n\t}\n\tp.Wait()\n}\n",
		"through/m_test.go": test("", "\tpass := filepath.Join(dir, \"pass\")\n\tmake(pass, \".\")\n\tc := exec.Command(pass, bell)\n"),
	})
	for _, x := range [][2]string{{"built", "(pass)"}, {"again", "(itself)"}, {"goes", "(go run .)"}, {"one", "(go run m.go)"}, {"through", "(pass)"}} {
		ix, _ := indexed(t, dir, func(_ *Index, o *refresh) {
			o.all, o.in = true, func(t IndexTest) bool { return t.Group == "yard/"+x[0] }
		})
		i := ix.test("./" + x[0] + " TestPass")
		if i < 0 || ix.Tests[i].Result != "passed" {
			t.Fatalf("%s: %+v", x[0], ix.Tests)
		}
		if l := ix.Tests[i].Starts; len(l) != 1 || l[0].Pkgs != nil || !strings.Contains("("+l[0].What+")", x[1]) {
			t.Errorf("%s: it starts %+v", x[0], l)
		}
	}
	ix, _ := indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("Ring"))[0]); !r.Apart || !strings.Contains(r.Why, "5 tests start programs that could") {
		t.Errorf("Ring: %+v", r)
	}
}

func TestGoStarters(t *testing.T) {
	dir := t.TempDir()
	all := map[string]*goPackage{"fmt": {Standard: true, Deps: []string{"os"}}, "net/http/cgi": {Standard: true, Deps: []string{"os", "os/exec"}}}
	for name, x := range map[string]struct {
		p    goPackage
		text string
		want bool
	}{
		"plain":    {goPackage{Imports: []string{"fmt"}}, "// syscall and linkname are only words here", false},
		"exec":     {goPackage{Imports: []string{"os/exec"}}, "", true},
		"syscall":  {goPackage{Imports: []string{"syscall"}}, "", true},
		"plugin":   {goPackage{Imports: []string{"plugin"}}, "", true},
		"unix":     {goPackage{Imports: []string{"golang.org/x/sys/unix"}}, "", true},
		"cgi":      {goPackage{Imports: []string{"net/http/cgi"}}, "", true},
		"cgo":      {goPackage{CgoFiles: []string{"c.go"}}, "", true},
		"assembly": {goPackage{SFiles: []string{"a.s"}}, "", true},
		"os":       {goPackage{Imports: []string{"os"}}, "var start = os.StartProcess", true},
		"linkname": {goPackage{Imports: []string{"unsafe"}}, "//go:linkname start os.StartProcess2", true},
		"lost":     {goPackage{GoFiles: []string{"none.go"}}, "", true},
	} {
		put1(dir, name+".go", "package x\n\n"+x.text+"\n")
		p := x.p
		p.Dir, p.GoFiles = dir, append(p.GoFiles, name+".go")
		all[name] = &p
		if is := (&goStarters{all: all, seen: map[string]bool{}}).start(name); is != x.want {
			t.Errorf("%s: %v", name, is)
		}
	}
	if !(&goStarters{all: all, seen: map[string]bool{}}).start("nobody/knows") {
		t.Error("a package that isn't known can't start anything")
	}
}

// Go's own files that the index replaces aren't those of a plugin that a test builds.
func TestIndexPlugin(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":       "module yard\n\ngo 1.25\n",
		"a.go":         "package yard\n\nimport \"plugin\"\n\nfunc Load(file string) (string, error) {\n\tp, err := plugin.Open(file)\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\ts, err := p.Lookup(\"Name\")\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\treturn s.(func() string)(), nil\n}\n\nfunc None() {}\n",
		"a_test.go":    "package yard\n\nimport (\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nfunc TestLoad(t *testing.T) {\n\tfile := filepath.Join(t.TempDir(), \"bell.so\")\n\tif b, err := exec.Command(\"go\", \"build\", \"-buildmode=plugin\", \"-o\", file, \"./bell\").CombinedOutput(); err != nil {\n\t\tt.Skip(\"no plugins here: \" + string(b))\n\t}\n\tif s, err := Load(file); err != nil || s != \"bell0s\" {\n\t\tt.Fatal(s, err)\n\t}\n}\n",
		"bell/main.go": "package main\n\nimport \"time\"\n\nfunc Name() string { return \"bell\" + time.Duration(0).String() }\n\nfunc main() {}\n",
	})
	ix, _ := indexed(t, dir, nil)
	x := ix.Tests[ix.test(". TestLoad")]
	if x.Result == "skipped" {
		t.Skip(x.Why)
	}
	if x.Result != "passed" || x.Blind || !ix.Groups["yard"].Blind || !strings.HasPrefix(ix.says(t, "Load"), reached) {
		t.Errorf("%+v, %+v", x, ix.Groups["yard"])
	}
	if s := ix.says(t, "None"); !strings.HasPrefix(s, unknown) {
		t.Errorf("None: %s", s)
	}
}

// A test that only fails with what the index adds to its program isn't to blame.
func TestIndexPlainly(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc Fine() {}\n\nfunc Bad() {}\n\nfunc None() {}\n",
		"a_test.go": "package yard\n\nimport (\n\t\"bytes\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestFine(t *testing.T) {\n\tb, err := os.ReadFile(os.Args[0])\n\tif err != nil || bytes.Contains(b, bytes.Join([][]byte{[]byte(\"CODETRACE\"), []byte(\"EARLY\")}, []byte(\"_\"))) {\n\t\tt.Fatal(\"another program\", err)\n\t}\n\tFine()\n}\n\nfunc TestBad(t *testing.T) {\n\tBad()\n\tt.Fatal(\"bad\")\n}\n\nfunc TestGood(t *testing.T) {}\n",
	})
	ix, _ := indexed(t, dir, nil)
	fine, bad := ix.Tests[ix.test(". TestFine")], ix.Tests[ix.test(". TestBad")]
	if fine.Result != "passed" || !fine.Blind || ix.says(t, "Fine") != reached+" TestFine 1/1" {
		t.Errorf("Fine: %+v, %s", fine, ix.says(t, "Fine"))
	}
	if bad.Result != "failed" || bad.Blind || !strings.Contains(bad.Why, "bad") || ix.Groups["yard"].Blind {
		t.Errorf("Bad: %+v", bad)
	}
	if r := ix.reach(must1(ix.find("None"))[0]); r.State != unknown || !strings.Contains(r.Why, "nobody saw which programs . TestFine started") {
		t.Errorf("None: %+v", r)
	}
	has(t, strings.Join(ix.notes(), "\n"), "and not without it: . TestFine. That can be the reason, or they fail now and then anyway.")
	has(t, printed(t, func() { find([]string{"-dir", dir, "Fine"}) }), "TestFine: failed at first and passed when it ran again")
	if _, ran := indexed(t, dir, nil); strings.Join(ran, " ") != "TestFine" { // as nobody knows all that it reads
		t.Errorf("%v ran again", ran)
	}
}

// What the user replaces with an overlay isn't what the index is of, and it says so.
func TestIndexOverlaid(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc Go() {}\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestGo(t *testing.T) { Go() }\n",
	})
	other := filepath.Join(t.TempDir(), "other.go")
	must(os.WriteFile(other, []byte("package yard\n\nfunc Go() { println() }\n"), 0o600))
	must(writeJSON(filepath.Dir(other), "overlay.json", map[string]any{"Replace": map[string]string{filepath.Join(dir, "a.go"): other}}))
	t.Setenv("GOFLAGS", "-overlay="+filepath.Join(filepath.Dir(other), "overlay.json"))
	ix, _ := indexed(t, dir, nil)
	has(t, strings.Join(ix.notes(), "\n"), "An -overlay in GOFLAGS replaces a.go. The index is of what is on the disk")
}
