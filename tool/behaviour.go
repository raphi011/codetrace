package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// What one function did in all recordings that have calls of it. It says what was seen, never what the function promises: a recording has
// one test's calls, and nobody has seen the others. What isn't known has a word of its own and a reason, as in the index.

const (
	maxErrors = 20 // different errors to list
	maxOdd    = 10 // equal arguments with different results to list
	maxAlike  = 6  // results to list for one of them
)

// Behaviour is what is known of one function.
type Behaviour struct {
	Name     string `json:"name"`
	Key      string `json:"key"` // see keys
	File     string `json:"file"`
	Line     int    `json:"line"`
	End      int    `json:"end"`
	Of       string `json:"of,omitempty"` // it is a function inside of this one
	Panicked string `json:"panicked"`
	State    string `json:"state"` // see Reach
	Why      string `json:"why,omitempty"`
	Reached  int    `json:"reached"` // tests that reach it, by the code as it is now
	One      bool   `json:"one"`     // this is of one recording, without an index

	Code    []CodeLine `json:"code"`
	Never   []Place    `json:"never"`   // no test ran it, and all are known. With One: no call in the recording
	Unknown []Place    `json:"unknown"` // nobody can tell, with the reason

	Now   *Observed   `json:"now"`   // calls of the function as it is now
	Older []*Observed `json:"older"` // those of before a change, apart from each other

	Callers    []Contact `json:"callers"`
	Callees    []Contact `json:"callees"`
	Recordings []Witness `json:"recordings"`
	Missing    []Missing `json:"missing"`         // tests that reach it, and whose calls nobody has seen
	Maybe      []string  `json:"maybe,omitempty"` // tests of which nobody can say whether they reach it
	Notes      []string  `json:"notes,omitempty"`
}

// CodeLine is a line of the function and what is known of it.
type CodeLine struct {
	N    int    `json:"n"`
	Text string `json:"text"`
	Is   string `json:"is"` // seen (a recorded call ran it), unseen (with One), or the State of a Reach
}

// Place is some lines, or with Part a piece of one.
type Place struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Part bool   `json:"part,omitempty"`
	Text string `json:"text,omitempty"` // how it begins
	Why  string `json:"why,omitempty"`
}

// Observed are the calls of one version of the function.
type Observed struct {
	Why        string     `json:"why,omitempty"` // why it stands apart from the function as it is now
	From       int        `json:"from"`          // the line of the function, for the lines in Ways
	Source     []string   `json:"source,omitempty"`
	Calls      int        `json:"calls"`   // recorded
	Counted    int        `json:"counted"` // only counted: nobody has seen what they did
	More       bool       `json:"more"`    // there were others that weren't even counted
	Recordings int        `json:"recordings"`
	Tests      []string   `json:"tests"`
	Unnamed    int        `json:"unnamed"` // recordings of which the test isn't known
	Ways       []*Way     `json:"ways"`
	Odd        []Odd      `json:"odd"`
	OddMore    int        `json:"oddMore,omitempty"`
	Errors     []SeenFail `json:"errors"`
	ErrorsMore int        `json:"errorsMore,omitempty"`

	ways  map[string]*Way
	given map[string][]*Shot // by their arguments
	order []string
	tests map[string]bool
	date  string
	inner map[int]bool // lines of functions inside of it that their calls ran, from its first line
	gaps  map[int]bool // lines without code of their own, and whether they belong to some that ran
	quiet int          // calls of those that were only counted
}

// The ends of a call.
const (
	endReturned = "returned"
	endError    = "error"    // it returned one
	endPanicked = "panicked" // or threw an exception
	endOpen     = "open"     // it hadn't ended when the recording did
	endDropped  = "dropped"  // it was suspended and never went on, such as a cancelled task
)

// waySays is by what calls are grouped, for the reader.
const (
	waySays  = "Calls went the same way if the same pieces of its code began, however often, and if they ended alike"
	shotSays = "The example is the call with the shortest values, if there is one of which none was cut or hidden"
)

// Way are the calls that took the same path through the function.
type Way struct {
	End     string   `json:"end"`
	Calls   int      `json:"calls"`
	Tests   []string `json:"tests"`
	Example *Shot    `json:"example"`
	Others  []*Shot  `json:"others"` // with other values, in the order they were seen
	Only    []Place  `json:"only"`   // lines that these ran, and not all others
	Skipped []Place  `json:"skipped"`
	Unsure  []Place  `json:"unsure"`
	Inner   []Place  `json:"inner"`          // code of functions inside of it, which has calls of its own
	Left    int      `json:"left,omitempty"` // the line where the call left the function, if it did that before the end
	Twin    bool     `json:"twin,omitempty"` // others ran the same lines, but left some of them early, or not

	ran   map[int]bool // from the first line of the function
	shots map[string]*Shot
}

