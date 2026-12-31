package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What a branch changes in behaviour. Both ends are copied, each gets an index of its own, a few tests that ran changed lines are recorded
// on both, and what is stable on each side and different between them is a difference. All else is named for what it is.

func now() string { return time.Now().Format(day) }

const changesVersion = 1 // of the file

// Changes is the file. All in it was worked out by codetrace, but for the words, which are checked against the recordings.
type Changes struct {
	Changes int           `json:"changes"` // first in the file, so that serve knows it
	Title   string        `json:"title"`
	Root    string        `json:"root"`
	Path    string        `json:"path,omitempty"` // of the file, for the page
	Date    string        `json:"date"`
	Base    Side          `json:"base"`
	Head    Side          `json:"head"`
	Lang    Lang          `json:"lang"`
	Adapter string        `json:"adapter"`
	Options ChangeOptions `json:"options"`
	Warn    []string      `json:"warn,omitempty"` // what can make all of this wrong
	How     []string      `json:"how"`            // how the tests were chosen
	Count   LineCount     `json:"count"`
	Fns     []ChangedFn   `json:"fns"`
	Outside []ChangedPart `json:"outside"`           // code that isn't in a function
	Further []ChangedFn   `json:"further"`           // functions that didn't change and do something else now
	Beyond  int           `json:"beyond,omitempty"`  // more of them than are listed
	Renamed []ChangedFn   `json:"renamed,omitempty"` // with the same code, under another name or in another file
	Files   []ChangedFile `json:"files"`             // that aren't code of the module
	Tests   []ChangedTest `json:"tests"`             // that were recorded
	News    []TestNews    `json:"news"`              // tests that are new, gone, or say something else now
	Notes   []string      `json:"notes"`
	Summary *Word         `json:"summary,omitempty"`
	Here    bool          `json:"here,omitempty"`   // for the page: this machine made it. No file is believed that
	Packed  []byte        `json:"packed,omitempty"` // the recordings

	before, after []*Trace // by test, or nil
}

// ChangeOptions are how it was made.
type ChangeOptions struct {
	Run     string        `json:"run,omitempty"`
	Pkg     string        `json:"pkg,omitempty"`
	Tests   int           `json:"tests"` // at most
	Times   int           `json:"times"`
	Skip    string        `json:"skip,omitempty"`
	Short   bool          `json:"short,omitempty"`
	Redact  string        `json:"redact,omitempty"`
	Hides   []string      `json:"hides,omitempty"` // Redact, if it is several put together
	With    string        `json:"with,omitempty"`
	Env     string        `json:"env,omitempty"`
	Timeout time.Duration `json:"timeout,omitempty"`
}

// LineCount counts the changed lines with code in functions, those that are gone and those that are new.
type LineCount struct {
	All      int `json:"all"`
	Recorded int `json:"recorded"` // ran in a test that was recorded
	Tested   int `json:"tested"`   // ran only in others
	Start    int `json:"start"`    // only run before or after the tests
	Unrun    int `json:"unrun"`    // no test ran them
	Unknown  int `json:"unknown"`
}

func (n LineCount) String() string {
	l := []string{}
	for _, x := range []struct {
		n int
		s string
	}{{n.Recorded, "ran in the recorded tests"}, {n.Tested, "ran only in other tests"}, {n.Start, "run only before or after the tests"}, {n.Unrun, "ran in no test"}, {n.Unknown, "unknown"}} {
		if x.n > 0 {
			l = append(l, fmt.Sprintf("%d %s", x.n, x.s))
		}
	}
	if n.All == 0 {
		return "no changed line of code in a function"
	}
	return fmt.Sprintf("%s of code in functions: %s", count(n.All, "changed line", "changed lines"), strings.Join(l, ", "))
}

// ChangedLine is a line of a diff. Those that are new or gone tell whether a test ran them, on the side that has them.
type ChangedLine struct {
	DiffLine
	Ran string `json:"ran,omitempty"` // recorded, tested, start, unrun or unknown. Nothing if there is no code on it
	Why string `json:"why,omitempty"` // what is missing for unknown
}

// The states of a changed function, besides differs, varies and unknown.
const (
	sameSeen   = "same"       // no difference was seen, which doesn't mean that there is none
	notRun     = "unrun"      // no test runs it, on either side
	unrecorded = "unrecorded" // only tests that weren't recorded run it
	isNew      = "new"
	isGone     = "gone"
)

type ChangedFn struct {
	Name   string        `json:"name"`
	File   string        `json:"file"`
	Line   int           `json:"line"` // after, or before if it's gone
	Was    string        `json:"was,omitempty"`
	WasIn  string        `json:"wasIn,omitempty"`
	WasAt  int           `json:"wasAt,omitempty"`
	How    string        `json:"how,omitempty"`  // how it was found under another name or in another place
	Open   string        `json:"open,omitempty"` // why it wasn't matched, though it may be the same as another one
	State  string        `json:"state"`
	Says   string        `json:"says"` // the state in a sentence
	Lines  []ChangedLine `json:"lines,omitempty"`
	Diffs  []Diff        `json:"diffs,omitempty"`
	Others int           `json:"others,omitempty"` // more diffs than are listed
	More   []string      `json:"more,omitempty"`   // what else a reader must know
	Calls  [2]int        `json:"calls"`
	First  *Diff         `json:"first,omitempty"` // a call to look at
	Tests  []string      `json:"tests,omitempty"` // that run it and weren't recorded
	Note   *Word         `json:"note,omitempty"`

	pair   int
	all    []DiffLine // the whole function, where Lines leaves out what is far from any change
	broken bool       // the other side's file can't be read, so State and Says hold already
}

