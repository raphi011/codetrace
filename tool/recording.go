package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The contract between the core and the languages. ADAPTERS.md describes it.

const format = 2

// callLimit is how many calls of one function a test records.
const callLimit = 1000

// objectLimit is how many objects a process of the test numbers. With 0, which only tests change, each recorder has its own.
var objectLimit = 0

// logLimit is how much one process may log. An adapter stops there, and the core says what it was.
const logLimit = 500 << 20

// adapter knows how to run and to record a test of one language.
type adapter interface {
	name() string
	language() (Language, error)
	begin(Request) (session, error) // finds the build and prepares what the runs need
}

// session is one recording. The core lets the test run untouched, then recorded, and then asks for what they left.
type session interface {
	test(record bool) (said, error) // a test that fails is no error. With record it leaves its events in Request.Out/events
	finish(check bool) (*Program, *Coverage, error)
}

// said is how a run of the test went.
type said struct {
	Test    string   `json:"test"`    // passed or failed, or nothing if the adapter doesn't tell
	Late    bool     `json:"late"`    // the time was over
	Failed  []string `json:"failed"`  // the names of those tests that failed, if the adapter tells
	Message string   `json:"message"` // why it failed, in a few lines
	Output  string   `json:"output"`  // what else it printed, for the terminal
}

var adapters = []adapter{golang{}, jvm{}, python{}, csharp{}}

type Request struct {
	Format  int      `json:"format"`
	Step    string   `json:"step,omitempty"` // for programs: describe, plain, record or finish
	Dir     string   `json:"dir"`
	Home    string   `json:"home"`  // where the code is, if dir is in a copy of it for a review
	Files   []string `json:"files"` // the module's own source, without what -skip leaves out
	Pkg     string   `json:"pkg"`
	Run     string   `json:"run"`
	Redact  string   `json:"redact"`            // see portable
	RE2     string   `json:"re2"`               // the same for engines without lookarounds, as the user wrote it. Case doesn't matter
	Timeout int      `json:"timeout"`           // seconds, for each run of the test
	Calls   int      `json:"calls"`             // how many calls of a function to record
	Objects int      `json:"objects,omitempty"` // how many objects to number, if it isn't as many as the adapter can
	Check   bool     `json:"check"`             // for finish: whether both runs came to their end, so that a comparison makes sense
	Out     string   `json:"out"`               // for the recording
	Work    string   `json:"work"`              // for whatever the adapter needs

	again *readied // for one that is built in: what it prepared before for the same code
}

// readied keeps what an adapter prepares for a recording, for more of the same code. Only who knows that it is the same gives one.
type readied struct {
	code string // names all that is in dir
	made map[string]any
}

// hiding is the request with what the user gave as -redact.
func (r Request) hiding(s string) (Request, error) {
	if s == "" {
		return r, nil
	}
	p, err := portable(s)
	r.Redact, r.RE2 = p, s
	return r, err
}

func (r Request) limit() time.Duration {
	if r.Timeout <= 0 {
		return defaultLimit
	}
	return time.Duration(r.Timeout) * time.Second
}

// recording is what an adapter left, once it is known to hold together.
type recording struct {
	*Program
	events    []event
	coverage  *Coverage
	test, why string // passed or failed if the adapter tells, and what a failed test said
	took      took
}

// took is how long the test ran on its own and recorded, both with the build that runs it.
type took struct{ alone, recorded time.Duration }

// slack is what a recording may take longer in any case: it has more to build and to start.
var slack = 10 * time.Second

func (t took) limit() time.Duration { return 3*t.alone + slack }
func (t took) slow() bool           { return t.recorded > t.limit() }
func (t took) String() string {
	return fmt.Sprintf("%.1fs on its own and %.1fs recorded", t.alone.Seconds(), t.recorded.Seconds())
}

