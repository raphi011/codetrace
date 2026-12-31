// codetrace records what one test really did, lets an agent explain it with
// checked notes, and shows the result as one readable page.
// An adapter does the recording, and all that knows a language is in there.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const version = 4 // of the trace file

type Fn struct {
	Name    string   `json:"name"`
	Pkg     string   `json:"pkg"`
	File    string   `json:"file"`
	Line    int      `json:"line"` // declaration
	Body    int      `json:"body"` // line of the opening brace
	End     int      `json:"end"`
	Params  []string `json:"params"`
	Results []string `json:"results"`
	Seg     int      `json:"seg"`
	Recv    bool     `json:"recv,omitempty"` // params[0] is the receiver
	Lit     bool     `json:"lit,omitempty"`  // a function in a function
	Of      string   `json:"of,omitempty"`   // the named function around it
	Defer   bool     `json:"defer,omitempty"`
}
type Seg struct {
	Fn int    `json:"fn"`
	A  [2]int `json:"a"` // start line, col
	B  [2]int `json:"b"` // end, exclusive

	Under *int `json:"under,omitempty"` // it can run without a start, if the segment with this index did. Then nothing tells

	Part bool `json:"part,omitempty"` // of an expression: what is around it goes on after it
}
type Loop struct {
	Fn   int `json:"fn"`
	Line int `json:"line"`
	Body int `json:"body"`
	End  int `json:"end"`
	Seg  int `json:"seg"`

	After []string `json:"after,omitempty"` // names whose v of its first line tells what they have after a round, not at its start
}
type Def struct {
	Kind string `json:"kind,omitempty"` // type, func, field, const, var, param or package
	Sig  string `json:"sig"`
	Name string `json:"name,omitempty"` // a short title, else the start of sig
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	URL  string `json:"url,omitempty"`
}
type Node struct {
	Fn      int      `json:"fn"`
	Up      int      `json:"up"`
	At      int      `json:"at"` // position in the parent's order of events
	From    int      `json:"from"`
	To      int      `json:"to"`
	G       int      `json:"g"`
	Line    int      `json:"line,omitempty"` // call site in the parent
	Via     string   `json:"via,omitempty"`
	Past    bool     `json:"past,omitempty"` // other code that isn't recorded is between its caller and it, such as a test's
	Go      bool     `json:"go,omitempty"`
	Bg      bool     `json:"bg,omitempty"`    // of a goroutine from before the focus, placed by time
	Main    bool     `json:"main,omitempty"`  // the focus
	Own     bool     `json:"own,omitempty"`   // nothing here made it: the adapter knows that the test did
	Back    bool     `json:"back,omitempty"`  // a loop called it back: who gave it that isn't known
	On      int      `json:"on,omitempty"`    // the event that began the call it ran in on the same thread, where another one started it
	Outer   bool     `json:"outer,omitempty"` // nothing here made it: code of the project that isn't recorded did, on the same thread, such as a test
	In      []string `json:"in"`
	Out     []string `json:"out"`
	Post    []string `json:"post"`
	Panic   int      `json:"panic,omitempty"` // line where a panic or an exception left it
	Threw   string   `json:"threw,omitempty"` // the panic or exception
	Waits   [][3]int `json:"waits,omitempty"` // suspended from, to, at line
	Stops   []stop   `json:"stops,omitempty"` // when it left a segment early
	Open    bool     `json:"open,omitempty"`
	Dropped bool     `json:"dropped,omitempty"` // suspended and never resumed, such as a cancelled task
	Segs    [][2]int `json:"segs"`              // segment, seq
	Vals    []Val    `json:"vals"`
	Rest    []Rest   `json:"rest,omitempty"` // calls that were counted, not recorded

	saw  []sighting        // objects in its values, until their history is known
	left map[int][]leaving // by when a segment started: how it was left early
	made [][2]int          // where it made calls, and when
}

// stop is when a call left a segment early, after which line, the line where it went on, or 0, or untold if nothing tells,
// and the column that it left, or 0. A file has that only where there is one.
type stop [4]int

func (s stop) MarshalJSON() ([]byte, error) {
	if s[3] == 0 {
		return json.Marshal(s[:3])
	}
	return json.Marshal([4]int(s))
}

