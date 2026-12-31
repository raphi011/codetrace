package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// What one test did before and after. Each side ran several times: what isn't the same in all runs of a side comes from chance, so it is
// named as varying and never as a difference.

// The states of what was compared.
const (
	unlike = "differs" // the same in all runs of a side, and different between them
	parted = "inside"  // it calls a function that is new, or no longer one that is gone. That is how it is made, not what it does
	varies = "varies"  // not the same in the runs of one side
)

// Diff is one thing that isn't the same before and after, in one call.
type Diff struct {
	State string `json:"state"`          // differs or varies
	Kind  string `json:"kind"`           // argument, result, error, after, path, rounds, calls or order
	What  string `json:"what"`           // where, such as order.Total
	A     string `json:"a,omitempty"`    // what it was
	B     string `json:"b,omitempty"`    // what it is
	Line  int    `json:"line,omitempty"` // of kind path and rounds: in the file after
	Test  int    `json:"test"`           // in Tests
	Call  [2]int `json:"call"`           // before and after, or -1
	More  int    `json:"more,omitempty"` // other calls with the same
}

// meeting matches the calls of two runs.
type meeting struct {
	a, b         *Trace
	keyA, keyB   func(*Trace, int) string // of a function, the same for what is the same one. "a…" is only in a, "b…" only in b
	kidsA, kidsB [][]int
	to, from     []int
	lost         map[string]*lostCalls // by function
}

// lostCalls are those of a function that can't be matched one by one.
type lostCalls struct {
	why  string
	a, b int
}

func meet(a, b *Trace, keyA, keyB func(*Trace, int) string) *meeting {
	m := &meeting{a: a, b: b, keyA: keyA, keyB: keyB, to: make([]int, len(a.Nodes)), from: make([]int, len(b.Nodes)), lost: map[string]*lostCalls{}}
	for i := range m.to {
		m.to[i] = -1
	}
	for i := range m.from {
		m.from[i] = -1
	}
	var x, y []int
	m.kidsA, x = a.callTree()
	m.kidsB, y = b.callTree()
	for next := [][2][]int{{x, y}}; len(next) > 0; {
		p := next[len(next)-1]
		next = next[:len(next)-1]
		for _, q := range m.level(m.through(a, p[0]), m.through(b, p[1])) {
			next = append(next, [2][]int{m.kidsA[q[0]], m.kidsB[q[1]]})
		}
	}
	return m
}

func (m *meeting) key(t *Trace, i int) string {
	if t == m.a {
		return m.keyA(t, t.Nodes[i].Fn)
	}
	return m.keyB(t, t.Nodes[i].Fn)
}

func oneSided(key string) bool { return key[0] == 'a' || key[0] == 'b' }

// through gives calls with those of a function that only one side has replaced by what it called: a part that moved into a new function
// still calls the same.
func (m *meeting) through(t *Trace, calls []int) (out []int) {
	kids := m.kidsA
	if t == m.b {
		kids = m.kidsB
	}
	for _, i := range calls {
		if oneSided(m.key(t, i)) {
			out = append(out, m.through(t, kids[i])...)
		} else {
			out = append(out, i)
		}
	}
	return
}

// level pairs the calls that two matched calls made, function by function.
func (m *meeting) level(x, y []int) (pairs [][2]int) {
	as, bs := map[string][]int{}, map[string][]int{}
	for _, i := range x {
		k := m.key(m.a, i)
		as[k] = append(as[k], i)
	}
	for _, j := range y {
		k := m.key(m.b, j)
		bs[k] = append(bs[k], j)
	}
	for _, k := range slices.Sorted(maps.Keys(as)) {
		if bs[k] != nil {
			pairs = append(pairs, m.same(k, as[k], bs[k])...)
		}
	}
	for _, p := range pairs {
		m.to[p[0]], m.from[p[1]] = p[1], p[0]
	}
	return
}

