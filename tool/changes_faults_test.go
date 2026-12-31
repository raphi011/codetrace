package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func commitAll(t *testing.T, dir, msg string, more ...string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, append(more, "commit", "-q", "--allow-empty", "-m", msg)...)
}

// The base is somebody's code, too: if it isn't in what is checked out, it never runs without asking.
func TestChangesForeignBase(t *testing.T) {
	dir := branch(t, map[string]string{"a.go": "package a\n", "run.sh": "echo\n"}, nil)
	git(t, dir, "config", "user.email", "t@example.com")
	git(t, dir, "checkout", "-q", "--orphan", "gift")
	commitAll(t, dir, "theirs", "-c", "user.email=stranger@example.com")
	git(t, dir, "checkout", "-q", "work")
	put1(dir, "b.go", "package a\n")
	commitAll(t, dir, "mine")
	stdin := os.Stdin
	os.Stdin, _ = os.Open(os.DevNull)
	defer func() { os.Stdin = stdin }()
	ask := func(e [2]*oneEnd, yes bool) (said string, err error) {
		said = printed(t, func() { err = asksForeign(dir, e, golang{}, yes) })
		return
	}
	if _, err := ask(endsOf(dir, "main", ""), false); err != nil {
		t.Errorf("all of it is checked out: %v", err)
	}
	_, _, warn, err := bothEnds(dir, "gift", "", nil)
	if err != nil || !strings.Contains(fmt.Sprint(warn), "no commit in common") {
		t.Errorf("%v %v", warn, err)
	}
	said, err := ask(endsOf(dir, "gift", ""), false)
	if err == nil {
		t.Error("the base would run without asking")
	}
	has(t, said, "stranger@example.com", "It isn't in what is checked out")

	// A yes is for these files, modes and links, and this adapter.
	if _, err := ask(endsOf(dir, "gift", ""), true); err != nil {
		t.Error(err)
	}
	if _, err := ask(endsOf(dir, "gift", ""), false); err != nil {
		t.Errorf("it was allowed before: %v", err)
	}
	e := endsOf(dir, "gift", "")
	must(os.Chmod(filepath.Join(e[0].s.base, "run.sh"), 0o700))
	if _, err := ask(e, false); err == nil {
		t.Error("a file that can be run now wasn't allowed")
	}
	e = endsOf(dir, "gift", "")
	e[1].s.links = map[string]string{"x": "run.sh"}
	if _, err := ask(e, false); err == nil {
		t.Error("another link wasn't allowed")
	}
	printed(t, func() { err = asksForeign(dir, endsOf(dir, "gift", ""), external{"go", "/made/up"}, false) })
	if err == nil {
		t.Error("another adapter wasn't allowed")
	}
}

// Where there is no single base it says so, and never takes another one.
func TestChangesBase(t *testing.T) {
	dir := branch(t, map[string]string{"a.go": "package a\n"}, nil)
	name := func(dir, base string) string {
		b, _, warn, err := bothEnds(dir, base, "", nil)
		if err != nil {
			return err.Error()
		}
		return b.Name + " " + b.Subject + " " + strings.Join(warn, " ")
	}
	for _, x := range []string{"one", "two", "three"} {
		put1(dir, x, x)
		commitAll(t, dir, x)
	}
	git(t, dir, "checkout", "-q", "main")
	put1(dir, "main", "main")
	commitAll(t, dir, "main goes on")

	cut := filepath.Join(t.TempDir(), "cut")
	git(t, dir, "clone", "-q", "--depth", "2", "--no-single-branch", "-b", "work", "file://"+dir, cut)
	git(t, dir, "checkout", "-q", "work")
	for _, base := range []string{"", "origin/main"} {
		if s := name(cut, base); !strings.Contains(s, "shallow") || !strings.Contains(s, "--unshallow") {
			t.Errorf("shallow, base %q: %s", base, s)
		}
	}
	if s := name(cut, "HEAD~1"); !strings.HasPrefix(s, "HEAD~1 two This clone is shallow") {
		t.Error(s)
	}

	// A fork: its own main is behind, and the branch was made from that of the others.
	fork := filepath.Join(t.TempDir(), "fork")
	git(t, dir, "clone", "-q", "-b", "main", dir, fork)
	git(t, fork, "update-ref", "refs/remotes/theirs/main", "HEAD")
	git(t, fork, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	git(t, fork, "checkout", "-q", "-b", "mine")
	git(t, fork, "branch", "-q", "-f", "main", "HEAD~1")
	git(t, fork, "config", "remote.theirs.url", dir)
	git(t, fork, "config", "remote.theirs.fetch", "+refs/heads/*:refs/remotes/theirs/*")
	git(t, fork, "config", "branch.mine.remote", "theirs")
	git(t, fork, "config", "branch.mine.merge", "refs/heads/main")
	put1(fork, "b", "b")
	commitAll(t, fork, "my own")
	if s := name(fork, ""); s != "where HEAD left theirs/main main goes on " {
		t.Error(s)
	}

	// Both were merged into each other.
	was := strings.TrimSpace(must1(gitOut(dir, "rev-parse", "main")))
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "-m", "work into main", "work")
	git(t, dir, "checkout", "-q", "work")
	git(t, dir, "merge", "-q", "-m", "main into work", was)
	for _, base := range []string{"", "main"} {
		if s := name(dir, base); !strings.Contains(s, "several places") || !strings.Contains(s, was[:10]) {
			t.Errorf("merged into each other, base %q: %s", base, s)
		}
	}
}