// Shot are calls that were given and gave the same, as far as it was recorded.
type Shot struct {
	Recv    *Named   `json:"recv,omitempty"`
	Given   []Named  `json:"given"`
	Gave    []string `json:"gave"`
	Yields  []string `json:"yields,omitempty"` // what it gave before it ended
	Threw   string   `json:"threw,omitempty"`
	Line    int      `json:"line,omitempty"`    // where a panic or an exception left it
	Changed []Named  `json:"changed,omitempty"` // what a parameter held at the end, if that was something else than at the start
	End     string   `json:"end"`
	Calls   int      `json:"calls"`
	At      At       `json:"at"` // the first of them

	recvs map[string]bool // all that were recorded
	objs  map[At]string   // the receivers that are objects with a number, by recording and that number, and their names. A number says nothing outside of its recording
	loose bool            // some receiver has none
}
type Named struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// At is a call in a recording.
type At struct {
	Recording int `json:"recording"` // in Behaviour.Recordings
	Call      int `json:"call"`
}

// Odd are calls that were given the same and gave something else. It is no fault, and why it was isn't known.
type Odd struct {
	Given  []Named  `json:"given"`
	Loose  []string `json:"loose,omitempty"`  // arguments that only look the same, as they weren't recorded in full
	Recv   string   `json:"recv,omitempty"`   // same if some of the calls with each result had the same receiver, as far as it was recorded, else other or unknown
	Object *SameOne `json:"object,omitempty"` // proven to be the receiver of some of the calls with each of these results
	Apart  bool     `json:"apart,omitempty"`  // proven that no object was the receiver for two of these results
	Shots  []*Shot  `json:"shots"`
	More   int      `json:"more,omitempty"`
	Inside bool     `json:"inside,omitempty"` // what a function inside of another one captured isn't among its arguments
}

// SameOne is an object in one recording. In another one nobody can tell which it is.
type SameOne struct {
	Name      string `json:"name"` // Till #1
	Recording int    `json:"recording"`
}

// SeenFail is an error or a panic.
type SeenFail struct {
	End   string `json:"end"`
	Text  string `json:"text"`
	Calls int    `json:"calls"`
	At    At     `json:"at"`
}

// Contact is a function that called this one, or that it called.
type Contact struct {
	Name    string `json:"name"` // or empty for code that isn't recorded
	Key     string `json:"key,omitempty"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"` // of the call, as it is now, or as recorded if it's Old
	Via     string `json:"via,omitempty"`
	Go      bool   `json:"go,omitempty"`
	Counted int    `json:"counted,omitempty"` // of them, those that were only counted
	Calls   int    `json:"calls"`
	Old     bool   `json:"old,omitempty"` // from a recording of before a change
	At      At     `json:"at"`            // of the call, or of the one that such calls were counted in. Without one it's -1
}

// Witness is a recording with calls of the function.
type Witness struct {
	Title   string   `json:"title"`
	Test    string   `json:"test,omitempty"`
	Date    string   `json:"date"`
	Result  string   `json:"result,omitempty"`
	Differs int      `json:"differs,omitempty"`
	Checked bool     `json:"checked"`
	Changed []string `json:"changed,omitempty"` // files that changed since
	Moved   bool     `json:"moved,omitempty"`   // the test has, so it can give the function something else now
	Unsure  bool     `json:"unsure,omitempty"`  // nobody can tell whether the test has, or code outside of functions
	Old     bool     `json:"old,omitempty"`     // the function or what it depends on has
	File    string   `json:"file"`
	Href    string   `json:"href,omitempty"` // its page
	Mark    string   `json:"mark,omitempty"` // see pageMark
}

// Missing is a test that reaches the function without a recording of the code as it is now.
type Missing struct {
	Test string `json:"test"`
	Why  string `json:"why,omitempty"`
	Do   string `json:"do"`
}

// lone is an index of nothing but one recording, so that the same code can look at both.
func lone(t *Trace) *Index {
	r := t.digest()
	r.at = make([]int, len(r.Fns))
	ix := &Index{Dir: t.Root, Lang: t.Lang, Files: map[string]IndexFile{}, text: t.Files}
	for i, f := range r.Fns {
		r.at[i] = i
		ix.Fns = append(ix.Fns, f.IndexFn)
	}
	ix.Recordings = []Recording{r}
	return ix
}