// same pairs calls of one function by one caller. Those with the same arguments come first, the first with the first. The others are
// the same call with other arguments only if as many of them are between the same neighbours.
func (m *meeting) same(key string, as, bs []int) (pairs [][2]int) {
	if len(as) == 1 && len(bs) == 1 {
		return [][2]int{{as[0], bs[0]}}
	}
	lose := func(a, b int, why string) {
		if m.lost[key] == nil {
			m.lost[key] = &lostCalls{why: why}
		}
		m.lost[key].a += a
		m.lost[key].b += b
	}
	loose := func(t *Trace, i int) bool { return t.Nodes[i].Go || t.Nodes[i].Bg }
	free := slices.ContainsFunc(as, func(i int) bool { return loose(m.a, i) }) || slices.ContainsFunc(bs, func(j int) bool { return loose(m.b, j) })
	ps := sameParams(m.a.Fns[m.a.Nodes[as[0]].Fn], m.b.Fns[m.b.Nodes[bs[0]].Fn])
	args := func(t *Trace, i, side int) string {
		l := []string{}
		for _, p := range ps {
			if in := t.Nodes[i].In; p[side] < len(in) && !(p[side] == 0 && t.Fns[t.Nodes[i].Fn].Recv) {
				l = append(l, tidy(in[p[side]]))
			}
		}
		return strings.Join(l, "\x00")
	}
	ca, cb := map[string][]int{}, map[string][]int{}
	for _, i := range as {
		k := args(m.a, i, 0)
		ca[k] = append(ca[k], i)
	}
	for _, j := range bs {
		k := args(m.b, j, 1)
		cb[k] = append(cb[k], j)
	}
	to, dead := map[int]int{}, map[int]bool{} // dead: of a, and -1-j of b
	for k, x := range ca {
		y := cb[k]
		switch {
		case y == nil:
		case len(x) != len(y):
			lose(len(x), len(y), "it is called with the same arguments more or fewer times, so nothing tells which of those calls is which")
			for _, i := range x {
				dead[i] = true
			}
			for _, j := range y {
				dead[-1-j] = true
			}
		case free && len(x) > 1:
			lose(len(x), len(y), "it runs at the same time with the same arguments, so nothing tells which call is which")
			for n := range x {
				dead[x[n]], dead[-1-y[n]] = true, true
			}
		default:
			for n := range x {
				to[x[n]] = y[n]
			}
		}
	}
	at := map[int]int{} // the place of b's calls
	for n, j := range bs {
		at[j] = n
	}
	crossed, last := false, -1
	for _, i := range as {
		if j, ok := to[i]; ok {
			crossed = crossed || at[j] < last
			last = at[j]
			pairs = append(pairs, [2]int{i, j})
		}
	}
	gaps := func(all []int, done func(int) bool, gone func(int) bool) (out [][]int) {
		out = [][]int{nil}
		for _, i := range all {
			switch {
			case done(i):
				if !free && !crossed {
					out = append(out, nil)
				}
			case !gone(i):
				out[len(out)-1] = append(out[len(out)-1], i)
			}
		}
		return
	}
	back := map[int]bool{}
	for _, j := range to {
		back[j] = true
	}
	ga := gaps(as, func(i int) bool { _, ok := to[i]; return ok }, func(i int) bool { return dead[i] })
	gb := gaps(bs, func(j int) bool { return back[j] }, func(j int) bool { return dead[-1-j] })
	for n := range ga {
		x, y := ga[n], gb[n]
		switch {
		case len(x) == 0 || len(y) == 0: // they are gone, or new
		case len(x) == len(y) && (len(x) == 1 || !free && !crossed && len(dead) == 0):
			for k := range x {
				pairs = append(pairs, [2]int{x[k], y[k]})
			}
		default:
			lose(len(x), len(y), "it is called with other arguments and not as often, or in another order, so nothing tells which call is which")
		}
	}
	return
}