// What a sparse checkout leaves out isn't gone.
func TestChangesSparse(t *testing.T) {
	dir := branch(t, map[string]string{"go.mod": "module m\n", "api/a.go": "package api\n", "web/w.go": "package web\n"}, nil)
	git(t, dir, "sparse-checkout", "set", "api")
	if exists(dir, "web/w.go") {
		t.Skip("this git keeps it")
	}
	s := must1(treeSnapshot(dir, ""))
	b, _ := os.ReadFile(filepath.Join(s.base, "web/w.go"))
	if string(b) != "package web\n" || !strings.Contains(fmt.Sprint(s.notes), "sparse") {
		t.Errorf("%q %v", b, s.notes)
	}
	if exists(dir, "web/w.go") {
		t.Error("the working tree was changed")
	}
	git(t, dir, "sparse-checkout", "disable")
	must(os.Remove(filepath.Join(dir, "web/w.go")))
	if s := must1(treeSnapshot(dir, "")); s.files["web/w.go"] != "" {
		t.Error("one that was deleted is there again")
	}
}

// A checkout writes some files in another way than git stores them. That is no change.
func TestChangesForm(t *testing.T) {
	big := strings.Repeat("large", 9)
	pointer := func(s string) string {
		return fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n", sha256.Sum256([]byte(s)), len(s))
	}
	dir := branch(t, map[string]string{
		".gitattributes": "*.csv text eol=crlf\n*.id ident\n*.u16 working-tree-encoding=UTF-16LE\n*.odd filter=odd\n",
		"same.csv":       "a\nb\n", "new.csv": "a\nb\n", "same.id": "$Id$\n", "new.id": "$Id$\nx\n", "same.u16": "a\n", "new.u16": "a\n", "big.bin": pointer(big), "lost.bin": pointer("another"), "x.odd": "x\n", "plain": "p\n",
	}, nil)
	ran := filepath.Join(t.TempDir(), "ran")
	git(t, dir, "config", "filter.odd.clean", "touch "+ran)
	for _, f := range []string{"same.csv", "new.csv", "same.id", "new.id", "same.u16", "new.u16"} {
		must(os.Remove(filepath.Join(dir, f)))
		git(t, dir, "checkout", "--", f)
	}
	put1(dir, "big.bin", big) // as LFS puts it there
	put1(dir, "lost.bin", "something else")
	put1(dir, "new.csv", "a\r\nc\r\n")
	put1(dir, "new.id", strings.Replace(string(must1(os.ReadFile(filepath.Join(dir, "new.id")))), "x", "y", 1))
	put1(dir, "new.u16", "b\x00\n\x00")
	put1(dir, "x.odd", "y\n")
	put1(dir, "plain", "p\r\n") // nobody asked for that, so it is a change
	os.Remove(ran)
	a, _, err := commitSnapshot(dir, must1(commitOf(dir, "HEAD")), "")
	must(err)
	b := must1(treeSnapshot(dir, ""))
	warn, err := sameForm(a, b)
	must(err)
	var differ []string
	for _, f := range slices.Sorted(maps.Keys(a.files)) {
		if a.files[f] != b.files[f] {
			differ = append(differ, f)
		}
	}
	if fmt.Sprint(differ) != "[lost.bin new.csv new.id new.u16 plain x.odd]" {
		t.Errorf("changed: %v", differ)
	}
	is := func(s *snapshot, f, want string) {
		if b, _ := os.ReadFile(filepath.Join(s.base, f)); string(b) != want {
			t.Errorf("%s: %q", f, b)
		}
	}
	is(a, "new.csv", "a\r\nb\r\n")
	is(b, "new.id", "$Id$\ny\n")
	is(a, "plain", "p\n")
	is(a, "big.bin", big)
	has(t, strings.Join(warn, "\n"), "lost.bin", "new.u16")
	if _, err := os.Stat(ran); err == nil {
		t.Error("a filter ran")
	}
}

