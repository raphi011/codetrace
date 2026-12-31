package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fruitBase and fruitHead are a module before and after a branch that has one of each kind of change.
var fruitBase = map[string]string{
	"go.mod": "module fruit\n\ngo 1.25\n",
	"stand/stand.go": `// Package stand sells fruit.
package stand

import (
	"errors"
	"fmt"
	"time"
)

const freeFrom = 5000

type Item struct {
	Name  string
	Price int
	N     int
}

type Receipt struct {
	Total int
	Stamp int64
}

func Buy(items []Item, member bool) (Receipt, error) {
	if len(items) == 0 {
		return Receipt{}, errors.New("no items")
	}
	total := round(Sum(items))
	if member {
		total -= discount(total)
	}
	total += delivery(total)
	return Receipt{Total: total, Stamp: stamp()}, nil
}

func Sum(items []Item) int {
	total := 0
	for _, i := range items {
		total += i.Price * i.N
	}
	return total
}

func discount(total int) int {
	return total / 20
}

func delivery(total int) int {
	if total >= freeFrom {
		return 0
	}
	return 490
}

func round(total int) int {
	return total / 5 * 5
}

func stamp() int64 {
	now := time.Now()
	return now.UnixNano()
}

func label(i Item) string {
	name := i.Name
	return fmt.Sprintf("%s, %d of them at %d", name, i.N, i.Price)
}

func Labels(items []Item) (out []string) {
	for _, i := range items {
		out = append(out, label(i))
	}
	return
}

func crates(n int) int {
	return (n + 9) / 10
}

func Pack(n int) int {
	return crates(n)
}

func Refund(n int) error {
	if n < 0 {
		return errors.New("negative")
	}
	return nil
}
`,
	"stand/stand_test.go": `package stand

import "testing"

func TestBuy(t *testing.T) {
	r, err := Buy([]Item{{"plum", 100, 3}, {"fig", 250, 20}}, true)
	if err != nil || r.Total == 0 {
		t.Fatal(r, err)
	}
}

func TestNothing(t *testing.T) {
	if _, err := Buy(nil, false); err == nil {
		t.Fatal("sold nothing")
	}
}

func TestLabels(t *testing.T) { Labels([]Item{{"plum", 100, 3}, {"fig", 250, 20}}) }

func TestPack(t *testing.T) { Pack(25) }

func TestOld(t *testing.T) { round(7) }
`,
	"far/far.go":      "package far\n\nfunc Away() int { return 1 }\n",
	"far/far_test.go": "package far\n\nimport \"testing\"\n\nfunc TestAway(t *testing.T) { Away() }\n",
}

func fruitHead() map[string]string {
	s := fruitBase["stand/stand.go"]
	for _, x := range [][2]string{
		{"freeFrom = 5000", "freeFrom = 9000"},
		{`errors.New("no items")`, `errors.New("nothing to sell")`},
		{"round(Sum(items))", "Sum(items)"},
		{"func round(total int) int {\n\treturn total / 5 * 5\n}\n\n", ""},
		{"total / 20", "total / 10"},
		{"\t\ttotal += i.Price * i.N\n", "\t\ttotal = add(total, i)\n"},
		{"func discount(", "func add(total int, i Item) int {\n\treturn total + i.Price*i.N\n}\n\nfunc discount("},
		{"now := time.Now()\n\treturn now.UnixNano()", "at := time.Now()\n\treturn at.UnixNano()"},
		{"label(i))", "tag(i))"},
		{"func label(", "func tag("},
		{"crates(n int) int {\n\treturn (n + 9) / 10", "crates(n, size int) int {\n\treturn (n + size - 1) / size"},
		{"return crates(n)", "return crates(n, 10)"},
		{`errors.New("negative")`, `errors.New("less than nothing")`},
	} {
		if !strings.Contains(s, x[0]) {
			panic(x[0])
		}
		s = strings.Replace(s, x[0], x[1], 1)
	}
	t := strings.Replace(fruitBase["stand/stand_test.go"], "func TestOld(t *testing.T) { round(7) }", "func TestStranger(t *testing.T) {\n\tif r, _ := Buy([]Item{{\"kiwi\", 80, 2}}, false); r.Total != 650 {\n\t\tt.Fatal(r)\n\t}\n}", 1)
	return map[string]string{"stand/stand.go": s, "stand/stand_test.go": t, "NEWS": "delivery is free from 90\n"}
}

// branch makes a repository with a main branch and another one that is checked out.
func branch(t *testing.T, base, head map[string]string) string {
	t.Helper()
	dir := madeProject(t, base)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "first")
	git(t, dir, "checkout", "-q", "-b", "work")
	for f, s := range head {
		put1(dir, f, s)
	}
	return dir
}

// walked runs the command, and gives what it wrote and said.
func walked(t *testing.T, dir string, args ...string) (*Changes, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "changes.json")
	var said string
	said = printed(t, func() { changesCommand(append([]string{"-dir", dir, "-t", path}, args...)) })
	return openChanges(path), said
}

func (c *Changes) fn(name string) ChangedFn {
	for _, f := range slices.Concat(c.Fns, c.Further, c.Renamed) {
		if f.Name == name {
			return f
		}
	}
	return ChangedFn{State: "not listed"}
}

// What was redacted stays so in a new file, whether the old one or a recording in the index had it, and only the user can say otherwise.
func TestChangesStayHidden(t *testing.T) {
	if apart(t) {
		return
	}
	src := "package till\n\ntype Card struct{ Pin, Code, Name string }\n\nfunc Open(c Card) string { return c.Name }\n"
	dir := branch(t, map[string]string{"go.mod": "module till\n\ngo 1.25\n", "till.go": src, "till_test.go": "package till\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) { Open(Card{\"pin-7\", \"code-8\", \"Ann\"}) }\n"},
		map[string]string{"till.go": strings.Replace(src, "return c.Name", "n := c.Name; return n", 1)})
	path := filepath.Join(t.TempDir(), "changes.json")
	make := func(args ...string) (string, string) {
		said := printed(t, func() { changesCommand(append([]string{"-dir", dir, "-t", path, "-times", "1"}, args...)) })
		return jsonText(openChanges(path).after[0].Nodes), said
	}
	for _, x := range []struct {
		args     []string
		pin, has bool // whether they can be read
		say      string
	}{
		{nil, true, true, ""},
		{[]string{"-redact", "pin"}, false, true, ""},
		{nil, false, true, "with -redact pin, as"},
		{[]string{"-redact", "code"}, false, false, "with -redact 'pin|code'"},
		{[]string{"-redact", "code"}, false, false, "with -redact 'pin|code'"},
		{[]string{"-redact", ""}, true, true, ""},
	} {
		nodes, said := make(x.args...)
		if strings.Contains(nodes, "pin-7") != x.pin || strings.Contains(nodes, "code-8") != x.has || !strings.Contains(said, x.say) || x.say == "" && strings.Contains(said, "with -redact") {
			t.Errorf("%q: %s\n%s", x.args, nodes, said)
		}
	}
	printed(t, func() { indexCommand([]string{"record", "-dir", dir, "-run", "^TestOpen$", "-redact", "code"}) })
	if nodes, said := make(); strings.Contains(nodes, "code-8") || !strings.Contains(said, "with -redact code") {
		t.Error("the index had it redacted:", nodes, said)
	}
}

