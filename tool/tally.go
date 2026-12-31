package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// How often a function was called inside a call: by it, by all that it called, and in the goroutines, threads and tasks that these started,
// also after it returned. A number is only known if that can be shown for each call of the function: that it is inside, or that it isn't.
// One is outside if it began before, or if each step from it back up is known, to what the call itself is in or to what a test did
// itself. A step is known where the code of the caller names what it calls, or has the inner function written there. What a library
// calls can have been given to it by anyone, at any time before, and so can a function that is called through a variable.

// tally is what the recording tells of such a count.
type tally struct {
	n       int   // known to be inside
	calls   []int // those of them that are recorded
	loose   int   // that may be inside, or not
	in      []int // the calls with these: what nothing tells the start of
	outside int   // of loose: only counted, and nothing tells where
}

// whereabouts has the calls of each function, and the calls that made some which were only counted.
type whereabouts struct {
	calls, rest map[int][]int
	outside     map[int]int // counted, and nobody knows where. Those that a test made itself aren't in it
	tests       map[int]int // those
	counted     map[int]bool
	lines       map[string][]string
	ends        map[int]int
	makers      map[int][]int   // by inner function: the functions that can have made it
	later       map[[2]int]bool // see madeElsewhere
	busy        map[[2]int]bool
	at          map[int]int // the call that began with an event
	steps       map[int]int // see step
	first       int         // the first call that nothing here made
}

func (t *Trace) whereabouts() *whereabouts {
	if t.found == nil {
		w := &whereabouts{calls: map[int][]int{}, rest: map[int][]int{}, outside: map[int]int{}, tests: map[int]int{}, counted: map[int]bool{}, lines: map[string][]string{},
			ends: map[int]int{}, makers: map[int][]int{}, later: map[[2]int]bool{}, busy: map[[2]int]bool{}, at: map[int]int{}, steps: map[int]int{}, first: -1}
		for i, n := range t.Nodes {
			w.at[n.From] = i
			if n.Up < 0 && (w.first < 0 || n.From < t.Nodes[w.first].From) {
				w.first = i
			}
			w.calls[n.Fn] = append(w.calls[n.Fn], i)
			for _, r := range n.Rest {
				w.counted[r.Fn] = true
				if l := w.rest[r.Fn]; len(l) == 0 || l[len(l)-1] != i {
					w.rest[r.Fn] = append(l, i)
				}
			}
		}
		for _, r := range t.Rest {
			if w.counted[r.Fn] = true; r.Own && t.Check.Starts {
				w.tests[r.Fn] += r.N
			} else {
				w.outside[r.Fn] += r.N
			}
		}
		for fn, f := range t.Fns {
			if slices.Contains(t.Unknown, t.fname(f)) {
				w.counted[fn] = true
			}
		}
		t.found = w
	}
	return t.found
}

// tally counts the calls of the functions that is tells, in call i. With -1 it is what no recorded call made.
func (t *Trace) tally(i int, is func(fn int) bool) (c tally) {
	w := t.whereabouts()
	over := t.over(i)
	for fn := range t.Fns {
		if !is(fn) {
			continue
		}
		add := func(n, by int, in bool) bool {
			switch {
			case by >= 0:
				if c.loose += n; !slices.Contains(c.in, by) {
					c.in = append(c.in, by)
				}
			case in:
				c.n += n
				return true
			}
			return false
		}
		for _, j := range w.calls[fn] {
			if j == i {
				continue
			}
			if in, by := t.inside(i, j, over); add(1, by, in) {
				c.calls = append(c.calls, j)
			}
		}
		for _, j := range w.rest[fn] {
			for _, r := range t.Nodes[j].Rest {
				if r.Fn == fn {
					in, by := t.insideCounted(i, j, r, over)
					add(r.N, by, in)
				}
			}
		}
		if n := w.outside[fn]; i >= 0 {
			c.loose, c.outside = c.loose+n, c.outside+n
		} else {
			c.n += n + w.tests[fn]
		}
	}
	slices.Sort(c.calls)
	slices.Sort(c.in)
	return
}

// over has a call and all that it is in.
func (t *Trace) over(i int) map[int]bool {
	m := map[int]bool{}
	for ; i >= 0; i = t.Nodes[i].Up {
		m[i] = true
	}
	return m
}

// inside tells whether call j ran in call i or in what that started, or by which call if nobody knows. over is what i is in.
func (t *Trace) inside(i, j int, over map[int]bool) (in bool, by int) {
	if i < 0 {
		for t.Nodes[j].Up >= 0 {
			j = t.Nodes[j].Up
		}
		if t.adrift(j) {
			return false, j
		}
		return true, -1
	}
	if over[j] {
		return j == i, -1
	}
	began := t.Nodes[i].From
	lost := -1   // the first step that nothing shows
	doubt := -1  // the same, if it only matters for what is above: a start of its own that isn't shown
	out := false // it began before, or is of what did
	for x := j; ; x = t.Nodes[x].Up {
		n := t.Nodes[x]
		if n.From < began && lost < 0 {
			out = true
		}
		if on, ok := t.whereabouts().at[n.On]; ok && n.On > 0 && !out && lost < 0 { // such as a callback of what call i completed
			if in, by := t.inside(i, on, over); in || by >= 0 || on == i {
				lost = x
			}
		}
		if s := t.step(x); s != sure && !out && lost < 0 && !(s == inPlace && t.madeElsewhere(i, n.Fn, false)) && !t.madeElsewhere(i, n.Fn, true) {
			lost = x
		}
		if doubt < 0 && (n.Bg || n.Go && t.step(x) != sure) {
			doubt = x
		}
		if n.Up == i {
			return doubt < 0, doubt
		}
		if n.Up < 0 || over[n.Up] {
			break
		}
	}
	if out || lost < 0 {
		return false, -1
	}
	return false, lost
}

