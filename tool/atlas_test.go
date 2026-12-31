package main

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// largeIndex is of a made-up project with 120 packages, whose names and calls are the same each time. Packages call only those of a
// lower layer, but for a few that go round in a circle. No test begins at a tenth of the code.
func largeIndex(t testing.TB) *Index {
	t.Helper()
	t.Setenv("CODETRACE_CACHE", t.TempDir()+"/functions.json")
	r := rand.New(rand.NewPCG(1, 2))
	areas := []string{"cmd", "api", "internal/orders", "internal/billing", "internal/stock", "internal/shipping", "internal/people", "lib"}
	things := []string{"batch", "label", "ledger", "queue", "route", "shelf", "slot", "store", "token", "track", "view", "watch", "wire", "zone", "audit"}
	verbs, nouns := []string{"Add", "Check", "Close", "Find", "Load", "Merge", "Open", "Plan", "Read", "Send", "Split", "Write"}, []string{"Box", "Item", "List", "Name", "Page", "Part", "Row", "Set", "Sum", "Unit"}
	ix := &Index{Version: indexVersion, Dir: t.TempDir(), Module: "depot", Lang: goLanguage.Lang, Tool: "made up", Date: "2026-01-02 10:00", Files: map[string]IndexFile{}, Groups: map[string]*TestGroup{}, text: map[string]string{}}
	layer := []int{}
	for a, area := range areas {
		for _, thing := range things {
			pkg := area + "/" + thing
			for file := range 2 {
				name, src := fmt.Sprintf("%s/%s%d.go", pkg, thing, file), &strings.Builder{}
				if file == 0 {
					fmt.Fprintf(src, "// Package %s keeps each %s of %s in order.\n", thing, thing, area)
				}
				fmt.Fprintf(src, "package %s\n\n", thing)
				line := strings.Count(src.String(), "\n") + 1
				for k := range 18 {
					f := verbs[(k+file*5+a)%len(verbs)] + nouns[(k*7+file)%len(nouns)] + strings.Repeat("s", k/12)
					fmt.Fprintf(src, "// %s is made up.\nfunc %s(n int) int {\n\tif n > %d {\n\t\treturn 0\n\t}\n\treturn n + %d\n}\n\n", f, f, k, k)
					ix.Fns = append(ix.Fns, IndexFn{Name: f, Pkg: "depot/" + pkg, File: name, Line: line + 1, Body: line + 1, End: line + 6, Pieces: [][4]int{{line + 1, 20, line + 6, 2}, {line + 2, 10, line + 4, 3}}})
					layer = append(layer, a)
					line += 8
				}
				ix.text[name], ix.Files[name] = src.String(), IndexFile{}
			}
		}
	}
	n := len(ix.Fns)
	calls := make([][]int, n) // what each function would call
	for i := range calls {
		for range 1 + r.IntN(4) {
			k := r.IntN(n)
			if layer[k] > layer[i] && r.IntN(3) == 0 || ix.Fns[k].Pkg == ix.Fns[i].Pkg || r.IntN(400) == 0 {
				calls[i] = append(calls[i], k)
			} else if near := i - i%36 + r.IntN(36); near > i {
				calls[i] = append(calls[i], near)
			} else if below := i + 540 + r.IntN(200); below < n {
				calls[i] = append(calls[i], below-below%4)
			}
		}
	}
	for i := range 1500 {
		root := i * n / 1500
		if root%10 == 7 {
			root--
		}
		run, ran := []int{root}, map[int]bool{root: true}
		for k := 0; k < len(run) && k < 200; k++ {
			for _, c := range calls[run[k]] {
				if !ran[c] {
					ran[c] = true
					run = append(run, c)
				}
			}
		}
		x := IndexTest{ID: fmt.Sprintf("./%s TestMade%d", strings.TrimPrefix(ix.Fns[root].Pkg, "depot/"), i), Name: fmt.Sprint("TestMade", i), Pkg: "./" + strings.TrimPrefix(ix.Fns[root].Pkg, "depot/"), Result: "passed", Told: true, State: fresh}
		for _, f := range run {
			x.Ran = append(x.Ran, part{f})
		}
		ix.Tests = append(ix.Tests, x)
		if i%25 != 0 {
			continue
		}
		rec := Recording{File: fmt.Sprintf("recordings/made-%d.json", i), Test: x.ID, Title: x.Name, Date: "2026-01-02 11:00", Result: "passed", Calls: len(run), Checked: true, Flows: []recordedFlow{}, at: run}
		at := map[int]int{}
		for k, f := range run {
			at[f] = k
			g := ix.Fns[f]
			rec.Fns = append(rec.Fns, RecordedFn{IndexFn: g, At: k, Source: sourceSum(ix.text[g.File], g.Line, g.End), Calls: 1, First: k})
		}
		rec.Edges = append(rec.Edges, recordedEdge{From: -1, To: 0, N: 1})
		flow := recordedFlow{Fn: 0, Runs: len(run)}
		for k, f := range run {
			for _, c := range calls[f] {
				if _, ok := at[c]; !ok {
					continue
				}
				rec.Edges = append(rec.Edges, recordedEdge{From: k, To: at[c], Call: at[c], Line: ix.Fns[f].Line + 3, N: 1})
				if ix.Fns[c].Pkg != ix.Fns[f].Pkg && k == 0 {
					flow.Steps = append(flow.Steps, flowStep{Call: at[c], Fn: at[c], Deep: 1, N: 1})
				}
			}
		}
		if len(flow.Steps) > 0 {
			rec.Flows = append(rec.Flows, flow)
		}
		ix.Recordings = append(ix.Recordings, rec)
	}
	return ix
}

