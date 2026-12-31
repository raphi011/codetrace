package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How the index is made and kept up to date. A test runs again only if something that it depends on has changed: the functions it
// reached, what is outside of functions in all that its program is made of, and what it read.

// measurer is an adapter that can tell what each test reaches, without recording it. Of the other languages only recordings tell.
type measurer interface {
	survey(*Index) (*survey, error)                                // reads the code as it is in ix.text, and runs nothing of the project
	program(ix *Index, group string, o measuring) (program, error) // builds what the tests of a group need
}

// survey is what the code is, as far as that can be told without running it.
type survey struct {
	Tool   string
	Module string
	Files  map[string]IndexFile
	Fns    []IndexFn
	Groups map[string]surveyGroup
	Tests  []IndexTest // with own. If Listed is false, they are only known once a program of their group ran
	Listed bool
	Notes  []string
	Gaps   []Gap
	Links  func(dir, what string) []string // the packages of the project whose code can run when a program that is built there does, or nil if that can be all. With no dir it is the test program of a group
}
type surveyGroup struct {
	Shared  string          // hash of what all its tests depend on, whatever they reach
	All     string          // the same with every function, for tests of which it isn't known what they reach
	Listing string          // of what tells which tests there are, if not Listed
	Pkgs    map[string]bool // that its program is made of, or nil if nobody can say that
	Plain   bool            // nothing of the language can be replaced in it

	Both [2]string         // Shared without -short, and with it
	Code string            // the part of Shared that is code. With none all of it is in Set
	Set  map[string]string // the rest by name, such as a version or a variable that Go looks at, see setup
}

// checker is a measurer that can tell without running anything whether the tests of groups can be built. It says why not.
type checker interface {
	builds(ix *Index, groups []string, limit time.Duration) map[string]string
}

// measuring is how the tests run.
type measuring struct {
	timeout time.Duration
	work    string // a directory for the program
}

// program runs the tests of a group, each in a process of its own: what one leaves behind can't change what another one reaches.
type program interface {
	start() (measured, []IndexTest, error) // what runs without a test, and the tests if the survey couldn't list them
	run(IndexTest) (measured, error)
	close()
}

// measured is what one process did.
type measured struct {
	told        bool
	result, why string
	ran, maybe  []part // by the functions of the survey. Of the start, maybe is what isn't the same each time
	touch       []int
	reads       []string // see input
	starts      []Start
	open        bool     // of a start: it isn't known what runs after the tests
	blind       bool     // of a start: nor what the program read before them. Of a test: nor what it started
	notes       []string // of a start: what else a reader should know
	gaps        []Gap    // of a start
	took        time.Duration
}

// keys identify functions across changes: by file and name, and by their order if several have the same.
func keys(n int, of func(int) (file, name string, line int)) []string {
	at := make([]int, n)
	for i := range at {
		at[i] = i
	}
	slices.SortStableFunc(at, func(a, b int) int {
		_, _, x := of(a)
		_, _, y := of(b)
		return x - y
	})
	out, had := make([]string, n), map[string]int{}
	for _, i := range at {
		file, name, _ := of(i)
		k := file + "|" + name
		if had[k]++; had[k] > 1 {
			k += "#" + strconv.Itoa(had[k])
		}
		out[i] = k
	}
	return out
}

func (ix *Index) keys() []string {
	return keys(len(ix.Fns), func(i int) (string, string, int) { return ix.Fns[i].File, ix.Fns[i].Name, ix.Fns[i].Line })
}

// compare brings the index to the code as it is now, and says of each test whether that still counts.
func (ix *Index) compare(a adapter) error {
	l, err := a.language()
	if err != nil {
		return err
	}
	var skip *regexp.Regexp
	if ix.Options.Skip != "" {
		if skip, err = regexp.Compile(ix.Options.Skip); err != nil {
			return err
		}
	}
	files, err := l.sources(ix.Dir, skip)
	if err != nil {
		return err
	}
	ix.Lang, ix.Adapter, ix.text, ix.values, ix.code = l.Lang, a.name(), map[string]string{}, map[string]string{}, nil
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(ix.Dir, filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		ix.text[f] = string(b)
	}
	m, ok := a.(measurer)
	if !ok {
		ix.Tool, ix.Files, ix.Fns, ix.Module = "", map[string]IndexFile{}, nil, filepath.Base(ix.Dir)
		for f, s := range ix.text {
			ix.Files[f] = IndexFile{Hash: hash([]byte(s))}
		}
		ix.fromRecordings()
		return ix.place()
	}
	s, err := m.survey(ix)
	if err != nil {
		return err
	}
	ix.take(s)
	return ix.place()
}

