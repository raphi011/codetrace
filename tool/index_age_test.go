package main

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// After the same change, the map, a path, the page of a function and the command line say the same of each recording and each call.
func TestAges(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, ferryFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	put1(dir, "docs/path.json", ferryPath)
	put1(dir, "docs/s/books.json", `{"story":[{"title":"The price","text":"It is asked for.","show":[{"call":0,"from":17,"to":18}]}]}`)
	put1(dir, "docs/s/cancels.json", `{"story":[{"title":"Half","text":"Half comes back.","show":[{"call":6,"from":7,"to":7}]}]}`)
	indexCommand([]string{"-dir", dir})
	pathRecord([]string{filepath.Join(dir, "docs", "path.json")})

	for _, x := range []struct {
		what, file, was, is string
		old                 string   // which of the two recordings
		says                string   // in the words that all use
		fns                 []string // whose calls are old, each with its recordings
	}{
		{what: "nothing"},
		{"a function that one test ran, in a file of both", "fare/a.go", "return n / 2", "return n / 3", "TestCancels", "fare.half has changed", []string{"fare.Refund", "fare.half", "office.Office.Cancel"}},
		{"one that both ran", "deck/a.go", "d.Free -= n", "d.Free -= n + 0", "TestBooks TestCancels", "deck.Deck.Hold has changed", []string{"deck.Deck.Hold", "deck.Deck.Hold", "office.Office.Book", "office.Office.Book"}},
		{"a test", "office/a_test.go", "n != 1800", "n < 1800", "TestBooks", "the test itself has changed", nil},
		{"a type", "deck/a.go", "struct{ Free int }", "struct {\n	Free int\n	Name string\n}", "TestBooks TestCancels", "a type, a variable", []string{"*"}},
		{"one that is gone", "fare/a.go", "half(", "third(", "TestBooks TestCancels", "fare.half is gone", []string{"*"}},
	} {
		if x.file != "" {
			if !strings.Contains(ferryFiles[x.file], x.was) {
				t.Fatalf("%s: %q isn't in %s", x.what, x.was, x.file)
			}
			put1(dir, x.file, strings.ReplaceAll(ferryFiles[x.file], x.was, x.is))
		}
		ix := must1(openIndex(dir))
		a := ix.atlas("")
		a.addPaths(pathsOf(dir), nil)
		r := must1(must1(loadPath(filepath.Join(dir, "docs", "path.json"))).report())
		status := printed(t, func() { indexStatus([]string{"-dir", dir}) })
		var old []string
		for i, rec := range ix.Recordings {
			is, says := rec.Age.Old, fmt.Sprint(rec.Age.Says)
			if is {
				old = append(old, strings.TrimPrefix(rec.Test, "./office "))
				has(t, status, rec.Age.Says[0])
			}
			if m := a.Recs[i].Age; m.Old != is || fmt.Sprint(m.Says) != says {
				t.Errorf("%s: the map says %+v", x.what, m)
			}
			k := slices.IndexFunc(r.Stops, func(s StopReport) bool { return s.recording == i })
			if s := r.Stops[k]; (s.State == stopStale) != is || !s.told() || fmt.Sprint(s.Say) != says {
				t.Errorf("%s: the path says %s, %v", x.what, s.State, s.Say)
			}
		}
		has(t, status, x.says)
		slices.Sort(old)
		if s := strings.Join(old, " "); s != x.old {
			t.Errorf("%s: old are %q, not %q", x.what, s, x.old)
		}
		if n := len(old); (n > 0) != a.Pages[0].Old || n > 0 && !strings.Contains(a.Pages[0].Say, fmt.Sprintf("%d of older code", n)) || a.Known.Taken != 2-n {
			t.Errorf("%s: %+v, %d taken", x.what, a.Pages, a.Known.Taken)
		}

		// Of each function. The list and the page count its calls, and the map marks them.
		list, fns := map[string]listedFn{}, []string{}
		for _, f := range ix.listFns() {
			list[f.Key] = f
		}
		for i := range ix.Fns {
			b := ix.observe(i)
			now, was := 0, 0
			if b.Now != nil {
				now = b.Now.Calls
			}
			for _, o := range b.Older {
				was += o.Calls
			}
			f := a.Fns[a.at[i]]
			if l := list[b.Key]; l.Calls != now || l.Old != was || f.Calls != now || f.Key != b.Key {
				t.Errorf("%s: %s has %d calls and %d old ones on its page, %d and %d in the list, %d on the map", x.what, b.Name, now, was, l.Calls, l.Old, f.Calls)
			}
			for _, w := range b.Recordings {
				k := slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == w.Test })
				m := f.Seen[slices.IndexFunc(f.Seen, func(s atlasSeen) bool { return s.Recording == k })]
				if (m.Old != "") != w.Old || w.Old && !w.Age.Old || fmt.Sprint(w.Age) != fmt.Sprint(ix.Recordings[k].Age) {
					t.Errorf("%s: %s in %s: the map says %q, its page %v %+v", x.what, b.Name, w.Test, m.Old, w.Old, w.Age)
				}
				if w.Old {
					fns = append(fns, b.Name)
				}
			}
			// The calls to and from it, too.
			for _, c := range slices.Concat(b.Callers, b.Callees) {
				rec := slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == b.Recordings[c.At.Recording].Test })
				for _, e := range a.Edges {
					for _, p := range e.Seen {
						if p.Recording == rec && p.Call == c.At.Call && p.Old != c.Old {
							t.Errorf("%s: %s: call %d is old: %v on the map, %v on its page", x.what, b.Name, p.Call, p.Old, c.Old)
						}
					}
				}
			}
		}
		slices.Sort(fns)
		if x.fns != nil && x.fns[0] == "*" {
			if len(fns) < 6 {
				t.Errorf("%s: only %v", x.what, fns)
			}
		} else if !slices.Equal(fns, x.fns) {
			t.Errorf("%s: calls of %v are old, not of %v", x.what, fns, x.fns)
		}
		if x.file != "" {
			put1(dir, x.file, ferryFiles[x.file])
		}
	}
}

