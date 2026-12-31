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

	q int // an event of the round that it was in, or 0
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
//
// An event tells when it was logged, which isn't always when its values were read:
//   - of a statement, right after it. But what the head of an if assigns is logged in the body, after the condition, and what
//     the head of a loop assigns in each round. See lately.
//   - a parameter, when the call begins. The arguments were read before that, and other calls of the statement can have been
//     in between. For go and defer the call comes later than the statement.
//   - a result, when the call is over: after the calls that were deferred, and after what a function does that gives the
//     rounds of a loop which the return left.
//   - a segment, when it starts. What the head of a loop does was before that.
//
// So a moment lies between two events, and what else is between them was at the same time, as far as anybody knows.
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
	new  bool // a library made it, and nobody else has it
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
	top    int  // the highest hi so far
	may    bool // nothing tells whether it happened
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
	nest    int
	redo    *from // what is too far away to be reached in one go
	lates   map[int]late
	goals   map[int][]goal // of sites
	byThing map[int]map[thing][]write
	makes   []making
	tags    map[ObjectAt]int // the numbers of objects, by where they were seen. Only call, how and name count
	away    []map[int]bool   // by calls from outside: the classes of what those can have given away
	over    int              // when all calls had ended
	lens    map[rootKey]int
	maybes  map[int][]valueSpot // of steps: what can have been there before
	hosts   map[int][]int
	holders map[int][]int
	stepsOf map[int][]int    // sites that loops do after a round, by function
	stepsAt map[[2]int][]def // when they did
	vague   map[int]bool     // those whose event can be that of another site
	got     string           // what the sources of the last expression give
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
const originDeep = 400        // pointers that lead to each other, in one go
const tooFar = "this is too far away"

// ending is where nothing leads on.
type ending struct {
	kind, why, name, value string
	call                   int
	file                   string
	line                   int
	what                   *thing // that came from outside
	maybe                  []valueSpot
}

func noOrigin(f string, a ...any) *ending {
	return &ending{kind: "unknown", call: -1, why: fmt.Sprintf(f, a...)}
}

