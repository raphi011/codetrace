package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const deskGo = `package desk

import "errors"

type Sale struct {
	refuse bool
	Size   int
	Tags   map[string]int
	Next   *Sale
	most   int
}

func (s *Sale) refused(n int) (bool, error) {
	if n < 0 {
		return false, errors.New("no number")
	}
	return n > s.most, nil
}

func (s *Sale) spoil(n int) bool { s.Size = n; return true }

func (s *Sale) drop() bool { s.Next = nil; return true }

func (s *Sale) Take(n int) bool {
	var err error
	if s.refuse, err = s.refused(n); err != nil {
		return false
	}
	return s.done()
}

func (s *Sale) done() bool { return !s.refuse }

func If(s *Sale, l []int) (r int) {
	if x := l[0]; x > 100 {
		r = 1
	} else if s.Size = x + 1; s.spoil(50) && (s.Size < 0 || x < 0) {
		r = 2
	} else if s.Size++; s.spoil(60) {
		r = s.Size
	}
	if r := 3; r > 5 {
		return r
	}
	if s.Next.Size = 7; s.drop() {
		return r
	}
	return 0
}

func calls(n *int) int { *n++; return *n - 1 }

func Once(s *Sale, l []int) int {
	n := 0
	if l[calls(&n)], s.Tags["a"] = 5, 6; n != 1 {
		return -1
	}
	if *(&l[calls(&n)]) += 2; n != 2 {
		return -2
	}
	return l[0] + l[1] + s.Tags["a"]
}

func Switch(s *Sale, v any) (r int) {
pick:
	switch s.Size = 4; s.spoil(50) {
	case true:
		for {
			r = s.Size
			break pick
		}
	}
	switch s.Size -= 9; { // a remark
	case s.spoil(1):
		r++
	}
	switch s.Size = 8
	x := v.(type) {
	case int:
		r += x
	}
	return r
}

func Again(s *Sale) (r int) {
again:
	switch s.Size++; {
	case s.Size < 3:
		goto again
	default:
		r = s.Size
	}
	n := 0
both:
	for s.Size = 20; n < 9; s.Size++ {
		if n++; n == 2 {
			goto both
		} else if n == 5 {
			break both
		}
	}
	return r + s.Size
}

func Loops(s *Sale) (r int) {
outer:
	for s.Size = 1; s.spoil(s.Size * 2); s.Size++ {
		for range 3 {
			if s.Size > 5 {
				break outer
			}
			continue outer
		}
	}
	i := 0
	for ; i < 2; i++ {
	}
	for i = 5
	i < 7; i++ {
		r++
	}
	for i := 0; i < 2; i, s.Size = i+1, i*10 {
	}
	return r + i + s.Size
}

func Ends(s *Sale) int {
	for ; ; s = s.Next {
		if s.Next == nil {
			return s.Size
		}
	}
}

func Empty() (r int) {
	defer func() { recover(); r = 3 }()
	var p *Sale
	for n := 0; n < 2; p.Size = 1 { // before the first round there is no p.Size to read
		n++
	}
	return 0
}

func Kept(n int) (r int) {
	var fs []func() int
	for i := 0; i < n && len(fs) < 5; i++ {
		fs = append(fs, func() int { i += 10; return i })
	}
	for x := 1; x < 40 && func() bool { x *= 10; return true }(); x++ {
		r += x
	}
	for _, f := range fs {
		r += f()
	}
	return r
}
`

const deskTest = `package desk

import "testing"

func TestDesk(t *testing.T) {
	new := func() *Sale { return &Sale{Tags: map[string]int{}, Next: &Sale{Size: 9}, most: 3} }
	s := new()
	s.Take(5)
	s.Reset()
	for i, x := range [][2]int{
		{If(new(), []int{1}), 60}, {Once(new(), []int{0, 1}), 14}, {Switch(new(), 2), 53}, {Again(new()), 25}, {Loops(new()), 19}, {Ends(new()), 9},
		{Empty(), 3}, {Kept(2), 141},
	} {
		if x[0] != x[1] {
			t.Error(i, x)
		}
	}
}
`

const deskGen = `// Code generated for a test. DO NOT EDIT.

package desk

func (s *Sale) Reset() { s.refuse = false }
`