// A recording that was made before the index stays up to date when that is made, if nothing changed. What the coverage leaves out is no
// difference, and one with -short tells nothing of what a test does without. A version or a setting that differs is named.
func TestAgeBeforeIndex(t *testing.T) {
	if apart(t) {
		return
	}
	code := "package mill\n\nvar table = build()\n\nfunc build() []int { return []int{0, 2} }\n\nfunc Grind(n int) int { return table[1] * n }\n\nfunc Long() int { return 3 }\n"
	files := map[string]string{"go.mod": "module mill\n\ngo 1.25\n", "a.go": code, "help.go": "package mill\n\nfunc Help() int { return 1 }\n",
		"a_test.go": "package mill\n\nimport \"testing\"\n\nfunc TestMain(m *testing.M) { Grind(1); m.Run() }\n\nfunc TestLong(t *testing.T) {\n\tif !testing.Short() {\n\t\tLong()\n\t\tHelp()\n\t}\n}\n"}
	record := []string{"-run", "^TestLong$", "-pkg", ".", "-skip", "help.go"}
	t.Setenv("GOMAXPROCS", "")
	for _, short := range []string{"-short=false", "-short"} {
		for _, first := range []string{"record", "index"} {
			dir := madeProject(t, files)
			steps := []func(){func() { indexRecord(append([]string{"-dir", dir}, record...)) }, func() { indexCommand([]string{"-dir", dir, short}) }}
			if first == "index" {
				slices.Reverse(steps)
			}
			for _, f := range steps {
				f()
			}
			age := func(what string, old bool, says string) {
				t.Helper()
				r := must1(openIndex(dir)).Recordings[0]
				if s := strings.Join(r.Age.Says, ". "); r.Age.Old != old || !strings.Contains(s, says) {
					t.Errorf("%s, %s first, %s: old is %v: %s", short, first, what, r.Age.Old, s)
				}
			}
			none := ""
			if short == "-short" || first == "record" {
				none = "files or variables that its test read have changed since isn't known"
			}
			age("nothing changed", false, none)
			if short == "-short" && first == "record" {
				age("nothing changed", false, "the index runs the tests with -short")
			}
			put1(dir, "a.go", strings.Replace(code, "return 3", "return 4", 1))
			age("a function changed", true, "mill.Long has changed")
			put1(dir, "a.go", code)
			put1(dir, "help.go", strings.Replace(files["help.go"], "return 1", "return 2", 1))
			age("one that was left out changed", true, "which the recording left out, has changed")
			put1(dir, "help.go", files["help.go"])

			t.Setenv("GOMAXPROCS", "3")
			age("a setting changed", true, "since it was recorded, GOMAXPROCS has changed")
			if says := printed(t, func() { indexStatus([]string{"-dir", dir}) }); !strings.Contains(says, "since they ran, GOMAXPROCS has changed") || strings.Contains(says, "a type, a variable") {
				t.Error(says)
			}
			put1(dir, "a.go", strings.Replace(code, "package mill", "package mill\n\ntype Mill struct{}", 1))
			age("and a type", true, "GOMAXPROCS has changed, and so has something outside of the functions that ran")
			t.Setenv("GOMAXPROCS", "")
			age("only the type", true, "a type, a variable")
			put1(dir, "a.go", code)
			indexCommand([]string{"-dir", dir, "-short=" + fmt.Sprint(short != "-short")}) // the other way
			age("the index with and without -short", false, "")
		}
	}
}

// What the index keeps of who ran below whom is what a look at each call finds.
func TestBelow(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		tr := &Trace{}
		n := 1 + r.IntN(6)
		for range n {
			tr.Fns = append(tr.Fns, Fn{})
		}
		for i := range 1 + r.IntN(30) {
			x := Node{Fn: r.IntN(n), Up: r.IntN(i+1) - 1, Bg: r.IntN(8) == 0}
			if r.IntN(4) == 0 {
				x.Rest = []Rest{{Fn: r.IntN(n), By: r.IntN(n+1) - 1, N: 1}}
			}
			tr.Nodes = append(tr.Nodes, x)
		}
		got := tr.below(func(f int) int { return f }, n)
		for fn := range n {
			in, want := make([]bool, len(tr.Nodes)), map[int]bool{}
			for i, x := range tr.Nodes {
				if in[i] = x.Fn == fn || x.Up >= 0 && in[x.Up] && !x.Bg; in[i] {
					want[x.Fn] = true
				}
				for _, c := range x.Rest {
					if in[i] || c.By == fn {
						want[c.Fn] = true
					}
					if in[i] && c.By >= 0 {
						want[c.By] = true
					}
				}
			}
			delete(want, fn)
			for _, b := range got[fn] {
				if !want[b] {
					t.Fatalf("%d isn't below %d in %s", b, fn, jsonText(tr.Nodes))
				}
				delete(want, b)
			}
			if len(want) > 0 {
				t.Fatalf("%v is below %d in %s", want, fn, jsonText(tr.Nodes))
			}
		}
	}
}