func (t *Trace) origins() *origins {
	if t.Flow == nil {
		return nil
	}
	o := &origins{Trace: t, f: t.Flow, most: originWork, named: map[string][]int{}, ofVar: map[int][]int{}, ofClass: map[int][]int{}, calls: map[int][]int{}, rets: map[int][]int{}, nodes: map[int][]int{}, missing: map[int][][2]int{},
		defs: map[[2]int][]def{}, writes: map[int][]write{}, args: map[[2]int]from{}, argWhy: map[[2]int]*ending{}, roots: map[rootKey]home{}, appends: map[[3]int]grown{}, params: map[[2]int]int{}, at: map[valueSpot]int{}, of: map[int]valueSpot{}, tidied: map[string]string{}, counts: map[string]int{}, lates: map[int]late{}, goals: map[int][]goal{}, byThing: map[int]map[thing][]write{}, maybes: map[int][]valueSpot{}, lens: map[rootKey]int{}, hosts: map[int][]int{}, stepsOf: map[int][]int{}, stepsAt: map[[2]int][]def{}, vague: map[int]bool{}, started: make([]map[int][]int, len(t.Nodes)), tops: make([]int, len(t.Nodes))}
	if t.known == nil { // it was read from a file, which doesn't have what left a line early
		t.leave()
	}
	o.kids, _ = t.callTree()
	for i, s := range o.f.Sites {
		if s.Name != "" {
			k := siteKey(s.Fn, s.Line, s.Name)
			o.named[k] = append(o.named[k], i)
		}
		if s.Step > 0 {
			o.stepsOf[s.Fn] = append(o.stepsOf[s.Fn], i)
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
	for _, l := range o.stepsOf {
		for _, i := range l {
			s := o.f.Sites[i]
			o.vague[i] = slices.ContainsFunc(o.named[siteKey(s.Fn, s.Line, s.Name)], func(k int) bool { return k != i && !o.sooner(k, s) })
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
	var look func(fn, seg int, at [4]int, x *Ex)
	look = func(fn, seg int, at [4]int, x *Ex) {
		if x == nil {
			return
		}
		if k := o.f.Types[x.T].K; x.K == exMake || x.K == exOp && (k == "list" || k == "map") {
			o.makes = append(o.makes, making{fn, seg, x})
		}
		if x.K == exAppend {
			o.appends[[3]int{fn, x.At[0], x.At[1]}] = grown{x, at}
		}
		for _, y := range x.X {
			look(fn, seg, at, y)
		}
	}
	for _, c := range o.f.Calls {
		for _, x := range c.X {
			look(c.Fn, c.Seg, c.At, x)
		}
	}
	for _, r := range o.f.Rets {
		for _, x := range r.X {
			look(r.Fn, r.Seg, r.At, x)
		}
	}
	for _, s := range o.f.Sites {
		look(s.Fn, s.Seg, s.At, s.From)
		look(s.Fn, s.Seg, s.At, s.Next)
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

var tooMuchWork = "to follow it takes too much work"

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

// roundAt is what roundOf is, without going through the whole call.
func (o *origins) roundAt(node, line, q int) int {
	if l := o.loopOf(node, line); l >= 0 {
		k, _ := slices.BinarySearch(o.starts(node, o.Loops[l].Seg), q+1)
		return k
	}
	return 0
}

// roundHere is the same, but counts from the start of the round that the loop around that one was in, as the page does.
func (o *origins) roundHere(node, line, q int) int {
	var in []Loop
	for _, l := range o.Loops {
		if l.Fn == o.Nodes[node].Fn && line >= l.Line && line <= l.End {
			in = append(in, l)
		}
	}
	slices.SortStableFunc(in, func(a, b Loop) int { return a.Line - b.Line })
	from, k := 0, 0
	for _, l := range in {
		s := o.starts(node, l.Seg)
		i, _ := slices.BinarySearch(s, from)
		j, _ := slices.BinarySearch(s, q+1)
		if k = j - i; k <= 0 {
			return 0
		}
		from = s[j-1]
	}
	return k
}

// stepped tells whether an event came after a round of a loop, which does what site s is then. What the head did before the first
// round can be on the same line and have the same name, but no round began since the loop did.
func (o *origins) stepped(node int, s FlowSite, q int) bool {
	return o.began(node, o.Loops[s.Step-1].Seg, q) > o.began(node, s.Seg, q)
}

// sooner tells whether a site is surely done before all rounds of the loop that does step s, as what its head starts with is.
func (o *origins) sooner(site int, s FlowSite) bool {
	x := o.f.Sites[site]
	return x.Step == 0 && x.Loop == 0 && x.Seg == s.Seg && !before([2]int{s.At[0], s.At[1]}, [2]int{x.At[0], x.At[1]})
}

// taken lists each time that a loop did such a site, by the events that tell it. After its last round there is none if that
// left the loop. If the site is vague, some can be of another one.
func (o *origins) taken(node, site int) []def {
	k := [2]int{node, site}
	ds, ok := o.stepsAt[k]
	if ok {
		return ds
	}
	s, n := o.f.Sites[site], o.Nodes[node]
	if s.Name == "" {
		return nil
	}
	o.work += len(n.Vals) / 8
	for j, v := range n.Vals {
		if v.Line != s.Line {
			continue
		}
		if m := slices.Index(v.N, s.Name); m >= 0 && o.stepped(node, s, v.Q) {
			ds = append(ds, def{site: site, run: v.Q, line: s.At[2], col: s.At[3], q: v.Q, val: j, name: m})
		}
	}
	o.stepsAt[k] = ds
	return ds
}

// round says when at the latest a loop had done what comes after the round that started at run, and whether it is sure that it did:
// one that a break leaves doesn't.
func (o *origins) round(node int, s FlowSite, run int) (q int, sure bool) {
	n, l := o.Nodes[node], o.Loops[s.Step-1]
	in := o.Segs[l.Seg]
	q = n.To
	k, _ := slices.BinarySearchFunc(n.Segs, run+1, func(s [2]int, q int) int { return s[1] - q })
	for ; k < len(n.Segs); k++ {
		x := o.Segs[n.Segs[k][0]]
		if o.work++; n.Segs[k][0] == l.Seg || before(x.A, in.A) || x.A[0] > l.End {
			q, sure = n.Segs[k][1], n.Segs[k][0] == l.Seg
			break
		}
	}
	if at := o.next(node, s.Step, run); at > 0 && at < q {
		return at, true
	}
	return
}

// tells are the sites that a value of a call can be of.
func (o *origins) tells(node, val, name int) (is []int) {
	v := o.Nodes[node].Vals[val]
	all := o.named[siteKey(o.Nodes[node].Fn, v.Line, v.N[name])]
	for _, i := range all {
		if s := o.f.Sites[i]; s.Step > 0 && o.stepped(node, s, v.Q) {
			is = append(is, i)
		}
	}
	if is != nil { // what else has that name on that line can be the one, too, unless the loop was after it
		return append(is, slices.DeleteFunc(slices.Clone(all), func(i int) bool { return o.f.Sites[i].Step > 0 || o.sooner(i, o.f.Sites[is[0]]) })...)
	}
	return slices.DeleteFunc(slices.Clone(all), func(i int) bool { return o.f.Sites[i].Step > 0 })
}

// next is when a loop of a call, or any with 0, went on to its next round after event q, and last before it. Or it is 0.
func (o *origins) next(node, loop, q int) (at int) {
	for _, i := range o.stepsOf[o.Nodes[node].Fn] {
		if ds := o.taken(node, i); !o.vague[i] && (loop == 0 || o.f.Sites[i].Step == loop) {
			if k, _ := slices.BinarySearchFunc(ds, q+1, func(d def, q int) int { return d.q - q }); k < len(ds) && (at == 0 || ds[k].q < at) {
				at = ds[k].q
			}
		}
	}
	return
}

func (o *origins) last(node, loop, q int) (at int) {
	for _, i := range o.stepsOf[o.Nodes[node].Fn] {
		if ds := o.taken(node, i); !o.vague[i] && (loop == 0 || o.f.Sites[i].Step == loop) {
			if k, _ := slices.BinarySearchFunc(ds, q, func(d def, q int) int { return d.q - q }); k > 0 {
				at = max(at, ds[k-1].q)
			}
		}
	}
	return
}

// ended is when the segment that started at run was over at the latest: when another one started, a loop went on to its next
// round, or the call ended.
func (o *origins) ended(node, run int) int {
	ss, to := o.Nodes[node].Segs, o.Nodes[node].To
	if q := o.next(node, 0, run); q > 0 {
		to = q
	}
	k, _ := slices.BinarySearchFunc(ss, run+1, func(s [2]int, q int) int { return s[1] - q })
	for ; k < len(ss); k++ {
		if !o.Segs[ss[k][0]].Part && ss[k][1] > run {
			return min(to, ss[k][1])
		}
	}
	return to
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
	for k > 0 && o.Segs[n.Segs[k-1][0]].Part { // the statement can have read something before a part of it began
		k--
		o.work++
	}
	if k > 0 {
		m.own = max(m.own, n.Segs[k-1][1])
	}
	k, _ = slices.BinarySearchFunc(n.Vals, q, func(v Val, q int) int { return v.Q - q })
	if k > 0 {
		m.own = max(m.own, n.Vals[k-1].Q)
	}
	for _, i := range o.around(node) { // it went on after the body of the loop was left
		if h := o.Nodes[i]; h.At <= m.own && h.To > m.own && h.To <= q {
			m.lo = m.own
			return m
		}
	}
	ks := o.kids[node]
	k, _ = slices.BinarySearchFunc(ks, m.own, func(i, q int) int { return o.Nodes[i].At - q })
	for ; k < len(ks) && o.Nodes[ks[k]].At < q; k++ {
		if all || o.Nodes[ks[k]].Line >= at[0] || !o.plainly(node, ks[k]) {
			m.lo = o.Nodes[ks[k]].At - 1
			break
		}
	}
	return m
}

// amid is the moment of a statement that no event followed at once: some time in the segment that started at run. The lines
// of what else was logged in there make that shorter.
func (o *origins) amid(node, run int, at [4]int) moment {
	n := o.Nodes[node]
	m := moment{run: run, line: at[0], col: at[1], last: at[2], own: run, lo: run, q: o.ended(node, run)}
	if at[0] == at[2] && at[1] == at[3] { // such as what the head of a type switch gave: it was read before the segment began
		m.own = o.moment(node, 0, [4]int{}, run, false).own
	}
	k, _ := slices.BinarySearchFunc(n.Vals, run, func(v Val, q int) int { return v.Q - q })
	for ; k < len(n.Vals) && n.Vals[k].Q < m.q; k++ {
		if v := n.Vals[k]; v.Line < at[0] {
			m.own, m.lo = v.Q, v.Q
		} else if v.Line > at[2] {
			m.q = v.Q
		}
		o.work++
	}
	ks := o.kids[node]
	k, _ = slices.BinarySearchFunc(ks, run, func(i, q int) int { return o.Nodes[i].At - q })
	for ; k < len(ks) && o.Nodes[ks[k]].At < m.q; k++ {
		c := o.Nodes[ks[k]]
		if o.work++; c.Go || c.Bg || !o.plainly(node, ks[k]) {
			continue
		}
		sooner, later := c.Line < at[0], c.Line > at[2]
		if !sooner && !later && !c.beyond() { // on the same line, the places of the calls tell
			sooner, later = true, true
			for _, i := range o.calls[n.Fn] {
				if d := o.f.Calls[i]; c.Line >= d.At[0] && c.Line <= d.At[2] && o.can(d, c.Fn) {
					sooner = sooner && (d.At[2] < at[0] || d.At[2] == at[0] && d.At[3] <= at[1])
					later = later && (d.At[0] > at[2] || d.At[0] == at[2] && d.At[1] >= at[3])
				}
			}
		}
		if sooner && !later && !o.headed(node, ks[k]) {
			m.lo = max(m.lo, c.To)
		} else if later && !sooner {
			m.q = c.At
		}
	}
	m.lo = min(m.lo, m.q-1)
	return m
}

// headed tells whether a call can be one that the head of a loop made: after the round before, though it stands above that.
func (o *origins) headed(node, kid int) bool {
	l := o.Nodes[kid].Line
	return slices.ContainsFunc(o.calls[o.Nodes[node].Fn], func(i int) bool {
		c := o.f.Calls[i]
		o.work++
		return c.How == "head" && l >= c.At[0] && l <= c.At[2]
	})
}

// around are the calls whose rounds are those of a loop in this call: functions that such a loop goes over.
func (o *origins) around(node int) []int {
	l, ok := o.hosts[node]
	if !ok {
		n := o.Nodes[node]
		for _, i := range o.kids[node] {
			c := o.Nodes[i]
			k, _ := slices.BinarySearchFunc(n.Segs, c.At, func(s [2]int, q int) int { return s[1] - q })
			if o.work++; !c.Go && !c.Bg && k < len(n.Segs) && n.Segs[k][1] < c.To {
				l = append(l, i)
			}
		}
		o.hosts[node] = l
	}
	return l
}

// lately tells whether an event of a statement was only logged in a later segment than the one it is in, as for the head of
// an if. Then other code can have run before that.
func (o *origins) lately(node int, d def) bool {
	if o.f.Sites[d.site].Loop > 0 || d.q == 0 {
		return false
	}
	return o.ended(node, d.run) < d.q
}

// shaky tells whether what such an event says may be a later value: others can change that, and code stands in between that
// can have called them.
func (o *origins) shaky(node int, d def) bool {
	s := o.f.Sites[d.site]
	if s.To == nil && s.V >= 0 && !o.f.Vars[s.V].Box || !o.lately(node, d) {
		return false
	}
	n, to := o.Nodes[node], [2]int{1 << 30, 0}
	k, _ := slices.BinarySearchFunc(n.Segs, d.q, func(s [2]int, q int) int { return s[1] - q })
	for ; k > 0; k-- {
		if g := o.Segs[n.Segs[k-1][0]]; !g.Part {
			to = g.A
			break
		}
	}
	return slices.ContainsFunc(o.calls[n.Fn], func(i int) bool {
		a := o.f.Calls[i].At
		o.work++
		return !before([2]int{a[0], a[1]}, [2]int{s.At[2], s.At[3]}) && before([2]int{a[0], a[1]}, to)
	})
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
		if s.Step > 0 {
			ds = append(ds, o.taken(node, i)...)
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
			o.work += len(n.Vals) / 8
			for j, e := range n.Vals {
				if e.Line != s.Line {
					continue
				}
				if m := slices.Index(e.N, s.Name); m >= 0 {
					run := o.began(node, seg, e.Q)
					if d, ok := at[run]; ok && d.val < 0 {
						if d.q, d.val, d.name = e.Q, j, m; o.shaky(node, d) {
							d.q, d.val, d.name = 0, -1, 0
						}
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

// before are the assignments of a variable before a moment, the last one at the end.
func (o *origins) before(node, v int, at moment) []def {
	ds := o.defined(node, v)
	k, _ := slices.BinarySearchFunc(ds, at, func(d def, m moment) int {
		return slices.Compare([]int{d.run, d.line, d.col}, []int{m.run, m.line, m.col})
	})
	o.work++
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
	if s.Step > 0 {
		q := d.run
		if d.q == 0 {
			q, _ = o.round(node, s, d.run)
		}
		return from{node: node, ex: s.From, at: o.turn(node, q, s.At)}
	}
	if s.Loop == 0 {
		if d.q == 0 || o.lately(node, d) {
			return from{node: node, ex: s.From, at: o.amid(node, d.run, s.At)}
		}
		return from{node: node, ex: s.From, at: o.moment(node, d.run, s.At, d.q, false)}
	}
	head, seg := o.began(node, s.Seg, d.run-1), o.Loops[s.Loop-1].Seg
	rounds := o.starts(node, seg)
	a, _ := slices.BinarySearch(rounds, head+1)
	b, _ := slices.BinarySearch(rounds, d.run+1)
	round := b - a
	if s.Next == nil || round == 1 || sameEx(s.Next, s.From) { // what a range goes over was looked at before the first round
		m := o.amid(node, head, s.At)
		m.round, m.now = round, d.run
		return from{node: node, ex: s.From, at: m}
	}
	if q := o.last(node, s.Loop, d.run); q > rounds[b-2] && (s.Next.K != exVar || s.Next.V != s.V) {
		return from{node: node, ex: s.Next, at: o.turn(node, q, s.Next.At)} // what the same step did to others came after it had read them
	}
	return from{node: node, ex: s.Next, at: o.moment(node, d.run, [4]int{}, d.run, true)}
}

// turn is the moment when a loop read what it needs for its next round, which event q told then. All of the round before was
// over, but not the calls of the head itself.
func (o *origins) turn(node, q int, at [4]int) moment {
	m := o.moment(node, q, at, q, true)
	for _, i := range o.around(node) {
		if h := o.Nodes[i]; h.At <= m.own && h.To > m.own && h.To <= q {
			return m
		}
	}
	m.lo = q - 1
	ks := o.kids[node]
	k, _ := slices.BinarySearchFunc(ks, m.own, func(i, q int) int { return o.Nodes[i].At - q })
	for ; k < len(ks) && o.Nodes[ks[k]].At < q; k++ {
		if o.work++; o.headed(node, ks[k]) || !o.plainly(node, ks[k]) {
			m.lo = o.Nodes[ks[k]].At - 1
			break
		}
	}
	return m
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

// late has the calls that a call deferred, by the call that was made of each: the one in the source, and when its segment
// started. They run in the opposite order, after all others. That is only sure if none can be missing.
type late struct {
	all  [][2]int
	of   map[int][2]int
	sure bool
}

func (o *origins) later(node int) late {
	if l, ok := o.lates[node]; ok {
		return l
	}
	n := o.Nodes[node]
	l := late{of: map[int][2]int{}, sure: !n.Open && !n.Dropped}
	for _, i := range o.calls[n.Fn] {
		c := o.f.Calls[i]
		if o.work++; c.How != "defer" || c.To == -2 {
			continue
		}
		for _, run := range o.starts(node, c.Seg) {
			l.all = append(l.all, [2]int{i, run})
			l.sure = l.sure && c.To >= 0 && len(n.left[run]) == 0 && !o.misses(c.To, n.From, n.To)
		}
	}
	slices.SortStableFunc(l.all, func(a, b [2]int) int {
		x, y := o.f.Calls[a[0]].At, o.f.Calls[b[0]].At
		return slices.Compare([]int{a[1], x[0], x[1]}, []int{b[1], y[0], y[1]})
	})
	at := len(o.kids[node]) - 1
	for k := 0; k < len(l.all) && l.sure; at-- {
		if at < 0 {
			l.sure = false
			break
		}
		kid := o.kids[node][at]
		if m := o.Nodes[kid]; !m.Go && !m.Bg && !m.beyond() {
			l.sure = o.can(o.f.Calls[l.all[k][0]], m.Fn)
			l.of[kid] = l.all[k]
			k++
		}
	}
	o.work += len(l.all)
	o.lates[node] = l
	return l
}

// deferred tells whether a call was made by a defer: yes, no or maybe. Then call is that in the source, and run when its
// segment started, if that is known.
func (o *origins) deferred(node, kid int) (is string, call, run int) {
	l, n := o.later(node), o.Nodes[kid]
	if n.beyond() || n.Go || n.Bg || len(l.all) == 0 {
		return "no", 0, 0
	}
	if l.sure {
		if x, ok := l.of[kid]; ok {
			return "yes", x[0], x[1]
		}
		return "no", 0, 0
	}
	is, runs := "no", 0
	for _, x := range l.all {
		if o.work++; x[1] <= n.At && o.can(o.f.Calls[x[0]], n.Fn) {
			if is, call, run = "maybe", x[0], x[1]; o.f.Calls[call].To == n.Fn && o.Fns[n.Fn].Lit { // nothing else can call it
				is = "yes"
			}
			runs++
		}
	}
	if runs > 1 {
		is = "maybe"
	}
	return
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
		if o.work++; !n.Go && !n.Bg && !n.beyond() && n.Line >= from && n.Line <= to && slices.ContainsFunc(group, func(i int) bool { return o.can(o.f.Calls[i], n.Fn) }) {
			ks = append(ks, all[k])
		}
	}
	for i := len(ks) - 1; i >= 0; i-- {
		switch is, _, _ := o.deferred(node, ks[i]); is {
		case "yes":
			ks = slices.Delete(ks, i, i+1)
		case "maybe":
			return -1, noOrigin("a deferred call of %s could be this one", o.name(ks[i]))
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
	if o.redo != nil || o.work > o.most {
		return x, s
	}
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
		in := [4]int{c.In[0], 0, c.In[1], 1 << 30}
		m := moment{}
		if c.How == "go" || c.How == "defer" { // the arguments were read then, and the call came later
			m = o.amid(n.Up, run, in)
		} else {
			m = o.moment(n.Up, run, in, n.At, false)
		}
		m.line, m.col = c.At[0], c.At[1]
		p := pos
		if o.f.Fns[n.Fn].Recv && !c.Recv {
			p--
		}
		if p < 0 {
			h := o.root(from{node: n.Up, ex: c.Fun, at: m})
			if h.kind != "made" || h.by.ex.K != exFunc || h.by.ex.V != n.Fn || len(h.by.ex.X) == 0 {
				why = noOrigin("it was called through a value that holds the receiver")
				return
			}
			x := h.by
			x.ex, x.path = h.by.ex.X[0], nil
			hits = append(hits, x)
			return
		} else if p >= len(c.X) {
			why = noOrigin("the call has no such argument")
		}
		hits = append(hits, from{})
		if why == nil && c.How == "head" { // after all that the round before did
			if o.turns(c.X[p]) {
				why = noOrigin("the head of a loop called it with what each round changes")
				return
			} else if makes(c.X[p]) { // the step finds it at another moment, and would take it for another one
				why = noOrigin("the head of a loop called it with something that it made")
				return
			}
			hits[len(hits)-1] = from{node: n.Up, ex: c.X[p], at: moment{run: run, line: 1 << 30, last: 1 << 30, own: run, lo: m.lo, q: n.At}}
		} else if why == nil {
			hits[len(hits)-1] = from{node: n.Up, ex: c.X[p], at: m}
		}
		if h := &hits[len(hits)-1]; why == nil && p == 0 && c.Name != "" {
			*h, why = o.receiver(*h, n.Fn)
		}
	}
	late, call, ran := o.deferred(n.Up, node)
	switch late {
	case "maybe":
		return from{}, noOrigin("several deferred calls could be this one")
	case "yes":
		take(call, ran)
	}
	for _, i := range o.calls[up.Fn] {
		c := o.f.Calls[i]
		if late == "yes" {
			break
		}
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
			run = max(run, o.last(n.Up, 0, n.At))
			if q := o.next(n.Up, 0, n.At); q > 0 {
				end = min(end, q)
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
	if why != nil {
		return from{}, why
	}
	if len(hits) != 1 {
		return from{}, noOrigin("nothing tells which call on line %d it was", n.Line)
	}
	return hits[0], nil
}

// receiver is what a method was called on through an interface: what that holds, or what the pointer in it leads to.
func (o *origins) receiver(x from, fn int) (from, *ending) {
	f := o.f.Fns[fn]
	t, ok := o.dynamic(x)
	switch typ := o.f.Types[t]; {
	case !ok && f.Ptr && !f.Part:
		return x, nil
	case !ok:
		return x, noOrigin("nothing tells what the interface held that it was called through")
	case f.Of > 0 && typ.K == "ptr" && o.f.Types[typ.El].Named == f.Of:
		if !f.Ptr {
			x.ex = &Ex{K: exStar, At: x.ex.At, T: typ.El, X: []*Ex{x.ex}}
		}
		return x, nil
	case f.Of > 0 && typ.Named == f.Of && !f.Ptr:
		return x, nil
	}
	return x, noOrigin("the interface that it was called through held something that has the receiver in it")
}

// dynamic is the type of what an interface held.
func (o *origins) dynamic(x from) (int, bool) {
	for !o.spent(1) && o.redo == nil {
		if x.ex.T == 0 {
			return 0, false
		} else if len(x.path) == 0 && !o.f.Types[x.ex.T].Any {
			return x.ex.T, true
		} else if x.ex.K == exMake && len(x.path) > 0 {
			y, s := o.part(x)
			if s != nil {
				return 0, false
			}
			x = y
			continue
		}
		y, _, s := o.copied(x)
		if s != nil {
			return 0, false
		}
		x = y
	}
	return 0, false
}

// turns tells whether an expression reads a variable of a loop, which changes between the rounds, where no event is.
func (o *origins) turns(e *Ex) bool {
	return e.K == exVar && slices.ContainsFunc(o.ofVar[e.V], func(i int) bool { return o.f.Sites[i].Loop > 0 || o.f.Sites[i].Late }) || slices.ContainsFunc(e.X, o.turns)
}

// makes tells whether an expression makes something that has a place of its own.
func makes(e *Ex) bool {
	return e.K == exMake || e.K == exAppend || e.K == exLib || slices.ContainsFunc(e.X, makes)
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
		if len(rs) == 0 && o.Segs[s[0]].Part {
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
		if x.array() && strings.HasPrefix(p, "[") {
			t = x.El
			continue
		}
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
		if x := o.f.Types[t]; x.K == "struct" || x.array() || len(path) == 0 {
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
			if !x.array() {
				return map[int]bool{0: true}
			}
			c, t = x.In, x.El
		}
		out[c] = true
		if o.f.Types[t].K == "struct" || o.f.Types[t].array() || i == len(path)-1 && slices.Contains(o.f.Alias, c) {
			out[o.f.Types[t].Cell] = true
		}
	}
	if o.f.Types[t].K == "struct" || o.f.Types[t].array() { // all of it is asked for
		for _, c := range o.f.under(t) {
			out[c] = true
		}
	}
	return out
}

// overlaps adds the classes of what can have a place of a type in itself, for something that comes from outside: the test can
// have given a pointer to a field, or to an element, that the code knows as such.
func (o *origins) overlaps(t int, cs map[int]bool) {
	if o.holders == nil {
		o.holders = map[int][]int{}
	}
	cell := o.f.Types[t].Cell
	l, ok := o.holders[cell]
	if !ok {
		in, out := map[int]bool{}, map[int]bool{} // the types that have it in themselves, by their cells
		for in[cell] = true; ; {
			n := len(in)
			for _, x := range o.f.Types {
				for _, f := range x.F {
					if in[o.f.Types[f.T].Cell] {
						out[f.C], in[x.Cell] = true, true
					}
				}
				if x.In > 0 && in[o.f.Types[x.El].Cell] {
					if out[x.In] = true; x.array() {
						in[x.Cell] = true
					}
				}
			}
			if o.work += len(o.f.Types); len(in) == n {
				break
			}
		}
		for c := range in {
			out[c] = true
		}
		delete(out, 0)
		l = slices.Sorted(maps.Keys(out))
		o.holders[cell] = l
	}
	if k := o.f.Types[t].K; k != "list" && k != "map" { // those are no place in another one
		for _, c := range l {
			cs[c] = true
		}
	}
}

// parted adds the classes of pointers to a part of a place, which only a test may have made.
func (o *origins) parted(t int, path []string, cs map[int]bool) {
	for i, p := range path {
		x := o.f.Types[t]
		switch {
		case x.K == "struct":
			k := slices.IndexFunc(x.F, func(f FlowField) bool { return "."+f.N == p })
			if k < 0 {
				return
			}
			t = x.F[k].T
		case x.K == "map" && i == 0: // nobody has a pointer to what is in a map
			return
		case x.K == "list" && i == 0, x.array():
			t = x.El
		default:
			return
		}
		if c := o.f.Types[t].Cell; c > 0 {
			cs[c] = true
		}
	}
	for _, c := range o.f.under(t) {
		if c > 0 {
			cs[c] = true
		}
	}
}

// ---- what a pointer leads to

func (o *origins) none(f string, a ...any) home {
	return home{thing: thing{kind: "none"}, why: fmt.Sprintf(f, a...)}
}

// owner finds the call of the function around an inner one that has a variable of it, and when the inner one was made there.
// If only the call is known, the moment is empty.
func (o *origins) owner(node, fn int) (int, moment, *ending) {
	at := moment{}
	for node >= 0 && o.Nodes[node].Fn != fn {
		up, m, ok := o.maker(node)
		if !ok {
			if ns := o.nodes[fn]; len(ns) == 1 && o.missing[fn] == nil { // there is no other
				return ns[0], moment{}, nil
			}
			return 0, at, noOrigin("nothing tells which call of %s made this function", o.fname(o.Fns[fn]))
		}
		node, at = up, m
	}
	return node, at, nil
}

// maker is where and when the function of a call was made, if it is an inner one.
func (o *origins) maker(node int) (int, moment, bool) {
	n := o.Nodes[node]
	if n.Up < 0 {
		return 0, moment{}, false
	}
	then := func(c FlowCall, run int) moment { // a defer or go is done with that at once, and the call comes later
		return o.amid(n.Up, run, c.At)
	}
	is, call, run := o.deferred(n.Up, node)
	if is == "maybe" {
		return 0, moment{}, false
	} else if is == "yes" {
		c := o.f.Calls[call]
		if c.To == n.Fn && o.Fns[n.Fn].Lit {
			return n.Up, then(c, run), true
		}
		return 0, moment{}, false
	}
	up, found, at := 0, 0, moment{}
	for _, i := range o.calls[o.Nodes[n.Up].Fn] {
		c := o.f.Calls[i]
		if o.work++; n.Line < c.At[0] || n.Line > c.At[2] || c.How == "defer" {
			continue
		}
		run := o.began(n.Up, c.Seg, n.At)
		if run < 0 {
			continue
		}
		if c.To == n.Fn && !n.beyond() {
			up, at = n.Up, o.moment(n.Up, run, c.At, n.At, false)
			if found++; c.How == "go" {
				at = then(c, run)
			}
		} else if n.beyond() && slices.ContainsFunc(c.X, func(x *Ex) bool { return x.K == exFunc && x.V == n.Fn }) {
			// The other code can have kept it, and call it when this line runs again.
			if up, at = n.Up, then(c, run); c.Now || len(o.nodes[o.Nodes[n.Up].Fn]) == 1 && o.missing[o.Nodes[n.Up].Fn] == nil && o.starts(n.Up, c.Seg)[0] == run {
				found++
			} else {
				return 0, moment{}, false
			}
		} else if c.Fun != nil && c.To < 0 && !n.beyond() {
			if k, _ := o.made(n.Up, i, run, o.again(n.Up, c.Seg, run)); k == node {
				if h := o.root(from{node: n.Up, ex: c.Fun, at: o.moment(n.Up, run, c.At, n.At, false)}); h.kind == "made" && h.by.ex.K == exFunc && h.by.ex.V == n.Fn {
					up, at = h.by.node, h.by.at
					found++
				}
			}
		}
	}
	return up, at, found == 1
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
	ds, d, found := o.defined(node, v), def{}, 0
	if at != (moment{}) {
		ds = o.before(node, v, at)
	}
	for i := len(ds) - 1; i >= 0 && (found == 0 || at == (moment{}) && found == 1); i-- {
		if o.work++; o.f.Sites[ds[i].site].Decl {
			d = ds[i]
			found++
		}
	}
	if found != 1 {
		return o.none("nothing tells which %s it is", x.N)
	}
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
		if o.f.Types[e.X[0].T].array() {
			if base, path, behind, why = o.place(in); why == nil {
				path = append(slices.Clone(path), i)
			}
			return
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
		return o.text(x.node, x.file, e.At), true
	case exRound:
		return strconv.Itoa(x.at.round - 1), x.at.round > 0
	case exVar:
		v := o.f.Vars[e.V]
		if x.node < 0 || v.Fn != o.Nodes[x.node].Fn || v.Box || v.Why != "" {
			return "", false
		}
		ds := o.before(x.node, e.V, x.at)
		if len(ds) == 0 && v.P > 0 && v.P <= len(o.Nodes[x.node].In) {
			return o.tidy(o.Nodes[x.node].In[v.P-1]), true
		}
		if k := len(ds) - 1; k >= 0 && ds[k].val >= 0 && o.f.Sites[ds[k].site].To == nil {
			return o.tidy(o.Nodes[x.node].Vals[ds[k].val].V[ds[k].name]), true
		}
	case exField:
		if o.f.Types[e.X[0].T].K == "struct" {
			in := x
			in.ex = e.X[0]
			if v, ok := o.valueOf(in); ok {
				return field(v, "."+e.N)
			}
		}
	case exOp:
		if e.N == "len" && len(e.X) == 1 {
			in := x
			if in.ex = e.X[0]; o.f.Types[in.ex.T].K != "list" {
				return "", false
			}
			n, ok := o.length(in)
			return strconv.Itoa(n), ok
		}
		if e.N != "" && len(e.X) == 2 {
			return o.reckon(x)
		}
	case exCall:
		if k, s := o.called(x); s == nil && e.R < len(o.Nodes[k].Out) {
			return o.tidy(o.Nodes[k].Out[e.R]), true
		}
	}
	return "", false
}

// reckon works out a sum or the like, such as in l[len(l)-1].
func (o *origins) reckon(x from) (string, bool) {
	var n [2]int
	for i, e := range x.ex.X {
		in := x
		in.ex, in.path = e, nil
		v, ok := o.valueOf(in)
		k, err := strconv.Atoi(v)
		if !ok || err != nil || k > 1<<30 || k < -1<<30 {
			return "", false
		}
		n[i] = k
	}
	switch a, b := n[0], n[1]; x.ex.N {
	case "+":
		return strconv.Itoa(a + b), true
	case "-":
		return strconv.Itoa(a - b), true
	case "*":
		return strconv.Itoa(a * b), true
	case "/":
		if b != 0 {
			return strconv.Itoa(a / b), true
		}
	case "%":
		if b != 0 {
			return strconv.Itoa(a % b), true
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
	k := keyOf(x)
	if h, ok := o.roots[k]; ok {
		return h
	}
	if o.redo == nil && o.deep >= originDeep { // ask starts again from there
		o.redo = &x
	}
	if o.redo != nil {
		return o.none(tooFar)
	}
	o.deep++
	h := o.follow(x)
	if o.deep--; o.redo == nil && o.work <= o.most { // what was given up isn't an answer
		o.roots[k] = h
	}
	return h
}

func keyOf(x from) rootKey { return rootKey{x.node, x.ex, x.at, strings.Join(x.path, "")} }

// settle works out what was too far away, so the way to it is short the next time. An answer doesn't depend on what else
// was asked before.
func (o *origins) settle() {
	todo, seen := []from{*o.redo}, map[rootKey]bool{keyOf(*o.redo): true}
	for len(todo) > 0 && !o.spent(1) {
		o.redo, o.deep = nil, 0
		if o.root(todo[len(todo)-1]); o.redo == nil {
			todo = todo[:len(todo)-1]
			continue
		}
		if k := keyOf(*o.redo); seen[k] {
			o.roots[k] = o.none("it leads back to itself")
		} else {
			seen[k] = true
			todo = append(todo, *o.redo)
		}
	}
	o.redo, o.deep = nil, 0
}

// copied goes back by one copy, to the expression that the value of x was copied from. If the way ends there, at is what the
// end is about.
func (o *origins) copied(x from) (y, at from, _ *ending) {
	e := x.ex
	one := func(at from, hits []hit, s *ending) (from, from, *ending) {
		switch {
		case s != nil:
			return x, at, s
		case len(hits) != 1:
			return x, at, noOrigin("it is made of several")
		case hits[0].stop != nil:
			return x, at, hits[0].stop
		}
		return hits[0].from, at, nil
	}
	switch e.K {
	case exField, exElem, exStar: // it is itself in a place
		hits, s := o.load(x, x.path, x.at)
		return one(x, hits, s)
	case exCast: // if it was empty, nothing was read or written behind it
		x.ex = e.X[0]
		return x, x, nil
	case exVar:
		v := o.f.Vars[e.V]
		if v.Why != "" {
			return x, x, noOrigin("%s: %s", v.N, v.Why)
		}
		if v.Fixed != nil {
			return from{node: -1, file: v.File, ex: v.Fixed, path: x.path}, x, nil
		}
		if v.Box {
			hits, s := o.load(x, x.path, x.at)
			return one(x, hits, s)
		}
		node, at := x.node, x.at
		if v.Fn != o.Nodes[node].Fn {
			a, m, s := o.captured(node, e.V)
			if s != nil {
				return x, x, s
			}
			node, at = a, m
		}
		hits, s := o.assigned(node, e.V, at, x.path)
		return one(from{node: node, ex: e, path: x.path}, hits, s)
	case exCall:
		k, s := o.called(x)
		if s == nil {
			if y, s = o.returned(k, e.R); s == nil {
				y.path = x.path
				return y, y, nil
			}
		}
		return x, x, s
	case exLib:
		return x, x, &ending{kind: "outside", call: -1, name: e.N}
	case exNone:
		return x, x, noOrigin("%s", e.N)
	}
	return x, x, noOrigin("it is a part of another list, or was worked out")
}

func (o *origins) follow(x from) (h home) {
	typ, first := 0, x
	for !o.spent(1) {
		e := x.ex
		if len(x.path) == 0 && typ == 0 && o.f.Types[e.T].K != "" {
			typ = e.T
		}
		if x.ex != first.ex || x.at != first.at {
			if h, ok := o.roots[keyOf(x)]; ok {
				return h
			}
		}
		switch e.K {
		case exField, exElem, exStar, exVar, exCall, exCast:
			y, at, s := o.copied(x)
			if s != nil {
				return o.stop(at, s, typ)
			}
			x = y
			continue
		}
		if len(x.path) > 0 && e.K != exMake {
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
		case exOp:
			if a := o.f.Types[e.X[0].T]; len(e.X) == 1 && o.f.Types[e.T].K == "list" && a.K == "" && !a.array() && !a.Any && !a.Refs { // []byte(text)
				return home{thing: thing{kind: "made", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: e.T, born: max(x.at.run, 0)}
			}
		case exLit, exZero:
			return home{thing: thing{kind: "made", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: x, typ: typ, born: max(x.at.run, 0)}
		case exAppend:
			in := x
			in.ex = e.X[0]
			h := o.root(in)
			h.last, h.app = chain{x.node, x.at.run, e.At[0], e.At[1]}, x
			return h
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
		case exLib:
			return home{thing: thing{kind: "lib", node: x.node, ex: e.At, run: x.at.run, line: x.at.line, col: x.at.col, new: e.P}, by: x, typ: typ, born: max(x.at.run, 0)}
		case exNone:
			return o.none("%s", e.N)
		}
		return o.none("it is a part of another list, or was worked out")
	}
	return o.none("%s", tooMuchWork)
}

// stop is the home of what comes from outside: the same parameter of the same call from outside is the same thing.
func (o *origins) stop(x from, s *ending, typ int) home {
	if s.kind == "zero" && x.ex != nil { // an empty list or map, or no pointer at all
		return home{thing: thing{kind: "made", sub: strings.Join(x.path, ""), node: x.node, ex: x.ex.At, run: x.at.run, line: x.at.line, col: x.at.col}, by: from{node: x.node, ex: &Ex{K: exZero, At: x.ex.At, T: typ}, at: x.at}, typ: typ, born: max(x.at.run, 0)}
	}
	if s.kind != "outside" && s.what == nil || x.ex == nil {
		return o.none("%s", s.why)
	}
	if s.what != nil {
		born := o.Nodes[o.tops[x.node]].From
		if s.what.kind == "lib" {
			born = max(s.what.run, 0)
		}
		return home{thing: *s.what, by: x, typ: typ, born: born, why: s.name}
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
	var done [][]string
	for ds := o.before(node, v, at); len(ds) > 0; ds = ds[:len(ds)-1] {
		o.work++
		d := ds[len(ds)-1]
		s := o.f.Sites[d.site]
		if is := o.named[siteKey(s.Fn, s.Line, s.Name)]; s.Name != "" && len(is) > 1 && (d.val < 0 || len(o.tells(node, d.val, d.name)) > 1) {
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
		case slices.ContainsFunc(done, func(p []string) bool { return prefix(p, to) }): // it was changed again
		case hasAny(to) && !prefix(path, to[:slices.Index(to, "[?]")]) && !prefix(to[:slices.Index(to, "[?]")], path):
		case hasAny(to):
			return nil, noOrigin("an element of %s was changed at line %d, and nothing tells which", x.N, s.At[0])
		case prefix(to, path):
			sp := o.spotOf(node, d, path[len(to):])
			src.path = path[len(to):]
			return append(hits, hit{from: src, spot: &sp}), nil
		case prefix(path, to):
			sp := o.spotOf(node, d, nil)
			hits, done = append(hits, hit{from: src, spot: &sp}), append(done, to)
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
	if hasAny(p) {
		return x, noOrigin("nothing tells which element it is")
	}
	if e.K == exNone {
		return x, noOrigin("%s", e.N)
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
		if s.Step > 0 {
			ds := o.taken(node, i)
			for _, d := range ds {
				ws = append(ws, write{site: i, node: node, lo: d.q, hi: d.q, def: d})
			}
			if s.Name != "" && !s.Some && n.Panic == 0 && !n.Open && len(n.Stops) == 0 {
				continue
			}
			for _, run := range o.starts(node, o.Loops[s.Step-1].Seg) {
				q, sure := o.round(node, s, run)
				lacks := s.Some && (o.vague[i] || !slices.ContainsFunc(ds, func(d def) bool { return d.q > run && d.q <= q }))
				o.work += len(ds)
				if s.Name == "" || !sure || lacks { // one with an event can have done a part of it when it failed
					ws = append(ws, write{site: i, node: node, lo: run, hi: q, may: !sure, def: def{site: i, run: run, line: s.At[2], col: s.At[3], val: -1}})
				}
			}
			continue
		}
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
					if o.work++; c.Line <= s.At[2] && o.headed(node, ks[k]) {
						continue
					} else if c.Line < s.At[0] && !c.Go {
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

// when says whether a write was before a moment of a call, after it, or that nobody knows. The recorder logs an event after
// what it tells and before what follows, with a lock. So if the event after a write is before one that another thread logged
// before it read, the write was over when that was read: the lock orders the two. If no event is between them, as when a
// thread waits and then reads at once, nobody knows. That is about the events before and after the read, which the moment
// has, and never about the event that tells what was read: that can be a late one.
func (o *origins) when(w write, node int, at moment) string {
	s := o.f.Sites[w.site]
	if o.Nodes[w.node].G != o.Nodes[node].G {
		if w.hi < at.own || w.hi == at.own && w.def.q > 0 { // the event after a write that has none can come later
			return "before"
		} else if w.def.run >= at.q {
			return "after"
		}
		return "task"
	}
	sooner := s.At[2] < at.line || s.At[2] == at.line && s.At[3] <= at.col
	if w.node == node && w.def.run == at.run && at.line > 0 && !s.Late && s.Loop == 0 && w.def.q == 0 { // no event is in between, so the source tells
		later := s.At[0] > at.line || s.At[0] == at.line && s.At[1] >= at.col
		switch {
		case sooner:
			return "before"
		case s.At[0] > at.last, later && s.Wild == "", !later && s.From != nil: // an assignment comes after what it reads
			return "after"
		}
		return "between"
	}
	switch {
	case w.hi <= at.lo:
		return "before"
	case w.lo >= at.q:
		return "after"
	case w.node == node && w.def.run == at.run && at.line > 0 && !s.Late && s.Loop == 0:
		if sooner {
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
		if x.ex.K == exElem && x.ex.X[1].K == exRound && !o.f.Types[x.ex.X[0].T].array() { // but an array was copied
			at = moment{own: o.moment(x.node, 0, [4]int{}, at.now, false).own, lo: at.now - 1, q: at.now}
		}
		base.at.round, base.at.now = 0, 0
	}
	if base.ex.K == exVar && o.f.Vars[base.ex.V].Fixed != nil {
		v := o.f.Vars[base.ex.V]
		y, s := from{node: -1, file: v.File, ex: v.Fixed, path: path}, (*ending)(nil)
		for len(y.path) > 0 && y.ex.K != exVar {
			if y, s = o.part(y); s != nil {
				if s.kind == "unknown" { // which is about the place that reads it
					return nil, s
				}
				s.file, s.call = v.File, -1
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
	if hasAny(path) {
		return nil, noOrigin("nothing tells which element it is")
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
func (o *origins) held(h home, path []string, node int, at moment) ([]hit, *ending) {
	if o.over == 0 {
		for _, n := range o.Nodes {
			o.over = max(o.over, n.To+1)
		}
	}
	// It was mostly written not long before, so that is looked through first, and all of the past only if it has to be.
	for back := 64; ; back *= 16 {
		if hits, s, more := o.since(h, path, node, at, min(at.q, o.over)-back); !more {
			return hits, s
		}
	}
}

// since is held, if the writes after event past are enough to know. Otherwise more is true.
func (o *origins) since(h home, path []string, node int, at moment, past int) (hits []hit, _ *ending, more bool) {
	if slices.Contains(path, "[?]") {
		return nil, noOrigin("nothing tells which element it is"), false
	}
	if h.kind == "made" && h.by.ex.K == exLit {
		return nil, noOrigin("there is nothing behind it"), false
	}
	t := h.typ
	if h.kind == "given" || h.kind == "lib" {
		if o.f.Types[t].K == "ptr" {
			t = o.f.Types[t].El
		}
	}
	if x := o.f.Types[t]; x.K == "" && !x.array() && len(path) > 0 {
		return nil, noOrigin("its type is only known when it runs"), false
	}
	// A list or a map is a place of its own. The path in it goes on until the next pointer.
	own, rest := path, []string(nil)
	if k := o.f.Types[t].K; k == "list" || k == "map" {
		in, r, _, ok := o.split(o.f.Types[t].El, path[min(1, len(path)):])
		if own, rest = path[:min(1, len(path))+len(in)], r; !ok {
			return nil, noOrigin("its type is only known when it runs"), false
		}
	} else {
		in, r, _, ok := o.split(t, path)
		if own, rest = in, r; !ok {
			return nil, noOrigin("its type is only known when it runs"), false
		}
	}
	if len(rest) > 0 { // what is there is a pointer itself
		hs, s := o.held(h, own, node, at)
		if s != nil {
			return nil, s, false
		}
		if len(hs) != 1 || hs[0].stop != nil {
			return nil, noOrigin("nothing tells what %s leads to", strings.Join(own, "")), false
		}
		hits, s := o.behind(hs[0].from, rest, moment{lo: at.lo, q: at.q, own: at.own, run: at.run, line: at.line, col: at.col, last: at.last})
		return hits, s, false
	}
	if h.node < 0 { // a package variable has it, and nothing changes that or what is in it: see goFlow.fixed
		if h.kind != "made" {
			return nil, noOrigin("it is a part of something that was there before the test"), false
		}
		if len(own) > 0 && (own[0] == everyKey || own[0] == everyElem) {
			return nil, nil, false
		}
		x := h.by
		x.path = own
		x, s := o.part(x)
		if s != nil && s.kind == "unknown" {
			return nil, s, false
		}
		return []hit{{from: x, stop: s}}, nil, false
	}
	if h.kind != "given" && (node < 0 || o.tops[h.node] != o.tops[node]) {
		return nil, noOrigin("it was made in another call from outside, and what happened to it in between isn't recorded"), false
	}
	keys := len(own) > 0 && own[0] == everyKey
	whole := keys || len(own) > 0 && own[0] == everyElem
	what := strings.Join(own, "")
	if whole {
		what = "what is in it"
	} else if h.kind == "box" {
		what = o.f.Vars[h.v].N + what
	} else if what == "" {
		what = "it"
	}
	cs := o.touched(t, own)
	if !whole {
		if (h.kind == "given" || h.kind == "lib") && !h.new {
			o.overlaps(t, cs)
		}
	}
	for c := range cs {
		if c == 0 || slices.Contains(o.f.Always, c) || slices.Contains(o.f.Always, 0) {
			return nil, noOrigin("code that isn't recorded can change %s%s", what, o.unseen(h, own, cs, node, at)), false
		}
	}
	sites := map[int]bool{}
	for _, c := range append(slices.Collect(maps.Keys(cs)), 0) {
		for _, i := range o.ofClass[c] {
			sites[i] = true
		}
	}
	if parts := map[int]bool{}; !whole {
		o.parted(t, own, parts)
		for c := range parts {
			for _, i := range o.ofClass[c] {
				if s := o.f.Sites[i]; h.kind == "given" || h.kind == "lib" || s.Wild == "" && s.To != nil && s.To.K == exStar {
					sites[i] = true
				}
			}
		}
	}
	for i := range sites { // which appends share a list is only known from all of them
		if whole || o.f.Sites[i].Wild == "append" {
			past = 0
		}
	}
	past = max(past, h.born)
	apart := past > 0 && at.q-past > 1000 && (h.kind == "made" || h.kind == "box") // of many writes, most went elsewhere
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
		all, found := []write(nil), false
		if apart && !runs {
			all, found = o.writesTo(i, h.thing)
			if whole && len(all) > 40*manyWrites { // each time that it is handed on asks for all of them
				return noOrigin("it was changed more than %d times, which are too many to follow", 40*manyWrites)
			}
			all = slices.DeleteFunc(all, func(w write) bool { return w.def.run >= at.q })
		}
		if !found {
			all = o.during(i, past, at.q)
		}
		if o.spent(len(all)) {
			return noOrigin("%s", tooMuchWork)
		}
		for _, w := range all {
			if w.hi < past {
				continue
			}
			ws = append(ws, one{w, runs})
		}
		return nil
	}
	for _, i := range slices.Sorted(maps.Keys(sites)) {
		if s := add(i, false); s != nil {
			return nil, s, false
		}
	}
	for _, i := range o.runs {
		if s := add(i, true); s != nil {
			return nil, s, false
		}
	}
	o.work += 2 * len(ws)
	slices.SortStableFunc(ws, func(a, b one) int {
		if a.node == b.node && a.def.run == b.def.run {
			return slices.Compare([]int{b.def.line, b.def.col, b.site}, []int{a.def.line, a.def.col, a.site}) // of p.N, q.N = 1, 2 the last one comes last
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
	// judge says what a write did to it: nothing, a part of it, all of it at a path, that a library filled it, or that nobody
	// knows.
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
		if h.kind == "lib" && h.node == w.node && h.run == w.def.run && h.ex == s.At && s.Call > 0 {
			return // that call gave it
		}
		if w.runs {
			if h.kind == "given" || h.kind == "lib" && !h.new || o.kept(h, cs, w.write) {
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
		if whole && len(to) > 0 && (keys || !hasAny(to)) {
			over, own = false, to
			defer func(was []string) { own = was }([]string{own[0]})
		}
		if hasAny(to) && !keys && len(own) > 0 && !(len(to) > 1 && len(own) > 1 && !prefix(to[1:], own[1:]) && !prefix(own[1:], to[1:])) {
			return "", nil, noOrigin("an element of it was changed at %s, and nothing tells which", where)
		}
		switch {
		case !over && !prefix(own, to):
			return "", nil, nil
		case when == "task":
			why = noOrigin("another %s changed %s at %s, and nothing tells when", o.Lang.Task, what, where)
		case when == "before" && s.Wild != "" && s.Call > 0 && o.f.Calls[s.Call-1].How == "" && over && h.last == b.last && len(o.Nodes[w.node].left[w.def.run]) == 0:
			return "lib", to, nil
		case w.may:
			why = noOrigin("%s can have changed at %s, unless the loop was left before that", what, where)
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
	if whole {
		many := hit{stop: noOrigin("more than %d of its elements were changed since it was made, which are too many to follow", manyWrites)}
		seen := []string{}
		for _, w := range ws {
			if o.redo != nil {
				return nil, noOrigin(tooFar), false
			}
			did, to, why := judge(w)
			if why != nil {
				return nil, why, false
			} else if did == "" {
				continue
			}
			if keys {
				e := o.f.Sites[w.site].To
				if e == nil || e.K != exElem {
					return nil, noOrigin("nothing tells which elements it has"), false
				} else if len(hits) == manyWrites {
					return append(hits, many), nil, false
				}
				y := o.source(w.node, w.def)
				y.ex, y.path = e.X[1], nil
				hits = append(hits, hit{from: y})
				continue
			}
			k := to[0]
			if slices.Contains(seen, k) {
				continue
			}
			if len(seen) == manyWrites {
				return append(hits, many), nil, false
			}
			seen = append(seen, k)
			hs, s := o.held(h, []string{k}, node, at)
			if s != nil {
				return nil, s, false
			}
			hits = append(hits, hs...)
		}
		if h.kind == "given" || h.kind == "lib" {
			if s := o.earlier(h, t, cs, nil, what); s != nil {
				hits = append(hits, hit{stop: s})
			}
		}
		return hits, nil, false
	}
	var done [][]string
	var filled []hit // by libraries, latest first
	defer func() {
		if filled == nil {
			return
		}
		// Such a call can leave a part as it was, so that counts too, unless it was empty.
		hits = append(filled, slices.DeleteFunc(hits, func(h hit) bool {
			if h.ex != nil && h.ex.K == exMake && len(h.path) > 0 {
				_, s := o.part(h.from)
				return s != nil && s.kind == "zero"
			}
			return h.stop != nil && h.stop.kind == "zero" || h.stop == nil && h.ex != nil && (h.ex.K == exZero || h.ex.K == exMake && len(h.ex.X) == 0)
		})...)
		if len(hits) > len(filled) { // it can have filled a list that was there, which others have
			for _, f := range filled {
				f.stop.what.new = false
			}
		}
	}()
	for i, w := range ws {
		if o.redo != nil {
			return nil, noOrigin(tooFar), false
		}
		did, to, why := judge(w)
		if (why != nil || did != "") && past > h.born && w.lo < past {
			return nil, nil, true
		}
		if why != nil {
			return nil, why, false
		} else if did == "" || did == "part" && slices.ContainsFunc(done, func(p []string) bool { return prefix(p, to) }) {
			continue
		}
		for _, v := range ws[i+1:] { // the last one is only known if none of the others can have been at the same time
			if v.hi > w.lo && (v.node != w.node || v.def.run != w.def.run) {
				if also, _, why := judge(v); also != "" || why != nil {
					return nil, noOrigin("%s changed at %s:%d and at %s:%d, and nothing tells which was the last", what,
						o.Fns[o.f.Sites[v.site].Fn].File, o.f.Sites[v.site].At[0], o.Fns[o.f.Sites[w.site].Fn].File, o.f.Sites[w.site].At[0]), false
				}
			}
		}
		if did == "lib" {
			s := o.f.Sites[w.site]
			in := thing{kind: "lib", node: w.node, ex: s.At, run: w.def.run, sub: "/" + strings.Join(own, ""), new: s.New}
			who, _, _ := strings.Cut(s.Wild, " got it")
			filled = append(filled, hit{from: from{node: w.node, ex: &Ex{K: exLib, At: s.At}, at: moment{run: w.def.run}},
				stop: &ending{kind: "outside", call: -1, name: who, what: &in, why: "it got a pointer to this and can have filled it, which isn't recorded"}})
			continue
		}
		src := o.source(w.node, w.def)
		p := []string(nil)
		if did == "all" {
			p = own[len(to):]
		} else {
			done = append(done, to)
		}
		sp := o.spotOf(w.node, w.def, p)
		src.path = p
		if hits = append(hits, hit{from: src, spot: &sp}); did == "all" {
			return hits, nil, false
		}
	}
	if past > h.born {
		return nil, nil, true
	}
	// Nothing changed it since it was made.
	switch h.kind {
	case "given", "lib":
		in := h.thing
		in.sub += "/" + strings.Join(own, "")
		if s := o.earlier(h, t, cs, own, what); s != nil {
			s.what = &in // whoever put it there, it is the one that the call began with
			return nil, s, false
		}
		s := &ending{kind: "outside", call: -1, name: h.why + what, what: &in, why: "it was in what came from outside, and nothing that is recorded has changed it since"}
		if s.name == what {
			s.name = ""
		}
		if h.kind == "lib" && h.by.ex != nil && h.by.ex.K == exLib && h.by.ex.N != "" {
			s.name, s.why = h.by.ex.N, "that gave what this was in, and nothing that is recorded has changed it since"
		}
		return append(hits, hit{stop: s}), nil, false
	case "box":
		if v := o.f.Vars[h.v]; v.P > 0 {
			sp := valueSpot{'i', h.node, v.P - 1, 0, strings.Join(own, "")}
			x, s := o.given(h.node, v.P-1)
			if s != nil {
				return append(hits, hit{spot: &sp, stop: s}), nil, false
			}
			x.path = own
			return append(hits, hit{from: x, spot: &sp}), nil, false
		}
		return nil, noOrigin("the recording doesn't tell what it had at first"), false
	}
	if len(own) > 0 && strings.HasPrefix(own[0], "[") && o.f.Types[t].K == "list" {
		more, s := o.element(h, own)
		return append(hits, more...), s, false
	}
	x := h.by
	x.path = own
	x, s := o.part(x)
	if s != nil && s.kind == "unknown" {
		return nil, s, false
	}
	return append(hits, hit{from: x, stop: s}), nil, false
}

// unseen says where code is that can change something of these classes without an event, and which change was seen last.
func (o *origins) unseen(h home, own []string, cs map[int]bool, node int, at moment) (s string) {
	for i, c := range o.f.Always {
		if i < len(o.f.Unseen) && o.f.Unseen[i] != "" && (cs[c] || c == 0) {
			s = ", such as that at " + o.f.Unseen[i]
			break
		}
	}
	last := write{hi: -1}
	for _, c := range slices.Sorted(maps.Keys(cs)) {
		for _, i := range o.ofClass[c] {
			if o.f.Sites[i].From == nil {
				continue
			}
			for _, w := range o.during(i, max(h.born, last.hi), at.q) {
				if w.hi <= last.hi || o.spent(1) || o.when(w, node, at) != "before" {
					continue
				}
				if b, to := o.target(w); b.thing == h.thing && slices.Equal(to, own) {
					last = w
				}
			}
		}
	}
	if last.hi >= 0 {
		f := o.f.Sites[last.site]
		s += fmt.Sprintf(". %s:%d was the last recorded line that did", o.Fns[f.Fn].File, f.At[0])
	}
	return
}

// Instead of an element: all of them, or only which ones there are.
const (
	everyElem = "[*]"
	everyKey  = "[*key]"
)

const manyWrites = 24 // elements that a whole list is followed to

// contents finds what was changed in a list or a map between its making and its use as a whole. What it was made with is
// where the pointer to it comes from.
func (o *origins) contents(x from, what string) ([]hit, *ending) {
	h := o.root(x)
	if h.kind == "none" {
		return nil, noOrigin("what is in it can't be followed: %s", h.why)
	}
	if len(h.path) > 0 {
		return nil, noOrigin("what is in it can't be followed: it is a part of something else")
	}
	if h.kind == "made" && h.last == (chain{}) && (h.by.ex.K == exLit || h.by.ex.K == exZero) { // there is nothing in it
		return nil, nil
	}
	return o.held(h, []string{what}, x.node, x.at)
}

// goal is where a write went.
type goal struct {
	write
	home
	to []string
	id tag
}

// making is an expression that makes something.
type making struct {
	fn, seg int
	ex      *Ex
}

// tag is the number that the recording gave an object, and its type. Two objects of a type that have different numbers
// aren't the same.
type tag struct{ id, named int }

func (a tag) other(b tag) bool { return a.id > 0 && b.id > 0 && a.named == b.named && a.id != b.id }

// tagged is the number of a thing, if it had one when it was given to a call, or when the call that made it returned it.
func (o *origins) tagged(h home) tag {
	if o.tags == nil {
		o.tags = map[ObjectAt]int{}
		if o.Objects != nil {
			for _, x := range o.Objects.List {
				for _, e := range x.Entries {
					if e.How == "in" || e.How == "out" {
						o.tags[ObjectAt{Call: e.Call, How: e.How, Name: e.Name}] = x.ID
					}
				}
			}
		}
	}
	of := func(call int, how, name string, t int) (g tag) {
		x := o.f.Types[t]
		if x.K == "ptr" {
			x = o.f.Types[x.El]
		}
		switch g.id = o.tags[ObjectAt{Call: call, How: how, Name: name}]; {
		case x.K == "map":
			g.named = -1
		case x.K == "struct" && x.Named > 0:
			g.named = x.Named
		default:
			return tag{}
		}
		return
	}
	switch {
	case h.kind == "given" && h.v < len(o.f.Vars) && !strings.Contains(h.sub, `"`):
		return of(h.node, "in", o.f.Vars[h.v].N+strings.ReplaceAll(h.sub, "/", ""), h.typ)
	case h.kind == "made" && h.by.ex != nil && h.node >= 0:
		f := o.f.Fns[o.Nodes[h.node].Fn]
		for i := range min(len(o.Nodes[h.node].Out), len(f.Out)) {
			name := o.Fns[o.Nodes[h.node].Fn].Results[i]
			if name == "" {
				if name = "return"; len(f.Out) > 1 {
					name += "." + strconv.Itoa(i)
				}
			}
			if g := of(h.node, "out", name, f.Out[i]); g.id > 0 {
				if x, s := o.returned(h.node, i); s == nil && o.root(x).thing == h.thing {
					return g
				}
			}
		}
	}
	return tag{}
}

// goalsOf has the place that each write of a site went to.
func (o *origins) goalsOf(i int) []goal {
	if g, ok := o.goals[i]; ok {
		return g
	}
	gs := []goal{}
	for _, w := range o.written(i) {
		g := goal{write: w}
		if o.f.Sites[i].Wild == "append" {
			g.home = o.appended(w)
		} else {
			g.home, g.to = o.target(w)
		}
		g.id = o.tagged(g.home)
		gs = append(gs, g)
		if o.redo != nil || o.spent(1) {
			return nil
		}
	}
	o.goals[i] = gs
	return gs
}

// gaveAway tells whether code outside can have got something with these classes from what a call from there did. A result or
// what was put somewhere leads to all that its type can.
func (o *origins) gaveAway(node int, cs map[int]bool) bool {
	if o.away == nil {
		o.away = make([]map[int]bool, len(o.Nodes))
		put := func(node, c int) {
			top := o.tops[node]
			if o.away[top] == nil {
				o.away[top] = map[int]bool{}
			}
			o.away[top][c] = true
		}
		reach := map[int][]int{}
		of := func(t int) []int {
			if _, ok := reach[t]; !ok {
				reach[t] = o.f.reach(t)
			}
			return reach[t]
		}
		for i, n := range o.Nodes {
			if n.Up >= 0 && !n.beyond() {
				continue
			}
			for k, t := range o.f.Fns[n.Fn].Out {
				if k < len(n.Out) && n.Out[k] == "nil" {
					continue
				}
				for _, c := range of(t) {
					put(i, c)
				}
			}
			o.work += len(n.Out)
		}
		type store struct {
			node int
			cs   []int
		}
		var inside []store
		each := func(fn, seg int, cs []int) {
			if len(cs) == 0 {
				return
			}
			for _, i := range o.nodes[fn] {
				if len(o.starts(i, seg)) > 0 {
					for _, c := range cs {
						put(i, c)
					}
				}
			}
			o.work += len(o.nodes[fn])
		}
		for i, s := range o.f.Sites {
			seg := s.Seg
			cs := slices.Clone(s.Keeps)
			if s.Wild != "" && s.Call == 0 && s.Wild != "append" { // a package variable has it, or something of a library
				cs = append(cs, s.C...)
				if s.All {
					cs = append(cs, 0)
				}
			}
			if s.To != nil && o.f.Types[s.To.T].Refs {
				cs = append(cs, of(s.To.T)...)
			}
			if s.Wild == "append" {
				if g, ok := o.appends[[3]int{s.Fn, s.At[0], s.At[1]}]; !ok {
					cs = append(cs, 0)
				} else if t := o.f.Types[g.ex.X[0].T]; t.El == 0 || o.f.Types[t.El].Refs {
					cs = append(cs, of(g.ex.X[0].T)...)
				}
			} else if s.To == nil || s.Wild != "" {
				each(s.Fn, seg, cs)
				continue
			} else if len(cs) == 0 {
				continue
			}
			for _, g := range o.goalsOf(i) {
				if k := g.home.kind; k == "made" || k == "box" {
					inside = append(inside, store{g.home.node, cs})
					continue
				}
				for _, c := range cs {
					put(g.write.node, c)
				}
			}
			if o.redo != nil || o.work > o.most {
				o.away = nil
				return true
			}
		}
		for _, c := range o.f.Calls {
			if c.To >= 0 || c.Now {
				continue
			}
			for _, x := range c.X { // a function that is given away can be called later, and has its variables
				if t := o.f.Types[x.T]; x.K == exFunc || t.Refs && !t.Any && t.K == "" && !t.array() {
					each(c.Fn, c.Seg, []int{0})
				}
			}
		}
		// What was put into something of its own went as far as that.
		for _, s := range inside {
			if o.away[o.tops[s.node]] != nil {
				for _, c := range s.cs {
					put(s.node, c)
				}
			}
		}
	}
	a := o.away[o.tops[node]]
	return a[0] || a != nil && (cs[0] || slices.ContainsFunc(slices.Collect(maps.Keys(cs)), func(c int) bool { return a[c] }))
}

// writesTo has the writes of a site to something that recorded code made, and those that can have gone there too. Not if this
// is just being worked out.
func (o *origins) writesTo(i int, to thing) ([]write, bool) {
	by, ok := o.byThing[i]
	if !ok {
		o.byThing[i] = nil
		gs := o.goalsOf(i)
		if gs == nil {
			delete(o.byThing, i)
			return nil, false
		}
		by = map[thing][]write{}
		for _, g := range gs {
			k := thing{}
			if g.home.kind == "made" || g.home.kind == "box" {
				k = g.home.thing
			}
			by[k] = append(by[k], g.write)
		}
		o.byThing[i] = by
	}
	if by == nil {
		return nil, false
	}
	return slices.Concat(by[thing{}], by[to], []write{}), true
}

// earlier is for what came from outside: it can have been in the hands of recorded code before, which can have put there
// what is found now. What happened to it in between nobody knows.
func (o *origins) earlier(h home, t int, cs map[int]bool, own []string, what string) *ending {
	type one struct {
		q    int
		text string
		spot *valueSpot
	}
	if h.new {
		return nil
	}
	var found []one
	id := o.tagged(h)
	sites := map[int]bool{}
	for _, c := range append(slices.Collect(maps.Keys(cs)), 0) {
		for _, i := range o.ofClass[c] {
			sites[i] = true
		}
	}
	unsure := func(fn int) *ending {
		return noOrigin("%s can have set %s before that, and not all of its calls are recorded", o.fname(o.Fns[fn]), what)
	}
	for _, i := range slices.Sorted(maps.Keys(sites)) {
		s := o.f.Sites[i]
		if s.From == nil && s.Wild != "append" { // a library got it, which is outside too
			continue
		}
		if o.misses(s.Fn, 0, h.born) {
			return unsure(s.Fn)
		}
		if ws := o.written(i); len(ws) == 0 || ws[0].hi >= h.born {
			continue
		}
		gs := o.goalsOf(i)
		if o.redo != nil {
			return noOrigin(tooFar)
		}
		for k := len(gs) - 1; k >= 0; k-- {
			g := gs[k]
			if o.spent(1) {
				return noOrigin("%s", tooMuchWork)
			}
			if g.hi >= h.born || id.other(g.id) || (g.home.kind == "made" || g.home.kind == "box") && !o.gaveAway(g.home.node, cs) {
				continue
			}
			if e, k := s.To, o.f.Types[t].K; e != nil && e.K == exElem && (k == "list" && o.f.Types[e.X[0].T].K == "map" || k == "map" && o.f.Types[e.X[0].T].K == "list") {
				continue
			}
			if e := s.To; o.f.Types[t].K == "map" && len(own) > 0 && len(g.to) > 0 && e != nil && e.K == exElem {
				if a := g.to[len(g.to)-1]; a != "[?]" && a != own[0] {
					continue
				}
			}
			sp := o.spotOf(g.node, g.def, nil)
			found = append(found, one{g.hi, fmt.Sprintf("%s at %s:%d", o.fname(o.Fns[s.Fn]), o.Fns[s.Fn].File, s.At[0]), &sp})
			break
		}
	}
	for _, m := range o.makes {
		x := o.f.Types[m.ex.T]
		if x.K == "ptr" {
			x = o.f.Types[x.El]
		}
		if x.K == "struct" && !slices.ContainsFunc(x.F, func(f FlowField) bool { return cs[f.C] || f.C == 0 }) || x.K != "struct" && !cs[x.In] || x.K == "map" && o.f.Types[t].K == "list" || x.K == "list" && o.f.Types[t].K == "map" {
			continue
		}
		if o.misses(m.fn, 0, h.born) {
			return unsure(m.fn)
		}
		if x.K == "struct" && len(own) > 0 {
			if _, s := o.part(from{ex: m.ex, path: own}); s != nil && s.kind == "zero" && !slices.ContainsFunc(m.ex.X, func(y *Ex) bool { return o.f.Types[y.T].K == "struct" }) {
				continue // it left that empty
			}
		} else if m.ex.K == exMake && len(m.ex.X) == 0 {
			continue
		}
		ns := o.nodes[m.fn]
		for k := len(ns) - 1; k >= 0; k-- {
			if o.spent(1) {
				return noOrigin("%s", tooMuchWork)
			}
			runs := o.starts(ns[k], m.seg)
			if len(runs) == 0 || runs[0] >= h.born || !o.gaveAway(ns[k], cs) {
				continue
			}
			if at := m.ex.At; id.id > 0 && len(runs) == 1 && id.other(o.tagged(home{thing: thing{kind: "made", node: ns[k], ex: at, run: runs[0], line: at[0], col: at[1]}, by: from{ex: m.ex}})) {
				continue
			}
			o := one{q: runs[0], text: fmt.Sprintf("%s at %s:%d", o.fname(o.Fns[m.fn]), o.Fns[m.fn].File, m.ex.At[0])}
			found = append(found, o)
			break
		}
	}
	if len(found) == 0 {
		return nil
	}
	slices.SortStableFunc(found, func(a, b one) int { return b.q - a.q })
	var texts []string
	var maybe []valueSpot
	for _, f := range found {
		if !slices.Contains(texts, f.text) {
			texts = append(texts, f.text)
		}
		if f.spot != nil {
			maybe = append(maybe, *f.spot)
		}
	}
	more := ""
	if n := len(texts) - 3; n > 0 {
		texts, more = texts[:3], fmt.Sprintf(" and %d more", n)
	}
	s := noOrigin("%s came from outside, but recorded code can have put it there before: %s%s. What happened in between isn't recorded", what, strings.Join(texts, ", "), more)
	s.maybe = maybe
	return s
}

func hasAny(p []string) bool { return slices.Contains(p, "[?]") }

// distinct tells that two things can't be the same: each was made at another time, or the test gave one to a call before
// the other was made. What a library gives can be anything that it was given itself.
func (o *origins) distinct(a, b home) bool {
	own := func(h home) bool { return h.kind == "made" || h.kind == "box" }
	if a.new || b.new {
		return a.thing != b.thing
	}
	given := func(h, a home) bool {
		return a.node >= 0 && h.kind == "given" && o.Nodes[h.node].Up < 0 && o.tops[a.node] == h.node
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
		if o.misses(s.Fn, h.born, w.hi+1) || slices.ContainsFunc(o.during(i, h.born, w.hi+1), func(k write) bool {
			if k.hi < h.born || k.lo > w.hi {
				return false
			}
			if s.Call > 0 { // then that keeps it only if it does so itself
				if n, _ := o.made(k.node, s.Call-1, k.def.run, o.again(k.node, s.Seg, k.def.run)); n >= 0 {
					return false
				}
			}
			return true
		}) {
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
	more, n := 0, -1
	way := map[rootKey]int{} // the lists that this one grew from, with how much shorter each is
	for n < 0 && !o.spent(1) {
		k := keyOf(x)
		if m, ok := o.lens[k]; ok {
			if n = m; m < 0 {
				break
			}
			continue
		}
		way[k] = more
		if v, ok := o.valueOf(x); ok {
			if n = o.count(v); n >= 0 {
				break
			}
		}
		h := o.root(x)
		if h.last != (chain{}) && h.app.ex.N != "..." {
			more += len(h.app.ex.X) - 1
			x = h.app
			x.ex = x.ex.X[0]
			continue
		}
		if h.kind == "made" && h.last == (chain{}) {
			switch h.by.ex.K {
			case exZero, exLit:
				n = 0
			case exMake:
				if m, err := strconv.Atoi(h.by.ex.N); err == nil {
					n = m
				}
			}
		}
		break
	}
	if o.redo == nil && o.work <= o.most {
		for k, m := range way {
			if o.lens[k] = -1; n >= 0 {
				o.lens[k] = n + more - m
			}
		}
	}
	return n + more, n >= 0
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
	run := x.at.run
	if at := o.began(x.node, c.Seg, run); at >= 0 { // the head of a type switch ran before its clause
		run = at
	}
	from, to := run, o.again(x.node, c.Seg, run)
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
	if x.ex != nil && x.node >= 0 && x.at.run <= o.Nodes[x.node].To {
		at.q = x.at.run
	}
	if x.ex != nil && at.File == "" {
		at.Call, at.File = x.node, x.file
		if x.node >= 0 {
			at.File = o.Fns[o.Nodes[x.node].Fn].File
		}
		if at.Line == 0 {
			at.Line = x.ex.At[0]
		}
	}
	delete(o.maybes, len(o.steps))
	if s.maybe != nil {
		o.maybes[len(o.steps)] = s.maybe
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

// expand lists what an expression took its value from. It is a copy if the value is that of the one source. After that got is
// the value that the sources give, as far as that can be told.
func (o *origins) expand(x from) (to []int, copied bool, why string) {
	o.got = ""
	if to, copied, why = o.sources(x); copied && len(to) == 1 {
		o.got = o.gives(to[0])
	} else if x.ex.Op == "" || len(x.path) > 0 {
		o.got = ""
	}
	return
}

// gives is the value of a step.
func (o *origins) gives(i int) string {
	s, ok := o.of[i]
	if !ok {
		return o.steps[i].Value
	}
	x, src, why := o.opened(s)
	if x.Value == "" && s.kind == 'u' && why == nil && len(src.path) == 0 {
		x.Value, _ = o.valueOf(src)
	}
	return x.Value
}

func (o *origins) sources(x from) (to []int, copied bool, why string) {
	if o.nest++; o.nest > 5000 || o.spent(1) {
		o.nest--
		return []int{o.put(x, noOrigin("%s", tooMuchWork))}, false, ""
	}
	defer func() { o.nest-- }()
	e := x.ex
	end := func(s *ending) ([]int, bool, string) { return []int{o.put(x, s)}, s.kind == "zero", "" }
	add := func(ks []int) {
		for _, k := range ks {
			if !slices.Contains(to, k) && !slices.ContainsFunc(to, func(i int) bool { return o.steps[i].Kind == "source" && o.same(i, k) }) {
				to = append(to, k)
			}
		}
	}
	var values []string
	each := func(xs []*Ex) {
		for _, y := range xs {
			in := x
			in.ex, in.path = y, nil
			add(only(o.expand(in)))
			values = append(values, o.got)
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
		return to, len(hs) == 1 && (hs[0].spot != nil || hs[0].stop != nil && hs[0].stop.kind == "zero" || copied), why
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
		return end(&ending{kind: "zero", why: cmp.Or(e.N, "nothing was assigned to it yet, so it is empty")})
	case exNone:
		return end(noOrigin("%s", e.N))
	case exLib:
		return end(&ending{kind: "outside", name: e.N, why: "that isn't recorded, so nothing tells how it made this"})
	case exOp, exAppend:
		each(e.X)
		for i, y := range e.X { // what was changed in a list or a map is a part of what is made of the whole
			in := x
			in.ex, in.path = y, nil
			if !o.looksInto(in, e, i) {
				continue
			}
			hs, s := o.contents(from{node: x.node, ex: y, at: x.at, file: x.file}, map[bool]string{false: everyElem, true: everyKey}[e.N == "len"])
			if s != nil {
				hs = []hit{{stop: s}}
			}
			for _, h := range hs {
				switch {
				case h.spot != nil:
					add([]int{o.step(*h.spot)})
				case h.stop != nil:
					if h.ex == nil {
						h.from = in
					}
					add([]int{o.put(h.from, h.stop)})
				default:
					add(only(o.expand(h.from)))
				}
			}
		}
		o.got = calculate(e.Op, values)
		return to, false, ""
	case exSome:
		each(e.X)
		o.got = calculate(e.Op, values)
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
		each(e.X)
		return to, false, ""
	case exCast:
		in := x
		in.ex = e.X[0]
		k, c, w := o.expand(in)
		o.cast = true
		return k, c, w
	case exAddr:
		each(e.X)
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

// looksInto tells whether an expression needs what is in its operand i, and not only where that is or how long it is.
func (o *origins) looksInto(x from, e *Ex, i int) bool {
	t := o.f.Types[x.ex.T]
	switch {
	case e.K == exAppend: // the list that grows keeps what it has
		return i > 0 && e.N == "..." && t.K == "list"
	case e.N == "len" && t.K == "list":
		return false
	case t.K == "list" || t.K == "map":
		for k, y := range e.X {
			if k != i && y.K == exLit && o.text(x.node, x.file, y.At) == "nil" {
				return false
			}
		}
		return true
	case t.Any && t.Refs && len(e.X) == 1 && x.ex.K != exOp && x.ex.K != exLit: // of a type parameter
		v, ok := o.valueOf(x)
		return !ok || strings.HasPrefix(v, "[") || strings.HasPrefix(v, "map")
	}
	return false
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
		o.surely(func() { o.steps[o.at[s]] = o.tell(s) })
	}
}

// surely does something until nothing in it was too far away.
func (o *origins) surely(do func()) {
	for {
		steps, todo := len(o.steps), len(o.todo)
		if do(); o.redo == nil {
			return
		}
		for i := steps; i < len(o.steps); i++ {
			if s, ok := o.of[i]; ok {
				delete(o.of, i)
				delete(o.at, s)
			}
		}
		o.steps, o.todo = o.steps[:steps], o.todo[:todo]
		o.settle()
	}
}

// eventOf is an event of the round that a step was in.
func (o *origins) eventOf(s valueSpot) int {
	switch s.kind {
	case 'v':
		return o.Nodes[s.node].Vals[s.a].Q
	case 'u':
		return s.b
	}
	return 0
}

// opened says what a recorded value is called, and what it was made of.
func (o *origins) opened(s valueSpot) (x Origin, src from, why *ending) {
	n := o.Nodes[s.node]
	f := o.Fns[n.Fn]
	x = Origin{Call: s.node, File: f.File, Line: f.Line, q: o.eventOf(s)}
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
		x.Kind, x.Name, x.Line, x.Round, raw = "var", v.N[s.b], v.Line, o.roundAt(s.node, v.Line, v.Q), v.V[s.b]
		is := o.tells(s.node, s.a, s.b)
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
			if w.Step > 0 {
				d.run = v.Q
			}
			if d.run < 0 {
				why = noOrigin("the recording doesn't tell when it was assigned")
			} else if o.shaky(s.node, d) {
				why = noOrigin("this was only noted after the condition had run, which can have changed it")
			} else {
				src = o.source(s.node, d)
			}
		}
	case 'u':
		w := o.f.Sites[s.a]
		x.Kind, x.Line, x.Round = "var", w.At[0], o.roundAt(s.node, w.At[0], s.b)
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
			k, z, t := o.of[x.From[0]], o.steps[x.From[0]], o.typeOf(s).K
			a, leads := x.Value, t != "" && t != "struct"
			known := a != "" && whole(a)
			if k.kind != 0 {
				z, _, _ = o.opened(k)
			}
			differs := known && z.Value != "" && whole(z.Value) && !equal(a, z.Value, false)
			none := leads && a == "nil" || !leads && empty(a)
			if o.cast && k.kind != 0 && differs && none {
				why = &ending{kind: "zero", why: "the value had another type, so this is empty"}
			} else if o.cast && k.kind != 0 && (none || !known) {
				x.Why = "or it is empty, if that had another type"
			} else if z.Kind == "zero" && known && !empty(a) {
				why = noOrigin("the source says that it is empty, but it isn't")
			} else if z.Kind == "source" && differs && z.Value != redacted && parts(a) == nil && parts(z.Value) == nil {
				why = noOrigin("the source says that it is %s, but that is another value", cut(z.Value, 60))
			} else if k.kind != 0 && differs {
				if b := z.Value; b != "" {
					if leads {
						x.Why = "what is in it was changed after that"
					} else if parts(a) == nil && parts(b) == nil && !strings.HasPrefix(a, "chan") && !strings.HasPrefix(b, "chan") {
						why = noOrigin("the source says that it is %s, but that had another value (%s)", z.Name, cut(b, 60))
					}
				}
			}
		}
		if src.ex.Op != "" && len(src.path) == 0 && contradicts(src.ex.Op, x.Value, o.got) {
			why = noOrigin("the source says how it was worked out, but from the values that were found for that it would be %s", cut(o.got, 60))
		}
		t := o.typeOf(s)
		x.Whole = t.K != "" && t.K != "struct"
		if (t.K == "list" || t.K == "map") && slices.Contains([]string{exVar, exField, exElem, exStar}, src.ex.K) { // it was handed on as a whole, with all that was put in since
			hs, s := o.contents(src, everyElem)
			if s != nil {
				hs = []hit{{stop: s}}
			}
			for _, h := range hs {
				var ks []int
				switch {
				case h.spot != nil:
					ks = []int{o.step(*h.spot)}
				case h.stop != nil:
					if h.ex == nil {
						h.from = src
					}
					ks = []int{o.put(h.from, h.stop)}
				default:
					ks = only(o.expand(h.from))
				}
				for _, k := range ks {
					if !slices.Contains(x.From, k) {
						x.From = append(x.From, k)
					}
				}
			}
		}
		if len(x.From) == 1 && x.Value != "" && whole(x.Value) && !slices.Contains([]string{exOp, exSome, exAppend, exMake}, src.ex.K) {
			for _, k := range o.maybes[x.From[0]] {
				if y, _, _ := o.opened(k); y.Value != "" && whole(y.Value) && equal(x.Value, y.Value, false) && len(x.Maybe) < 3 {
					x.Maybe = append(x.Maybe, o.step(k))
				}
			}
		}
	}
	if why != nil {
		if why.kind == "unknown" {
			x.Maybe = o.alike(s, x)
		}
		x.From = []int{o.put(from{node: s.node}, why.near(x))}
		o.steps[x.From[0]].q = x.q
	}
	return x
}

// empty tells whether a value is what a variable has before anything is assigned.
func empty(v string) bool {
	if ps := parts(v); len(ps) > 0 {
		return !slices.ContainsFunc(ps, func(p string) bool {
			if strings.HasPrefix(v, "[") {
				p, _ = run(p)
			} else if _, x, named := pair(p); named {
				p = x
			}
			return !empty(p)
		})
	}
	return slices.Contains([]string{"", "0", `""`, "false", "nil", "[]", "{}", "map{}", "0s"}, v)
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
			is := o.tells(s.node, s.a, s.b)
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
	i := 0
	o.surely(func() { i = o.asked(s) })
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
		if is := o.tells(s.node, s.a, s.b); len(is) == 1 {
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
		if src.at.now > 0 || src.at.line == 0 || src.at.q < q { // it was logged later than that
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
					y := h.from
					if y.ex == nil {
						y = src
					}
					x.From = append(x.From, o.put(y, h.stop))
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