// What was only counted, what never ended, and lines that ran late.
func TestCompareLimits(t *testing.T) {
	same := func(t *Trace, i int) string { return "p" + t.Fns[i].Name }
	compared := func(a, b *Trace) *seenFn {
		c := &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}}
		c.add(0, []*Trace{a}, []*Trace{b}, same, same, func(string) map[int]int { return nil })
		return c.fns["pF"]
	}
	run := func() *Trace { return madeRun("0 M", "1 F -> 1") }
	a, b := run(), run()
	a.Nodes[0].Rest, b.Nodes[0].Rest = []Rest{{Fn: 1, N: 7}}, []Rest{{Fn: 1, N: 9}}
	f := compared(a, b)
	if f.rest != [2]int{7, 9} {
		t.Errorf("counted: %v", f.rest)
	}
	w := &workshop{Changes: &Changes{Tests: []ChangedTest{{ID: "TestF"}}}}
	x := ChangedFn{Lines: []ChangedLine{{Ran: "recorded"}}}
	w.state(&x, f)
	if x.State != unknown || !strings.Contains(x.Says, "only counted") || !strings.Contains(strings.Join(x.More, " "), "7 more before and 9 more after") {
		t.Errorf("%s: %s %v", x.State, x.Says, x.More)
	}

	hang := func(post string) *Trace {
		tr := madeRun("0 F n=3 -> 1")
		tr.Nodes[0].Post = []string{post}
		return tr
	}
	if f := compared(hang("3"), hang("4")); len(f.diffs) != 1 || f.diffs[0].Kind != "after" {
		t.Errorf("after the call: %v", f.diffs)
	}
	b = hang("")
	b.Nodes[0].Post, b.Nodes[0].Open = nil, true
	for _, d := range compared(hang("3"), b).diffs {
		if d.Kind == "after" {
			t.Errorf("it never ended, so there is no after: %v", d)
		}
	}

	// F has two lines, and the second only runs in the last of many calls.
	late := func() *Trace {
		tr := madeRun(append([]string{"0 M"}, slices.Repeat([]string{"1 F -> 1"}, pathsCompared+5)...)...)
		k := tr.Nodes[1].Fn
		tr.Fns[k].Line, tr.Fns[k].Body, tr.Fns[k].End = 10, 10, 11
		tr.Segs[k] = Seg{Fn: k, A: [2]int{10, 1}, B: [2]int{10, 4}}
		tr.Segs = append(tr.Segs, Seg{Fn: k, A: [2]int{11, 1}, B: [2]int{11, 4}})
		for i := range tr.Nodes {
			tr.Nodes[i].Segs = [][2]int{{tr.Nodes[i].Fn, i}}
		}
		last := &tr.Nodes[len(tr.Nodes)-1]
		last.Segs = append(last.Segs, [2]int{len(tr.Segs) - 1, last.From})
		return tr
	}
	if f := compared(late(), late()); !f.ran[1][11] || f.pathless != 5 {
		t.Errorf("line 11 ran in the last call: %v, %d without a path", f.ran[1], f.pathless)
	}
}

// A type with another name is only that if all else of it is the same.
func TestRenamedTypes(t *testing.T) {
	side := func(src string) *codeSide {
		var fns []IndexFn
		for i, l := range strings.Split(src, "\n") {
			if r, ok := strings.CutPrefix(l, "func ("); ok {
				on, rest, _ := strings.Cut(r, ") ")
				name, _, _ := strings.Cut(rest, "(")
				fns = append(fns, IndexFn{Name: strings.Fields(on)[1] + "." + name, Pkg: "m/p", File: "p/x.go", Line: i + 1, End: i + 1})
			}
		}
		return newCode(map[string]string{"p/x.go": "package p\n" + src}, func() []IndexFn {
			for i := range fns {
				fns[i].Line++
				fns[i].End++
			}
			return fns
		}(), must1(golang{}.language()).Lang)
	}
	circle := "type Circle struct {\n\tR int\n}\nfunc (c Circle) Area() int { return c.R }\n"
	for _, x := range []struct{ name, a, b, want string }{
		{"only the name", circle, strings.ReplaceAll(circle, "Circle", "Disc"), "map[p.Circle:p.Disc]"},
		{"another field", circle, strings.ReplaceAll(strings.ReplaceAll(circle, "Circle", "Disc"), "\tR int", "\tR, X int"), "map[]"},
		{"another method", circle, strings.ReplaceAll(strings.ReplaceAll(circle, "Circle", "Disc"), "return c.R", "return 3 * c.R"), "map[]"},
		{"both were there", circle + strings.ReplaceAll(circle, "Circle", "Disc"), strings.ReplaceAll(circle, "Circle", "Disc"), "map[]"},
		{"two that it can be", circle, strings.ReplaceAll(circle, "Circle", "Disc") + strings.ReplaceAll(circle, "Circle", "Ring"), "map[]"},
	} {
		if s := fmt.Sprint(renamedTypes(side(x.a), side(x.b))); s != x.want {
			t.Errorf("%s: %s", x.name, s)
		}
	}
}