// behaviour looks through the recordings of a function. load opens one, and path is where it is.
func (ix *Index) behaviour(fn int, one bool, load func(int) (*Trace, error), path func(int) string) *Behaviour {
	f := ix.Fns[fn]
	r := ix.reach(fn)
	b := &Behaviour{Name: ix.fname(fn), Key: ix.keys()[fn], File: f.File, Line: f.Line, End: f.End, Panicked: ix.Lang.Panicked, State: r.State, Why: oneLine(r.Why), One: one}
	if f.Lit {
		b.Of = oneLine(f.Of)
	}
	marks, had := map[int]bool{}, map[string]bool{} // lines that a call ran, and tests with a recording, true if that is of the test as it is now
	older := map[string]*Observed{}
	at := map[int]int{} // recordings of the index in those of b
	for _, s := range ix.recordingsOf(fn) {
		x := ix.Recordings[s.Recording]
		src := Witness{Title: oneLine(x.Title), Test: oneLine(x.Test), Date: oneLine(x.Date), Result: oneLine(x.Result), Differs: x.Differs, Checked: x.Checked, Changed: x.Changed, File: path(s.Recording), Moved: x.Since.Test, Unsure: !one && !x.Since.Known}
		t, err := load(s.Recording)
		if err != nil {
			b.Notes = append(b.Notes, oneLine(fmt.Sprintf("The recording %s can't be opened, so its %s missing here: %v", x.Title, count(s.Calls+s.Counted, "call is", "calls are"), err)))
			continue
		}
		o, key, why := b.Now, "", ""
		if code := recordedSource(x, s.Fn); s.Old && code == "" {
			key, why = "code", "the recording doesn't have its code, so nobody can tell whether it was the same"
		} else if s.Old {
			key, why = "code "+code, "the function was different then"
		} else if gone, unsure := ix.below(x, t, s.Fn); gone != nil {
			key, why = "below "+strings.Join(gone, "\n"), "the function was as it is now, but not what it called: "+oneLine(listed(gone))
		} else if unsure != nil {
			key, why = "unsure", "the function was as it is now, but nobody can tell that of what it called: "+oneLine(listed(unsure))
		} else if x.Since.With {
			key, why = "with", "the function was as it is now, but a type, a variable, a helper of the tests, the language or a library has changed, which it can depend on"
		}
		if key != "" {
			src.Old, o = true, older[key]
		}
		if o == nil {
			o = &Observed{Why: why, From: t.Fns[s.Fn].Line, ways: map[string]*Way{}, given: map[string][]*Shot{}, tests: map[string]bool{}, inner: map[int]bool{}, gaps: map[int]bool{}}
			if key == "" {
				o.From, b.Now = f.Line, o
			} else {
				older[key] = o
				b.Older = append(b.Older, o)
			}
			if s.Old && t.Files[t.Fns[s.Fn].File] != "" {
				o.Source = t.source(t.Fns[s.Fn])
			}
		}
		src.Mark = pageMark(t)
		at[s.Recording] = len(b.Recordings)
		b.Recordings = append(b.Recordings, src)
		o.Recordings++
		o.date = max(o.date, x.Date)
		o.Counted += s.Counted
		o.More = o.More || slices.Contains(t.Unknown, t.fname(t.Fns[s.Fn]))
		if x.Test == "" {
			o.Unnamed++
		} else {
			o.tests[x.Test] = true
		}
		if key == "" && x.Test != "" {
			had[x.Test] = !x.Since.Test
		}
		o.take(t, s.Fn, at[s.Recording], src.Test)
		o.inside(t, s.Fn)
	}
	slices.SortStableFunc(b.Older, func(a, b *Observed) int { return strings.Compare(b.date, a.date) })
	for _, o := range b.Older {
		o.end(f.Lit)
	}
	if b.Now != nil {
		b.Now.end(f.Lit)
		for l := range b.Now.inner {
			marks[f.Line+l] = true
		}
		for l, ran := range b.Now.gaps {
			marks[f.Line+l] = marks[f.Line+l] || ran
		}
		for _, w := range b.Now.Ways {
			for l := range w.ran {
				marks[f.Line+l] = true
			}
		}
	}
	b.contacts(ix, fn, at)
	b.lines(ix, fn, marks)
	for _, h := range r.Hits {
		if !h.Old && h.Test >= 0 {
			b.Reached++
		}
		if h.Test < 0 || had[ix.Tests[h.Test].ID] {
			continue
		}
		m := Missing{Test: oneLine(ix.Tests[h.Test].ID), Do: ix.recordCommand(h.Test)}
		switch {
		case is(had, ix.Tests[h.Test].ID):
			m.Why = "the test has changed since its recording"
		case h.Recording >= 0:
			m.Why = "its recording is of older code"
		case h.Old:
			m.Why = "it reached this before something changed"
		}
		b.Missing = append(b.Missing, m)
	}
	for _, i := range r.Maybe {
		b.Maybe = append(b.Maybe, oneLine(ix.Tests[i].ID))
	}
	open := 0
	for i, t := range ix.Tests {
		if (!t.Told || t.State != fresh) && !slices.Contains(r.Maybe, i) && !slices.ContainsFunc(r.Hits, func(h Hit) bool { return h.Test == i }) {
			open++
		}
	}
	if open > 0 {
		b.Notes = append(b.Notes, "Of "+count(open, "more test", "more tests")+" nobody knows whether they reach this. codetrace index status says more.")
	}
	if ix.Tool == "" && !one {
		b.Notes = append(b.Notes, "Which tests reach code isn't known for "+ix.Lang.Name+", only what recordings show. Others may reach this, too.")
	}
	if ix.Unlisted {
		b.Notes = append(b.Notes, "Files with tests have changed, so there may be tests that nobody knows of yet. codetrace index finds them.")
	}
	return b
}