// take puts the functions and tests of a survey in the place of the old ones, and keeps what was measured of those that are the same.
func (ix *Index) take(s *survey) {
	old, was := ix.Fns, map[string]int{}
	for i, k := range ix.keys() {
		was[k] = i
	}
	ix.survey, ix.Tool, ix.Module, ix.Files, ix.Fns, ix.Notes = s, s.Tool, s.Module, s.Files, s.Fns, s.Notes
	ix.Gaps = s.Gaps
	now, same := map[int]int{}, map[int]bool{}
	for i, k := range ix.keys() {
		if o, ok := was[k]; ok {
			now[o], same[o] = i, old[o].Hash == s.Fns[i].Hash && len(old[o].Pieces) == len(s.Fns[i].Pieces)
		}
	}
	move := func(l []part) (out []part, was []int, lost bool) {
		for _, p := range l {
			i, ok := now[p[0]]
			switch {
			case !ok:
				lost = true
			case same[p[0]]:
				out = append(out, append(part{i}, p[1:]...))
			default:
				was = append(was, i)
			}
		}
		return
	}
	for name, g := range ix.Groups {
		if _, ok := s.Groups[name]; !ok {
			delete(ix.Groups, name)
			continue
		}
		var a, b []int
		var c, d bool
		g.Start, a, c = move(g.Start)
		if g.Unsure, b, d = move(g.Unsure); a != nil || b != nil || c || d {
			g.Sum = ""
		}
		touch := g.Touch
		g.Touch = nil
		for _, f := range touch {
			if n, ok := now[f]; ok {
				g.Touch = append(g.Touch, n)
			} else {
				g.Sum = ""
			}
		}
	}
	tests := s.Tests
	if !s.Listed {
		for _, t := range ix.Tests {
			if _, ok := s.Files[t.File]; ok {
				tests = append(tests, IndexTest{ID: t.ID, Name: t.Name, Pkg: t.Pkg, File: t.File, Line: t.Line, Group: t.Group})
			}
		}
	}
	known := map[string]IndexTest{}
	for _, t := range ix.Tests {
		known[t.ID] = t
	}
	ix.Tests = tests
	for i := range tests {
		t := &tests[i]
		o, ok := known[t.ID]
		if !ok {
			continue
		}
		t.Last, t.Told, t.Said, t.Date, t.Took, t.With, t.Sum, t.Inputs, t.Starts, t.Blind = o.Last, o.Told, o.Said, o.Date, o.Took, o.With, o.Sum, o.Inputs, o.Starts, o.Blind
		var a, b, c []int
		var x, y bool
		t.Ran, a, x = move(o.Ran)
		t.Maybe, b, y = move(o.Maybe)
		for _, f := range slices.Concat(o.Was, o.Touch) {
			if n, ok := now[f]; !ok {
				x = true
			} else if slices.Contains(o.Touch, f) {
				t.Touch = append(t.Touch, n)
			} else {
				c = append(c, n)
			}
		}
		t.Was = slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, c))))
		if t.Was != nil || b != nil || x || y {
			t.Sum = ""
		}
	}
	ix.judge()
}

// judge says of each test whether what is known of it still counts.
func (ix *Index) judge() {
	keys := ix.keys()
	ix.Unlisted = false
	sums := map[string]string{}
	for name, s := range ix.survey.Groups {
		g := ix.Groups[name]
		if g == nil {
			ix.Unlisted = ix.Unlisted || !ix.survey.Listed
			continue
		}
		ix.Unlisted = ix.Unlisted || g.Listing != s.Listing
		sums[name] = ix.sum(keys, s.Shared, slices.Concat(g.Start, g.Unsure), g.Touch, "", g.Inputs)
	}
	for i := range ix.Tests {
		t := &ix.Tests[i]
		g := ix.Groups[t.Group]
		switch {
		case t.With == "":
			t.State = unrun
		case g == nil || t.Sum == "" || t.With != g.Sum || g.Sum != sums[t.Group] || t.Sum != ix.sumOf(keys, *t):
			t.State = stale
		default:
			t.State = fresh
		}
		// A result is only of the code that the test ran with.
		t.Result, t.Why = "", ""
		if broken := ix.broken(t.Group); broken != "" {
			t.State, t.Why = map[bool]string{true: unrun, false: stale}[t.State == unrun], broken
		} else if t.State == fresh {
			t.Result, t.Why = t.Last, t.Said
		}
	}
	ix.changed()
}

