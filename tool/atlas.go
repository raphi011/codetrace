package main

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The atlas: one map of a whole project, from its index. What a page and the terminal say comes from here, so that they agree.
//
// It keeps apart what the index keeps apart: a call that a recording has, a function that a test reaches, one that none does, and what
// nobody knows, with the reason. The code of tests isn't on the map: a call from there comes from outside.

type atlas struct {
	Title    string            `json:"title"`
	Module   string            `json:"module"`
	Root     string            `json:"root"`
	Lang     Lang              `json:"lang"`
	Tool     string            `json:"tool"` // what counted, or empty if only recordings tell
	Date     string            `json:"date"`
	Mark     string            `json:"mark"` // changes with the functions, so that an old address isn't taken for a place on a new map
	Pkgs     []atlasPkg        `json:"pkgs"`
	Fns      []atlasFn         `json:"fns"`
	Whys     []string          `json:"whys"` // why something isn't known, for atlasFn.Why
	Edges    []atlasEdge       `json:"edges"`
	Flows    []atlasFlow       `json:"flows"`
	Starts   []int             `json:"starts"` // functions named main, so programs can begin there
	Doors    []int             `json:"doors"`  // called from outside, and by no function that a recording has. The largest flow first
	Hot      []atlasHot        `json:"hot"`
	Tests    []atlasTest       `json:"tests"`
	Recs     []atlasRecording  `json:"recordings"`
	Pages    []atlasPage       `json:"pages"`
	Files    map[string]string `json:"files"`  // the source
	Left     int               `json:"left"`   // files whose source was too much for the page
	Hidden   int               `json:"hidden"` // functions in files with tests
	Dark     []string          `json:"dark"`   // files that nothing is known of
	Notes    []string          `json:"notes"`
	Unlisted bool              `json:"unlisted"`
	Known    atlasKnown        `json:"known"`
	Do       atlasDo           `json:"do"`

	ix    *Index
	at    []int        // a function of the index, here, or -1
	opt   string       // -dir for the commands
	named map[int]bool // recordings that the text named
}

// atlasPage is something to read about the project that was made for it, by its kind. So far that is only a "path". A page shows what
// else is there under the name that its kind has in AtlasHome.svelte.
type atlasPage struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	Say   string `json:"say"`            // how much of it can be read, and what is out of date
	Old   bool   `json:"old,omitempty"`  // some of it is
	Href  string `json:"href,omitempty"` // where there is no such page, Do makes it
	Do    string `json:"do"`
}
type atlasPkg struct {
	Path string `json:"path"`
	Name string `json:"name"`          // without the module
	Doc  string `json:"doc,omitempty"` // how its own comment begins
	Fns  []int  `json:"fns"`
}
type atlasFn struct {
	Key     string      `json:"key"`  // from ix.keys(), for its page in serve
	Name    string      `json:"name"` // with the short name of its package
	Own     string      `json:"own"`  // without
	Pkg     int         `json:"pkg"`
	File    string      `json:"file"`
	Line    int         `json:"line"`
	End     int         `json:"end"`
	Lit     bool        `json:"lit,omitempty"`
	In      int         `json:"in"`            // the named function around it, or -1
	Old     bool        `json:"old,omitempty"` // only a recording knows it, and nobody where it is now
	State   string      `json:"state"`
	Why     int         `json:"why"`     // in Whys, or -1
	Tests   int         `json:"tests"`   // that reach it, and are up to date
	Others  int         `json:"others"`  // recordings that have it, and don't tell of which test they are
	Hits    []atlasHit  `json:"hits"`    // the best of them, and then those of before a change
	More    int         `json:"more"`    // hits that aren't in the list
	Maybe   int         `json:"maybe"`   // tests of which nobody can say
	Calls   int         `json:"calls"`   // in recordings that have it as it is now
	Callers int         `json:"callers"` // different functions that call it, as recordings have it now
	Seen    []atlasSeen `json:"seen"`    // the recordings with its calls
	Fewer   int         `json:"fewer"`   // recordings that aren't in the list
}
type atlasHit struct {
	Test      int  `json:"test"` // in Tests, or -1
	Ran       int  `json:"ran"`
	Of        int  `json:"of"` // 0 if only a recording tells
	Fns       int  `json:"fns"`
	Old       bool `json:"old,omitempty"`
	Undated   bool `json:"undated,omitempty"` // with Old: nobody knows whether something changed
	Recording int  `json:"recording"`
	Call      int  `json:"call"`
}
type atlasSeen struct {
	Recording int    `json:"recording"`
	Call      int    `json:"call"` // the first one, or -1 if they were only counted
	Calls     int    `json:"calls"`
	Old       string `json:"old,omitempty"` // why it isn't what the function does now
}