// ChangedPart is changed code outside of functions, and who may use what is declared there.
type ChangedPart struct {
	File  string        `json:"file"`
	Lines []ChangedLine `json:"lines"`
	Names []string      `json:"names,omitempty"`
	Used  []string      `json:"used,omitempty"` // functions with such a name in them
}
type ChangedFile struct {
	File  string   `json:"file"`
	Is    string   `json:"is"` // new, gone, changed or renamed
	Was   string   `json:"was,omitempty"`
	Kind  string   `json:"kind"` // test, source or other
	Why   string   `json:"why,omitempty"`
	Tests []string `json:"tests,omitempty"` // that read it
}

// ChangedTest is a test that was recorded.
type ChangedTest struct {
	ID      string    `json:"id"`
	Was     string    `json:"was,omitempty"`
	Why     string    `json:"why"`            // it was chosen
	Command string    `json:"command"`        // that recorded it
	Said    [2]string `json:"said"`           // what told makes of it, before and after
	Failed  [2]string `json:"failed"`         // what it said then
	Missing [2]string `json:"missing"`        // why there is no recording of a side
	Changed string    `json:"changed"`        // whether its own code changed
	Laid    []string  `json:"laid,omitempty"` // files of the head that were laid over the base for it
	Calls   [2]int    `json:"calls"`
	Checks  [2]string `json:"checks"`
	Has     [2]bool   `json:"has"`             // a recording of each side
	Runs    int       `json:"runs,omitempty"`  // how often it was recorded on each side
	Diffs   []Diff    `json:"diffs,omitempty"` // in what the test itself calls
	To      []int     `json:"to,omitempty"`    // for each call before, the same one after, or -1

	run, pkg [2]string
	at       [2]int // in the index of each side, or -1
}
type TestNews struct {
	ID   string `json:"id"`
	Is   string `json:"is"` // new, gone, fails, passes or other
	Says string `json:"says"`
}

// Word is what somebody wrote, with the evidence that it was checked against.
type Word struct {
	Test int `json:"test"` // the evidence is about its recordings. It counts from 1, as in -t
	Note
}

// workshop is where both sides are run.
type workshop struct {
	*Changes
	home     string      // of all this, in the cache
	held     os.FileInfo // it, see still
	copy     string      // where a side stands. It is the same for both, so that paths in builds are, too
	temp     string
	sides    [2]*oneEnd
	a        adapter
	lang     Language
	pairs    []fnPair
	moved    map[string]string // files, from before to after
	keys     [2]map[string]string
	measured bool
	users    map[int]bool      // pairs of functions that name something that changed outside of functions
	data     map[string]string // changed files of the module that aren't source, and what became of them
	builds   []string          // changed files that decide what is built
	rebuilt  map[string]bool   // groups whose tests can differ for that
	pick     *picking
	made     map[string]any // see readied
	say      func(string, ...any)
}

// oneEnd is one side while it is worked on.
type oneEnd struct {
	Side
	s    *snapshot
	subs map[string]string
	ix   *Index
	code *codeSide
}

var sideNames = [2]string{"base", "head"}

func (w *workshop) dir() string { return filepath.Join(w.copy, w.sides[1].s.rel) }

// stand puts a side into the copy, or what is like it.
func (w *workshop) stand(s *snapshot, over []Change) error {
	if err := s.fresh(w.copy, over); err != nil {
		return err
	}
	if err := os.MkdirAll(w.dir(), 0o700); err != nil {
		return err
	}
	if err := wipe(w.temp); err != nil {
		return err
	}
	return os.Mkdir(w.temp, 0o700)
}