// codeOf is the hash of all code in the program of a group, that of its tests too.
func (ix *Index) codeOf(group string) string {
	l := []string{ix.survey.Groups[group].All}
	for _, t := range ix.Tests {
		if t.Group == group {
			l = append(l, t.ID+" "+t.own)
		}
	}
	return hash([]byte(strings.Join(l, "\n")))
}

// broken says that the tests of a group can't be built or can't run with the code as it is now, or nothing if nobody found that.
func (ix *Index) broken(group string) string {
	if g := ix.Groups[group]; ix.survey == nil || g == nil || g.Why == "" || g.Broke != ix.codeOf(group) {
		return ""
	}
	return "its program can't be built or can't run now"
}

// brokenSays has a sentence for each group with that.
func (ix *Index) brokenSays() (out []string) {
	for _, n := range slices.Sorted(maps.Keys(ix.Groups)) {
		if ix.broken(n) != "" {
			out = append(out, "The tests of "+n+" can't be built or can't run now, so nothing is known of what they do with this code: "+cut(inOneLine(ix.Groups[n].Why), 300))
		}
	}
	return
}

func (ix *Index) sumOf(keys []string, t IndexTest) string {
	s := ix.survey.Groups[t.Group]
	if !t.Told {
		return ix.sum(keys, s.All, nil, nil, t.own, t.Inputs)
	}
	return ix.sum(keys, "", slices.Concat(t.Ran, t.Maybe), t.Touch, t.own, t.Inputs)
}

// sum is the hash of what a test or a group depends on, as it is now.
func (ix *Index) sum(keys []string, shared string, fns []part, more []int, own string, inputs int) string {
	l := []string{}
	add := func(i int) { l = append(l, keys[i]+" "+ix.Fns[i].Hash) }
	for _, p := range fns {
		add(p[0])
	}
	for _, i := range more {
		add(i)
	}
	slices.Sort(l)
	l = append(slices.Compact(l), shared, own)
	if inputs < len(ix.Inputs) {
		for _, n := range ix.Inputs[inputs] {
			l = append(l, n+" "+ix.input(n))
		}
	}
	return hash([]byte(strings.Join(l, "\n")))
}

// input is the hash of something that a test reads: "e NAME" of an environment variable, "s FILE" of what is outside of functions in a
// source file, "f FILE" of a file or the list of a folder, and "x FILE" of what can be asked of it without
// opening it: whether it is there and what it is, and of a file its size and when it was changed, as in Go's own cache of test results.
func (ix *Index) input(n string) string {
	if v, ok := ix.values[n]; ok {
		return v
	}
	kind, name, _ := strings.Cut(n, " ")
	v, p := "none", filepath.Join(ix.Dir, filepath.FromSlash(name))
	switch kind {
	case "e":
		if s, ok := os.LookupEnv(name); ok {
			v = hash([]byte(s))
		}
	case "s":
		v = ix.Files[name].Shared
	case "x":
		if i, err := os.Stat(p); err == nil {
			if v = i.Mode().String(); !i.IsDir() { // a folder changes with all that is put into it, such as what a test writes
				v += fmt.Sprint(" ", i.Size(), " ", i.ModTime().UnixNano())
			}
		}
	case "f":
		i, err := os.Stat(p)
		switch {
		case err != nil:
		case i.IsDir():
			es, _ := os.ReadDir(p)
			l := []string{}
			for _, e := range es {
				l = append(l, e.Name()+" "+e.Type().String())
			}
			v = hash([]byte(strings.Join(l, "\n")))
		case !i.Mode().IsRegular():
			v = "odd"
		case i.Size() > maxInput:
			v = fmt.Sprint(i.Size(), i.ModTime().UnixNano())
		default:
			v = hashFile(p)
		}
	}
	ix.values[n] = v
	return v
}

