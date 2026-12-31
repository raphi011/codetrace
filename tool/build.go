package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

const redacted = "‹redacted›"

func builtin() string {
	var a []string
	for _, x := range adapters {
		a = append(a, x.name())
	}
	return strings.Join(a, ", ")
}

// builder turns events into calls.
type builder struct {
	*Trace
	p      *Program
	hide   *regexp.Regexp
	open   map[int][]int   // open calls by thread
	starts map[int]spawn   // by tok
	parked map[int]int     // suspended calls by tok
	left   map[string]int  // s and g events still to come, by kind and tok
	held   map[int][]event // threads that are ahead of an s or g of another one
	wait   map[string][]int
	until  map[int][2]int     // the line that a suspended call got to
	early  map[int]int        // when the call of a tok resumed, before its s
	rest   []event            // calls that were only counted
	flying map[int]bool       // threads where what a function that is to be redacted threw goes from call to call
	thrown map[string]bool    // all that such functions threw
	read   map[string]*seenIn // values with the numbers of objects
	marks  []*seenIn          // what those say that mask had last
}
type spawn struct{ node, line, q int }

func build(p *Program, es []event, hide *regexp.Regexp) (*Trace, error) {
	b := &builder{&Trace{Module: p.Module, Command: p.Command, Lang: p.Lang, Files: p.Files, Refs: p.Refs, Defs: p.Defs, Fns: p.Fns, Segs: p.Segs, Loops: p.Loops, Flow: p.Flow, Nodes: []Node{}, quiet: map[int]int{}, jumps: map[int][]int{}},
		p, hide, map[int][]int{}, map[int]spawn{}, map[int]int{}, map[string]int{}, map[int][]event{}, map[string][]int{}, map[int][2]int{}, map[int]int{}, nil, map[int]bool{}, map[string]bool{}, map[string]*seenIn{}, nil}
	for _, e := range es {
		if e.K == "s" || e.K == "g" {
			b.left[e.K+fmt.Sprint(e.Tok)]++
		}
	}
	for _, e := range es {
		if err := b.feed(e); err != nil {
			return nil, err
		}
	}
	for _, q := range b.held { // its s or g came later on the same thread, or never could
		return nil, b.unbalanced(q[0], "tok %d is used before it was given out", q[0].Tok)
	}
	b.Check.Notes = p.Notes
	if err := b.counted(); err != nil {
		return nil, err
	}
	b.end(es[len(es)-1].Q + 1)
	b.leave()
	if len(b.thrown) > 0 {
		b.hush()
	}
	return b.Trace, nil
}

