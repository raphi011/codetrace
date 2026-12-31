package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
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
	State string   `json:"state"`          // differs or varies
	Kind  string   `json:"kind"`           // argument, result, error, type, after, path, rounds, calls or order
	What  string   `json:"what"`           // where, such as order.Total
	A     string   `json:"a,omitempty"`    // what it was
	B     string   `json:"b,omitempty"`    // what it is
	Line  int      `json:"line,omitempty"` // of kind path and rounds: in the file after
	Test  int      `json:"test"`           // in Tests
	Call  [2]int   `json:"call"`           // before and after, or -1
	More  int      `json:"more,omitempty"` // other calls with the same
	Too   []string `json:"too,omitempty"`  // where else in that call the same became the same
	So    []Diff   `json:"so,omitempty"`   // of kind path: what has to follow from it, such as that a call in these lines isn't made

	lines []int  // of kind path and rounds: all that it is about. Of kind calls: where the calls are, on the side that has them, or nil
	code  []bool // of the file after: which lines have code
	part  bool   // there are calls with only some of the lines
	last  [3]int // the last test and calls with it
}

// label says where a difference is.
func (d Diff) label() string {
	return map[string]string{"argument": "argument ", "after": "after the call, ", "error": "error, "}[d.Kind] + d.What
}

// linesSay names lines. Those between two of them without code of their own count as well.
func linesSay(l []int, code []bool) string {
	var parts []string
	for i := 0; i < len(l); {
		k := i
		for k+1 < len(l) && !slices.Contains(code[min(l[k], len(code)):min(l[k+1]-1, len(code))], true) {
			k++
		}
		if parts = append(parts, strconv.Itoa(l[i])); k > i {
			parts[len(parts)-1] += " to " + strconv.Itoa(l[k])
		}
		i = k + 1
	}
	if len(l) == 1 {
		return "line " + parts[0]
	}
	return "lines " + allListed(parts)
}

