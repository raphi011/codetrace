package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What the index can't know it calls unknown, and what a test depends on makes it run again.

// Tests that go test doesn't run here are no proof that nothing reaches a function. They only make those unknown that they can reach.
func TestIndexGaps(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":          "module yard\n\ngo 1.25\n",
		"oak/a.go":        "package oak\n\nfunc Seen() {}\n\nfunc Tagged() {}\n",
		"oak/a_test.go":   "package oak\n\nimport \"testing\"\n\nfunc TestSeen(t *testing.T) { Seen() }\n",
		"deep/d_test.go":  "//go:build deep\n\npackage deep\n\nimport (\n\t\"testing\"\n\n\t\"yard/oak\"\n)\n\nfunc TestDeep(t *testing.T) { oak.Tagged() }\n",
		"elm/a.go":        "package elm\n\nfunc Seen() {}\n\nfunc None() {}\n",
		"elm/a_test.go":   "package elm\n\nimport \"testing\"\n\nfunc TestElm(t *testing.T) { Seen() }\n",
		"elm/x_test.go":   "//go:build deep\n\npackage elm\n\nfunc help() {}\n", // it has no test
		"ash/a.go":        "package ash\n\nfunc Cut() {}\n",
		"ash/a_test.go":   "package ash\n\nimport \"testing\"\n\nfunc TestCut(t *testing.T) { Cut( }\n",
		"fir/a.go":        "package fir\n\nfunc Far() {}\n",
		"far/go.mod":      "module yard/far\n\ngo 1.25\n\nrequire yard v0.0.0\n\nreplace yard => ../\n",
		"far/far_test.go": "package far\n\nimport (\n\t\"testing\"\n\n\t\"yard/fir\"\n)\n\nfunc TestFar(t *testing.T) { fir.Far() }\n",
	})
	ix, _ := indexed(t, dir, nil)
	for name, want := range map[string]string{
		"oak.Seen":   "reached TestSeen 1/1",
		"oak.Tagged": "unknown deep/d_test.go",
		"elm.None":   "unreached",
		"ash.Cut":    "unknown yard/ash",
		"fir.Far":    "unknown far",
	} {
		state, why, _ := strings.Cut(want, " ")
		r := ix.reach(must1(ix.find(name))[0])
		if state != unknown {
			why = ""
			state = want
		}
		if s := r.says(ix); s != state || !strings.Contains(r.Why, why) {
			t.Errorf("%s: %s: %q, want %s", name, s, r.Why, want)
		}
	}
	has(t, printed(t, func() { indexStatus([]string{"-dir", dir}) }), "Not known are the tests in deep/d_test.go: a build constraint leaves it out here.")
}

// What a program does that a test starts isn't seen.
func TestIndexStarts(t *testing.T) {
	if apart(t) {
		return
	}
	sub := "package cli\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tif os.Getenv(\"AS_CLI\") != \"\" {\n\t\tInside()\n\t\tos.Exit(0)\n\t}\n\tos.Exit(m.Run())\n}\n\n" +
		"func TestCLI(t *testing.T) {\n\tc := exec.Command(os.Args[0])\n\tc.Env = append(os.Environ(), \"AS_CLI=1\")\n\tif b, err := c.CombinedOutput(); err != nil {\n\t\tt.Fatal(string(b))\n\t}\n}\n"
	list := "package shed\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestLists(t *testing.T) { exec.Command(\"ls\").Run() }\n"
	dir := madeProject(t, map[string]string{
		"go.mod":            "module yard\n\ngo 1.25\n",
		"cli/a.go":          "package cli\n\nfunc Inside() {}\n",
		"cli/a_test.go":     sub,
		"shed/a.go":         "package shed\n\nfunc None() {}\n",
		"shed/shed_test.go": list,
	})
	ix, _ := indexed(t, dir, nil)
	r := ix.reach(must1(ix.find("Inside"))[0])
	if r.State != unknown || !strings.Contains(r.Why, "TestCLI (itself)") {
		t.Errorf("Inside: %+v", r)
	}
	if r := ix.reach(must1(ix.find("None"))[0]); !strings.Contains(r.Why, "1 test starts") || strings.Contains(r.Why, "TestLists") { // ls can't run it. The other test program has os/exec, so it could
		t.Errorf("None: %+v", r)
	}
	put1(dir, "shed/shed_test.go", strings.Replace(list, `"ls"`, `"sh", "-c", "true"`, 1))
	ix, _ = indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("None"))[0]); r.State != unknown || !strings.Contains(r.Why, "TestLists (sh)") {
		t.Errorf("None, with a shell: %+v", r)
	}
}