// feed takes an event, or holds it and all that follows on its thread. A thread can log that
// a call goes on before the one that suspended it is done leaving.
func (b *builder) feed(e event) error {
	if _, ok := b.parked[e.Tok]; e.K == "r" && !ok {
		b.early[e.Tok] = e.Q
	}
	if len(b.held[e.G]) > 0 {
		b.held[e.G] = append(b.held[e.G], e)
		return nil
	}
	need := ""
	switch e.K {
	case "r", "d":
		if _, ok := b.parked[e.Tok]; !ok {
			need = "s"
		}
	case "e":
		if _, ok := b.starts[e.Tok]; !ok && e.Tok > 0 {
			need = "g"
		}
	}
	if k := need + fmt.Sprint(e.Tok); need != "" && b.left[k] > 0 {
		b.held[e.G] = []event{e}
		b.wait[k] = append(b.wait[k], e.G)
		return nil
	}
	if err := b.take(e); err != nil {
		return err
	}
	if e.K != "s" && e.K != "g" {
		return nil
	}
	k := e.K + fmt.Sprint(e.Tok)
	b.left[k]--
	gs := b.wait[k]
	delete(b.wait, k)
	for _, g := range gs {
		q := b.held[g]
		delete(b.held, g)
		for _, x := range q {
			if err := b.feed(x); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *builder) unbalanced(e event, f string, a ...any) error {
	return fmt.Errorf("unbalanced recording at event %d (%s) on %s %d: "+f, append([]any{e.Q, e.K, b.Lang.Task, e.G}, a...)...)
}

func (b *builder) mask(names, v []string) []string {
	if b.marks = b.marks[:0]; v == nil {
		return []string{}
	}
	for i := range v {
		var in *seenIn
		if i < len(names) && secret(b.hide, names[i]) {
			v[i] = redacted
		} else {
			v[i], in = b.numbers(conceal(v[i], b.hide))
		}
		b.marks = append(b.marks, in)
	}
	return v
}

// hush redacts what was thrown by a function that is to be redacted, whoever threw it on or caught it.
func (b *builder) hush() {
	all := func(vs []string) {
		for i, v := range vs {
			if b.thrown[v] {
				vs[i] = redacted
			}
		}
	}
	for i := range b.Nodes {
		n := &b.Nodes[i]
		if b.thrown[n.Threw] {
			n.Threw = redacted
		}
		all(n.In)
		all(n.Post)
		all(n.Out)
		for _, v := range n.Vals {
			all(v.V)
		}
	}
}

// hushed tells whether a function's results and what it throws are to be redacted.
func (b *builder) hushed(f Fn) bool { return secret(b.hide, f.Name) }

func (b *builder) take(e event) error {
	flying := b.flying[e.G]
	if e.K != "j" && e.K != "o" && e.K != "h" {
		delete(b.flying, e.G)
	}
	s := b.open[e.G]
	top := -1
	if len(s) > 0 {
		top = s[len(s)-1]
	}
	if e.Of > 0 && e.K != "o" { // such as in the body of a loop over a function, which that calls
		k := slices.IndexFunc(s, func(i int) bool { return b.Nodes[i].From == e.Of })
		if k < 0 || !slices.Contains([]string{"e", "b", "v", "j", "g", "s"}, e.K) {
			return fmt.Errorf("event %d (%s) can't be of event %d: no call that started there is open on this thread", e.Q, e.K, e.Of)
		}
		top = s[k]
	}
	switch e.K {
	case "v", "g", "j":
		if top < 0 {
			break
		}
		if f := b.Fns[b.Nodes[top].Fn].File; e.ID < 1 || e.To < 0 && (e.K != "j" || e.To != untold) || max(e.ID, e.To) > b.p.lines(f) {
			return fmt.Errorf("event %d (%s) in %s: %s has no line %d", e.Q, e.K, b.name(top), f, max(e.ID, e.To))
		}
	case "x", "p", "s": // leaves its thread
		if top < 0 {
			return b.unbalanced(e, "%s ends, but no call is open", b.fname(b.Fns[e.ID]))
		}
		if f := b.Fns[e.ID]; e.Last != 0 && (e.Last < f.Line || e.Last > f.End) {
			return fmt.Errorf("event %d (%s): %s has no line %d", e.Q, e.K, b.fname(f), e.Last)
		}
		if b.Nodes[top].Fn != e.ID {
			return b.unbalanced(e, "%s ends, but %s is open", b.fname(b.Fns[e.ID]), b.name(top))
		}
		b.open[e.G] = s[:len(s)-1]
		if k := slices.Index(s, top); e.Of > 0 && k < len(s)-1 { // others on top of it stay
			b.open[e.G] = slices.Delete(slices.Clone(s), k, k+1)
		}
	case "r", "d":
		i, ok := b.parked[e.Tok]
		if !ok {
			return b.unbalanced(e, "%s goes on, but nothing is suspended as tok %d", b.fname(b.Fns[e.ID]), e.Tok)
		}
		if b.Nodes[i].Fn != e.ID {
			return b.unbalanced(e, "%s goes on as tok %d, which stands for %s", b.fname(b.Fns[e.ID]), e.Tok, b.name(i))
		}
		delete(b.parked, e.Tok)
		w := b.Nodes[i].Waits
		w[len(w)-1][1] = e.Q
		top = i
	}
	switch e.K {
	case "e":
		b.Check.Enters++
		fn := b.Fns[e.ID]
		n := Node{Fn: e.ID, Up: top, At: e.Q, From: e.Q, G: e.G, In: b.mask(fn.Params, e.In), Via: e.Via, Segs: [][2]int{{fn.Seg, e.Q}}, Out: []string{}, Post: []string{}, Vals: []Val{}}
		if g, ok := b.starts[e.Tok]; ok && e.Tok > 0 { // also on a thread with other calls open, such as an event loop's
			n.Up, n.Line, n.At, n.Go, n.Via = g.node, g.line, g.q, true, ""
		} else if top >= 0 {
			n.Line = site(e.CS, b.Fns[b.Nodes[top].Fn])
			n.Past = e.Via == "" && len(e.CS) > 0 && site(e.CS[:1], b.Fns[b.Nodes[top].Fn]) == 0
		}
		b.open[e.G] = append(s, len(b.Nodes))
		b.Nodes = append(b.Nodes, n)
		b.saw(len(b.Nodes)-1, e, "in", fn.Params, n.In)
	case "x", "p":
		b.Check.Exits++
		n := &b.Nodes[top]
		fn := b.Fns[n.Fn]
		n.To, n.Post = e.Q, b.mask(fn.Params, e.In)
		b.saw(top, e, "after", fn.Params, n.Post)
		if e.K == "x" {
			n.Out = b.mask(fn.Results, e.Out)
			b.saw(top, e, "out", fn.Results, n.Out)
			for i := range n.Out {
				if b.hushed(fn) {
					n.Out[i] = redacted
				}
			}
			if l := cmp.Or(e.Last, site(e.CS, fn)); l > 0 {
				n.Stops = append(n.Stops, stop{e.Q, l, 0, e.Col})
			}
			break
		}
		if n.Panic = site(e.CS, fn); n.Panic == 0 {
			n.Panic = fn.End
		}
		n.Stops = append(n.Stops, stop{e.Q, cmp.Or(e.Last, n.Panic), 0, e.Col})
		if len(e.Out) > 0 {
			n.Threw, _ = b.numbers(conceal(e.Out[0], b.hide))
		}
		for i := top; i >= 0 && !flying; i = b.Nodes[i].Up { // what such a function calls may throw it, too
			flying = b.hushed(b.Fns[b.Nodes[i].Fn])
		}
		if flying || b.thrown[n.Threw] {
			b.flying[e.G] = true
			if n.Threw != "" && !strings.Contains(n.Threw, redacted) {
				b.thrown[n.Threw] = true
			}
		}
	case "s":
		if i, ok := b.parked[e.Tok]; ok {
			return b.unbalanced(e, "tok %d already stands for %s", e.Tok, b.name(i))
		}
		b.parked[e.Tok] = top
		n := &b.Nodes[top]
		l := site(e.CS, b.Fns[n.Fn])
		q := e.Q
		if r, ok := b.early[e.Tok]; ok {
			q = min(q, r)
			delete(b.early, e.Tok)
		}
		n.Waits = append(n.Waits, [3]int{q, 0, l})
		b.until[top] = [2]int{cmp.Or(e.Last, l), e.Col}
	case "r":
		b.open[e.G] = append(s, top)
	case "d":
		b.Check.Exits++
		n := &b.Nodes[top]
		n.To, n.Dropped = e.Q, true
	case "b":
		if top >= 0 {
			if f := b.Segs[e.ID].Fn; f != b.Nodes[top].Fn {
				return b.unbalanced(e, "segs[%d] is of %s, but %s is open", e.ID, b.fname(b.Fns[f]), b.name(top))
			}
			b.Nodes[top].Segs = append(b.Nodes[top].Segs, [2]int{e.ID, e.Q})
		}
	case "v":
		if top >= 0 {
			v, fn := b.mask(e.N, e.In), b.Fns[b.Nodes[top].Fn]
			for i := range v {
				if b.hushed(fn) && slices.Contains(fn.Results, e.N[i]) {
					v[i] = redacted
				}
			}
			b.saw(top, e, "at", e.N, v)
			b.Nodes[top].Vals = append(b.Nodes[top].Vals, Val{e.Q, e.ID, e.N, v})
		}
	case "j":
		b.jumps[top] = append(b.jumps[top], e.Q)
		if top >= 0 && (e.To <= 0 || e.To > e.ID+1) { // else it left nothing out
			b.Nodes[top].Stops = append(b.Nodes[top].Stops, stop{e.Q, e.ID, e.To, e.Col})
		}
	case "h":
		if n, ok := b.quiet[e.ID]; e.Count == 0 || ok && n < 0 {
			b.quiet[e.ID] = -1
		} else {
			b.quiet[e.ID] = n + e.Count
		}
	case "g":
		b.starts[e.Tok] = spawn{top, e.ID, e.Q}
	case "o":
		b.rest = append(b.rest, e)
	}
	return nil
}

// counted gives each call those that it made and that were only counted.
func (b *builder) counted() error {
	at, known := map[int]int{}, map[int]int{}
	for i, n := range b.Nodes {
		at[n.From] = i
	}
	for _, e := range b.rest {
		known[e.ID] += e.Count
		r := Rest{Q: e.Q, Fn: e.ID, By: e.By, N: e.Count}
		i, ok := at[e.Of]
		if e.Of == 0 {
			b.Rest = append(b.Rest, r)
			continue
		} else if !ok {
			return fmt.Errorf("event %d (o): no call started at event %d", e.Q, e.Of)
		}
		n := &b.Nodes[i]
		if e.By < 0 {
			r.Line = site(e.CS, b.Fns[n.Fn])
		}
		n.Rest = append(n.Rest, r)
	}
	for i, f := range b.Fns {
		if n := b.fname(f); b.quiet[f.Seg] != 0 && known[i] == 0 && !slices.Contains(b.Unknown, n) {
			b.Unknown = append(b.Unknown, n)
		} else if b.quiet[f.Seg] < 0 && known[i] > 0 {
			b.quiet[f.Seg] = known[i]
		}
	}
	for i, s := range b.Segs {
		if f := b.Fns[s.Fn]; b.quiet[i] != 0 && known[s.Fn] == 0 && b.quiet[f.Seg] == 0 {
			return fmt.Errorf("segs[%d] ran in calls of %s that aren't recorded (h), but nothing tells of such calls: neither an o nor an h of its first segment", i, b.fname(f))
		}
	}
	return nil
}

// calls is how often a function was called in call i and in all that it called.
func (t *Trace) calls(i int, name string) (n int) {
	in := map[int]bool{i: true} // a parent comes before its calls
	for j := i; j < len(t.Nodes); j++ {
		if !in[j] && !in[t.Nodes[j].Up] {
			continue
		}
		in[j] = true
		if j != i && t.name(j) == name {
			n++
		}
		for _, r := range t.Nodes[j].Rest {
			if t.fname(t.Fns[r.Fn]) == name {
				n += r.N
			}
		}
	}
	return n
}

// end closes what never ended. Where it got to is known if a call that it made didn't end either.
func (b *builder) end(q int) {
	open, made := map[int]int{}, map[int][]int{} // the line of the last such call that each made, and all that it made
	for i, n := range b.Nodes {
		made[n.Up] = append(made[n.Up], i)
	}
	for i := len(b.Nodes) - 1; i >= 0; i-- {
		n := &b.Nodes[i]
		if suspended := len(n.Waits) > 0 && n.Waits[len(n.Waits)-1][1] == 0; n.To == 0 && !suspended {
			if l, ok := open[i]; ok && l > 0 {
				n.Stops = append(n.Stops, stop{q, l})
			} else {
				n.Stops = append(n.Stops, stop{q, b.last(i, made[i]), untold})
			}
		}
		if _, ok := open[n.Up]; !ok && n.To == 0 && !n.Go {
			open[n.Up] = n.Line
		}
	}
	for i := range b.Nodes {
		n := &b.Nodes[i]
		k := len(n.Waits) - 1
		if n.To == 0 {
			// What a dropped call was waiting for goes with it.
			n.To, n.Dropped = q, k >= 0 && n.Waits[k][1] == 0 && n.Up >= 0 && b.Nodes[n.Up].Dropped
			if n.Dropped {
				n.To = max(n.From, b.Nodes[n.Up].To)
				b.Check.Exits++
			}
			n.Open = !n.Dropped
		}
		if k >= 0 && n.Waits[k][1] == 0 {
			n.Waits[k][1] = n.To
		}
		if k >= 0 && (n.Open || n.Dropped) && n.Waits[k][1] == n.To && b.until[i][0] > 0 {
			n.Stops = append(n.Stops, stop{n.To, b.until[i][0], 0, b.until[i][1]})
		}
	}
}

// first is the first line of a segment with code of its own.
func (t *Trace) first(seg int) int {
	s := t.Segs[seg]
	l, line := t.lines(t.Fns[s.Fn].File), s.A[0]
	for ; line < s.B[0]; line++ {
		if l.code[line-1] && slices.Contains(l.asks[line-1], seg) {
			return line
		}
	}
	return s.A[0]
}

// last is the line of the last thing that a call is known to have done.
func (b *builder) last(i int, made []int) int {
	n, q, line := b.Nodes[i], 0, 0
	at := func(x, l int) {
		if x >= q && l > 0 {
			q, line = x, l
		}
	}
	if k := len(n.Segs) - 1; k >= 0 { // it got to the first line with code of what it entered
		at(n.Segs[k][1], b.first(n.Segs[k][0]))
	}
	for _, v := range n.Vals {
		at(v.Q, v.Line)
	}
	for _, r := range n.Rest {
		at(r.Q, r.Line)
	}
	for _, s := range n.Stops {
		at(s[0], s[2])
	}
	for _, k := range made {
		at(b.Nodes[k].At, b.Nodes[k].Line)
	}
	return line
}

// secret tells whether a name matches: as it is, or a part of it such as token in u.Token or "token".
func secret(hide *regexp.Regexp, name string) bool {
	if hide == nil {
		return false
	}
	if u, err := strconv.Unquote(name); err == nil {
		name = u
	}
	return hide.MatchString(name) || slices.ContainsFunc(strings.Split(name, "."), hide.MatchString)
}

var key = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"|[\pL\pN_$][\pL\pN_$.-]*): `)

// conceal redacts the matching fields and keys inside a value. The runtime of an adapter
// already did, unless it forgot one.
func conceal(v string, hide *regexp.Regexp) string {
	if hide == nil {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		n := 1
		if i > 0 && (v[i-1] == '{' || strings.HasSuffix(v[:i], ", ")) {
			if m := key.FindStringSubmatch(v[i:]); m != nil {
				b.WriteString(m[0])
				i += len(m[0])
				if secret(hide, m[1]) {
					b.WriteString(redacted)
					i += valueEnd(v[i:])
				}
				continue
			}
		}
		if v[i] == '"' {
			n = quoteEnd(v[i:])
		}
		b.WriteString(v[i : i+n])
		i += n
	}
	return b.String()
}

func quoteEnd(s string) int {
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
		} else if s[i] == '"' {
			return i + 1
		}
	}
	return len(s)
}