func is(m map[string]bool, k string) bool { _, ok := m[k]; return ok }

// recordCommand is what records a test into the index.
func (ix *Index) recordCommand(test int) string {
	run, pkg := ix.runs(test)
	s := "codetrace index record -run " + inShell(run)
	if pkg != "" {
		s += " -pkg " + inShell(pkg)
	}
	if ix.Options.Skip != "" {
		s += " -skip " + inShell(ix.Options.Skip)
	}
	if here, err := realDir("."); err != nil || here != ix.Dir {
		s += " -dir " + inShell(ix.Dir)
	}
	return s
}

func recordedSource(x Recording, fn int) string {
	for _, f := range x.Fns {
		if f.At == fn {
			return f.Source
		}
	}
	return ""
}

// below names the functions that calls of fn called, themselves or through others, and that have changed since or are gone, and those of
// which nobody can tell, as the recording doesn't have their code.
func (ix *Index) below(x Recording, t *Trace, fn int) (gone, unsure []string) {
	in, fns := make([]bool, len(t.Nodes)), map[int]bool{}
	for i, n := range t.Nodes { // a call comes before those that it made
		in[i] = n.Fn == fn || n.Up >= 0 && in[n.Up] && !n.Bg
		if !in[i] {
			continue
		}
		fns[n.Fn] = true
		for _, r := range n.Rest {
			fns[r.Fn] = true
			if r.By >= 0 {
				fns[r.By] = true
			}
		}
	}
	for k, f := range x.Fns {
		if !fns[f.At] || f.At == fn {
			continue
		}
		if name := t.fname(t.Fns[f.At]); x.at[k] >= 0 && f.Source == "" {
			unsure = append(unsure, name)
		} else if x.at[k] < 0 || ix.moved(f, x.at[k]) {
			gone = append(gone, name)
		}
	}
	slices.Sort(gone)
	slices.Sort(unsure)
	return slices.Compact(gone), slices.Compact(unsure)
}

// take adds the calls of one recording.
func (o *Observed) take(t *Trace, fn, rec int, test string) {
	f := t.Fns[fn]
	whose := t.receivers(fn)
	for i, n := range t.Nodes {
		if n.Fn != fn {
			continue
		}
		o.Calls++
		s := t.shot(i)
		s.At.Recording = rec
		if x := whose[i]; x != nil {
			s.objs = map[At]string{{rec, x.ID}: oneLine(x.name())}
		} else {
			s.loose = true
		}
		if s.Line > 0 {
			s.Line += o.From - f.Line
		}
		k := t.way(i, s.End)
		w := o.ways[k]
		if w == nil {
			w = &Way{End: s.End, ran: map[int]bool{}, shots: map[string]*Shot{}}
			w.lines(t, i, o.From, o.gaps)
			for _, x := range n.Stops {
				if x[0] == n.To && x[2] == 0 && x[1] < f.End {
					w.Left = x[1] - f.Line + o.From
				}
			}
			o.ways[k] = w
			o.Ways = append(o.Ways, w)
		}
		w.Calls++
		if test != "" && !slices.Contains(w.Tests, test) {
			w.Tests = append(w.Tests, test)
		}
		if x := w.shots[s.key(true)]; x != nil {
			x.Calls++
			maps.Copy(x.recvs, s.recvs)
			if x.loose = x.loose || s.loose; x.objs == nil {
				x.objs = s.objs
			} else {
				maps.Copy(x.objs, s.objs)
			}
			s = x
		} else {
			w.shots[s.key(true)] = s
			w.Others = append(w.Others, s)
		}
		g := s.key(false)
		if _, ok := o.given[g]; !ok {
			o.order = append(o.order, g)
		}
		if !slices.Contains(o.given[g], s) {
			o.given[g] = append(o.given[g], s)
		}
	}
}