// What is kept in the cache holds nothing that was to be redacted, and doesn't stay for good.
func TestChangesKept(t *testing.T) {
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	file := filepath.Join(t.TempDir(), "head.json")
	ix := &Index{Tests: []IndexTest{{ID: "TestF", Why: "said plum"}}, Groups: map[string]*TestGroup{"g": {Why: "said plum"}}}
	w := &workshop{Changes: &Changes{}}
	mineToo := filepath.Join(t.TempDir(), "mine")
	must(os.WriteFile(mineToo, []byte("mine"), 0o600))
	must(errors.Join(os.Symlink(mineToo, file), os.Symlink(mineToo, file+".tmp")))
	defer func() {
		if s := string(must1(os.ReadFile(mineToo))); s != "mine" {
			t.Errorf("a link was followed: %.60s", s)
		}
	}()
	for _, x := range []struct {
		redact string
		there  bool
	}{{"", true}, {"name", false}} {
		w.Options.Redact = x.redact
		must(w.keep(ix, file))
		if s := string(must1(os.ReadFile(file))); strings.Contains(s, "plum") != x.there {
			t.Errorf("-redact %q: %s", x.redact, s)
		}
	}
	if ix.Tests[0].Why == "" || ix.Groups["g"].Why == "" {
		t.Error("the walkthrough itself lost it")
	}

	// The cache is where the user says, and other things can be there. Only what has our name and our mark goes.
	dir := madeProject(t, map[string]string{"go.mod": "module m\n"})
	w.Root = dir
	mine := must1(changesHome(dir))
	all := filepath.Dir(mine)
	if filepath.Base(all) != "codetrace-changes" {
		t.Errorf("%s can be a folder of anybody", all)
	}
	is := func(when string, want ...string) {
		t.Helper()
		var l []string
		for _, e := range must1(os.ReadDir(all)) {
			l = append(l, e.Name())
		}
		if slices.Sort(want); !slices.Equal(l, want) {
			t.Errorf("%s: %v, not %v", when, l, want)
		}
	}
	at := time.Now().Add(-(keptDays + 1) * 24 * time.Hour)
	const no = "-0123456789ab"
	outside := t.TempDir()
	for name, mark := range map[string]string{"old" + no: changesMarks, "young" + no: changesMarks, "notes" + no: "", "other" + no: strings.Repeat("x", len(changesMarks)), "v1": changesMarks} {
		put1(filepath.Join(all, name), "n.md", "mine")
		if mark != "" {
			put1(filepath.Join(all, name), changesMarker, mark)
		}
		if name != "young"+no {
			must(os.Chtimes(filepath.Join(all, name), at, at))
		}
	}
	put1(filepath.Join(filepath.Dir(all), "changes", "v1"), "n.md", "a changelog")
	put1(outside, "n.md", "mine")
	put1(outside, changesMarker, changesMarks)
	must(os.Chtimes(outside, at, at))
	must(os.Symlink(outside, filepath.Join(all, "link"+no)))
	put1(filepath.Join(all, "marks"+no), "n.md", "mine")
	must(os.Symlink(filepath.Join(outside, changesMarker), filepath.Join(all, "marks"+no, changesMarker)))
	must(os.Chtimes(filepath.Join(all, "marks"+no), at, at))
	theirs := []string{"notes" + no, "other" + no, "v1", "link" + no, "marks" + no}

	unlock := must1(w.open())
	is("after a run", append(theirs, filepath.Base(mine), "young"+no)...)
	if err := cleanChanges(mine, false); err == nil || !strings.Contains(err.Error(), "another codetrace uses it") {
		t.Errorf("it is in use: %v", err)
	}
	printed(t, func() {
		if err := cleanChanges(all, true); err == nil || !strings.Contains(err.Error(), filepath.Base(mine)) {
			t.Errorf("one is in use: %v", err)
		}
	})
	is("clean -all beside a run", append(theirs, filepath.Base(mine))...)
	if err := w.still(); err != nil {
		t.Error(err)
	}
	unlock()
	printed(t, func() { changesCommand([]string{"clean", "-dir", dir}) })
	is("clean", theirs...)
	if err := w.still(); err == nil {
		t.Error("nobody notices that it's gone")
	}
	has(t, printed(t, func() { changesCommand([]string{"clean", "-all"}) }), "v1 stays")
	is("clean -all", theirs...)
	for _, f := range []string{filepath.Join(outside, "n.md"), filepath.Join(filepath.Dir(all), "changes", "v1", "n.md")} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}

	put1(mine, "n.md", "mine")
	if _, err := w.open(); err == nil || !strings.Contains(err.Error(), "isn't a folder of codetrace changes") {
		t.Errorf("a folder of somebody else: %v", err)
	}
	if err := cleanChanges(mine, false); err == nil {
		t.Error("clean takes it for ours")
	}
	must(os.RemoveAll(mine))
	must(os.Symlink(outside, mine))
	if _, err := w.open(); err == nil {
		t.Error("it follows a link")
	}
}