func valueEnd(s string) int {
	d := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			i += quoteEnd(s[i:]) - 1
		case '{', '[', '(':
			d++
		case '}', ']', ')':
			if d--; d < 0 {
				return i
			}
		case ',':
			if d == 0 && strings.HasPrefix(s[i:], ", ") {
				return i
			}
		}
	}
	return len(s)
}

func (t *Trace) segsOf(file string) (in []int) {
	for i, s := range t.Segs {
		if t.Fns[s.Fn].File == file {
			in = append(in, i)
		}
	}
	return
}

// innermost is the segment of these at a position, or -1.
func (t *Trace) innermost(in []int, at [2]int) int {
	best := -1
	for _, i := range in {
		if s := t.Segs[i]; !before(at, s.A) && (before(at, s.B) || at == s.A) && (best < 0 || !before(s.A, t.Segs[best].A)) {
			best = i
		}
	}
	return best
}

// untold is where a call goes on when nothing tells: it never ended, or the adapter says so.
const untold = -1

// leaving is a time that a segment started and wasn't run to its end.
type leaving struct{ q, seg, line, to, col int } // when it started, where it left, and the line where it went on, or 0, or untold

// skips tells whether it didn't get to a place. Without a column that is the line.
func (x leaving) skips(line, col int) bool {
	return (x.line < line || x.line == line && x.col > 0 && x.col < col) && (x.to <= 0 || line < x.to)
}