// make runs the test twice and reads what came of it. The adapters only run it, all that is said about the runs is said here.
func (r Request) make(a adapter, l Language) (*recording, error) {
	if (r.Redact == "") != (r.RE2 == "") {
		return nil, errors.New("only one of redact and re2 is set, so some adapter would hide nothing")
	}
	texts := map[string]string{} // before the test, which may write files
	for _, f := range r.Files {
		b, err := os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		texts[f] = string(b)
	}
	s, err := a.begin(r)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(r.Out, "events"), 0o700); err != nil {
		return nil, err
	}
	var runs [2]said
	var times [2]time.Duration
	late := overdue{r.limit()}.Error()
	for i := range runs {
		x, began := &runs[i], time.Now()
		if *x, err = s.test(i == 1); errors.As(err, new(overdue)) {
			x.Late = true
		} else if err != nil {
			return nil, err
		}
		times[i] = time.Since(began)
		if x.Output = ends(x.Output); r.Redact != "" {
			x.Message, x.Output = "", heldBack
		}
		if x.Late {
			x.Test, x.Message, x.Output = "failed", late, late
		}
	}
	alone, rec, notes := runs[0], runs[1], []string(nil)
	warn := func(n, more string) {
		notes = append(notes, n)
		fmt.Fprintf(os.Stderr, "WARNING: %s\n%s", n, more)
	}
	broke, healed := others(alone, rec), others(rec, alone)
	who := func(s []string, did, but, so string) string {
		name := map[bool]string{true: "The test ", false: "The tests "}[len(s) == 1] + strings.Join(few(s), ", ")
		if r.Redact != "" { // a name can hold what the test gets
			name = fmt.Sprintf("%d of the tests", len(s))
		}
		its, it, was := "its", "it", "was"
		if len(s) > 1 {
			its, it, was = "their", "they", "were"
		}
		return fmt.Sprintf("%s %s on %s own and %s while %s %s recorded"+so, name, did, its, but, it, was, it)
	}
	switch {
	case rec.Late:
		warn("The test was stopped after "+brisk(r.limit())+", the time limit. What it did until then is recorded. -timeout allows more.", "")
	case broke != nil || healed != nil:
		if broke != nil {
			warn(who(broke, "passed", "failed", ": tracing probably changed what %s did, unless that happens now and then anyway."), rec.Output+"\n")
		}
		if healed != nil {
			warn(who(healed, "failed", "passed", ", so this isn't the run where %s failed."), alone.Output+"\n")
		}
	case rec.Test == "failed" && alone.Test == "passed":
		warn("The test passed on its own and failed while it was recorded: tracing probably changed what it did, unless it fails now and then anyway.", rec.Output+"\n")
	case rec.Test == "passed" && alone.Test == "failed":
		warn("The test failed on its own and passed while it was recorded, so this isn't the run that failed.", alone.Output+"\n")
	case rec.Test == "failed":
		fmt.Fprintf(os.Stderr, "note: the test failed, tracing it anyway:\n%s\n", rec.Output)
	}
	spent := took{times[0], times[1]}
	if spent.slow() && !rec.Late {
		fmt.Fprintf(os.Stderr, "note: this took %s\n", spent)
	}
	p, c, err := s.finish(!alone.Late && !rec.Late)
	if err != nil {
		return nil, err
	}
	x := &recording{Program: p, coverage: c, test: rec.Test, took: spent}
	if alone.Test == "failed" {
		x.test = "failed"
	}
	if x.test == "failed" {
		x.why = cut(cmp.Or(rec.Message, alone.Message), 1000)
	}
	p.late = rec.Late
	p.Format, p.Lang, p.Notes = format, l.Lang, append(notes, p.Notes...)
	for f := range p.Files { // what a reader sees is what is there, whatever the adapter says
		s, ok := texts[f]
		if !ok {
			return nil, fmt.Errorf("the recording of the %s adapter: program.json: files: %q isn't one of those in the request", a.name(), f)
		}
		p.Files[f] = s
	}
	if !slices.ContainsFunc(adapters, func(b adapter) bool { return b.name() == a.name() }) {
		p.Lang.Tests = l.TestFiles
	}
	if err = x.check(r); errors.Is(err, errNothing) && rec.Late {
		err = fmt.Errorf("the test reached no code of this module in time: %s", late)
	} else if err != nil {
		err = fmt.Errorf("the recording of the %s adapter: %w", a.name(), err)
	}
	return x, err
}