// A large project is put together while the reader waits, and all of it is there.
func TestAtlasLarge(t *testing.T) {
	ix := largeIndex(t)
	began := time.Now()
	a := ix.atlas("")
	took := time.Since(began)
	t.Logf("%d packages, %d functions, %d edges, %d flows in %s", len(a.Pkgs), len(a.Fns), len(a.Edges), len(a.Flows), took)
	if len(a.Pkgs) != 120 || len(a.Fns) != len(ix.Fns) || took > 10*time.Second {
		t.Errorf("%d packages, %d functions in %s", len(a.Pkgs), len(a.Fns), took)
	}
	// In parallel it says the same as the index does for each.
	for i := 0; i < len(ix.Fns); i += 97 {
		f, r := a.Fns[a.at[i]], ix.reach(i)
		n := len(slices.DeleteFunc(slices.Clone(r.Hits), func(h Hit) bool { return h.Old }))
		if f.State != r.State || f.Tests != n || f.Name != ix.fname(i) || f.Tests != len(f.Hits)+f.More {
			t.Fatalf("%+v, and the index says %+v", f, r)
		}
	}
	// What is chosen to be recorded adds most at first.
	next := a.Do.Next
	if len(next) != mostNext || !slices.IsSortedFunc(next, func(x, y atlasNext) int { return y.Adds - x.Adds }) || next[0].Adds < 10 {
		t.Errorf("next are %+v", next)
	}
	has(t, printed(t, a.print), "Go: 120 packages, 4320 functions\n", "To see more calls: codetrace atlas -record 5", "  api/audit: 36 functions, ", "\nTo see a call: codetrace show -t RECORDING CALL\n")

	// However large it is, the map stays one that can be read: few boxes, none over another one, callers above, at any width.
	has(t, pageOf(t, a, nil, "atlas"), "all: 8 boxes, ", `
at 1016: fits, `, `
at 358: fits, `, "\ncmd: 15 boxes, ", "\ninternal: 5 boxes, ")
}

// madeAtlas is a project of a language of which only recordings tell. Outside, the test calls enter, and that calls pay twice and ship once.
func madeAtlas(t *testing.T) (*Index, *Trace) {
	t.Helper()
	src := map[string]string{"desk/desk.kt": "// a desk\nfun enter() {\n  pay()\n  ship()\n}\nfun idle() {\n}\n", "bank/pay.kt": "fun pay() {\n}\n", "road/ship.kt": "fun ship() {\n  pay()\n}\n"}
	ix := &Index{Version: indexVersion, Dir: madeProject(t, src), Groups: map[string]*TestGroup{}}
	must(ix.compare(jvm{}))
	tr := &Trace{Version: version, Title: "Enters", Root: ix.Dir, Lang: jvmLang(), Files: src, Date: "2026-01-02 10:00", Fns: []Fn{
		{Name: "enter", Pkg: "made.desk", File: "desk/desk.kt", Line: 2, Body: 2, End: 5},
		{Name: "pay", Pkg: "made.bank", File: "bank/pay.kt", Line: 1, Body: 1, End: 2, Seg: 1},
		{Name: "ship", Pkg: "made.road", File: "road/ship.kt", Line: 1, Body: 1, End: 3, Seg: 2}},
		Segs:  []Seg{{Fn: 0, A: [2]int{2, 1}, B: [2]int{5, 2}}, {Fn: 1, A: [2]int{1, 1}, B: [2]int{2, 2}}, {Fn: 2, A: [2]int{1, 1}, B: [2]int{3, 2}}},
		Nodes: []Node{{Up: -1}, {Fn: 1, Up: 0, Line: 3, At: 1}, {Fn: 2, Up: 0, Line: 4, At: 2}, {Fn: 1, Up: 2, Line: 2, At: 3}, {Fn: 1, Up: 0, Line: 4, At: 4, Bg: true}}}
	_, err := ix.keepRecording(tr, "DeskTest.enters", false)
	must(err)
	ix, err = openIndex(ix.Dir)
	must(err)
	return ix, tr
}