// got tells whether what left a segment after one start got to a place: yes, no or unknown.
func got(left []leaving, line, col int) string {
	how := "yes"
	for _, x := range left {
		if x.skips(line, col) {
			if x.to != untold {
				return "no"
			}
			how = "unknown"
		}
	}
	return how
}

// looks counts the steps of what could grow with the square of a trace, for the tests.
var looks atomic.Int64

// leave finds for each call the starts of segments that it left early, in one pass over its events.
func (t *Trace) leave() {
	t.known = &knownLines{}
	of := map[int][]int{} // segments by function
	for i, s := range t.Segs {
		of[s.Fn] = append(of[s.Fn], i)
	}
	t.odd = nil
	odd := func(i int, f string, a ...any) {
		t.odd = append(t.odd, fmt.Sprintf("%s:%d %s: ", t.Fns[t.Nodes[i].Fn].File, t.Fns[t.Nodes[i].Fn].Line, t.name(i))+fmt.Sprintf(f, a...))
	}
	for i := range t.Nodes {
		t.Nodes[i].made = nil
	}
	for i := range t.Nodes {
		n := &t.Nodes[i]
		if n.Up >= 0 {
			up := &t.Nodes[n.Up]
			up.made = append(up.made, [2]int{n.Line, n.At})
			if t.jumps != nil && n.Panic > 0 && !n.Go && !t.Fns[n.Fn].Defer && n.Via == "" && !n.Past && n.Waits == nil && up.Waits == nil { // it can't just have gone on
				k, _ := slices.BinarySearchFunc(up.Segs, n.To, func(s [2]int, q int) int { return s[1] - q })
				next := up.To
				if k < len(up.Segs) {
					next = up.Segs[k][1]
				}
				if !slices.ContainsFunc(up.Stops, func(s stop) bool { return s[0] > n.To && s[0] <= next }) &&
					!slices.ContainsFunc(t.jumps[n.Up], func(q int) bool { return q > n.To && q <= next }) {
					odd(n.Up, "%s threw at line %d, and no event says that it left that line, or that code which isn't recorded is in between: its e has no via, and its cs begins in the caller", t.name(i), n.Line)
				}
			}
		}
		if n.left = nil; len(n.Stops) == 0 {
			continue
		}
		looks.Add(int64(len(n.Segs)))
		stops := slices.Clone(n.Stops)
		slices.SortStableFunc(stops, func(a, b stop) int { return a[0] - b[0] })
		n.left = map[int][]leaving{}
		around, last, seen, k := map[[2]int][]int{}, map[int]int{}, map[leaving]bool{}, 0 // segments by line, and when each started last
		for _, x := range stops {
			for ; k < len(n.Segs) && n.Segs[k][1] <= x[0]; k++ {
				last[n.Segs[k][0]] = n.Segs[k][1]
			}
			at := [2]int{x[1], x[3]}
			in, ok := around[at]
			if !ok {
				looks.Add(int64(len(of[n.Fn])))
				for _, s := range of[n.Fn] {
					// With a column, what only starts or ends on that line has no part in it.
					if a, z := t.Segs[s].A, t.Segs[s].B; at[1] > 0 && !before(at, a) && before(at, z) || at[1] == 0 && x[1] >= a[0] && x[1] <= z[0] {
						in = append(in, s)
					}
				}
				around[at] = in
			}
			looks.Add(int64(len(in)))
			// Go runs what a return deferred at the closing brace, whatever ran before.
			if x[1] != t.Fns[n.Fn].End && !slices.ContainsFunc(in, func(s int) bool { return last[s] > 0 }) {
				odd(i, "it left line %d early, which it never got to", x[1])
			}
			for _, s := range in {
				if q, ok := last[s]; ok && !slices.ContainsFunc(in, func(o int) bool { // that start is over if what is around it started again
					return last[o] > q && t.holds(o, s)
				}) {
					if l := (leaving{q, s, x[1], x[2], x[3]}); !seen[l] {
						seen[l] = true
						n.left[q] = append(n.left[q], l)
					}
				}
			}
		}
	}
}

