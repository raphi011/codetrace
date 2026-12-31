package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Where a value came from: the source says what an expression reads (flow.go), and the recording which assignment, which
// call and which round it was. Only both together prove a step. That two values are equal proves nothing, so that is
// never a reason for one, and where something could have come in between, the answer is that nobody knows, and why.

// Origin is one step of the way back.
type Origin struct {
	Kind  string `json:"kind"` // in, out or var for a recorded value. source, zero, made, outside and unknown are where the way ends
	Call  int    `json:"call"` // -1 for what is outside of functions
	File  string `json:"file,omitempty"`
	Line  int    `json:"line,omitempty"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
	Round int    `json:"round,omitempty"` // of the loop around the line
	How   string `json:"how,omitempty"`   // the expression that gave it
	Why   string `json:"why,omitempty"`   // what a reader has to know: why nothing is known, or what it may lack
	From  []int  `json:"from,omitempty"`  // the steps that it comes from, all of them
	Whole bool   `json:"whole,omitempty"` // it leads to more, which can have been changed since: only the whole was followed
	Maybe []int  `json:"maybe,omitempty"` // steps with the same value, which proves nothing
}

// valueSpot is a recorded value, or a part of one. For what no event tells, it is the assignment.
type valueSpot struct {
	kind byte // i: a parameter, o: a result, v: an assignment, u: one that no event tells
	node int
	a, b int // the parameter or result, or the index in Vals and in its names, or the site and when its segment started
	path string
}

// moment is when a call evaluated something: in the segment that started at run, in the statement from a line and column
// to the line last. The call's own event before that was own, the one after it q. What was logged on the same thread up
// to lo was before it, too. In between are the calls of the same statement.
type moment struct {
	run, line, col, last int
	own, lo, q           int
	round, now           int // of the head of a loop over a list: which round, from 1, and when that started
}

// from is an expression that a call evaluated at some time, or a part of what it gave.
type from struct {
	node int // -1 for what is outside of functions, in file
	file string
	ex   *Ex
	at   moment
	path []string // of the value itself, not through pointers
}

// thing is a place in memory: what an expression made, a variable that others know, or what came from outside.
type thing struct {
	kind string // made, box, given, lib or none
	sub  string // which part of what came from outside
	node int
	ex   [4]int
	v    int
	run  int
	line int
	col  int
}

// home is where a pointer leads to.
type home struct {
	thing
	path []string // within the thing
	by   from     // what made it
	typ  int      // of the thing, 0 if unknown
	born int
	last chain // for lists: the last append,
	app  from  // which is this expression
	why  string
}

// chain is the append that made a list, or nothing if it is as it was made.
type chain struct {
	node, run, line, col int
}

type def struct {
	site      int
	run       int // when its segment started, or the round
	line, col int // where the statement ends: what it reads itself was before
	q         int // of its event, or 0
	val, name int // its event in Vals, and there the name
}

// write is one time that a site ran.
type write struct {
	site   int
	def    def
	node   int
	lo, hi int
	top    int // the highest hi so far
}

type origins struct {
	*Trace
	f       *Flow
	kids    [][]int
	named   map[string][]int // sites by function, line and name
	ofVar   map[int][]int
	ofClass map[int][]int
	runs    []int // sites that may run unseen code
	calls   map[int][]int
	rets    map[int][]int
	nodes   map[int][]int
	missing map[int][][2]int // of functions with calls that aren't recorded: between which events those were
	tops    []int
	defs    map[[2]int][]def
	writes  map[int][]write
	args    map[[2]int]from
	argWhy  map[[2]int]*ending
	roots   map[rootKey]home
	appends map[[3]int]grown // by function, line and column
	params  map[[2]int]int   // variables by function and parameter
	tidied  map[string]string
	counts  map[string]int // of the elements of a list, -1 if the value doesn't tell
	cast    bool           // the last expression that was expanded gives its value only if that has the right type
	started []map[int][]int
	equals  map[string][]valueSpot
	steps   []Origin
	at      map[valueSpot]int
	of      map[int]valueSpot // and back
	todo    []valueSpot
	work    int
	most    int // of that, before it gives up
	deep    int
}

type rootKey struct {
	node int
	ex   *Ex
	at   moment
	path string
}

// grown is an append in the source, with its statement.
type grown struct {
	ex *Ex
	at [4]int
}

const originWork = 50_000_000 // steps of looking around for one recording
const originDeep = 400

// ending is where nothing leads on.
type ending struct {
	kind, why, name, value string
	call                   int
	file                   string
	line                   int
	what                   *thing // that came from outside
}

func noOrigin(f string, a ...any) *ending {
	return &ending{kind: "unknown", call: -1, why: fmt.Sprintf(f, a...)}
}

func (t *Trace) origins() *origins {
	if t.Flow == nil {
		return nil
	}
	o := &origins{Trace: t, f: t.Flow, most: originWork, named: map[string][]int{}, ofVar: map[int][]int{}, ofClass: map[int][]int{}, calls: map[int][]int{}, rets: map[int][]int{}, nodes: map[int][]int{}, missing: map[int][][2]int{},
		defs: map[[2]int][]def{}, writes: map[int][]write{}, args: map[[2]int]from{}, argWhy: map[[2]int]*ending{}, roots: map[rootKey]home{}, appends: map[[3]int]grown{}, params: map[[2]int]int{}, at: map[valueSpot]int{}, of: map[int]valueSpot{}, tidied: map[string]string{}, counts: map[string]int{}, started: make([]map[int][]int, len(t.Nodes)), tops: make([]int, len(t.Nodes))}
	o.kids, _ = t.callTree()
	for i, s := range o.f.Sites {
		if s.Name != "" {
			k := siteKey(s.Fn, s.Line, s.Name)
			o.named[k] = append(o.named[k], i)
		}
		if s.V >= 0 {
			o.ofVar[s.V] = append(o.ofVar[s.V], i)
		}
		cs := s.C
		if s.All {
			cs = []int{0}
		}
		for _, c := range cs {
			o.ofClass[c] = append(o.ofClass[c], i)
		}
		if s.Runs {
			o.runs = append(o.runs, i)
		}
	}
	for i, c := range o.f.Calls {
		o.calls[c.Fn] = append(o.calls[c.Fn], i)
	}
	for i, r := range o.f.Rets {
		o.rets[r.Seg] = append(o.rets[r.Seg], i)
	}
	for i, v := range o.f.Vars {
		if v.P > 0 {
			o.params[[2]int{v.Fn, v.P - 1}] = i
		}
	}
	var look func(fn int, at [4]int, x *Ex)
	look = func(fn int, at [4]int, x *Ex) {
		if x == nil {
			return
		}
		if x.K == exAppend {
			o.appends[[3]int{fn, x.At[0], x.At[1]}] = grown{x, at}
		}
		for _, y := range x.X {
			look(fn, at, y)
		}
	}
	for _, c := range o.f.Calls {
		for _, x := range c.X {
			look(c.Fn, c.At, x)
		}
	}
	for _, r := range o.f.Rets {
		for _, x := range r.X {
			look(r.Fn, r.At, x)
		}
	}
	for _, s := range o.f.Sites {
		look(s.Fn, s.At, s.From)
		look(s.Fn, s.At, s.Next)
	}
	miss := func(rs []Rest, from, to int) {
		for _, r := range rs {
			o.missing[r.Fn] = append(o.missing[r.Fn], [2]int{from, min(r.Q, to)})
		}
	}
	miss(t.Rest, 0, 1<<60)
	for i, n := range t.Nodes {
		o.nodes[n.Fn] = append(o.nodes[n.Fn], i)
		miss(n.Rest, n.From, 1<<60)
		for o.tops[i] = i; t.Nodes[o.tops[i]].Up >= 0; {
			o.tops[i] = t.Nodes[o.tops[i]].Up
		}
	}
	for i, f := range t.Fns {
		if slices.Contains(t.Unknown, t.fname(f)) {
			o.missing[i] = append(o.missing[i], [2]int{0, 1 << 60})
		}
	}
	return o
}

// misses tells whether a function ran between two events without being recorded.
func (o *origins) misses(fn, a, b int) bool {
	return slices.ContainsFunc(o.missing[fn], func(w [2]int) bool { return w[0] < b && w[1] >= a })
}

func siteKey(fn, line int, name string) string { return fmt.Sprint(fn, " ", line, " ", name) }

// tidy is the function of that name, once for each value.
func (o *origins) tidy(v string) string {
	t, ok := o.tidied[v]
	if !ok {
		t = tidy(v)
		o.tidied[v] = t
		o.work += len(v) / 8
	}
	return t
}

func (o *origins) spent(n int) bool {
	o.work += n
	return o.work > o.most
}

var tooMuchWork = "this recording is too large to follow it"

// ---- when things happened

// ran is when a segment of a call started last, up to event q, or -1.
func (o *origins) began(node, seg, q int) int {
	l := o.starts(node, seg)
	if k, _ := slices.BinarySearch(l, q+1); k > 0 {
		return l[k-1]
	}
	return -1
}

// starts is each time that a segment of a call started.
func (o *origins) starts(node, seg int) []int {
	if o.work++; o.started[node] == nil {
		o.started[node] = map[int][]int{}
		for _, s := range o.Nodes[node].Segs {
			o.started[node][s[0]] = append(o.started[node][s[0]], s[1])
		}
		o.work += len(o.Nodes[node].Segs)
	}
	return o.started[node][seg]
}

// ended is when the segment that started at run was over at the latest: when another one started, or the call ended.
func (o *origins) ended(node, run int) int {
	ss := o.Nodes[node].Segs
	k, _ := slices.BinarySearchFunc(ss, run+1, func(s [2]int, q int) int { return s[1] - q })
	for ; k < len(ss); k++ {
		if !o.Segs[ss[k][0]].part && ss[k][1] > run {
			return ss[k][1]
		}
	}
	return o.Nodes[node].To
}

// again is when the same segment started next, or the call ended.
func (o *origins) again(node, seg, run int) int {
	l := o.starts(node, seg)
	if k, _ := slices.BinarySearch(l, run+1); k < len(l) {
		return l[k]
	}
	return o.Nodes[node].To + 1
}

// at is the moment of a statement that was evaluated before event q. With all, all calls since the last event of the call
// itself are of it, not only those on its lines.
func (o *origins) moment(node, run int, at [4]int, q int, all bool) moment {
	n := o.Nodes[node]
	m := moment{run: run, line: at[0], col: at[1], last: at[2], own: n.From, lo: q - 1, q: q}
	k, _ := slices.BinarySearchFunc(n.Segs, q, func(s [2]int, q int) int { return s[1] - q })
	if k > 0 {
		m.own = max(m.own, n.Segs[k-1][1])
	}
	k, _ = slices.BinarySearchFunc(n.Vals, q, func(v Val, q int) int { return v.Q - q })
	if k > 0 {
		m.own = max(m.own, n.Vals[k-1].Q)
	}
	ks := o.kids[node]
	k, _ = slices.BinarySearchFunc(ks, m.own, func(i, q int) int { return o.Nodes[i].At - q })
	for ; k < len(ks) && o.Nodes[ks[k]].At < q; k++ {
		if l := o.Nodes[ks[k]].Line; all || l >= at[0] && l <= at[2] || !o.plainly(node, ks[k]) {
			m.lo = o.Nodes[ks[k]].At - 1
			break
		}
	}
	return m
}

// ---- plain variables

// defined lists each time that a call assigned a variable, in their order.
func (o *origins) defined(node, v int) []def {
	k := [2]int{node, v}
	if ds, ok := o.defs[k]; ok {
		return ds
	}
	ds := []def{}
	n := o.Nodes[node]
	for _, i := range o.ofVar[v] {
		s := o.f.Sites[i]
		if s.Fn != n.Fn {
			continue
		}
		seg := s.Seg
		if s.Loop > 0 {
			seg = o.Loops[s.Loop-1].Seg
		}
		at := map[int]def{}
		for _, run := range o.starts(node, seg) {
			d := def{site: i, run: run, line: s.At[2], col: s.At[3], val: -1}
			if s.Loop > 0 {
				d.line, d.col = 0, 0
			}
			at[run] = d
		}
		if s.Name != "" {
			for j, e := range n.Vals {
				if e.Line != s.Line {
					continue
				}
				if m := slices.Index(e.N, s.Name); m >= 0 {
					run := o.began(node, seg, e.Q)
					if d, ok := at[run]; ok && d.val < 0 {
						d.q, d.val, d.name = e.Q, j, m
						at[run] = d
					}
				}
			}
		}
		ds = slices.AppendSeq(ds, maps.Values(at))
	}
	slices.SortFunc(ds, func(a, b def) int {
		return slices.Compare([]int{a.run, a.line, a.col, a.site}, []int{b.run, b.line, b.col, b.site})
	})
	o.work += len(ds)
	o.defs[k] = ds
	return ds
}

// before are the assignments of a variable before a moment, the last one first.
func (o *origins) before(node, v int, at moment) []def {
	out := slices.Clone(o.earlier(node, v, at))
	slices.Reverse(out)
	return out
}

// earlier are the same in their order, and only to look at. A loop asks for them once for each of its rounds.
func (o *origins) earlier(node, v int, at moment) []def {
	ds := o.defined(node, v)
	k, _ := slices.BinarySearchFunc(ds, at, func(d def, m moment) int {
		return slices.Compare([]int{d.run, d.line, d.col}, []int{m.run, m.line, m.col})
	})
	return ds[:k]
}

func (o *origins) spotOf(node int, d def, path []string) valueSpot {
	if d.val >= 0 {
		return valueSpot{'v', node, d.val, d.name, strings.Join(path, "")}
	}
	return valueSpot{'u', node, d.site, d.run, strings.Join(path, "")}
}

// source is the expression that an assignment took its value from.
func (o *origins) source(node int, d def) from {
	s := o.f.Sites[d.site]
	if s.Loop == 0 {
		q := d.q
		if q == 0 {
			q = o.ended(node, d.run)
		}
		m := o.moment(node, d.run, s.At, q, false)
		if d.q == 0 { // it was some time in this segment
			m.own, m.lo = d.run, d.run
		}
		return from{node: node, ex: s.From, at: m}
	}
	head, seg := o.began(node, s.Seg, d.run-1), o.Loops[s.Loop-1].Seg
	rounds := o.starts(node, seg)
	a, _ := slices.BinarySearch(rounds, head+1)
	b, _ := slices.BinarySearch(rounds, d.run+1)
	round, first := b-a, rounds[a]
	if s.Next == nil || round == 1 || sameEx(s.Next, s.From) { // what a range goes over was looked at before the first round
		m := o.moment(node, head, s.At, first, false)
		m.round, m.now = round, d.run
		return from{node: node, ex: s.From, at: m}
	}
	return from{node: node, ex: s.Next, at: o.moment(node, d.run, [4]int{}, d.run, true)}
}

// plainly tells that a call was made where its line is, and not by a defer.
func (o *origins) plainly(node, kid int) bool {
	n, seen := o.Nodes[kid], false
	for _, i := range o.calls[o.Nodes[node].Fn] {
		c := o.f.Calls[i]
		if o.work++; c.How == "defer" && (o.can(c, n.Fn) || n.beyond()) {
			return false
		}
		seen = seen || n.Line >= c.At[0] && n.Line <= c.At[2] && (n.beyond() || o.can(c, n.Fn))
	}
	return seen
}

// beyond tells that code which isn't recorded made the call.
func (n Node) beyond() bool { return n.Via != "" || n.Past }

func sameEx(a, b *Ex) bool { return a.K == b.K && a.At == b.At && a.V == b.V && a.N == b.N }

// ---- calls

func lastName(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }

// can tells whether a call in the source can be one of a function.
func (o *origins) can(c FlowCall, fn int) bool {
	if c.To != -1 {
		return c.To == fn
	}
	f := o.f.Fns[fn]
	bound := f.Recv && !c.Recv // a value that holds the receiver
	return len(c.X) == f.Args-b2i(bound) && (c.Name == "" || f.Recv && lastName(o.Fns[fn].Name) == c.Name)
}

// made finds the recorded call that a call in the source was, in the segment that started at run. Several of the same
// function on a line are told apart by their order, if each ran once.
func (o *origins) made(node, call, run, end int) (int, *ending) {
	c := o.f.Calls[call]
	if c.To == -2 {
		return -1, noOrigin("%s isn't recorded", c.Whose)
	}
	if c.How == "go" || c.How == "defer" {
		return -1, noOrigin("nobody gets what it returns")
	}
	var ks []int
	from, to := c.At[0], c.At[2]
	group := []int{}
	for _, i := range o.calls[c.Fn] {
		d := o.f.Calls[i]
		if o.work++; d.At[0] > to || d.At[2] < from || d.How == "go" || d.How == "defer" {
			continue
		}
		if i == call || d.To != -2 && (c.To < 0 || d.To < 0 || d.To == c.To) {
			group = append(group, i)
		}
	}
	for _, i := range group {
		from, to = min(from, o.f.Calls[i].At[0]), max(to, o.f.Calls[i].At[2])
	}
	all := o.kids[node]
	k, _ := slices.BinarySearchFunc(all, run, func(i, q int) int { return o.Nodes[i].At - q })
	for ; k < len(all) && o.Nodes[all[k]].At < end; k++ {
		n := o.Nodes[all[k]]
		if o.work++; !n.Go && !n.Bg && !n.beyond() && n.Line >= from && n.Line <= to && slices.ContainsFunc(group, func(i int) bool { return o.can(o.f.Calls[i], n.Fn) }) && !o.Fns[n.Fn].Defer {
			ks = append(ks, all[k])
		}
	}
	mine := slices.DeleteFunc(slices.Clone(ks), func(i int) bool { return !o.can(c, o.Nodes[i].Fn) })
	if len(mine) == 0 {
		switch {
		case slices.ContainsFunc(o.Nodes[node].Rest, func(r Rest) bool { return r.By < 0 && r.Line >= from && r.Line <= to }):
			return -1, noOrigin("the call of %s was only counted, not recorded", c.Whose)
		case c.Some:
			return -1, noOrigin("%s didn't run, or isn't recorded", c.Whose)
		case c.To >= 0:
			return -1, noOrigin("the call of %s isn't recorded", c.Whose)
		}
		return -1, &ending{kind: "outside", call: -1, name: c.Whose, why: "code that isn't recorded gave it, such as a library's or a test's"}
	}
	if len(group) == 1 && len(mine) == 1 {
		return mine[0], nil
	}
	if len(ks) == len(group) && !slices.ContainsFunc(group, func(i int) bool {
		d := o.f.Calls[i]
		return d.Some || d.Seg != c.Seg || d.How != ""
	}) {
		if i := ks[slices.Index(group, call)]; o.can(c, o.Nodes[i].Fn) {
			return i, nil
		}
	}
	return -1, noOrigin("there are several calls on this line, and nothing tells which one gave it")
}

// given finds what a call was given as a parameter.
func (o *origins) given(node, param int) (from, *ending) {
	k := [2]int{node, param}
	if x, ok := o.args[k]; ok || o.argWhy[k] != nil {
		return x, o.argWhy[k]
	}
	x, s := o.argument(node, param)
	if s != nil {
		o.argWhy[k] = s
	} else {
		o.args[k] = x
	}
	return x, s
}

func (o *origins) argument(node, param int) (from, *ending) {
	n := o.Nodes[node]
	outside := func(who string) *ending {
		return &ending{kind: "outside", call: -1, why: who}
	}
	switch {
	case n.Bg:
		return from{}, noOrigin("it runs in the background, and what started it is outside of the focus")
	case n.Up < 0 && n.Go:
		return from{}, noOrigin("nothing tells what started it")
	case n.Up < 0:
		return from{}, outside("the test, or other code that isn't recorded, called " + o.name(node) + " with it")
	case n.Via != "":
		return from{}, outside(n.Via[strings.LastIndexByte(n.Via, '/')+1:] + " called " + o.name(node) + " with it, and what that does isn't recorded")
	case n.Past:
		return from{}, outside("code that isn't recorded, such as the test's, called " + o.name(node) + " with it")
	}
	up := o.Nodes[n.Up]
	pos := o.f.Fns[n.Fn].Pos[param]
	var hits []from
	var why *ending
	take := func(i, run int) {
		c := o.f.Calls[i]
		p := pos
		if o.f.Fns[n.Fn].Recv && !c.Recv {
			p--
		}
		if p < 0 {
			why = noOrigin("it was called through a value that holds the receiver")
		} else if p >= len(c.X) {
			why = noOrigin("the call has no such argument")
		}
		hits = append(hits, from{})
		if why == nil && c.How == "head" { // after all that the round before did
			if o.turns(c.X[p]) {
				why = noOrigin("the head of a loop called it with what each round changes")
				return
			}
			hits[len(hits)-1] = from{node: n.Up, ex: c.X[p], at: moment{run: run, line: 1 << 30, last: 1 << 30, own: run, lo: n.At - 1, q: n.At}}
		} else if why == nil {
			m := o.moment(n.Up, run, [4]int{c.In[0], 0, c.In[1], 0}, n.At, false)
			m.line, m.col = c.At[0], c.At[1]
			hits[len(hits)-1] = from{node: n.Up, ex: c.X[p], at: m}
		}
	}
	for _, i := range o.calls[up.Fn] {
		c := o.f.Calls[i]
		if o.work++; n.Line < c.At[0] || n.Line > c.At[2] || !o.can(c, n.Fn) || (c.How == "go") != n.Go || c.How == "defer" {
			continue
		}
		run := o.began(n.Up, c.Seg, n.At)
		if run < 0 {
			continue
		}
		end := o.again(n.Up, c.Seg, run)
		if c.How == "head" {
			k, _ := slices.BinarySearchFunc(up.Segs, n.At, func(s [2]int, q int) int { return s[1] - q })
			run, end = up.Segs[k-1][1], up.To+1
			if k < len(up.Segs) {
				end = up.Segs[k][1]
			}
		}
		if n.Go {
			if c.To < 0 || !o.Fns[n.Fn].Lit { // which of them started it is a guess by their order
				if slices.ContainsFunc(o.kids[n.Up], func(k int) bool { return k != node && o.Nodes[k].Go && o.Nodes[k].Line == n.Line }) {
					return from{}, noOrigin("several of this line's %ss could be this one", o.Lang.Task)
				}
			}
			take(i, run)
			continue
		}
		if k, _ := o.made(n.Up, i, run, end); k == node {
			take(i, run)
		}
	}
	if len(hits) == 0 {
		for _, i := range o.calls[up.Fn] {
			c := o.f.Calls[i]
			if c.How != "defer" || !o.can(c, n.Fn) {
				continue
			}
			runs := 0
			for _, s := range up.Segs {
				if s[0] == c.Seg {
					runs++
				}
			}
			if run := o.began(n.Up, c.Seg, n.At); runs == 1 { // the arguments were looked at then
				if take(i, run); why == nil {
					h := &hits[len(hits)-1]
					h.at.own, h.at.lo, h.at.q = run, run, o.ended(n.Up, run)
				}
			} else {
				why = noOrigin("several deferred calls could be this one")
			}
		}
	}
	if why != nil {
		return from{}, why
	}
	if len(hits) != 1 {
		return from{}, noOrigin("nothing tells which call on line %d it was", n.Line)
	}
	return hits[0], nil
}

// turns tells whether an expression reads a variable of a loop, which changes between the rounds, where no event is.
func (o *origins) turns(e *Ex) bool {
	return e.K == exVar && slices.ContainsFunc(o.ofVar[e.V], func(i int) bool { return o.f.Sites[i].Loop > 0 || o.f.Sites[i].Late }) || slices.ContainsFunc(e.X, o.turns)
}

// returned finds what a call returned.
func (o *origins) returned(node, res int) (from, *ending) {
	n := o.Nodes[node]
	if n.Panic > 0 || n.Open || n.Dropped {
		return from{}, noOrigin("the call didn't return")
	}
	if slices.ContainsFunc(n.Stops, func(s stop) bool { return s[0] == n.To }) {
		return from{}, noOrigin("a deferred function caught a failure, and nothing tells what set the result")
	}
	for i := len(n.Segs) - 1; i >= 0; i-- {
		s := n.Segs[i]
		rs := o.rets[s[0]]
		if len(rs) == 0 && o.Segs[s[0]].part {
			continue
		}
		if len(rs) != 1 {
			break
		}
		r := o.f.Rets[rs[0]]
		return from{node: node, ex: r.X[res], at: o.moment(node, s[1], r.At, n.To, false)}, nil
	}
	return from{}, noOrigin("nothing tells which return it was")
}

// ---- types

// split parts a path where it goes on behind a pointer, or into a list or a map. The first part is in the value itself.
func (o *origins) split(t int, path []string) (in, rest []string, at int, ok bool) {
	for i, p := range path {
		x := o.f.Types[t]
		if x.K != "struct" {
			return path[:i], path[i:], t, x.K != ""
		}
		k := slices.IndexFunc(x.F, func(f FlowField) bool { return "."+f.N == p })
		if k < 0 {
			return path[:i], path[i:], t, false
		}
		t = x.F[k].T
	}
	return path, nil, t, true
}

// touched are the classes whose writes can change what is at a path in a place of a type.
func (o *origins) touched(t int, path []string) map[int]bool {
	out := map[int]bool{}
	add := func(t int) {
		if x := o.f.Types[t]; x.K == "struct" || len(path) == 0 {
			out[x.Cell] = true
		}
	}
	add(t)
	for i, p := range path {
		x := o.f.Types[t]
		c := 0
		switch x.K {
		case "struct":
			k := slices.IndexFunc(x.F, func(f FlowField) bool { return "."+f.N == p })
			if k < 0 {
				return map[int]bool{0: true}
			}
			c, t = x.F[k].C, x.F[k].T
		case "list", "map":
			c, t = x.In, x.El
		default:
			return map[int]bool{0: true}
		}
		out[c] = true
		if o.f.Types[t].K == "struct" || i == len(path)-1 && slices.Contains(o.f.Alias, c) {
			out[o.f.Types[t].Cell] = true
		}
	}
	if o.f.Types[t].K == "struct" { // all of it is asked for
		for _, c := range o.f.under(t) {
			out[c] = true
		}
	}
	return out
}

// ---- what a pointer leads to

func (o *origins) none(f string, a ...any) home {
	return home{thing: thing{kind: "none"}, why: fmt.Sprintf(f, a...)}
}

// owner finds the call of the function around an inner one that has a variable of it, and when the inner one was made there.
func (o *origins) owner(node, fn int) (int, moment, *ending) {
	at := moment{}
	for node >= 0 && o.Nodes[node].Fn != fn {
		n := o.Nodes[node]
		if ns := o.nodes[fn]; len(ns) == 1 && o.missing[fn] == nil {
			return ns[0], moment{}, nil // there is no other
		}
		lost := noOrigin("nothing tells which call of %s made this function", o.fname(o.Fns[fn]))
		if n.Up < 0 {
			return 0, at, lost
		}
		up, found := o.Nodes[n.Up], false
		for _, i := range o.calls[up.Fn] {
			c := o.f.Calls[i]
			if c.How != "defer" && (n.Line < c.At[0] || n.Line > c.At[2]) {
				continue
			}
			run := o.began(n.Up, c.Seg, n.At)
			here := c.To == n.Fn || n.beyond() && slices.ContainsFunc(c.X, func(x *Ex) bool { return x.K == exFunc && x.V == n.Fn })
			m := o.moment(n.Up, run, c.At, n.At, false)
			if here && run >= 0 && !found {
				node, at, found = n.Up, m, true
			} else if here {
				return 0, at, lost
			} else if c.Fun != nil && c.To < 0 && !n.beyond() && run >= 0 {
				if k, _ := o.made(n.Up, i, run, o.again(n.Up, c.Seg, run)); k == node && !found {
					if h := o.root(from{node: n.Up, ex: c.Fun, at: m}); h.kind == "made" && h.by.ex.K == exFunc && h.by.ex.V == n.Fn {
						node, at, found = h.by.node, h.by.at, true
					}
				}
			}
			if found {
				break
			}
		}
		if !found {
			return 0, at, lost
		}
	}
	return node, at, nil
}

// box is the variable itself, as a place that others know.
func (o *origins) box(node, v int, at moment) home {
	x := o.f.Vars[v]
	if x.Why != "" {
		return o.none("%s: %s", x.N, x.Why)
	}
	if x.Fn < 0 {
		return o.none("%s is a package variable", x.N)
	}
	h := home{thing: thing{kind: "box", v: v}, typ: x.T}
	if o.Nodes[node].Fn != x.Fn {
		a, m, s := o.owner(node, x.Fn)
		if s != nil {
			return o.none("%s", s.why)
		}
		node, at = a, m
	}
	h.node = node
	n := o.Nodes[node]
	if x.P > 0 {
		h.born = n.From
		return h
	}
	var ds []def
	if at == (moment{}) {
		ds = o.defined(node, v)
	} else {
		ds = o.before(node, v, at)
	}
	ds = slices.DeleteFunc(slices.Clone(ds), func(d def) bool { return !o.f.Sites[d.site].Decl })
	if len(ds) == 0 || at == (moment{}) && len(ds) > 1 {
		return o.none("nothing tells which %s it is", x.N)
	}
	d := ds[0]
	h.run, h.line, h.col, h.born = d.run, d.line, d.col, d.run
	h.by = o.source(node, d)
	return h
}

// place says where an expression that names a place leads: to a pointer and a path behind it, or to a path in a value.
func (o *origins) place(x from) (base from, path []string, behind bool, why *ending) {
	e := x.ex
	switch e.K {
	case exField:
		in := x
		in.ex, in.path = e.X[0], nil
		if o.f.Types[e.X[0].T].K == "ptr" {
			return in, []string{"." + e.N}, true, nil
		} else if k := o.f.Types[e.X[0].T].K; k != "struct" {
			return in, nil, false, noOrigin("the type of what has .%s is only known when it runs", e.N)
		}
		if base, path, behind, why = o.place(in); why == nil {
			path = append(slices.Clone(path), "."+e.N)
		}
		return
	case exStar:
		in := x
		in.ex, in.path = e.X[0], nil
		return in, nil, true, nil
	case exElem:
		in := x
		in.ex, in.path = e.X[0], nil
		i, ok := o.index(x, e)
		if !ok {
			i = "[?]"
		}
		return in, []string{i}, true, nil
	}
	x.path = nil
	return x, nil, false, nil
}

// index is the element of a list or a map that an expression reads, as a step of a path.
func (o *origins) index(x from, e *Ex) (string, bool) {
	in := x
	in.ex, in.path = e.X[1], nil
	v, ok := o.valueOf(in)
	if !ok || !plainKey.MatchString(v) {
		return "", false
	}
	return "[" + v + "]", true
}

// plainKey has the keys that are the same only if their texts are.
var plainKey = regexp.MustCompile(`^(?:-?\d+|"[^"\\…‹]*"|true|false)$`)

// valueOf is what an expression gave, if that was recorded as such, or stands in the source.
func (o *origins) valueOf(x from) (string, bool) {
	e := x.ex
	switch e.K {
	case exLit:
		if e.N != "" {
			return e.N, true
		}
		return o.text(x.node, "", e.At), true
	case exRound:
		return strconv.Itoa(x.at.round - 1), x.at.round > 0
	case exVar:
		v := o.f.Vars[e.V]
		if v.Fn != o.Nodes[x.node].Fn || v.Box || v.Why != "" {
			return "", false
		}
		ds := o.earlier(x.node, e.V, x.at)
		if len(ds) == 0 && v.P > 0 && v.P <= len(o.Nodes[x.node].In) {
			return o.tidy(o.Nodes[x.node].In[v.P-1]), true
		}
		if len(ds) > 0 {
			if d := ds[len(ds)-1]; d.val >= 0 && o.f.Sites[d.site].To == nil {
				return o.tidy(o.Nodes[x.node].Vals[d.val].V[d.name]), true
			}
		}
	case exField:
		if o.f.Types[e.X[0].T].K == "struct" {
			in := x
			in.ex = e.X[0]
			if v, ok := o.valueOf(in); ok {
				return field(v, "."+e.N)
			}
		}
	case exCall:
		if k, s := o.called(x); s == nil && e.R < len(o.Nodes[k].Out) {
			return o.tidy(o.Nodes[k].Out[e.R]), true
		}
	}
	return "", false
}

// text is a piece of the source on one line.
func (o *origins) text(node int, file string, at [4]int) string {
	if file == "" && node >= 0 {
		file = o.Fns[o.Nodes[node].Fn].File
	}
	if _, ok := o.Files[file]; !ok {
		return ""
	}
	raw := o.lines(file).raw
	if at[0] < 1 || at[2] > len(raw) || at[1] < 1 {
		return ""
	}
	var b strings.Builder
	for l := at[0]; l <= at[2]; l++ {
		s := raw[l-1]
		if l == at[2] {
			s = s[:min(len(s), max(at[3]-1, 0))]
		}
		if l == at[0] {
			s = s[min(len(s), at[1]-1):]
		}
		if s = strings.TrimSpace(s); b.Len() > 0 && s != "" {
			b.WriteByte(' ')
		}
		b.WriteString(s)
	}
	return b.String()
}

// root follows a pointer, a list or a map to what it leads to, as far as nothing but copies of it are on the way.
func (o *origins) root(x from) home {
	k := rootKey{x.node, x.ex, x.at, strings.Join(x.path, "")}
	h, ok := o.roots[k]
	if !ok {
		h = o.follow(x)
		o.roots[k] = h
	}
	return h
}

func (o *origins) follow(x from) (h home) {
	if o.deep++; o.deep > originDeep || o.spent(1) {
		o.deep--
		return o.none("%s", tooMuchWork)
	}
	defer func() { o.deep-- }()
	typ := 0
	for i := 0; i < 5000; i++ {
		e := x.ex
		if len(x.path) == 0 && typ == 0 && o.f.Types[e.T].K != "" {
			typ = e.T
		}
		if e.K == exField || e.K == exElem || e.K == exStar { // the pointer is itself in a place
			hits, s := o.load(x, x.path, x.at)
			if s != nil {
				return o.none("%s", s.why)
			}
			if len(hits) != 1 || hits[0].stop != nil {
				if len(hits) == 1 {
					return o.stop(x, hits[0].stop, typ)
				}
				return o.none("it is made of several")
			}
			x = hits[0].from
			continue
		}
		if len(x.path) > 0 && (e.K != exVar && e.K != exCall && e.K != exMake && e.K != exCast) {
			return o.none("a part of what an expression made isn't followed")
		}
		switch e.K {
		case exMake, exFunc:
			if len(x.path) > 0 {
				y, s := o.part(x)
				if s != nil {
					return o.stop(x, s, typ)
				}
				x = y
				continue
			}
			t := e.T
			if o.f.Types[t].K == "ptr" {
				t = o.f.Types[t].El
			}
			return home{thing: thing{kind: "made", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: t, born: max(x.at.run, 0)}
		case exLit, exZero:
			return home{thing: thing{kind: "made", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: typ, born: max(x.at.run, 0)}
		case exAppend:
			in := x
			in.ex = e.X[0]
			h := o.root(in)
			h.last, h.app = chain{x.node, x.at.run, e.At[0], e.At[1]}, x
			return h
		case exCast: // if it was empty, nothing was read or written behind it
			x.ex = e.X[0]
		case exAddr:
			in := x
			in.ex = e.X[0]
			base, path, behind, s := o.place(in)
			if s != nil {
				return o.none("%s", s.why)
			}
			var h home
			if behind {
				h = o.root(base)
			} else if base.ex.K == exVar {
				h = o.box(base.node, base.ex.V, base.at)
			} else {
				return o.none("it leads to a value without a name")
			}
			h.path = append(slices.Clone(h.path), path...)
			return h
		case exVar:
			v := o.f.Vars[e.V]
			if v.Why != "" {
				return o.none("%s: %s", v.N, v.Why)
			}
			if v.Fixed != nil {
				return o.none("%s is outside of functions", v.N)
			}
			if v.Box {
				hits, s := o.load(x, x.path, x.at)
				if s != nil {
					return o.none("%s", s.why)
				}
				if len(hits) != 1 || hits[0].stop != nil {
					if len(hits) == 1 {
						return o.stop(x, hits[0].stop, typ)
					}
					return o.none("it is made of several")
				}
				x = hits[0].from
				continue
			}
			node, at := x.node, x.at
			if v.Fn != o.Nodes[node].Fn {
				a, m, s := o.captured(node, e.V)
				if s != nil {
					return o.none("%s", s.why)
				}
				node, at = a, m
			}
			hits, s := o.assigned(node, e.V, at, x.path)
			if s != nil {
				return o.none("%s", s.why)
			}
			if len(hits) != 1 {
				return o.none("it is made of several")
			}
			if hits[0].stop != nil {
				return o.stop(from{node: node, ex: e, path: x.path}, hits[0].stop, typ)
			}
			x = hits[0].from
		case exCall:
			k, s := o.called(x)
			if s == nil {
				p := x.path
				if x, s = o.returned(k, e.R); s == nil {
					x.path = p
					continue
				}
			}
			return o.stop(x, s, typ)
		case exLib:
			return home{thing: thing{kind: "lib", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: typ, born: max(x.at.run, 0)}
		case exNone:
			return o.none("%s", e.N)
		default:
			return o.none("it is a part of another list, or was worked out")
		}
	}
	return o.none("%s", tooMuchWork)
}

// stop is the home of what comes from outside: the same parameter of the same call from outside is the same thing.
func (o *origins) stop(x from, s *ending, typ int) home {
	if s.kind == "zero" && x.ex != nil { // an empty list or map, or no pointer at all
		return home{thing: thing{kind: "made", sub: strings.Join(x.path, ""), node: x.node, ex: x.ex.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: from{node: x.node, ex: &Ex{K: exZero, At: x.ex.At, T: typ}, at: x.at}, typ: typ, born: max(x.at.run, 0)}
	}
	if s.kind != "outside" || x.ex == nil {
		return o.none("%s", s.why)
	}
	if s.what != nil {
		return home{thing: *s.what, by: x, typ: typ, born: o.Nodes[o.tops[x.node]].From, why: s.name}
	}
	if x.ex.K == exVar {
		v := o.f.Vars[x.ex.V]
		return home{thing: thing{kind: "given", node: x.node, v: x.ex.V, sub: strings.Join(x.path, "")}, by: x, typ: typ, born: o.Nodes[o.tops[x.node]].From, why: v.N}
	}
	return home{thing: thing{kind: "lib", node: x.node, ex: x.ex.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: typ, born: max(x.at.run, 0)}
}

// captured is the call that has a variable of the function around, for one that is assigned once.
func (o *origins) captured(node, v int) (int, moment, *ending) {
	x := o.f.Vars[v]
	a, m, s := o.owner(node, x.Fn)
	if s == nil && m == (moment{}) {
		if ds := o.defined(a, v); len(ds) > 1 || len(ds) == 0 && x.P == 0 {
			return 0, m, noOrigin("nothing tells which %s this function has: there were several", x.N)
		}
		m = moment{run: 1 << 60, q: 1 << 60, lo: 1 << 60, own: 1 << 60}
	}
	return a, m, s
}

// hit is a source of what was asked for: an expression and, if it was recorded as such, the value.
type hit struct {
	from
	spot *valueSpot
	stop *ending
}

// assigned finds what a plain variable had: the last assignment before a moment, with those of its fields after that.
func (o *origins) assigned(node, v int, at moment, path []string) (hits []hit, _ *ending) {
	x := o.f.Vars[v]
	for _, d := range o.before(node, v, at) {
		s := o.f.Sites[d.site]
		if s.Name != "" && len(o.named[siteKey(s.Fn, s.Line, s.Name)]) > 1 {
			return nil, noOrigin("line %d assigns %s more than once", s.Line, s.Name)
		}
		src := o.source(node, d)
		if s.To == nil {
			sp := o.spotOf(node, d, path)
			src.path = path
			return append(hits, hit{from: src, spot: &sp}), nil
		}
		_, to, behind, why := o.place(from{node: node, ex: s.To, at: src.at})
		switch {
		case why != nil || behind:
			return nil, noOrigin("a part of %s was changed", x.N)
		case prefix(to, path):
			sp := o.spotOf(node, d, path[len(to):])
			src.path = path[len(to):]
			return append(hits, hit{from: src, spot: &sp}), nil
		case prefix(path, to):
			sp := o.spotOf(node, d, nil)
			hits = append(hits, hit{from: src, spot: &sp})
		}
	}
	if x.P > 0 {
		sp := valueSpot{'i', node, x.P - 1, 0, strings.Join(path, "")}
		src, s := o.given(node, x.P-1)
		if s != nil {
			return append(hits, hit{spot: &sp, stop: s}), nil
		}
		src.path = path
		return append(hits, hit{from: src, spot: &sp}), nil
	}
	return nil, noOrigin("the recording doesn't tell where %s was assigned", x.N)
}

func prefix(a, b []string) bool { return len(a) <= len(b) && slices.Equal(a, b[:len(a)]) }

// part is what a new struct, list or map was given for a path in it.
func (o *origins) part(x from) (from, *ending) {
	e, p := x.ex, x.path
	if len(p) == 0 {
		return x, nil
	}
	if e.K != exMake {
		return x, noOrigin("a part of what an expression made isn't followed")
	}
	k := strings.TrimPrefix(p[0], ".")
	if strings.HasPrefix(k, "[") {
		k = k[1 : len(k)-1]
	}
	for i := len(e.Ks) - 1; i >= 0; i-- {
		if e.Ks[i] == k {
			x.ex, x.path = e.X[i], p[1:]
			return x, nil
		}
		if e.Ks[i] == "" {
			return x, noOrigin("nothing tells which entry it was made with")
		}
	}
	return x, &ending{kind: "zero", call: x.node, line: e.At[0], name: strings.Join(p, ""), why: "nothing was given for it where it was made, so it is empty"}
}

// ---- memory

// written lists each time that a site ran.
func (o *origins) written(i int) []write {
	if w, ok := o.writes[i]; ok {
		return w
	}
	ws := []write{}
	s := o.f.Sites[i]
	for _, node := range o.nodes[s.Fn] {
		n := o.Nodes[node]
		seg := s.Seg
		if s.Loop > 0 {
			seg = o.Loops[s.Loop-1].Seg
		}
		for _, run := range o.starts(node, seg) {
			d := def{site: i, run: run, line: s.At[2], col: s.At[3], val: -1}
			w := write{site: i, node: node, lo: run, hi: o.ended(node, run) - 1}
			if s.Late {
				w.hi = n.To
			} else {
				k, _ := slices.BinarySearchFunc(n.Vals, run, func(v Val, q int) int { return v.Q - q })
				for ; k < len(n.Vals) && n.Vals[k].Q <= w.hi; k++ {
					v := n.Vals[k]
					if o.work++; v.Line == s.Line && s.Name != "" && d.val < 0 {
						if m := slices.Index(v.N, s.Name); m >= 0 {
							d.q, d.val, d.name = v.Q, k, m
						}
					}
					if v.Line < s.At[0] {
						w.lo = max(w.lo, v.Q)
					} else if v.Line > s.At[2] {
						w.hi = min(w.hi, v.Q-1)
					}
				}
				ks := o.kids[node]
				k, _ = slices.BinarySearchFunc(ks, run, func(i, q int) int { return o.Nodes[i].At - q })
				for ; k < len(ks) && o.Nodes[ks[k]].At <= w.hi; k++ {
					c := o.Nodes[ks[k]]
					if o.work++; c.Line < s.At[0] && !c.Go {
						w.lo = max(w.lo, c.To)
					} else if c.Line > s.At[2] && !o.Fns[c.Fn].Defer {
						w.hi = min(w.hi, c.At-1)
					} else if s.Call > 0 && !c.beyond() && !c.Go { // the calls of a statement are made in their order
						sooner, later := false, false
						for _, j := range o.calls[s.Fn] {
							if d := o.f.Calls[j]; c.Line >= d.At[0] && c.Line <= d.At[2] && o.can(d, c.Fn) {
								sooner, later = sooner || j < s.Call-1, later || j >= s.Call-1 && (j > s.Call-1 || d.Seg != s.Seg)
							}
						}
						if later && !sooner {
							w.hi = min(w.hi, c.At-1)
						} else if sooner && !later {
							w.lo = max(w.lo, c.To)
						}
					}
				}
			}
			if s.Loop > 0 {
				d.line, d.col = 0, 0
			}
			if d.val >= 0 {
				w.lo, w.hi = d.q, d.q
			}
			w.def = d
			ws = append(ws, w)
		}
	}
	slices.SortStableFunc(ws, func(a, b write) int { return a.def.run - b.def.run })
	top := 0
	for i := range ws {
		top = max(top, ws[i].hi)
		ws[i].top = top
	}
	o.writes[i] = ws
	return ws
}

// during are the writes of a site that can have been after one event and before another.
func (o *origins) during(i, a, b int) []write {
	ws := o.written(i)
	from, _ := slices.BinarySearchFunc(ws, a, func(w write, q int) int { return w.top - q })
	to, _ := slices.BinarySearchFunc(ws, b, func(w write, q int) int { return w.def.run - q })
	return ws[min(from, to):to]
}

// when says whether a write was before a moment of a call, after it, or that nobody knows. Each event is logged after what
// it tells and before what follows, also between threads, as only one at a time can log.
func (o *origins) when(w write, node int, at moment) string {
	s := o.f.Sites[w.site]
	if o.Nodes[w.node].G != o.Nodes[node].G {
		if w.hi <= at.own {
			return "before"
		} else if w.def.run >= at.q {
			return "after"
		}
		return "task"
	}
	switch {
	case w.hi <= at.lo:
		return "before"
	case w.lo >= at.q:
		return "after"
	case w.node == node && w.def.run == at.run && at.line > 0 && !s.Late && s.Loop == 0:
		if s.At[2] < at.line || s.At[2] == at.line && s.At[3] <= at.col {
			return "before"
		}
		if s.At[0] > at.last || s.From != nil && (s.At[0] < at.line || s.At[0] == at.line && s.At[1] <= at.col) { // an assignment comes after what it reads
			return "after"
		}
	}
	return "between"
}

// load finds what was in a place at a moment: x names it, and path is a part of that.
func (o *origins) load(x from, path []string, at moment) ([]hit, *ending) {
	base, in, behind, s := o.place(x)
	if s != nil {
		return nil, s
	}
	path = slices.Concat(in, path)
	if at.now > 0 { // each round looks at its element when it starts
		if x.ex.K == exElem && x.ex.X[1].K == exRound {
			at = moment{own: at.now - 1, lo: at.now - 1, q: at.now}
		}
		base.at.round, base.at.now = 0, 0
	}
	if base.ex.K == exVar && o.f.Vars[base.ex.V].Fixed != nil {
		v := o.f.Vars[base.ex.V]
		y, s := from{node: -1, file: v.File, ex: v.Fixed, path: path}, (*ending)(nil)
		for len(y.path) > 0 && y.ex.K != exVar {
			if y, s = o.part(y); s != nil {
				s.file, s.call = v.File, -1
				if s.kind == "unknown" {
					return nil, s
				}
				return []hit{{from: y, stop: s}}, nil
			}
		}
		return []hit{{from: y}}, nil
	}
	if behind {
		return o.behind(base, path, at)
	}
	if base.ex.K == exVar && o.f.Vars[base.ex.V].Box {
		h := o.box(base.node, base.ex.V, base.at)
		if h.kind == "none" {
			return nil, noOrigin("%s", h.why)
		}
		return o.held(h, path, x.node, at)
	}
	base.path = path
	return []hit{{from: base}}, nil
}

// behind finds what is at a path behind a pointer, or in a list or a map.
func (o *origins) behind(p from, path []string, at moment) ([]hit, *ending) {
	h := o.root(p)
	if h.kind == "none" {
		return nil, noOrigin("what this points to can't be followed: %s", strings.TrimPrefix(h.why, "what this points to can't be followed: "))
	}
	return o.held(h, slices.Concat(h.path, path), p.node, at)
}

// held finds what a thing had at a path, at a moment of a call: the last write to it, or what it was made with.
func (o *origins) held(h home, path []string, node int, at moment) (hits []hit, _ *ending) {
	if o.deep++; o.deep > originDeep {
		o.deep--
		return nil, noOrigin("%s", tooMuchWork)
	}
	defer func() { o.deep-- }()
	if slices.Contains(path, "[?]") {
		return nil, noOrigin("nothing tells which element it is")
	}
	if h.kind == "made" && h.by.ex.K == exLit {
		return nil, noOrigin("there is nothing behind it")
	}
	t := h.typ
	if h.kind == "given" || h.kind == "lib" {
		if o.f.Types[t].K == "ptr" {
			t = o.f.Types[t].El
		}
	}
	if o.f.Types[t].K == "" && len(path) > 0 {
		return nil, noOrigin("its type is only known when it runs")
	}
	// A list or a map is a place of its own. The path in it goes on until the next pointer.
	own, rest := path, []string(nil)
	if k := o.f.Types[t].K; k == "list" || k == "map" {
		in, r, _, ok := o.split(o.f.Types[t].El, path[min(1, len(path)):])
		if own, rest = path[:min(1, len(path))+len(in)], r; !ok {
			return nil, noOrigin("its type is only known when it runs")
		}
	} else {
		in, r, _, ok := o.split(t, path)
		if own, rest = in, r; !ok {
			return nil, noOrigin("its type is only known when it runs")
		}
	}
	if len(rest) > 0 { // what is there is a pointer itself
		hs, s := o.held(h, own, node, at)
		if s != nil {
			return nil, s
		}
		if len(hs) != 1 || hs[0].stop != nil {
			return nil, noOrigin("nothing tells what %s leads to", strings.Join(own, ""))
		}
		return o.behind(hs[0].from, rest, moment{lo: at.lo, q: at.q, own: at.own, run: at.run, line: at.line, col: at.col, last: at.last})
	}
	if h.kind != "given" && o.tops[h.node] != o.tops[node] {
		return nil, noOrigin("it was made in another call from outside, and what happened to it in between isn't recorded")
	}
	what := strings.Join(own, "")
	if h.kind == "box" {
		what = o.f.Vars[h.v].N + what
	} else if what == "" {
		what = "it"
	}
	cs := o.touched(t, own)
	for c := range cs {
		if c == 0 || slices.Contains(o.f.Always, c) || slices.Contains(o.f.Always, 0) {
			return nil, noOrigin("code that isn't recorded can change %s", what)
		}
	}
	sites := map[int]bool{}
	for _, c := range append(slices.Collect(maps.Keys(cs)), 0) {
		for _, i := range o.ofClass[c] {
			sites[i] = true
		}
	}
	type one struct {
		write
		runs bool
	}
	var ws []one
	add := func(i int, runs bool) *ending {
		s := o.f.Sites[i]
		if o.misses(s.Fn, h.born, at.q) {
			return noOrigin("%s can change %s, and not all of its calls are recorded", o.fname(o.Fns[s.Fn]), what)
		}
		all := o.during(i, h.born, at.q)
		if o.spent(len(all)) {
			return noOrigin("%s", tooMuchWork)
		}
		for _, w := range all {
			if w.hi < h.born {
				continue
			}
			ws = append(ws, one{w, runs})
		}
		return nil
	}
	for _, i := range slices.Sorted(maps.Keys(sites)) {
		if s := add(i, false); s != nil {
			return nil, s
		}
	}
	for _, i := range o.runs {
		if s := add(i, true); s != nil {
			return nil, s
		}
	}
	o.work += 2 * len(ws)
	slices.SortStableFunc(ws, func(a, b one) int {
		if a.node == b.node && a.def.run == b.def.run {
			return slices.Compare([]int{b.def.line, b.def.col}, []int{a.def.line, a.def.col})
		}
		return b.hi - a.hi
	})
	good := map[chain]bool{h.last: true}
	mine := map[chain]bool{}
	for x := h; x.last != (chain{}) && !mine[x.last] && !o.spent(1); {
		mine[x.last] = true
		y := x.app
		y.ex = y.ex.X[0]
		x = o.root(y)
	}
	lists := []one{}
	for _, w := range ws { // what is added to a list later leaves what it has, if it is added to this one
		if s := o.f.Sites[w.site]; s.Wild == "append" {
			lists = append(lists, w)
		}
	}
	slices.Reverse(lists)
	fine := map[write]bool{}
	for _, w := range lists {
		s := o.f.Sites[w.site]
		id := chain{w.node, w.def.run, s.At[0], s.At[1]}
		if mine[id] {
			fine[w.write] = true
			continue
		}
		b := o.appended(w.write)
		if b.kind == "none" {
			continue
		}
		if b.thing != h.thing && o.distinct(b, h) || b.thing == h.thing && good[b.last] {
			fine[w.write] = true
			if b.thing == h.thing {
				good[id] = true
			}
		}
	}
	// judge says what a write did to it: nothing, a part of it, all of it at a path, or that nobody knows.
	judge := func(w one) (did string, to []string, why *ending) {
		s := o.f.Sites[w.site]
		when := o.when(w.write, node, at)
		if when == "after" || fine[w.write] {
			return
		}
		where := fmt.Sprintf("%s:%d", o.Fns[s.Fn].File, s.At[0])
		if s.Call > 0 {
			if k, _ := o.made(w.node, s.Call-1, w.def.run, o.again(w.node, s.Seg, w.def.run)); k >= 0 {
				return
			}
		}
		if w.runs {
			if h.kind == "given" || h.kind == "lib" || o.kept(h, cs, w.write) {
				why = noOrigin("%s at %s, and it can have changed %s", s.Wild, where, what)
			}
			return
		}
		if s.Wild != "" && s.To == nil {
			if s.Wild == "append" {
				return "", nil, noOrigin("the append at %s can have changed %s, as two lists can share their elements", where, what)
			}
			return "", nil, noOrigin("%s, at %s, so it can have changed %s", s.Wild, where, what)
		}
		b, to := o.target(w.write)
		if b.thing != h.thing {
			if b.kind != "none" && o.distinct(b, h) {
				return "", nil, nil
			}
			return "", nil, noOrigin("others may have the same place in memory, and one of them was changed meanwhile: %s", where)
		}
		over := prefix(to, own)
		if hasAny(to) && len(own) > 0 && !(len(to) > 1 && len(own) > 1 && !prefix(to[1:], own[1:]) && !prefix(own[1:], to[1:])) {
			return "", nil, noOrigin("an element of it was changed at %s, and nothing tells which", where)
		}
		switch {
		case !over && !prefix(own, to):
			return "", nil, nil
		case when == "task":
			why = noOrigin("another %s changed %s at %s, and nothing tells when", o.Lang.Task, what, where)
		case when == "between" || s.Wild != "":
			why = noOrigin("%s can have changed at %s, and nothing tells whether that was before", what, where)
		case h.last != (chain{}) || b.last != (chain{}):
			why = noOrigin("an element of a list that had grown was changed at %s, and nothing tells whether it was this list's", where)
		case len(o.Nodes[w.node].left[w.def.run]) > 0:
			why = noOrigin("%s can have changed at %s, but that call was left early", what, where)
		case over:
			return "all", to, nil
		}
		return "part", to, why
	}
	for i, w := range ws {
		did, to, why := judge(w)
		if why != nil {
			return nil, why
		} else if did == "" {
			continue
		}
		for _, v := range ws[i+1:] { // the last one is only known if none of the others can have been at the same time
			if v.hi > w.lo && (v.node != w.node || v.def.run != w.def.run) {
				if also, _, why := judge(v); also != "" || why != nil {
					return nil, noOrigin("%s changed at %s:%d and at %s:%d, and nothing tells which was the last", what,
						o.Fns[o.f.Sites[v.site].Fn].File, o.f.Sites[v.site].At[0], o.Fns[o.f.Sites[w.site].Fn].File, o.f.Sites[w.site].At[0])
				}
			}
		}
		src := o.source(w.node, w.def)
		p := []string(nil)
		if did == "all" {
			p = own[len(to):]
		}
		sp := o.spotOf(w.node, w.def, p)
		src.path = p
		if hits = append(hits, hit{from: src, spot: &sp}); did == "all" {
			return hits, nil
		}
	}
	// Nothing changed it since it was made.
	switch h.kind {
	case "given", "lib":
		in := h.thing
		in.sub += "/" + strings.Join(own, "")
		s := &ending{kind: "outside", call: -1, name: h.why + what, what: &in, why: "it was in what came from outside, and nothing that is recorded has changed it since"}
		if s.name == what {
			s.name = ""
		}
		return append(hits, hit{stop: s}), nil
	case "box":
		if v := o.f.Vars[h.v]; v.P > 0 {
			sp := valueSpot{'i', h.node, v.P - 1, 0, strings.Join(own, "")}
			x, s := o.given(h.node, v.P-1)
			if s != nil {
				return append(hits, hit{spot: &sp, stop: s}), nil
			}
			x.path = own
			return append(hits, hit{from: x, spot: &sp}), nil
		}
		return nil, noOrigin("the recording doesn't tell what it had at first")
	}
	if len(own) > 0 && strings.HasPrefix(own[0], "[") && o.f.Types[t].K == "list" {
		more, s := o.element(h, own)
		return append(hits, more...), s
	}
	x := h.by
	x.path = own
	x, s := o.part(x)
	if s != nil && s.kind == "unknown" {
		return nil, s
	}
	return append(hits, hit{from: x, stop: s}), nil
}

func hasAny(p []string) bool { return slices.Contains(p, "[?]") }

// distinct tells that two things can't be the same: each was made at another time, or the test gave one to a call before
// the other was made. What a library gives can be anything that it was given itself.
func (o *origins) distinct(a, b home) bool {
	own := func(h home) bool { return h.kind == "made" || h.kind == "box" }
	given := func(h, a home) bool {
		return h.kind == "given" && o.Nodes[h.node].Up < 0 && o.tops[a.node] == h.node
	}
	return own(a) && own(b) || own(a) && given(b, a) || own(b) && given(a, b)
}

// target is what a site wrote to.
func (o *origins) target(w write) (home, []string) {
	s := o.f.Sites[w.site]
	x := o.source(w.node, w.def)
	if w.def.q == 0 {
		x.at.own, x.at.lo, x.at.q = w.lo, w.lo, w.hi+1
	}
	if s.To == nil {
		if s.V < 0 {
			return o.none("nothing"), nil
		}
		at := x.at
		if s.Decl { // it makes the variable
			at.run, at.line, at.col = w.def.run, w.def.line, w.def.col+1
		}
		h := o.box(w.node, s.V, at)
		return h, h.path
	}
	x.ex = s.To
	base, path, behind, why := o.place(x)
	if why != nil {
		return o.none("%s", why.why), nil
	}
	var h home
	if behind {
		h = o.root(base)
	} else if base.ex.K == exVar {
		h = o.box(base.node, base.ex.V, base.at)
	} else {
		return o.none("nothing"), nil
	}
	return h, slices.Concat(h.path, path)
}

// kept tells whether a pointer to what has these classes was put somewhere that others can reach, before a write.
func (o *origins) kept(h home, cs map[int]bool, w write) bool {
	for i, s := range o.f.Sites {
		if !slices.ContainsFunc(s.Keeps, func(c int) bool { return c == 0 || cs[c] }) {
			continue
		}
		if o.misses(s.Fn, h.born, w.hi+1) || slices.ContainsFunc(o.during(i, h.born, w.hi+1), func(k write) bool { return k.hi >= h.born && k.lo <= w.hi }) {
			return true
		}
	}
	return false
}

// ---- lists that grow

// appended is the list that an append added to.
func (o *origins) appended(w write) home {
	s := o.f.Sites[w.site]
	g, ok := o.appends[[3]int{s.Fn, s.At[0], s.At[1]}]
	if !ok {
		return o.none("nothing")
	}
	return o.root(from{node: w.node, ex: g.ex.X[0], at: moment{run: w.def.run, line: g.at[0], col: g.at[1], last: g.at[2], own: w.lo, lo: w.lo, q: w.hi + 1}})
}

// element finds which append or what else put an element into a list.
func (o *origins) element(h home, path []string) ([]hit, *ending) {
	i, err := strconv.Atoi(strings.Trim(path[0], "[]"))
	if err != nil {
		return nil, noOrigin("nothing tells which element it is")
	}
	for !o.spent(1) {
		if h.last == (chain{}) {
			x := h.by
			if x.ex.K == exZero || x.ex.K == exLit {
				return nil, noOrigin("the list had no such element")
			}
			x.path = append([]string{fmt.Sprintf("[%d]", i)}, path[1:]...)
			x, s := o.part(x)
			if s != nil && s.kind == "unknown" {
				return nil, s
			}
			return []hit{{from: x, stop: s}}, nil
		}
		x := h.app
		add := x.ex
		x.ex = add.X[0]
		n, ok := o.length(x)
		if !ok {
			return nil, noOrigin("nothing tells how long the list was before %s:%d added to it", o.Fns[o.Nodes[x.node].Fn].File, add.At[0])
		}
		if i < n {
			h = o.root(x)
			continue
		}
		i -= n
		if add.N == "..." {
			x.ex = add.X[1]
			return o.behind(x, append([]string{fmt.Sprintf("[%d]", i)}, path[1:]...), x.at)
		}
		if i+1 >= len(add.X) {
			return nil, noOrigin("the list had no such element")
		}
		x.ex, x.path = add.X[i+1], path[1:]
		return []hit{{from: x}}, nil
	}
	return nil, noOrigin("%s", tooMuchWork)
}

// length is how many elements a list had.
func (o *origins) length(x from) (int, bool) {
	more := 0
	for !o.spent(1) {
		if v, ok := o.valueOf(x); ok {
			if n := o.count(v); n >= 0 {
				return more + n, true
			}
		}
		h := o.root(x)
		if h.last != (chain{}) && h.app.ex.N != "..." {
			more += len(h.app.ex.X) - 1
			x = h.app
			x.ex = x.ex.X[0]
			continue
		}
		if h.kind != "made" || h.last != (chain{}) {
			break
		}
		switch h.by.ex.K {
		case exZero, exLit:
			return more, true
		case exMake:
			n, err := strconv.Atoi(h.by.ex.N)
			return more + n, err == nil
		}
		break
	}
	return 0, false
}

// count is how many elements a list has, or -1. A long one is asked for by each append and each round over it.
func (o *origins) count(v string) int {
	n, ok := o.counts[v]
	if !ok {
		n = -1
		if ps := parts(v); ps != nil && whole(v) && strings.HasPrefix(v, "[") {
			n = elements(ps)
		}
		o.counts[v] = n
		o.work += len(v) / 8
	}
	return n
}

// called is the call that gave the value of an expression.
func (o *origins) called(x from) (int, *ending) {
	c := o.f.Calls[x.ex.V]
	from, to := x.at.run, o.again(x.node, c.Seg, x.at.run)
	if c.How == "head" { // it was made since the round before
		from, to = x.at.own, x.at.q
	}
	k, s := o.made(x.node, x.ex.V, from, to)
	if s == nil && x.ex.R >= len(o.Fns[o.Nodes[k].Fn].Results) {
		return -1, noOrigin("the call that was recorded on this line has no such result")
	}
	return k, s
}

// ---- the way back, for a reader

// put adds where the way ends.
func (o *origins) put(x from, s *ending) int {
	at := Origin{Kind: s.kind, Call: s.call, File: s.file, Line: s.line, Name: s.name, Value: s.value, Why: s.why}
	if x.ex != nil && at.File == "" {
		at.Call, at.File = x.node, x.file
		if x.node >= 0 {
			at.File = o.Fns[o.Nodes[x.node].Fn].File
		}
		if at.Line == 0 {
			at.Line = x.ex.At[0]
		}
	}
	o.steps = append(o.steps, at)
	return len(o.steps) - 1
}

// near is an end that has no place of its own.
func (s *ending) near(x Origin) *ending {
	e := *s
	if e.file == "" {
		e.call, e.file, e.line = x.Call, x.File, x.Line
	}
	return &e
}

// expand lists what an expression took its value from. It is a copy if the value is that of the one source.
func (o *origins) expand(x from) (to []int, copied bool, why string) {
	if o.deep++; o.deep > originDeep || o.spent(1) {
		o.deep--
		return []int{o.put(x, noOrigin("%s", tooMuchWork))}, false, ""
	}
	defer func() { o.deep-- }()
	e := x.ex
	end := func(s *ending) ([]int, bool, string) { return []int{o.put(x, s)}, false, "" }
	all := func(xs []*Ex) {
		for _, y := range xs {
			in := x
			in.ex, in.path = y, nil
			for _, k := range only(o.expand(in)) {
				if !slices.Contains(to, k) && !slices.ContainsFunc(to, func(i int) bool { return o.steps[i].Kind == "source" && o.same(i, k) }) {
					to = append(to, k)
				}
			}
		}
	}
	hits := func(hs []hit, s *ending) ([]int, bool, string) {
		if s != nil {
			return end(s)
		}
		for _, h := range hs {
			switch {
			case h.spot != nil:
				to = append(to, o.step(*h.spot))
			case h.stop != nil:
				y := h.from
				if y.ex == nil {
					y = x
				}
				to = append(to, o.put(y, h.stop))
			default:
				k, c, w := o.expand(h.from)
				to, copied, why = append(to, k...), c, w
			}
		}
		return to, len(hs) == 1 && (hs[0].spot != nil || copied), why
	}
	lit := func(why string) ([]int, bool, string) {
		v := e.N
		if t := o.text(x.node, x.file, e.At); v == "" {
			v = t
		} else if t != "" && t != v {
			return []int{o.put(x, &ending{kind: "source", name: cut(t, 60), value: v, why: why})}, true, ""
		}
		return []int{o.put(x, &ending{kind: "source", value: v, why: why})}, true, ""
	}
	if len(x.path) > 0 && slices.Contains([]string{exLit, exOp, exSome, exAppend, exAddr, exFunc, exRound}, e.K) {
		return end(noOrigin("a part of what an expression made isn't followed"))
	}
	switch e.K {
	case exLit:
		return lit("")
	case exFunc:
		return end(&ending{kind: "source", value: "func", why: "it is a function that is written here"})
	case exRound:
		return []int{o.put(x, &ending{kind: "source", value: strconv.Itoa(x.at.round - 1), why: "it is the number of the round, from 0"})}, true, ""
	case exZero:
		return end(&ending{kind: "zero", why: "nothing was assigned to it yet, so it is empty"})
	case exNone:
		return end(noOrigin("%s", e.N))
	case exLib:
		return end(&ending{kind: "outside", name: e.N, why: "that isn't recorded, so nothing tells how it made this"})
	case exOp, exAppend:
		all(e.X)
		return to, false, ""
	case exSome:
		all(e.X)
		return to, false, "the first part can have been enough: the later ones are only looked at if it wasn't"
	case exMake:
		if len(x.path) > 0 {
			y, s := o.part(x)
			if s != nil {
				return end(s)
			}
			return o.expand(y)
		}
		if len(e.X) == 0 {
			return end(&ending{kind: "made", why: "it was made here, and empty"})
		}
		all(e.X)
		return to, false, ""
	case exCast:
		in := x
		in.ex = e.X[0]
		k, c, w := o.expand(in)
		o.cast = true
		return k, c, w
	case exAddr:
		all(e.X)
		return to, false, "it is a pointer to that"
	case exField, exElem, exStar:
		return hits(o.load(x, x.path, x.at))
	case exVar:
		v := o.f.Vars[e.V]
		switch {
		case v.Why != "":
			return end(noOrigin("%s: %s", v.N, v.Why))
		case v.Box || v.Fixed != nil:
			return hits(o.load(x, x.path, x.at))
		case v.Fn != o.Nodes[x.node].Fn:
			a, m, s := o.captured(x.node, e.V)
			if s != nil {
				return end(s)
			}
			return hits(o.assigned(a, e.V, m, x.path))
		}
		return hits(o.assigned(x.node, e.V, x.at, x.path))
	case exCall:
		k, s := o.called(x)
		if s != nil {
			return end(s)
		}
		return []int{o.step(valueSpot{'o', k, e.R, 0, strings.Join(x.path, "")})}, true, ""
	}
	return end(noOrigin("codetrace doesn't follow such an expression"))
}

func only(l []int, _ bool, _ string) []int { return l }

func (o *origins) same(i, k int) bool {
	a, b := o.steps[i], o.steps[k]
	return a.Kind == b.Kind && a.Call == b.Call && a.File == b.File && a.Line == b.Line && a.Value == b.Value && a.Name == b.Name
}

// step is the place of a recorded value in the answer. Where that comes from is worked out later.
func (o *origins) step(s valueSpot) int {
	if i, ok := o.at[s]; ok {
		return i
	}
	i := len(o.steps)
	o.at[s], o.of[i] = i, s
	o.steps = append(o.steps, Origin{Call: s.node})
	o.todo = append(o.todo, s)
	return i
}

func (o *origins) look() {
	for len(o.todo) > 0 {
		s := o.todo[0]
		o.todo = o.todo[1:]
		x := o.tell(s)
		o.steps[o.at[s]] = x
	}
}

// opened says what a recorded value is called, and what it was made of.
func (o *origins) opened(s valueSpot) (x Origin, src from, why *ending) {
	n := o.Nodes[s.node]
	f := o.Fns[n.Fn]
	x = Origin{Call: s.node, File: f.File, Line: f.Line}
	raw := ""
	switch s.kind {
	case 'i':
		x.Kind, x.Name = "in", f.Params[s.a]
		if s.a < len(n.In) {
			raw = n.In[s.a]
		}
		src, why = o.given(s.node, s.a)
	case 'o':
		x.Kind = "out"
		if x.Name = f.Results[s.a]; x.Name == "" {
			x.Name = "result"
			if len(f.Results) > 1 {
				x.Name = fmt.Sprintf("result %d", s.a+1)
			}
		}
		if s.a < len(n.Out) {
			raw = n.Out[s.a]
		}
		if src, why = o.returned(s.node, s.a); why == nil {
			x.Line = src.at.line
		}
	case 'v':
		v := n.Vals[s.a]
		x.Kind, x.Name, x.Line, x.Round, raw = "var", v.N[s.b], v.Line, o.roundOf(s.node, v.Line, v.Q), v.V[s.b]
		is := o.named[siteKey(n.Fn, v.Line, v.N[s.b])]
		switch {
		case len(is) == 0:
			why = noOrigin("codetrace doesn't follow how it was assigned")
		case len(is) > 1:
			why = noOrigin("this line assigns it more than once, and nothing tells which one it was")
		default:
			w := o.f.Sites[is[0]]
			seg := w.Seg
			if w.Loop > 0 {
				seg = o.Loops[w.Loop-1].Seg
			}
			d := def{site: is[0], run: o.began(s.node, seg, v.Q), line: w.At[2], col: w.At[3], q: v.Q, val: s.a, name: s.b}
			if d.run < 0 {
				why = noOrigin("the recording doesn't tell when it was assigned")
			} else {
				src = o.source(s.node, d)
			}
		}
	case 'u':
		w := o.f.Sites[s.a]
		x.Kind, x.Line, x.Round = "var", w.At[0], o.roundOf(s.node, w.At[0], s.b)
		if w.To != nil {
			x.Name = o.text(s.node, "", w.To.At)
		} else if w.V >= 0 {
			x.Name = o.f.Vars[w.V].N
		}
		src = o.source(s.node, def{site: s.a, run: s.b, line: w.At[2], col: w.At[3], val: -1})
	}
	x.Name += s.path
	if raw != "" {
		if v, ok := field(o.tidy(raw), s.path); ok {
			x.Value = v
		}
	}
	if why == nil {
		src.path = pathSteps(s.path)
	}
	return
}

func pathSteps(path string) (out []string) {
	for path != "" {
		m := step.FindString(path)
		if m == "" {
			m = otherKey.FindString(path)
		}
		if m == "" {
			return append(out, "[?]")
		}
		out, path = append(out, m), path[len(m):]
	}
	return
}

var otherKey = regexp.MustCompile(`^\[[^\]]*\]`)

func (o *origins) tell(s valueSpot) Origin {
	x, src, why := o.opened(s)
	if h := veiled(x.Value); h != nil {
		src, why = from{}, h
	}
	if why == nil {
		x.How = o.how(s, src)
		var copied bool
		o.cast = false
		if x.From, copied, x.Why = o.expand(src); copied && len(x.From) == 1 {
			// A copy has the value of what it was copied from. If not, something is wrong with the way, whatever the source says.
			if k := o.of[x.From[0]]; k.kind != 0 && o.cast {
				z, _, _ := o.opened(k)
				if a, b := x.Value, z.Value; a != "" && b != "" && whole(a) && whole(b) && !equal(a, b, false) {
					why = &ending{kind: "zero", why: "the value had another type, so this is empty"}
				} else if a == "" || !whole(a) || slices.Contains([]string{"0", `""`, "false", "nil"}, a) {
					x.Why = "or it is empty, if that had another type"
				}
			} else if z := o.steps[x.From[0]]; z.Kind == "source" && z.Value != "" && x.Value != "" && whole(x.Value) && parts(x.Value) == nil && parts(z.Value) == nil && !equal(x.Value, z.Value, false) {
				why = noOrigin("the source says that it is %s, but that is another value", cut(z.Value, 60))
			} else if k.kind != 0 {
				z, _, _ := o.opened(k)
				if a, b := x.Value, z.Value; a != "" && b != "" && whole(a) && whole(b) && !equal(a, b, false) {
					if t := o.typeOf(s).K; t != "" && t != "struct" {
						x.Why = "what is in it was changed after that"
					} else if parts(a) == nil && parts(b) == nil && !strings.HasPrefix(a, "chan") && !strings.HasPrefix(b, "chan") {
						why = noOrigin("the source says that it is %s, but that had another value (%s)", z.Name, cut(b, 60))
					}
				}
			}
		}
		t := o.typeOf(s)
		x.Whole = t.K != "" && t.K != "struct"
	}
	if why != nil {
		if why.kind == "unknown" {
			x.Maybe = o.alike(s, x)
		}
		x.From = []int{o.put(from{node: s.node}, why.near(x))}
	}
	return x
}

// veiled is why nothing is told of a value that is redacted, or a part of it.
func veiled(v string) *ending {
	switch {
	case v == redacted:
		return noOrigin("the value is hidden, so where it came from isn't told either")
	case strings.Contains(v, redacted):
		return noOrigin("a part of the value is hidden, so where the whole came from isn't told. Ask for one of the other parts")
	}
	return nil
}

// how is the expression that gave a value, unless it is nothing but the name of the next one.
func (o *origins) how(s valueSpot, x from) string {
	if x.ex == nil || x.ex.K == exZero || x.ex.K == exRound {
		return ""
	}
	t := cut(o.text(x.node, x.file, x.ex.At), 200)
	if x.ex.K == exElem && x.ex.X[1].K == exRound {
		return fmt.Sprintf("element %d of %s", x.at.round-1, t)
	}
	return t
}

func (o *origins) typeOf(s valueSpot) FlowType {
	t := 0
	f := o.f.Fns[o.Nodes[s.node].Fn]
	switch s.kind {
	case 'i':
		t = f.In[s.a]
	case 'o':
		t = f.Out[s.a]
	default:
		i := s.a
		if s.kind == 'v' {
			v := o.Nodes[s.node].Vals[s.a]
			is := o.named[siteKey(o.Nodes[s.node].Fn, v.Line, v.N[s.b])]
			if len(is) == 0 {
				return FlowType{}
			}
			i = is[0]
		}
		if w := o.f.Sites[i]; w.To != nil {
			t = w.To.T
		} else if w.V >= 0 {
			t = o.f.Vars[w.V].T
		}
	}
	_, rest, at, _ := o.split(t, pathSteps(s.path))
	if len(rest) > 0 {
		return FlowType{}
	}
	return o.f.Types[at]
}

// alike finds an earlier value that is the same and has the same name, which proves nothing.
func (o *origins) alike(s valueSpot, x Origin) []int {
	last := func(n string) string {
		if m := lastPart.FindString(n); m != "" {
			return m
		}
		return n
	}
	when := func(s valueSpot) int {
		n := o.Nodes[s.node]
		switch s.kind {
		case 'i':
			return n.From
		case 'o':
			return n.To
		case 'v':
			return n.Vals[s.a].Q
		}
		return 0
	}
	if o.equals == nil {
		o.equals = map[string][]valueSpot{}
		for i, n := range o.Nodes {
			for j, v := range n.In {
				k := last(o.Fns[n.Fn].Params[j]) + "=" + o.tidy(v)
				o.equals[k] = append(o.equals[k], valueSpot{'i', i, j, 0, ""})
			}
			for j, v := range n.Vals {
				for m, name := range v.N {
					k := last(name) + "=" + o.tidy(v.V[m])
					o.equals[k] = append(o.equals[k], valueSpot{'v', i, j, m, ""})
				}
			}
		}
		for _, l := range o.equals {
			slices.SortStableFunc(l, func(a, b valueSpot) int { return when(a) - when(b) })
		}
	}
	if x.Value == "" || !whole(x.Value) { // that also keeps two hidden values from being told to be the same
		return nil
	}
	best := -1
	at := when(s)
	for i, y := range o.equals[last(x.Name)+"="+x.Value] {
		if when(y) < at && y != s {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	return []int{o.step(o.equals[last(x.Name)+"="+x.Value][best])}
}

var lastPart = regexp.MustCompile(`[\pL\pN_$]+$`)

// ask is the step of a value that a reader names, with a path into it that may go on behind pointers.
func (o *origins) ask(s valueSpot) int {
	i := o.asked(s)
	o.look()
	return i
}

func (o *origins) asked(s valueSpot) int {
	if i, ok := o.at[s]; ok || s.path == "" {
		if ok {
			return i
		}
		return o.step(s)
	}
	n := o.Nodes[s.node]
	bare := s
	bare.path = ""
	t := 0
	switch s.kind {
	case 'i':
		t = o.f.Fns[n.Fn].In[s.a]
	case 'o':
		t = o.f.Fns[n.Fn].Out[s.a]
	case 'v':
		if is := o.named[siteKey(n.Fn, n.Vals[s.a].Line, n.Vals[s.a].N[s.b])]; len(is) == 1 {
			if w := o.f.Sites[is[0]]; w.To != nil {
				t = w.To.T
			} else if w.V >= 0 {
				t = o.f.Vars[w.V].T
			}
		}
	}
	path := pathSteps(s.path)
	in, rest, _, ok := o.split(t, path)
	if ok && len(rest) == 0 {
		return o.step(s)
	}
	// What is behind a pointer is looked up as it was when the value was logged.
	i := len(o.steps)
	o.at[s], o.of[i] = i, s
	x, src, why := o.opened(s)
	o.steps = append(o.steps, x)
	defer func() { o.steps[i] = x }()
	if h := veiled(x.Value); h != nil {
		why = h
	}
	at := moment{lo: n.From - 1, own: n.From - 1, q: n.From}
	switch s.kind {
	case 'o':
		at = moment{lo: n.To - 1, own: src.at.own, q: n.To}
	case 'v':
		q := n.Vals[s.a].Q
		at = moment{run: src.at.run, line: src.at.last, col: 1 << 30, last: src.at.last, own: src.at.own, lo: q - 1, q: q}
		if src.at.now > 0 || src.at.line == 0 {
			at.run, at.line = 0, 0
		}
	}
	if s.kind == 'i' { // what comes from outside is known by the parameter
		if v, ok := o.params[[2]int{n.Fn, s.a}]; ok && why == nil || ok && why.kind == "outside" {
			why = nil
			src = from{node: s.node, ex: &Ex{K: exVar, V: v, T: o.f.Vars[v].T, At: [4]int{o.Fns[n.Fn].Line, 1, o.Fns[n.Fn].Line, 1}}, at: at}
		}
	}
	if why == nil {
		src.path = in
		hs, s2 := o.behind(src, rest, at)
		if why = s2; why == nil {
			for _, h := range hs {
				switch {
				case h.spot != nil:
					x.From = append(x.From, o.step(*h.spot))
				case h.stop != nil:
					x.From = append(x.From, o.put(h.from, h.stop))
				default:
					x.How = o.how(s, h.from)
					to, _, w := o.expand(h.from)
					x.From, x.Why = append(x.From, to...), w
				}
			}
		}
	}
	if why != nil {
		if why.kind == "unknown" {
			x.Maybe = o.alike(s, x)
		}
		x.From = []int{o.put(from{node: s.node}, why.near(x))}
	}
	return i
}