// sameParams pairs the parameters of a function before and after: by name, and the others by their place if as many are left.
func sameParams(x, y Fn) (out [][2]int) {
	usedX, usedY := map[int]bool{}, map[int]bool{}
	add := func(i, j int) { out, usedX[i], usedY[j] = append(out, [2]int{i, j}), true, true }
	if x.Recv && y.Recv {
		add(0, 0)
	}
	one := func(l []string, p string) int {
		i := slices.Index(l, p)
		if i >= 0 && slices.Index(l[i+1:], p) >= 0 {
			return -1
		}
		return i
	}
	for i, p := range x.Params {
		if usedX[i] || p == "" || p == "_" || one(x.Params, p) < 0 {
			continue
		}
		if j := one(y.Params, p); j >= 0 && !usedY[j] {
			add(i, j)
		}
	}
	var a, b []int
	for i := range x.Params {
		if !usedX[i] {
			a = append(a, i)
		}
	}
	for j := range y.Params {
		if !usedY[j] {
			b = append(b, j)
		}
	}
	if len(a) == len(b) {
		for n := range a {
			add(a[n], b[n])
		}
	}
	slices.SortFunc(out, func(p, q [2]int) int { return p[1] - q[1] })
	return
}

// ---- values

// weigh compares what a value was in all runs of one side with what it was in all of the other, down to the part that differs.
func weigh(path string, as, bs []string, add func(state, path, a, b string)) {
	x, y := as[0], bs[0]
	same := func(a, b string) bool { return a == b || a != gone && b != gone && differ(a, b, false, nil) == nil }
	all := func(l []string) bool {
		return !slices.ContainsFunc(l, func(s string) bool { return !same(l[0], s) })
	}
	steadyA, steadyB := all(as), all(bs)
	if steadyA && steadyB && same(x, y) {
		return
	}
	runs := slices.Concat(as, bs)
	var ps [][]string
	for _, v := range runs {
		p := parts(v)
		if v == gone || p == nil || v[0] != runs[0][0] {
			ps = nil
			break
		}
		ps = append(ps, p)
	}
	if ps != nil && x[0] != '[' {
		var ms []map[string]string
		for _, p := range ps {
			m := pairs(p)
			if m == nil {
				ms = nil
				break
			}
			ms = append(ms, m)
		}
		if ms != nil {
			keys := map[string]bool{}
			for _, m := range ms {
				for k := range m {
					keys[k] = true
				}
			}
			odd := false
			for _, k := range slices.Sorted(maps.Keys(keys)) {
				vs := make([]string, len(ms))
				for i, m := range ms {
					v, ok := m[k]
					if vs[i] = v; !ok {
						vs[i] = gone
					}
				}
				a, b := vs[:len(as)], vs[len(as):]
				some := func(l []string) bool { return slices.Contains(l, gone) && !all(l) }
				if some(a) || some(b) { // a key such as a random ID
					odd = true
					continue
				}
				at := path + "." + k
				if x[0] == 'm' {
					at = path + "[" + k + "]"
				}
				weigh(at, a, b, add)
			}
			if odd {
				add(varies, path, x, y)
			}
			return
		}
	}
	if ps != nil && x[0] == '[' {
		n := elements(ps[0])
		if n > 0 && n <= 200 && !slices.ContainsFunc(ps, func(p []string) bool { return elements(p) != n }) {
			var ls [][]string
			for _, p := range ps {
				l := []string{}
				for _, e := range p {
					v, k := run(e)
					l = append(l, slices.Repeat([]string{v}, k)...)
				}
				ls = append(ls, l)
			}
			for i := range n {
				vs := make([]string, len(ls))
				for k, l := range ls {
					vs[k] = l[i]
				}
				weigh(fmt.Sprintf("%s[%d]", path, i), vs[:len(as)], vs[len(as):], add)
			}
			return
		}
	}
	state := varies
	if steadyA && steadyB {
		state = unlike
	}
	add(state, path, x, y)
}

const gone = "\x00gone" // a field or a key that isn't there

func shownAs(v string) string {
	if v == gone {
		return "not there"
	}
	return cut(v, 400)
}

// ---- calls

// seenFn is what the runs show of a function.
type seenFn struct {
	calls    [2]int // recorded, in the first run of each test
	compared int
	diffs    []Diff
	others   int // more diffs than are kept
	lost     []string
	alone    [2]int   // calls that only one side has
	cut      bool     // some values were the same as far as they were recorded
	hidden   bool     // some were redacted
	odd      []string // parameters that only one side has
	first    [2]Diff
	some     [2]bool
	tests    []int
	ran      [2]map[int]bool // lines that ran in a call of it
	maybe    [2]map[int]bool // and those of which nobody can say it
	unsure   int             // calls that aren't there in every run of their side
}