// Tests that ask for the time or the size of a file run again only if there is a reason: a copy has other times than the project.
func TestChangesOfTimes(t *testing.T) {
	if apart(t) {
		return
	}
	src := "package till\n\nimport \"os\"\n\nfunc Size() int64 { i, _ := os.Stat(\"list.txt\"); return i.Size() }\n"
	dir := branch(t, map[string]string{"go.mod": "module till\n\ngo 1.25\n", "list.txt": "a\n", "till.go": src, "till_test.go": "package till\n\nimport \"testing\"\n\nfunc TestSize(t *testing.T) { Size() }\n"},
		map[string]string{"till.go": strings.Replace(src, "return i.Size()", "n := i.Size(); return n", 1)})
	ran := regexp.MustCompile(`(?m)^  (\d+) tests? run in`)
	for n, want := range []string{"1", "0"} {
		was := errout
		errout = must1(os.Create(filepath.Join(t.TempDir(), "said")))
		walked(t, dir, "-times", "1")
		said := string(must1(os.ReadFile(errout.Name())))
		errout.Close()
		errout = was
		if l := ran.FindAllStringSubmatch(said, -1); len(l) != 2 || l[0][1] != want || l[1][1] != want {
			t.Errorf("time %d: %s", n+1, said)
		}
	}
}

func (f ChangedFn) has(s string) bool {
	return slices.ContainsFunc(f.Diffs, func(d Diff) bool { return strings.Contains(d.String(), s) })
}

func TestChanges(t *testing.T) {
	if apart(t) {
		return
	}
	dir := branch(t, fruitBase, fruitHead())
	git(t, dir, "stash", "-q", "-u") // so that there is more in the repository than what is checked out
	git(t, dir, "stash", "apply", "-q")
	git(t, dir, "add", "NEWS")
	before := sum(t, dir)
	c, said := walked(t, dir)
	if after := sum(t, dir); before != after {
		t.Error("the repository isn't as it was")
	}
	if es, err := os.ReadDir(filepath.Join(filepath.Dir(cachePath()), "codetrace-index")); err == nil && len(es) > 0 {
		t.Errorf("an index was left: %v", es)
	}
	for name, want := range map[string]string{"stand.Buy": unlike, "stand.discount": unlike, "stand.Sum": sameSeen, "stand.add": isNew, "stand.round": isGone, "stand.stamp": varies,
		"stand.Labels": sameSeen, "stand.crates": sameSeen, "stand.Pack": sameSeen, "stand.Refund": notRun, "stand.delivery": unlike, "stand.tag": sameSeen, "stand.label": "not listed"} {
		if f := c.fn(name); f.State != want {
			t.Errorf("%s is %s, not %s: %s", name, f.State, want, f.Says)
		}
	}
	for name, l := range map[string][]string{
		"stand.Buy":      {"result 1.Total: 5035 -> 5260", `error, result 2: "no items" -> "nothing to sell"`, "varies between runs of the same code: result 1.Stamp", "inside it stand.round was called 1 time, and is not called now"},
		"stand.discount": {"result: 265 -> 530"},
		"stand.delivery": {"result: 0 -> 490", "line 53: ran -> didn't run"},
		"stand.Sum":      {"inside it stand.add was not called, and is called 2 times now"},
	} {
		for _, s := range l {
			if !c.fn(name).has(s) {
				t.Errorf("%s doesn't have %q: %v", name, s, c.fn(name).Diffs)
			}
		}
	}
	if len(c.Further) != 1 || len(c.Renamed) != 1 || c.Renamed[0].Was != "stand.label" || c.Count != (LineCount{All: 26, Recorded: 24, Unrun: 2}) {
		t.Errorf("further %d, renamed %v, lines %+v", len(c.Further), c.Renamed, c.Count)
	}
	if m := c.fn("stand.crates").More; !slices.ContainsFunc(m, func(s string) bool { return strings.Contains(s, "size is new") }) {
		t.Errorf("crates: %v", m)
	}
	has(t, said, "head: the working tree\n", "stand.Refund, stand/stand.go: -85 +85\n", "freeFrom, named in stand.delivery\n", "TestStranger is new, and passes\n", "TestOld is gone. At the base it passes\n",
		"NEWS: new, no code of the module\n", "The tests of 1 package weren't asked", "stand.round  stand/stand.go:54, gone\n")

	if o := c.Outside; len(o) != 1 || len(o[0].Lines) != 8 {
		t.Errorf("outside: %+v", o)
	}

	// One test, named, on commits that aren't checked out. The base is where the branch left, though main went on.
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "fruit")
	git(t, dir, "checkout", "-q", "main")
	put1(dir, "far/far.go", "package far\n\nfunc Away() int { return 2 }\n")
	git(t, dir, "commit", "-q", "-am", "main goes on")
	git(t, dir, "config", "user.email", "t@example.com")
	before = sum(t, dir)
	c, said = walked(t, dir, "-head", "work", "-run", "^TestStranger$", "-pkg", "./stand", "-times", "2", "-yes", "-redact", "Total|discount")
	if sum(t, dir) != before {
		t.Error("the repository isn't as it was")
	}
	has(t, said, "base: where work left main", "but not checked out", "with these files of the head: stand/stand_test.go")
	if c.Tests[0].Said != [2]string{"passed", "passed"} && !strings.HasPrefix(c.Tests[0].Said[1], "passed") {
		t.Errorf("%+v", c.Tests[0])
	}
	if len(c.Files) != 3 || c.fn("far.Away").State != "not listed" {
		t.Errorf("what main did is told as a change: %v", c.Files)
	}
	if f := c.fn("stand.Buy"); f.has("Total: 6") || strings.Contains(said, "650") || !slices.ContainsFunc(f.More, func(s string) bool { return strings.Contains(s, "redacted") }) {
		t.Errorf("redacted: %+v\n%s", f, said)
	}
}