// atlasEdge is a call that recordings have. From is -1 for one from outside: a test, or code that isn't recorded.
type atlasEdge struct {
	From int          `json:"from"`
	To   int          `json:"to"`
	Old  bool         `json:"old,omitempty"` // each time it was seen, one of the two was another function than now, or what is outside of functions was
	Seen []atlasProof `json:"seen"`          // the best few
	In   int          `json:"in"`            // how many recordings have it
}
type atlasProof struct {
	Recording int    `json:"recording"`
	Call      int    `json:"call"`
	Line      int    `json:"line,omitempty"` // none: code that isn't recorded can be in between
	Via       string `json:"via,omitempty"`
	Go        bool   `json:"go,omitempty"`
	Counted   bool   `json:"counted,omitempty"` // Call is where such calls were counted
	N         int    `json:"n"`
	Old       bool   `json:"old,omitempty"`
}
type atlasHot struct {
	By  string `json:"by"`
	Say string `json:"say"` // the measure
	Fns []int  `json:"fns"`
}
type atlasTest struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	State  string `json:"state"`
	Do     string `json:"do"` // the command that records it
}
type atlasRecording struct {
	Name    string `json:"name"` // of its file, for the address in serve
	Path    string `json:"path"`
	Show    string `json:"show"` // the command that shows a call, without its number
	Title   string `json:"title"`
	Test    string `json:"test"`
	Date    string `json:"date"`
	Calls   int    `json:"calls"`
	Age     Age    `json:"age"` // what has changed since it was made
	Differs int    `json:"differs"`
	Checked bool   `json:"checked"`
	Failed  bool   `json:"failed"`
}

// atlasKnown is how much of the project the map can tell about.
type atlasKnown struct {
	States   map[string]int `json:"states"`
	Recorded int            `json:"recorded"` // functions with a recorded call, as they are now
	Tests    int            `json:"tests"`
	Taken    int            `json:"taken"` // tests with a recording of the code as it is now
	Stale    int            `json:"stale"` // tests that have to run again, or never did
}

// atlasDo is what makes the map tell more.
type atlasDo struct {
	Refresh   string      `json:"refresh"` // empty if there is nothing to refresh
	Record    string      `json:"record"`
	How       string      `json:"how"`       // how the tests are chosen
	Behaviour string      `json:"behaviour"` // with a function after it, writes the page that says what it did
	Next      []atlasNext `json:"next"`
}
type atlasNext struct {
	Test int `json:"test"`
	Adds int `json:"adds"` // functions that it reaches and that no recording has
}

const (
	mostHits    = 10
	mostSeen    = 6
	mostProofs  = 4
	mostHot     = 10
	mostNext    = 5
	atlasSource = 12 << 20 // bytes of source in one page
	coverSays   = "each time the test that passed and reaches the most functions of which no recording has a call yet"
)

// inTests tells for each function whether it is in a file with tests, as those are part of the code in Python.
func (ix *Index) inTests() []bool {
	files, out := map[string]bool{}, make([]bool, len(ix.Fns))
	for i, f := range ix.Fns {
		is, ok := files[f.File]
		if !ok {
			is = ix.Lang.tests(f.File)
			files[f.File] = is
		}
		out[i] = is
	}
	return out
}

// recorded tells of which functions a recording has a call, as they are now.
func (ix *Index) recorded() []bool {
	out := make([]bool, len(ix.Fns))
	for _, r := range ix.Recordings {
		for k, f := range r.Fns {
			if n := r.at[k]; n >= 0 && !out[n] && f.Calls+f.Counted > 0 {
				out[n] = r.lapsed(k).key == ""
			}
		}
	}
	return out
}

// cover chooses up to n tests to record: see coverSays. Of two that add as much, the one that reaches fewer functions altogether is the
// easier one to read.
func (ix *Index) cover(n int, not map[string]bool) (out []atlasNext) {
	have, tests := ix.recorded(), ix.inTests()
	taken := map[string]bool{}
	for _, r := range ix.Recordings {
		if !r.Age.Old {
			taken[r.Test] = true
		}
	}
	for len(out) < n {
		best := atlasNext{Test: -1}
		for i, t := range ix.Tests {
			if !t.Told || t.State != fresh || t.Result != "passed" || taken[t.ID] || not[t.ID] {
				continue
			}
			adds := 0
			for _, p := range t.Ran {
				if !have[p[0]] && !tests[p[0]] {
					adds++
				}
			}
			if adds > best.Adds || adds == best.Adds && adds > 0 && len(t.Ran) < len(ix.Tests[best.Test].Ran) {
				best = atlasNext{i, adds}
			}
		}
		if best.Test < 0 {
			break
		}
		out = append(out, best)
		taken[ix.Tests[best.Test].ID] = true
		for _, p := range ix.Tests[best.Test].Ran {
			have[p[0]] = true
		}
	}
	return out
}

