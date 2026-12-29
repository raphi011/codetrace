package main

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const redacted = "‹redacted›"

func builtin() string {
	var a []string
	for _, x := range adapters {
		a = append(a, x.name())
	}
	return strings.Join(a, ", ")
}

// mark is something a call did, in the order it did it.
type mark struct {
	q    int
	k    string
	line int
}

// builder turns events into calls.
type builder struct {
	*Trace
	p      *Program
	hide   *regexp.Regexp
	open   map[int][]int   // open calls by thread
	starts map[int]spawn   // by tok
	parked map[int]int     // suspended calls by tok
	marks  map[int][]mark  // by call
	left   map[string]int  // s and g events still to come, by kind and tok
	held   map[int][]event // threads that are ahead of an s or g of another one
	wait   map[string][]int
	early  map[int]int  // when the call of a tok resumed, before its s
	rest   []event      // calls that were only counted
	flying map[int]bool // threads where what a function that is to be redacted threw goes from call to call
}
type spawn struct{ node, line, q int }

func build(p *Program, es []event, hide *regexp.Regexp) (*Trace, error) {
	b := &builder{&Trace{Module: p.Module, Command: p.Command, Lang: p.Lang, Files: p.Files, Refs: p.Refs, Defs: p.Defs, Fns: p.Fns, Segs: p.Segs, Loops: p.Loops, Nodes: []Node{}},
		p, hide, map[int][]int{}, map[int]spawn{}, map[int]int{}, map[int][]mark{}, map[string]int{}, map[int][]event{}, map[string][]int{}, map[int]int{}, nil, map[int]bool{}}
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
	b.Check.Notes, b.silent = p.Notes, p.Silent
	b.end(es[len(es)-1].Q + 1)
	return b.Trace, b.counted()
}

// feed takes an event, or holds it and all that follows on its thread. A thread can log that
// a call goes on before the one that suspended it is done leaving.
func (b *builder) feed(e event) error {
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
		if e.K == "r" {
			b.early[e.Tok] = e.Q
		}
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
	if v == nil {
		return []string{}
	}
	for i := range v {
		if i < len(names) && secret(b.hide, names[i]) {
			v[i] = redacted
		} else {
			v[i] = conceal(v[i], b.hide)
		}
	}
	return v
}

// hushed tells whether a function's results and what it throws are to be redacted.
func (b *builder) hushed(f Fn) bool { return secret(b.hide, f.Name) }