// Nothing of a branch that isn't the user's runs without asking, and what was allowed once is remembered.
func TestChangesForeign(t *testing.T) {
	head := fruitHead()
	mark := filepath.Join(t.TempDir(), "ran")
	head["stand/stand_test.go"] += "\nfunc init() { os.WriteFile(\"" + mark + "\", nil, 0o600) }\n"
	head["stand/stand_test.go"] = strings.Replace(head["stand/stand_test.go"], `import "testing"`, "import (\n\t\"os\"\n\t\"testing\"\n)", 1)
	dir := branch(t, fruitBase, head)
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.email=stranger@example.com", "commit", "-q", "-m", "a gift")
	ends := func(head string) [2]*oneEnd {
		return endsOf(dir, "main", head)
	}
	ask := func(e [2]*oneEnd, yes bool) (err error) {
		s := printed(t, func() { err = asksForeign(dir, e, golang{}, yes) })
		if err != nil {
			has(t, s, "They are programs", "stranger@example.com")
		}
		return
	}
	stdin := os.Stdin
	os.Stdin, _ = os.Open(os.DevNull)
	defer func() { os.Stdin = stdin }()
	if ask(ends(""), false) == nil {
		t.Error("commits by somebody else would run without asking")
	}
	if err := ask(ends("work"), true); err != nil {
		t.Error(err)
	}
	if err := ask(ends("work"), false); err != nil {
		t.Errorf("it was allowed before: %v", err)
	}
	put1(dir, "stand/more.go", "package stand\n")
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.email=stranger@example.com", "commit", "-q", "-m", "one more")
	if ask(ends("work"), false) == nil {
		t.Error("what was allowed isn't what would run now")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("something ran")
	}
}

func endsOf(dir, base, head string) [2]*oneEnd {
	b, h, _, err := bothEnds(dir, base, head, nil)
	must(err)
	e := [2]*oneEnd{{Side: b}, {Side: h}}
	for _, x := range e {
		x.s, _, err = commitSnapshot(dir, x.Commit, "")
		must(err)
	}
	return e
}

// Names of branches and files are only names, whatever is in them, and no link of a commit leads out of its copy.
func TestChangesHostile(t *testing.T) {
	dir := branch(t, map[string]string{"go.mod": "module fruit\n", "a.go": "package fruit\n"}, map[string]string{
		"-x.go": "package fruit\n", "sub/--upload-pack=touch x": "a", "new\nline": "b", "$(touch y)": "c", "tab\there": "d", "run.sh": "#!/bin/sh\n", "deep/at/file": "e"})
	must(os.Chmod(filepath.Join(dir, "run.sh"), 0o700))
	for name, at := range map[string]string{"out": "/etc/passwd", "up": "../../../etc/passwd", "round": "round", "good": "a.go", "deep/at/top": "../..", "sly": "deep/at/top/../../b", "none": "nothing here"} {
		must(os.Symlink(at, filepath.Join(dir, name)))
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "odd")
	for _, ref := range []string{"--all", "-h", "", "a\nb", "main..work", "nobody", "main:a.go", "@{upstream}", "--output=x"} {
		if s, err := commitOf(dir, ref); err == nil {
			t.Errorf("%q is a commit: %s", ref, s)
		}
	}
	at := must1(commitOf(dir, "work"))
	s, _, err := commitSnapshot(dir, at, "")
	must(err)
	for name, want := range map[string]string{"-x.go": "package fruit\n", "sub/--upload-pack=touch x": "a", "new\nline": "b", "$(touch y)": "c", "tab\there": "d", "good": "package fruit\n", "deep/at/top/a.go": "package fruit\n"} {
		if b, err := os.ReadFile(filepath.Join(s.base, name)); string(b) != want {
			t.Errorf("%q: %q %v", name, b, err)
		}
	}
	if i, err := os.Stat(filepath.Join(s.base, "run.sh")); err != nil || i.Mode().Perm()&0o100 == 0 {
		t.Error("run.sh can't be run any more")
	}
	if fmt.Sprint(s.left) != "[none out round sly up]" {
		t.Errorf("left: %v", s.left)
	}
	to := filepath.Join(t.TempDir(), "copy")
	must(s.fresh(to, nil))
	if x := s.touched(to, nil); x != nil {
		t.Errorf("the copy differs: %v", x)
	}
	if exists(dir, "x", "y") {
		t.Error("a name was run")
	}

	// A tree can be made that git itself would never write.
	blob := strings.TrimSpace(must1(gitOut(dir, "rev-parse", "HEAD:a.go")))
	tree := filepath.Join(t.TempDir(), "tree")
	must(os.WriteFile(tree, []byte("100644 .git\x00"+unhex(blob)), 0o600))
	out := must1(gitOut(dir, "hash-object", "-t", "tree", "-w", "--literally", tree))
	if _, _, err := commitSnapshot(dir, strings.TrimSpace(out), ""); err == nil || !strings.Contains(err.Error(), "no repository should have") {
		t.Errorf("a file named .git: %v", err)
	}
}

func unhex(s string) string {
	var b []byte
	for i := 0; i < len(s); i += 2 {
		var x byte
		fmt.Sscanf(s[i:i+2], "%02x", &x)
		b = append(b, x)
	}
	return string(b)
}

func TestChangesEnds(t *testing.T) {
	dir := branch(t, map[string]string{"a.go": "package a\n"}, nil)
	say := func(base, head string) string {
		b, h, _, err := bothEnds(dir, base, head, nil)
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("%s [%s] to %s [%s]", b.Name, b.Subject, h.Name, h.Subject)
	}
	step := func(file, msg string) {
		put1(dir, file, msg)
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", msg)
	}
	for _, x := range []struct{ base, head, want string }{{"", "", "are the same commit"}} {
		if s := say(x.base, x.head); !strings.Contains(s, x.want) {
			t.Error(s)
		}
	}
	put1(dir, "b", "b")
	if s := say("", ""); s != "HEAD [first] to the working tree [first]" {
		t.Error(s)
	}
	step("b", "second")
	git(t, dir, "checkout", "-q", "main")
	step("c", "aside")
	if s := say("", "work"); s != "where work left main [first] to work [second]" {
		t.Error(s)
	}
	if s := say("", ""); !strings.Contains(s, "no main branch") { // it is the main branch itself
		t.Error(s)
	}
	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	if s := say("", ""); s != "where HEAD left origin/main [first] to HEAD [aside]" {
		t.Error(s)
	}
	git(t, dir, "checkout", "-q", "work")
	if s := say("", ""); s != "where HEAD left origin/main [first] to HEAD [second]" {
		t.Error(s)
	}
	if s := say("HEAD~1", ""); s != "HEAD~1 [first] to HEAD [second]" {
		t.Error(s)
	}
}