// insideCounted is inside for calls that were only counted: r of call j.
func (t *Trace) insideCounted(i, j int, r Rest, over map[int]bool) (in bool, by int) {
	if i < 0 {
		return t.inside(i, j, over)
	}
	if j == i {
		return true, -1
	}
	if in, by = t.inside(i, j, over); in || by >= 0 && !over[j] {
		return
	}
	n := t.Nodes[j]
	if n.To < t.Nodes[i].From && r.By < 0 {
		return false, -1
	}
	if r.By < 0 && r.Line > 0 {
		if s := t.written(n.Fn, r.Fn, r.Line, false); s == sure || s == inPlace && t.madeElsewhere(i, r.Fn, false) {
			return false, -1
		}
	}
	return false, j
}

// How far a step up is shown.
const (
	unsure  = iota
	inPlace // a library called an inner function where that is written. It can have been one from an earlier time
	sure
)

// step tells how far it is shown that the call above x made it, or started it.
func (t *Trace) step(x int) int {
	w := t.whereabouts()
	s, ok := w.steps[x]
	if !ok {
		s = t.shown(x)
		w.steps[x] = s
	}
	return s
}

func (t *Trace) shown(x int) int {
	n := t.Nodes[x]
	switch {
	case n.Up < 0:
		if n.Own && t.Check.Starts {
			return sure
		}
		return unsure
	case n.Bg || n.Back || n.Line == 0:
		return unsure
	case n.Go:
		if !t.Check.Starts {
			return unsure
		}
		return t.written(t.Nodes[n.Up].Fn, n.Fn, n.Line, true)
	case n.Via != "" || n.Past:
		return min(inPlace, t.written(t.Nodes[n.Up].Fn, n.Fn, n.Line, false))
	}
	if s := t.written(t.Nodes[n.Up].Fn, n.Fn, n.Line, false); s != inPlace {
		return s
	}
	return sure
}

// written tells whether function by names fn at a line, or has it written there. start is for what runs on its own from there.
func (t *Trace) written(by, fn, line int, start bool) int {
	p, f := t.Fns[by], t.Fns[fn]
	if f.Lit {
		switch {
		case !writtenIn(p, f):
			return unsure
		case start:
			return sure
		case line >= f.Line && line <= f.End || f.Defer:
			return inPlace
		}
		return unsure
	}
	w := t.whereabouts()
	src, ok := w.lines[p.File]
	if !ok {
		src = strings.Split(t.Files[p.File], "\n")
		w.lines[p.File] = src
	}
	if line < 1 || line > len(src) {
		return unsure
	}
	parts := strings.Split(plainFn(f.Name), ".")
	name := parts[len(parts)-1]
	bareName := start                                       // no arguments have to follow
	if len(parts) > 1 && (name == "get" || name == "set") { // a property of C#
		name, bareName = parts[len(parts)-2], true
	}
	if len(parts) > 1 && (name == "new" || name == "__init__") {
		name = parts[len(parts)-2]
		if p := strings.Index(src[line-1], "new("); f.Name != "" && strings.HasSuffix(f.Name, ".new") && p >= 0 { // C# can leave the type out
			return sure
		}
	}
	for s, k := src[line-1], 0; k < len(s); {
		at := strings.Index(s[k:], name)
		if at < 0 {
			break
		}
		at += k
		k = at + len(name)
		if at > 0 && isWord.MatchString(s[at-1:at]) || !bareName && !called.MatchString(s[k:]) || bareName && k < len(s) && isWord.MatchString(s[k:k+1]) {
			continue
		}
		return sure
	}
	if !start && !strings.Contains(src[line-1], "(") { // it left the function there, so this was deferred
		for _, s := range src[p.Line-1 : line-1] {
			if _, d, ok := strings.Cut(s, "defer "); ok && regexp.MustCompile(`(?:^|[^\pL\pN_])`+regexp.QuoteMeta(name)+`\(`).MatchString(d) {
				return sure
			}
		}
	}
	return unsure
}

var isWord = regexp.MustCompile(`[\pL\pN_$]`)
var called = regexp.MustCompile(`^\s*(?:<[^()]*>|\[[^()]*\])?\s*[({]`)
var typeArgs = regexp.MustCompile(`[<\[].*[>\]]`)

func plainFn(name string) string { return typeArgs.ReplaceAllString(name, "") }