// comparison is what all tests show together.
type comparison struct {
	fns   map[string]*seenFn // by the key of the function
	roots map[int][]Diff     // by test: what the test itself calls
	lines map[string]map[int]int
	paths int // calls whose path wasn't compared, as there were too many
}

const diffsKept = 40
const pathsCompared = 200 // calls of a function in one test

func (c *comparison) of(key string) *seenFn {
	f := c.fns[key]
	if f == nil {
		f = &seenFn{ran: [2]map[int]bool{{}, {}}, maybe: [2]map[int]bool{{}, {}}}
		c.fns[key] = f
	}
	return f
}

func (f *seenFn) add(d Diff) {
	for i, o := range f.diffs {
		if o.State == d.State && o.Kind == d.Kind && o.What == d.What && (d.State == varies || o.A == d.A && o.B == d.B) {
			f.diffs[i].More++
			return
		}
	}
	if len(f.diffs) == diffsKept {
		f.others++
		return
	}
	f.diffs = append(f.diffs, d)
}

// add compares one test. Both sides have the same number of runs. sameLines gives the lines of a function that both sides have, from before to after.
func (c *comparison) add(test int, as, bs []*Trace, keyA, keyB func(*Trace, int) string, sameLines func(key string) map[int]int) []int {
	a, b := as[0], bs[0]
	own := func(t *Trace, fn int) string { f := t.Fns[fn]; return fmt.Sprintf("=%s|%d|%s", f.File, f.Line, f.Name) }
	m := meet(a, b, keyA, keyB)
	again := func(t *Trace, more []*Trace) (l []*meeting) {
		for _, o := range more {
			l = append(l, meet(t, o, own, own))
		}
		return
	}
	againA, againB := again(a, as[1:]), again(b, bs[1:])
	// The same call in all runs of its side, or nothing if one hasn't got it.
	all := func(i int, l []*meeting) []int {
		out := []int{i}
		for _, x := range l {
			if x.to[i] < 0 {
				return nil
			}
			out = append(out, x.to[i])
		}
		return out
	}
	c.count(test, a, 0, keyA, m.to)
	c.count(test, b, 1, keyB, m.from)
	for k, l := range m.lost {
		f := c.of(k)
		if s := fmt.Sprintf("%s before and %s after can't be matched: %s", count(l.a, "call", "calls"), count(l.b, "call", "calls"), l.why); !slices.Contains(f.lost, s) {
			f.lost = append(f.lost, s)
		}
	}
	compared := map[string]int{}
	for i, j := range m.to {
		if j < 0 {
			continue
		}
		key := keyA(a, a.Nodes[i].Fn)
		f := c.of(key)
		ia, jb := all(i, againA), all(j, againB)
		if ia == nil || jb == nil {
			f.unsure++
			continue
		}
		f.compared++
		x := &inRuns{as, ia}
		y := &inRuns{bs, jb}
		add := func(d Diff) {
			d.Test, d.Call = test, [2]int{i, j}
			f.add(d)
		}
		c.values(f, x, y, add)
		if compared[key]++; compared[key] <= pathsCompared {
			paths(x, y, sameLines(key), add)
		} else {
			c.paths++
		}
		c.made(m, x, y, keyA, keyB, add)
	}
	// What the test itself calls.
	x, y := &inRuns{as, slices.Repeat([]int{-1}, len(as))}, &inRuns{bs, slices.Repeat([]int{-1}, len(bs))}
	c.made(m, x, y, keyA, keyB, func(d Diff) {
		d.Test, d.Call = test, [2]int{-1, -1}
		c.roots[test] = append(c.roots[test], d)
	})
	return m.to
}