// madeRun is a recording of calls, each as "depth function arg=value ... -> result", where a name with a star runs at the same time as others.
func madeRun(calls ...string) *Trace {
	tr := &Trace{Version: version, Lang: Lang{ID: "go", PkgSep: "/"}, Files: map[string]string{"f.go": strings.Repeat("x()\n", 60)}}
	at := map[string]int{}
	var up []int
	for i, c := range calls {
		left, out, _ := strings.Cut(c, " -> ")
		f := strings.Fields(left)
		depth := int(f[0][0] - '0')
		name, free := strings.CutSuffix(f[1], "*")
		n := Node{Up: -1, At: i, From: i, To: i, Out: []string{out}, Go: free}
		var ps []string
		for _, a := range f[2:] {
			k, v, _ := strings.Cut(a, "=")
			ps, n.In = append(ps, k), append(n.In, v)
		}
		k, ok := at[name]
		if !ok {
			k = len(tr.Fns)
			at[name] = k
			tr.Fns = append(tr.Fns, Fn{Name: name, File: "f.go", Line: k + 1, Body: k + 1, End: k + 1, Params: ps, Seg: k})
			tr.Segs = append(tr.Segs, Seg{Fn: k, A: [2]int{k + 1, 1}, B: [2]int{k + 1, 4}})
		}
		if n.Fn = k; depth > 0 {
			n.Up = up[depth-1]
		}
		up = append(up[:depth], i)
		tr.Nodes = append(tr.Nodes, n)
	}
	return tr
}

// Calls are matched by what called them, their function and their arguments, and not at all where that leaves a choice.
func TestMeet(t *testing.T) {
	key := func(only string, side string) func(*Trace, int) string {
		return func(t *Trace, i int) string {
			if n := t.Fns[i].Name; slices.Contains(strings.Fields(only), n) {
				return side + n
			}
			return "p" + t.Fns[i].Name
		}
	}
	for _, x := range []struct {
		name         string
		a, b         []string
		onlyA, onlyB string
		want         string
		lost         int
	}{
		{"other arguments of the only call", []string{"0 F a=1"}, []string{"0 F a=2"}, "", "", "[0]", 0},
		{"one is gone in the middle", []string{"0 M", "1 F a=1", "1 F a=2", "1 F a=3"}, []string{"0 M", "1 F a=1", "1 F a=3"}, "", "", "[0 1 -1 2]", 0},
		{"one is new at the start", []string{"0 M", "1 F a=1", "1 F a=2"}, []string{"0 M", "1 F a=0", "1 F a=1", "1 F a=2"}, "", "", "[0 2 3]", 0},
		{"the same call less often", []string{"0 M", "1 F a=1", "1 F a=1", "1 F a=1"}, []string{"0 M", "1 F a=1", "1 F a=1"}, "", "", "[0 -1 -1 -1]", 1},
		{"others, and not as many", []string{"0 M", "1 F a=1", "1 F a=2"}, []string{"0 M", "1 F a=3", "1 F a=4", "1 F a=5"}, "", "", "[0 -1 -1]", 1},
		{"at the same time, with other arguments", []string{"0 M", "1 F* a=1", "1 F* a=2"}, []string{"0 M", "1 F* a=3", "1 F* a=4"}, "", "", "[0 -1 -1]", 1},
		{"at the same time, in another order", []string{"0 M", "1 F* a=1", "1 F* a=2"}, []string{"0 M", "1 F* a=2", "1 F* a=1"}, "", "", "[0 2 1]", 0},
		{"a part moved into a new function", []string{"0 M", "1 F a=1"}, []string{"0 M", "1 N", "2 F a=1"}, "", "N", "[0 2]", 0},
		{"and out of one", []string{"0 M", "1 N", "2 F a=1"}, []string{"0 M", "1 F a=1"}, "N", "", "[0 -1 1]", 0},
		{"called by another one", []string{"0 M", "1 F a=1", "0 L"}, []string{"0 M", "0 L", "1 F a=1"}, "", "", "[0 -1 1]", 0},
		{"one more parameter", []string{"0 M", "1 F a=1", "1 F a=2"}, []string{"0 M", "1 F b=9 a=2", "1 F b=9 a=1"}, "", "", "[0 2 1]", 0},
	} {
		m := meet(madeRun(x.a...), madeRun(x.b...), key(x.onlyA, "a"), key(x.onlyB, "b"), func(v string) string { return v })
		if fmt.Sprint(m.to) != x.want || len(m.lost) != x.lost {
			t.Errorf("%s: %v, %d lost", x.name, m.to, len(m.lost))
		}
	}
}