// compareEnds does all of it. The first of ends is the base.
func compareEnds(c *Changes, ends [2]*oneEnd, a adapter, say func(string, ...any)) (err error) {
	w := &workshop{Changes: c, a: a, say: say, users: map[int]bool{}, sides: ends, made: map[string]any{}}
	if w.lang, err = a.language(); err != nil {
		return err
	}
	c.Lang = w.lang.Lang
	for i, e := range ends {
		if err := e.s.outside(); err != nil {
			return err
		}
		for _, n := range e.s.notes {
			c.Notes = append(c.Notes, fmt.Sprintf("The %s: %s", sideNames[i], n))
		}
		if e.s.left != nil {
			c.Notes = append(c.Notes, fmt.Sprintf("In the %s, links that lead out of the repository, or nowhere, are missing: %s", sideNames[i], listed(e.s.left)))
		}
	}
	unlock, err := w.open()
	if err != nil {
		return err
	}
	defer unlock()
	defer wipe(w.copy)
	defer wipe(w.temp)
	_, unset, undo := confine(w.temp, c.Options.Env)
	defer undo()
	hint = "This was a run in a copy of " + ends[1].s.top + ". It has no .git and no files that git ignores: -with NAME copies those that a build needs."
	if len(unset) > 0 {
		hint += fmt.Sprintf("\n%d environment variables weren't passed on, -env NAME does it.", len(unset))
	}
	defer func() { hint = "" }()
	if err := w.read(); err != nil {
		return err
	}
	if w.measured {
		if err := w.index(); err != nil {
			return err
		}
		w.match()
		w.diff()
		if err := w.choose(); err != nil {
			return err
		}
	} else if o := c.Options; o.Run == "" {
		return fmt.Errorf("which tests run the changed lines isn't known for %s: codetrace can't measure single tests of it. Name one with -run", w.lang.Name)
	} else {
		w.How = append(w.How, "The test was named with -run. Which other tests run the changed lines isn't known for "+w.lang.Name+".")
		c.Tests = append(c.Tests, ChangedTest{ID: strings.TrimSpace(o.Run + " " + o.Pkg), Why: "it was named with -run", run: [2]string{o.Run, o.Run}, pkg: [2]string{o.Pkg, o.Pkg}, at: [2]int{-1, -1}})
	}
	as, bs, err := w.record()
	if err != nil {
		return err
	}
	if !w.measured {
		for i, ts := range [][][]*Trace{as, bs} {
			ends[i].code = newCode(ends[i].ix.text, fnsOf(ts), w.lang.Lang)
		}
		w.match()
		w.diff()
	}
	if err := w.confirm(as, bs); err != nil {
		return err
	}
	w.judge(as, bs)
	w.others()
	for i, e := range ends {
		if x := e.s.touched(e.s.base, nil); x != nil {
			return fmt.Errorf("the first copy of the %s changed while tests ran, so they found a way to it: %s", sideNames[i], listed(x))
		}
	}
	for _, name := range unset {
		if name != "_" && slices.ContainsFunc(slices.Collect(maps.Values(ends[1].code.text)), func(s string) bool { return strings.Contains(s, `"`+name+`"`) }) {
			c.Notes = append(c.Notes, name+" is in the code and set here, but wasn't passed on. -env "+name+" does it")
		}
	}
	return nil
}

// open finds the place for the copy, which stays the same from time to time, so that what was built and measured counts again.
func (w *workshop) open() (unlock func(), err error) {
	if w.home, err = changesHome(w.Root); err != nil {
		return nil, err
	}
	dir := filepath.Dir(w.home)
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return nil, err
	}
	for range 100 { // clean can take it away while this one waits
		for _, d := range []string{dir, w.home} {
			if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, err
			}
			if !realFolder(d) {
				return nil, fmt.Errorf("%s has to be a folder, and not a link to one, as codetrace changes keeps there what it measured", d)
			}
		}
		if unlock, err = lock(filepath.Join(w.home, "copy")); !errors.Is(err, fs.ErrNotExist) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	if !marked(w.home) {
		if l, err := os.ReadDir(w.home); err != nil || slices.ContainsFunc(l, func(e fs.DirEntry) bool { return e.Name() != "copy.lock" }) {
			unlock()
			return nil, fmt.Errorf("%s isn't a folder of codetrace changes, as it has no file %s with what that writes. Move it away, or name a file in another folder with CODETRACE_CACHE", w.home, changesMarker)
		}
		if err := os.WriteFile(filepath.Join(w.home, changesMarker), []byte(changesMarks), 0o600); err != nil {
			unlock()
			return nil, err
		}
	}
	if w.held, err = os.Lstat(w.home); err != nil {
		unlock()
		return nil, err
	}
	if w.home, err = filepath.EvalSymlinks(w.home); err != nil {
		unlock()
		return nil, err
	}
	w.copy, w.temp = filepath.Join(w.home, "copy"), filepath.Join(w.home, "tmp")
	now := time.Now()
	os.Chtimes(w.home, now, now)
	forget(dir)
	left.Lock()
	left.dirs = append(left.dirs, w.copy, w.temp)
	left.Unlock()
	return unlock, nil
}

// still makes sure that nobody took the folder away while this runs. What a test does without its files says nothing about the code.
func (w *workshop) still() error {
	if i, err := os.Lstat(w.home); err != nil || !os.SameFile(i, w.held) || !marked(w.home) {
		return fmt.Errorf("%s was removed while codetrace changes was at work there, so what it saw can't be trusted. Run it again", w.home)
	}
	return nil
}