func allListed(l []string) string {
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

// follows puts what has to follow from another way through a call below that: a function was called only from lines that don't run any
// more, or a loop is in them. same has the lines of the side before that the one after has, too.
func follows(ds []Diff, same map[int]int) (out []Diff) {
	for _, d := range ds {
		if d.Kind != "path" || d.State != unlike {
			continue
		}
		in := func(line int) bool { return slices.Contains(d.lines, line) }
		for k := range ds {
			e := &ds[k]
			if e.State != unlike && e.State != parted || e.lines == nil {
				continue
			}
			var is bool
			switch e.Kind {
			case "rounds":
				is = in(e.lines[0])
			case "calls":
				before := e.B == notCalled
				is = before == (d.A == "ran") && !slices.ContainsFunc(e.lines, func(l int) bool {
					if before {
						l = same[l] // 0 if it is gone, which is no line
					}
					return !in(l)
				})
			}
			if is {
				d.So = append(d.So, *e)
				e.State = "" // it is told
			}
		}
		out = append(out, d)
	}
	for _, d := range ds {
		if d.State != "" && (d.Kind != "path" || d.State != unlike) {
			out = append(out, d)
		}
	}
	return
}

const notCalled = "not called"

// meeting matches the calls of two runs.
type meeting struct {
	a, b         *Trace
	keyA, keyB   func(*Trace, int) string // of a function, the same for what is the same one. "a…" is only in a, "b…" only in b
	kidsA, kidsB [][]int
	to, from     []int
	lost         map[string]*lostCalls // by function
	is           func(string) string   // gives a value of a the names that its types have in b
}

// lostCalls are those of a function that can't be matched one by one.
type lostCalls struct {
	why  string
	a, b int
}

func meet(a, b *Trace, keyA, keyB func(*Trace, int) string, is func(string) string) *meeting {
	m := &meeting{is: is, a: a, b: b, keyA: keyA, keyB: keyB, to: make([]int, len(a.Nodes)), from: make([]int, len(b.Nodes)), lost: map[string]*lostCalls{}}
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
				v := in[p[side]]
				if side == 0 {
					v = m.is(v)
				}
				l = append(l, strings.ReplaceAll(noOpaque(v), "&", ""))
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
	same := func(a, b string) bool {
		return a == b || a != gone && b != gone && differ(tidy(a), tidy(b), false, nil) == nil && slices.Equal(typesIn(a), typesIn(b)) && slices.Equal(numbersIn(a), numbersIn(b))
	}
	all := func(l []string) bool {
		return !slices.ContainsFunc(l, func(s string) bool { return !same(l[0], s) })
	}
	steadyA, steadyB := all(as), all(bs)
	if steadyA && steadyB && same(x, y) {
		return
	}
	// What it is and what is in it are two things.
	runs, types := slices.Concat(as, bs), []string{}
	for i, v := range runs {
		t := ""
		if v != gone {
			t, runs[i] = typeOf(v)
		}
		types = append(types, t)
	}
	if ta, tb := types[:len(as)], types[len(as):]; slices.ContainsFunc(types, func(t string) bool { return t != types[0] }) {
		a, okA := steady(ta)
		b, okB := steady(tb)
		alone := !slices.ContainsFunc(runs, func(v string) bool { return !same(v, runs[0]) }) // nothing else tells it
		if alone || !slices.Contains(types, "") {
			name := func(t string) string { return cmp.Or(t, "a plain value") }
			state := varies
			if okA && okB {
				state = unlike
			}
			if add(state, typeOfWhat+path, name(a), name(b)); alone {
				return
			}
		}
	}
	var ps [][]string
	for _, v := range runs {
		p := parts(v)
		if v == gone || p == nil || v[0] != runs[0][0] { // v is without its type
			ps = nil
			break
		}
		ps = append(ps, p)
	}
	kind := (runs[0] + " ")[0]
	if ps != nil && kind != '[' {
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
				if slices.Contains(vs, gone) && !slices.ContainsFunc(vs, func(v string) bool { return v != gone && !strings.HasSuffix(v, "{…}") }) {
					continue // a part that isn't looked into, such as a lock
				}
				a, b := vs[:len(as)], vs[len(as):]
				some := func(l []string) bool { return slices.Contains(l, gone) && !all(l) }
				if some(a) || some(b) { // a key such as a random ID
					odd = true
					continue
				}
				at := path + "." + k
				if kind == 'm' {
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
	if ps != nil && kind == '[' {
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
const typeOfWhat = "the type of "

// shownAs is a value for the reader, who only sees types where nothing else is different.
func shownAs(v, other string) string {
	if v == gone {
		return "not there"
	}
	if other != gone && tidy(v) == tidy(other) {
		return cut(v, 400)
	}
	return cut(tidy(v), 400)
}

var typed = regexp.MustCompile(`^(&*)(` + typeText + `)?`)
var unopened = regexp.MustCompile(`[\pL\pN_$]+: &*(?:` + typeText + `)?\{…\}(, )?`)

// typeOf splits a value into the name of its type and what is in it: &shop.Item{N: 1} is a &shop.Item with {N: 1}.
func typeOf(v string) (name, rest string) {
	m := typed.FindStringSubmatch(v)
	if after := v[len(m[0]):]; m[2] != "" && m[2] != "map" && strings.HasPrefix(after, "{") {
		return m[0], after
	}
	return m[1], v[len(m[1]):]
}

// unquoted runs a function on all of a value that isn't in quotes.
func unquoted(v string, f func(string) string) string {
	var b strings.Builder
	at := 0
	for _, m := range quoted.FindAllStringIndex(v, -1) {
		b.WriteString(f(v[at:m[0]]))
		b.WriteString(v[m[0]:m[1]])
		at = m[1]
	}
	b.WriteString(f(v[at:]))
	return b.String()
}

func noOpaque(v string) string {
	return unquoted(v, func(s string) string { return unopened.ReplaceAllString(s, "") })
}

// typesIn are the names of all types in a value.
// numbersIn gives the numbers of a value as they are written, in order: 1 and 1.0 are two things where a language writes them so.
func numbersIn(v string) (out []string) {
	unquoted(v, func(s string) string {
		out = append(out, written.FindAllString(s, -1)...)
		return s
	})
	slices.Sort(out)
	return
}

var written = regexp.MustCompile(`[\pL\pN_.+-]*\d[\pL\pN_.+-]*`)

func typesIn(v string) (out []string) {
	unquoted(v, func(s string) string {
		for _, t := range typeName.FindAllStringIndex(s, -1) {
			if name := s[t[0] : t[1]-1]; name != "map" {
				for t[0] > 0 && s[t[0]-1] == '&' {
					t[0]--
				}
				out = append(out, s[t[0]:t[1]-1])
			}
		}
		return s
	})
	return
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
	rest     [2]int          // calls that were counted and not recorded
	pathless int             // compared calls whose lines weren't
	in       map[int]bool    // tests in which calls were compared
	unlikeIn map[int]bool    // and those in which they differ
	types    []string        // that only have another name
	bare     []string        // values that stand where any type can, with nothing in the recording that tells which
	errs     bool            // there were errors, of which only the text is known
}

// comparison is what all tests show together.
type comparison struct {
	fns     map[string]*seenFn // by the key of the function
	roots   map[int][]Diff     // by test: what the test itself calls
	types   map[string]string  // that only have another name now
	generic map[string]bool    // types of which a value doesn't tell what they were made for
}

const diffsKept = 40
const pathsCompared = 200 // calls of a function in one test

func (c *comparison) of(key string) *seenFn {
	f := c.fns[key]
	if f == nil {
		f = &seenFn{ran: [2]map[int]bool{{}, {}}, maybe: [2]map[int]bool{{}, {}}, in: map[int]bool{}, unlikeIn: map[int]bool{}}
		c.fns[key] = f
	}
	return f
}

func (f *seenFn) lose(why string) {
	if !slices.Contains(f.lost, why) {
		f.lost = append(f.lost, why)
	}
}

func isValue(kind string) bool {
	return kind == "argument" || kind == "result" || kind == "after" || kind == "error"
}

func (f *seenFn) add(d Diff) {
	if d.State == unlike {
		f.unlikeIn[d.Test] = true
	}
	now := [3]int{d.Test, d.Call[0], d.Call[1]}
	d.last = now
	again := func(o *Diff) {
		if o.last != now {
			o.last = now
			o.More++
		}
	}
	for i := range f.diffs {
		o := &f.diffs[i]
		switch {
		case o.State != d.State:
		case d.Kind == "path" && o.Kind == "path" && d.lines != nil && (d.State == varies || o.A == d.A): // the same turn, of more or fewer lines
			again(o)
			if slices.Equal(o.lines, d.lines) {
				for _, x := range d.So {
					if !slices.ContainsFunc(o.So, func(y Diff) bool { return y.label() == x.label() && y.A == x.A && y.B == x.B }) {
						f.add(x)
					}
				}
				return
			}
			all := slices.Compact(slices.Sorted(slices.Values(slices.Concat(o.lines, d.lines))))
			lost := d.So
			if slices.Equal(all, d.lines) { // it shows all of it
				lost = o.So
				o.Test, o.Call, o.So = d.Test, d.Call, d.So
			}
			o.lines, o.part, o.Line = all, true, all[0]
			o.What = linesSay(all, o.code) + ", in some calls only a part of them"
			for _, x := range lost {
				if !slices.ContainsFunc(o.So, func(y Diff) bool { return y.label() == x.label() && y.A == x.A && y.B == x.B }) {
					f.add(x)
				}
			}
			return
		case d.State == unlike && o.A == d.A && o.B == d.B && isValue(d.Kind) && isValue(o.Kind) && slices.Contains(o.Too, d.label()):
			again(o)
			return
		case d.State == unlike && o.A == d.A && o.B == d.B && isValue(d.Kind) && isValue(o.Kind) && (o.Kind != d.Kind || o.What != d.What) && o.Test == d.Test && o.Call == d.Call:
			o.Too = append(o.Too, d.label())
			return
		}
		if o.State == d.State && o.Kind == d.Kind && o.What == d.What && (d.State == varies || o.A == d.A && o.B == d.B) {
			again(o)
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
	m := meet(a, b, keyA, keyB, func(v string) string { return c.renamed(v, nil) })
	again := func(t *Trace, more []*Trace) (l []*meeting) {
		for _, o := range more {
			l = append(l, meet(t, o, own, own, func(v string) string { return v }))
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
		c.of(k).lose(fmt.Sprintf("%s before and %s after can't be matched: %s", count(l.a, "call", "calls"), count(l.b, "call", "calls"), l.why))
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
		f.in[test] = true
		x := &inRuns{as, ia}
		y := &inRuns{bs, jb}
		var ds []Diff
		add := func(d Diff) {
			d.Test, d.Call = test, [2]int{i, j}
			ds = append(ds, d)
		}
		c.values(f, x, y, add)
		if compared[key]++; compared[key] <= pathsCompared {
			paths(x, y, sameLines(key), add)
		} else {
			f.pathless++
		}
		c.made(x, y, keyA, keyB, add, func(_, s string) { f.lose(s) })
		for _, d := range follows(ds, sameLines(key)) {
			f.add(d)
		}
	}
	// What the test itself calls.
	x, y := &inRuns{as, slices.Repeat([]int{-1}, len(as))}, &inRuns{bs, slices.Repeat([]int{-1}, len(bs))}
	c.made(x, y, keyA, keyB, func(d Diff) {
		d.Test, d.Call = test, [2]int{-1, -1}
		c.roots[test] = append(c.roots[test], d)
	}, func(key, s string) { c.of(key).lose(s) })
	return m.to
}

// renamed gives the types in a value from before the names that they have now. those gets what it found.
func (c *comparison) renamed(v string, those *[]string) string {
	if len(c.types) == 0 || v == gone {
		return v
	}
	return unquoted(v, func(s string) string {
		return typeName.ReplaceAllStringFunc(s, func(t string) string {
			old := t[:len(t)-1]
			is, ok := c.types[old]
			if !ok {
				return t
			}
			if says := fmt.Sprintf("the type %s is called %s now, and is the same otherwise", old, is); those != nil && !slices.Contains(*those, says) {
				*those = append(*those, says)
			}
			return is + "{"
		})
	})
}

// count notes what ran in the first run of a side.
func (c *comparison) count(test int, t *Trace, side int, key func(*Trace, int) string, to []int) {
	left := map[int][]int{} // by function: lines with code that no call ran so far
	rest := func(l []Rest) {
		for _, r := range l {
			f := c.of(key(t, r.Fn))
			if f.rest[side] += r.N; !slices.Contains(f.tests, test) {
				f.tests = append(f.tests, test)
			}
		}
	}
	rest(t.Rest)
	for i := range t.Nodes {
		rest(t.Nodes[i].Rest)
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
		g := t.Fns[t.Nodes[i].Fn]
		lines, ok := left[t.Nodes[i].Fn]
		if !ok {
			l := t.lines(g.File)
			for line := g.Line; line <= g.End && line <= len(l.code); line++ {
				if l.code[line-1] {
					lines = append(lines, line)
				}
			}
		}
		left[t.Nodes[i].Fn] = slices.DeleteFunc(lines, func(line int) bool {
			switch t.status(i, line, t.Nodes[i].From, t.Nodes[i].To+1) {
			case "yes":
				f.ran[side][line] = true
				return true
			case "unknown":
				f.maybe[side][line] = true
			}
			return false
		})
	}
}

// inRuns is one call in all runs of a side.
type inRuns struct {
	ts []*Trace
	at []int
}

// astray names what has calls of a function that nothing tells the start of, though this call can have, in any of the runs.
func (s *inRuns) astray(of string, key func(*Trace, int) string) string {
	for k, t := range s.ts {
		if c := t.tally(s.at[k], func(fn int) bool { return key(t, fn) == of }); c.in != nil {
			return t.refs(c.in)
		} else if s.at[k] >= 0 && c.outside > 0 {
			return "calls that were only counted"
		}
	}
	return ""
}

func (s *inRuns) fn() Fn { return s.ts[0].Fns[s.ts[0].Nodes[s.at[0]].Fn] }
func (s *inRuns) each(of func(t *Trace, i int) string) []string {
	out := make([]string, len(s.ts))
	for k, t := range s.ts {
		out[k] = of(t, s.at[k])
	}
	return out
}

// loose are the words in the head of a function that let a value be of any type, or of several, where nothing better tells it.
var loose = map[string]*regexp.Regexp{
	"go":     regexp.MustCompile(`\b(any|interface|error)\b`),
	"csharp": regexp.MustCompile(`\b(object|dynamic|I[A-Z]\w+|T[A-Z]\w*|[A-Z])\b`),
	"jvm":    regexp.MustCompile(`\b(Object|Any|Number|Comparable|Serializable|[A-Z])\b`),
}

// untyped notes what in a value can be of any type without a sign of it: a recording has the names of types with fields, but not those of
// numbers, texts, lists and maps, nor what a generic one was made for. Python's texts tell them.
func (c *comparison) untyped(f *seenFn, r *inRuns, arg bool, k int, name string) {
	t, n := r.ts[0], r.ts[0].Nodes[r.at[0]]
	l := n.Out
	if arg {
		l = n.In
	}
	if k >= len(l) || t.Lang.ID == "python" {
		return
	}
	found := func(path string) {
		if len(f.bare) < 20 && !slices.Contains(f.bare, path) {
			f.bare = append(f.bare, path)
		}
	}
	if fl := t.Flow; fl != nil && n.Fn < len(fl.Fns) {
		of := fl.Fns[n.Fn].Out
		if arg {
			of = fl.Fns[n.Fn].In
		}
		if k < len(of) {
			w := walker{fl, c.generic, found, &f.errs}
			w.at(of[k], l[k], name)
			return
		}
	}
	is, g := loose[t.Lang.ID], t.Fns[n.Fn]
	if is == nil {
		is = loose["jvm"]
	}
	if lines := strings.Split(t.Files[g.File], "\n"); g.Line > 0 && g.Line <= len(lines) && !is.MatchString(strings.Join(lines[g.Line-1:min(max(g.Body, g.Line), len(lines))], "\n")) {
		return
	}
	w := walker{&Flow{}, c.generic, found, &f.errs}
	w.any(l[k], name)
}

// walker goes through a value beside its type.
type walker struct {
	fl      *Flow
	generic map[string]bool
	found   func(path string)
	errs    *bool
}

func (w walker) at(typ int, v, path string) {
	if typ < 0 || typ >= len(w.fl.Types) {
		return
	}
	t := w.fl.Types[typ]
	switch {
	case t.Any:
		w.any(v, path)
	case t.K == "ptr":
		w.at(t.El, strings.TrimPrefix(strings.TrimSpace(v), "&"), path)
	case t.K == "list" || t.K == "" && t.El > 0: // or an array
		n := 0
		for _, p := range parts(strings.TrimSpace(v)) {
			x, k := run(p)
			w.at(t.El, x, fmt.Sprintf("%s[%d]", path, n))
			n += k
		}
	case t.K == "map":
		m := pairs(parts(strings.TrimSpace(v)))
		for _, k := range slices.Sorted(maps.Keys(m)) {
			w.at(t.El, m[k], path+"["+k+"]")
		}
	case t.K == "struct":
		_, rest := typeOf(strings.TrimSpace(v))
		m := pairs(parts(rest))
		for _, f := range t.F {
			if x, ok := m[f.N]; ok {
				w.at(f.T, x, path+"."+f.N)
			}
		}
	}
}

// any looks at a value that stands where one of any type can.
func (w walker) any(v, path string) {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == gone || v == "nil" || v == "null" || v == "func" || strings.HasPrefix(v, "…") || strings.HasPrefix(strings.TrimLeft(v, "&"), "struct {") || strings.Contains(v, redacted) && !strings.Contains(v, "{"):
		return // and a redacted or cut one is told as such
	case strings.HasPrefix(v, `error("`):
		*w.errs = true
		return
	}
	name, rest := typeOf(v)
	name = strings.TrimLeft(name, "&")
	if name == "" || w.generic[name[strings.LastIndex(name, ".")+1:]] {
		w.found(path)
		return
	}
	m := pairs(parts(rest))
	for i, t := range w.fl.Types { // the same fields: it is this one, or like it
		if t.K == "struct" && len(m) > 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(m)), func(k string) bool {
			return !strings.HasPrefix(k, "…") && !slices.ContainsFunc(t.F, func(f FlowField) bool { return f.N == k })
		}) {
			w.at(i, rest, path)
			return
		}
	}
}

func (c *comparison) values(f *seenFn, x, y *inRuns, add func(Diff)) {
	p, q := x.fn(), y.fn()
	one := func(kind, what string, va, vb []string) (found map[string]string) {
		found = map[string]string{}
		k := kind
		for side, l := range [][]string{va, vb} {
			for i, v := range l {
				f.hidden = f.hidden || strings.Contains(v, redacted)
				f.cut = f.cut || strings.Contains(v, "…")
				if kind == "result" && strings.HasPrefix(v, "error(") {
					k = "error"
				}
				if l[i] = strings.TrimSpace(v); side == 0 {
					l[i] = c.renamed(l[i], &f.types)
				}
			}
		}
		weigh(what, va, vb, func(state, path, a, b string) {
			found[path] = a + "\x00" + b
			d := Diff{State: state, Kind: k, What: path, A: shownAs(a, b), B: shownAs(b, a)}
			if strings.HasPrefix(path, typeOfWhat) {
				d.Kind = "type"
			}
			add(d)
		})
		return
	}
	open := func(s *inRuns) bool { // then nobody saw what it left behind
		for k, t := range s.ts {
			if n := t.Nodes[s.at[k]]; n.Open || n.Dropped {
				return true
			}
		}
		return false
	}
	never := open(x) || open(y)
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
		c.untyped(f, y, true, s[1], name)
		if never {
			continue
		}
		clean := func(l []string, is func(string) string) []string {
			for i, v := range l {
				l[i] = is(strings.TrimSpace(v))
			}
			return l
		}
		weigh(name, clean(x.each(nth(post, s[0])), func(v string) string { return c.renamed(v, nil) }), clean(y.each(nth(post, s[1])), func(v string) string { return v }), func(state, path, a, b string) {
			if had[path] != a+"\x00"+b { // else it came like that
				add(Diff{State: state, Kind: "after", What: path, A: shownAs(a, b), B: shownAs(b, a)})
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
			return cmp.Or(strings.TrimSpace(n.Threw), t.Lang.Panicked)
		} else if n.Dropped {
			return "it was dropped"
		} else if n.Open {
			return "it never ended"
		}
		return gone
	}; threw(x.ts[0], x.at[0]) != gone || threw(y.ts[0], y.at[0]) != gone {
		before := x.each(threw)
		for i, v := range before {
			before[i] = c.renamed(v, &f.types)
		}
		weigh("how it ended", before, y.each(threw), func(state, path, a, b string) {
			say := func(v, other string) string {
				if v == gone {
					return "it returned"
				}
				return shownAs(v, other)
			}
			add(Diff{State: state, Kind: "error", What: path, A: say(a, b), B: say(b, a)})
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
			c.untyped(f, y, false, k, name)
		}
		return
	}
	list := func(t *Trace, i int) string {
		l := []string{}
		for _, v := range t.Nodes[i].Out {
			l = append(l, v)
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
		a, state string
		lines    []int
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
		n := slices.IndexFunc(ps, func(p part) bool { return p.state == state && (state == varies || p.a == a) })
		if n < 0 {
			n, ps = len(ps), append(ps, part{a: a, state: state})
		}
		ps[n].lines = append(ps[n].lines, lb)
	}
	for _, p := range ps {
		slices.Sort(p.lines)
		d := Diff{State: p.state, Kind: "path", What: linesSay(p.lines, codeB.code), Line: p.lines[0], lines: p.lines, code: codeB.code}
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
		d := Diff{State: varies, Kind: "rounds", What: fmt.Sprintf("the loop at line %d", lb), Line: lb, A: a, B: b, lines: []int{lb}}
		if okA && okB {
			d.State = unlike
		}
		add(d)
	}
}

// made compares which functions a call called, how often, and in which order. lose gets the functions whose calls can't be compared, and why.
func (c *comparison) made(x, y *inRuns, keyA, keyB func(*Trace, int) string, add func(Diff), lose func(key, why string)) {
	names := map[string]string{}
	var from [2]map[string][]int // the lines with the calls. 0 is one that isn't known, or in another function
	of := func(side int, s *inRuns, k int, key func(*Trace, int) string) (n map[string]int, order []string) {
		if from[side] == nil {
			from[side] = map[string][]int{}
		}
		t, i := s.ts[k], s.at[k]
		n = map[string]int{}
		free := false
		var walk func(calls []int, own bool)
		kids := t.kidsOf()
		walk = func(calls []int, own bool) {
			for _, j := range calls {
				x := key(t, t.Nodes[j].Fn)
				n[x]++
				names[x] = t.name(j)
				line := 0
				if own && !t.Nodes[j].Past && t.Nodes[j].Via == "" {
					line = t.Nodes[j].Line
				}
				from[side][x] = append(from[side][x], line)
				free = free || t.Nodes[j].Go || t.Nodes[j].Bg
				if oneSided(x) {
					walk(kids[j+1], false)
				} else {
					order = append(order, x)
				}
			}
		}
		walk(kids[i+1], true)
		rest := t.Rest
		if i >= 0 {
			rest = t.Nodes[i].Rest
		}
		for _, r := range rest {
			if r.By < 0 {
				x := key(t, r.Fn)
				n[x] += r.N
				from[side][x] = append(from[side][x], 0)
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
		n, o := of(0, x, k, keyA)
		na, oa = append(na, n), append(oa, strings.Join(o, "\x00"))
	}
	for k := range y.ts {
		n, o := of(1, y, k, keyB)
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
				return notCalled
			}
			return "called " + calledTimes(n)
		}
		same = same && oneSided(k)
		// A call that nothing tells the start of can be one that seems to be missing, or not be the test's.
		side, r, key := 0, x, keyA
		if (b < a) != (x.at[0] < 0) {
			side, r, key = 1, y, keyB
		}
		if in := r.astray(k, key); in != "" && a != b {
			lose(k, fmt.Sprintf("in the %s, nothing tells what started %s, so how often %s was called from one place or another can't be compared", sideNames[side], in, names[k]))
			continue
		}
		d := Diff{State: varies, Kind: "calls", What: names[k], A: say(a), B: say(b)}
		if okA && okB {
			if d.State = unlike; oneSided(k) {
				d.State = parted
			}
			if a == 0 || b == 0 {
				d.lines = from[map[bool]int{true: 1}[a == 0]][k]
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