// Of each call on the map a recording has the one that it names, and what has changed since isn't counted.
func TestAtlasEdges(t *testing.T) {
	ix, _ := madeAtlas(t)
	a := ix.atlas("")
	list := func(a *atlas) (l []string) {
		for _, e := range a.Edges {
			l = append(l, fmt.Sprintf("%s>%s call %d line %d old %v", a.fn(e.From), a.fn(e.To), e.Seen[0].Call, e.Seen[0].Line, e.Old))
		}
		slices.Sort(l)
		return
	}
	want := []string{"desk.enter>bank.pay call 1 line 3 old false", "desk.enter>road.ship call 2 line 4 old false", "outside>desk.enter call 0 line 0 old false", "road.ship>bank.pay call 3 line 2 old false"}
	if l := list(a); !slices.Equal(l, want) {
		t.Errorf("%q", l)
	}
	if len(a.Flows) != 1 || a.fn(a.Flows[0].Fn) != "desk.enter" || a.Flows[0].Runs != 3 || a.Flows[0].Old {
		t.Fatalf("%+v", a.Flows)
	}
	var steps []string
	for _, s := range a.Flows[0].Steps {
		steps = append(steps, fmt.Sprintf("%d %s #%d", s.Deep, a.fn(s.Fn), s.Call))
	}
	if !slices.Equal(steps, []string{"1 bank.pay #1", "1 road.ship #2", "2 bank.pay #3"}) { // not the one that was placed by its time
		t.Errorf("%q", steps)
	}
	s := printed(t, a.print)
	has(t, s, "Which others there are, and what tests reach, isn't known for "+ix.Lang.Name, "That is no proof that there is none", "desk.enter (desk/desk.kt:2), ran 3 functions: recording 1, call 0\n", "    calls made.bank (1), made.road (1)", "To see more calls: codetrace index record -run TEST", ".json (DeskTest.enters, whether the test, what it read or code outside of functions has changed since isn't known)")
	if strings.Contains(s, "No test reaches") || strings.Contains(s, "idle") {
		t.Errorf("it says what it can't know:\n%s", s)
	}
	has(t, printed(t, func() { must(a.about("road")); must(a.about("pay")) }), "made.road: 1 function, 1 reached by a test\n", "Called by made.desk (1)", "  1 ship: reached by 1 test\n      calls bank.pay\n", "desk.enter at line 3: recording 1, call 1\n", "No recording has a call that it makes. That is no proof")
	if err := a.about("nothing"); err == nil || !strings.Contains(err.Error(), "no package nothing") {
		t.Error(err)
	}
	has(t, pageOf(t, a, nil, "atlas"), `
all: 3 boxes, 3 lines
at 1016: fits, 0 of 3 go up
at 358: fits, 0 of 3 go up
made.bank: 1 boxes, 0 lines
made.desk: 1 boxes, 0 lines
made.road: 1 boxes, 0 lines
desk is #in=p1&t=`, `
enter is #in=p1&fn=1&t=`, `
back: #in=p1&t=`, `
back: # 
enter calls pay call 1: codetrace show -t `, `
source of enter: 1 // a desk | 2 fun enter() { | 3 pay() | 4 ship() | 5 }
"pay" finds bank.pay
page of enter: codetrace behaviour -view desk/desk.kt:2
another map: # 
by its key: #in=p1&fn=1&t=`, `
by its key: # 
`)

	// One function is another now. What the recording says of the others stays.
	put1(ix.Dir, "bank/pay.kt", "fun pay() {\n  print(1)\n}\n")
	ix, err := openIndex(ix.Dir)
	must(err)
	a = ix.atlas("")
	if l := list(a); !strings.HasSuffix(l[0], "old true") || !strings.HasSuffix(l[1], "old false") || !strings.HasSuffix(l[3], "old true") {
		t.Errorf("after a change: %q", l)
	}
	p := a.Fns[a.at[must1(ix.find("pay"))[0]]]
	if p.State != unknown || p.Tests != 0 || p.Calls != 0 || p.Callers != 0 || len(p.Hits) != 1 || !p.Hits[0].Old || !strings.Contains(a.Whys[p.Why], "before something changed") || !a.Flows[0].Old || a.Known.Recorded != 0 && a.Known.Recorded != 2 {
		t.Errorf("after a change: %+v, %+v", p, a.Known)
	}
	has(t, printed(t, a.print), "made.bank (before a change)", "Whether a test reaches ", "ran 3 functions, before a change")
	has(t, pageOf(t, a, nil, "atlas"), "\nenter calls pay call 1 before a change: codetrace show")
}