// read reads the code of both sides, and what is known of it from the time before.
func (w *workshop) read() error {
	_, w.measured = w.a.(measurer)
	theirs, _ := loadIndex(w.Root)
	for i, e := range w.sides {
		if err := w.stand(e.s, nil); err != nil {
			return err
		}
		ix := &Index{}
		b, err := os.ReadFile(filepath.Join(w.home, sideNames[i]+".json"))
		if err != nil || json.Unmarshal(b, ix) != nil || ix.Version != indexVersion || ix.Adapter != w.a.name() {
			ix = &Index{Version: indexVersion}
			if theirs != nil && theirs.Adapter == w.a.name() { // the user's own index has measured most of it, and stays as it is
				b, err := json.Marshal(theirs)
				if err == nil {
					err = json.Unmarshal(b, ix)
				}
				if err != nil {
					return err
				}
			}
		}
		ix.Dir, ix.of, ix.top, ix.Recordings, ix.Notes = w.dir(), w.Root, w.copy, nil, nil
		if ix.Groups == nil {
			ix.Groups = map[string]*TestGroup{}
		}
		for k := range ix.Tests { // one that was stopped can come to its end if it may take another time
			if t := &ix.Tests[k]; !t.Told && (t.Said == "" || strings.Contains(t.Said, ", the time limit")) && !strings.Contains(t.Said, "stopped after "+brisk(w.Options.Timeout)+", ") {
				t.With = ""
			}
		}
		ix.Options.Skip, ix.Options.Short = w.Options.Skip, w.Options.Short
		e.ix = ix
		at := filepath.ToSlash(e.s.rel) + "/"
		if !slices.ContainsFunc(slices.Collect(maps.Keys(e.s.files)), func(f string) bool { return at == "./" || strings.HasPrefix(f, at) }) {
			if i == 1 {
				return fmt.Errorf("the head doesn't have %s", w.Root)
			}
			w.Notes = append(w.Notes, "The base doesn't have this module, so all of it is new.")
			ix.text, ix.Files, ix.Fns, ix.Tests, ix.survey = map[string]string{}, map[string]IndexFile{}, nil, nil, &survey{Groups: map[string]surveyGroup{}, Listed: true}
		} else if err := ix.compare(w.a); err != nil {
			return fmt.Errorf("the %s: %w", sideNames[i], err)
		}
		e.code = newCode(ix.text, ix.Fns, w.lang.Lang)
	}
	return nil
}

// index brings both sides up to date, as far as the change can have to do with it.
func (w *workshop) index() error {
	unread := map[string]bool{} // packages of which nobody knows what their tests read
	groups := map[string]bool{} // whether something in its program changed
	for i := range w.sides {
		for g, x := range w.sides[i].ix.survey.Groups {
			y, ok := w.sides[1-i].ix.survey.Groups[g]
			groups[g] = !ok || x.All != y.All
		}
	}
	w.data, w.builds = w.changedData(), w.changedBuilds()
	if w.builds != nil { // they decide on versions and the like, which are in Shared
		w.rebuilt = map[string]bool{}
		for i := range w.sides {
			for g, x := range w.sides[i].ix.survey.Groups {
				if y, ok := w.sides[1-i].ix.survey.Groups[g]; !ok || x.Shared != y.Shared {
					groups[g], w.rebuilt[g] = true, true
				}
			}
		}
	}
	for f := range w.data {
		w.near(f, groups)
	}
	for i, e := range w.sides {
		ix := e.ix
		if len(ix.text) == 0 {
			continue
		}
		if err := w.stand(e.s, nil); err != nil {
			return err
		}
		built := 0
		for _, on := range groups {
			if on {
				built++
			}
		}
		w.say("%s: building the tests of %s that the change can have to do with, and running those that aren't known, to see which lines each reaches\n", sideNames[i], count(built, "package", "packages"))
		began := time.Now()
		n, err := ix.refresh(w.a, refresh{in: func(t IndexTest) bool { return groups[t.Group] }, timeout: w.Options.Timeout, workers: defaultWorkers(), say: func(f string, a ...any) {
			if w.Options.Redact == "" { // it can have values
				w.say("  "+f, a...)
			}
		}})
		if home, no := indexHome(ix.Dir); no == nil {
			removeIndex(home)
		}
		if no := w.still(); no != nil {
			return no
		}
		if err != nil {
			return fmt.Errorf("the %s: %w", sideNames[i], err)
		}
		w.say("  %s run in %s, the others are known from before\n", count(len(n.ran), "test", "tests"), time.Since(began).Round(time.Second/10))
		if err := w.keep(ix, filepath.Join(w.home, sideNames[i]+".json")); err != nil {
			return err
		}
		for _, t := range ix.Tests {
			if !groups[t.Group] && !t.Told && w.data != nil {
				unread[t.Group] = true
			}
		}
		// Those that can't run a changed line would only make it look unknown.
		ix.Tests = slices.DeleteFunc(ix.Tests, func(t IndexTest) bool { return !groups[t.Group] })
		for g := range ix.survey.Groups {
			if !groups[g] {
				delete(ix.survey.Groups, g)
				delete(ix.Groups, g)
			}
		}
		ix.judge()
		if x := e.s.touched(w.copy, nil); x != nil {
			w.Notes = append(w.Notes, fmt.Sprintf("Tests of the %s write to files of the code (%s), so what others reached after them may not be what the code itself makes them reach.", sideNames[i], listed(x)))
		}
		for _, g := range slices.Sorted(maps.Keys(ix.Groups)) {
			if x := ix.Groups[g]; ix.broken(g) != "" {
				w.Warn = append(w.Warn, fmt.Sprintf("In the %s, the tests of %s can't run%s", sideNames[i], g, w.hush(": "+cut(inOneLine(x.Why), 400))))
			}
		}
		for _, s := range ix.notes() {
			w.Notes = append(w.Notes, fmt.Sprintf("The %s: %s", sideNames[i], s))
		}
	}
	quiet := 0
	for _, changed := range groups {
		if !changed {
			quiet++
		}
	}
	if quiet > 0 {
		w.How = append(w.How, fmt.Sprintf("The tests of %s weren't asked: none of the changed code is in their programs.", count(quiet, "package", "packages")))
		if len(unread) > 0 {
			w.How = append(w.How, fmt.Sprintf("Of %s of them it isn't known whether their tests read a changed file that isn't code. codetrace index finds it out.", count(len(unread), "package", "packages")))
		}
	}
	return nil
}

