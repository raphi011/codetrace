package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A path leads someone new through a project: some tests in an order, each told as a story. The file has only names of tests and the
// words of who made it, so it can be in the repository. The recordings with the stories stay in the index of whoever reads it, and what
// they show is worked out from there each time: a path file can't say itself that something was recorded, or that it's up to date.

const (
	pathVersion = 1
	maxPath     = 1 << 20 // bytes of a path file, and
	maxNotes    = 4 << 20 // of the notes of a stop
	maxStops    = 20
)

type Path struct {
	Path  int    `json:"path"` // the version, first in the file, so that serve knows it
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	Dir   string `json:"dir,omitempty"` // the module, from the folder of the file
	Stops []Stop `json:"stops"`

	file string
}

// Stop is a test with a story. All but the first five are the author's words.
type Stop struct {
	Run    string `json:"run"` // as record takes it, and the next three
	Pkg    string `json:"pkg,omitempty"`
	Skip   string `json:"skip,omitempty"`
	Redact string `json:"redact,omitempty"`
	Notes  string `json:"notes,omitempty"` // the file with the story, for annotate, from the folder of the path file

	Title   string `json:"title"`
	Teaches string `json:"teaches"`          // what the reader knows after it
	Before  string `json:"before,omitempty"` // what they should know before it
	Why     string `json:"why"`              // why it is here
}

// The states of a stop. Only the first four have a story that can be read.
const (
	stopReady  = "ready"
	stopStale  = "stale"  // the code has changed since
	stopDoubt  = "doubt"  // it hasn't, but a later run showed something else, see Against
	stopLook   = "look"   // it can be about other calls than its author meant, see Look
	stopUntold = "untold" // it's recorded and has no story
	stopWrong  = "wrong"  // the recording doesn't show what the story says
	stopNone   = "none"   // not recorded
	stopLost   = "lost"   // no such test
)

// PathReport is what codetrace found out about a path. The page shows it as it is.
type PathReport struct {
	ID      string       `json:"id"` // the same for each copy of the project, for the progress
	Title   string       `json:"title"`
	About   string       `json:"about"`
	Project string       `json:"project"`
	Stops   []StopReport `json:"stops"`
	Parts   []PathPart   `json:"parts"`
	Notes   []string     `json:"notes"`  // what else to know about the parts
	Faults  []string     `json:"faults"` // what the author has to do yet
	Do      string       `json:"do"`     // what records again

	dir string
	ix  *Index
}
type StopReport struct {
	Key     string   `json:"key"` // of the test, wherever the stop is
	Title   string   `json:"title"`
	Teaches string   `json:"teaches"`
	Before  string   `json:"before"`
	Why     string   `json:"why"`
	Test    string   `json:"test"`
	State   string   `json:"state"`
	Say     []string `json:"say"`  // why it's in this state, and what else to know of the recording
	Href    string   `json:"href"` // of the page with its story
	Steps   []string `json:"steps"`
	Calls   int      `json:"calls"`
	Fns     int      `json:"fns"` // functions that ran
	New     int      `json:"new"` // those that ran in no stop before
	Pkgs    []string `json:"pkgs"`
	NewPkgs []string `json:"newPkgs"`
	Date    string   `json:"date"`

	recording int  // or -1
	other     bool // it was made with other options than the stop has
	behind    bool // the file with its notes has another story by now
	untold    bool // there is no story anywhere, so somebody has to write one
	calledFor map[int]bool
	shown     map[int]bool
}

// PathPart is a package, and how much of it the stops with a story reach.
type PathPart struct {
	Pkg  string `json:"pkg"`
	Fns  int    `json:"fns"`
	Told int    `json:"told"` // a story shows lines of them
	Ran  int    `json:"ran"`  // they ran, and no story shows them
	Why  string `json:"why"`  // what is known of one that nothing reaches
}

func (s StopReport) told() bool {
	return s.State == stopReady || s.State == stopStale || s.State == stopDoubt || s.State == stopLook
}
func (s StopReport) good() bool { return s.State == stopReady && !s.behind }

var pathStart = regexp.MustCompile(`^\s*\{\s*"path"\s*:\s*\d`)