// What a test reads makes it run again, also what was read before the tests, and what can be asked of a file without opening it.
func TestIndexReads(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":             "module yard\n\ngo 1.25\n",
		"mode/a.go":          "package mode\n\nimport \"os\"\n\nvar key = \"YARD_\" + \"MODE\"\n\nvar Mode = os.Getenv(key)\n\nfunc Loud() bool { return Mode == \"loud\" && shout() }\n\nfunc shout() bool { return true }\n",
		"mode/a_test.go":     "package mode\n\nimport \"testing\"\n\nfunc TestMode(t *testing.T) { Loud() }\n",
		"conf/a.go":          "package conf\n\nfunc Long(b []byte) bool { return len(b) > 3 && long() }\n\nfunc long() bool { return true }\n",
		"conf/a_test.go":     "package conf\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nvar conf []byte\n\nfunc TestMain(m *testing.M) {\n\tconf, _ = os.ReadFile(\"testdata/conf\")\n\tos.Exit(m.Run())\n}\n\nfunc TestConf(t *testing.T) { Long(conf) }\n",
		"conf/testdata/conf": "abc",
		"size/a.go":          "package size\n\nimport \"os\"\n\nfunc Big(p string) bool {\n\ti, err := os.Stat(p)\n\treturn err == nil && i.Size() > 3 && big()\n}\n\nfunc big() bool { return true }\n",
		"size/a_test.go":     "package size\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc TestBig(t *testing.T) { Big(\"testdata/x\") }\n\nfunc ExampleBig() {\n\tfmt.Println(Big(\"none\"))\n\t// Output: false\n}\n",
		"size/testdata/x":    "abc",
	})
	t.Setenv("YARD_MODE", "")
	expect := func(when string, ran string, reaches ...string) {
		t.Helper()
		ix, l := indexed(t, dir, nil)
		if s := strings.Join(l, " "); s != ran {
			t.Errorf("%s: %q ran, not %q", when, s, ran)
		}
		if len(reaches) > 0 {
			if s := ix.says(t, reaches[0]); !strings.HasPrefix(s, reached) {
				t.Errorf("%s: %s is %s", when, reaches[0], s)
			}
		}
	}
	expect("at first", "ExampleBig TestBig TestConf TestMode")
	expect("the same", "")
	t.Setenv("YARD_MODE", "loud")
	expect("a variable that a package read", "TestMode", "mode.shout")
	put1(dir, "conf/testdata/conf", "abcdef")
	expect("a file that TestMain read", "TestConf", "conf.long")
	put1(dir, "size/testdata/x", "abcdef")
	expect("a file that grew", "TestBig", "size.big")
	put1(dir, "size/a_test.go", strings.Replace(must1(readText(dir, "size/a_test.go")), "Output: false", "Output: true", 1))
	ix, l := indexed(t, dir, nil)
	if x := ix.Tests[ix.test("./size ExampleBig")]; x.Result != "failed" || strings.Join(l, " ") != "ExampleBig" {
		t.Errorf("another output: %v ran, %+v", l, x)
	}
}

func readText(dir, file string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	return string(b), err
}

// What runs in the background from the start isn't the work of a test that only waits.
func TestIndexBackground(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":         "module yard\n\ngo 1.25\n",
		"tick/a.go":      "package tick\n\nimport \"time\"\n\nfunc init() { go loop() }\n\nfunc loop() {\n\tfor {\n\t\ttime.Sleep(20 * time.Millisecond)\n\t\tBeat()\n\t}\n}\n\nfunc Beat() {}\n\nfunc Work() { time.Sleep(100 * time.Millisecond) }\n",
		"tick/a_test.go": "package tick\n\nimport \"testing\"\n\nfunc TestWork(t *testing.T) { Work() }\n",
		"calm/a.go":      "package calm\n\nvar n = Used()\n\nfunc Used() int { return 1 }\n",
		"calm/a_test.go": "package calm\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) { Used() }\n",
	})
	ix, _ := indexed(t, dir, nil)
	r := ix.reach(must1(ix.find("Beat"))[0])
	if r.State != unknown || len(r.Hits) > 0 || len(r.Maybe) != 1 {
		t.Errorf("Beat: %+v", r)
	}
	if s := ix.says(t, "Work"); s != "reached TestWork 1/1" {
		t.Errorf("Work: %s", s)
	}
	if s := ix.says(t, "Used"); s != "reached TestUsed 1/1" { // the start ran it, too, but nothing goes on
		t.Errorf("Used: %s", s)
	}
}