// hush leaves out what can have values that are to be redacted.
func (w *workshop) hush(s string) string {
	if w.Options.Redact != "" {
		return ""
	}
	return s
}

func fnsOf(all [][]*Trace) (out []IndexFn) {
	had := map[string]bool{}
	for _, ts := range all {
		for _, t := range ts {
			for _, f := range t.Fns {
				if k := fnKey(f.File, f.Line, f.Name); !had[k] {
					had[k] = true
					out = append(out, IndexFn{Name: f.Name, Pkg: f.Pkg, File: f.File, Line: f.Line, Body: f.Body, End: f.End, Lit: f.Lit, Of: f.Of})
				}
			}
		}
	}
	return
}

func fnKey(file string, line int, name string) string {
	return fmt.Sprintf("%s|%d|%s", file, line, name)
}

// match pairs files and functions.
func (w *workshop) match() {
	a, b := w.sides[0].code, w.sides[1].code
	w.moved = movedFiles(a.text, b.text)
	w.pairs = matchFns(a, b, w.moved)
	w.keys = [2]map[string]string{{}, {}}
	for n, p := range w.pairs {
		k := fmt.Sprint("p", n)
		if p.a < 0 {
			k = fmt.Sprint("b", n)
		} else if p.b < 0 {
			k = fmt.Sprint("a", n)
		}
		if p.a >= 0 {
			f := a.fns[p.a]
			w.keys[0][fnKey(f.File, f.Line, f.Name)] = k
		}
		if p.b >= 0 {
			f := b.fns[p.b]
			w.keys[1][fnKey(f.File, f.Line, f.Name)] = k
		}
	}
}

func (w *workshop) key(side int) func(*Trace, int) string {
	return func(t *Trace, i int) string {
		f := t.Fns[i]
		return cmp.Or(w.keys[side][fnKey(f.File, f.Line, f.Name)], "?"+f.Pkg+"|"+f.Name)
	}
}

// outer is the named function that a function without a name is in, or itself.
func (c *codeSide) outer(i int) int {
	if !c.fns[i].Lit {
		return i
	}
	best := i
	for k, g := range c.fns {
		if f := c.fns[i]; !g.Lit && g.File == f.File && g.Line <= f.Line && f.End <= g.End && (best == i || g.Line > c.fns[best].Line) {
			best = k
		}
	}
	return best
}

func (w *workshop) named(side, fn int) string {
	f := w.sides[side].code.fns[fn]
	return (&Trace{Lang: w.lang.Lang}).fname(Fn{Pkg: f.Pkg, Name: f.Name})
}

// part is the source of a function.
func (c *codeSide) part(i int) string {
	l := c.lines(c.fns[i].File)
	return strings.Join(l[c.fns[i].Line-1:min(c.fns[i].End, len(l))], "\n")
}

// diff lists the changed functions with their lines, and the changed code around them.
func (w *workshop) diff() {
	a, b := w.sides[0].code, w.sides[1].code
	for n, p := range w.pairs {
		if p.b >= 0 && b.outer(p.b) != p.b || p.b < 0 && a.outer(p.a) != p.a {
			continue // it is shown in the function around it
		}
		f := ChangedFn{pair: n, How: p.how, Open: p.open}
		if p.b >= 0 {
			g := b.fns[p.b]
			f.Name, f.File, f.Line = w.named(1, p.b), g.File, g.Line
		}
		if p.a >= 0 {
			g := a.fns[p.a]
			if p.b < 0 {
				f.Name, f.File, f.Line = w.named(0, p.a), g.File, g.Line
			} else {
				if f.WasAt = g.Line; g.File != f.File {
					f.WasIn = g.File
				}
				if x := w.named(0, p.a); x != f.Name {
					f.Was = x
				}
			}
		}
		if w.lang.tests(f.File) {
			continue
		}
		if p.same {
			if f.Was != "" || f.WasIn != "" {
				f.State, f.Says = sameSeen, "its code is the same"
				w.Renamed = append(w.Renamed, f)
			}
			continue
		}
		var ls []DiffLine
		switch {
		case p.a < 0 && w.unreadable(0, w.wasIn(f.File)) != "":
			f.broken, f.State, f.Says = true, unknown, "It isn't known whether it is new: at the base its file can't be read."
		case p.b < 0 && w.unreadable(1, cmp.Or(w.moved[f.File], f.File)) != "":
			f.broken, f.State, f.Says = true, unknown, "It isn't known whether it is still there: in the head its file can't be read."
		case p.a < 0:
			f.State, ls = isNew, align("", b.part(p.b), true)
		case p.b < 0:
			f.State, ls = isGone, allGone(a.part(p.a))
		default:
			f.all = align(a.part(p.a), b.part(p.b), false)
			ls = near(f.all)
			for i := range f.all {
				if f.all[i].Op != "-" {
					f.all[i].N += b.fns[p.b].Line - 1
				}
			}
		}
		for _, d := range ls {
			if d.Op == "-" {
				d.N += a.fns[p.a].Line - 1
				f.Lines = append(f.Lines, w.line(0, a.fns[p.a].File, d))
			} else {
				d.N += b.fns[p.b].Line - 1
				f.Lines = append(f.Lines, w.line(1, b.fns[p.b].File, d))
			}
		}
		w.Fns = append(w.Fns, f)
	}
	for side, e := range w.sides {
		for _, f := range slices.Sorted(maps.Keys(e.code.text)) {
			if why := w.unreadable(side, f); why != "" && e.code.text[f] != w.sides[1-side].code.text[f] {
				w.Warn = append(w.Warn, fmt.Sprintf("In the %s, %s can't be read, so nothing is known of its functions: %s", sideNames[side], f, why))
			}
		}
	}
	slices.SortStableFunc(w.Fns, func(f, g ChangedFn) int { return cmp.Or(cmp.Compare(f.File, g.File), f.Line-g.Line) })
	w.around()
}