// others are the tests that failed in run b and not in a, as far as both tell.
func others(a, b said) (names []string) {
	if a.Late || b.Late || b.Failed == nil || a.Failed == nil && a.Test != "passed" {
		return nil
	}
	for _, n := range b.Failed {
		if !slices.Contains(a.Failed, n) {
			names = append(names, n)
		}
	}
	return
}

const heldBack = "(What the test printed is held back, as -redact is set.)"

// ends is a long output's start and end: compilers and crashes say why first, tests last.
func ends(s string) string {
	if len(s) > 8000 {
		return s[:4000] + "\n…\n" + s[len(s)-4000:]
	}
	return s
}

// Program is what the code is.
type Program struct {
	Format  int                 `json:"format"`
	Module  string              `json:"module"`
	Command string              `json:"command"`
	Lang    Lang                `json:"-"` // of the Language
	Files   map[string]string   `json:"files"`
	Refs    map[string][][4]int `json:"refs"`
	Defs    []Def               `json:"defs"`
	Fns     []Fn                `json:"fns"`
	Segs    []Seg               `json:"segs"`
	Loops   []Loop              `json:"loops"`
	Flow    *Flow               `json:"flow,omitempty"`    // where values come from, if the adapter tells
	Notes   []string            `json:"notes,omitempty"`   // what else a reader should know, in sentences
	Starts  bool                `json:"starts,omitempty"`  // it marks what has no known start, and what a test did itself
	Whole   bool                `json:"whole,omitempty"`   // the log begins with the process, not only with the test
	Objects bool                `json:"objects,omitempty"` // values have the numbers of their objects

	late bool // the time was over
	full int  // so many objects had a number when a process gave no more, or 0
}
type Lang struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	PkgSep   string            `json:"pkgSep"`          // the short name of a package follows the last one
	Task     string            `json:"task"`            // what runs in parallel: goroutine, thread
	Panicked string            `json:"panicked"`        // how a call failed: panicked, threw an exception
	Nothing  []string          `json:"nothing"`         // its words for no value: nil
	Syntax   map[string]Syntax `json:"syntax"`          // by file extension
	Tests    []string          `json:"tests,omitempty"` // the testFiles of a program's Language, which add to those that are built in
}
type Syntax struct {
	Keywords []string    `json:"keywords"`
	Line     []string    `json:"line,omitempty"`   // starts of a comment to the end of the line
	Block    [][2]string `json:"block,omitempty"`  // start and end of other comments
	Nested   bool        `json:"nested,omitempty"` // block comments nest
	Strings  []Quote     `json:"strings,omitempty"`
	Regex    bool        `json:"regex,omitempty"` // has literals such as /a+/
}
type Quote struct {
	Open   string      `json:"open"`
	Close  string      `json:"close"`
	Escape bool        `json:"escape,omitempty"` // a backslash escapes
	Lines  bool        `json:"lines,omitempty"`  // may span lines
	Char   bool        `json:"char,omitempty"`   // holds one character, so Rust's 'a isn't one
	Holes  [][2]string `json:"holes,omitempty"`  // code inside, as in "${", "}". Without an end it is one name
}

// Coverage is an independent count of what ran.
type Coverage struct {
	Tool   string  `json:"tool"`
	Blocks []Block `json:"blocks"`
}

// Block is a place that the tool knows something about.
type Block struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Cols   []int  `json:"cols,omitempty"` // where on the line. With several, or none for the whole line, something ran if any of it did
	Hits   int    `json:"hits"`
	Counts bool   `json:"counts,omitempty"` // hits is how often the first place was reached, not only whether it was
}
type event struct {
	Q, G, ID, Tok int
	K, Via        string
	In, Out, N    []string
	CS            []string
	To, Col, Last int      // of what left a statement early
	Of, By, Count int      // of an o. By is -1 for the recorded call itself
	Set           []string // for each of N the object and its field that the line set, as 12.status, or nothing
	Back          bool     // of an e: an event loop called it back, and nobody knows who gave it that
	Own           bool     // of an e: the test made this call, and no recorded one led to it
	Lag           int      // events that others logged while the values were read
}