// receivers are the objects that a method was called on, by the call, where the recording tells which it was.
func (t *Trace) receivers(fn int) map[int]*Object {
	f, out := t.Fns[fn], map[int]*Object{}
	if t.Objects == nil || !f.Recv || len(f.Params) == 0 {
		return out
	}
	for i := range t.Objects.List {
		o := &t.Objects.List[i]
		for _, e := range o.Entries {
			if e.How == "in" && e.Name == f.Params[0] && (e.Kind == "first" || e.Kind == "passed") && t.Nodes[e.Call].Fn == fn {
				out[e.Call] = o
			}
		}
	}
	return out
}

// inside looks at the calls of functions inside of the function.
func (o *Observed) inside(t *Trace, fn int) {
	f, seen := t.Fns[fn], map[string]bool{}
	in := make([]bool, len(t.Fns))
	for i, g := range t.Fns {
		in[i] = i != fn && g.File == f.File && g.Line >= f.Line && g.End <= f.End && g.Lit
	}
	rest := func(l []Rest) {
		for _, r := range l {
			if in[r.Fn] {
				o.quiet += r.N
			}
		}
	}
	rest(t.Rest)
	for i, n := range t.Nodes {
		if rest(n.Rest); !in[n.Fn] {
			continue
		}
		if k := fmt.Sprint(n.Fn, t.way(i, "")); !seen[k] {
			seen[k] = true
			w := &Way{ran: map[int]bool{}}
			w.lines(t, i, 0, map[int]bool{})
			for l := range w.ran {
				o.inner[l+t.Fns[n.Fn].Line-f.Line] = true
			}
		}
	}
}

// shot is what a call was given and gave.
func (t *Trace) shot(i int) *Shot {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	s := &Shot{Given: []Named{}, Gave: []string{}, Calls: 1, At: At{Call: i}, End: endReturned}
	name := func(j int) string {
		if j < len(f.Params) {
			return f.Params[j]
		}
		return fmt.Sprint(j + 1)
	}
	for j, v := range n.In {
		x := Named{name(j), v}
		if j < len(n.Post) && tidy(n.Post[j]) != tidy(v) && strings.ContainsAny(v, "{[") { // a number is only the function's own variable
			s.Changed = append(s.Changed, Named{x.Name, n.Post[j]})
		}
		if j == 0 && f.Recv {
			s.Recv, s.recvs = &x, map[string]bool{v: true}
			continue
		}
		s.Given = append(s.Given, x)
	}
	if t.yields(f) {
		for _, v := range n.Vals {
			for k, x := range v.N {
				if x == "yield" {
					s.Yields = append(s.Yields, v.V[k])
				}
			}
		}
	}
	switch {
	case n.Panic > 0:
		s.End, s.Threw, s.Line = endPanicked, n.Threw, n.Panic
	case n.Dropped:
		s.End = endDropped
	case n.Open:
		s.End = endOpen
	default:
		s.Gave = append(s.Gave, n.Out...)
		if slices.ContainsFunc(n.Out, isError) {
			s.End = endError
		}
	}
	return s
}

// yields tells whether yield is a word of the language there. In Go it is a name like any other.
func (t *Trace) yields(f Fn) bool {
	i := strings.LastIndexByte(f.File, '.')
	return t.Lang.ID != "go" && (t.Lang.ID == "csharp" || slices.Contains(t.Lang.Syntax[f.File[i+1:]].Keywords, "yield"))
}

func isError(v string) bool { return strings.HasPrefix(v, "error(") }

// key is all that tells two of them apart, or only what they were given. The receiver counts for neither: it is told where it matters.
func (s *Shot) key(all bool) string {
	var b strings.Builder
	for _, x := range s.Given {
		fmt.Fprintf(&b, "%q ", x.Value)
	}
	if all {
		b.WriteString(s.outcome())
	}
	return b.String()
}
func (s *Shot) outcome() string {
	return fmt.Sprintf("%s %q %q %q", s.End, s.Gave, s.Yields, s.Threw)
}

// hidden tells whether a result was redacted. Then nobody can tell whether it was an error.
func (s *Shot) hidden() bool { return strings.Contains(strings.Join(s.Gave, " "), redacted) }

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// all are the values of a call that are shown.
func (s *Shot) all() (out []string) {
	for _, x := range s.Given {
		out = append(out, x.Value)
	}
	return append(append(append(out, s.Gave...), s.Yields...), s.Threw)
}

var noValue = regexp.MustCompile(`\b(?:func|chan)\b|unsafe\.Pointer|‹`)