// Only what is the same in all runs of each side and differs between them is a difference.
func TestCompareRuns(t *testing.T) {
	same := func(t *Trace, i int) string { return "p" + t.Fns[i].Name }
	for _, x := range []struct {
		name string
		a, b [][]string
		want string
	}{
		{"nothing", [][]string{{"0 F a=1 -> 2"}, {"0 F a=1 -> 2"}}, [][]string{{"0 F a=1 -> 2"}, {"0 F a=1 -> 2"}}, ""},
		{"a result", [][]string{{"0 F -> 2"}, {"0 F -> 2"}}, [][]string{{"0 F -> 3"}, {"0 F -> 3"}}, "differs result result 2 3"},
		{"chance on both sides", [][]string{{"0 F -> 2"}, {"0 F -> 3"}}, [][]string{{"0 F -> 4"}, {"0 F -> 5"}}, "varies result result 2 4"},
		{"chance on one side", [][]string{{"0 F -> 2"}, {"0 F -> 2"}}, [][]string{{"0 F -> 4"}, {"0 F -> 2"}}, "varies result result 2 4"},
		{"a field beside one that varies", [][]string{{`0 F -> T{ID:"a",·N:1}`}, {`0 F -> T{ID:"b",·N:1}`}}, [][]string{{`0 F -> T{ID:"c",·N:2}`}, {`0 F -> T{ID:"d",·N:2}`}}, `varies result result.ID "a" "c"; differs result result.N 1 2`},
		{"keys that vary", [][]string{{`0 F -> map{"a":1}`}, {`0 F -> map{"b":1}`}}, [][]string{{`0 F -> map{"c":1}`}, {`0 F -> map{"d":1}`}}, `varies result result map{"a":1} map{"c":1}`},
		{"a new field", [][]string{{`0 F -> T{N:1}`}}, [][]string{{`0 F -> T{N:1,·M:2}`}}, `differs result result.M not there 2`},
		{"a type's name", [][]string{{`0 F -> T{N:1}`}}, [][]string{{`0 F -> U{N:1}`}}, `differs type the type of result T U`},
		{"a type's name and what is in it", [][]string{{`0 F -> &T{N:1}`}}, [][]string{{`0 F -> &U{N:2}`}}, `differs type the type of result T U; differs result result.N 1 2`},
		{"the type of a field", [][]string{{`0 F -> T{S:A{N:1}}`}}, [][]string{{`0 F -> T{S:B{N:1}}`}}, `differs type the type of result.S A B`},
		{"a type that varies", [][]string{{`0 F -> T{N:1}`}, {`0 F -> U{N:1}`}}, [][]string{{`0 F -> U{N:1}`}, {`0 F -> U{N:1}`}}, `varies type the type of result T U`},
		{"a type that only has another name", [][]string{{`0 F -> [Old{N:1}]`}}, [][]string{{`0 F -> [New{N:1}]`}}, ``},
		{"a field that nobody looks into", [][]string{{`0 F -> T{N:1}`}}, [][]string{{`0 F -> T{N:1,·mu:sync.Mutex{…}}`}}, ``},
		{"a number written another way", [][]string{{"0 F -> 1"}}, [][]string{{"0 F -> 1.0"}}, "differs result result 1 1.0"},
		{"such a number in a list", [][]string{{"0 F -> [1,·2]"}}, [][]string{{"0 F -> [1,·2.0]"}}, "differs result result[1] 2 2.0"},
		{"one element", [][]string{{`0 F -> [1,·2,·3]`}}, [][]string{{`0 F -> [1,·9,·3]`}}, `differs result result[1] 2 9`},
		{"a call more", [][]string{{"0 M", "1 F -> 1"}}, [][]string{{"0 M", "1 F -> 1", "1 F -> 1"}}, "differs calls F called 1 time called 2 times"},
		{"a call that varies", [][]string{{"0 M", "1 F -> 1"}, {"0 M"}}, [][]string{{"0 M", "1 F -> 1"}, {"0 M", "1 F -> 1"}}, "varies calls F called 1 time called 1 time"},
		{"another order", [][]string{{"0 M", "1 F -> 1", "1 G -> 1"}}, [][]string{{"0 M", "1 G -> 1", "1 F -> 1"}}, "differs order the order of its calls F, G G, F"},
		{"another order at the same time", [][]string{{"0 M", "1 F* -> 1", "1 G* -> 1"}}, [][]string{{"0 M", "1 G* -> 1", "1 F* -> 1"}}, ""},
	} {
		c := &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}, types: map[string]string{"Old": "New"}}
		runs := func(l [][]string) (ts []*Trace) {
			for _, calls := range l {
				tr := madeRun(calls...)
				for i := range tr.Nodes {
					tr.Nodes[i].Out[0] = strings.NewReplacer("·", " ", ":", ": ").Replace(tr.Nodes[i].Out[0])
				}
				ts = append(ts, tr)
			}
			return
		}
		c.add(0, runs(x.a), runs(x.b), same, same, func(string) map[int]int { return nil })
		l := []string{}
		for _, k := range []string{"pM", "pF", "pG"} {
			if f := c.fns[k]; f != nil {
				for _, d := range f.diffs {
					l = append(l, strings.Join([]string{d.State, d.Kind, d.What, d.A, d.B}, " "))
				}
			}
		}
		if s := strings.Join(l, "; "); strings.ReplaceAll(s, ": ", ":") != x.want {
			t.Errorf("%s: %s", x.name, s)
		}
	}
}

func TestMatchFns(t *testing.T) {
	long := func(name string, more string) string {
		return "func " + name + "(items []Item, by int) int {\n\tsum := 0\n\tfor _, i := range items {\n\t\tif i.Price > by {\n\t\t\tsum += i.Price * i.N\n\t\t}\n\t}\n" + more + "\treturn sum\n}\n"
	}
	side := func(files map[string]string) *codeSide {
		var fns []IndexFn
		for f, src := range files {
			ls := strings.Split(src, "\n")
			for i, l := range ls {
				if m := regexp.MustCompile(`^func (\w+)\(`).FindStringSubmatch(l); m != nil {
					end := i
					for ls[end] != "}" && !strings.HasSuffix(ls[i], "}") {
						end++
					}
					fns = append(fns, IndexFn{Name: m[1], Pkg: "m/" + strings.Split(f, "/")[0], File: f, Line: i + 1, End: end + 1})
				}
			}
		}
		slices.SortFunc(fns, func(a, b IndexFn) int { return strings.Compare(a.File+a.Name, b.File+b.Name) })
		return newCode(files, fns, must1(golang{}.language()).Lang)
	}
	for _, x := range []struct{ name, a, b, want string }{
		{"the same", long("A", ""), long("A", ""), "A=A same"},
		{"comments and layout", long("A", ""), strings.Replace(long("A", "\t// more\n"), "\t\t\tsum", "\t\t\t\tsum", 1), "A=A same"},
		{"space in a text", "func A() string { return \"a  b\" }\n", "func A() string { return \"a b\" }\n", "A=A"},
		{"another name", long("A", ""), long("B", ""), "A=B same"},
		{"another name and a line more", long("A", ""), long("B", "\tsum++\n"), "A=B"},
		{"two that it can be", long("A", ""), long("B", "\tsum++\n") + long("C", "\tsum--\n"), "A gone open, B new open, C new"},
		{"only the usual checks are the same", "func A(name string) (int, error) {\n\tif name == \"\" {\n\t\treturn 0, ErrEmpty\n\t}\n\tid, err := lookup(name)\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn id, nil\n}\n",
			"func B(ref string) (int, error) {\n\tif ref == \"\" {\n\t\treturn 0, ErrEmpty\n\t}\n\tn, err := remove(ref)\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn n * 100, nil\n}\n", "A gone, B new"},
		{"short ones", "func A(n int) int { return n / 5 * 5 }\n", "func B(n int) int { return n + 1 }\n", "A gone, B new"},
	} {
		a, b := side(map[string]string{"p/x.go": x.a}), side(map[string]string{"p/x.go": x.b})
		var l []string
		for _, p := range matchFns(a, b, nil) {
			s := ""
			switch {
			case p.a < 0:
				s = b.fns[p.b].Name + " new"
			case p.b < 0:
				s = a.fns[p.a].Name + " gone"
			default:
				s = a.fns[p.a].Name + "=" + b.fns[p.b].Name
			}
			if p.same {
				s += " same"
			}
			if p.open != "" {
				s += " open"
			}
			l = append(l, s)
		}
		slices.Sort(l)
		if s := strings.Join(l, ", "); s != x.want {
			t.Errorf("%s: %s", x.name, s)
		}
	}
	if m := movedFiles(map[string]string{"a.go": long("A", ""), "b.go": "package b\n"}, map[string]string{"c/a.go": long("A", "\tsum++\n"), "b.go": "package b\n"}); fmt.Sprint(m) != "map[a.go:c/a.go]" {
		t.Error(m)
	}
}