// One branch with much of what could be told wrongly.
func TestChangesFaults(t *testing.T) {
	if apart(t) {
		return
	}
	count := filepath.Join(t.TempDir(), "count")
	base := map[string]string{
		"go.mod": "module kiosk\n\ngo 1.25\n",
		"kiosk.go": `package kiosk

import (
	_ "embed"
	"os"
)

type Shape interface{ Area() int }
type Circle struct{ R int }
type Square struct{ R int }

func (c Circle) Area() int { return c.R }
func (c Square) Area() int { return c.R }

func Pick(n int) Shape {
	return Circle{n}
}

func Two(n int) int {
	if n > 10 {
		return n + 1
	}
	return n + 1
}

func Boom(p *int) int {
	n := *p
	return n + 1
}

func Many(i int) int {
	return i * 2
}

//go:embed greeting.txt
var greeting string

func Greet() string { return greeting }

func Size() int {
	b, _ := os.ReadFile("sizes.txt")
	return len(b)
}

const side = 1

// Coin comes out by side at first, as chance can, and then the same.
func Coin() int {
	f, _ := os.OpenFile("` + count + `", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	f.WriteString("x")
	i, _ := f.Stat()
	f.Close()
	if i.Size() <= 14 {
		return side
	}
	return 0
}
`,
		"greeting.txt": "hello\n", "sizes.txt": "12\n", "run.sh": "#!/bin/sh\n", "one": "1", "two": "2",
		"a_test.go": `package kiosk

import "testing"

func TestLow(t *testing.T)  { Two(1) }
func TestHigh(t *testing.T) { Two(50); Pick(3) }
func TestBoom(t *testing.T) {
	defer func() { recover() }()
	Boom(nil)
}
func TestMany(t *testing.T) {
	for i := range 1500 {
		Many(i)
	}
}
func TestData(t *testing.T) { Size(); Greet() }
func TestCoin(t *testing.T) { Coin() }
`,
	}
	dir := madeProject(t, base)
	must(os.Symlink("one", filepath.Join(dir, "cur")))
	git(t, dir, "init", "-q", "-b", "main")
	commitAll(t, dir, "first")
	git(t, dir, "checkout", "-q", "-b", "work")
	src := base["kiosk.go"]
	for _, x := range [][2]string{
		{"return Circle{n}", "return Square{n}"}, {"\t\treturn n + 1\n\t}\n\treturn n + 1\n", "\t\treturn n + 2\n\t}\n\treturn 1 + n\n"}, {"n := *p\n\treturn n + 1", "n := *p\n\treturn n + 3"}, {"return i * 2", "return i + i"}, {"const side = 1", "const side = 2"},
	} {
		if !strings.Contains(src, x[0]) {
			t.Fatal(x[0])
		}
		src = strings.Replace(src, x[0], x[1], 1)
	}
	put1(dir, "kiosk.go", src+"\nfunc Fresh(n int) int {\n\treturn Two(n)\n}\n")
	put1(dir, "greeting.txt", "good day\n")
	put1(dir, "sizes.txt", "12345\n")
	must(os.Remove(filepath.Join(dir, "a_test.go"))) // it has another name now, and one test more
	put1(dir, "b_test.go", base["a_test.go"]+"func TestFresh(t *testing.T) { Fresh(70) }\n")
	must(os.Chmod(filepath.Join(dir, "run.sh"), 0o755))
	must(os.Remove(filepath.Join(dir, "cur")))
	must(os.Symlink("two", filepath.Join(dir, "cur")))

	c, said := walked(t, dir, "-n", "8")
	for name, x := range map[string][3]string{ // its state, a difference and what it says
		"kiosk.Pick": {unlike, "the type of result: kiosk.Circle -> kiosk.Square", ""},
		"kiosk.Two":  {unlike, "result: 51 -> 52", "It differs in . TestHigh, but not in . TestLow"},
		"kiosk.Many": {unknown, "", "only counted"},
	} {
		f := c.fn(name)
		if f.State != x[0] || x[1] != "" && !f.has(x[1]) || !strings.Contains(f.Says, x[2]) {
			t.Errorf("%s is %s: %s %v", name, f.State, f.Says, f.Diffs)
		}
	}
	for _, l := range c.fn("kiosk.Boom").Lines {
		if l.Op != "" && (l.Ran != notRun || !strings.Contains(l.Why, "left that before")) {
			t.Errorf("a panic was before it: %+v", l)
		}
	}
	for name, want := range map[string]string{"kiosk.Size": "3 -> 6", "kiosk.Greet": `"hello\n" -> "good day\n"`} {
		if f := c.fn(name); !f.has(want) {
			t.Errorf("%s: %v", name, f.Diffs)
		}
	}
	if f := c.fn("kiosk.Coin"); slices.ContainsFunc(f.Diffs, func(d Diff) bool { return d.State == unlike }) || c.Tests[slices.IndexFunc(c.Tests, func(t ChangedTest) bool { return t.ID == ". TestCoin" })].Runs != sureTimes {
		t.Errorf("chance is told as a change: %v", f.Diffs)
	}
	has(t, said, "it reads a changed file: sizes.txt", "cur: changed, no code of the module, it is a link to two now, and was one to one",
		"run.sh: changed, no code of the module, it can be run as a program now", "and without a_test.go")
	if i := slices.IndexFunc(c.Tests, func(t ChangedTest) bool { return t.ID == ". TestFresh" }); i < 0 || strings.Contains(c.Tests[i].Missing[0], "redeclared") {
		t.Errorf("the new test: %+v", c.Tests)
	}
	if len(c.Warn) > 0 {
		t.Errorf("warnings: %v", c.Warn)
	}
	if t.Failed() {
		t.Log(said)
	}
}