// What is chosen reaches the most that no recording has, and only what is known counts.
func TestCover(t *testing.T) {
	ix := &Index{Lang: goLanguage.Lang, Tool: "made up", Fns: make([]IndexFn, 6)}
	for i, x := range []struct {
		result, state string
		ran           []part
	}{{"passed", fresh, []part{{0}, {1}, {2}}}, {"passed", fresh, []part{{0}, {1}}}, {"failed", fresh, []part{{0}, {1}, {2}, {3}, {4}}}, {"passed", stale, []part{{0}, {1}, {2}, {3}}}, {"passed", fresh, []part{{2}, {3}}}, {"passed", fresh, []part{{3}}}} {
		ix.Tests = append(ix.Tests, IndexTest{ID: fmt.Sprint(i), Told: true, Result: x.result, State: x.state, Ran: x.ran})
	}
	if l := ix.cover(9, nil); !slices.Equal(l, []atlasNext{{0, 3}, {5, 1}}) {
		t.Errorf("%+v", l)
	}
	if l := ix.cover(1, map[string]bool{"0": true}); !slices.Equal(l, []atlasNext{{1, 2}}) {
		t.Errorf("%+v", l)
	}
}

// A flow has the calls into other packages, those that are alike once, and with too many the deepest go.
func TestFlows(t *testing.T) {
	tr := calling(&Trace{Lang: goLanguage.Lang}, 1)
	tr.Fns = nil
	for i := range 60 {
		tr.Fns = append(tr.Fns, Fn{Name: fmt.Sprint("f", i), Pkg: fmt.Sprint("p", i), File: "f.go", Line: 1, End: 1})
	}
	tr.Fns = append(tr.Fns, Fn{Name: "TestF", Pkg: "p0", File: "f_test.go", Line: 1, End: 1})
	tr.Nodes = []Node{{Up: -1, Fn: 60}, {Up: 0, Fn: 0, Rest: []Rest{{Fn: 59, By: -1, N: 1}}}}
	for i := range 3 { // three times the same, each with 20 below it
		tr.Nodes = append(tr.Nodes, Node{Up: 1, Fn: 1, At: i})
		up := len(tr.Nodes) - 1
		for k := range 20 {
			tr.Nodes = append(tr.Nodes, Node{Up: up, Fn: 2 + k, At: k, Go: k == 0})
			tr.Nodes = append(tr.Nodes, Node{Up: len(tr.Nodes) - 1, Fn: 30 + k})
		}
	}
	l := tr.flows(func(i int) int { return i })
	if len(l) != 1 || l[0].Call != 1 || l[0].Runs != 43 || l[0].More != 20 || len(l[0].Steps) != 21 || l[0].Steps[0] != (flowStep{Call: 2, Fn: 1, Deep: 1, N: 3}) || l[0].Steps[1] != (flowStep{Call: 3, Fn: 2, Deep: 2, N: 3, Go: true}) {
		t.Errorf("%+v", l)
	}
}

// The words of a package's authors come from its own comment, and from no other one.
func TestGoDoc(t *testing.T) {
	for src, want := range map[string]string{
		"// Package a does it.\n// All.\npackage a\n":      "Package a does it.\nAll.",
		"/*\nPackage a does it.\n*/\npackage a\n":          "Package a does it.\n",
		"//go:build linux\n\npackage a\n":                  "",
		"// Licence\n\n// Package a.\n//go:x\npackage a\n": "Package a.",
		"package a\n\n// b\n":                              "",
	} {
		if s := goDoc(src); strings.TrimSpace(s) != strings.TrimSpace(want) {
			t.Errorf("%q: %q", src, s)
		}
	}
}

