package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The index of a project: which tests reach which functions and lines, and which calls recordings have seen.
// INDEX.md describes the file and what can be asked. Three things are never mixed: what the coverage of a test
// says, what a recording saw, and what nobody knows.

const indexVersion = 3

// Index is what openIndex gives. Functions, tests and recordings are known by their place in it, which holds until the next openIndex.
type Index struct {
	Version    int                   `json:"index"` // first in the file, so that serve sees that it's no recording
	Dir        string                `json:"dir"`
	Module     string                `json:"module"`
	Lang       Lang                  `json:"lang"`
	Adapter    string                `json:"adapter"` // for -lang
	Tool       string                `json:"tool"`    // what counted, or empty if only recordings tell of this language
	Date       string                `json:"date,omitempty"`
	Options    IndexOptions          `json:"options"`
	Files      map[string]IndexFile  `json:"files"`
	Fns        []IndexFn             `json:"fns"`
	Groups     map[string]*TestGroup `json:"groups"`
	Tests      []IndexTest           `json:"tests"`
	Inputs     [][]string            `json:"inputs"` // what tests read, see input
	Recordings []Recording           `json:"recordings"`
	Notes      []string              `json:"notes,omitempty"` // what else a reader should know, in sentences
	Gaps       []Gap                 `json:"gaps,omitempty"`  // tests that aren't in Tests, and why
	Unlisted   bool                  `json:"-"`               // there may be tests that aren't in Tests, as the files with tests changed

	asking sync.Mutex
	known  *turned           // see index_reach.go
	at     map[string]int    // where a test is, if it still is there
	keyed  []string          // keys, as place found them
	text   map[string]string // the source as it is now
	survey *survey
	values map[string]string  // of inputs, as they are now
	code   map[string][][]int // by file: where each line has code

	look  sync.Once   // for stray, which are
	stray []Recording // recordings in the folder of the index that it doesn't have
	told  []string    // what takeIn said

	of, top string // where Dir is a copy of, and the top of that copy, as it has no .git
}

// repository is the top of what Dir is in, and home is where its environment is.
func (ix *Index) repository() string {
	if ix.top != "" {
		return ix.top
	}
	return topRepository(ix.Dir)
}
func (ix *Index) home() string { return cmp.Or(ix.of, ix.Dir) }

// Gap are tests of the project that the index doesn't have. As long as there are any, it isn't certain that no test reaches a function.
type Gap struct {
	What string   `json:"what"`
	Why  string   `json:"why"`
	Pkgs []string `json:"pkgs,omitempty"` // they can only reach functions of these packages. With none they can reach all
}

// IndexOptions are how the tests run, and stay for the next refresh.
type IndexOptions struct {
	Skip  string `json:"skip,omitempty"`
	Short bool   `json:"short,omitempty"`
	Tools string `json:"tools,omitempty"` // the version of what split the code into pieces
}
type IndexFile struct {
	Hash   string   `json:"hash"`             // of its text
	Shared string   `json:"shared,omitempty"` // of all that isn't in the body of a function
	Why    string   `json:"why,omitempty"`    // why nothing is known of its code
	Tests  []string `json:"tests,omitempty"`  // the names of what looks like a test in it, for a language whose tests are only known when they are loaded
}
type IndexFn struct {
	Name   string   `json:"name"` // as in a recording
	Pkg    string   `json:"pkg"`
	File   string   `json:"file"`
	Line   int      `json:"line"`
	Body   int      `json:"body"`
	End    int      `json:"end"`
	Lit    bool     `json:"lit,omitempty"`
	Of     string   `json:"of,omitempty"`
	Hash   string   `json:"hash,omitempty"`   // of its code, whatever its comments and its place
	Pieces [][4]int `json:"pieces,omitempty"` // line, column, and the same of the end, exclusive. What the coverage tells apart
	Old    bool     `json:"-"`                // only a recording knows it, and its file has changed since
}

// part is a function, and those of its pieces that ran. With none it is all of them.
type part []int