// A file with a syntax error has functions, but nobody knows which.
func TestChangesUnreadable(t *testing.T) {
	if apart(t) {
		return
	}
	dir := branch(t, map[string]string{"go.mod": "module kiosk\n\ngo 1.25\n", "a.go": "package kiosk\n\nfunc Fine(n int) int {\n\treturn n\n}\n", "a_test.go": "package kiosk\n\nimport \"testing\"\n\nfunc TestFine(t *testing.T) { Fine(1) }\n"},
		map[string]string{"a.go": "package kiosk\n\nfunc Fine(n int) int {\n\treturn n +\n}\n"})
	c, said := walked(t, dir)
	if f := c.fn("kiosk.Fine"); f.State != unknown || !strings.Contains(f.Says, "can't be read") {
		t.Errorf("%s: %s", f.State, f.Says)
	}
	has(t, said, "WARNING: In the head, a.go can't be read")
	if strings.Index(said, "WARNING") > strings.Index(said, "CHANGED FUNCTIONS") {
		t.Error("it says so too late")
	}
	if t.Failed() {
		t.Log(said)
	}
}

// A new test has nothing to compare, so it comes last, and for one that couldn't be recorded another one stands in.
func TestChangesPick(t *testing.T) {
	side := func(names ...string) *oneEnd {
		ix := &Index{survey: &survey{}}
		for _, n := range names {
			ix.Tests = append(ix.Tests, IndexTest{ID: n, Name: n, Result: "passed"})
		}
		return &oneEnd{ix: ix, code: &codeSide{text: map[string]string{}}, s: &snapshot{}}
	}
	set := func(l string) map[string]bool {
		m := map[string]bool{}
		for _, x := range strings.Fields(l) {
			m[x] = true
		}
		return m
	}
	w := &workshop{Changes: &Changes{Options: ChangeOptions{Tests: 1}}, sides: [2]*oneEnd{side("Old", "Same"), side("New", "Old", "Same")}}
	w.pick = &picking{all: [][2]int{{-1, 0}, {0, 1}, {1, 2}}, turned: map[int]bool{}, lost: map[int]bool{}, covers: [3][]map[string]bool{
		{set("a b c"), set("a b"), set("a")}, {set(""), set(""), set("")}, {set(""), set(""), set("")}}}
	picked := func() (l []string) {
		for w.more() {
		}
		for _, t := range w.Tests {
			l = append(l, t.ID)
		}
		return
	}
	if l := picked(); fmt.Sprint(l) != "[Old]" {
		t.Errorf("room for one: %v", l)
	}
	w.pick.lost[1] = true
	if l := picked(); fmt.Sprint(l) != "[Old Same]" {
		t.Errorf("it couldn't be recorded: %v", l)
	}
}

// Where not all tests are known, no line is called one that no test runs, and what was redacted isn't called the same without a word.
func TestChangesDoubt(t *testing.T) {
	if apart(t) {
		return
	}
	src := "package till\n\nfunc Boom(p *int) int {\n\tn := *p\n\treturn n + 1\n}\n\nfunc Idle(pin int) int {\n\treturn pin\n}\n\nfunc Lone() int {\n\treturn 1\n}\n"
	dir := branch(t, map[string]string{"go.mod": "module till\n\ngo 1.25\n", "a.go": src, "a_test.go": "package till\n\nimport \"testing\"\n\nfunc TestBoom(t *testing.T) {\n\tdefer func() { recover() }()\n\tIdle(77)\n\tBoom(nil)\n}\n",
		"b_test.go": "//go:build special\n\npackage till\n\nimport \"testing\"\n\nfunc TestAll(t *testing.T) { Lone() }\n"},
		map[string]string{"a.go": strings.NewReplacer("n + 1", "n + 2", "return pin", "return pin + 0", "return 1", "return 2").Replace(src)})
	c, said := walked(t, dir, "-redact", "pin", "-times", "1")
	for _, name := range []string{"till.Boom", "till.Lone"} {
		n := 0
		for _, l := range c.fn(name).Lines {
			if l.Op == "" {
				continue
			}
			if n++; l.Ran != unknown || !strings.Contains(l.Why, "not all") || !strings.Contains(l.Why, "b_test.go") {
				t.Errorf("%s: %+v", name, l)
			}
		}
		if n != 2 {
			t.Errorf("%s has %d changed lines", name, n)
		}
	}
	has(t, said, "WARNING: In 1 function some values are redacted, so they weren't compared", "NOBODY KNOWS WHETHER A TEST RUNS THEM")
	if strings.Contains(said, "CHANGED LINES THAT NO TEST RAN") {
		t.Error("nobody knows that")
	}
	if t.Failed() {
		t.Log(said)
	}
}