// serve leads from the list to the map, and from there to the call in the recording, but not to other projects.
func TestAtlasServe(t *testing.T) {
	ix, tr := madeAtlas(t)
	s, _, get := shelfOf(t)
	if l := s.list(); len(l.Projects) != 0 {
		t.Errorf("another project is listed: %+v", l.Projects)
	}
	own := sumOf([]byte(ix.Dir))[:12]
	id := mapPrefix + own
	if code, page := get(id + "/"); code != 404 || !strings.Contains(page, `id="atlas">null`) {
		t.Error("another project is shown:", code)
	}
	s.here = ix.Dir
	l := s.list()
	if len(l.Projects) != 1 || l.Projects[0].ID != own || l.Projects[0].Recordings != 1 {
		t.Fatalf("%+v", l.Projects)
	}
	code, page := get(id + "/")
	if code != 200 || strings.Contains(page, s.token) || strings.Contains(page, "connect-src") || !strings.Contains(page, `id="shelf">{"id":"`+id) || !strings.Contains(page, `id="atlas">H4s`) || !strings.Contains(page, "<title>Map of ") {
		t.Errorf("%d, %d bytes", code, len(page))
	}
	name := ix.atlas("").Recs[0].Name
	to := func(path string) (int, string) {
		c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := c.Get("http://" + s.host + "/" + s.token + "/" + path)
		must(err)
		r.Body.Close()
		return r.StatusCode, r.Header.Get("Location")
	}
	code, at := to(id + "/call/" + name + "/2")
	if code != 303 || !strings.HasSuffix(at, "/#at=read.2") {
		t.Fatal(code, at)
	}
	at, _, _ = strings.Cut(strings.TrimPrefix(at, "/"+s.token+"/"), "#")
	if code, page := get(at); code != 200 || !strings.Contains(page, "<title>Enters") {
		t.Error("the recording:", code)
	}
	for _, p := range []string{name + "/5", name + "/-1", name + "/x", "other/1", "..%2F..%2Fx/1", "../index/1", name} {
		if code, _ := to(id + "/call/" + p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	// A recording that isn't the one that the index knows shows nothing.
	tr.Nodes = tr.Nodes[:3]
	store(t, must1(ix.recording(0)), tr)
	if code, _ := to(id + "/call/" + name + "/2"); code != 404 {
		t.Error("another recording:", code)
	}
}

// The commands, on the example. Beside the index, nothing is written into the project.
func TestAtlasCommand(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, nil)
	must(os.CopyFS(dir, os.DirFS("../shop")))
	s := printed(t, func() {
		indexCommand([]string{"-dir", dir})
		atlasCommand([]string{"-dir", dir, "-record", "3", "-no-open"})
		atlasCommand([]string{"-dir", dir, "-text"})
		atlasCommand([]string{"-dir", dir, "orders", "Store.Reserve"})
		atlasCommand([]string{"-dir", dir, "-record", "1", "-text"})
	})
	has(t, s, "./api TestCreateOrder reaches 22 functions that no recording has\n", "with calls of 22 of the 25 functions as they are now. 1 of 1 test has one", "22 reached by a test, 0 that only run before or after the tests, 3 reached by none, 0 unknown",
		"      orders.Service.Place #4\n        stock.Store.Reserve #7, 2 times\n        pricing.Quote", "  orders: orders.Service.release\n", "\nshop/orders: 6 functions", "orders.Service.Place at line 51: recording 1, call 7", "nothing to record: ")
	home := must1(indexHome(dir))
	st, err := os.Stat(filepath.Join(home, "atlas.html"))
	if err != nil || st.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("the page: %v %v", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 7 {
		t.Errorf("the project has %v", left)
	}

	// Each of the four things is what it is, with the reason for what isn't known.
	for f, s := range libraryFiles {
		put1(dir, f, s)
	}
	dir = madeProject(t, libraryFiles)
	ix, _ := indexed(t, dir, nil)
	a := ix.atlas("")
	for name, want := range map[string]string{"desk.Ring": "reached by 2 tests", "base.build": "only runs before or after the tests", "alone.Alone": "no test reaches it", "odd.step": "unknown: the coverage can't tell"} {
		if s := a.state(a.Fns[a.at[must1(ix.find(name))[0]]]); !strings.HasPrefix(s, want) {
			t.Errorf("%s: %s", name, s)
		}
	}
	if len(a.Edges)+len(a.Flows)+a.Known.Recorded > 0 || len(a.Do.Next) == 0 || a.Do.Refresh != "" || a.Pkgs[must1(a.pkg("base"), nil)].Doc != "Package base runs code before any test does." {
		t.Errorf("%+v %+v", a.Known, a.Do)
	}
	has(t, printed(t, a.print), "0 recordings", "skipped were ./desk TestLater")
}