const maxInput = 32 << 20 // of a file that is read whole to see whether it changed. A larger one counts as changed by its time

// reading gives a list of inputs its number in Inputs.
func (ix *Index) reading(l []string) int {
	slices.Sort(l)
	l = slices.Compact(l)
	for _, n := range l {
		delete(ix.values, n) // the test may have changed it itself
	}
	i := slices.IndexFunc(ix.Inputs, func(x []string) bool { return slices.Equal(x, l) })
	if i < 0 {
		i = len(ix.Inputs)
		ix.Inputs = append(ix.Inputs, l)
	}
	return i
}

// tidy leaves out the inputs that nothing has any more.
func (ix *Index) tidy() {
	at, out := map[int]int{}, [][]string{}
	move := func(i *int) {
		k, ok := at[*i]
		if !ok && *i < len(ix.Inputs) {
			k = len(out)
			at[*i] = k
			out = append(out, ix.Inputs[*i])
		}
		*i = k
	}
	for _, n := range slices.Sorted(maps.Keys(ix.Groups)) {
		if g := ix.Groups[n]; g.Sum != "" {
			move(&g.Inputs)
		} else {
			g.Inputs = 0
		}
	}
	for i := range ix.Tests {
		if t := &ix.Tests[i]; t.Sum != "" {
			move(&t.Inputs)
		} else {
			t.Inputs = 0
		}
	}
	ix.Inputs = out
}

// refresh is what to do when the index is brought up to date.
type refresh struct {
	all, failed bool
	in          func(IndexTest) bool // which tests, or nil for all
	timeout     time.Duration
	workers     int
	say         func(f string, a ...any)
}
type refreshed struct {
	ran        []string // IDs of tests
	kept, left int
}

// refresh runs the tests that have to run again, group by group, and saves after each.
func (ix *Index) refresh(a adapter, o refresh) (n refreshed, err error) {
	m, ok := a.(measurer)
	if !ok {
		return n, fmt.Errorf("which tests reach what isn't known for %s: codetrace can't measure single tests of it yet. Of this language the index only has what recordings show: codetrace index record -run TestName", ix.Lang.Name)
	}
	todo := func(t IndexTest) bool {
		return (o.in == nil || o.in(t)) && (o.all || t.State != fresh || t.Blind || ix.Groups[t.Group] != nil && ix.Groups[t.Group].Blind || o.failed && (!t.Told || t.Result != "passed"))
	}
	names, rest := []string{}, []string{}
	for _, name := range slices.Sorted(maps.Keys(ix.survey.Groups)) {
		g := ix.Groups[name]
		if slices.ContainsFunc(ix.Tests, func(t IndexTest) bool { return t.Group == name && todo(t) }) || !ix.survey.Listed && (g == nil || o.all || g.Listing != ix.survey.Groups[name].Listing) {
			names = append(names, name)
		} else if g != nil && g.Built != ix.codeOf(name) && slices.ContainsFunc(ix.Tests, func(t IndexTest) bool { return t.Group == name && (o.in == nil || o.in(t)) }) {
			rest = append(rest, name)
		}
	}
	if c, ok := a.(checker); ok && len(rest) > 0 { // no test reaches what changed, and still it can be that none can run now
		no := c.builds(ix, rest, o.timeout)
		for _, name := range rest {
			ix.Groups[name].built(ix.codeOf(name), no[name])
			if no[name] != "" {
				o.say("%s: %s\n", name, no[name])
			}
		}
		ix.judge()
	}
	work, err := scratch()
	if err != nil {
		return n, err
	}
	defer wipe(work)
	var mu sync.Mutex // of the index
	var all sync.WaitGroup
	var errs []error
	slots := make(chan struct{}, max(1, o.workers))
	done := map[string]bool{}
	for i, name := range names {
		all.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; all.Done() }()
			mu.Lock()
			stop := errs != nil
			mu.Unlock()
			if stop {
				return
			}
			d := filepath.Join(work, strconv.Itoa(i))
			err := os.Mkdir(d, 0o700)
			if err == nil {
				err = ix.group(&mu, m, name, measuring{o.timeout, d}, todo, done, o.say)
			}
			wipe(d)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ix.Date = time.Now().Format(day)
				err = ix.save()
			}
			if err != nil {
				errs = append(errs, err)
			}
		}()
	}
	all.Wait()
	ix.judge()
	for _, t := range ix.Tests {
		switch {
		case done[t.ID]:
			n.ran = append(n.ran, t.ID)
		case t.State == fresh:
			n.kept++
		default:
			n.left++
		}
	}
	ix.tidy()
	return n, errors.Join(append(errs, ix.save())...)
}