// holds tells whether segment o is around segment s.
func (t *Trace) holds(o, s int) bool {
	a, b := t.Segs[o], t.Segs[s]
	return o != s && (a.A != b.A || a.B != b.B) && !before(b.A, a.A) && !before(a.B, b.B)
}

// ran tells whether call i got to a line of a segment between two events: yes, no, or unknown where it never ended.
func (t *Trace) ran(i, seg, line, lo, hi int) string {
	n, how, skipped := t.Nodes[i], "no", -1
	from, _ := slices.BinarySearchFunc(n.Segs, lo, func(s [2]int, q int) int { return s[1] - q })
	for _, h := range n.Segs[from:] {
		if h[1] >= hi {
			break
		}
		if h[0] != seg {
			continue
		}
		left := n.left[h[1]]
		looks.Add(int64(1 + len(left)))
		if x := got(left, line, 0); x == "yes" {
			return x
		} else if x == "unknown" {
			how = x
		}
		if skipped < 0 {
			skipped = h[1]
		}
	}
	if skipped >= 0 && t.did(i, line, skipped, hi) { // an argument can be on a line below its call
		return "yes"
	}
	return how
}

// did tells whether anything is known to have happened on a line.
func (t *Trace) did(i, line, lo, hi int) bool {
	n := t.Nodes[i]
	return slices.ContainsFunc(n.Vals, func(v Val) bool { return v.Line == line && v.Q >= lo && v.Q < hi }) ||
		slices.ContainsFunc(n.Rest, func(r Rest) bool { return r.Line == line && r.Q >= lo && r.Q < hi }) ||
		slices.ContainsFunc(n.made, func(at [2]int) bool { return at[0] == line && at[1] >= lo && at[1] < hi })
}