// atlas puts together what the index knows. It runs nothing. Its commands name the project as at does, see inDir.
func (ix *Index) atlas(at string) *atlas {
	a := &atlas{Title: "Map of " + oneLine(cmp.Or(ix.Module, filepath.Base(ix.Dir))), Module: oneLine(ix.Module), Root: ix.Dir, Lang: ix.Lang, Tool: ix.Tool, Date: ix.Date,
		Pkgs: []atlasPkg{}, Fns: []atlasFn{}, Whys: []string{}, Edges: []atlasEdge{}, Flows: []atlasFlow{}, Starts: []int{}, Doors: []int{}, Hot: []atlasHot{}, Tests: []atlasTest{}, Recs: []atlasRecording{}, Pages: []atlasPage{},
		Files: map[string]string{}, Dark: append([]string{}, ix.dark()...), Notes: append(append([]string{}, ix.brokenSays()...), ix.notes()...), Unlisted: ix.Unlisted, Known: atlasKnown{States: map[string]int{}}, ix: ix, opt: at}
	calmList(oneLine, a.Dark)
	calmList(calm, a.Notes)
	a.functions()
	a.calls()
	flows, lost := ix.mainFlows()
	for _, f := range flows {
		if f.Fn = a.at[f.Fn]; f.Fn < 0 {
			continue
		}
		for k := range f.Steps {
			f.Steps[k].Fn = a.at[f.Steps[k].Fn]
		}
		a.Flows = append(a.Flows, f)
	}
	for _, w := range lost {
		a.Notes = append(a.Notes, "What a recording did isn't known: "+oneLine(w))
	}
	a.starts()
	a.rank()

	taken := map[string]bool{}
	for i, r := range ix.Recordings {
		p, _ := ix.recording(i)
		a.Recs = append(a.Recs, atlasRecording{Name: strings.TrimSuffix(filepath.Base(p), ".json"), Path: p, Show: "codetrace show -t " + inShell(p), Title: oneLine(r.Title), Test: oneLine(r.Test), Date: r.Date, Calls: r.Calls, Age: r.Age, Differs: r.Differs, Checked: r.Checked, Failed: r.Result == "failed"})
		if r.Test != "" && !r.Age.Old {
			taken[r.Test] = true
		}
	}
	for i, t := range ix.Tests {
		run, pkg := ix.runs(i)
		do := "codetrace index record" + at + " -run " + inShell(run)
		if pkg != "" {
			do += " -pkg " + inShell(pkg)
		}
		do += ix.optionsFor(t.ID)
		a.Tests = append(a.Tests, atlasTest{ID: oneLine(t.ID), Result: t.Result, State: t.State, Do: oneLine(do)})
		if t.State != fresh {
			a.Known.Stale++
		}
		if taken[t.ID] {
			a.Known.Taken++
		}
	}
	a.Known.Tests = len(ix.Tests)
	a.Do.Next, a.Do.How = append([]atlasNext{}, ix.cover(mostNext, nil)...), coverSays
	switch {
	case ix.Tool == "":
		a.Do.Record = "codetrace index record" + at + " -run TEST"
	case len(a.Do.Next) > 0:
		a.Do.Record = "codetrace atlas" + at + " -record " + fmt.Sprint(len(a.Do.Next))
	}
	if ix.Tool != "" && (a.Known.Stale > 0 || ix.Unlisted) {
		a.Do.Refresh = "codetrace index" + at
	}
	a.Do.Behaviour = "codetrace behaviour" + at + " -view"
	a.sources()
	a.docs()
	return a
}

// inDir is the option that makes a command about a folder.
func inDir(dir string) string {
	if dir == "." || dir == "" {
		return ""
	}
	return " -dir " + inShell(dir)
}