func (b *builder) take(e event) error {
	flying := b.flying[e.G]
	delete(b.flying, e.G)
	s := b.open[e.G]
	top := -1
	if len(s) > 0 {
		top = s[len(s)-1]
	}
	did := func(i int, k string, line int) {
		if i >= 0 {
			b.marks[i] = append(b.marks[i], mark{e.Q, k, line})
		}
	}
	switch e.K {
	case "v", "g", "c":
		if top < 0 {
			break
		}
		if f := b.Fns[b.Nodes[top].Fn].File; e.ID < 1 || e.ID > b.p.lines(f) {
			return fmt.Errorf("event %d (%s) in %s: %s has no line %d", e.Q, e.K, b.name(top), f, e.ID)
		}
		did(top, e.K, e.ID)
	case "x", "p", "s": // leaves its thread
		if top < 0 {
			return b.unbalanced(e, "%s ends, but no call is open", b.fname(b.Fns[e.ID]))
		}
		if b.Nodes[top].Fn != e.ID {
			return b.unbalanced(e, "%s ends, but %s is open", b.fname(b.Fns[e.ID]), b.name(top))
		}
		b.open[e.G] = s[:len(s)-1]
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
			if !fn.Defer {
				did(top, "e", n.Line)
			}
		}
		b.open[e.G] = append(s, len(b.Nodes))
		b.Nodes = append(b.Nodes, n)
	case "x", "p":
		b.Check.Exits++
		n := &b.Nodes[top]
		fn := b.Fns[n.Fn]
		n.To, n.Post = e.Q, b.mask(fn.Params, e.In)
		if e.K == "x" {
			n.Out = b.mask(fn.Results, e.Out)
			for i := range n.Out {
				if b.hushed(fn) {
					n.Out[i] = redacted
				}
			}
			if l := site(e.CS, fn); l > 0 {
				n.Stops = append(n.Stops, [3]int{e.Q, l})
			} else {
				did(top, "x", 0)
			}
			break
		}
		if n.Panic = site(e.CS, fn); n.Panic == 0 {
			n.Panic = fn.End
		}
		n.Stops = append(n.Stops, [3]int{e.Q, n.Panic})
		if len(e.Out) > 0 {
			n.Threw = conceal(e.Out[0], b.hide)
		}
		if flying = flying || b.hushed(fn); flying {
			b.flying[e.G] = true
			for i := top; i < len(b.Nodes); i++ { // it may come from a call that this one made
				if x := &b.Nodes[i]; i > top && n.Threw != "" && x.Threw == n.Threw && !strings.Contains(x.Threw, redacted) {
					x.Threw = redacted
				}
			}
			if n.Threw != "" && !strings.Contains(n.Threw, redacted) {
				n.Threw = redacted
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
		did(top, "s", l)
	case "r":
		b.open[e.G] = append(s, top)
	case "d":
		b.Check.Exits++
		n := &b.Nodes[top]
		n.To, n.Dropped = e.Q, true
	case "b":
		if top >= 0 {
			b.Nodes[top].Segs = append(b.Nodes[top].Segs, [2]int{e.ID, e.Q})
			did(top, "b", 0)
		}
	case "v":
		if top >= 0 {
			v, fn := b.mask(e.N, e.In), b.Fns[b.Nodes[top].Fn]
			for i := range v {
				if b.hushed(fn) && slices.Contains(fn.Results, e.N[i]) {
					v[i] = redacted
				}
			}
			b.Nodes[top].Vals = append(b.Nodes[top].Vals, Val{e.Q, e.ID, e.N, v})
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
	at, known := map[int]int{}, map[int]bool{}
	for i, n := range b.Nodes {
		at[n.From] = i
	}
	for _, e := range b.rest {
		known[e.ID] = true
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
		if n.Rest = append(n.Rest, r); e.Threw && r.Line > 0 {
			if s := b.goesOn(i, e.Q, r.Line, e.Via != ""); s[1] > 0 {
				n.Stops = append(n.Stops, s)
			}
		}
	}
	for i, f := range b.Fns {
		if n := b.fname(f); slices.Contains(b.silent, f.Seg) && !known[i] && !slices.Contains(b.Unknown, n) {
			b.Unknown = append(b.Unknown, n)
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

// end closes what never ended, and finds out where calls stopped short.
func (b *builder) end(q int) {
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
		if k >= 0 && (n.Open || n.Dropped) && n.Waits[k][1] == n.To && n.Waits[k][2] > 0 {
			n.Stops = append(n.Stops, [3]int{n.To, n.Waits[k][2]})
		}
	}
	for i, c := range b.Nodes {
		if c.Panic > 0 && c.Up >= 0 && !c.Go {
			if s := b.stop(i); s[1] > 0 {
				n := &b.Nodes[c.Up]
				n.Stops = append(n.Stops, s)
			}
		}
	}
}

// stop tells where the caller of a call that threw left its segment: when, after which
// line, and at which line it went on, if it did. The zero value: it wasn't stopped.
// Who caught the exception isn't always recorded, so what the caller did next decides.
func (b *builder) stop(i int) (none [3]int) {
	c := b.Nodes[i]
	marks, at, line := b.marks[c.Up], c.To, c.Line
	late := len(c.Waits) > 0
	if late { // then it is where the caller awaits it that throws, if it does
		from := c.Waits[0][0]
		var w [3]int
		for _, x := range b.Nodes[c.Up].Waits {
			if x[1] >= at && x[1] > from {
				w = x
				break
			}
		}
		if w[1] == 0 {
			return none
		}
		for _, m := range marks {
			if m.q > from && m.q < w[0] && m.k != "s" && w[2] == 0 {
				return none
			}
		}
		if w[2] > 0 {
			line = w[2]
		}
	}
	if line == 0 {
		return none
	}
	return b.goesOn(c.Up, at, line, late || c.Via != "")
}

// goesOn is stop for a call at a line that threw at an event. With lib a library may have caught it.
func (b *builder) goesOn(up, at, line int, lib bool) (none [3]int) {
	sorted := slices.Clone(b.marks[up])
	slices.SortStableFunc(sorted, func(x, y mark) int { return x.q - y.q })
	for _, m := range sorted {
		if m.q <= at {
			continue
		}
		switch {
		case m.k == "b":
			return [3]int{at, line}
		case m.k == "c":
			if m.line <= line+1 {
				return none
			}
			return [3]int{at, line, m.line}
		case m.k == "v" && m.line >= line, m.line > line:
			return none
		case m.k == "x" && lib: // no handler of its own ran, so it was a library's
			return none
		}
	}
	return [3]int{at, line}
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

// left has the times that call i started a segment and didn't get to its end: when it started, the
// line after which it left, and the one where it went on, or 0.
func (t *Trace) left(i int) (out [][3]int) {
	n := t.Nodes[i]
	for _, x := range n.Stops {
		last := map[int]int{} // when each segment started before
		for _, h := range n.Segs {
			if s := t.Segs[h[0]]; h[1] <= x[0] && x[1] >= s.A[0] && x[1] <= s.B[0] {
				last[h[0]] = h[1]
			}
		}
		for _, q := range last {
			out = append(out, [3]int{q, x[1], x[2]})
		}
	}
	slices.SortFunc(out, func(a, b [3]int) int { return slices.Compare(a[:], b[:]) })
	return
}

// ran tells whether call i got to a line of a segment between two events.
func (t *Trace) ran(i, seg, line, lo, hi int) bool {
	left := t.left(i)
	return slices.ContainsFunc(t.Nodes[i].Segs, func(h [2]int) bool {
		return h[0] == seg && h[1] >= lo && h[1] < hi && !slices.ContainsFunc(left, func(x [3]int) bool {
			return x[0] == h[1] && x[1] < line && (x[2] == 0 || line < x[2])
		})
	})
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
	t.Check.Tool, t.Check.Counts = cov.Tool, cov.Counts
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
		away[i] = n.Go || n.Bg || n.Up >= 0 && away[n.Up]
		was, ok := only[n.Fn]
		only[n.Fn] = away[i] && (was || !ok)
	}
	lines := map[string][]string{}
	for _, b := range cov.Blocks {
		src, ok := t.Files[b.File]
		if !ok {
			continue // left out: generated or skipped
		}
		if lines[b.File] == nil {
			lines[b.File] = strings.Split(src, "\n")
		}
		at := [2]int{b.Line, b.Col}
		if b.Col == 0 {
			at[1] = indent(lines[b.File][b.Line-1]) + 1
		}
		best := t.innermost(t.segsOf(b.File), at)
		segs := []int{best}
		if b.Col == 0 { // the whole line: what starts later on it counts as well
			segs = append(segs, starts[fmt.Sprintf("%s:%d", b.File, b.Line)]...)
		}
		if best < 0 {
			if segs = segs[1:]; len(segs) > 0 {
				best = segs[0]
			} else if b.Hits == 0 && !cov.Counts {
				continue // code the adapter never saw, and it never ran
			}
		}
		t.Check.Blocks++
		for _, s := range segs {
			seen[s] = true
		}
		where := fmt.Sprintf("%s:%d", b.File, b.Line)
		near := false
		diff, why := "", ""
		switch {
		case best < 0:
			causes[unseen] = append(causes[unseen], where+" not instrumented")
			continue
		case cov.Counts:
			near = inside[best]
			if hits[best] != b.Hits {
				diff = fmt.Sprintf("%s trace %d, coverage %d", where, hits[best], b.Hits)
			}
		default:
			ran, silent := false, false
			for _, s := range segs {
				silent = silent || slices.Contains(t.silent, s)
				near = near || inside[s]
				for _, i := range by[s] {
					if ran = ran || t.ran(i, s, b.Line, 0, t.Nodes[i].To+1); ran {
						break
					}
				}
			}
			if ran && b.Hits == 0 {
				diff = where + " ran in the trace only"
			} else if !ran && b.Hits > 0 && !silent {
				diff = where + " didn't run in the trace"
			}
		}
		if diff == "" {
			continue
		}
		tasks := slices.ContainsFunc(segs, func(s int) bool {
			return slices.ContainsFunc(by[s], func(i int) bool { return away[i] }) || by[s] == nil && s >= 0 && only[t.Segs[s].Fn]
		})
		switch ran := slices.ContainsFunc(segs, func(s int) bool { return by[s] != nil }); {
		case tasks:
			why = "in code that a separate " + t.Lang.Task + " ran too, whose timing can differ from run to run"
		case !ran:
			why = "only in the first of the two runs, as for setup that is done once"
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
	t.unchecked(hits, seen)
}

// unchecked counts the code that ran and that no block of the coverage is about.
func (t *Trace) unchecked(hits map[int]int, seen map[int]bool) {
	for i, s := range t.Segs {
		if f := t.Fns[s.Fn]; hits[i] > 0 && !seen[i] && t.hasCode(i) {
			t.Check.Unchecked++
			if n := t.fname(f); !slices.Contains(t.Check.In, n) {
				t.Check.In = append(t.Check.In, n)
			}
		}
	}
}

// hasCode tells whether a segment has more than braces and comments of its own.
func (t *Trace) hasCode(i int) bool {
	s := t.Segs[i]
	file := t.Fns[s.Fn].File
	lines := strings.Split(t.Files[file], "\n")
	syntax := t.Lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")]
	for l := s.A[0]; l <= min(s.B[0], len(lines)); l++ {
		x, from := lines[l-1], 0
		if l == s.B[0] {
			x = x[:min(s.B[1]-1, len(x))]
		}
		if l == s.A[0] {
			from = min(s.A[1]-1, len(x))
		} else if t.innermost(t.segsOf(file), [2]int{l, indent(x) + 1}) != i {
			continue
		}
		x = strings.Trim(x[from:], " \t\r{}();,")
		if x != "" && x != "end" && !slices.ContainsFunc(syntax.Line, func(c string) bool { return strings.HasPrefix(x, c) }) {
			return true
		}
	}
	return false
}

func (c Check) checked() bool { return c.Tool != "" && c.Blocks > 0 }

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
	return fmt.Sprintf("%d blocks checked against %s for whether they ran, %d mismatches", c.Blocks, c.Tool, len(c.Mismatches))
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
	s := fmt.Sprintf("The recording agrees with %s on what ran. How often wasn't checked.", c.Tool)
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