// Rest are calls of a function that a call made, itself or through others that aren't recorded either.
type Rest struct {
	Q    int  `json:"q"` // after them
	Fn   int  `json:"fn"`
	Line int  `json:"line,omitempty"` // where the call made them itself
	By   int  `json:"by"`             // or the function that did, else -1
	N    int  `json:"n"`
	Own  bool `json:"own,omitempty"` // a test made them itself
}
type Val struct {
	Q    int      `json:"q"`
	Line int      `json:"line"`
	N    []string `json:"n"`
	V    []string `json:"v"`
}
type Trace struct {
	Version int                 `json:"version"`
	Title   string              `json:"title"`
	Module  string              `json:"module"`
	Root    string              `json:"root"`
	Command string              `json:"command"`
	Lang    Lang                `json:"lang"`
	Date    string              `json:"date"`
	Git     *Git                `json:"git,omitempty"`
	Check   Check               `json:"check"`
	Files   map[string]string   `json:"files"`
	Refs    map[string][][4]int `json:"refs"` // line, col (bytes), length, def
	Defs    []Def               `json:"defs"`
	Fns     []Fn                `json:"fns"`
	Segs    []Seg               `json:"segs"`
	Loops   []Loop              `json:"loops"`
	Flow    *Flow               `json:"flow,omitempty"` // if the adapter tells where values come from
	Nodes   []Node              `json:"nodes"`
	Rest    []Rest              `json:"rest,omitempty"`      // calls from outside that were counted, not recorded
	Unknown []string            `json:"uncounted,omitempty"` // functions with calls that weren't even counted
	Objects *Objects            `json:"objects,omitempty"`   // nil if nothing tells them apart
	Notes   Notes               `json:"notes"`
	Test    string              `json:"test,omitempty"`    // passed or failed, if the adapter tells
	Why     string              `json:"why,omitempty"`     // what a failed test said
	Made    *MadeWith           `json:"made,omitempty"`    // nil if it's from before that was written down
	Against *Against            `json:"against,omitempty"` // a later run that doesn't bear out its story
	Look    *Look               `json:"look,omitempty"`    // its story was written for another recording, and nobody has said yet that it's about the same calls

	quiet  map[int]int   // how often segments ran in calls that aren't recorded, or -1 where that isn't known
	odd    []string      // what contradicts itself in it
	known  *knownLines   // its lines, once they were needed
	jumps  map[int][]int // the j of each call, also those that left nothing out
	after  *Trace        // the run with the fix, while a finding is checked
	family [][]int       // see kidsOf
	found  *whereabouts  // see tally
}

// MadeWith are the options that decide what a recording leaves out.
type MadeWith struct {
	Skip   string   `json:"skip,omitempty"`
	Focus  string   `json:"focus,omitempty"`
	Redact []string `json:"redact,omitempty"` // each of them hid some values
}
type Check struct {
	Tool       string   `json:"tool,omitempty"` // the independent witness, if there was one
	Counts     bool     `json:"counts"`         // it counted, not only told what ran
	Blocks     int      `json:"blocks"`
	Counted    int      `json:"counted,omitempty"` // blocks that it counted, if it did for some
	Mismatches []string `json:"mismatches"`
	Causes     []Cause  `json:"causes,omitempty"`    // of the mismatches, in their order
	Outside    []string `json:"outside,omitempty"`   // of code that the focus didn't reach
	Unchecked  int      `json:"unchecked,omitempty"` // segments that ran and that the tool knows nothing about
	In         []string `json:"in,omitempty"`        // their functions
	Open       int      `json:"open,omitempty"`      // calls that never ended
	OpenIn     []string `json:"openIn,omitempty"`    // the functions they are calls of
	Notes      []string `json:"notes,omitempty"`     // what the adapter says of the recording
	Enters     int      `json:"enters"`
	Exits      int      `json:"exits"`
	Late       bool     `json:"late,omitempty"`   // codetrace stopped it at the time limit
	Starts     bool     `json:"starts,omitempty"` // the adapter tells where each call from outside and each parallel task comes from, or that it can't
	Whole      bool     `json:"whole,omitempty"`  // the log begins with the process, so it also has what ran before the test
}

// Cause is what some mismatches that follow each other have in common, as far as the recording tells.
type Cause struct {
	Why string `json:"why"`
	N   int    `json:"n"`
}

var errout = os.Stderr // stays when a repeated run is silenced
var hint string        // what else may be the reason, while a proof runs

func die(f string, a ...any) {
	fmt.Fprintf(errout, "codetrace: %s\n", calm(fmt.Sprintf(f, a...)))
	if hint != "" {
		fmt.Fprintln(errout, hint)
	}
	cleanup()
	os.Exit(1)
}
func must(err error) {
	if err != nil {
		die("%v", err)
	}
}