// isPath tells by how a file begins. A recording can be large, so nobody reads all of it for that.
func isPath(b []byte) bool { return pathStart.Match(b[:min(len(b), 200)]) }

func loadPath(file string) (*Path, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	b, err := readInside(filepath.Dir(file), filepath.Base(file), maxPath)
	if err != nil {
		return nil, err
	}
	p, err := readPath(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	p.file = file
	return p, nil
}

func readPath(b []byte) (*Path, error) {
	if !isPath(b) {
		return nil, errors.New(`it isn't a path: that begins with "path": 1. codetrace guide path has the format`)
	}
	p := &Path{}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(p); err != nil {
		return nil, fmt.Errorf("%w. codetrace guide path has the format", err)
	}
	if p.Path != pathVersion {
		return nil, fmt.Errorf("it's a path of version %d, and this codetrace knows %d", p.Path, pathVersion)
	}
	if len(p.Stops) == 0 || len(p.Stops) > maxStops {
		return nil, fmt.Errorf("it has %d stops, it must have 1 to %d", len(p.Stops), maxStops)
	}
	calmAll(oneLine, &p.Title, &p.Dir)
	calmAll(calm, &p.About)
	seen := map[[2]string]int{}
	for i := range p.Stops {
		s := &p.Stops[i]
		if s.Run == "" {
			return nil, fmt.Errorf("stop %d has no run, the name of its test", i+1)
		}
		if n := seen[[2]string{s.Run, s.Pkg}]; n > 0 {
			return nil, fmt.Errorf("stops %d and %d are the same test", n, i+1)
		}
		seen[[2]string{s.Run, s.Pkg}] = i + 1
		if s.Notes != "" && !filepath.IsLocal(filepath.FromSlash(s.Notes)) {
			return nil, fmt.Errorf("stop %d: notes must be a file below the folder of the path file, not %s", i+1, oneLine(s.Notes))
		}
		calmAll(oneLine, &s.Title)
		calmAll(calm, &s.Teaches, &s.Before, &s.Why)
	}
	return p, nil
}

// module is the folder of the project. A path file can come from anyone, so it only leads to one in its own repository.
func (p *Path) module() (string, error) {
	home, err := realDir(filepath.Dir(p.file))
	if err != nil {
		return "", err
	}
	dir, err := realDir(filepath.Join(home, filepath.FromSlash(p.Dir)))
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(filepath.FromSlash(p.Dir)) || !inside(topRepository(home), dir) {
		return "", fmt.Errorf("dir is %s, which isn't in the repository of the path file. Without git the file has to be in the module's folder or above it", oneLine(p.Dir))
	}
	return dir, nil
}

// wants is what the words of a path lack.
func (p *Path) wants() (out []string) {
	var no []string
	limit := func(where, name, text string, most int, need bool) {
		switch n := utf8.RuneCountInString(strings.TrimSpace(text)); {
		case n == 0 && need:
			no = append(no, name)
		case n > most:
			out = append(out, fmt.Sprintf("%s: %s has %d characters, the limit is %d", where, name, n, most))
		}
	}
	limit("the path", "title", p.Title, 80, true)
	limit("the path", "about", p.About, 600, false)
	end := func(where string) {
		if no != nil {
			out = append(out, where+" lacks "+strings.Join(no, ", "))
		}
		no = nil
	}
	end("the path")
	for i, s := range p.Stops {
		w := fmt.Sprintf("stop %d", i+1)
		limit(w, "title", s.Title, 60, true)
		limit(w, "teaches", s.Teaches, 300, true)
		limit(w, "before", s.Before, 300, false)
		limit(w, "why", s.Why, 300, true)
		end(w)
	}
	return
}

// story reads the notes of a stop. Without a file there are none.
func (p *Path) story(s Stop) (b []byte, steps []Step, err error) {
	if s.Notes == "" {
		return nil, nil, nil
	}
	b, err = readInside(filepath.Dir(p.file), s.Notes, maxNotes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	var in struct{ Story []Step }
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", s.Notes, err)
	}
	return b, in.Story, nil
}

// sayings are the words of a story and what it shows, without the values, which annotate fills in.
func sayings(steps []Step) string {
	c := slices.Clone(steps)
	for i := range c {
		c[i].Evidence, c[i].Show = nil, slices.Clone(c[i].Show)
		calmAll(strings.TrimSpace, &c[i].Title, &c[i].Text, &c[i].Why)
		calmAll(strings.TrimSpace, c[i].texts()...)
		c[i].calm()
	}
	return jsonText(c)
}

// writtenAnew tells whether somebody has changed a story: its words, what it shows, or what its evidence is about.
func writtenAnew(a, b []Step) bool {
	about := func(l []Step) (out [][]string) {
		for _, s := range l {
			var evs []string
			for _, e := range s.Evidence {
				evs = append(evs, fmt.Sprint(e.Call, e.Name, e.Check, e.Line, e.In))
			}
			out = append(out, evs)
		}
		return
	}
	return sayings(a) != sayings(b) || !slices.EqualFunc(about(a), about(b), slices.Equal[[]string])
}

// openForPath is the index, or without one what the code says on its own, which is then all unknown.
func openForPath(dir string) (*Index, bool, error) {
	ix, err := openIndex(dir)
	if !errors.Is(err, errNoIndex) {
		return ix, true, err
	}
	ix = &Index{Version: indexVersion, Dir: dir, Groups: map[string]*TestGroup{}}
	a, err := pick("", dir)
	if err == nil {
		err = ix.compare(a)
	}
	return ix, false, err
}

// facts are what a recording in the index says of its story. They stay the same while the file does.
type facts struct {
	size  int64
	mod   int64
	steps []Step
	fault string
	shown []int // functions of the trace
	err   error

	against *Against
	look    *Look
}

var factsKnown = struct {
	sync.Mutex
	of map[string]facts
}{of: map[string]facts{}}

func (ix *Index) facts(i int) (f facts) {
	p, err := ix.recording(i)
	if err != nil {
		return facts{err: err}
	}
	st, err := os.Stat(p)
	if err != nil {
		return facts{err: err}
	}
	factsKnown.Lock()
	f, ok := factsKnown.of[p]
	factsKnown.Unlock()
	if ok && f.size == st.Size() && f.mod == st.ModTime().UnixNano() {
		return f
	}
	f = facts{size: st.Size(), mod: st.ModTime().UnixNano()}
	t, err := ix.trace(i)
	if err == nil {
		err = t.check(nil)
	}
	if err != nil {
		f.err = err
		return f
	}
	f.steps, f.against, f.look = t.Notes.Story, t.Against, t.Look
	for k := range f.steps { // annotate checked it, but whoever can write the file can change it
		s := f.steps[k]
		s.Evidence, s.Show = slices.Clone(s.Evidence), slices.Clone(s.Show)
		if err := t.checkStep(&s); err != nil && f.fault == "" {
			f.fault = fmt.Sprintf("step %d, %q: %v", k+1, s.Title, err)
		}
		for _, w := range s.Show {
			if w.Call >= 0 && w.Call < len(t.Nodes) {
				f.shown = append(f.shown, t.Nodes[w.Call].Fn)
			}
		}
	}
	factsKnown.Lock()
	factsKnown.of[p] = f
	factsKnown.Unlock()
	return f
}

// named is the function with a name that a function is in.
func (ix *Index) named(fn int) int {
	f := ix.Fns[fn]
	if f.Lit {
		for i, g := range ix.Fns {
			if !g.Lit && g.File == f.File && g.Name == f.Of && g.Line <= f.Line && f.End <= g.End {
				return i
			}
		}
	}
	return fn
}

// own are the functions of the project that count: those with a name, outside of the tests.
func (ix *Index) own() func(fn int) int {
	test, at := map[string]bool{}, map[int]int{}
	return func(fn int) int {
		n, ok := at[fn]
		if !ok {
			n = ix.named(fn)
			file := ix.Fns[n].File
			is, ok := test[file]
			if !ok {
				is = ix.Lang.tests(file)
				test[file] = is
			}
			if is {
				n = -1
			}
			at[fn] = n
		}
		return n
	}
}

func (ix *Index) pkgsOf(fns map[int]bool) []string {
	pkgs := map[string]bool{}
	for f := range fns {
		pkgs[ix.Fns[f].Pkg] = true
	}
	return slices.Sorted(maps.Keys(pkgs))
}

// report looks at everything that a path names. It runs no test and writes nothing.
func (p *Path) report() (*PathReport, error) {
	dir, err := p.module()
	if err != nil {
		return nil, err
	}
	ix, has, err := openForPath(dir)
	if err != nil {
		return nil, err
	}
	r := &PathReport{Title: cmp.Or(p.Title, "Without a title"), About: p.About, Project: filepath.Base(dir), Stops: []StopReport{}, Parts: []PathPart{}, Notes: []string{}, Faults: orNone(p.wants()), dir: dir, ix: ix,
		ID: sumOf([]byte(ix.Module + "\n" + filepath.Base(p.file)))[:12], Do: "codetrace path record " + inShell(p.file)}
	own, seen, had := ix.own(), map[int]bool{}, map[string]bool{}
	for _, s := range p.Stops {
		x := p.stop(ix, s)
		if x.recording >= 0 && !x.other {
			rec := ix.Recordings[x.recording]
			x.calledFor = map[int]bool{}
			for k, f := range rec.Fns {
				if n := rec.at[k]; n >= 0 && f.Calls+f.Counted > 0 {
					if n = own(n); n >= 0 {
						x.calledFor[n] = true
					}
				}
			}
			x.Fns, x.Pkgs = len(x.calledFor), orNone(ix.pkgsOf(x.calledFor))
			if x.told() { // what comes before is only known to who could read it
				for f := range x.calledFor {
					if !seen[f] {
						seen[f] = true
						x.New++
					}
				}
				for _, k := range x.Pkgs {
					if !had[k] {
						had[k] = true
						x.NewPkgs = append(x.NewPkgs, k)
					}
				}
			}
		}
		r.Stops = append(r.Stops, x)
	}
	r.parts(own)
	untold := len(slices.DeleteFunc(slices.Clone(r.Stops), StopReport.told))
	if untold > 0 {
		r.Notes = append(r.Notes, count(untold, "stop has", "stops have")+" no story to read here, so what "+map[bool]string{true: "it reaches", false: "they reach"}[untold == 1]+" isn't counted.")
	}
	if !has {
		r.Notes = append(r.Notes, "There is no index of this project here, so nothing was recorded and nobody knows what the tests reach.")
	} else if ix.Tool == "" {
		r.Notes = append(r.Notes, "For "+ix.Lang.Name+" codetrace only knows the functions that a recording has. What else there is isn't listed.")
	} else if ix.Unlisted {
		r.Notes = append(r.Notes, "Files with tests have changed since the index was made, so there may be tests that it doesn't know.")
	}
	if n := ix.unsure(); n > 0 {
		r.Notes = append(r.Notes, "Of "+count(n, "test", "tests")+" it isn't known what they run now. codetrace index finds out, unless a test leaves no coverage.")
	}
	if d := ix.dark(); d != nil {
		r.Notes = append(r.Notes, "Not looked at: "+listed(d))
	}
	return r, nil
}

func orNone(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// lookAt is how the author ends the doubt about the calls of a stop.
func (p *Path) lookAt(s Stop) string {
	n := slices.IndexFunc(p.Stops, func(o Stop) bool { return o.Run == s.Run && o.Pkg == s.Pkg }) + 1
	return fmt.Sprintf("Read each step. If it's right as it is: codetrace path record -looked %d %s. Else correct %s and record the path", n, inShell(p.file), cmp.Or(oneLine(s.Notes), "it"))
}

func (p *Path) stop(ix *Index, s Stop) (x StopReport) {
	x = StopReport{Key: sumOf([]byte(s.Pkg + "\n" + s.Run))[:8], Title: cmp.Or(s.Title, s.Run), Teaches: s.Teaches, Before: s.Before, Why: s.Why, Say: []string{}, Steps: []string{}, Pkgs: []string{}, NewPkgs: []string{}, recording: -1,
		Test: oneLine(strings.TrimSpace(s.Pkg + " " + s.Run))}
	say := func(state, f string, a ...any) { x.State, x.Say = state, append(x.Say, oneLine(fmt.Sprintf(f, a...))) }
	test := ix.testOf(s.Run, s.Pkg)
	if test == "" {
		if ix.Tool != "" && ix.survey != nil && !ix.survey.Listed && (len(ix.Tests) == 0 || ix.Unlisted) {
			say(stopLost, "it isn't known whether there is such a test: codetrace index lists those of %s", ix.Lang.Name)
		} else {
			say(stopLost, "this doesn't name exactly one test of the project")
		}
		return
	}
	x.Test = oneLine(test)
	if i := ix.test(test); i >= 0 && s.Title == "" {
		x.Title = oneLine(ix.Tests[i].Name)
	}
	_, steps, err := p.story(s)
	if err != nil {
		say(stopWrong, "its notes can't be read: %v", err)
		return
	}
	x.recording = slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == test })
	if x.recording < 0 {
		x.State = stopNone
		return
	}
	r := ix.Recordings[x.recording]
	if !r.fits(s) {
		x.other = true
		say(stopNone, "the recording that is here was made with other options than the stop has: -skip or -redact")
		return
	}
	x.Calls, x.Date = r.Calls, r.Date
	f := ix.facts(x.recording)
	switch {
	case f.err != nil:
		say(stopWrong, "the recording can't be read: %v", f.err)
		return
	case len(f.steps) == 0 && len(steps) > 0:
		say(stopUntold, "the recording doesn't have the story of %s", s.Notes)
		if old, _ := ix.earlier(test); old != nil {
			say(stopUntold, "the recording that had one was set aside for a new one. codetrace path refit compares both and proposes the new numbers")
		}
	case len(f.steps) == 0:
		x.untold = true
		say(stopUntold, "nobody has written a story for it. codetrace guide path says how, and codetrace path record adds it")
	case f.fault != "":
		say(stopWrong, "the recording doesn't show what the story says: %s", f.fault)
	case len(steps) > 0 && sayings(steps) != sayings(f.steps):
		x.behind = true
		say(stopReady, "the recording has another story than %s", s.Notes)
	default:
		x.State = stopReady
	}
	if x.told() {
		x.shown = map[int]bool{}
		own := ix.own()
		for _, s := range f.steps {
			x.Steps = append(x.Steps, s.Title)
		}
		for _, fn := range f.shown {
			if k := slices.IndexFunc(r.Fns, func(g RecordedFn) bool { return g.At == fn }); k >= 0 && r.at[k] >= 0 {
				if n := own(r.at[k]); n >= 0 {
					x.shown[n] = true
				}
			}
		}
	}
	if r.Age.Old && x.State == stopReady {
		x.State = stopStale
	}
	if x.told() && f.against != nil {
		if x.State == stopReady && f.against.doubts() {
			x.State = stopDoubt
		}
		x.Say = append([]string{oneLine(f.against.says())}, x.Say...)
	}
	if x.told() && f.look != nil {
		if x.State == stopReady {
			x.State = stopLook
		}
		x.Say = append([]string{oneLine(f.look.says() + ". " + p.lookAt(s))}, x.Say...)
	}
	for _, s := range r.Age.Says {
		say(x.State, "%s", s)
	}
	if r.Result == "failed" {
		say(x.State, "the test failed when it was recorded")
	}
	if r.Differs > 0 {
		say(x.State, "the recording differs from the coverage in %s", count(r.Differs, "place", "places"))
	} else if !r.Checked {
		say(x.State, "no independent tool checked the recording")
	}
	return
}