// certain tells whether a value says all there is to it. A cut or hidden one doesn't, nor does one of which only the kind is recorded.
func certain(v string) bool {
	return whole(v) && !noValue.MatchString(quoted.ReplaceAllString(v, ""))
}

// way is the same for calls that took the same path: where the pieces of the code are that began, and where they were left early.
func (t *Trace) way(i int, end string) string {
	n := t.Nodes[i]
	from := t.Fns[n.Fn].Line
	seen, l := map[string]bool{}, []string{}
	for _, x := range n.Segs {
		s := t.Segs[x[0]]
		k := fmt.Sprint(s.A[0]-from, s.A[1], s.B[0]-from, s.B[1])
		for _, e := range n.left[x[1]] {
			to := e.to
			if to > 0 {
				to -= from
			}
			k += fmt.Sprint(" left ", e.line-from, to, e.to > 0, e.col)
		}
		if !seen[k] {
			seen[k] = true
			l = append(l, k)
		}
	}
	slices.Sort(l)
	at := 0
	if n.Panic > 0 {
		at = n.Panic - from
	}
	return fmt.Sprint(end, at, l)
}

// lines says of each line of the function whether call i ran it. to is where the function is to begin.
func (w *Way) lines(t *Trace, i, to int, gaps map[int]bool) {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	code := t.lines(f.File).code
	w.Skipped, w.Unsure, w.Inner = []Place{}, []Place{}, []Place{}
	was := ""
	for l := f.Line; l <= f.End; l++ {
		is := t.status(i, l, n.From, n.To+1)
		if !code[l-1] && l != f.Line { // a bracket or a word such as else goes with what is around it
			gaps[l-f.Line] = gaps[l-f.Line] || is == "yes"
			continue
		}
		in := map[string]*[]Place{"no": &w.Skipped, "unknown": &w.Unsure, "lit": &w.Inner}[is]
		at := l - f.Line + to
		switch {
		case in == nil:
			w.ran[l-f.Line] = true
		case is == was:
			(*in)[len(*in)-1].To = at
		default:
			p := Place{From: at, To: at}
			if is == "unknown" {
				p.Why = t.unsure(i, l)
			}
			*in = append(*in, p)
		}
		was = is
	}
}

// end puts what was seen in its order, and finds what stands out.
func (o *Observed) end(inside bool) {
	o.Tests = []string{}
	for t := range o.tests {
		o.Tests = append(o.Tests, oneLine(t))
	}
	slices.Sort(o.Tests)
	if o.Ways == nil {
		o.Ways = []*Way{}
	}
	slices.SortStableFunc(o.Ways, func(a, b *Way) int { return b.Calls - a.Calls })
	fails := map[string]int{}
	o.Errors = []SeenFail{}
	fail := func(end, v string, s *Shot) {
		k := end + v
		i, ok := fails[k]
		if !ok {
			i = len(o.Errors)
			fails[k] = i
			o.Errors = append(o.Errors, SeenFail{End: end, Text: v, At: s.At})
		}
		o.Errors[i].Calls += s.Calls
	}
	for _, w := range o.Ways {
		w.Only = []Place{}
		w.Twin = slices.ContainsFunc(o.Ways, func(x *Way) bool { return x != w && x.End == w.End && x.Left == w.Left && maps.Equal(x.ran, w.ran) })
		last := -2
		for _, l := range slices.Sorted(func(yield func(int) bool) {
			for l := range w.ran {
				if slices.ContainsFunc(o.Ways, func(x *Way) bool { return !x.ran[l] }) && !yield(l) {
					return
				}
			}
		}) {
			for last >= 0 && last+1 < l {
				if _, ok := o.gaps[last+1]; !ok {
					break
				}
				last++
			}
			if l == last+1 {
				w.Only[len(w.Only)-1].To = l + o.From
			} else {
				w.Only = append(w.Only, Place{From: l + o.From, To: l + o.From})
			}
			last = l
		}
		for _, s := range w.Others {
			if s.End == endPanicked {
				fail(endPanicked, s.Threw, s)
			}
			for _, v := range s.Gave {
				if isError(v) {
					fail(endError, v, s)
				}
			}
		}
		k := 0
		size := func(s *Shot) (bad, n int) {
			for _, v := range s.all() {
				if n += len(v); !certain(v) {
					bad = 1
				}
			}
			return
		}
		for i := range w.Others {
			a, x := size(w.Others[i])
			b, y := size(w.Others[k])
			if cmp.Or(a-b, x-y) < 0 {
				k = i
			}
		}
		w.Example = w.Others[k]
		w.Others = append([]*Shot{}, slices.Delete(w.Others, k, k+1)...)
	}
	slices.SortStableFunc(o.Errors, func(a, b SeenFail) int { return b.Calls - a.Calls })
	if n := len(o.Errors); n > maxErrors {
		o.Errors, o.ErrorsMore = o.Errors[:maxErrors], n-maxErrors
	}
	o.Odd = []Odd{}
	for _, g := range o.order {
		x, ok := odd(o.given[g])
		if !ok {
			continue
		}
		if x.Inside = inside; len(o.Odd) == maxOdd {
			o.OddMore++
			continue
		}
		o.Odd = append(o.Odd, x)
	}
	slices.SortStableFunc(o.Odd, func(a, b Odd) int { return len(a.Loose) - len(b.Loose) })
}