// changesOf is a small walkthrough with one test, as a file has it.
func changesFileOf(t *testing.T) (string, []byte) {
	a, b := madeRun("0 F a=1 -> 2"), madeRun("0 F a=1 -> 3")
	for _, tr := range []*Trace{a, b} {
		tr.Files["f.go"] = "func F(a int) int { return a + 1 }\n"
		tr.Lang.Name = "Go"
		tr.Title = "TestF"
	}
	c := &Changes{Changes: changesVersion, Title: "What work changes", Notes: []string{"A note."}, How: []string{}, News: []TestNews{}, Outside: []ChangedPart{}, Further: []ChangedFn{}, Root: "/made/up", Lang: a.Lang, Base: Side{Name: "main", Commit: strings.Repeat("a", 40)}, Head: Side{Name: "work", Commit: strings.Repeat("b", 40)},
		Tests: []ChangedTest{{ID: ". TestF"}}, Files: []ChangedFile{{File: "f.go", Is: "changed", Kind: "source"}}, Fns: []ChangedFn{{Name: "F", File: "f.go", Line: 1, State: unlike, Says: "It differs in . TestF.", Diffs: []Diff{{State: unlike, Kind: "result", What: "result", A: "2", B: "3", Call: [2]int{0, 0}}},
			Lines: []ChangedLine{{DiffLine: DiffLine{"-", 1, "func F(a int) int { return a + 1 }"}, Ran: "recorded"}}}}, before: []*Trace{a}, after: []*Trace{b}}
	js := must1(c.pack())
	path := filepath.Join(t.TempDir(), "changes.json")
	must(os.WriteFile(path, js, 0o600))
	return path, js
}

// A file says nothing that isn't checked: who made it, which calls it names, and whether the words fit.
func TestChangesFile(t *testing.T) {
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	path, js := changesFileOf(t)
	if openChanges(path).Here {
		t.Error("it wasn't made here")
	}
	must(keepRan(changesMark(js)))
	if !openChanges(path).Here {
		t.Error("it was made here")
	}
	words := filepath.Join(t.TempDir(), "words.json")
	annotated := func(s string) string {
		must(os.WriteFile(words, []byte(`{"functions": [{"fn": "F", `+s+`}]}`), 0o600))
		c := openChanges(path)
		out := printed(t, func() { c.annotate(words) })
		if c.Fns[0].Note != nil {
			js := must1(c.pack())
			must(os.WriteFile(path, js, 0o600))
			must(keepRan(changesMark(js)))
		}
		return out
	}
	for _, x := range [][2]string{
		{`"text": "It gives {now}, not {was}.", "evidence": [{"call": 0, "name": "return", "value": "2", "as": "was"}]`, "{now} has no evidence"},
		{`"text": "It gives 3.", "evidence": [{"call": 0, "name": "return", "value": "3"}]`, "evidence 1"},
		{`"text": "It gives 77.", "evidence": [{"call": 0, "name": "return", "value": "2"}]`, "the number 77"},
		{`"text": "It always gives more.", "evidence": [{"call": 0, "name": "return", "value": "2"}]`, "one case"},
		{`"text": "It gives more."`, "needs evidence"},
		{`"text": "It gives more.", "test": 4, "evidence": [{"call": 0, "name": "return", "value": "2"}]`, "from 1 to 1"},
	} {
		if s := annotated(x[0]); !strings.Contains(s, x[1]) {
			t.Errorf("%s: %s", x[0], s)
		}
	}
	if s := annotated(`"text": "It gives {now}, not {was}.", "evidence": [{"call": 0, "name": "return", "value": "2", "as": "was"}, {"in": "after", "call": 0, "name": "return", "value": "3", "as": "now"}]`); s != "" {
		t.Error(s)
	}
	c := openChanges(path)
	if s := printed(t, func() { c.print(path, true) }); !strings.Contains(s, "somebody's words: It gives 3, not 2.") || strings.Contains(s, "NOT MADE HERE") {
		t.Error(s)
	}
	must1(c.run("1/after"))
	for _, id := range []string{"0", "2", "x", "1/fix", ""} {
		if _, err := c.run(id); err == nil {
			t.Errorf("there is a run %q", id)
		}
	}
	js = must1(os.ReadFile(path))
	edited := func(from, to string) (*Changes, error) {
		if !strings.Contains(string(js), from) {
			t.Fatalf("no %s in %s", from, js)
		}
		return readChanges([]byte(strings.Replace(string(js), from, to, 1)))
	}
	if c := must1(edited(`"a":"2"`, `"a":"5\u001b[2J\nx"`)); c.Here || c.Fns[0].Diffs[0].A != `5\x1b[2J\nx` {
		t.Errorf("%v %q", c.Here, c.Fns[0].Diffs[0].A)
	}
	if c := must1(edited("It gives {now}", "It gave 88, {now}")); c.Fns[0].Note != nil || !strings.Contains(strings.Join(c.Notes, " "), "88") {
		t.Error("words that nothing shows stay")
	}
	for _, x := range [][2]string{{`"call":[0,0]`, `"call":[0,7]`}, {`"test":0`, `"test":3`}, {`"has":[true,true]`, `"has":[true,false]`}, {`"changes":1`, `"changes":9`}} {
		c, err := edited(x[0], x[1])
		if err == nil && x[0] != `"has":[true,true]` {
			t.Errorf("%s was read", x[1])
		} else if err == nil && c.after[0] != nil {
			t.Error("a recording that isn't told is there")
		}
	}
}