// TestGroup are tests that share a program, such as those of a Go package.
type TestGroup struct {
	Start   []part `json:"start,omitempty"`  // what runs without any test, such as init. It says nothing about a test
	Unsure  []part `json:"unsure,omitempty"` // of that, what ran a different number of times. Nobody can tell whether a test ran it, too
	Touch   []int  `json:"touch,omitempty"`  // other functions that this depends on
	Open    bool   `json:"open,omitempty"`   // it isn't known what runs after its tests
	Sum     string `json:"sum,omitempty"`    // of what it depends on, when it was measured
	Listing string `json:"listing,omitempty"`
	Inputs  int    `json:"inputs"`
	Why     string `json:"why,omitempty"`   // why its tests couldn't run
	Broke   string `json:"broke,omitempty"` // the code that this was of, see codeOf
	Built   string `json:"built,omitempty"` // the code that is known to build

	Set map[string]string `json:"set,omitempty"` // see surveyGroup, when it was measured

	Starts []Start `json:"programs,omitempty"` // that it starts, whatever test runs
	Blind  bool    `json:"blind,omitempty"`    // it isn't known what it reads before its tests
}
type IndexTest struct {
	ID     string `json:"id"`
	Name   string `json:"name"` // for -run. runs has the command
	Pkg    string `json:"pkg,omitempty"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Group  string `json:"group"`
	Result string `json:"-"`                // passed, failed or skipped, of the code as it is now. Empty if nobody knows: it never ran, didn't tell, or something changed since
	Told   bool   `json:"told"`             // it left a coverage. Without, nothing is known of what it reaches
	Why    string `json:"-"`                // why it failed or was skipped, or why nothing is known. Of the code as it is now, too
	Last   string `json:"result,omitempty"` // Result of the last time that it ran, whatever the code was then
	Said   string `json:"why,omitempty"`    // Why, of that time
	Date   string `json:"date,omitempty"`
	Took   int    `json:"took,omitempty"` // milliseconds
	Ran    []part `json:"ran,omitempty"`
	Maybe  []part `json:"maybe,omitempty"` // the coverage can't tell
	Was    []int  `json:"was,omitempty"`   // functions that it reached, and that have changed since
	Touch  []int  `json:"touch,omitempty"` // other functions that it depends on
	Sum    string `json:"sum,omitempty"`   // of what it depends on, when it ran
	With   string `json:"with,omitempty"`  // the Sum of its group then
	Inputs int    `json:"inputs"`
	Twins  bool   `json:"twins,omitempty"` // two functions with this name, which only run together
	State  string `json:"-"`               // fresh, stale or new

	Starts []Start `json:"programs,omitempty"` // that it started and that can run code of the project, which nobody sees
	Blind  bool    `json:"blind,omitempty"`    // it ran where nobody sees what it starts, nor all that it reads. See plainly

	own string // its own code, if that isn't in Fns
}

// The states of a test. Each question that the index answers has its own words for what is known, and always one for what isn't.
const (
	fresh = "fresh" // nothing that it depends on has changed since it ran
	stale = "stale"
	unrun = "new" // it never ran for the index
)

// Hit is a test that reaches a place.
type Hit struct {
	Test      int  // in Tests, or -1 if a recording doesn't tell which test it is of
	Ran, Of   int  // pieces of the function, 0 of 0 if only a recording tells
	Fns       int  // how many functions the test reaches
	Old       bool // that was before the code or the test changed
	Gone      bool // with Old: by now it is known that the test doesn't reach it any more. Only a recording has it
	Undated   bool // with Old: only a recording has it, and nobody knows whether something changed since
	Recording int  // one that has a call of the function by this test, or -1
	Call      int  // the first such call in it
}

// Reach is what is known of a function or a line.
type Reach struct {
	State string // one of those below
	Apart bool   // it is only unknown because nobody sees what the programs do that tests start: no test reaches it in its own process
	Why   string // what is missing for unknown, or what else to know
	Hits  []Hit  // the tests, best first: see better. Those of before a change are in it, too
	Maybe []int  // tests of which nobody can say it
	Fn    int    // the function of a line, or -1
}

const (
	reached   = "reached"   // by a test. A line: the piece of code with it began
	atStart   = "start"     // it only runs before or after the tests, such as init
	unreached = "unreached" // by none, and all are known
	noCode    = "no code"   // of a line: a comment, a bracket or a declaration
	unknown   = "unknown"
)

// Edge is a call from one function to another that at least one recording has. No edge says nothing: nobody looked at all calls.
type Edge struct {
	From int // -1: from code that isn't recorded, such as the test or a library
	To   int
	Seen []Sighting
}

// Sighting is where an edge was seen.
type Sighting struct {
	Recording int
	Call      int    // the ID of the call of To, or with Counted of the recorded call that it happened in
	Line      int    // in From, as recorded, or 0 if that isn't known. Then code that isn't recorded can be in between
	Via       string // the library function in between
	Go        bool   // it was started, as by a go statement, not called
	Counted   bool   // such calls were counted, not recorded
	N         int    // how many of them
	Old       bool   // one of both has changed since, or what is outside of functions
}

// Recording is a whole recording that the index keeps a copy of.
type Recording struct {
	File    string            `json:"file"` // in the folder of the index
	Sum     string            `json:"sum"`
	Test    string            `json:"test,omitempty"` // the ID of the test, if it is one alone and it is known which
	Of      string            `json:"of,omitempty"`   // with no Test: the one that it is a part of, such as a subtest
	Title   string            `json:"title"`
	Command string            `json:"command"`
	Date    string            `json:"date"`
	Git     *Git              `json:"git,omitempty"`
	Result  string            `json:"result,omitempty"` // passed or failed
	Calls   int               `json:"calls"`
	Differs int               `json:"differs,omitempty"` // from the coverage, see Check
	Checked bool              `json:"checked"`           // there was a coverage to compare it with
	Files   map[string]string `json:"files"`             // hashes of those with a recorded call
	Own     string            `json:"own,omitempty"`     // hash of the test's own code then, where no recording has that, as in Go
	With    string            `json:"with,omitempty"`    // of what all tests of its group depend on, see surveyGroup. Empty if it isn't known
	Code    string            `json:"code,omitempty"`    // these two are what With is of, so that it can be told what differs
	Set     map[string]string `json:"set,omitempty"`
	Fns     []RecordedFn      `json:"fns"`
	Edges   []recordedEdge    `json:"edges"`
	Flows   []recordedFlow    `json:"flows"`            // null if it was taken in before they were written down
	Skip    string            `json:"skip,omitempty"`   // the options that it was made with, and
	Redact  []string          `json:"redact,omitempty"` // each of them hid some values
	Unsaid  bool              `json:"unsaid,omitempty"` // it doesn't tell with which
	Hidden  bool              `json:"hidden,omitempty"` // with Unsaid: some values were redacted
	Reads   map[string]string `json:"reads"`            // what its test read, see input, and the hash of it then. Null if that isn't known
	Cover   map[string]string `json:"cover"`            // all functions that its test reached then by the coverage, by their key, with their hash. Null if that isn't known
	Start   map[string]string `json:"start,omitempty"`  // with Cover: those that run without any test, such as init, which Cover doesn't have
	Left    map[string]string `json:"left,omitempty"`   // hashes of the files that it left out, by Skip or as a program wrote them
	Changed []string          `json:"-"`                // those files that aren't as recorded any more
	Lost    int               `json:"-"`                // functions that aren't there any more. Their edges are left out
	Since   Since             `json:"-"`                // what else has changed
	Below   [][]int           `json:"below"`            // for each of Fns, those that ran below its calls. Null if it was taken in before that was written down
	Age     Age               `json:"-"`                // whether it has to be recorded again

	at    []int   // Fns in those of the index, or -1
	moved []bool  // of Fns, see index_age.go
	was   []lapse // of Fns
}

// Since is what changed after a recording in the code that isn't in it: the test, if that isn't, and what is outside of functions.
type Since struct {
	Known bool // or nobody can tell
	Test  bool // the test's own code
	With  bool // a type, a variable or a helper of the tests, or the version of the language or a library

	Set   []string // with With: the versions and settings that aren't what they were, if that is known
	Rest  bool     // with Set: code has changed, too, or can have
	Short bool     // the coverage of then was one with -short, and no recording is
	Apart bool     // the coverage of now is one with -short, so it doesn't tell what the test reaches without

	Unread bool     // nobody knows what the test read
	Reads  []string // what it read and what is something else now
	Left   []string // what it ran, or could have, and isn't in the recording
	Other  []string // functions that only one of both reached: the test then, or the test now
}
type RecordedFn struct {
	IndexFn
	At      int    `json:"at"`                // in the Fns of its trace
	Key     string `json:"key"`               // see keys
	Source  string `json:"source"`            // hash of its lines
	Calls   int    `json:"calls"`             // recorded
	First   int    `json:"first"`             // the first of them, or -1
	Counted int    `json:"counted,omitempty"` // those that were only counted
}
type recordedEdge struct {
	From    int    `json:"from"` // in Fns, or -1
	To      int    `json:"to"`
	Call    int    `json:"call"`
	Line    int    `json:"line,omitempty"`
	Via     string `json:"via,omitempty"`
	Go      bool   `json:"go,omitempty"`
	Counted bool   `json:"counted,omitempty"`
	N       int    `json:"n"`
}

// indexHome is the folder of a project's index, in the user's cache: it has source, values and names, so it doesn't belong in a repository.
func indexHome(dir string) (string, error) {
	p := cachePath()
	if p == "" {
		return "", errors.New("there is no cache directory for the index. Name a file in one with CODETRACE_CACHE")
	}
	p, err := filepath.Abs(p)
	return filepath.Join(filepath.Dir(p), "codetrace-index", fileName(filepath.Base(dir))+"-"+sumOf([]byte(dir))[:12]), err
}

var notPlain = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func fileName(s string) string {
	s = strings.Trim(notPlain.ReplaceAllString(s, "-"), "-.")
	return s[:min(len(s), 60)]
}

// errNoIndex says how to make one, for the folder that was asked for.
var errNoIndex = &noIndex{}

type noIndex struct{ at string }

func (e *noIndex) Error() string {
	return "there is no index of this folder yet. codetrace index" + e.at + " makes one, or codetrace index record -run TestName" + e.at + " for a language whose tests it can't measure"
}
func (e *noIndex) Is(err error) bool { _, ok := err.(*noIndex); return ok }

// fromHere is the option that a command needs to be about a folder, when it's typed where this one was.
func fromHere(dir string) string {
	if here, err := realDir("."); err == nil && here == dir {
		return ""
	}
	return inDir(dir)
}

// openIndex loads the index of a module and compares it with the code as it is now. It runs no test and writes nothing.
func openIndex(dir string) (*Index, error) {
	dir, err := realDir(dir)
	if err != nil {
		return nil, err
	}
	ix, err := loadIndex(dir)
	if err != nil {
		return nil, err
	}
	a, err := pick(ix.Adapter, dir)
	if err == nil {
		err = ix.compare(a)
	}
	return ix, err
}

func realDir(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

func loadIndex(dir string) (*Index, error) {
	home, err := indexHome(dir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(home, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &noIndex{fromHere(dir)}
	} else if !ownHome(home) || plainFile(filepath.Join(home, "index.json")) == nil {
		return nil, fmt.Errorf("%w: %s", errNotOurs, home)
	} else if err != nil {
		return nil, err
	}
	ix := &Index{}
	var v struct{ Index int }
	if len(b) > 0 && !indexStart.Match(b) {
		return nil, fmt.Errorf("%w: %s", errNotOurs, filepath.Join(home, "index.json"))
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, damaged(home, err)
	}
	if v.Index < 1 || v.Index > indexVersion {
		return nil, fmt.Errorf("the index was made by another version of codetrace. Make it anew: codetrace index -all")
	}
	if err := json.Unmarshal(b, ix); err != nil {
		return nil, damaged(home, err)
	}
	for _, r := range ix.Recordings {
		if !recordingFile.MatchString(r.File) {
			return nil, damaged(home, fmt.Errorf("it names %s as a recording", oneLine(r.File)))
		}
	}
	if ix.Dir != dir {
		return nil, fmt.Errorf("%w: %s is the index of %s", errNotOurs, home, ix.Dir)
	}
	if v.Index < indexVersion {
		ix = ix.renewed(home)
	}
	return ix, nil
}

var errNotOurs = errors.New("this file isn't the index of this project, so codetrace leaves it alone")

func damaged(home string, err error) error {
	s := fmt.Sprintf("the index of this project is damaged, so nothing of it can be told: %s: %v. codetrace index -all makes it anew", filepath.Join(home, "index.json"), err)
	if l, _ := filepath.Glob(filepath.Join(home, "recordings", "*.json")); l != nil {
		s += fmt.Sprintf(". The %s in %s stay, and codetrace index add takes them in again", count(len(l), "recording", "recordings"), filepath.Join(home, "recordings"))
	}
	return errors.New(s)
}

// renewed is an index of an earlier version without what that didn't measure as this one does. Its tests have to run again. Its recordings
// stay, but with version 1 it isn't known what their tests were then, nor how they were made.
func (ix *Index) renewed(home string) *Index {
	n := &Index{Version: indexVersion, Dir: ix.Dir, Lang: ix.Lang, Adapter: ix.Adapter, Options: ix.Options, Groups: map[string]*TestGroup{}, Recordings: ix.Recordings}
	n.Options.Tools = ""
	if ix.Version > 1 {
		return n
	}
	for i := range n.Recordings {
		r := &n.Recordings[i]
		b, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(r.File)))
		r.Own, r.With, r.Unsaid, r.Hidden = "", "", true, err != nil || bytes.Contains(b, []byte(redacted))
	}
	return n
}

func (ix *Index) save() error {
	home, err := indexHome(ix.Dir)
	if err != nil {
		return err
	}
	if _, err := ownFolder(home); err != nil {
		return err
	}
	if ix.quiet() {
		ix.hush()
	}
	b, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(home, "index.json"), string(b))
}

// ---- what can be asked

// fname is a function's name as recordings and notes have it: with the short name of its package.
func (ix *Index) fname(i int) string {
	return (&Trace{Lang: ix.Lang}).fname(Fn{Pkg: ix.Fns[i].Pkg, Name: ix.Fns[i].Name})
}

// find gives the functions with a name, such as Create, Service.Create, orders.Service.Create or the whole path of the package,
// or the one at a place, such as orders/orders.go:40.
func (ix *Index) find(name string) (fns []int, err error) {
	if f, l, ok := strings.Cut(name, ":"); ok {
		if n, no := strconv.Atoi(l); no == nil {
			if i := ix.fnAt(filepath.ToSlash(filepath.Clean(f)), n); i >= 0 {
				return []int{i}, nil
			}
			return nil, fmt.Errorf("the index has no function at %s", name)
		}
	}
	var near []string
	for i, f := range ix.Fns {
		full := f.Pkg + "." + f.Name
		if f.Name == name || full == name || strings.HasSuffix("."+ix.fname(i), "."+name) {
			fns = append(fns, i)
		} else if strings.Contains(strings.ToLower(full), strings.ToLower(name)) {
			near = append(near, ix.fname(i))
		}
	}
	if fns != nil {
		return fns, nil
	}
	if near != nil {
		return nil, fmt.Errorf("the index has no function %s. Did you mean %s?", name, listed(near))
	}
	why := ""
	if ix.Tool == "" {
		why = ", which for " + ix.Lang.Name + " has only those of its recordings"
	}
	return nil, fmt.Errorf("the index has no function %s%s", name, why)
}

// fnAt is the innermost function around a line, or -1.
func (ix *Index) fnAt(file string, line int) int {
	best := -1
	for i, f := range ix.Fns {
		if f.File == file && f.Line <= line && line <= f.End && !f.Old && (best < 0 || f.Line > ix.Fns[best].Line || f.Line == ix.Fns[best].Line && f.End < ix.Fns[best].End) {
			best = i
		}
	}
	return best
}

func (p part) each(all int, f func(int)) {
	if len(p) > 1 {
		for _, k := range p[1:] {
			f(k)
		}
		return
	}
	for k := range all {
		f(k)
	}
}
func (p part) n(all int) int {
	if len(p) > 1 {
		return len(p) - 1
	}
	return all
}

// better orders the tests of a function for who wants to understand it: those that are up to date and passed, then those that
// run most of it, then those that reach the fewest functions altogether, as they have the least to do with anything else.
func (ix *Index) better(a, b Hit) int {
	bad := func(h Hit) (n int) {
		if h.Old {
			n = 2
		}
		if h.Test >= 0 && ix.Tests[h.Test].Result != "passed" {
			n++
		}
		return
	}
	return cmp.Or(bad(a)-bad(b), b.Ran-a.Ran, a.Fns-b.Fns, a.Test-b.Test, a.Recording-b.Recording)
}

const betterSays = "up to date and passed, then most of the function run, then the fewest other functions"

// line is what is known of a line of the code as it is now. That a test reaches it means that it began the piece of code that the line is
// in. Only a recording tells whether an error left that before the line.
func (ix *Index) line(file string, line int) Reach {
	src, ok := ix.text[file]
	if !ok {
		return Reach{State: unknown, Why: "the index doesn't have this file", Fn: -1}
	}
	if ix.code == nil {
		ix.code = map[string][][]int{}
	}
	cols, ok := ix.code[file]
	if !ok { // where each line has code
		what, at := coding(src, ix.Lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")]), 0
		for _, l := range strings.Split(src, "\n") {
			var c []int
			for i := range len(l) {
				if what[at+i] != 0 && (i == 0 || what[at+i-1] == 0) {
					c = append(c, i+1)
				}
			}
			cols, at = append(cols, c), at+len(l)+1
		}
		ix.code[file] = cols
	}
	if line < 1 || line > len(cols) {
		return Reach{State: unknown, Why: fmt.Sprintf("the file has %d lines", len(cols)), Fn: -1}
	}
	fn := ix.fnAt(file, line)
	if len(cols[line-1]) == 0 {
		return Reach{State: noCode, Fn: fn}
	}
	if w := ix.Files[file].Why; w != "" {
		return Reach{State: unknown, Why: w, Fn: fn}
	}
	if fn < 0 {
		return Reach{State: unknown, Why: "it isn't in a function, and only those are counted", Fn: fn}
	}
	var out Reach
	found := false
	for i, f := range ix.Fns {
		if f.File != file || f.Line > line || f.End < line {
			continue
		}
		var on []int
		for k, p := range f.Pieces {
			if slices.ContainsFunc(cols[line-1], func(c int) bool {
				at := [2]int{line, c}
				return !before(at, [2]int{p[0], p[1]}) && before(at, [2]int{p[2], p[3]})
			}) {
				on = append(on, k)
			}
		}
		if on == nil {
			continue
		}
		if r := ix.reachOf(i, on); !found {
			out, found = r, true
		} else { // a line with a function in it
			out = both(out, r, ix)
		}
	}
	if found {
		out.Fn = fn
		return out
	}
	if f := ix.Fns[fn]; line <= f.Body { // the signature
		return ix.reach(fn)
	}
	return Reach{State: unknown, Why: "the coverage doesn't tell of this line", Fn: fn}
}

// both puts together what is known of two pieces of a line: something on it ran if any did.
func both(a, b Reach, ix *Index) Reach {
	order := []string{reached, unknown, atStart, unreached}
	if slices.Index(order, b.State) < slices.Index(order, a.State) {
		a.State, a.Why, a.Apart = b.State, b.Why, b.Apart
	} else if a.State == b.State && a.Apart && !b.Apart { // for that one there is another reason
		a.Why, a.Apart = b.Why, false
	}
	for _, h := range b.Hits {
		if i := slices.IndexFunc(a.Hits, func(x Hit) bool { return x.Test == h.Test }); i < 0 {
			a.Hits = append(a.Hits, h)
		} else if a.Hits[i].Old && !h.Old {
			a.Hits[i] = h
		}
	}
	slices.SortStableFunc(a.Hits, ix.better)
	for _, t := range b.Maybe {
		if !slices.Contains(a.Maybe, t) {
			a.Maybe = append(a.Maybe, t)
		}
	}
	return a
}

// pieces is what is known of each piece of a function, in the order of Fns[fn].Pieces: which of its branches no test runs.
func (ix *Index) pieces(fn int) []Reach {
	out := make([]Reach, len(ix.Fns[fn].Pieces))
	for k := range out {
		out[k] = ix.reachOf(fn, []int{k})
	}
	return out
}

// test is the place of a test in Tests, or -1.
func (ix *Index) test(id string) int {
	if id == "" {
		return -1
	}
	if i, ok := ix.at[id]; ok && i < len(ix.Tests) && ix.Tests[i].ID == id {
		return i
	}
	return slices.IndexFunc(ix.Tests, func(t IndexTest) bool { return t.ID == id })
}

// runs is what to give to record for one test.
func (ix *Index) runs(test int) (run, pkg string) {
	t := ix.Tests[test]
	if ix.Lang.ID == "go" {
		return "^" + t.Name + "$", t.Pkg
	}
	return t.Name, t.Pkg
}

// edges are all calls between functions that recordings have, each with where it was seen. Those that are as they are now come first in Seen.
func (ix *Index) edges() []Edge {
	at, out := map[[2]int]int{}, []Edge{}
	for i, x := range ix.Recordings {
		for _, e := range x.Edges {
			from, to := -1, x.at[e.To]
			if e.From >= 0 {
				if from = x.at[e.From]; from < 0 {
					continue
				}
			}
			if to < 0 {
				continue
			}
			k := [2]int{from, to}
			if _, ok := at[k]; !ok {
				at[k] = len(out)
				out = append(out, Edge{From: from, To: to})
			}
			p := Sighting{Recording: i, Call: e.Call, Line: e.Line, Via: e.Via, Go: e.Go, Counted: e.Counted, N: e.N, Old: x.apart(e)}
			out[at[k]].Seen = append(out[at[k]].Seen, p)
		}
	}
	rank := func(p Sighting) int {
		n := 0
		if p.Old {
			n = 2
		}
		if p.Counted {
			n++
		}
		return n
	}
	for _, e := range out {
		slices.SortStableFunc(e.Seen, func(a, b Sighting) int { return rank(a) - rank(b) })
	}
	slices.SortFunc(out, func(a, b Edge) int { return cmp.Or(a.From-b.From, a.To-b.To) })
	return out
}

// sourceSum is the hash of some lines, or empty if they aren't there.
func sourceSum(src string, from, to int) string {
	return sumOfLines(strings.Split(src, "\n"), from, to)
}

func sumOfLines(l []string, from, to int) string {
	if from < 1 || to < from || to > len(l) {
		return ""
	}
	return hash([]byte(strings.Join(l[from-1:to], "\n")))
}

// PackageEdge are the edges from one package to another one.
type PackageEdge struct {
	From, To string
	Edges    []Edge
}

func (ix *Index) packageEdges() (out []PackageEdge) {
	at := map[[2]string]int{}
	for _, e := range ix.edges() {
		if e.From < 0 || ix.Fns[e.From].Pkg == ix.Fns[e.To].Pkg {
			continue
		}
		k := [2]string{ix.Fns[e.From].Pkg, ix.Fns[e.To].Pkg}
		if _, ok := at[k]; !ok {
			at[k] = len(out)
			out = append(out, PackageEdge{From: k[0], To: k[1]})
		}
		out[at[k]].Edges = append(out[at[k]].Edges, e)
	}
	slices.SortFunc(out, func(a, b PackageEdge) int {
		return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To))
	})
	return out
}

// Seen is a recording that has calls of a function.
type Seen struct {
	Recording int
	Fn        int    // the function in Fns of its trace, for Node.Fn
	Calls     int    // recorded
	First     int    // the first of them, or -1
	Counted   int    // those that were only counted
	Old       bool   // what it did there isn't what it does now, and
	Why       string // why
}

// recordingsOf are the recordings with calls of a function, those of the code as it is now first.
func (ix *Index) recordingsOf(fn int) (out []Seen) {
	for i, x := range ix.Recordings {
		if k := slices.Index(x.at, fn); k >= 0 && x.Fns[k].Calls+x.Fns[k].Counted > 0 {
			f := x.Fns[k]
			out = append(out, Seen{i, f.At, f.Calls, f.First, f.Counted, x.lapsed(k).key != "", x.lapsed(k).why})
		}
	}
	slices.SortStableFunc(out, func(a, b Seen) int { return map[bool]int{true: 1}[a.Old] - map[bool]int{true: 1}[b.Old] })
	return out
}

// recording is the path of a recording, for -t and for pages.
func (ix *Index) recording(i int) (string, error) {
	home, err := indexHome(ix.Dir)
	return filepath.Join(home, filepath.FromSlash(ix.Recordings[i].File)), err
}

// trace opens a recording. The IDs of calls that the index has are only right for the file as it was then.
func (ix *Index) trace(i int) (*Trace, error) {
	p, err := ix.recording(i)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	t := &Trace{}
	if err := json.Unmarshal(b, t); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if t.Version != version {
		return nil, fmt.Errorf("%s was made by another version of codetrace. Record it again", p)
	}
	if callsSum(t) != ix.Recordings[i].Sum {
		return nil, fmt.Errorf("%s isn't the recording that the index knows. codetrace index add takes it in again", p)
	}
	return t, nil
}