// One change of the way through a function is told once, with what has to follow from it, and the diff has all lines that it names.
func TestChangesGroups(t *testing.T) {
	if apart(t) {
		return
	}
	src := `package till

type Bill struct{ Sum, Fee int }

func Pay(n int) Bill {
	b := Bill{Sum: n}
	limit := 100
	if n > 1000 {
		limit = 200
	}
	b.Sum++
	b.Sum++
	b.Sum++
	b.Sum++
	b.Sum++
	if n > limit {
		b.Fee = fee(n)

		for range 2 {
			b.Fee++
		}
		if n > 500 {
			b.Fee += 100
		}
		b.Fee++
	}
	return b
}

func fee(n int) int {
	return n / 10
}

func Same(n int) (int, int) {
	return n, n
}
`
	head := strings.NewReplacer("limit := 100", "limit := 900", "return n, n", "return n + 1, n + 1").Replace(src)
	dir := branch(t, map[string]string{"go.mod": "module till\n\ngo 1.25\n", "a.go": src, "a_test.go": "package till\n\nimport \"testing\"\n\nfunc TestPay(t *testing.T) {\n\tPay(300)\n\tPay(600)\n\tSame(4)\n}\n"}, map[string]string{"a.go": head})
	was := errout
	errout = must1(os.Create(filepath.Join(t.TempDir(), "said")))
	c, said := walked(t, dir, "-times", "1")
	said += string(must1(os.ReadFile(errout.Name())))
	errout.Close()
	errout = was
	f := c.fn("till.Pay")
	n := 0
	for _, d := range f.Diffs {
		if d.Kind == "path" {
			if n++; d.What != "lines 17 to 20, 22 to 23 and 25, in some calls only a part of them" && d.What != "lines 17 to 25, in some calls only a part of them" || d.A != "ran" || d.More != 1 || d.Call != [2]int{2, 1} {
				t.Errorf("%+v", d)
			}
			if len(d.So) != 2 || d.So[0].What != "the loop at line 19" && d.So[1].What != "the loop at line 19" {
				t.Errorf("what follows: %+v", d.So)
			}
		}
		if d.Kind == "calls" || d.Kind == "rounds" {
			t.Errorf("told again: %v", d)
		}
	}
	if n != 1 {
		t.Errorf("%d differences are about lines: %v", n, f.Diffs)
	}
	for l := 16; l <= 26; l++ {
		if !slices.ContainsFunc(f.Lines, func(x ChangedLine) bool { return x.N == l && x.Op == "" }) {
			t.Errorf("the diff lacks line %d", l)
		}
	}
	if !c.fn("till.Same").has("result 1 and result 2: 4 -> 5") {
		t.Errorf("%v", c.fn("till.Same").Diffs)
	}
	has(t, said, "so till.fee: called 1 time -> not called", "recording test 1 of at most 1, 1 time on each side", "running that 6 times more on each side, to rule out chance")
	if t.Failed() {
		t.Log(said)
	}
}

// What follows has to follow: a call that is also made elsewhere, or by a function in it, doesn't.
func TestFollows(t *testing.T) {
	way := Diff{State: unlike, Kind: "path", A: "ran", B: "didn't run", lines: []int{5, 6}}
	same := map[int]int{4: 5, 5: 6, 7: 8}
	for _, x := range []struct {
		name  string
		d     Diff
		under bool
	}{
		{"from these lines", Diff{State: unlike, Kind: "calls", A: "called 2 times", B: notCalled, lines: []int{4, 5}}, true},
		{"from another line, too", Diff{State: unlike, Kind: "calls", A: "called 2 times", B: notCalled, lines: []int{4, 7}}, false},
		{"from a line that is gone", Diff{State: unlike, Kind: "calls", A: "called 1 time", B: notCalled, lines: []int{9}}, false},
		{"nobody knows from where", Diff{State: unlike, Kind: "calls", A: "called 1 time", B: notCalled, lines: []int{0}}, false},
		{"new, though the lines don't run now", Diff{State: unlike, Kind: "calls", A: notCalled, B: "called 1 time", lines: []int{5}}, false},
		{"less often", Diff{State: unlike, Kind: "calls", A: "called 2 times", B: "called 1 time"}, false},
		{"a result", Diff{State: unlike, Kind: "result", A: "1", B: "2"}, false},
	} {
		if l := follows([]Diff{way, x.d}, same); (len(l) == 1 && len(l[0].So) == 1) != x.under || !x.under && len(l) != 2 {
			t.Errorf("%s: %+v", x.name, l)
		}
	}
	code := []bool{true, true, false, true, true, true}
	for want, l := range map[string][]int{"line 2": {2}, "lines 2 to 4": {2, 4}, "lines 1 and 4 to 5": {1, 4, 5}, "lines 1, 4 and 6": {1, 4, 6}} {
		if s := linesSay(l, code); s != want {
			t.Errorf("%v: %s, not %s", l, s, want)
		}
	}
}