// odd looks for different results among calls with the same arguments. Two that weren't recorded in full can be the same or not, so they don't count.
func odd(all []*Shot) (o Odd, ok bool) {
	known := func(s *Shot) bool {
		return !slices.ContainsFunc(append(append([]string{s.Threw}, s.Gave...), s.Yields...), func(v string) bool { return !certain(v) })
	}
	same := func(a, b *Shot) bool {
		if a.End != b.End && (a.End == endPanicked || b.End == endPanicked || !a.hidden() && !b.hidden()) {
			return false
		}
		if !known(a) || !known(b) {
			return true
		}
		eq := func(a, b string) bool { return equal(a, b, false) }
		n := min(len(a.Yields), len(b.Yields)) // a generator goes on only for as long as somebody asks
		return a.End == b.End && slices.EqualFunc(a.Gave, b.Gave, eq) && slices.EqualFunc(a.Yields[:n], b.Yields[:n], eq) && eq(a.Threw, b.Threw)
	}
	all = slices.Clone(all) // those that are known come first, as another one would stand for all
	slices.SortStableFunc(all, func(a, b *Shot) int { return cmp.Compare(btoi(!known(a)), btoi(!known(b))) })
	for _, s := range all {
		if s.End == endOpen || s.End == endDropped { // it has no result
			continue
		}
		if slices.ContainsFunc(o.Shots, func(x *Shot) bool { return same(x, s) }) {
			continue
		}
		if len(o.Shots) == maxAlike {
			o.More++
			continue
		}
		o.Shots = append(o.Shots, s)
	}
	if len(o.Shots) < 2 {
		return o, false
	}
	o.Given = o.Shots[0].Given
	for _, x := range o.Given {
		if !certain(x.Value) {
			o.Loose = append(o.Loose, x.Name)
		}
	}
	if o.Shots[0].Recv == nil {
		return o, true
	}
	o.identify()
	o.Recv = "other"
	for v := range o.Shots[0].recvs {
		if certain(v) && !slices.ContainsFunc(o.Shots, func(s *Shot) bool { return !s.recvs[v] }) {
			o.Recv = "same"
			return o, true
		}
	}
	for _, s := range o.Shots {
		for v := range s.recvs {
			if !certain(v) {
				o.Recv = "unknown"
			}
		}
	}
	return o, true
}

// identify says whether the receivers were one object, which is only known within one recording.
func (o *Odd) identify() {
	first := func(a, b At) int { return cmp.Or(a.Recording-b.Recording, a.Call-b.Call) }
	for _, k := range slices.SortedFunc(maps.Keys(o.Shots[0].objs), first) {
		if !slices.ContainsFunc(o.Shots, func(s *Shot) bool { return s.objs[k] == "" }) {
			o.Object = &SameOne{o.Shots[0].objs[k], k.Recording}
			return
		}
	}
	rec, seen := o.Shots[0].At.Recording, map[At]bool{}
	for _, s := range o.Shots {
		if s.loose {
			return
		}
		for k := range s.objs {
			if k.Recording != rec || seen[k] {
				return
			}
			seen[k] = true
		}
	}
	o.Apart = true
}