// count notes what ran in the first run of a side.
func (c *comparison) count(test int, t *Trace, side int, key func(*Trace, int) string, to []int) {
	n := map[string]int{}
	for i := range t.Nodes {
		k := key(t, t.Nodes[i].Fn)
		f := c.of(k)
		f.calls[side]++
		if !slices.Contains(f.tests, test) {
			f.tests = append(f.tests, test)
		}
		if !f.some[side] {
			f.some[side] = true
			f.first[side] = Diff{Test: test, Call: [2]int{-1, -1}}
			f.first[side].Call[side] = i
		}
		if to == nil || to[i] < 0 {
			f.alone[side]++
		}
		if n[k]++; n[k] > pathsCompared {
			continue
		}
		g := t.Fns[t.Nodes[i].Fn]
		l := t.lines(g.File)
		for line := g.Line; line <= g.End && line <= len(l.code); line++ {
			if !l.code[line-1] || f.ran[side][line] {
				continue
			}
			switch t.status(i, line, t.Nodes[i].From, t.Nodes[i].To+1) {
			case "yes":
				f.ran[side][line] = true
			case "unknown":
				f.maybe[side][line] = true
			}
		}
	}
}

// inRuns is one call in all runs of a side.
type inRuns struct {
	ts []*Trace
	at []int
}

func (s *inRuns) fn() Fn { return s.ts[0].Fns[s.ts[0].Nodes[s.at[0]].Fn] }
func (s *inRuns) each(of func(t *Trace, i int) string) []string {
	out := make([]string, len(s.ts))
	for k, t := range s.ts {
		out[k] = of(t, s.at[k])
	}
	return out
}

func (c *comparison) values(f *seenFn, x, y *inRuns, add func(Diff)) {
	p, q := x.fn(), y.fn()
	one := func(kind, what string, va, vb []string) (found map[string]string) {
		found = map[string]string{}
		k := kind
		for _, l := range [][]string{va, vb} {
			for i, v := range l {
				f.hidden = f.hidden || strings.Contains(v, redacted)
				f.cut = f.cut || strings.Contains(v, "…")
				if kind == "result" && strings.HasPrefix(v, "error(") {
					k = "error"
				}
				if v != gone {
					l[i] = tidy(strings.TrimSpace(v))
				}
			}
		}
		weigh(what, va, vb, func(state, path, a, b string) {
			found[path] = a + "\x00" + b
			add(Diff{State: state, Kind: k, What: path, A: shownAs(a), B: shownAs(b)})
		})
		return
	}
	nth := func(l func(Node) []string, k int) func(t *Trace, i int) string {
		return func(t *Trace, i int) string {
			if v := l(t.Nodes[i]); k < len(v) {
				return v[k]
			}
			return gone
		}
	}
	in, out, post := func(n Node) []string { return n.In }, func(n Node) []string { return n.Out }, func(n Node) []string { return n.Post }
	for _, s := range sameParams(p, q) {
		name := cmp.Or(strings.Trim(q.Params[s[1]], "_"), fmt.Sprintf("argument %d", s[1]+1))
		had := one("argument", name, x.each(nth(in, s[0])), y.each(nth(in, s[1])))
		clean := func(l []string) []string {
			for i, v := range l {
				if v != gone {
					l[i] = tidy(strings.TrimSpace(v))
				}
			}
			return l
		}
		weigh(name, clean(x.each(nth(post, s[0]))), clean(y.each(nth(post, s[1]))), func(state, path, a, b string) {
			if had[path] != a+"\x00"+b { // else it came like that
				add(Diff{State: state, Kind: "after", What: path, A: shownAs(a), B: shownAs(b)})
			}
		})
	}
	for side, l := range [][]string{p.Params, q.Params} {
		for i, n := range l {
			if !slices.ContainsFunc(sameParams(p, q), func(s [2]int) bool { return s[side] == i }) {
				if s := fmt.Sprintf("the parameter %s is %s, so nothing compares it", n, []string{isGone, isNew}[side]); !slices.Contains(f.odd, s) {
					f.odd = append(f.odd, s)
				}
			}
		}
	}
	na, nb := x.ts[0].Nodes[x.at[0]], y.ts[0].Nodes[y.at[0]]
	if threw := func(t *Trace, i int) string {
		if n := t.Nodes[i]; n.Panic > 0 || n.Threw != "" {
			return cmp.Or(tidy(n.Threw), t.Lang.Panicked)
		} else if n.Dropped {
			return "it was dropped"
		} else if n.Open {
			return "it never ended"
		}
		return gone
	}; threw(x.ts[0], x.at[0]) != gone || threw(y.ts[0], y.at[0]) != gone {
		weigh("how it ended", x.each(threw), y.each(threw), func(state, path, a, b string) {
			say := func(v string) string {
				if v == gone {
					return "it returned"
				}
				return shownAs(v)
			}
			add(Diff{State: state, Kind: "error", What: path, A: say(a), B: say(b)})
		})
		return
	}
	if len(na.Out) == len(nb.Out) {
		for k := range na.Out {
			name := "result"
			if len(na.Out) > 1 {
				name = fmt.Sprintf("result %d", k+1)
			}
			one("result", name, x.each(nth(out, k)), y.each(nth(out, k)))
		}
		return
	}
	list := func(t *Trace, i int) string {
		l := []string{}
		for _, v := range t.Nodes[i].Out {
			l = append(l, tidy(v))
		}
		return cmp.Or(strings.Join(l, ", "), "nothing")
	}
	one("result", "results", x.each(list), y.each(list)) // another number of them
}