// A package and its x_test can both have a test with one name, and go test runs both together.
func TestIndexTwins(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc One() {}\n\nfunc Two() {}\n\nfunc None() {}\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) { One() }\n",
		"b_test.go": "package yard_test\n\nimport (\n\t\"testing\"\n\n\t\"yard\"\n)\n\nfunc TestIt(t *testing.T) { yard.Two(); t.Skip(\"later\") }\n",
	})
	ix, l := indexed(t, dir, nil)
	if len(l) != 1 || len(ix.Tests) != 1 || ix.Tests[0].Result != "passed" {
		t.Errorf("%v of %+v", l, ix.Tests)
	}
	for name, want := range map[string]string{"One": "reached TestIt 1/1", "Two": "reached TestIt 1/1", "None": unreached} {
		if s := ix.says(t, name); s != want {
			t.Errorf("%s: %s", name, s)
		}
	}
	if _, l := indexed(t, dir, nil); l != nil {
		t.Errorf("%v ran again", l)
	}
}

// Recordings of parts of one test aren't as many tests.
func TestIndexCounts(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc One(n int) int { return n }\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) {\n\tt.Run(\"a\", func(t *testing.T) { One(1) })\n\tt.Run(\"b\", func(t *testing.T) { One(2) })\n}\n",
	})
	indexed(t, dir, nil)
	s := printed(t, func() {
		for _, run := range []string{"TestIt/a", "TestIt/b"} {
			indexRecord([]string{"-dir", dir, "-run", run, "-pkg", ".", "-title", run})
		}
		find([]string{"-dir", dir, "One"})
	})
	has(t, s, "reached by 1 test\n")
	if a := must1(openIndex(dir)).atlas(""); a.Fns[0].Tests != 1 {
		t.Errorf("the map says %d tests", a.Fns[0].Tests)
	}
}

// Who removes an index waits for who changes it, and who waited for that makes a new one.
func TestIndexRemoveWaits(t *testing.T) {
	dir := madeProject(t, map[string]string{"go.mod": "module yard\n\ngo 1.25\n", "a.go": "package yard\n"})
	home := must1(indexHome(must1(realDir(dir))))
	unlock := must1(owning(home))
	put1(home, "index.json", `{"index":3,"dir":""}`)
	order := make(chan string, 3)
	go func() { indexRemove([]string{"-dir", dir}); order <- "removed" }()
	time.Sleep(200 * time.Millisecond)
	if !exists(home, "index.json") {
		t.Fatal("it was removed while somebody changed it")
	}
	order <- "changed"
	unlock()
	if a, b := <-order, <-order; a != "changed" || b != "removed" {
		t.Error(a, b)
	}
	unlock = must1(owning(home))
	defer unlock()
	if _, err := os.Stat(home); err != nil {
		t.Error("the folder that is locked isn't there")
	}
}