func allGone(src string) (ls []DiffLine) {
	for k, s := range strings.Split(strings.TrimSuffix(src, "\n"), "\n") {
		ls = append(ls, DiffLine{"-", k + 1, s})
	}
	return
}

// line says of a changed line which test ran it.
func (w *workshop) line(side int, file string, d DiffLine) ChangedLine {
	l := ChangedLine{DiffLine: d}
	if d.Op == "" {
		return l
	}
	if bare := w.sides[side].code.bare(file); d.N > len(bare) || nothing.MatchString(bare[d.N-1]) {
		return l
	}
	if !w.measured {
		l.Ran, l.Why = unknown, "which tests run a line isn't known for "+w.lang.Name
		return l
	}
	switch r := w.sides[side].ix.line(file, d.N); r.State {
	case reached:
		l.Ran = "tested"
	case atStart:
		l.Ran = "start"
	case unreached:
		l.Ran, l.Why = notRun, r.Why
	case noCode:
	default:
		l.Ran, l.Why = unknown, r.Why
	}
	return l
}

// around finds changed code that is in no function, and the functions that name what is declared there.
func (w *workshop) around() {
	a, b := w.sides[0].code, w.sides[1].code
	in := func(c *codeSide, file string, line int) bool {
		return slices.ContainsFunc(c.fns, func(f IndexFn) bool { return f.File == file && f.Line <= line && line <= f.End })
	}
	type both struct{ a, b string }
	var files []both
	back := map[string]string{}
	for f, g := range w.moved {
		back[g] = f
	}
	for _, f := range slices.Sorted(maps.Keys(b.text)) {
		files = append(files, both{cmp.Or(back[f], f), f})
	}
	for _, f := range slices.Sorted(maps.Keys(a.text)) {
		if _, ok := b.text[f]; !ok && w.moved[f] == "" {
			files = append(files, both{f, f})
		}
	}
	for _, f := range files {
		x, old := a.text[f.a]
		y, now := b.text[f.b]
		if x == y && old == now || w.lang.tests(f.b) {
			continue
		}
		var ls []DiffLine
		if now {
			ls = near(align(x, y, !old))
		} else {
			ls = allGone(x)
		}
		p := ChangedPart{File: f.b}
		var at, code []int // where in the diff each line is, and where there is code that changed
		for k, d := range ls {
			c, name := b, f.b
			if d.Op == "-" {
				c, name = a, f.a
			}
			if in(c, name, d.N) {
				continue
			}
			l := ChangedLine{DiffLine: d}
			if bare := c.bare(name); d.Op != "" && d.N <= len(bare) && !nothing.MatchString(bare[d.N-1]) {
				declares(bare[d.N-1], w.lang.Syntax[strings.TrimPrefix(filepath.Ext(name), ".")].Keywords, &p.Names)
				code = append(code, k)
				l.Ran, l.Why = unknown, "it isn't in a function, and only those are counted"
			}
			p.Lines, at = append(p.Lines, l), append(at, k)
		}
		if code == nil {
			continue
		}
		var close []ChangedLine // the blank lines between functions elsewhere say nothing
		for i, l := range p.Lines {
			if slices.ContainsFunc(code, func(k int) bool { return max(k-at[i], at[i]-k) <= 3 }) {
				close = append(close, l)
			}
		}
		p.Lines = close
		p.Used = w.usersOf(p.Names, f.b)
		w.Outside = append(w.Outside, p)
	}
	for f := range w.data { // what is built into a program is read by who names the variable
		if names, in := w.embeds(f); names != nil {
			if used := w.usersOf(names, in); used != nil {
				w.data[f] = "it is built into " + listed(names) + ", which is named in " + listed(used)
			} else {
				w.data[f] = "it is built into " + listed(names)
			}
		}
	}
}

// usersOf finds the functions that name something that is declared in a file, and marks them.
func (w *workshop) usersOf(names []string, file string) (used []string) {
	for n, q := range w.pairs {
		side, i := q.last()
		c := w.sides[side].code
		g := c.fns[i]
		if c.outer(i) != i || w.lang.tests(g.File) {
			continue
		}
		words := c.own(i)
		if slices.ContainsFunc(names, func(m string) bool {
			return slices.Contains(words, m) && (path.Dir(g.File) == path.Dir(file) || w.lang.ID != "go" || m[0] >= 'A' && m[0] <= 'Z')
		}) {
			w.users[n] = true
			used = append(used, w.named(side, i))
		}
	}
	return
}