func record(args []string) {
	fl := flag.NewFlagSet("record", flag.ExitOnError)
	dir := fl.String("dir", ".", "module to trace")
	lang := fl.String("lang", "", "language: "+builtin()+", or NAME for the program codetrace-lang-NAME (default: by the build file)")
	pkg := fl.String("pkg", "", "package or project with the test, as the language's test command takes it (default: all)")
	run := fl.String("run", "", "test name, as the language's test command takes it (for Go a regexp)")
	out := fl.String("o", "trace.json", "output file")
	title := fl.String("title", "", "title shown in the viewer")
	open := fl.Bool("view", false, "open the viewer when done")
	root := fl.String("root", "", "path shown in editor links (default: the module path on disk)")
	skip := fl.String("skip", "", "regexp of files to leave out, such as test helpers; generated files always are")
	focus := fl.String("focus", "", "regexp of a call, such as api.server.Create: the page opens on the first one, with what other goroutines did meanwhile")
	limit := fl.Duration("timeout", defaultLimit, "stop the test, with the build that runs it, after this long. It runs twice, each time with this limit")
	red := fl.String("redact", "", "regexp of the names of fields, variables and functions whose values or results to redact")
	raw := fl.String("raw", "", "for who writes an adapter: keep what it leaves in this new directory, also when it fails")
	fl.Parse(args)
	if *run == "" {
		die("-run is required")
	}
	t := capture(take{dir: *dir, root: *root, lang: *lang, pkg: *pkg, run: *run, title: *title, skip: *skip, focus: *focus, redact: *red, raw: *raw, timeout: *limit, own: []string{*out, strings.TrimSuffix(*out, ".json") + ".html"}})
	n := t.fromCache()
	t.save(*out)
	fmt.Printf("%d calls, %s -> %s\n", t.Check.Enters, t.Check.brief(), *out)
	t.Check.differ(*out, false)
	for _, g := range t.Check.gaps(t.Check.Tool, listed) {
		fmt.Println(" ", g)
	}
	if n := len(t.Check.Outside); n > 0 {
		fmt.Printf("%d more in code that the focus didn't reach\n", n)
	}
	if n > 0 {
		fmt.Printf("%d function notes reused, their source hasn't changed\n", n)
	}
	if *open {
		view([]string{"-t", *out})
	}
}

// take is what to record.
type take struct {
	dir, root, lang, pkg, run, title, skip, focus, redact string
	said                                                  map[string]bool // options that the user gave, see again
	hides                                                 []string        // redact, if it is several put together
	story                                                 []byte          // the notes that a recording in the index should have, if they aren't in it, see keeps
	all                                                   bool            // record also what is up to date, and
	anew                                                  bool            // take the new recording whatever becomes of the story of the old one
	force                                                 string          // the command for that
	timeout                                               time.Duration

	git     *Git          // the commit, if dir isn't where it is
	home    string        // where dir is a copy of
	own     []string      // files that codetrace writes, which are no changes
	changes []Change      // what a proof changed in dir
	raw     string        // keeps the raw recording in this new directory
	seen    func(Request) // is given it
	timed   func(took)    // is given how long it took
	again   *readied
}

// capture records one test and checks the recording.
func capture(k take) *Trace {
	t, err := k.trace()
	must(err)
	return t
}