// A damaged index says what it is and what to do, and one of before keeps its recordings.
func TestIndexDamaged(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod":    "module yard\n\ngo 1.25\n",
		"a.go":      "package yard\n\nfunc Pay(card string) int { return len(card) }\n\nfunc None() {}\n",
		"a_test.go": "package yard\n\nimport \"testing\"\n\nfunc TestPay(t *testing.T) { Pay(\"4111-made-up\") }\n",
	})
	indexed(t, dir, nil)
	printed(t, func() { indexRecord([]string{"-dir", dir, "-run", "TestPay", "-pkg", ".", "-redact", "card"}) })
	home := must1(indexHome(must1(realDir(dir))))
	whole := must1(readText(home, "index.json"))
	put1(home, "index.json", whole[:len(whole)/2])
	_, err := openIndex(dir)
	if err == nil {
		t.Fatal("half an index was read")
	}
	has(t, err.Error(), "the index of this project is damaged", "codetrace index -all makes it anew", "The 1 recording in "+filepath.Join(home, "recordings")+" stay")

	old := strings.Replace(whole, `{"index":3,`, `{"index":1,`, 1)
	if i := strings.Index(old, `"redact":["card"],`); i < 0 {
		t.Fatal("the index doesn't have what was redacted")
	}
	put1(home, "index.json", strings.Replace(old, `"redact":["card"],`, "", 1)) // as it was then
	ix := must1(openIndex(dir))
	if s := ix.says(t, "None"); s != unknown || len(ix.Recordings) != 1 || ix.Tests[0].State != unrun {
		t.Errorf("None: %s, %d recordings, %+v", s, len(ix.Recordings), ix.Tests)
	}
	if d, err := indexDir(filepath.Join(home, "index.json")); err != nil || d != ix.Dir {
		t.Errorf("serve finds %s, %v", d, err)
	}
	if _, _, _, err := ix.takeIn(take{dir: dir, run: "^TestPay$", pkg: ".", timeout: time.Minute}); err == nil || !strings.Contains(err.Error(), "Give them again") {
		t.Errorf("a recording with unknown redaction was replaced: %v", err)
	}
}

var billFiles = map[string]string{
	"go.mod":            "module bill\n\ngo 1.25\n",
	"bill.go":           "package bill\n\nimport (\n\t\"os\"\n\n\t\"bill/low\"\n)\n\nconst limit = 5\n\nfunc Check(n int, token string) int {\n\tif n > limit {\n\t\treturn Reject(n)\n\t}\n\treturn low.Add(n, len(token))\n}\n\nfunc Reject(n int) int { return -n }\n\nfunc Read(p string) int {\n\tb, _ := os.ReadFile(p)\n\tif len(b) > 3 {\n\t\treturn long()\n\t}\n\treturn 0\n}\n\nfunc long() int { return 1 }\n",
	"low/low.go":        "package low\n\nfunc Add(a, b int) int { return a + b }\n",
	"bill_test.go":      "package bill\n\nimport \"testing\"\n\nfunc TestRejects(t *testing.T) { Check(9, \"hunter2-made-up\") }\n\nfunc TestAdds(t *testing.T) { Check(1, \"hunter2-made-up\") }\n\nfunc TestReads(t *testing.T) { Read(\"testdata/x\") }\n",
	"testdata/x":        "abcdef",
	"docs/path.json":    `{"path": 1, "title": "Bills", "dir": "..", "stops": [{"run": "^TestReads$", "pkg": ".", "notes": "s/reads.json", "title": "Reading", "teaches": "How it reads.", "why": "It is short."}]}`,
	"docs/s/reads.json": `{"story":[{"title":"It is long","text":"So it calls long.","show":[{"call":1,"from":28,"to":28}]}]}`,
}

func recordIn(t *testing.T, dir, run string, more ...string) string {
	t.Helper()
	return printed(t, func() { indexRecord(append([]string{"-dir", dir, "-run", "^" + run + "$", "-pkg", "."}, more...)) })
}

// A newer coverage tells more than an older recording, whatever has changed.
func TestIndexOutvotes(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, billFiles)
	indexed(t, dir, nil)
	recordIn(t, dir, "TestRejects")
	recordIn(t, dir, "TestReads")
	for _, x := range [][5]string{
		{"the test", "bill_test.go", "Check(9", "Check(2", "Reject"},
		{"a constant", "bill.go", "limit = 5", "limit = 50", "Reject"},
		{"a file", "testdata/x", "abcdef", "ab", "bill.long"},
	} {
		put1(dir, x[1], strings.Replace(billFiles[x[1]], x[2], x[3], 1))
		if ix := must1(openIndex(dir)); !strings.HasPrefix(ix.says(t, x[4]), unknown) {
			t.Errorf("%s: before it ran again: %s", x[0], ix.says(t, x[4]))
		}
		ix, _ := indexed(t, dir, nil)
		if s := ix.says(t, x[4]); s != unreached+" "+map[bool]string{true: "TestReads", false: "TestRejects"}[x[4] == "bill.long"]+" old" {
			t.Errorf("%s: %s", x[0], s)
		}
		put1(dir, x[1], billFiles[x[1]])
		ix, _ = indexed(t, dir, nil)
		if s := ix.says(t, x[4]); !strings.HasPrefix(s, reached) {
			t.Errorf("%s, as it was: %s", x[0], s)
		}
	}
}

