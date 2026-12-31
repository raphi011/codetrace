package main

import (
	"fmt"
	"slices"
	"strings"
)

// How often a function was called inside a call: by it, by all that it called, and in the goroutines, threads and tasks that these started,
// also after it returned. Some calls have no known start, such as what a library runs on a thread of its own. If one of those can belong
// to the call, the count isn't known.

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
	outside     map[int]int
}

func (t *Trace) whereabouts() *whereabouts {
	if t.found == nil {
		w := &whereabouts{map[int][]int{}, map[int][]int{}, map[int]int{}}
		for i, n := range t.Nodes {
			w.calls[n.Fn] = append(w.calls[n.Fn], i)
			for _, r := range n.Rest {
				if l := w.rest[r.Fn]; len(l) == 0 || l[len(l)-1] != i {
					w.rest[r.Fn] = append(l, i)
				}
			}
		}
		for _, r := range t.Rest {
			w.outside[r.Fn] += r.N
		}
		t.found = w
	}
	return t.found
}

// tally counts the calls of the functions that is tells, in call i. With -1 it is what no recorded call made.
func (t *Trace) tally(i int, is func(fn int) bool) (c tally) {
	w := t.whereabouts()
	over := t.over(i)
	add := func(j, n int, call bool) {
		in, by := t.inside(i, j, over)
		switch {
		case by >= 0:
			if c.loose += n; !slices.Contains(c.in, by) {
				c.in = append(c.in, by)
			}
		case in:
			if c.n += n; call {
				c.calls = append(c.calls, j)
			}
		}
	}
	for fn := range t.Fns {
		if !is(fn) {
			continue
		}
		for _, j := range w.calls[fn] {
			if j != i {
				add(j, 1, true)
			}
		}
		for _, j := range w.rest[fn] {
			n := 0
			for _, r := range t.Nodes[j].Rest {
				if r.Fn == fn {
					n += r.N
				}
			}
			add(j, n, false)
		}
		if n := w.outside[fn]; i >= 0 {
			c.loose, c.outside = c.loose+n, c.outside+n
		} else {
			c.n += n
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
	top, bg, back := j, -1, -1
	for x := j; x >= 0 && !over[x]; x = t.Nodes[x].Up {
		if top = x; t.Nodes[x].Bg { // it hangs here only by its time
			bg = x
		} else if t.Nodes[x].Back {
			back = x
		}
	}
	switch up := t.Nodes[top].Up; {
	case over[j]:
		return j == i, -1
	case bg >= 0:
		if i < 0 || t.Nodes[bg].From > t.Nodes[i].From {
			return false, bg
		}
		return false, -1
	case up >= 0 && up == i:
		return true, -1
	case i >= 0 && back >= 0 && t.Nodes[back].From > t.Nodes[i].From: // another call ran the loop
		return false, back
	case up < 0:
		if t.astray(i, top) {
			return false, top
		}
		if i < 0 {
			return true, -1
		}
	}
	return false, t.handed(i, j, over)
}

// astray tells whether call r, which nothing here made, can come from call i or from what that started.
func (t *Trace) astray(i, r int) bool {
	n := t.Nodes[r]
	straight := !n.Go && !n.Back && (n.Via == "" || n.Outer) // no library's thread or loop ran it by itself
	if n.Own {
		return false
	}
	if i < 0 { // the first thread is the test's
		first := slices.IndexFunc(t.Nodes, func(n Node) bool { return n.Up < 0 })
		return r != first && (!straight || n.G != t.Nodes[first].G)
	}
	at := n.From
	if n.Go {
		at = n.At
	}
	if at < t.Nodes[i].From || t.madeLater(i, r) {
		return false
	}
	for t.Nodes[i].Up >= 0 {
		i = t.Nodes[i].Up
	}
	return !straight || n.G != t.Nodes[i].G || n.From < t.Nodes[i].To // else its thread went on to it after all of that
}

// madeLater tells whether call r is of an inner function that was only made when call i and all that it started had ended.
func (t *Trace) madeLater(i, r int) bool {
	makers := t.makers(r)
	if len(makers) == 0 {
		return false
	}
	end := 0
	in := map[int]bool{i: true} // a parent comes before its calls
	for j := i; j < len(t.Nodes); j++ {
		if n := t.Nodes[j]; in[j] || in[n.Up] {
			if in[j] = true; n.Open {
				return false
			}
			end = max(end, n.To)
		}
	}
	return !slices.ContainsFunc(makers, func(k int) bool {
		if t.Nodes[k].From < end {
			return true
		}
		for t.Nodes[k].Up >= 0 {
			k = t.Nodes[k].Up
		}
		return t.Nodes[k].Bg || k != r && t.astray(i, k) // what nothing tells the start of can have made it for call i
	})
}

// makers are the calls that can have made the inner function that call x is of: those of the named one around it, from before.
func (t *Trace) makers(x int) (l []int) {
	f := t.Fns[t.Nodes[x].Fn]
	if !f.Lit || f.Of == "" {
		return nil
	}
	for fn, g := range t.Fns {
		if g.File == f.File && g.Name == f.Of {
			for _, k := range t.whereabouts().calls[fn] {
				if t.Nodes[k].From < t.Nodes[x].From {
					l = append(l, k)
				}
			}
		}
	}
	return
}

// handed finds an inner function around call j that another thread ran, though one that call i ran can have made it: it was handed
// over, such as to a worker that takes jobs from a queue. Without one it is -1.
func (t *Trace) handed(i, j int, over map[int]bool) int {
	if i < 0 {
		return -1
	}
	for x := j; x >= 0 && !over[x]; x = t.Nodes[x].Up {
		n := t.Nodes[x]
		if n.From < t.Nodes[i].From || n.G == t.Nodes[i].G {
			continue
		}
		makers := t.makers(x)
		if above := t.over(n.Up); slices.ContainsFunc(makers, func(k int) bool { return above[k] }) {
			continue // it was made in what called it
		}
		if slices.ContainsFunc(makers, func(k int) bool { return t.over(k)[i] }) {
			return x
		}
	}
	return -1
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
		if n.Up < 0 && n.From < t.Nodes[i].To && !over[r] && t.astray(i, r) {
			l = append(l, t.ref(r))
		}
	}
	return
}