// Python has one program for all tests, and a function in a class is indented.
func TestChangesPython(t *testing.T) {
	if apart(t) {
		return
	}
	pythonProject(t, "python-shop", false) // or it is skipped
	stand := `import random

FREE = 50


class Stand:
    def __init__(self):
        self.sold = []

    def buy(self, name, price):
        """Sells one."""
        self.sold.append(name)
        return {"name": name, "price": self.total(price), "id": random.random()}

    def total(self, price):
        if price > FREE:
            return price
        return price + 5

    def unused(self):
        return 1


def refund(n):
    if n < 0:
        raise ValueError("negative")
    return n
`
	tests := `import unittest
import stand


class StandTest(unittest.TestCase):
    def test_buy(self):
        stand.Stand().buy("plum", 10)

    def test_refund(self):
        with self.assertRaises(ValueError):
            stand.refund(-1)
`
	head := strings.NewReplacer("price + 5", "price + 7", `"negative"`, `"less than nothing"`, "return 1\n", "return 2\n", `"""Sells one."""`, `"""Sells one of them."""`).Replace(stand)
	dir := branch(t, map[string]string{"pyproject.toml": "[project]\nname = \"stand\"\n", "stand.py": stand, "test_stand.py": tests}, map[string]string{"stand.py": head,
		"test_stand.py": tests + "\n    def test_total(self):\n        self.assertEqual(stand.Stand().total(3), 10)\n"})
	c, said := walked(t, dir, "-times", "2")
	for name, x := range map[string][2]string{"stand.Stand.total": {unlike, "result: 15 -> 17"}, "stand.refund": {unlike, "less than nothing"}, "stand.Stand.unused": {notRun, ""}, "stand.Stand.buy": {unlike, `result["price"]: 15 -> 17`}} {
		if f := c.fn(name); f.State != x[0] || x[1] != "" && !f.has(x[1]) {
			t.Errorf("%s: %s %v", name, f.State, f.Diffs)
		}
	}
	if f := c.fn("stand.Stand.buy"); !f.has("varies between runs of the same code: result[\"id\"]") {
		t.Errorf("buy: %v", f.Diffs)
	}
	has(t, said, "test_total is new, and passes")
	if t.Failed() {
		t.Log(said)
	}
}

// The page shows what the file has, and leads into both recordings of a call.
func TestChangesPage(t *testing.T) {
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	a, b := madeRun("0 M", "1 F a=1 -> 2", "1 F a=2 -> 4", "1 F a=3 -> 6"), madeRun("0 M", "1 F a=2 -> 5", "1 F a=3 -> 6")
	path, _ := changesFileOf(t)
	c := openChanges(path)
	c.before, c.after = []*Trace{a}, []*Trace{b}
	c.Tests[0].To = []int{0, -1, 1, 2}
	c.Fns[0].Lines[0].N, c.Fns[0].Lines[0].T = 2, "x()"
	c.Fns[0].Lines = append(c.Fns[0].Lines, ChangedLine{DiffLine: DiffLine{"+", 3, "x()"}, Ran: unknown}, ChangedLine{DiffLine: DiffLine{"+", 4, "x()"}, Ran: notRun})
	c.Fns[0].Diffs = []Diff{{State: unlike, Kind: "result", What: "result", A: "4", B: "5", Call: [2]int{2, 1}}, {State: varies, Kind: "argument", What: "a", A: "1", Call: [2]int{1, -1}}}
	must(os.WriteFile(path, must1(c.pack()), 0o600))
	c = openChanges(path)
	has(t, strings.ReplaceAll(pageOf(t, c.page("c.json"), nil), "\u00a0", " "), "all changes, not made here\nBehaves differently: 1\n# F: It differs in . TestF.\n  -2 recorded in colours\n",
		"  result: 4 -> 5\n    test 1 before, #2 F -t 'c.json#1/before'\n    other side test 1 after, #1 F -t 'c.json#1/after'\n    test 1 after, #1 F -t 'c.json#1/after'\n    other side test 1 before, #2 F -t",
		"  Varies between runs of the same code: argument a: 1 -> undefined\n    test 1 before, #1 F -t 'c.json#1/before'\n    other side test 1 after, #0 M, no match -t", "    escape all changes\n", "Changed lines that no test ran: F +4\nChanged lines of which nobody knows whether a test runs them: F +3\n", "nothing there: all changes\n")
	c.Tests[0].To[1] = 7
	if err := c.fits(); err == nil {
		t.Error("a call that isn't there is matched")
	}
}

// codetrace serve lists it and opens it, but asks no agent about it.
func TestChangesShelf(t *testing.T) {
	s, dir, _ := shelfOf(t)
	_, js := changesFileOf(t)
	put1(dir, "c.json", string(js))
	put1(dir, "old.json", strings.Replace(string(js), `"changes":1`, `"changes":99`, 1))
	put1(dir, "bent.json", strings.Replace(string(js), `"packed":"`, `"packed":"AAAA`, 1))
	cs := s.list().Cards
	if len(cs) < 3 {
		t.Errorf("%+v", cs)
	}
	for _, c := range cs {
		switch {
		case c.Name == "c.json" && (c.Kind != "changes" || c.Bad != "" || c.States[unlike] != 1 || c.Git == nil || c.Title != "What work changes"):
			t.Errorf("%+v", c)
		case c.Name == "old.json" && (c.Bad == "" || !strings.Contains(c.Do, "codetrace changes")):
			t.Errorf("%+v", c)
		}
	}
	has(t, pageOf(t, map[string]any{"list": s.list()}, nil, "shelf"), "Changes What work changes: 1 changed function, 1 seen to behave differently\n")
	e, err := editionOf(must1(os.ReadFile(filepath.Join(dir, "c.json"))))
	must(err)
	if _, tr, err := e.run("1/after"); err != nil || tr == nil || e.root() != "/made/up" || len(e.traces()) != 2 {
		t.Errorf("%v %s", err, e.root())
	}
	if e.closed("") == "" {
		t.Error("an agent would be asked")
	}
	if _, err := editionOf(must1(os.ReadFile(filepath.Join(dir, "bent.json")))); err == nil {
		t.Error("one that can't be read is opened")
	}
}