// verify compares the segments that ran with what an independent tool says of a separate, untouched run.
func (t *Trace) verify(cov *Coverage) {
	t.Check.Mismatches = []string{}
	for _, n := range t.Nodes {
		if n.Open {
			t.Check.Open++
			f := t.Fns[n.Fn]
			if s := fmt.Sprintf("%s (%s:%d)", t.fname(f), f.File, f.Line); !slices.Contains(t.Check.OpenIn, s) {
				t.Check.OpenIn = append(t.Check.OpenIn, s)
			}
		}
	}
	if cov != nil {
		t.compare(cov)
	}
}

func (t *Trace) compare(cov *Coverage) {
	t.Check.Tool, t.Check.Counts = cov.Tool, true
	hits, inside, focused := map[int]int{}, map[int]bool{}, false
	in, by, seen := make([]bool, len(t.Nodes)), map[int][]int{}, map[int]bool{} // a parent comes before its calls
	for i, n := range t.Nodes {
		in[i] = n.Main || n.Up >= 0 && in[n.Up]
		focused = focused || n.Main
		for _, s := range n.Segs {
			hits[s[0]]++
			inside[s[0]] = inside[s[0]] || in[i]
			if k := by[s[0]]; len(k) == 0 || k[len(k)-1] != i {
				by[s[0]] = append(k, i)
			}
		}
	}
	for s, n := range t.quiet {
		hits[s] += max(n, 0)
	}
	// begins tells whether a place is the first of a segment. How far those calls got in it that are only counted isn't known.
	begins := func(seg, line, col int) bool {
		s, first := t.Segs[seg], t.first(seg)
		if line != first || col == 0 {
			return line <= first
		}
		l, from := t.lines(t.Fns[s.Fn].File).raw[line-1], 0
		if s.A[0] == line {
			from = min(s.A[1]-1, len(l))
		}
		return col <= len(l)-len(strings.TrimLeft(l[from:], "{( \t"))+1
	}
	late := map[int][][]leaving{} // by segment
	for _, n := range t.Nodes {
		for _, l := range n.left {
			late[l[0].seg] = append(late[l[0].seg], l)
		}
	}
	// reached is how often a place in a segment was, and how many times more it can have been. What left the segment
	// earlier on the same line counts as having got there, unless its column says otherwise.
	reached := func(seg, line, col int) (n, more int) {
		if n = hits[seg]; t.quiet[seg] > 0 && !begins(seg, line, col) {
			n, more = n-t.quiet[seg], t.quiet[seg]
		}
		looks.Add(int64(len(late[seg])))
		for _, l := range late[seg] {
			switch got(l, line, col) {
			case "no":
				n--
			case "unknown":
				n, more = n-1, more+1
			}
		}
		return
	}
	starts := map[string][]int{} // segments by the line they start on
	for i, s := range t.Segs {
		k := fmt.Sprintf("%s:%d", t.Fns[s.Fn].File, s.A[0])
		starts[k] = append(starts[k], i)
	}
	const unseen = "in code that the adapter doesn't know"
	causes := map[string][]string{}    // mismatches by what they have in common
	away := make([]bool, len(t.Nodes)) // in a goroutine or thread that isn't the test's
	only := map[int]bool{}             // functions that only those called
	for i, n := range t.Nodes {
		away[i] = n.Go || n.Bg || n.Up >= 0 && away[n.Up] || n.Up < 0 && n.G != t.Nodes[0].G
		was, ok := only[n.Fn]
		only[n.Fn] = away[i] && (was || !ok)
	}
	counted := map[int]int{} // calls that aren't recorded: the coverage vouches for the segments, and those for the calls
	for _, rs := range append([][]Rest{t.Rest}, rests(t.Nodes)...) {
		for _, r := range rs {
			counted[r.Fn] += r.N
		}
	}
	for i, f := range t.Fns {
		if n := t.quiet[f.Seg]; n > 0 && n != counted[i] {
			const why = "where the recording contradicts itself about calls that it only counted"
			causes[why] = append(causes[why], fmt.Sprintf("%s:%d %d calls counted, but it began %d times", f.File, f.Line, counted[i], n))
		}
	}
	if t.odd != nil {
		causes["where the recording contradicts itself about what left a line early"] = t.odd
	}
	for _, b := range cov.Blocks {
		if _, ok := t.Files[b.File]; !ok {
			continue // left out: generated or skipped
		}
		var segs []int
		on, places := t.segsOf(b.File), b.Cols
		if l := t.lines(b.File); len(places) == 0 && l.code[b.Line-1] {
			segs = slices.DeleteFunc(slices.Clone(l.asks[b.Line-1]), func(s int) bool { return s < 0 })
		} else if len(places) == 0 {
			places = []int{indent(l.raw[b.Line-1]) + 1}
		}
		for i, c := range places {
			if s := t.innermost(on, [2]int{b.Line, c}); s >= 0 {
				segs = append(segs, s)
			} else if i == 0 && b.Counts {
				break
			}
		}
		if len(b.Cols) == 0 { // the whole line: what starts later on it counts as well
			segs = append(segs, starts[fmt.Sprintf("%s:%d", b.File, b.Line)]...)
		}
		if len(segs) == 0 && b.Hits == 0 && !b.Counts {
			t.Check.Counts = false
			continue // code the adapter never saw, and it never ran
		}
		t.Check.Blocks++
		for _, s := range segs {
			seen[s] = true
		}
		where := fmt.Sprintf("%s:%d", b.File, b.Line)
		near, silent, ran, more := false, false, 0, 0
		diff, why := "", ""
		for _, s := range segs {
			silent, near = silent || t.quiet[s] < 0, near || inside[s]
		}
		switch {
		case len(segs) == 0:
			t.Check.Counts = t.Check.Counts && b.Counts
			causes[unseen] = append(causes[unseen], where+" not instrumented")
			continue
		case b.Counts:
			ran, more = reached(segs[0], b.Line, b.Cols[0])
			if t.quiet[segs[0]] < 0 { // it can only have been more often than that
				t.Check.Counts, more = false, max(more, b.Hits-ran)
			} else if t.Check.Counted++; ran+more != b.Hits && t.quiet[segs[0]] > 0 {
				t.Check.Counts = false
			}
			if ran > b.Hits || ran+more < b.Hits {
				diff = fmt.Sprintf("%s trace %d, coverage %d", where, ran, b.Hits)
			}
		default:
			t.Check.Counts = false
			for _, s := range segs {
				n, m := reached(s, b.Line, 0)
				ran, more = max(ran, n), max(more, m)
			}
			if ran > 0 && b.Hits == 0 {
				diff = where + " ran in the trace only"
			} else if ran+more == 0 && b.Hits > 0 && !silent {
				diff = where + " didn't run in the trace"
			}
		}
		if diff == "" {
			continue
		}
		tasks := slices.ContainsFunc(segs, func(s int) bool {
			return slices.ContainsFunc(by[s], func(i int) bool { return away[i] }) || by[s] == nil && only[t.Segs[s].Fn]
		})
		switch ran := slices.ContainsFunc(segs, func(s int) bool { return by[s] != nil || t.quiet[s] != 0 }); {
		case tasks:
			why = "in code that a separate " + t.Lang.Task + byTiming
		case !ran:
			why = onlyFirst
		case b.Hits == 0:
			why = "only in the second of the two runs"
		default:
			why = "more often in one of the two runs, for a reason that codetrace doesn't know"
		}
		if focused && !near {
			t.Check.Outside = append(t.Check.Outside, diff)
		} else {
			causes[why] = append(causes[why], diff)
		}
	}
	for _, why := range slices.SortedFunc(maps.Keys(causes), func(a, b string) int {
		return cmp.Or(len(causes[b])-len(causes[a]), strings.Compare(a, b))
	}) {
		t.Check.Mismatches = append(t.Check.Mismatches, causes[why]...)
		t.Check.Causes = append(t.Check.Causes, Cause{why, len(causes[why])})
	}
	if t.Check.Counts = t.Check.Counts && len(cov.Blocks) > 0; t.Check.Counts {
		t.Check.Counted = 0
	}
	t.unchecked(hits, seen)
}