// built notes whether the program of a group could be built and run, with which code.
func (g *TestGroup) built(code, why string) {
	if g.Why, g.Broke, g.Built = why, code, ""; why == "" {
		g.Broke, g.Built = "", code
	}
}

// group runs the tests of one group that need it. Only what it does to the index is locked.
func (ix *Index) group(mu *sync.Mutex, m measurer, name string, how measuring, todo func(IndexTest) bool, done map[string]bool, say func(string, ...any)) error {
	quiet := ix.quiet()             // values can be in what the tests print
	fail := func(err error) error { // its tests can't run, and what is known of them stays as it was
		mu.Lock()
		defer mu.Unlock()
		if ix.Groups[name] == nil {
			ix.Groups[name] = &TestGroup{}
		}
		why := cut(strings.TrimSpace(ends(err.Error())), 2000)
		if quiet {
			why = heldGroup(why)
		}
		ix.Groups[name].built(ix.codeOf(name), why)
		ix.judge()
		say("%s: %s\n", name, ix.Groups[name].Why)
		return nil
	}
	p, err := m.program(ix, name, how)
	if errors.Is(err, errMoving) || errors.Is(err, errLacking) {
		return err
	} else if err != nil {
		return fail(err)
	}
	defer p.close()
	x, tests, err := p.start()
	if errors.Is(err, errLacking) {
		return err
	} else if err != nil {
		return fail(err)
	}
	mu.Lock()
	g := ix.Groups[name]
	if g == nil {
		g = &TestGroup{}
		ix.Groups[name] = g
	}
	keys, s := ix.keys(), ix.survey.Groups[name]
	inputs := ix.reading(x.reads)
	if sum := ix.sum(keys, s.Shared, slices.Concat(x.ran, x.maybe), x.touch, "", inputs); sum != g.Sum { // then all of them run again
		g.Sum = sum
	}
	g.Touch, g.Open, g.Blind, g.Starts = x.touch, x.open, x.blind, x.starts
	g.Start, g.Unsure, g.Inputs, g.Listing, g.Set = x.ran, x.maybe, inputs, s.Listing, s.Set
	g.built("", "")
	if !ix.survey.Listed {
		ix.Notes, ix.Gaps = x.notes, x.gaps
		had := map[string]IndexTest{}
		for _, t := range ix.Tests {
			if t.Group == name {
				had[t.ID] = t
			}
		}
		ix.Tests = slices.DeleteFunc(ix.Tests, func(t IndexTest) bool { return t.Group == name })
		for _, t := range tests {
			if o, ok := had[t.ID]; ok {
				o.Name, o.File, o.Line, o.own = t.Name, t.File, t.Line, t.own
				t = o
			}
			ix.Tests = append(ix.Tests, t)
		}
	}
	g.built(ix.codeOf(name), "") // with the tests that are known now
	ix.judge()
	var list []IndexTest
	for _, t := range ix.Tests {
		if t.Group == name && todo(t) {
			list = append(list, t)
		}
	}
	mu.Unlock()
	saved := time.Now()
	for _, t := range list {
		x, err := p.run(t)
		if err != nil {
			return err
		}
		if quiet {
			x.why = held(x.why)
		}
		mu.Lock()
		i := ix.test(t.ID)
		n := &ix.Tests[i]
		n.Told, n.Last, n.Said, n.Date, n.Took = x.told, x.result, x.why, time.Now().Format(day), int(x.took.Milliseconds())
		n.Ran, n.Maybe, n.Touch, n.Was, n.With, n.Starts = x.ran, x.maybe, x.touch, nil, g.Sum, x.starts
		n.Inputs, n.Blind = ix.reading(x.reads), x.blind
		n.Sum = ix.sumOf(keys, *n)
		n.State, n.Result, n.Why, done[t.ID] = fresh, n.Last, n.Said, true
		if time.Since(saved) > 10*time.Second { // so that little is lost when it's stopped
			err = ix.save()
			saved = time.Now()
		}
		mu.Unlock()
		if err != nil {
			return err
		}
		if !x.told {
			say("%s: %s\n", t.ID, x.why)
		}
	}
	return nil
}