// A story is of what its test read, too.
func TestPathReads(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, billFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	file := filepath.Join(dir, "docs", "path.json")
	state := func(when, want string) {
		t.Helper()
		r := must1(must1(loadPath(file)).report())
		if s := r.Stops[0]; s.State != want {
			t.Errorf("%s: %s %v", when, s.State, s.Say)
		}
	}
	indexed(t, dir, nil)
	printed(t, func() { pathRecord([]string{file}) })
	state("at once", stopReady)
	put1(dir, "testdata/x", "ab")
	state("its file is shorter", stopStale)
	indexed(t, dir, nil)
	state("and it ran again", stopStale)
	put1(dir, "testdata/x", "abcdef")
	indexed(t, dir, nil)
	state("as it was", stopReady)

	// Without a coverage from when it was recorded, a newer one still tells.
	dir = madeProject(t, billFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	file = filepath.Join(dir, "docs", "path.json")
	printed(t, func() { pathRecord([]string{file}) })
	put1(dir, "testdata/x", "ab")
	indexed(t, dir, nil)
	state("recorded first", stopStale)
}

// A recording never has less redacted than the one that it replaces, unless the user says so.
func TestRedactStays(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, billFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	indexed(t, dir, nil)
	secret := func() bool {
		ix := must1(openIndex(dir))
		i := slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == ". TestAdds" })
		return strings.Contains(jsonText(must1(ix.trace(i)).Nodes), "hunter2")
	}
	hidden := func(when string) {
		t.Helper()
		if secret() {
			t.Errorf("%s: the secret is in the recording", when)
		}
	}
	recordIn(t, dir, "TestAdds", "-redact", "token")
	hidden("redacted")
	has(t, recordIn(t, dir, "TestAdds"), "as recordings in the index had that")
	hidden("again, without")
	recordIn(t, dir, "TestAdds", "-redact", "other")
	hidden("again, with another")
	put1(dir, "low/low.go", billFiles["low/low.go"]+"\nfunc More() {}\n")
	printed(t, func() { find([]string{"-dir", dir, "low.Add", "-record"}) })
	hidden("find -record")
	put1(dir, "low/low.go", strings.Replace(billFiles["low/low.go"], "a + b", "b + a", 1))
	indexed(t, dir, nil)
	has(t, printed(t, func() { atlasCommand([]string{"-dir", dir, "-record", "3", "-no-open"}) }), "TestAdds reaches")
	hidden("atlas -record")
	ix := must1(openIndex(dir))
	for what, s := range map[string]string{
		"behaviour": ix.recordCommand(ix.test(". TestAdds")),
		"the map":   ix.atlas("").Tests[ix.test(". TestAdds")].Do,
		"find":      printed(t, func() { find([]string{"-dir", dir, "Reject"}) }) + ix.optionsFor(". TestAdds"),
	} {
		if !strings.Contains(s, "-redact 'token|other'") {
			t.Errorf("%s says %s", what, s)
		}
	}
	recordIn(t, dir, "TestAdds", "-redact", "")
	if !secret() {
		t.Error("the user said that it needn't be redacted")
	}

	// A stop that gets a redact later isn't recorded until it has that, and nobody sees the old one there.
	put1(dir, "docs/path.json", strings.NewReplacer("^TestReads$", "^TestAdds$", `"notes": "s/reads.json"`, `"redact": "token"`).Replace(billFiles["docs/path.json"]))
	file := filepath.Join(dir, "docs", "path.json")
	r := must1(must1(loadPath(file)).report())
	if r.Stops[0].State != stopNone {
		t.Errorf("the stop is %s", r.Stops[0].State)
	}
	printed(t, func() { pathRecord([]string{file}) })
	hidden("path record")
	if r := must1(must1(loadPath(file)).report()); r.Stops[0].State != stopUntold {
		t.Errorf("then it is %s, %v", r.Stops[0].State, r.Stops[0].Say)
	}
}