// steady gives the one value that all runs of a side have.
func steady(l []string) (string, bool) {
	return l[0], !slices.ContainsFunc(l, func(s string) bool { return s != l[0] })
}

// paths compares which of the lines that both sides have ran, and how many rounds loops took.
func paths(x, y *inRuns, lines map[int]int, add func(Diff)) {
	f, g := x.fn(), y.fn()
	if f.File == g.File && f.Line == g.Line && f.End == g.End && f.Seg == g.Seg && !slices.ContainsFunc(slices.Concat(x.ts[1:], y.ts), func(t *Trace) bool { return t.Files[f.File] != x.ts[0].Files[f.File] }) {
		segs := func(t *Trace, i int) string {
			b := strings.Builder{}
			for _, s := range t.Nodes[i].Segs {
				fmt.Fprint(&b, s[0], " ")
			}
			return b.String()
		}
		if s, ok := steady(slices.Concat(x.each(segs), y.each(segs))); ok && s != "" { // the same code, step by step
			return
		}
	}
	ran := func(line int) func(*Trace, int) string {
		return func(t *Trace, i int) string { return t.status(i, line, t.Nodes[i].From, t.Nodes[i].To+1) }
	}
	codeA, codeB := x.ts[0].lines(f.File), y.ts[0].lines(g.File)
	type part struct {
		from, to int
		a, state string
	}
	var ps []part
	for _, la := range slices.Sorted(maps.Keys(lines)) {
		lb := lines[la]
		if la > len(codeA.code) || lb > len(codeB.code) || !codeA.code[la-1] || !codeB.code[lb-1] {
			continue
		}
		a, okA := steady(x.each(ran(la)))
		b, okB := steady(y.each(ran(lb)))
		if a == b && okA && okB || a == "lit" || b == "lit" || okA && okB && (a == "unknown" || b == "unknown") {
			continue
		}
		state := unlike
		if !okA || !okB {
			state = varies
		}
		if n := len(ps); n > 0 && ps[n-1].a == a && ps[n-1].state == state && lb-ps[n-1].to <= 2 {
			ps[n-1].to = lb
		} else {
			ps = append(ps, part{lb, lb, a, state})
		}
	}
	for _, p := range ps {
		what := fmt.Sprintf("line %d", p.from)
		if p.to > p.from {
			what = fmt.Sprintf("lines %d to %d", p.from, p.to)
		}
		d := Diff{State: p.state, Kind: "path", What: what, Line: p.from}
		if p.state == unlike {
			if d.A, d.B = "ran", "didn't run"; p.a == "no" {
				d.A, d.B = d.B, d.A
			}
		}
		add(d)
	}
	for _, la := range slices.Sorted(maps.Keys(lines)) {
		lb := lines[la]
		k, l := x.ts[0].loopAt(x.ts[0].Nodes[x.at[0]].Fn, la), y.ts[0].loopAt(y.ts[0].Nodes[y.at[0]].Fn, lb)
		if k < 0 || l < 0 {
			continue
		}
		rounds := func(line int) func(*Trace, int) string {
			return func(t *Trace, i int) string {
				k := t.loopAt(t.Nodes[i].Fn, line)
				if k < 0 {
					return "?"
				}
				return count(len(t.rounds(i, t.Loops[k], t.Nodes[i].From, t.Nodes[i].To+1)), "round", "rounds")
			}
		}
		a, okA := steady(x.each(rounds(la)))
		b, okB := steady(y.each(rounds(lb)))
		if a == b && okA && okB {
			continue
		}
		d := Diff{State: varies, Kind: "rounds", What: fmt.Sprintf("the loop at line %d", lb), Line: lb, A: a, B: b}
		if okA && okB {
			d.State = unlike
		}
		add(d)
	}
}