// pathsOf finds the path files of a project.
func pathsOf(dir string, places ...string) (out []*Path) {
	for _, file := range madeFor(dir, isPath, places...) {
		if x, err := loadPath(file); err == nil {
			if at, err := x.module(); err == nil && at == dir {
				out = append(out, x)
			}
		}
	}
	return out
}

// madeFor finds the files that can be about a project, by how they begin: in its repository, and in other folders that were named.
func madeFor(dir string, is func(start []byte) bool, places ...string) (out []string) {
	seen, dirs, until := map[string]bool{}, 0, time.Now().Add(maxLook)
	for _, top := range append([]string{topRepository(dir), dir}, places...) {
		filepath.WalkDir(top, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if e.IsDir() {
				rel, _ := filepath.Rel(top, p)
				if dirs++; dirs > maxDirs || time.Now().After(until) {
					return fs.SkipAll
				}
				if p != top && (strings.HasPrefix(e.Name(), ".") || slices.Contains(heavy, e.Name()) || strings.Count(filepath.ToSlash(rel), "/") >= deepest) {
					return fs.SkipDir
				}
				return nil
			}
			if !e.Type().IsRegular() || !strings.HasSuffix(p, ".json") || seen[p] {
				return nil
			}
			if seen[p] = true; startOf(p, is) {
				out = append(out, p)
			}
			return nil
		})
	}
	slices.Sort(out)
	return out
}