// contacts lists who called the function and what it called, as the recordings have it.
func (b *Behaviour) contacts(ix *Index, fn int, at map[int]int) {
	type key struct {
		fn, line int
		via      string
		start    bool
		old      bool
	}
	names := ix.keys()
	b.Callers, b.Callees = []Contact{}, []Contact{}
	seen := [2]map[key]int{{}, {}}
	for i, x := range ix.Recordings {
		rec, ok := at[i]
		if !ok {
			continue
		}
		for _, e := range x.Edges {
			from, to := -1, x.at[e.To]
			if e.From >= 0 {
				from = x.at[e.From]
			}
			for side, l := range []*[]Contact{&b.Callers, &b.Callees} {
				me, other, rfn := to, from, e.From
				if side == 1 {
					me, other, rfn = from, to, e.To
				}
				if me != fn || side == 1 && e.From < 0 {
					continue
				}
				k := key{other, e.Line, oneLine(e.Via), e.Go, ix.moved(x.Fns[e.To], max(to, 0)) || to < 0 || e.From >= 0 && (from < 0 || ix.moved(x.Fns[e.From], from)) || b.Recordings[rec].Old}
				c := Contact{Via: k.via, Go: e.Go, Old: k.old, At: At{rec, e.Call}}
				if rfn >= 0 {
					f := x.Fns[rfn]
					c.Name, c.File = oneLine((&Trace{Lang: ix.Lang}).fname(Fn{Pkg: f.Pkg, Name: f.Name})), oneLine(f.File)
					if other >= 0 {
						c.Key = names[other]
					} else {
						k.fn = -2 - rfn - i*1e6 // it's gone, so nothing tells whether two are the same
					}
				}
				if e.From >= 0 && !k.old && k.line > 0 {
					k.line += ix.Fns[from].Line - x.Fns[e.From].Line
				}
				c.Line = k.line
				n, ok := seen[side][k]
				if !ok {
					n = len(*l)
					seen[side][k] = n
					*l = append(*l, c)
				}
				d := &(*l)[n]
				if d.Calls += e.N; e.Counted {
					d.Counted += e.N
				} else if d.Calls == d.Counted+e.N { // the first that was recorded shows more
					d.At = c.At
				}
			}
		}
	}
	for _, l := range [][]Contact{b.Callers, b.Callees} {
		slices.SortStableFunc(l, func(x, y Contact) int {
			if x.Old != y.Old {
				return btoi(x.Old) - btoi(y.Old)
			}
			return y.Calls - x.Calls
		})
	}
}

// lines says of each line of the function what is known: whether a recorded call ran it, else what the index says.
func (b *Behaviour) lines(ix *Index, fn int, ran map[int]bool) {
	f := ix.Fns[fn]
	b.Code, b.Never, b.Unknown = []CodeLine{}, []Place{}, []Place{}
	if f.Old {
		b.Notes = append(b.Notes, "The code has changed since it was recorded, and nobody knows where the function is now. Record it again to see its lines.")
		return
	}
	src := strings.Split(ix.text[f.File], "\n")
	if f.Line < 1 || f.End > len(src) {
		return
	}
	is, why := map[int]string{}, map[int]string{}
	for l := f.Line; l <= f.End; l++ {
		r := ix.line(f.File, l)
		switch {
		case r.State == noCode:
		case ran[l]:
			r.State = "seen"
		case b.One: // the index knows nothing
			r.State, r.Why = "unseen", ""
			if n := b.Now.Counted + b.Now.quiet; n > 0 || b.Now.More {
				r.State, r.Why = unknown, "no recorded call ran it, but others were only counted"
			}
			for _, w := range b.Now.Ways {
				if k := slices.IndexFunc(w.Unsure, func(p Place) bool { return p.From <= l && l <= p.To }); k >= 0 {
					r.State, r.Why = unknown, w.Unsure[k].Why
				}
			}
		}
		is[l], why[l] = r.State, oneLine(r.Why)
		b.Code = append(b.Code, CodeLine{l, calm(src[l-1]), r.State})
	}
	never := unreached
	if b.One {
		never = "unseen"
	}
	add := func(to *[]Place, l int, why string) {
		k := len(*to) - 1
		if k >= 0 && (*to)[k].Why == why {
			between := false
			for x := (*to)[k].To + 1; x < l; x++ {
				between = between || is[x] != noCode
			}
			if !between {
				(*to)[k].To = l
				return
			}
		}
		*to = append(*to, Place{From: l, To: l, Text: strings.TrimSpace(calm(src[l-1])), Why: why})
	}
	for l := f.Line; l <= f.End; l++ {
		switch is[l] {
		case never:
			add(&b.Never, l, "")
		case unknown:
			add(&b.Unknown, l, why[l])
		}
	}
	if b.One {
		return
	}
	for k, r := range ix.pieces(fn) { // a branch can be a part of a line
		p := f.Pieces[k]
		for l := p[0]; r.State == unreached && l <= p[2] && l <= len(src); l++ {
			if is[l] == unreached || is[l] == noCode {
				continue
			}
			for _, c := range ix.code[f.File][l-1] {
				if at := [2]int{l, c}; !before(at, [2]int{p[0], p[1]}) && before(at, [2]int{p[2], p[3]}) {
					s := src[l-1]
					if l == p[2] {
						s = s[:min(p[3]-1, len(s))]
					}
					b.Never = append(b.Never, Place{From: l, To: l, Part: true, Text: strings.TrimSpace(calm(s[c-1:]))})
					break
				}
			}
		}
	}
	slices.SortStableFunc(b.Never, func(a, b Place) int { return a.From - b.From })
}