var errMoving = errors.New("the source changed while it was indexed. Run codetrace index again")

// errLacking is for what the project needs and this machine doesn't have. What would be measured without it would be wrong.
var errLacking = errors.New("it can't be indexed here")

func defaultWorkers() int { return runtime.GOMAXPROCS(0) }

// ---- recordings

// callsSum is the hash of what a recording saw. Notes can be added to it later.
func callsSum(t *Trace) string {
	b, err := json.Marshal([]any{t.Root, t.Command, t.Date, t.Fns, t.Nodes, t.Rest, t.Files})
	must(err)
	return hash(b)
}

// keepRecording copies a recording into the folder of the index and takes in what it shows. An earlier one of the same test goes.
// With now it was just made, of the code that the index was compared with.
func (ix *Index) keepRecording(t *Trace, test string, now bool) (int, error) {
	home, err := indexHome(ix.Dir)
	if err == nil {
		_, err = ownFolder(home, "recordings")
	}
	if err != nil {
		return -1, err
	}
	r := t.digest()
	if r.Test = test; test == "" {
		r.Of = ix.partOf(t)
	}
	if i := slices.IndexFunc(ix.Recordings, func(o Recording) bool { return o.Sum == r.Sum && o.Test == test }); !now && i >= 0 {
		o := ix.Recordings[i]
		r.Own, r.With, r.Code, r.Set, r.Reads, r.Cover, r.Start, r.Left = o.Own, o.With, o.Code, o.Set, o.Reads, o.Cover, o.Start, o.Left
	} else if now {
		ix.witness(&r)
	}
	if test != "" {
		if err := ix.setAside(home, test, r, len(t.Notes.Story) > 0); err != nil {
			return -1, err
		}
	}
	r.File = "recordings/" + fileName(cmp.Or(test, t.Title)) + "-" + r.Sum[:8] + ".json"
	b, err := json.Marshal(t)
	if err != nil {
		return -1, err
	}
	if err := replaceFile(filepath.Join(home, filepath.FromSlash(r.File)), string(b)); err != nil {
		return -1, err
	}
	ix.Recordings = slices.DeleteFunc(ix.Recordings, func(o Recording) bool {
		same := o.File == r.File || test != "" && o.Test == test
		if same && o.File != r.File {
			drop(home, o)
		}
		return same
	})
	ix.Recordings = append(ix.Recordings, r)
	if ix.Tool == "" {
		ix.fromRecordings()
	}
	if err := ix.place(); err != nil {
		return -1, err
	}
	return slices.IndexFunc(ix.Recordings, func(o Recording) bool { return o.File == r.File }), ix.save()
}

// witness notes what a recording that was just made can't tell itself: what its test is, what that read, and what it reached by the coverage.
func (ix *Index) witness(r *Recording) {
	r.Left = map[string]string{}
	if l, err := ix.leftBy(r.Skip); err == nil {
		for _, f := range l {
			r.Left[f] = hashFile(filepath.Join(ix.Dir, filepath.FromSlash(f)))
		}
	}
	i := ix.test(cmp.Or(r.Test, r.Of))
	if i < 0 || ix.survey == nil {
		return
	}
	t := ix.Tests[i]
	s := ix.survey.Groups[t.Group]
	r.Own, r.With, r.Code, r.Set = t.own, s.Shared, s.Code, s.Set
	g := ix.Groups[t.Group]
	if !t.Told || t.State != fresh || g == nil {
		return
	}
	r.Reads, r.Cover = map[string]string{}, map[string]string{}
	for _, k := range []int{t.Inputs, g.Inputs} {
		if k < len(ix.Inputs) {
			for _, n := range ix.Inputs[k] {
				delete(ix.values, n) // the test may have changed it itself
				r.Reads[n] = ix.input(n)
			}
		}
	}
	keys := ix.keys()
	for _, p := range slices.Concat(t.Ran, t.Maybe) {
		r.Cover[keys[p[0]]] = ix.Fns[p[0]].Hash
	}
	r.Start = map[string]string{}
	for _, p := range g.Start {
		r.Start[keys[p[0]]] = ix.Fns[p[0]].Hash
	}
}