func (a *atlas) functions() {
	ix, tests, whys := a.ix, a.ix.inTests(), map[string]int{}
	h := fnv.New32a()
	order := make([]int, 0, len(ix.Fns))
	a.at = make([]int, len(ix.Fns))
	for i := range ix.Fns {
		if a.at[i] = -1; tests[i] {
			a.Hidden++
			continue
		}
		order = append(order, i)
	}
	slices.SortStableFunc(order, func(x, y int) int {
		f, g := ix.Fns[x], ix.Fns[y]
		return cmp.Or(strings.Compare(f.Pkg, g.Pkg), strings.Compare(f.File, g.File), f.Line-g.Line)
	})
	for k, i := range order {
		a.at[i] = k
	}
	a.Fns = make([]atlasFn, len(order))
	whyOf := make([]string, len(order))
	// Each asks all tests, so with many of both it takes a while.
	var wg sync.WaitGroup
	for w := range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for k := w; k < len(order); k += runtime.GOMAXPROCS(0) {
				a.Fns[k], whyOf[k] = a.function(order[k])
			}
		})
	}
	wg.Wait()
	pkg, named, keys := "", map[[2]string]int{}, ix.keys()
	for k, i := range order {
		f := &a.Fns[k]
		f.Key = keys[i]
		if p := ix.Fns[i].Pkg; k == 0 || p != pkg {
			pkg = p
			a.Pkgs = append(a.Pkgs, atlasPkg{Path: oneLine(p), Name: oneLine(ix.within(p))})
		}
		f.Pkg = len(a.Pkgs) - 1
		a.Pkgs[f.Pkg].Fns = append(a.Pkgs[f.Pkg].Fns, k)
		if !f.Lit {
			named[[2]string{f.File, f.Own}] = k
		}
		if f.Why = -1; whyOf[k] != "" {
			n, ok := whys[whyOf[k]]
			if !ok {
				n = len(a.Whys)
				whys[whyOf[k]] = n
				a.Whys = append(a.Whys, whyOf[k])
			}
			f.Why = n
		}
		a.Known.States[f.State]++
		fmt.Fprintf(h, "%s.%s:%s:%d\n", ix.Fns[i].Pkg, f.Own, f.File, f.Line)
	}
	for k := range a.Fns {
		if f := &a.Fns[k]; f.Lit {
			if n, ok := named[[2]string{f.File, oneLine(ix.Fns[order[k]].Of)}]; ok {
				f.In = n
			}
		}
	}
	for i, is := range ix.recorded() {
		if is && a.at[i] >= 0 {
			a.Known.Recorded++
		}
	}
	a.Mark = fmt.Sprintf("%x", h.Sum32())
}

// within is a package without the module that all are in.
func (ix *Index) within(pkg string) string {
	if pkg == ix.Module || pkg == "" {
		return "."
	}
	return strings.TrimPrefix(pkg, ix.Module+cmp.Or(ix.Lang.PkgSep, "/"))
}

// apartly is a state that only the map has, as it counts them: see Reach.Apart.
const apartly = "apart"

func (a *atlas) function(i int) (atlasFn, string) {
	ix, f, r := a.ix, a.ix.Fns[i], a.ix.reach(i)
	out := atlasFn{Name: oneLine(ix.fname(i)), Own: oneLine(f.Name), File: oneLine(f.File), Line: f.Line, End: f.End, Lit: f.Lit, In: -1, Old: f.Old, State: r.State, Hits: []atlasHit{}, Maybe: len(r.Maybe), Seen: []atlasSeen{}}
	if r.Apart {
		out.State = apartly
	}
	out.Tests, out.Others = r.tests(ix)
	for _, h := range r.Hits {
		if len(out.Hits) < mostHits {
			out.Hits = append(out.Hits, atlasHit{h.Test, h.Ran, h.Of, h.Fns, h.Old, h.Undated, h.Recording, h.Call})
		} else {
			out.More++
		}
	}
	for _, s := range ix.recordingsOf(i) {
		if !s.Old {
			out.Calls += s.Calls + s.Counted
		}
		if len(out.Seen) < mostSeen {
			out.Seen = append(out.Seen, atlasSeen{s.Recording, s.First, s.Calls + s.Counted, s.Why})
		} else {
			out.Fewer++
		}
	}
	return out, oneLine(r.Why)
}