// What the head of a statement assigns is logged at once, before the condition can change it, and runs as often as before.
func TestGoHeads(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"desk.go": deskGo, "desk_gen.go": deskGen, "desk_test.go": deskTest})
	f := filepath.Join(t.TempDir(), "t.json")
	record([]string{"-dir", dir, "-run", "TestDesk", "-o", f})
	tr, _, _ := open("test", []string{"-t", f}, nil)
	if tr.Test != "passed" {
		t.Fatal(tr.Test, tr.Check)
	}
	pkg := ""
	for i := range tr.Nodes {
		if n := tr.name(i); strings.HasSuffix(n, ".If") {
			pkg = strings.TrimSuffix(n, "If")
		}
	}
	for fn, want := range map[string]string{
		"Sale.Take": "s.refuse=true err=nil",
		"If":        "x=1 s.Size=2 s.Size=51 r=60 r=3 s.Next.Size=7",
		"Once":      "n=0",
		"Switch":    "s.Size=4 r=50 s.Size=41 r=51 s.Size=8 r=53",
		"Again":     "s.Size=1 s.Size=2 s.Size=3 r=3 n=0 n=1 n=2 n=3 n=4 n=5",
		"Loops":     "s.Size=1 s.Size=3 i=0 i=1 i=2 i=5 r=1 i=6 r=2 i=7 i=0 s.Size=0 i=1 s.Size=10",
		"Ends":      "s={",
		"Empty":     "n=0 n=1",
		"Kept":      "i=0 i=1 x=1 r=10 x=11 r=120 x=111 r=130 r=141",
	} {
		var got []string
		for _, v := range tr.Nodes[call(t, tr, pkg+fn)].Vals {
			for k, n := range v.N {
				if n != "fs" && !strings.HasPrefix(v.V[k], "[") && v.V[k] != "func" {
					got = append(got, n+"="+tidy(v.V[k]))
				}
			}
		}
		if s := strings.Join(got, " "); s != want && !(strings.HasSuffix(want, "{") && strings.HasPrefix(s, want) && len(got) == 1) {
			t.Errorf("%s:\n got %s\nwant %s", fn, s, want)
		}
	}
	id := func(fn string) string { return strconv.Itoa(call(t, tr, pkg+fn)) }
	has(t, printed(t, func() { show([]string{id("Loops"), "-t", f}) }), "for s.Size = 1; s.spoil(s.Size * 2); s.Size++ {    // s.Size = 1\n",
		"round 1 of 2: \n", "i < 7; i++ {\n", "after the round: i = 7\n", "after the round: s.Size = 3\n", "round 2 of 2: i = 1\n", "after the round: s.Size = 10\n")
	// Only what is so is said of code that isn't recorded.
	line := func(text string) string {
		return strconv.Itoa(1 + strings.Count(deskGo[:strings.Index(deskGo, text)], "\n"))
	}
	at := line("if s.refuse, err =")
	ask := func(a ...string) string {
		return printed(t, func() { originCommand(append(a, "-t", f)) })
	}
	set := ask(id("Sale.Take"), "s.refuse", "-line", at)
	has(t, set, "s.refuse = true", "by s.refused(n)")
	if strings.Contains(set, "unknown") {
		t.Error(set)
	}
	has(t, ask(id("Sale.done"), "return"), "unknown: code that isn't recorded can change .refuse, such as that at desk_gen.go:5. desk.go:"+at+" was the last recorded line that did")
}

// An assignment in a head has the same history, and the same source, as one that stands by itself.
func TestGoHeadsAlike(t *testing.T) {
	if apart(t) {
		return
	}
	const code = `package alike

type Tray struct{ Full, Room int }

func fill(n int) (int, error) { return n + 1, nil }

func Fill(t *Tray, n int) (int, error) {
	var err error
	STATEMENTS
	return t.Full, nil
}
`
	const test = "package alike\n\nimport \"testing\"\n\nfunc TestFill(t *testing.T) { Fill(&Tray{Room: 9}, 4) }\n"
	stories, ways := map[string]string{}, map[string]string{}
	for name, s := range map[string]string{
		"apart":  "t.Full, err = fill(n)\nif err != nil {\nreturn 0, err\n}",
		"if":     "if t.Full, err = fill(n); err != nil {\nreturn 0, err\n}",
		"else":   "if n < 0 {\nreturn 0, nil\n} else if t.Full, err = fill(n); err != nil {\nreturn 0, err\n}",
		"switch": "switch t.Full, err = fill(n); {\ncase err != nil:\nreturn 0, err\n}",
		"for":    "for t.Full, err = fill(n); err != nil; {\nreturn 0, err\n}",
		"step":   "for i := 0; i < 1; t.Full, err = fill(n) {\ni++\n}\n_ = err",
	} {
		dir := smallModule(t, map[string]string{"alike.go": strings.Replace(code, "STATEMENTS", s, 1), "alike_test.go": test})
		f := filepath.Join(t.TempDir(), "t.json")
		record([]string{"-dir", dir, "-run", "TestFill", "-o", f})
		tr, _, _ := open("test", []string{"-t", f}, nil)
		os := tr.objectsOf("Tray")
		if len(os) != 1 {
			t.Fatal(name, len(os))
		}
		for _, x := range os[0].story() {
			x, _, _ = strings.Cut(x, " @")
			stories[name] += x + "\n"
		}
		i := 0
		for !strings.HasSuffix(tr.name(i), ".Fill") {
			i++
		}
		o := tr.origins()
		var walk func(k int)
		walk = func(k int) {
			x := o.steps[k]
			ways[name] += x.Kind + " " + x.Name + " " + x.Value + "\n"
			for _, k := range x.From {
				walk(k)
			}
		}
		walk(o.ask(valueSpot{'o', i, 0, 0, ""}))
	}
	if !strings.Contains(stories["apart"], "set Full 0 -> 5") || !strings.Contains(ways["apart"], "var t.Full 5") {
		t.Fatal(stories["apart"], ways["apart"])
	}
	for name := range stories {
		if stories[name] != stories["apart"] || ways[name] != ways["apart"] {
			t.Errorf("%s:\n%s%s\napart:\n%s%s", name, stories[name], ways[name], stories["apart"], ways["apart"])
		}
	}
}