// What a recording left out can change what a function does.
func TestIndexLeftOut(t *testing.T) {
	if apart(t) {
		return
	}
	for _, first := range []bool{true, false} { // whether there was a coverage when it was recorded
		dir := madeProject(t, billFiles)
		if first {
			indexed(t, dir, nil)
		}
		recordIn(t, dir, "TestAdds", "-skip", "^low/")
		seen := func() *Behaviour { ix := must1(openIndex(dir)); return ix.observe(must1(ix.find("Check"))[0]) }
		if b := seen(); b.Now == nil || len(b.Older) > 0 {
			t.Errorf("%v: at once: %+v", first, b)
		}
		put1(dir, "low/low.go", strings.Replace(billFiles["low/low.go"], "a + b", "a - b", 1))
		if b := seen(); b.Now != nil || len(b.Older) != 1 || !strings.Contains(b.Older[0].Why, "nobody can tell whether") {
			t.Errorf("%v: Check is as before, although what it called has changed: %+v", first, b.Now)
		}
	}
}

// Values that are written the same needn't be the same.
func TestBehaviourAlike(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod": "module same\n\ngo 1.25\n",
		"a.go": "package same\n\nimport \"fmt\"\n\ntype Boat struct{ Len int }\n\ntype any1 = any\n\ntype E1 struct{}\n\nfunc (E1) Error() string { return \"same\" }\n\ntype E2 struct{}\n\nfunc (E2) Error() string { return \"same\" }\n\n" +
			"func Kind(v any) string { return fmt.Sprintf(\"%T\", v) }\n\nfunc Alias(v any1) string { return fmt.Sprintf(\"%T\", v) }\n\nfunc First(err error) bool { _, ok := err.(E1); return ok }\n\nfunc Same(a, b *int) bool { return a == b }\n\nfunc Plain(n int, b Boat) int { calls++; return calls }\n\nvar calls int\n",
		"a_test.go": "package same\n\nimport \"testing\"\n\nfunc TestAll(t *testing.T) {\n\tKind(1)\n\tKind(int64(1))\n\tAlias(1)\n\tAlias(int64(1))\n\tFirst(E1{})\n\tFirst(E2{})\n\tx, y := 1, 1\n\tSame(&x, &x)\n\tSame(&x, &y)\n\tPlain(1, Boat{2})\n\tPlain(1, Boat{2})\n}\n",
	})
	recordIn(t, dir, "TestAll")
	for name, want := range map[string]string{"Kind": "v", "Alias": "v", "First": "err", "Same": "a, b", "Plain": ""} {
		s := printed(t, func() { behaviourCommand([]string{"-dir", dir, name}) })
		if !strings.Contains(s, "The same arguments, another result") {
			continue // the recording tells them apart
		}
		if is := strings.Contains(s, want+" may only look the same"); want != "" && !is || want == "" && strings.Contains(s, "may only look") {
			t.Errorf("%s: %s", name, s)
		}
	}
	has(t, printed(t, func() { behaviourCommand([]string{"-dir", dir, "Same"}) }), "a, b may only look the same")
	has(t, printed(t, func() { behaviourCommand([]string{"-dir", dir, "Plain"}) }), "The same arguments, another result")
}

// Tests that Python can't load, doctests and what a child process runs are no proof that nothing reaches a function.
func TestIndexPythonGaps(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"requirements.txt": "",
		"lib.py":           "def used():\n    return 1\n\n\ndef lone():\n    return 2\n",
		"test_a.py":        "import unittest\nimport lib\n\n\nclass A(unittest.TestCase):\n    def test_used(self):\n        lib.used()\n",
	})
	ix, _ := indexed(t, dir, nil)
	if s := ix.says(t, "lone"); s != unreached {
		t.Errorf("lone: %s", s)
	}
	put1(dir, "test_b.py", "import unittest\nimport no_such_module_made_up\nimport lib\n\n\nclass B(unittest.TestCase):\n    def test_lone(self):\n        lib.lone()\n")
	ix, _ = indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("lone"))[0]); r.State != unknown || !strings.Contains(r.Why, "test_b.py (it can't be loaded: ") {
		t.Errorf("lone, with a test that can't be loaded: %+v", r)
	}
	put1(dir, "test_b.py", "import subprocess\nimport sys\nimport unittest\n\n\nclass B(unittest.TestCase):\n    def test_lone(self):\n        subprocess.check_call([sys.executable, '-c', 'import lib; lib.lone()'])\n")
	ix, _ = indexed(t, dir, nil)
	if r := ix.reach(must1(ix.find("lone"))[0]); r.State != unknown || !strings.Contains(r.Why, "test_lone (python)") {
		t.Errorf("lone, in another process: %+v", r)
	}
}