func (k take) trace() (*Trace, error) {
	abs, err := filepath.Abs(k.dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	var res [3]*regexp.Regexp
	for i, s := range []string{k.focus, k.skip, "(?i)" + k.redact} {
		if err == nil && s != "" && s != "(?i)" {
			res[i], err = regexp.Compile(s)
		}
	}
	ask, no := Request{}.hiding(k.redact)
	if err == nil {
		err = no
	}
	if err != nil {
		return nil, err
	}
	at, skip, hide := res[0], res[1], res[2]
	a, err := pick(k.lang, abs)
	if err != nil {
		return nil, err
	}
	l, err := a.language()
	if err == nil {
		err = l.allows(k.changes)
	}
	if err != nil {
		return nil, err
	}
	if k.git == nil {
		k.git = commit(abs, k.own...) // before the test, which may write files
	}
	tmp := ""
	if k.raw != "" { // it stays, whatever happens
		if tmp, err = filepath.Abs(k.raw); err == nil {
			err = os.MkdirAll(filepath.Dir(tmp), 0o700)
		}
		if err == nil {
			err = os.Mkdir(tmp, 0o700)
		}
		if err == nil && k.redact != "" {
			fmt.Fprintf(os.Stderr, "note: %s will have what the adapter leaves. If it has a mistake, that has values that are to be redacted\n", tmp)
		}
	} else if tmp, err = scratch(); err == nil {
		defer wipe(tmp)
	}
	if err != nil {
		return nil, err
	}
	r := Request{Format: format, Dir: abs, Home: cmp.Or(k.home, abs), Pkg: k.pkg, Run: k.run, Redact: ask.Redact, RE2: ask.RE2, Timeout: seconds(k.timeout), Calls: callLimit, Objects: objectLimit,
		Out: filepath.Join(tmp, "out"), Work: filepath.Join(tmp, "work"), again: k.again}
	if err := errors.Join(os.Mkdir(r.Out, 0o700), os.Mkdir(r.Work, 0o700)); err != nil {
		return nil, err
	}
	r.Files, err = l.sources(abs, skip)
	if err != nil {
		return nil, err
	}
	x, err := r.make(a, l)
	if err != nil {
		return nil, err
	}
	if k.seen != nil {
		k.seen(r)
	}
	if k.timed != nil {
		k.timed(x.took)
	}
	t, err := build(x.Program, x.events, hide)
	if err != nil {
		return nil, fmt.Errorf("the recording of the %s adapter: %w", a.name(), err)
	}
	if at != nil {
		if err := t.focus(at); err != nil {
			return nil, err
		}
	}
	t.renumber()
	if x.Objects {
		t.follow()
		t.Objects.Full = x.full
	}
	t.Version, t.Root, t.Date, t.Title, t.Git = version, abs, time.Now().Format("2006-01-02 15:04"), k.title, k.git
	t.Made = &MadeWith{Skip: k.skip, Focus: k.focus, Redact: k.hides}
	if k.hides == nil && k.redact != "" {
		t.Made.Redact = []string{k.redact}
	}
	if k.root != "" {
		t.Root = k.root
	}
	if t.Title == "" {
		t.Title = k.run
	}
	t.Test, t.Why = x.test, x.why
	if t.Why == "" && t.Test == "failed" {
		for _, n := range t.Nodes { // what left a call from outside
			if n.Up < 0 && n.Threw != "" {
				t.Why = cut(norm(n.Threw), 1000)
				break
			}
		}
	}
	t.verify(x.coverage)
	t.trim()
	if t.Flow != nil {
		t.Flow.trim(t)
	}
	taken(t)
	return t, nil
}

var taken = func(*Trace) {} // the tests look at every recording that they make

func seconds(d time.Duration) int {
	if d < 0 || d > 0 && d < time.Second {
		die("-timeout takes a second or more, such as 90s or 5m")
	}
	return int(d.Round(time.Second) / time.Second)
}

// few is the start of a long list, and how much more there is.
func few(s []string) []string {
	if len(s) <= 10 {
		return s
	}
	return append(s[:10:10], fmt.Sprintf("… %d more", len(s)-10))
}

const usage = `codetrace: see what one test really did

  codetrace record -run TestName [-pkg ./api] [-view]   record a test into trace.json
  codetrace view                                        open the recording as a page
  codetrace serve [FOLDER]                              all projects, recordings and reviews there in one place, with an agent to ask

For a whole project, first index, then the others:
  codetrace index              which tests reach which code, or -h for all it can do
  codetrace atlas              the map: what calls what, where to start, what no test reaches. -text prints it
  codetrace find FUNCTION      the tests that reach a function, best first
  codetrace behaviour FUNCTION what a function was given and what came of it, in all recordings of the index
  codetrace path               stories in an order that introduces the project, or -h for all it can do

For an agent that explains a recording, or for the terminal:
  codetrace guide              what to do, from start to end
  codetrace outline            the call tree with IDs
  codetrace show ID...         one call: lines that ran, values, results
  codetrace origin ID NAME     where a value came from: assignments, results and arguments, back to its inputs (experimental)
  codetrace history [ID]       the objects that changed, or what is known of one from first to last
  codetrace annotate FILE      check notes and add the valid ones ("-" reads stdin)
  codetrace notes              list the notes in the recording
  codetrace guide WHAT         more of the skill: record, evidence, notes, story, path, review, changes or copy

For a branch, or work that isn't committed:
  codetrace changes            what it changes in behaviour: records tests before and after, and compares them. -h for all it can do

To review code, with findings that were run:
  codetrace review             list the findings, or -h for all it can do

For who adds a language:
  codetrace adapter test DIR   record a project and compare it with what its comments say

The build file tells the language, -lang names another one.
What reads a recording takes -t FILE (default trace.json), and what is about a project -dir DIR. Add -h to any command for its options.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	a := os.Args[2:]
	switch os.Args[1] {
	case "record":
		record(a)
	case "view":
		view(a)
	case "serve":
		serve(a)
	case "mcp": // for the agents that serve starts
		mcp(a)
	case "keep": // for serve, around an agent
		keep(a)
	case "guide":
		printGuide(a)
	case "outline":
		outline(a)
	case "show":
		show(a)
	case "history":
		history(a)
	case "origin":
		originCommand(a)
	case "review":
		review(a)
	case "changes":
		changesCommand(a)
	case "index":
		indexCommand(a)
	case "find":
		find(a)
	case "path":
		pathCommand(a)
	case "behaviour", "behavior":
		behaviourCommand(a)
	case "atlas":
		atlasCommand(a)
	case "adapter":
		adapterCommand(a)
	case "annotate":
		annotate(a)
	case "notes":
		listNotes(a)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

// focus makes the first matching call's tree the main one. What goroutines from
// before it began to do while it ran, such as a queue's worker, moves in under the
// call that was open then. That it belongs to the request is likely, not proven, so
// the page says only that it ran in the background meanwhile.
func (t *Trace) focus(re *regexp.Regexp) error {
	m := -1
	for i := range t.Nodes {
		if re.MatchString(t.name(i)) {
			m = i
			break
		}
	}
	if m < 0 {
		return fmt.Errorf("-focus: no recorded call matches %s", re)
	}
	top := func(i int) int {
		for t.Nodes[i].Up >= 0 {
			i = t.Nodes[i].Up
		}
		return i
	}
	m = top(m)
	t.Nodes[m].Main = true
	from, to := t.Nodes[m].From, t.Nodes[m].To
	began := func(n Node) int { // a goroutine with its go statement, however late it first ran
		if n.Go {
			return n.At
		}
		return n.From
	}
	// A call of the focus that isn't on a goroutine of its own. The thread doesn't tell: an
	// event loop runs the background's work on the same one.
	own := func(i int) bool {
		for ; i != m && i >= 0; i = t.Nodes[i].Up {
			if t.Nodes[i].Go {
				return false
			}
		}
		return i == m
	}
	move := map[int]int{}
	for i, n := range t.Nodes {
		if began(n) < from || n.From > to || n.Up < 0 || began(t.Nodes[n.Up]) >= from || top(i) == m {
			continue
		}
		in := m
		for j, x := range t.Nodes {
			if x.From < n.From && x.To > n.From && x.From > t.Nodes[in].From && own(j) {
				in = j
			}
		}
		move[i] = in
	}
	for i, in := range move {
		n := &t.Nodes[i]
		n.Up, n.Go, n.Bg, n.Via, n.Line = in, true, true, "", t.lineAt(in, n.From)
	}
	return nil
}

// lineAt is the last line that call i is known to have reached at event q.
func (t *Trace) lineAt(i, q int) int {
	n := t.Nodes[i]
	line, last := t.Fns[n.Fn].Line, 0
	see := func(at, l int) {
		if at < q && at >= last && l > 0 {
			line, last = l, at
		}
	}
	for _, s := range n.Segs {
		see(s[1], t.Segs[s[0]].A[0])
	}
	for _, v := range n.Vals {
		see(v.Q, v.Line)
	}
	for _, k := range t.Nodes {
		if k.Up == i && !k.Bg {
			see(k.From, k.Line)
		}
	}
	return line
}

// trim leaves out the source of files that no recorded call is in. In a large
// module they are most of the trace. A definition there keeps its signature.
func (t *Trace) trim() {
	keep := map[string]bool{}
	for _, n := range t.Nodes {
		keep[t.Fns[n.Fn].File] = true
	}
	for f := range t.Files {
		if !keep[f] {
			delete(t.Files, f)
			delete(t.Refs, f)
		}
	}
	for i := range t.Defs {
		if d := &t.Defs[i]; d.File != "" && !keep[d.File] {
			d.File, d.Line = "", 0
		}
	}
	t.known = nil
}

// renumber gives calls the IDs they have in reading order. A goroutine counts from its go
// statement, so its ID doesn't depend on when it happened to start.
func (t *Trace) renumber() {
	kids := map[int][]int{}
	for i, n := range t.Nodes {
		kids[n.Up] = append(kids[n.Up], i)
	}
	out := make([]Node, 0, len(t.Nodes))
	var walk func(old, up int)
	walk = func(old, up int) {
		id := len(out)
		n := t.Nodes[old]
		n.Up = up
		out = append(out, n)
		for _, k := range kids[old] {
			walk(k, id)
		}
	}
	for _, k := range kids {
		sort.SliceStable(k, func(a, b int) bool { return t.Nodes[k[a]].At < t.Nodes[k[b]].At })
	}
	for _, r := range kids[-1] {
		walk(r, -1)
	}
	t.Nodes = out
}