// made compares which functions a call called, how often, and in which order.
func (c *comparison) made(m *meeting, x, y *inRuns, keyA, keyB func(*Trace, int) string, add func(Diff)) {
	names := map[string]string{}
	of := func(s *inRuns, k int, key func(*Trace, int) string) (n map[string]int, order []string) {
		t, i := s.ts[k], s.at[k]
		n = map[string]int{}
		free := false
		var walk func(calls []int)
		kids := t.kidsOf()
		walk = func(calls []int) {
			for _, j := range calls {
				x := key(t, t.Nodes[j].Fn)
				n[x]++
				names[x] = t.name(j)
				free = free || t.Nodes[j].Go || t.Nodes[j].Bg
				if oneSided(x) {
					walk(kids[j+1])
				} else {
					order = append(order, x)
				}
			}
		}
		walk(kids[i+1])
		rest := t.Rest
		if i >= 0 {
			rest = t.Nodes[i].Rest
		}
		for _, r := range rest {
			if r.By < 0 {
				x := key(t, r.Fn)
				n[x] += r.N
				names[x], free = t.fname(t.Fns[r.Fn]), true
			}
		}
		if free { // goroutines have no order, and nor does what was only counted
			order = nil
		}
		return
	}
	var na, nb []map[string]int
	var oa, ob []string
	for k := range x.ts {
		n, o := of(x, k, keyA)
		na, oa = append(na, n), append(oa, strings.Join(o, "\x00"))
	}
	for k := range y.ts {
		n, o := of(y, k, keyB)
		nb, ob = append(nb, n), append(ob, strings.Join(o, "\x00"))
	}
	same := true
	for _, k := range slices.Sorted(maps.Keys(names)) {
		num := func(l []map[string]int) (int, bool) {
			return l[0][k], !slices.ContainsFunc(l, func(n map[string]int) bool { return n[k] != l[0][k] })
		}
		a, okA := num(na)
		b, okB := num(nb)
		if a == b && okA && okB {
			continue
		}
		say := func(n int) string {
			if n == 0 {
				return "not called"
			}
			return "called " + calledTimes(n)
		}
		same = same && oneSided(k)
		d := Diff{State: varies, Kind: "calls", What: names[k], A: say(a), B: say(b)}
		if okA && okB {
			if d.State = unlike; oneSided(k) {
				d.State = parted
			}
		}
		add(d)
	}
	if !same {
		return
	}
	a, okA := steady(oa)
	b, okB := steady(ob)
	if a == b || a == "" || b == "" {
		return
	}
	say := func(s string) string {
		l := []string{}
		for _, k := range strings.Split(s, "\x00") {
			l = append(l, names[k])
		}
		return cut(strings.Join(l, ", "), 200)
	}
	d := Diff{State: varies, Kind: "order", What: "the order of its calls", A: say(a), B: say(b)}
	if okA && okB {
		d.State = unlike
	}
	add(d)
}

// kidsOf has the calls that each call made, one place on: the first are those that nothing here made.
func (t *Trace) kidsOf() [][]int {
	if t.family == nil {
		kids, roots := t.callTree()
		t.family = append([][]int{roots}, kids...)
	}
	return t.family
}