// What pytest finds and the index can't run.
func TestIndexPytestGaps(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-pytest", true)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	dir = must1(realDir(dir))
	put1(dir, "extra/doc.py", "def shown():\n    \"\"\"\n    >>> shown()\n    3\n    \"\"\"\n    return 3\n\n\ndef slow():\n    return 4\n")
	put1(dir, "extra/test_slow.py", "from extra.doc import slow\n\n\ndef test_slow():\n    slow()\n")
	put1(dir, "extra/__init__.py", "")
	put1(dir, "pytest.ini", "[pytest]\naddopts = --doctest-modules -k 'not slow'\n")
	ix, _ := indexed(t, dir, nil)
	for name, why := range map[string]string{"shown": "a doctest", "slow": "the options of pytest leave it out"} {
		if r := ix.reach(must1(ix.find("doc." + name))[0]); r.State != unknown || !strings.Contains(r.Why, why) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

// Without pytest nothing of a project that needs it is measured: unittest would find other tests.
func TestIndexNeedsPytest(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{"pytest.ini": "[pytest]\n", "lib.py": "def used():\n    return 1\n", "test_a.py": "import lib\n\n\ndef test_used():\n    lib.used()\n"})
	exe, err := interpreter(dir)
	if err != nil {
		t.Skip(err)
	}
	if exec.Command(exe, "-c", "import pytest").Run() == nil {
		t.Skip("this Python has pytest")
	}
	ix, a, unlock := changing(dir, "", false)
	defer unlock()
	must(ix.compare(a))
	if _, err := ix.refresh(a, refresh{timeout: time.Minute, workers: 1, say: t.Logf}); !errors.Is(err, errLacking) || !strings.Contains(err.Error(), "are for pytest") {
		t.Errorf("it said %v", err)
	}
	if s := ix.says(t, "used"); s != unknown {
		t.Errorf("used: %s", s)
	}
}

func TestLessHidden(t *testing.T) {
	for _, x := range []struct {
		old, now Recording
		less     bool
	}{
		{Recording{}, Recording{}, false},
		{Recording{}, Recording{Redact: []string{"pin"}}, false},
		{Recording{Redact: []string{"pin"}}, Recording{}, true},
		{Recording{Redact: []string{"pin"}}, Recording{Redact: []string{"token"}}, true},
		{Recording{Redact: []string{"pin"}}, Recording{Redact: []string{"token", "pin"}}, false},
		{Recording{Redact: []string{"pin"}}, Recording{Unsaid: true, Hidden: true}, true},
		{Recording{Unsaid: true, Hidden: true}, Recording{}, true},
		{Recording{Unsaid: true}, Recording{}, false},
	} {
		if is := x.now.lessHidden(x.old); is != x.less {
			t.Errorf("%+v after %+v: %v", x.now, x.old, is)
		}
	}
}

// Asking about every function of a large project takes a moment, not minutes: it was once each test for each function.
func TestIndexLarge(t *testing.T) {
	ix := &Index{Tool: "made up", Lang: goLanguage.Lang, Files: map[string]IndexFile{}, Groups: map[string]*TestGroup{"p": {}}}
	for i := range 6000 {
		ix.Fns = append(ix.Fns, IndexFn{Name: fmt.Sprint("F", i), Pkg: "p", File: "p.go", Line: i, End: i, Pieces: [][4]int{{i, 1, i, 2}}})
	}
	for i := range 4000 {
		x := IndexTest{ID: fmt.Sprint(i), Group: "p", Told: true, State: fresh, Result: map[bool]string{true: "skipped", false: "passed"}[i%2 == 0]}
		for k := range 600 {
			x.Ran = append(x.Ran, part{(i + k*7) % 5000})
		}
		slices.SortFunc(x.Ran, func(a, b part) int { return a[0] - b[0] })
		ix.Tests = append(ix.Tests, x)
	}
	began, n := time.Now(), map[string]int{}
	for i := range ix.Fns {
		n[ix.reach(i).State]++
	}
	if d := time.Since(began); d > 40*time.Second { // a second if nothing else runs
		t.Errorf("it took %v", d)
	}
	if n[unreached] < 1000 || n[reached] < 4000 || n[unknown] > 0 {
		t.Error(n)
	}
}