// writtenIn tells whether inner function f is written in p, itself or in another one there.
func writtenIn(p, f Fn) bool {
	return p.File == f.File && f.Of != "" && (p.Name == f.Of || p.Of == f.Of) && p.Line <= f.Line && p.End >= f.End
}

// madeElsewhere tells whether an inner function was never made in call i or in what that started, also not one that is only counted.
// later asks for more: all were only made when that had ended, so none was given to it either.
func (t *Trace) madeElsewhere(i, fn int, later bool) bool {
	f, w := t.Fns[fn], t.whereabouts()
	if !f.Lit || f.Of == "" || !t.Check.Whole { // it can be one that was made before the recording began, such as a decorator's
		return false
	}
	key := [2]int{2*i + btoi(later), fn}
	if is, ok := w.later[key]; ok {
		return is
	}
	if w.busy[key] {
		return true // what made it is of the same kind, and the first of them was made by another
	}
	makers, ok := w.makers[fn]
	if !ok {
		for k, g := range t.Fns {
			if k != fn && writtenIn(g, f) {
				makers = append(makers, k)
			}
		}
		w.makers[fn] = makers
	}
	w.busy[key] = true
	is, over := len(makers) > 0, t.over(i)
	for _, k := range makers {
		if is = is && !w.counted[k]; !is {
			break
		}
		for _, c := range w.calls[k] {
			if later && t.Nodes[c].From < t.end(i) {
				is = false
				break
			}
			if in, by := t.inside(i, c, over); in || by >= 0 {
				is = false
				break
			}
		}
	}
	delete(w.busy, key)
	if len(w.busy) == 0 || !is {
		w.later[key] = is
	}
	return is
}

// end is when call i and all that it is known to have started had ended, or after all if some never did.
func (t *Trace) end(i int) int {
	w := t.whereabouts()
	if e, ok := w.ends[i]; ok {
		return e
	}
	end := 0
	in := map[int]bool{i: true} // a parent comes before its calls
	for j := i; j < len(t.Nodes); j++ {
		if n := t.Nodes[j]; in[j] || in[n.Up] {
			if in[j] = true; n.Open {
				end = 1 << 60
				break
			}
			end = max(end, n.To)
		}
	}
	w.ends[i] = end
	return end
}

// adrift tells whether nothing shows that a test made a call that nothing here made. The first thread is taken for the test's.
func (t *Trace) adrift(r int) bool {
	n, first := t.Nodes[r], t.whereabouts().first
	return !n.Own && r != first && (n.Go || n.Back || n.Via != "" && !n.Outer || n.G != t.Nodes[first].G)
}

// ref names a call.
func (t *Trace) ref(i int) string { return fmt.Sprintf("#%d %s", i, t.name(i)) }

func (t *Trace) refs(l []int) string {
	var s []string
	for _, i := range l {
		s = append(s, t.ref(i))
	}
	return listed(few(s))
}

// settled tells why a count isn't known, if it isn't.
func (t *Trace) settled(i int, c tally, name string) error {
	if c.loose > 0 {
		var where []string
		if c.in != nil {
			where = append(where, "in "+t.refs(c.in))
		}
		if c.outside > 0 {
			where = append(where, "in what was only counted")
		}
		return fmt.Errorf("the recording is sure of %s of %s, but %s ran %s, and nothing tells whether this call started that. Say what they did with evidence on those calls themselves",
			count(c.n, "call", "calls"), name, count(c.loose, "more", "more"), strings.Join(where, " and "))
	}
	if !t.Check.Late {
		return nil
	}
	in := map[int]bool{i: true} // a parent comes before its calls
	for j := i; j < len(t.Nodes); j++ {
		if in[j] = in[j] || in[t.Nodes[j].Up] && !t.Nodes[j].Bg; in[j] && t.Nodes[j].Open {
			return fmt.Errorf("%s was still running when the time limit stopped the test, so how often %s would have been called isn't known", t.ref(j), name)
		}
	}
	return nil
}

// listed names the calls of a count, with the goroutines they ran in.
func (t *Trace) listed(i int, c tally) string {
	var s []string
	for _, j := range c.calls {
		x := fmt.Sprintf("#%d", j)
		for k := j; k != i; k = t.Nodes[k].Up {
			if t.Nodes[k].Go {
				if x += " in the " + t.Lang.Task + " " + t.ref(k); k == j {
					x = fmt.Sprintf("#%d, a %s of its own", j, t.Lang.Task)
				}
				break
			}
		}
		s = append(s, x)
	}
	if n := c.n - len(c.calls); n > 0 {
		s = append(s, fmt.Sprintf("%d only counted", n))
	}
	if s == nil {
		return ""
	}
	return ". It counts what ran in this call and in all that it started: " + strings.Join(few(s), "; ")
}

// meanwhile names what began while call i ran and has no known start.
func (t *Trace) meanwhile(i int) (l []string) {
	over := t.over(i)
	for r, n := range t.Nodes {
		if n.Up < 0 && n.From > t.Nodes[i].From && n.From < t.Nodes[i].To && !over[r] && t.adrift(r) {
			l = append(l, t.ref(r))
		}
	}
	return
}