// calls takes the edges over. One from the code of a test comes from outside, and one into it isn't on the map.
func (a *atlas) calls() {
	where, ins := map[[2]int]int{}, []map[int]bool{}
	for _, e := range a.ix.edges() {
		to, from := a.at[e.To], -1
		if e.From >= 0 {
			from = a.at[e.From]
		}
		if to < 0 {
			continue
		}
		k, ok := where[[2]int{from, to}]
		if !ok {
			k = len(a.Edges)
			where[[2]int{from, to}] = k
			a.Edges, ins = append(a.Edges, atlasEdge{From: from, To: to, Old: true}), append(ins, map[int]bool{})
		}
		for _, p := range e.Seen {
			x := &a.Edges[k]
			x.Old = x.Old && p.Old
			ins[k][p.Recording] = true
			x.Seen = append(x.Seen, atlasProof{p.Recording, p.Call, p.Line, oneLine(p.Via), p.Go, p.Counted, p.N, p.Old})
		}
	}
	for k := range a.Edges {
		e := &a.Edges[k]
		slices.SortStableFunc(e.Seen, func(x, y atlasProof) int { return x.worse() - y.worse() })
		e.Seen, e.In = e.Seen[:min(len(e.Seen), mostProofs)], len(ins[k])
		if e.From >= 0 && e.From != e.To && !e.Old {
			a.Fns[e.To].Callers++
		}
	}
}

// worse orders the proofs of a call: of the code as it is now first, then the call itself before a number of them.
func (p atlasProof) worse() (n int) {
	if p.Old {
		n = 2
	}
	if p.Counted {
		n++
	}
	return n
}

func (a *atlas) starts() {
	runs, called := map[int]int{}, map[int]bool{}
	for _, f := range a.Flows {
		runs[f.Fn] = f.Runs
	}
	for _, e := range a.Edges {
		if e.From >= 0 && e.From != e.To && !e.Old {
			called[e.To] = true
		}
	}
	for _, e := range a.Edges {
		if e.From < 0 && !e.Old && !called[e.To] {
			a.Doors = append(a.Doors, e.To)
		}
	}
	out := map[int]int{} // how many functions each calls
	for _, e := range a.Edges {
		if e.From >= 0 && !e.Old {
			out[e.From]++
		}
	}
	slices.SortStableFunc(a.Doors, func(x, y int) int { return cmp.Or(runs[y]-runs[x], out[y]-out[x], x-y) })
	for i, f := range a.Fns {
		if (f.Own == "main" || f.Own == "Main" || strings.HasSuffix(f.Own, ".Main") || strings.HasSuffix(f.Own, ".main")) && !f.Lit && a.program(f) {
			a.Starts = append(a.Starts, i)
		}
	}
}

// program tells whether a function named main is one that a program starts with. In Go only that of a package main is.
func (a *atlas) program(f atlasFn) bool {
	if a.Lang.ID != "go" {
		return true
	}
	for l := range strings.Lines(a.ix.text[f.File]) {
		if s := strings.Fields(l); len(s) > 1 && s[0] == "package" {
			return s[1] == "main" && f.Own == "main"
		}
	}
	return false
}

// rank finds the hot spots. A function in another one counts as that, so it isn't listed.
func (a *atlas) rank() {
	reach := "tests that reach it and are up to date. A change there concerns the most tests"
	if a.Tool == "" {
		reach = "recorded tests that reach it. Of tests without a recording it isn't known"
	}
	for _, m := range []struct {
		by, say string
		n       func(atlasFn) int
	}{
		{"tests", reach, func(f atlasFn) int { return f.Tests }},
		{"callers", "different functions that call it in recordings", func(f atlasFn) int { return f.Callers }},
		{"calls", "calls of it in all recordings. How often it runs outside of tests isn't known", func(f atlasFn) int { return f.Calls }},
	} {
		l := []int{}
		for i, f := range a.Fns {
			if !f.Lit && m.n(f) > 1 {
				l = append(l, i)
			}
		}
		slices.SortStableFunc(l, func(x, y int) int { return m.n(a.Fns[y]) - m.n(a.Fns[x]) })
		a.Hot = append(a.Hot, atlasHot{m.by, m.say, l[:min(len(l), mostHot)]})
	}
}

func (a *atlas) sources() {
	n, files := 0, map[string]bool{}
	for _, p := range a.Pkgs {
		for _, i := range p.Fns {
			f := a.Fns[i].File
			if files[f] || a.Fns[i].Old {
				continue
			}
			files[f] = true
			src := a.ix.text[f] // the name was calmed, but one that had to be isn't found, and has no source then
			if n += len(src); src == "" || n > atlasSource {
				n -= len(src)
				a.Left++
				continue
			}
			a.Files[f] = calm(src)
		}
	}
}

var pythonDoc = regexp.MustCompile("^(?:\\s|#.*\n)*(?:\"\"\"|''')((?s:.*?))(?:\"\"\"|''')")