// embeds gives the variables of Go that a file is built into, and where they are declared.
func (w *workshop) embeds(file string) (names []string, in string) {
	if w.lang.ID != "go" {
		return nil, ""
	}
	for _, e := range w.sides {
		for _, f := range slices.Sorted(maps.Keys(e.code.text)) {
			dir := path.Dir(f)
			rel := file
			if dir != "." {
				var ok bool
				if rel, ok = strings.CutPrefix(file, dir+"/"); !ok {
					continue
				}
			}
			lines := e.code.lines(f)
			for i, l := range lines {
				what, ok := strings.CutPrefix(l, "//go:embed ")
				if !ok || !slices.ContainsFunc(strings.Fields(what), func(p string) bool {
					p = strings.TrimPrefix(strings.Trim(p, "\"`"), "all:")
					for x := rel; x != "."; x = path.Dir(x) { // a pattern can name a folder
						if ok, _ := path.Match(p, x); ok {
							return true
						}
					}
					return p == "."
				}) {
					continue
				}
				for _, next := range lines[i+1:] {
					if m := embedded.FindStringSubmatch(next); m != nil {
						if in = f; !slices.Contains(names, m[1]) {
							names = append(names, m[1])
						}
						break
					}
					if s := strings.TrimSpace(next); s != "" && !strings.HasPrefix(s, "//") {
						break
					}
				}
			}
		}
	}
	return
}

var embedded = regexp.MustCompile(`^\s*(?:var\s+)?([\pL_][\pL\pN_]*)\s`)

// unreadable is why a file of a side has no functions, though it is there. Files that nobody measures have a reason, too, but on both sides.
func (w *workshop) unreadable(side int, file string) string {
	e := w.sides[side]
	if _, ok := e.code.text[file]; !ok || slices.ContainsFunc(e.code.fns, func(f IndexFn) bool { return f.File == file }) {
		return ""
	}
	return oneLine(e.ix.Files[file].Why)
}

func (w *workshop) wasIn(file string) string {
	for f, g := range w.moved {
		if g == file {
			return f
		}
	}
	return file
}

// became tells what is different about a file or a link of the copies, or nothing. Both have the form that a checkout gives them.
func (w *workshop) became(name string) string {
	a, b := w.sides[0].s, w.sides[1].s
	x, y := a.points[name], b.points[name]
	switch {
	case x != y && x != "" && y != "":
		return fmt.Sprintf("it is a link to %s now, and was one to %s", oneLine(y), oneLine(x))
	case x != y && y != "":
		return "it is a link to " + oneLine(y) + " now"
	case x != y:
		return "it was a link to " + oneLine(x)
	case x != "":
		return ""
	}
	switch p, q := a.files[name], b.files[name]; {
	case p == "" && q == "":
		return ""
	case p == "" || q == "":
		return " "
	case a.runs(name) != b.runs(name):
		return map[bool]string{true: "it can be run as a program now", false: "it can't be run as a program any more"}[b.runs(name)]
	case p != q:
		return " "
	}
	return ""
}

func (w *workshop) names() []string {
	all := map[string]bool{}
	for _, e := range w.sides {
		for f := range e.s.files {
			all[f] = true
		}
		for f := range e.s.points {
			all[f] = true
		}
	}
	return slices.Sorted(maps.Keys(all))
}

// buildsOf are the files that decide what the tests of a language are built from, or run with.
var buildsOf = map[string]*regexp.Regexp{
	"go":     regexp.MustCompile(`^(go\.(mod|sum|work|work\.sum)|vendor/modules\.txt)$`),
	"python": regexp.MustCompile(`^(pyproject\.toml|setup\.(py|cfg)|tox\.(ini|toml)|\.?pytest\.(ini|toml)|\.python-version|Pipfile(\.lock)?|(poetry|uv|pdm)\.lock|requirements[^/]*\.txt)$`),
}

// changedBuilds gives the changed files that decide what is built in this module.
func (w *workshop) changedBuilds() (out []string) {
	is, top := buildsOf[w.lang.ID], filepath.ToSlash(w.sides[1].s.rel)
	if is == nil {
		return nil
	}
	for _, name := range w.names() {
		in, ok := w.sides[1].s.inModule(name)
		if !ok { // only what is above it counts for it
			in = path.Base(name)
			if d := path.Dir(name); d != "." && !strings.HasPrefix(top+"/", d+"/") {
				continue
			}
		}
		if is.MatchString(in) && w.became(name) != "" {
			if out = append(out, in); !ok {
				out[len(out)-1] = name
			}
		}
	}
	return
}