func rests(ns []Node) (rs [][]Rest) {
	for _, n := range ns {
		rs = append(rs, n.Rest)
	}
	return
}

// unchecked counts the code that ran and that no block of the coverage is about.
func (t *Trace) unchecked(hits map[int]int, seen map[int]bool) {
	has := map[int]bool{}
	for file := range t.Files {
		for i, l := 0, t.lines(file); i < len(l.asks); i++ {
			for _, s := range l.asks[i] {
				has[s] = has[s] || l.code[i]
			}
		}
	}
	for i, s := range t.Segs {
		if f := t.Fns[s.Fn]; hits[i] > 0 && !seen[i] && has[i] {
			t.Check.Unchecked++
			if n := t.fname(f); !slices.Contains(t.Check.In, n) {
				t.Check.In = append(t.Check.In, n)
			}
		}
	}
}

func (c Check) checked() bool { return c.Tool != "" && c.Blocks > 0 }

// What two runs of a sound recording can differ by. Other causes say only how they differ, not why.
const (
	byTiming  = " ran too, whose timing can differ from run to run"
	onlyFirst = "only in the first of the two runs, as for setup that is done once"
)

// explained says whether all mismatches have a likely reason, which isn't a proven one.
func (c Check) explained() bool {
	n := 0
	for _, x := range c.Causes {
		if x.Why != onlyFirst && !strings.HasSuffix(x.Why, byTiming) {
			return false
		}
		n += x.N
	}
	return n == len(c.Mismatches)
}