// goDoc is the comment right above the package clause.
func goDoc(src string) string {
	l := strings.Split(src, "\n")
	at := slices.IndexFunc(l, func(s string) bool { return strings.HasPrefix(s, "package ") })
	if at < 1 {
		return ""
	}
	if strings.HasSuffix(strings.TrimSpace(l[at-1]), "*/") {
		_, s, _ := strings.Cut(strings.Join(l[:at], "\n"), "/*")
		return strings.TrimSuffix(strings.TrimSpace(s[strings.LastIndex(s, "/*")+1:]), "*/")
	}
	from := at
	for from > 0 && strings.HasPrefix(l[from-1], "//") {
		from--
	}
	var out []string
	for _, s := range l[from:at] {
		if s = strings.TrimPrefix(s, "//"); !strings.HasPrefix(s, "go:") {
			out = append(out, strings.TrimPrefix(s, " "))
		}
	}
	return strings.Join(out, "\n")
}

// docs takes over how the comment of each package begins: what its authors say it is, for the languages where it has a place.
func (a *atlas) docs() {
	at := map[string]int{}
	for i, p := range a.Pkgs {
		at[p.Path] = i
	}
	in := map[string]string{} // folders with one package each
	for _, f := range a.Fns {
		in[path.Dir(f.File)] = a.Pkgs[f.Pkg].Path
	}
	for _, f := range slices.Sorted(maps.Keys(a.ix.text)) {
		s, src := "", a.ix.text[f]
		switch {
		case a.Lang.ID == "go" && !a.Lang.tests(f):
			s = goDoc(src)
		case a.Lang.ID == "python" && path.Base(f) == "__init__.py":
			if m := pythonDoc.FindStringSubmatch(src); m != nil {
				s = m[1]
			}
		}
		s, _, _ = strings.Cut(strings.TrimSpace(s), "\n\n")
		if p, ok := at[in[path.Dir(f)]]; ok && s != "" && a.Pkgs[p].Doc == "" {
			a.Pkgs[p].Doc = oneLine(cut(strings.Join(strings.Fields(s), " "), 240))
		}
	}
}

// addChanges puts what branches change on the map.
func (a *atlas) addChanges(l []changesFile, href func(file string) string) {
	for _, c := range l {
		all := 0
		for _, n := range c.States {
			all += n
		}
		differ := "none"
		if n := c.States[unlike]; n > 0 {
			differ = strconv.Itoa(n)
		}
		x := atlasPage{Kind: "changes", Title: oneLine(cmp.Or(c.Title, "Without a title")), About: oneLine(cut("Before: "+c.base.String()+". After: "+c.head.String()+".", 400)),
			Say: fmt.Sprintf("%s, %s seen to behave differently. %s", count(all, "changed function", "changed functions"), differ, c.Date), Do: "codetrace changes view -t " + inShell(c.file)}
		if !c.here {
			x.Say += ". It wasn't made here, so it can be made up"
		}
		if href != nil {
			x.Href = href(c.file)
		}
		a.Pages = append(a.Pages, x)
	}
}

// addPaths puts paths on the map, which make the best start. href is where a page is served, or nil if there is none.
func (a *atlas) addPaths(l []*Path, href func(file string) string) {
	for _, p := range l {
		n := map[string]int{}
		for _, s := range p.Stops {
			n[p.stop(a.ix, s).State]++
		}
		x := atlasPage{Kind: "path", Title: oneLine(cmp.Or(p.Title, "Without a title")), About: oneLine(cut(p.About, 400)), Say: count(len(p.Stops), "stop", "stops"), Old: n[stopStale]+n[stopDoubt]+n[stopLook] > 0, Do: "codetrace path view " + inShell(p.file)}
		if n := n[stopStale]; n > 0 {
			x.Say += fmt.Sprintf(", %d of older code", n)
		}
		if n := n[stopDoubt]; n > 0 {
			x.Say += fmt.Sprintf(", %d that a later run doesn't bear out", n)
		}
		if n := n[stopLook]; n > 0 {
			x.Say += fmt.Sprintf(", %d that can be about other calls than meant", n)
		}
		if no := len(p.Stops) - n[stopReady] - n[stopStale] - n[stopDoubt] - n[stopLook]; no > 0 {
			x.Say += fmt.Sprintf(", %d without a story to read here", no)
		}
		if href != nil {
			x.Href = href(p.file)
		}
		a.Pages = append(a.Pages, x)
	}
}
