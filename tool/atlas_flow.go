package main

import (
	"cmp"
	"slices"
)

// The main flows of a recording: for calls that came from outside of the code, such as from the test, what they went on to call in other
// packages, in the order it began. They are worked out from the calls themselves when a recording is taken in, as edges alone
// don't tell it: that a called b, and b once called c, doesn't mean that this call of a got to c.

type recordedFlow struct {
	Call  int        `json:"call"`
	Fn    int        `json:"fn"`   // in Fns of the recording
	Runs  int        `json:"runs"` // different functions, with this one
	Steps []flowStep `json:"steps"`
	More  int        `json:"more,omitempty"` // steps that were left out
}

// flowStep is a call into another package than its caller's.
type flowStep struct {
	Call int  `json:"call"` // the first of them
	Fn   int  `json:"fn"`
	Deep int  `json:"deep"` // below which step: the last one before it that is less deep
	N    int  `json:"n"`    // such calls below the same step
	Go   bool `json:"go,omitempty"`
}

const (
	maxFlows  = 5  // of a recording
	mostSteps = 40 // of a flow
)

// flows are those that ran the most different functions. fn gives the place of a function in the recording's list.
func (t *Trace) flows(fn func(int) int) (out []recordedFlow) {
	kids, _ := t.callTree()
	tests, files := make([]bool, len(t.Fns)), map[string]bool{}
	for i, f := range t.Fns {
		is, ok := files[f.File]
		if !ok {
			is = t.Lang.tests(f.File)
			files[f.File] = is
		}
		tests[i] = is
	}
	test := func(i int) bool { return tests[t.Nodes[i].Fn] }
	best := map[int]int{}
	for i, n := range t.Nodes {
		if n.Bg || test(i) || n.Up >= 0 && !test(n.Up) {
			continue
		}
		f := t.flow(i, kids, tests)
		if f.Runs < 2 { // it called nothing
			continue
		}
		if k, ok := best[f.Fn]; !ok {
			best[f.Fn] = len(out)
			out = append(out, f)
		} else if f.Runs > out[k].Runs {
			out[k] = f
		}
	}
	slices.SortStableFunc(out, func(a, b recordedFlow) int { return b.Runs - a.Runs })
	out = out[:min(len(out), maxFlows)]
	for i := range out {
		out[i].Fn = fn(out[i].Fn)
		for k := range out[i].Steps {
			out[i].Steps[k].Fn = fn(out[i].Steps[k].Fn)
		}
	}
	return out
}

func (t *Trace) flow(root int, kids [][]int, tests []bool) recordedFlow {
	test := func(i int) bool { return tests[t.Nodes[i].Fn] }
	type step struct {
		flowStep
		kids []*step
	}
	top, runs, crossed := &step{flowStep: flowStep{Call: root, Fn: t.Nodes[root].Fn}}, map[int]bool{}, false
	add := func(under *step, i int) *step {
		n := t.Nodes[i]
		for _, k := range under.kids {
			if k.Fn == n.Fn && k.Go == n.Go {
				k.N++
				return k
			}
		}
		k := &step{flowStep: flowStep{Call: i, Fn: n.Fn, Deep: under.Deep + 1, N: 1, Go: n.Go}}
		under.kids = append(under.kids, k)
		return k
	}
	type visit struct {
		call int
		at   *step
	}
	for todo := []visit{{root, top}}; len(todo) > 0; {
		v := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		runs[t.Nodes[v.call].Fn] = true
		for _, r := range t.Nodes[v.call].Rest {
			if !tests[r.Fn] {
				runs[r.Fn] = true
			}
		}
		var next []visit
		for _, k := range kids[v.call] {
			if t.Nodes[k].Bg || test(k) { // placed by its time, or a test's own code that was called back
				continue
			}
			at := v.at
			if t.Fns[t.Nodes[k].Fn].Pkg != t.Fns[t.Nodes[v.call].Fn].Pkg {
				at, crossed = add(at, k), true
			}
			next = append(next, visit{k, at})
		}
		slices.Reverse(next)
		todo = append(todo, next...)
	}
	if !crossed { // all in one package: then the calls that it made itself
		for _, k := range kids[root] {
			if !t.Nodes[k].Bg && !test(k) {
				add(top, k)
			}
		}
	}
	f := recordedFlow{Call: root, Fn: top.Fn, Runs: len(runs), Steps: []flowStep{}}
	// The shallow steps are worth more than the end of a deep one, so the limit takes away the deepest first.
	all, deepest := 0, map[int]int{}
	var walk func(s *step, f func(*step))
	walk = func(s *step, f func(*step)) {
		for _, k := range s.kids {
			f(k)
			walk(k, f)
		}
	}
	walk(top, func(s *step) { all++; deepest[s.Deep]++ })
	most, n := 1, deepest[1]
	for n+deepest[most+1] <= mostSteps && deepest[most+1] > 0 {
		most++
		n += deepest[most]
	}
	walk(top, func(s *step) {
		if s.Deep <= most && len(f.Steps) < mostSteps {
			f.Steps = append(f.Steps, s.flowStep)
		}
	})
	f.More = all - len(f.Steps)
	return f
}

// atlasFlow is a flow with the places of the index as it is now.
type atlasFlow struct {
	Recording int        `json:"recording"`
	Call      int        `json:"call"`
	Fn        int        `json:"fn"`
	Runs      int        `json:"runs"`
	Steps     []flowStep `json:"steps"`
	More      int        `json:"more,omitempty"`
	Old       bool       `json:"old,omitempty"` // what it did isn't what it does now, see lapse
	in        map[int]bool
}

const (
	flowsSay  = "the calls from outside, such as from a test, that ran the most different functions. One that is a step of another is left out"
	mostFlows = 8
)

// mainFlows are the largest over all recordings, each function once. why says what is missing.
func (ix *Index) mainFlows() (out []atlasFlow, why []string) {
	var all []atlasFlow
	for i, r := range ix.Recordings {
		flows := r.Flows
		if flows == nil { // it was taken in by a codetrace that didn't write them down
			t, err := ix.trace(i)
			if err != nil {
				why = append(why, err.Error())
				continue
			}
			at := map[int]int{}
			for k, f := range r.Fns {
				at[f.At] = k
			}
			flows = t.flows(func(f int) int { return at[f] })
		}
		for _, f := range flows {
			a := atlasFlow{Recording: i, Call: f.Call, Fn: r.at[f.Fn], Runs: f.Runs, More: f.More, in: map[int]bool{}}
			if a.Fn < 0 {
				continue
			}
			a.Old = r.lapsed(f.Fn).key != ""
			gone := 99 // how deep a step is that isn't there any more. What was below it went with it
			for _, s := range f.Steps {
				if s.Deep > gone {
					a.More++
					continue
				}
				gone = 99
				k := r.at[s.Fn]
				if k < 0 {
					gone = s.Deep
					a.More++
					continue
				}
				s.Fn = k
				a.in[k] = true
				a.Steps = append(a.Steps, s)
			}
			all = append(all, a)
		}
	}
	slices.SortStableFunc(all, func(a, b atlasFlow) int {
		return cmp.Or(map[bool]int{true: 1}[a.Old]-map[bool]int{true: 1}[b.Old], b.Runs-a.Runs, len(b.Steps)-len(a.Steps))
	})
	for _, f := range all {
		if len(out) < mostFlows && !slices.ContainsFunc(out, func(o atlasFlow) bool { return o.Fn == f.Fn || o.in[f.Fn] }) {
			out = append(out, f)
		}
	}
	return out, why
}