// leftBy lists the source files that a recording with this option -skip leaves out. All leave out what a program wrote.
func (ix *Index) leftBy(skip string) (out []string, err error) {
	var re *regexp.Regexp
	if skip != "" {
		if re, err = regexp.Compile(skip); err != nil {
			return nil, err
		}
	}
	a, err := pick(ix.Adapter, ix.Dir)
	if err != nil {
		return nil, err
	}
	l, err := a.language()
	if err != nil {
		return nil, err
	}
	files, out, err := l.split(ix.Dir, re)
	if l.ID == "go" { // the index does look at these, so nothing of the language says it
		for _, f := range files {
			if x, err := parser.ParseFile(token.NewFileSet(), filepath.Join(ix.Dir, filepath.FromSlash(f)), nil, parser.PackageClauseOnly|parser.ParseComments); err == nil && ast.IsGenerated(x) {
				out = append(out, f)
			}
		}
	}
	return out, err
}

// digest is what the index keeps of a recording: the functions that were called, and from where.
func (t *Trace) digest() Recording {
	r := Recording{Unsaid: t.Made == nil, Sum: callsSum(t), Title: t.Title, Command: t.Command, Date: t.Date, Git: t.Git, Result: t.Test, Calls: len(t.Nodes), Differs: len(t.Check.Mismatches), Checked: t.Check.checked(), Files: map[string]string{}, Fns: []RecordedFn{}, Edges: []recordedEdge{}}
	for f, s := range t.Files {
		r.Files[f] = hash([]byte(s))
	}
	if t.Made != nil {
		r.Skip, r.Redact = t.Made.Skip, t.Made.Redact
	} else {
		r.Hidden = strings.Contains(jsonText(t.Nodes), redacted)
	}
	names := keys(len(t.Fns), func(i int) (string, string, int) { return t.Fns[i].File, t.Fns[i].Name, t.Fns[i].Line })
	at := map[int]int{}
	fn := func(i int) int {
		if i < 0 {
			return -1
		}
		k, ok := at[i]
		if !ok {
			f := t.Fns[i]
			k = len(r.Fns)
			at[i] = k
			r.Fns = append(r.Fns, RecordedFn{IndexFn: IndexFn{Name: f.Name, Pkg: f.Pkg, File: f.File, Line: f.Line, Body: f.Body, End: f.End, Lit: f.Lit, Of: f.Of}, At: i, Key: names[i], Source: sourceSum(t.Files[f.File], f.Line, f.End), First: -1})
		}
		return k
	}
	type kind struct {
		from, to, line int
		via            string
		start, counted bool
	}
	seen := map[kind]int{}
	edge := func(from, to, line int, via string, start, counted bool, call, n int) {
		k := kind{from, to, line, via, start, counted}
		i, ok := seen[k]
		if !ok {
			i = len(r.Edges)
			seen[k] = i
			r.Edges = append(r.Edges, recordedEdge{From: from, To: to, Call: call, Line: line, Via: via, Go: start, Counted: counted})
		}
		r.Edges[i].N += n
	}
	rest := func(call, up int, rs []Rest) {
		for _, x := range rs {
			from, line := up, x.Line
			if x.By >= 0 {
				from, line = fn(x.By), 0
			}
			to := fn(x.Fn)
			r.Fns[to].Counted += x.N
			edge(from, to, line, "", false, true, call, x.N)
		}
	}
	for i, n := range t.Nodes {
		k := fn(n.Fn)
		if r.Fns[k].Calls++; r.Fns[k].First < 0 {
			r.Fns[k].First = i
		}
		switch {
		case n.Bg: // it was placed by time, so nothing shows who called it
		case n.Up < 0:
			edge(-1, k, 0, n.Via, n.Go, false, i, 1)
		default:
			edge(fn(t.Nodes[n.Up].Fn), k, n.Line, n.Via, n.Go, false, i, 1)
		}
		rest(i, k, n.Rest)
	}
	rest(-1, -1, t.Rest)
	if r.Flows = t.flows(fn); r.Flows == nil {
		r.Flows = []recordedFlow{}
	}
	r.Below = t.below(fn, len(r.Fns))
	return r
}