// word is a value in events.ndjson: as it is, or the id of an earlier t event that has it.
type word struct {
	s  string
	id int
}

func (t *word) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &t.s)
	}
	return json.Unmarshal(b, &t.id)
}
func (t word) MarshalJSON() ([]byte, error) {
	if t.id > 0 {
		return strconv.AppendInt(nil, int64(t.id), 10), nil
	}
	return json.Marshal(t.s)
}

// texts are those of the t events, by id.
type texts map[int]string

func (m texts) of(a []word) ([]string, error) {
	if a == nil {
		return nil, nil
	}
	s := make([]string, len(a))
	for i, t := range a {
		s[i] = t.s
		if t.id != 0 {
			v, ok := m[t.id]
			if !ok {
				return nil, fmt.Errorf("there is no text %d before it", t.id)
			}
			s[i] = v
		}
	}
	return s, nil
}

// pick finds the adapter by name, or by the closest build file in dir or above it.
func pick(lang, dir string) (adapter, error) {
	for _, a := range adapters {
		if a.name() == lang {
			return a, nil
		}
	}
	if lang != "" {
		n := "codetrace-lang-" + lang
		if strings.ContainsAny(lang, `/\`) {
			return nil, fmt.Errorf("-lang takes a name, not a path")
		}
		p, err := exec.LookPath(n)
		if err != nil {
			return nil, fmt.Errorf("-lang %s: it isn't built in, and there is no %s in PATH", lang, n)
		}
		return external{lang, p}, nil
	}
	for d := dir; ; d = filepath.Dir(d) {
		for _, a := range adapters {
			if l, err := a.language(); err == nil && exists(d, l.Detect...) {
				return a, nil
			}
		}
		if d == filepath.Dir(d) {
			return nil, fmt.Errorf("no build file of a known language in %s or above it. Name the language with -lang", dir)
		}
	}
}

// external is a program that is run for each step, with the request as JSON on stdin.
type external struct{ lang, path string }

func (e external) name() string { return e.lang }

func (e external) step(r Request, step string, limit time.Duration) error {
	r.Format, r.Step = format, step
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	c := exec.Command(e.path)
	c.Dir, c.Stdin, c.Stdout, c.Stderr = r.Dir, strings.NewReader(string(b)), os.Stderr, os.Stderr
	if err := runLimited(c, limit, nil); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(e.path), err)
	}
	return nil
}

func (e external) language() (l Language, err error) {
	tmp, err := scratch()
	if err != nil {
		return l, err
	}
	defer wipe(tmp)
	if err := e.step(Request{Out: tmp}, "describe", time.Minute); err != nil {
		return l, err
	}
	if err = readJSON(tmp, "language.json", &l); err == nil {
		err = l.check()
	}
	if err != nil {
		err = fmt.Errorf("the language of the %s adapter: %w", e.lang, err)
	}
	return l, err
}

func (e external) begin(r Request) (session, error) { return steps{e, r}, nil }

type steps struct {
	external
	r Request
}

func (s steps) test(record bool) (x said, err error) {
	step := map[bool]string{false: "plain", true: "record"}[record]
	if err := os.RemoveAll(filepath.Join(s.r.Out, "said.json")); err != nil {
		return x, err
	}
	if err := s.step(s.r, step, s.r.limit()+time.Minute); err != nil {
		return x, err
	}
	if err = readJSON(s.r.Out, "said.json", &x); err != nil {
		return x, fmt.Errorf("%s: %s: %w", filepath.Base(s.path), step, err)
	}
	if x.Test != "" && x.Test != "passed" && x.Test != "failed" {
		return x, fmt.Errorf("said.json: test can be passed or failed, not %q", x.Test)
	}
	return x, nil
}

func (s steps) finish(check bool) (*Program, *Coverage, error) {
	s.r.Check = check
	if err := s.step(s.r, "finish", 5*time.Minute); err != nil {
		return nil, nil, err
	}
	p, c := &Program{}, &Coverage{}
	if err := readJSON(s.r.Out, "program.json", p); err != nil {
		return nil, nil, err
	}
	if p.Format != format {
		return nil, nil, fmt.Errorf("program.json: format %d, this codetrace reads %d", p.Format, format)
	}
	if err := readJSON(s.r.Out, "coverage.json", c); errors.Is(err, fs.ErrNotExist) {
		return p, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	return p, c, nil
}

func writeJSON(dir, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), b, 0o600)
}

func readJSON(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return notLeft(name)
	} else if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// notLeft is a file that a program should have left.
type notLeft string

func (m notLeft) Error() string   { return "it ended well, but left no " + string(m) }
func (notLeft) Is(err error) bool { return err == fs.ErrNotExist }

// check reads the events and makes sure that all of it holds together, so that nothing after it has to.
func (x *recording) check(r Request) (err error) {
	p := x.Program
	// What is empty may be missing. The page wants all of it.
	p.Refs, p.Lang.Syntax = orEmpty(p.Refs), orEmpty(p.Lang.Syntax)
	p.Defs, p.Loops = append([]Def{}, p.Defs...), append([]Loop{}, p.Loops...)
	for i := range p.Fns {
		p.Fns[i].Params, p.Fns[i].Results = append([]string{}, p.Fns[i].Params...), append([]string{}, p.Fns[i].Results...)
	}
	if err := p.check(); err != nil {
		return fmt.Errorf("program.json: %w", err)
	}
	if err := p.events(x, filepath.Join(r.Out, "events")); err != nil {
		return err
	}
	if s := p.limited(x.events, r.Calls); s != "" {
		p.Notes = append(p.Notes, s)
	}
	c := x.coverage
	if c == nil {
		return nil
	}
	if c.Tool == "" {
		return fmt.Errorf("coverage.json: it doesn't name its tool")
	}
	for i, b := range c.Blocks {
		if n := p.lines(b.File); n > 0 && (b.Line < 1 || b.Line > n || b.Hits < 0 || slices.ContainsFunc(b.Cols, func(c int) bool { return c < 1 })) {
			return fmt.Errorf("coverage.json: blocks[%d]: %s has no line %d columns %d with %d hits", i, b.File, b.Line, b.Cols, b.Hits)
		}
		if b.Counts && len(b.Cols) == 0 {
			return fmt.Errorf("coverage.json: blocks[%d]: %s:%d: a count needs a place in cols", i, b.File, b.Line)
		}
	}
	return nil
}

// limited names the functions that were called more often than they are recorded.
func (p *Program) limited(es []event, most int) string {
	n := map[int][2]int{} // all calls, and those that are recorded
	for _, e := range es {
		switch x := n[e.ID]; e.K {
		case "e":
			n[e.ID] = [2]int{x[0] + 1, x[1] + 1}
		case "o":
			n[e.ID] = [2]int{x[0] + e.Count, x[1]}
		}
	}
	maps.DeleteFunc(n, func(_ int, x [2]int) bool { return x[0] == x[1] })
	if len(n) == 0 {
		return ""
	}
	var s []string
	for _, i := range slices.SortedFunc(maps.Keys(n), func(a, b int) int { return cmp.Or(n[b][0]-n[a][0], a-b) }) {
		s = append(s, fmt.Sprintf("%s was called %d times, %d recorded", strings.TrimPrefix(p.Fns[i].Pkg+"."+p.Fns[i].Name, "."), n[i][0], n[i][1]))
	}
	return fmt.Sprintf("A test records the first %d calls of a function. Later ones and all that they call are counted, not recorded: %s.", most, strings.Join(few(s), ", "))
}

func orEmpty[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

func (p *Program) lines(file string) int {
	s, ok := p.Files[file]
	if !ok {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func (p *Program) check() error {
	for f := range p.Files {
		if !filepath.IsLocal(f) || strings.Contains(f, "\\") {
			return fmt.Errorf("files: %q isn't a path inside the module with forward slashes", f)
		}
	}
	for i, f := range p.Fns {
		if _, ok := p.Files[f.File]; !ok {
			return fmt.Errorf("fns[%d] %s: %q isn't in files", i, f.Name, f.File)
		}
	}
	c := code{p.Files, p.Refs, p.Defs, p.Fns, p.Segs, p.Loops}
	if err := c.check(); err != nil || p.Flow == nil {
		return err
	}
	return p.Flow.check(c)
}

var errNothing = errors.New("nothing was recorded: does -run match a test, and does it reach code in this module?")

// events reads what the processes logged, one file for each, in the order of their names. What depends on the order of events is build's to check.
func (p *Program) events(x *recording, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		return err
	}
	slices.Sort(files)
	var pastObject, mostObject int
	var past, most event // the largest numbers of the files before, and of all so far
	for _, name := range files {
		i, err := os.Stat(name)
		if err != nil {
			return err
		}
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		if i.Size() >= logLimit {
			err = p.tooMuch(f, nil)
			f.Close()
			return err
		}
		known, last := texts{}, 0
		r := bufio.NewReaderSize(f, 1<<16)
		for n := 1; err == nil; n++ {
			var line []byte
			if line, err = r.ReadBytes('\n'); len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			e, bad := p.event(line, known)
			if bad == nil && e.Q <= last {
				bad = fmt.Errorf("q must rise, the one before was %d", last)
			}
			if bad != nil && err == io.EOF && !json.Valid(line) {
				x.Notes = append(x.Notes, "A process of the test ended abruptly, so the last that it did may be missing.")
				break
			}
			if bad != nil {
				f.Close()
				return fmt.Errorf("events/%s:%d: event %d (%s): %w", filepath.Base(name), n, e.Q, e.K, bad)
			}
			last = e.Q
			if e.K == "t" {
				continue
			}
			if e.K == "u" {
				p.full = cmp.Or(p.full, e.ID)
				continue
			}
			if e.Q, e.G = e.Q+past.Q, e.G+past.G; e.Tok > 0 {
				e.Tok += past.Tok
			}
			if e.Of > 0 {
				e.Of += past.Q
			}
			if p.Objects && len(files) > 1 {
				e.shift(pastObject, &mostObject)
			}
			most.Q, most.G, most.Tok = max(most.Q, e.Q), max(most.G, e.G), max(most.Tok, e.Tok)
			x.events = append(x.events, e)
		}
		f.Close()
		if err != nil && err != io.EOF {
			return err
		}
		past, pastObject = most, mostObject
	}
	if len(x.events) == 0 {
		return errNothing
	}
	return nil
}

// event reads one line. The texts are those of its process.
func (p *Program) event(line []byte, known texts) (event, error) {
	var x struct {
		Q, G, ID, Tok, To, Col, Of, Last int
		Own, Back                        bool
		Lag                              int
		Set                              []string
		K, Via                           string
		In, Out, N, CS                   []word
		Count                            int
		By                               *int
	}
	err := json.Unmarshal(line, &x)
	if x.Lag < 0 || x.Lag >= max(x.Q, 1) {
		return event{Q: x.Q, K: x.K}, fmt.Errorf("lag %d is no number of events before it", x.Lag)
	}
	e := event{Q: x.Q, G: x.G, ID: x.ID, Tok: x.Tok, K: x.K, Via: x.Via, To: x.To, Col: x.Col, Last: x.Last, Of: x.Of, By: -1, Count: x.Count, Set: x.Set, Own: x.Own, Back: x.Back, Lag: x.Lag}
	if err != nil {
		return e, err
	}
	if x.By != nil {
		e.By = *x.By
	}
	var errs [4]error
	e.In, errs[0] = known.of(x.In)
	e.Out, errs[1] = known.of(x.Out)
	e.N, errs[2] = known.of(x.N)
	e.CS, errs[3] = known.of(x.CS)
	if err := errors.Join(errs[:]...); err != nil {
		return e, err
	}
	switch e.K {
	case "e", "x", "p", "s", "r", "d":
		if e.ID < 0 || e.ID >= len(p.Fns) {
			return e, fmt.Errorf("there is no fns[%d]", e.ID)
		}
		if k := len(p.Fns[e.ID].Params); len(e.In) > k {
			return e, fmt.Errorf("%d values for the %d params of %s", len(e.In), k, p.Fns[e.ID].Name)
		}
		if e.Tok <= 0 && (e.K == "s" || e.K == "r" || e.K == "d") {
			return e, fmt.Errorf("it needs a tok above 0")
		}
		if e.K == "p" && len(e.Out) > 1 {
			return e, fmt.Errorf("out is the one thing that was thrown")
		}
	case "b", "h":
		if e.ID < 0 || e.ID >= len(p.Segs) || e.Count < 0 {
			return e, fmt.Errorf("there is no segs[%d]", e.ID)
		}
	case "o":
		if e.ID < 0 || e.ID >= len(p.Fns) || e.By < -1 || e.By >= len(p.Fns) {
			return e, fmt.Errorf("there is no fns[%d] or fns[%d]", e.ID, e.By)
		}
		if e.Count < 1 || e.Of < 0 || e.Of >= e.Q {
			return e, fmt.Errorf("it needs a count above 0, and the q of an earlier e in of, or none")
		}
	case "j": // its lines are checked with the call it is in
	case "v":
		if len(e.N) != len(e.In) {
			return e, fmt.Errorf("%d names for %d values", len(e.N), len(e.In))
		}
		if err := setsFields(e); err != nil {
			return e, err
		}
	case "g":
		if e.Tok <= 0 {
			return e, fmt.Errorf("it needs a tok above 0")
		}
	case "t":
		if e.ID <= 0 || len(e.In) != 1 {
			return e, fmt.Errorf("it needs an id above 0 and one text")
		}
		known[e.ID] = e.In[0]
	case "u":
		if e.ID <= 0 || !p.Objects {
			return e, fmt.Errorf("it needs an id above 0, how many objects have a number, and objects in program.json")
		}
	default:
		return e, fmt.Errorf("unknown kind")
	}
	return e, nil
}

// tooMuch names what filled the log. ids are the functions as the log has them, if they aren't those of p.
func (p *Program) tooMuch(r io.Reader, ids map[int]int) error {
	size, files, all, before := map[int]int{}, map[string]int{}, 0, 0
	open := map[int][]int{} // functions by thread
	for d := bufio.NewReader(r); ; {
		line, err := d.ReadBytes('\n')
		var e struct {
			G, ID int
			K     string
		}
		if err != nil || json.Unmarshal(line, &e) != nil {
			break
		}
		if ids != nil {
			e.ID = ids[e.ID]
		}
		before += len(line) // a text belongs to what uses it next
		s := open[e.G]
		if e.K == "e" || e.K == "r" {
			s = append(s, e.ID)
		}
		if e.K == "t" || len(s) == 0 {
			continue
		}
		size[s[len(s)-1]] += before
		all, before = all+before, 0
		if e.K == "x" || e.K == "p" || e.K == "s" {
			s = s[:len(s)-1]
		}
		open[e.G] = s
	}
	names := map[string][]string{}
	for _, i := range slices.SortedFunc(maps.Keys(size), func(a, b int) int { return cmp.Or(size[b]-size[a], a-b) }) {
		if i >= 0 && i < len(p.Fns) {
			f := p.Fns[i]
			if files[f.File] += size[i]; len(names[f.File]) < 3 {
				names[f.File] = append(names[f.File], f.Name)
			}
		}
	}
	s := fmt.Sprintf("the test does too much to record, over %d MB. Pick a smaller one, or leave out files with -skip. The most is from:", logLimit>>20)
	top := slices.SortedFunc(maps.Keys(files), func(a, b string) int { return cmp.Or(files[b]-files[a], strings.Compare(a, b)) })
	for _, f := range top[:min(4, len(top))] {
		s += fmt.Sprintf("\n  %2d%%  -skip '%s'  %s", files[f]*100/max(all, 1), regexp.QuoteMeta(f), strings.Join(names[f], ", "))
	}
	return errors.New(s)
}

// site finds the innermost of the call sites that is inside f.
func site(cs []string, f Fn) int {
	for _, c := range cs {
		i := strings.LastIndexByte(c, ':')
		if i < 0 {
			continue
		}
		if l, _ := strconv.Atoi(c[i+1:]); c[:i] == f.File && l >= f.Line && l <= f.End {
			return l
		}
	}
	return 0
}