// changedData are the changed files of the module that aren't source, each with what became of it, if that isn't its text.
func (w *workshop) changedData() map[string]string {
	out := map[string]string{}
	for _, name := range w.names() {
		in, ok := w.sides[1].s.inModule(name)
		if !ok || buildFile().MatchString(name) {
			continue
		}
		_, x := w.sides[0].code.text[in]
		_, y := w.sides[1].code.text[in]
		if s := w.became(name); s != "" && (!x && !y || s != " ") {
			out[in] = strings.TrimSpace(s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// reads tells whether a test read a file, or looked whether it is there.
func (e *oneEnd) reads(t *IndexTest, file string) bool {
	if !t.Told || t.Inputs >= len(e.ix.Inputs) {
		return false
	}
	l := e.ix.Inputs[t.Inputs]
	return slices.Contains(l, "f "+file) || slices.Contains(l, "x "+file)
}

// near marks the groups of tests that may read a file: those that did, and those of the nearest folder with tests above it.
func (w *workshop) near(file string, groups map[string]bool) {
	at := map[string][]string{}
	for _, e := range w.sides {
		for i := range e.ix.Tests {
			t := &e.ix.Tests[i]
			if e.reads(t, file) {
				groups[t.Group] = true
			}
			at[path.Dir(t.File)] = append(at[path.Dir(t.File)], t.Group)
		}
		if !e.ix.survey.Listed { // one program for all of them
			for g := range e.ix.survey.Groups {
				groups[g] = true
			}
		}
	}
	for d := path.Dir(file); ; d = path.Dir(d) {
		for _, g := range at[d] {
			groups[g] = true
		}
		if at[d] != nil || d == "." {
			return
		}
	}
}

// keep writes what was measured of a side, for the next time. What tests said can have values that are to be redacted.
func (w *workshop) keep(ix *Index, file string) error {
	if w.Options.Redact != "" {
		tests, groups := ix.Tests, ix.Groups
		defer func() { ix.Tests, ix.Groups = tests, groups }()
		ix.Tests, ix.Groups = slices.Clone(tests), map[string]*TestGroup{}
		for i := range ix.Tests {
			ix.Tests[i].Why, ix.Tests[i].Said = "", ""
		}
		for k, g := range groups {
			x := *g
			x.Why = ""
			ix.Groups[k] = &x
		}
	}
	b, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	return replaceFile(file, string(b)) // which follows no link that somebody put there
}

const keptDays = 30

// forget removes what was measured for projects that nobody looked at for long.
func forget(dir string) {
	kept, _ := changesKept(dir)
	for _, p := range kept {
		old := func() bool {
			i, err := os.Lstat(p)
			return err == nil && time.Since(i.ModTime()) > keptDays*24*time.Hour
		}
		if old() {
			unkeep(p, old)
		}
	}
}

var errInUse = errors.New("another codetrace uses it now")

const changesMarker = ".codetrace-changes"

// changesMarks is what the marker holds. A folder is only removed with it.
const changesMarks = "codetrace changes made this folder, with all that is in it, and removes it again: codetrace changes clean\n"

var changesName = regexp.MustCompile(`-[0-9a-f]{12}$`)

func realFolder(p string) bool {
	i, err := os.Lstat(p)
	return err == nil && i.IsDir()
}

// marked tells whether a folder is one of ours. Nothing here follows a link.
func marked(p string) bool {
	return hasMarker(p, changesMarker, changesMarks)
}

// changesKept are the folders of ours in dir, and the names of all else there.
func changesKept(dir string) (ours, others []string) {
	if !realFolder(dir) {
		return nil, nil
	}
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if p := filepath.Join(dir, e.Name()); changesName.MatchString(e.Name()) && marked(p) {
			ours = append(ours, p)
		} else {
			others = append(others, p)
		}
	}
	return
}

// unkeep removes one of these folders if nobody uses it, and if it still is as it has to be.
func unkeep(p string, still func() bool) error {
	unlock, err := tryLock(filepath.Join(p, "copy"))
	if err != nil {
		return err
	}
	defer unlock()
	if !marked(p) || !still() {
		return nil
	}
	// The marker goes last, so that the next time gets rid of what is left if this one is stopped.
	es, err := os.ReadDir(p)
	for _, e := range es {
		if n := e.Name(); n != changesMarker && n != "copy.lock" {
			err = errors.Join(err, wipe(filepath.Join(p, n)))
		}
	}
	if err != nil {
		return err
	}
	return wipe(p)
}

// changesHome is the folder in the user's cache for what is measured of a project, or of all without one.
func changesHome(root string) (string, error) {
	p := cachePath()
	if p == "" {
		return "", errors.New("there is no cache directory. Name a file in one with CODETRACE_CACHE")
	}
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	p = filepath.Join(filepath.Dir(p), "codetrace-changes")
	if root != "" {
		p = filepath.Join(p, fileName(filepath.Base(root))+"-"+sumOf([]byte(root))[:12])
	}
	return p, nil
}

var modifiers = regexp.MustCompile(`^(public|private|protected|internal|static|final|const|val|var|let|readonly|override|abstract|export|default|type|class|struct|interface|func|def|fun)$`)
var brings = regexp.MustCompile(`^(import|from|package|using|namespace)\b`)

// declares adds the name that a line outside of functions begins with, after words such as const.
func declares(line string, keywords []string, names *[]string) {
	if brings.MatchString(line) {
		return
	}
	for _, m := range splitWords(line) {
		if !aWord.MatchString(m) {
			return
		}
		if slices.Contains(keywords, m) || modifiers.MatchString(m) {
			continue
		}
		if len(m) > 2 && !slices.Contains(*names, m) {
			*names = append(*names, m)
		}
		return
	}
}