// place finds the functions of the recordings among those of the code as it is now.
func (ix *Index) place() error {
	at := map[string]int{}
	ix.keyed = ix.keys()
	for i, k := range ix.keyed {
		at[k] = i
	}
	home, err := indexHome(ix.Dir)
	if err != nil {
		return err
	}
	ix.Recordings = slices.DeleteFunc(ix.Recordings, func(r Recording) bool { return !hasRecording(home, r) })
	for i := range ix.Recordings {
		r := &ix.Recordings[i]
		r.at, r.Lost, r.Changed = make([]int, len(r.Fns)), 0, nil
		for k, f := range r.Fns {
			n, ok := at[f.Key]
			if !ok {
				n = -1
				r.Lost++
			}
			r.at[k] = n
		}
		r.Since = Since{Unread: r.Reads == nil}
		if t := ix.test(cmp.Or(r.Test, r.Of)); t >= 0 && r.With != "" && ix.survey != nil {
			s := ix.survey.Groups[ix.Tests[t].Group]
			r.Since.Known, r.Since.Test, r.Since.With = true, r.Own != ix.Tests[t].own, !slices.Contains(s.Both[:], r.With)
			r.Since.Short = r.With == s.Both[1] && r.With != s.Both[0]
			if r.Since.With && r.Set != nil {
				r.Since.Set = setupDiffers(r.Set, s.Set)
				r.Since.Rest = r.Code != s.Code || r.Since.Set == nil
			}
		}
		ix.since(r, at)
		for _, f := range slices.Sorted(maps.Keys(r.Files)) {
			s, ok := ix.text[f]
			if !ok { // gone, or only left out of the index
				b, err := os.ReadFile(filepath.Join(ix.Dir, filepath.FromSlash(f)))
				s, ok = string(b), err == nil && filepath.IsLocal(filepath.FromSlash(f))
			}
			if !ok || hash([]byte(s)) != r.Files[f] {
				r.Changed = append(r.Changed, f)
			}
		}
	}
	ix.ages()
	ix.changed()
	return nil
}

// fromRecordings lists the functions that recordings have called, for a language of which nothing else tells. One whose lines aren't as
// they were recorded is Old: nobody knows where it is now.
func (ix *Index) fromRecordings() {
	ix.Fns = nil
	at := map[string]int{}
	for i := range ix.Recordings {
		r := &ix.Recordings[i]
		for k := range r.Fns {
			key, f := r.Fns[k].Key, r.Fns[k].IndexFn
			f.Old = r.Fns[k].Source != sourceSum(ix.text[f.File], f.Line, f.End)
			if n, ok := at[key]; !ok {
				at[key] = len(ix.Fns)
				ix.Fns = append(ix.Fns, f)
			} else if ix.Fns[n].Old && !f.Old {
				ix.Fns[n] = f
			}
		}
	}
}

// partOf is the test that a recording is a part of, as one of a subtest.
func (ix *Index) partOf(t *Trace) string {
	m := goCommand.FindStringSubmatch(t.Command)
	if m == nil || ix.Lang.ID != "go" {
		return ""
	}
	run, _, part := strings.Cut(m[1], "/")
	if !part {
		return ""
	}
	return ix.testOf(run, m[2])
}

// testOf finds the one test that a command ran, or nothing if it can have been several or another one.
func (ix *Index) testOf(run, pkg string) string {
	if ix.Lang.ID != "go" {
		if i := slices.IndexFunc(ix.Tests, func(t IndexTest) bool { return t.Name == run && (pkg == "" || pkg == t.Pkg) }); i >= 0 {
			return ix.Tests[i].ID
		}
		if ix.Tool == "" { // nobody lists its tests, so it is as the user said it
			return strings.TrimSpace(run + " " + pkg)
		}
		return ""
	}
	if strings.Contains(run, "/") { // a part of a test
		return ""
	}
	re, err := regexp.Compile(run)
	if err != nil {
		return ""
	}
	found := ""
	for _, t := range ix.Tests {
		if !re.MatchString(t.Name) || pkg != "" && pkg != "./..." && filepath.ToSlash(filepath.Clean(pkg)) != strings.TrimPrefix(t.Pkg, "./") && pkg != t.Group {
			continue
		}
		if found != "" || ix.Unlisted {
			return ""
		}
		found = t.ID
	}
	return found
}