// A refactoring makes other objects in another order, takes other ways to the same values and declares its variables elsewhere. None of
// that is behaviour, so nothing differs, and nothing varies either.
func TestChangesObjects(t *testing.T) {
	if apart(t) {
		return
	}
	src := `package yard

import "slices"

type Crate struct {
	ID    string
	State string
	Parts []*Part
	Next  *Crate
}

type Part struct{ Weight int }

func Fill(id string, weights []int) *Crate {
	c := &Crate{ID: id, State: "open"}
	for _, w := range weights {
		c.Parts = append(c.Parts, &Part{w})
	}
	c.State = "full"
	return c
}

func Join(a, b *Crate) *Crate {
	a.Next = b
	return a
}

func Weigh(c *Crate) int {
	sum := 0
	for c != nil {
		for _, p := range c.Parts {
			sum += p.Weight
		}
		c = c.Next
	}
	return sum
}

func Heaviest(cs []*Crate) *Crate {
	slices.SortFunc(cs, func(a, b *Crate) int { return Weigh(b) - Weigh(a) })
	return cs[0]
}

type Box[T any] struct{ In T }

func Tally(cs []*Crate) map[*Crate]Box[[]*Part] {
	m := map[*Crate]Box[[]*Part]{}
	for i, c := range cs {
		m[c] = Box[[]*Part]{[]*Part{{i}, {7}, {7}, {7}}}
	}
	return m
}
`
	head := src
	for _, r := range [][2]string{
		{"	c := &Crate{ID: id, State: \"open\"}\n	for _, w := range weights {\n		c.Parts = append(c.Parts, &Part{w})\n	}\n	c.State = \"full\"\n	return c\n",
			"	spare := &Part{0}\n	parts := []*Part{spare}[:0]\n	for i := range weights {\n		parts = append(parts, &Part{Weight: weights[i]})\n	}\n	full := &Crate{ID: id}\n	full.State, full.Parts = \"full\", parts\n	return full\n"},
		{"	a.Next = b\n	return a\n", "	first, next := a, b\n	first.Next = next\n	return first\n"},
		{"			sum += p.Weight\n", "			w := p.Weight\n			sum = sum + w\n"},
		{"	return cs[0]\n", "	best := cs[0]\n	return best\n"},
		{"	for i, c := range cs {\n", "	spare := &Crate{}\n	m[spare] = Box[[]*Part]{}\n	delete(m, spare)\n	for i := len(cs) - 1; i >= 0; i-- {\n		c := cs[i]\n"},
	} {
		if !strings.Contains(head, r[0]) {
			t.Fatal(r[0])
		}
		head = strings.Replace(head, r[0], r[1], 1)
	}
	dir := branch(t, map[string]string{"go.mod": "module yard\n\ngo 1.25\n", ".gitignore": "changes.json\n", "yard.go": src, "yard_test.go": `package yard

import "testing"

func TestYard(t *testing.T) {
	a, b := Fill("a", []int{1, 2}), Fill("b", []int{4})
	if Weigh(Join(a, b)) != 7 || Heaviest([]*Crate{b, a}) != a {
		t.Fail()
	}
	if len(Tally([]*Crate{Fill("c", []int{9}), Fill("c", []int{9}), Fill("d", []int{9})})) != 3 {
		t.Fail()
	}
}
`}, map[string]string{"yard.go": head})
	c, said := walked(t, dir)
	for _, name := range []string{"yard.Fill", "yard.Join", "yard.Weigh", "yard.Heaviest", "yard.Tally"} {
		if f := c.fn(name); f.State != sameSeen || len(f.Diffs) > 0 {
			t.Errorf("%s is %s: %v", name, f.State, f.Diffs)
		}
	}
	if len(c.Further) > 0 || len(c.Tests) != 1 || len(c.Tests[0].Diffs) > 0 || strings.Contains(said, "varies") {
		t.Errorf("%+v\n%s", c.Tests, said)
	}
	for side, tr := range []*Trace{c.before[0], c.after[0]} {
		if tr.Objects == nil || len(tr.Objects.List) == 0 || tr.Flow == nil {
			t.Errorf("side %d has lost the objects, or where values come from", side)
		}
	}
	if a, b := jsonText(c.before[0].Objects.List), jsonText(c.after[0].Objects.List); a == b {
		t.Error("both sides have the same objects, so this tests nothing")
	}
}

// Objects that nobody can tell apart, and equal neighbours that are written once, are values like others for all that isn't a history:
// what a function did, words about it, and what a branch changes.
func TestUntoldObjects(t *testing.T) {
	if apart(t) {
		return
	}
	src := `class Part:
    def __init__(self):
        self.n = 1


class Box:
    def __init__(self, k):
        self.k = k
        self.parts = [Part() for _ in range(4)]

    def __del__(self):
        pass


def fill(k):
    return Box(k)


def count(box):
    return sum(p.n for p in box.parts) + box.k
`
	dir := branch(t, map[string]string{"pyproject.toml": "[project]\nname = \"yard\"\n", "yard.py": src, "test_yard.py": `import unittest

import yard


class YardTest(unittest.TestCase):
    def test_count(self):
        self.assertEqual(yard.count(yard.fill(3)), 7)
        self.assertEqual(yard.count(yard.fill(3)), 7)
`}, map[string]string{"yard.py": strings.Replace(src, "    return Box(k)\n", "    spare = [k]\n    spare.append(5)\n    box = Box(k)\n    return box\n", 1)})
	c, said := walked(t, dir, "-times", "2")
	for _, name := range []string{"yard.fill", "yard.count"} {
		if f := c.fn(name); name == "yard.fill" && (f.State != sameSeen || len(f.Diffs) > 0) || name == "yard.count" && f.State != "not listed" {
			t.Errorf("%s is %s: %v\n%s", name, f.State, f.Diffs, said)
		}
	}
	tr := c.after[0]
	if s := jsonText(tr.Nodes); strings.Contains(s, "#") || !strings.Contains(s, "×4") {
		t.Error("a value has the number of an object, or the neighbours aren't there:", s)
	}
	at := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.Fns[n.Fn].Name == "count" })
	for _, path := range []string{"box.k", "box.parts[3].n"} {
		if v, ok := within(tr.Fns[tr.Nodes[at].Fn].Params, tr.Nodes[at].In, path); !ok || v == "" {
			t.Errorf("evidence can't name %s in %v", path, tr.Nodes[at].In)
		}
	}
	ix := lone(tr)
	b := ix.behaviour(must1(ix.find("yard.count"))[0], true, func(int) (*Trace, error) { return tr, nil }, func(int) string { return "" })
	if s := printed(t, func() { b.print(telling{ways: 9, others: 9}) }); strings.Contains(s, "#?") || strings.Contains(s, "#0{") || !strings.Contains(s, "-> 7") {
		t.Error(s)
	}
}