func startOf(file string, is func([]byte) bool) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 200)
	n, _ := io.ReadFull(f, b)
	return is(b[:n])
}

// parts says how much of each package the stories reach.
func (r *PathReport) parts(own func(int) int) {
	ix := r.ix
	told, ran := map[int]bool{}, map[int]bool{}
	for _, s := range r.Stops {
		if s.told() {
			maps.Copy(told, s.shown)
			maps.Copy(ran, s.calledFor)
		}
	}
	at := map[string]*PathPart{}
	fns := map[string][]int{}
	for i, f := range ix.Fns {
		if own(i) != i {
			continue
		}
		p := at[f.Pkg]
		if p == nil {
			p = &PathPart{Pkg: f.Pkg}
			at[f.Pkg] = p
		}
		p.Fns++
		fns[f.Pkg] = append(fns[f.Pkg], i)
		if told[i] {
			p.Told++
		} else if ran[i] {
			p.Ran++
		}
	}
	by := ix.testsOf(own)
	for _, k := range slices.Sorted(maps.Keys(at)) {
		p := at[k]
		if p.Told+p.Ran == 0 {
			p.Why = ix.leftOut(fns[k], by[k])
		}
		r.Parts = append(r.Parts, *p)
	}
}

// testsOf are, for each package, the functions that each test runs, as far as that is up to date.
func (ix *Index) testsOf(own func(int) int) map[string]map[int]map[int]bool {
	out := map[string]map[int]map[int]bool{}
	for i, t := range ix.Tests {
		if !t.Told || t.State != fresh {
			continue
		}
		for _, p := range t.Ran {
			n := own(p[0])
			if n < 0 {
				continue
			}
			k := ix.Fns[n].Pkg
			if out[k] == nil {
				out[k] = map[int]map[int]bool{}
			}
			if out[k][i] == nil {
				out[k][i] = map[int]bool{}
			}
			out[k][i][n] = true
		}
	}
	return out
}

// unsure counts the tests of which it isn't known what they reach.
func (ix *Index) unsure() (n int) {
	for _, t := range ix.Tests {
		if !t.Told || t.State != fresh {
			n++
		}
	}
	return
}

// leftOut says what is known of a package that no story reaches: a test that would, or that there is none.
func (ix *Index) leftOut(fns []int, by map[int]map[int]bool) string {
	all, best := map[int]bool{}, -1
	for _, t := range slices.Sorted(maps.Keys(by)) {
		maps.Copy(all, by[t])
		if best < 0 || len(by[t]) > len(by[best]) {
			best = t
		}
	}
	if best >= 0 {
		return fmt.Sprintf("tests run %d of them, most %s", len(all), ix.Tests[best].ID)
	}
	start := true
	for _, f := range fns {
		switch r := ix.reach(f); r.State {
		case unknown, reached:
			if ix.unsure() > 0 { // a note says that once for all
				return "unknown whether a test runs it"
			}
			return "unknown whether a test runs it: " + r.Why
		case unreached:
			start = false
		}
	}
	if start {
		return "it only runs before or after the tests"
	}
	return "no test runs it"
}