// differ prints the mismatches by what they have in common: some of them, or all.
func (c Check) differ(path string, all bool) {
	if len(c.Mismatches) == 0 {
		return
	}
	causes, rest, cut := c.Causes, c.Mismatches, false
	if causes == nil {
		causes = []Cause{{"for a reason that this recording doesn't tell", len(rest)}}
	}
	for _, x := range causes {
		n := min(x.N, len(rest))
		ms := rest[:n]
		rest = rest[n:]
		if fmt.Printf("  %d %s:\n", n, x.Why); !all && n > 5 {
			ms, cut = append(ms[:4:4], fmt.Sprintf("… %d more", n-4)), true
		}
		for _, m := range ms {
			fmt.Println("    " + m)
		}
	}
	if all {
		return
	}
	fmt.Println("  Run it once more: what only a first run does is gone then. What stays, the recording can't vouch for.")
	if cut && path != "" {
		fmt.Printf("  All of them: codetrace outline -mismatches -t '%s'\n", path)
	}
}

// brief says in a few words what was checked.
func (c Check) brief() string {
	switch {
	case !c.checked():
		return "not checked against an independent tool"
	case c.Counts:
		return fmt.Sprintf("%d blocks checked against %s, %d mismatches", c.Blocks, c.Tool, len(c.Mismatches))
	}
	often := ""
	if c.Counted > 0 {
		often = fmt.Sprintf(", %d of them for how often", c.Counted)
	}
	return fmt.Sprintf("%d blocks checked against %s for whether they ran%s, %d mismatches", c.Blocks, c.Tool, often, len(c.Mismatches))
}

// often says what is known of how often code ran, for a tool that doesn't count everything.
func (c Check) often() string {
	if c.Counted > 0 {
		return fmt.Sprintf("How often was checked for %d of %d blocks", c.Counted, c.Blocks)
	}
	return "How often wasn't checked"
}

// gaps says what the check leaves open, in sentences. names puts functions together.
func (c Check) gaps(tool string, names func([]string) string) (s []string) {
	if c.checked() && c.Unchecked > 0 {
		s = append(s, fmt.Sprintf("%s says nothing about %s that ran, in %s.", tool, count(c.Unchecked, "piece of code", "pieces of code"), names(c.In)))
	}
	if c.Open > 0 {
		s = append(s, fmt.Sprintf("%s hadn't returned when the recording ended: %s.", count(c.Open, "call", "calls"), names(c.OpenIn)))
	}
	return append(s, c.Notes...)
}
func listed(s []string) string { return strings.Join(few(s), ", ") }

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// verdict is the same as sentences.
func (c Check) verdict() string {
	s := fmt.Sprintf("The recording agrees with %s on what ran. %s.", c.Tool, c.often())
	gaps := c.gaps(c.Tool, listed)
	switch n := len(c.Mismatches); {
	case !c.checked():
		s = "No independent tool checked the recording."
	case n > 0:
		s = fmt.Sprintf("WARNING, %d counts differ from %s", n, c.Tool)
		for i, x := range c.Causes {
			s += []string{": ", "; "}[min(i, 1)] + fmt.Sprintf("%d %s", x.N, x.Why)
		}
		s += ". List them with outline -mismatches"
		if gaps != nil {
			s += "."
		}
	case c.Counts && gaps == nil:
		s = "The recording is complete."
	case c.Counts:
		s = fmt.Sprintf("The recording agrees with %s.", c.Tool)
	}
	return strings.Join(append([]string{s}, gaps...), " ")
}

// indent is how many characters a line is indented by.
func indent(s string) int { return len(s) - len(strings.TrimLeft(s, "\t ")) }

// levels returns a function that gives a line's depth of indentation. Tabs count one each,
// spaces by the smallest indentation in the file.
func levels(lines []string) func(string) int {
	step := 0
	for _, s := range lines {
		x := strings.TrimLeft(s, " ")
		if n := len(s) - len(x); n > 1 && x != "" && x[0] != '*' && x[0] != '\t' && (step == 0 || n < step) {
			step = n
		}
	}
	return func(s string) int {
		if n := len(s) - len(strings.TrimLeft(s, "\t")); n > 0 || step == 0 {
			return n
		}
		return (len(s) - len(strings.TrimLeft(s, " "))) / step
	}
}