// What was prepared once and written elsewhere is what would be prepared again.
func TestPrepared(t *testing.T) {
	dir := madeProject(t, map[string]string{"go.mod": "module till\n\ngo 1.25\n", "a.go": "package till\n\nfunc Pay(n int) (sum int) {\n\tfor i := range n {\n\t\tif i > 2 && n > 3 {\n\t\t\tsum += i\n\t\t}\n\t}\n\treturn\n}\n", "a_test.go": "package till\n\nimport \"testing\"\n\nfunc TestPay(t *testing.T) { Pay(3) }\n"})
	r := Request{Dir: dir, Files: []string{"a.go"}, Run: "TestPay"}
	begin := func(a *readied) *goSession {
		r.Work, r.again = t.TempDir(), a
		return must1(golang{}.begin(r)).(*goSession)
	}
	files := func(s *goSession) map[string]string {
		out := map[string]string{}
		for _, e := range must1(os.ReadDir(filepath.Dir(s.overlay))) {
			b := must1(os.ReadFile(filepath.Join(filepath.Dir(s.overlay), e.Name())))
			out[e.Name()] = strings.ReplaceAll(string(b), filepath.Dir(s.overlay), "WORK")
		}
		return out
	}
	a := &readied{"one", map[string]any{}}
	first := begin(a)
	kept := begin(a)
	kept.Program.Fns[0].Name, kept.Program.Segs[0].A[0] = "Other", 99 // what one recording does to it is not for the next
	third, fresh := begin(a), begin(nil)
	for i, s := range []*goSession{first, third} {
		if !reflect.DeepEqual(s.Program, fresh.Program) || !reflect.DeepEqual(files(s), files(fresh)) || !slices.Equal(s.pkgs, fresh.pkgs) || s.path != fresh.path {
			t.Errorf("%d isn't like a new one", i)
		}
	}
	put1(dir, "a.go", "package till\n\nfunc Pay(n int) int { return n }\n")
	if s := begin(&readied{"two", a.made}); len(s.Program.Segs) == len(first.Program.Segs) {
		t.Error("other code got what was prepared for the first")
	}
}

// So is the whole recording: what each function did, the objects with their histories, and where values come from.
func TestPreparedRecording(t *testing.T) {
	if apart(t) {
		return
	}
	t.Setenv("GOMAXPROCS", "1") // origins starts goroutines, and on a busy machine they run in another order each time
	for _, x := range [][2]string{{"testdata/objects", "^Test(Life|Twins|Copies|Aliases|Maps|Links|Rounds|Stale|Alikes)$"}, {"testdata/origins", "^Test$"}} {
		a := &readied{"one", map[string]any{}}
		record := func(a *readied) string {
			tr := must1(take{dir: x[0], pkg: "./...", run: x[1], again: a}.trace())
			if tr.Objects == nil || len(tr.Objects.List) == 0 || tr.Flow == nil || len(tr.Nodes) == 0 {
				t.Fatalf("%s has no objects or nothing about where values come from", x[0])
			}
			tr.Date = ""
			for i := range tr.Nodes {
				tr.Nodes[i].G = 0 // which goroutine Go gives the test
			}
			return jsonText(tr)
		}
		plain := record(nil)
		if record(nil) != plain {
			t.Fatalf("%s: two plain recordings aren't the same, so this tests nothing", x[0])
		}
		for i := range 3 {
			if s := record(a); s != plain {
				at := 0
				for at < min(len(s), len(plain)) && s[at] == plain[at] {
					at++
				}
				t.Errorf("%s, recording %d: %s\nplain: %s", x[0], i, cut(s[max(0, at-100):], 300), cut(plain[max(0, at-100):], 300))
			}
		}
		if len(a.made) == 0 {
			t.Error("nothing was prepared")
		}
	}
}

func TestWeigh(t *testing.T) {
	for _, x := range []struct{ a, b, want string }{
		{"map{&a.K{n: 1}: 1, &a.K{n: 1}: 2}", "map{&a.K{n: 1}: 3, &a.K{n: 1}: 2}", "v[&a.K{n: 1}].several[0]: 1 -> 2; v[&a.K{n: 1}].several[1]: 2 -> 3"},
		{"map{&a.K{n: 1}: 1, &a.K{n: 1}: 2}", "map{&a.K{n: 1}: 2, &a.K{n: 1}: 1}", ""},
		{"map{&a.K{n: 1}: 2, &a.K{n: 1}: 2}", "map{&a.K{n: 1}: 2}", "v[&a.K{n: 1}]: {several: [2, 2]} -> 2"},
		{"[&a.K{n: 1} ×4]", "[&a.K{n: 1}, &a.K{n: 1}, &a.K{n: 1} ×2]", ""},
		{"[&a.K{n: 1} ×4]", "[&a.K{n: 1} ×3, &a.K{n: 2}]", "v[3].n: 1 -> 2"},
		{"a.C{Base.id: 1, id: 2}", "a.C{Base.id: 3, id: 2}", "v.Base.id: 1 -> 3"},
		{"Shop.Box<int[]>{n: 1, m: 2}", "Shop.Box<int[]>{n: 1, m: 3}", "v.m: 2 -> 3"},
		{"a.Box[int]{n: 1}", "a.Box[string]{n: 1}", "the type of v: a.Box[int] -> a.Box[string]"},
	} {
		l := []string{}
		weigh("v", []string{x.a}, []string{x.b}, func(_, path, a, b string) { l = append(l, path+": "+shownAs(a, b)+" -> "+shownAs(b, a)) })
		if s := strings.Join(l, "; "); s != x.want {
			t.Errorf("%s and %s: %s", x.a, x.b, s)
		}
	}
	if differ("map{{n: 1}: 1, {n: 1}: 2}", "map{{n: 1}: 3, {n: 1}: 2}", false, nil) == nil || differ("map{{n: 1}: 1, {n: 1}: 2}", "map{{n: 1}: 1, {n: 1}: 2, {n: 2}: 3}", false, nil) == nil {
		t.Error("a difference behind keys that look the same isn't seen")
	}
}
