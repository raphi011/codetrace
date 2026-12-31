package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// What is read from outside, a recording of an adapter or a file that anybody can have written, is
// checked once, so that nothing after it has to: each number stands for something that is there.

func (l Lang) check() error {
	for _, s := range l.Tests {
		if _, err := regexp.Compile(s); err != nil {
			return fmt.Errorf("lang.tests: %w", err)
		}
	}
	for ext, s := range l.Syntax {
		for _, q := range s.Strings {
			if q.Open == "" || q.Close == "" {
				return fmt.Errorf("lang.syntax[%q]: a string needs open and close", ext)
			}
			for _, h := range q.Holes {
				if h[0] == "" {
					return fmt.Errorf("lang.syntax[%q]: a hole needs a start", ext)
				}
			}
		}
		for _, b := range s.Block {
			if b[0] == "" || b[1] == "" {
				return fmt.Errorf("lang.syntax[%q]: a block comment needs a start and an end", ext)
			}
		}
		if slices.Contains(s.Line, "") {
			return fmt.Errorf("lang.syntax[%q]: a line comment needs a start", ext)
		}
	}
	return nil
}

func lineCounts(files map[string]string) map[string]int {
	n := map[string]int{}
	for f, s := range files {
		n[f] = strings.Count(s, "\n") + 1
	}
	return n
}

// check goes without the files that a trace leaves out, as no recorded call is in them.
func (c code) check() error {
	n := lineCounts(c.Files)
	last := func(file string) int {
		if m := n[file]; m > 0 {
			return m
		}
		return math.MaxInt
	}
	for i, f := range c.Fns {
		if f.Name == "" || f.Line < 1 || f.Body < f.Line || f.End < f.Body || f.End > last(f.File) {
			return fmt.Errorf("fns[%d] %q: line %d, body %d, end %d must rise and be in %s, which has %d lines", i, f.Name, f.Line, f.Body, f.End, f.File, n[f.File])
		}
		if f.Seg < 0 || f.Seg >= len(c.Segs) || c.Segs[f.Seg].Fn != i {
			return fmt.Errorf("fns[%d] %s: seg %d isn't one of its segments", i, f.Name, f.Seg)
		}
		if f.Recv && len(f.Params) == 0 {
			return fmt.Errorf("fns[%d] %s: recv without params", i, f.Name)
		}
	}
	for i, s := range c.Segs {
		if s.Fn < 0 || s.Fn >= len(c.Fns) {
			return fmt.Errorf("segs[%d]: there is no fns[%d]", i, s.Fn)
		}
		if u := s.Under; u != nil && (*u < 0 || *u >= len(c.Segs) || *u == i || c.Segs[*u].Fn != s.Fn) {
			return fmt.Errorf("segs[%d]: under is %d, which is no other one of its function", i, *u)
		}
		if m := last(c.Fns[s.Fn].File); s.A[0] < 1 || s.A[1] < 1 || s.B[1] < 1 || before(s.B, s.A) || s.A[0] > m || s.B[0]-1 > m {
			return fmt.Errorf("segs[%d] of %s: %v to %v isn't a range in %s, which has %d lines", i, c.Fns[s.Fn].Name, s.A, s.B, c.Fns[s.Fn].File, m)
		}
	}
	for i, l := range c.Loops {
		if l.Fn < 0 || l.Fn >= len(c.Fns) {
			return fmt.Errorf("loops[%d]: there is no fns[%d]", i, l.Fn)
		}
		f := c.Fns[l.Fn]
		if l.Line < f.Line || l.Body < l.Line || l.End < l.Body || l.End > f.End {
			return fmt.Errorf("loops[%d]: line %d, body %d, end %d must rise and be in %s, lines %d to %d", i, l.Line, l.Body, l.End, f.Name, f.Line, f.End)
		}
		if l.Seg < 0 || l.Seg >= len(c.Segs) || c.Segs[l.Seg].Fn != l.Fn {
			return fmt.Errorf("loops[%d]: seg %d isn't one of %s", i, l.Seg, f.Name)
		}
	}
	for i, d := range c.Defs {
		if m, ok := n[d.File]; ok && (d.Line < 1 || d.Line > m) {
			return fmt.Errorf("defs[%d]: %s has no line %d", i, d.File, d.Line)
		}
	}
	for f, rs := range c.Refs {
		for i, r := range rs {
			if r[0] < 1 || r[0] > n[f] || r[1] < 1 || r[2] < 1 {
				return fmt.Errorf("refs[%q][%d]: no line %d column %d length %d, the file has %d lines", f, i, r[0], r[1], r[2], n[f])
			}
			if r[3] < 0 || r[3] >= len(c.Defs) {
				return fmt.Errorf("refs[%q][%d]: there is no defs[%d]", f, i, r[3])
			}
		}
	}
	return nil
}

// check takes from left what working with the trace will need, if there is a limit.
func (t *Trace) check(left *budget) error {
	if len(t.Nodes) == 0 {
		return fmt.Errorf("it has no calls")
	}
	if err := t.Lang.check(); err != nil {
		return err
	}
	if err := t.code().check(); err != nil {
		return err
	}
	if t.Flow != nil {
		if err := t.Flow.check(t.code()); err != nil {
			return err
		}
	}
	if left != nil {
		if err := t.fits(left); err != nil {
			return err
		}
	}
	n := lineCounts(t.Files)
	rest := func(where string, lines int, rs []Rest) error {
		for k, r := range rs {
			if r.N < 1 || r.Line < 0 || r.Line > lines {
				return fmt.Errorf("%s[%d]: %d calls at line %d can't be", where, k, r.N, r.Line)
			}
			if r.Fn < 0 || r.Fn >= len(t.Fns) || r.By < -1 || r.By >= len(t.Fns) {
				return fmt.Errorf("%s[%d]: there is no fns[%d] or fns[%d]", where, k, r.Fn, r.By)
			}
		}
		return nil
	}
	if err := rest("rest", 0, t.Rest); err != nil {
		return err
	}
	for i, x := range t.Nodes {
		if x.Fn < 0 || x.Fn >= len(t.Fns) {
			return fmt.Errorf("nodes[%d]: there is no fns[%d]", i, x.Fn)
		}
		f := t.Fns[x.Fn]
		m := n[f.File]
		if m == 0 {
			return fmt.Errorf("nodes[%d]: %q isn't in files", i, f.File)
		}
		if x.Up < -1 || x.Up >= len(t.Nodes) {
			return fmt.Errorf("nodes[%d]: there is no nodes[%d]", i, x.Up)
		}
		lines := []int{x.Panic}
		for _, v := range x.Vals {
			if lines = append(lines, v.Line); len(v.N) != len(v.V) {
				return fmt.Errorf("nodes[%d]: %d names have %d values", i, len(v.N), len(v.V))
			}
		}
		for _, s := range x.Stops {
			if lines = append(lines, s[1]); s[2] != untold {
				lines = append(lines, s[2])
			}
			if s[3] < 0 {
				return fmt.Errorf("nodes[%d]: there is no column %d", i, s[3])
			}
		}
		for _, w := range x.Waits {
			lines = append(lines, w[2])
		}
		for _, l := range lines {
			if l < 0 || l > m {
				return fmt.Errorf("nodes[%d]: %s has no line %d", i, f.File, l)
			}
		}
		for _, s := range x.Segs {
			if s[0] < 0 || s[0] >= len(t.Segs) || t.Segs[s[0]].Fn != x.Fn {
				return fmt.Errorf("nodes[%d]: segs[%d] isn't one of %s", i, s[0], f.Name)
			}
		}
		if err := rest(fmt.Sprintf("nodes[%d].rest", i), m, x.Rest); err != nil {
			return err
		}
	}
	for i, x := range t.Nodes {
		if x.Up >= 0 && (x.Line < 0 || x.Line > n[t.Fns[t.Nodes[x.Up].Fn].File]) {
			return fmt.Errorf("nodes[%d]: the call that made it has no line %d", i, x.Line)
		}
	}
	kids, found := t.callTree()
	for k := 0; k < len(found); k++ {
		found = append(found, kids[found[k]]...)
	}
	if len(found) < len(t.Nodes) {
		return fmt.Errorf("nodes: some calls were made by each other")
	}
	if err := t.checkObjects(n); err != nil {
		return err
	}
	return t.placed(n)
}

// placed tells whether the notes are about calls and lines that are there. annotate checks what they say.
func (t *Trace) placed(n map[string]int) error {
	at := func(where string, call int, lines ...int) error {
		if call < 0 || call >= len(t.Nodes) {
			return fmt.Errorf("%s: there is no nodes[%d]", where, call)
		}
		file := t.Fns[t.Nodes[call].Fn].File
		for _, l := range lines {
			if l < 0 || l > n[file] {
				return fmt.Errorf("%s: %s has no line %d", where, file, l)
			}
		}
		return nil
	}
	evidence := func(where string, es []Ev) error {
		for _, e := range es {
			if err := at(where+".evidence", e.Call, e.Line); err != nil {
				return err
			}
		}
		return nil
	}
	list := t.Notes.List
	if t.Notes.Summary != nil {
		list = append(slices.Clone(list), *t.Notes.Summary)
	}
	for _, x := range list {
		if err := at("notes", x.Call, x.Line); err != nil {
			return err
		}
		if err := evidence("notes", x.Evidence); err != nil {
			return err
		}
	}
	for _, s := range t.Notes.Story {
		for _, w := range s.Show {
			if err := at("notes.story", w.Call, append([]int{w.From, w.To}, w.Mark...)...); err != nil {
				return err
			}
			if w.In != "" {
				return fmt.Errorf("notes.story: there is no run %q", w.In)
			}
		}
		if err := evidence("notes.story", s.Evidence); err != nil {
			return err
		}
	}
	return nil
}

// fits takes the steps that grow with more than the size of a trace, and what they keep.
func (t *Trace) fits(left *budget) error {
	n, segs, of := lineCounts(t.Files), map[string]int{}, map[int][]Seg{}
	depth := map[int][]int{} // by function, where its segments start and end
	for _, s := range t.Segs {
		segs[t.Fns[s.Fn].File]++
		of[s.Fn] = append(of[s.Fn], s)
	}
	work := len(t.Fns)*len(t.Notes.Hide) + len(t.Loops)*len(t.Loops)
	for f, k := range segs {
		work += n[f] * k
	}
	for _, x := range t.Nodes {
		if work += len(x.Segs); len(x.Stops) == 0 || x.Fn < 0 || x.Fn >= len(t.Fns) {
			continue
		}
		m := n[t.Fns[x.Fn].File]
		in := depth[x.Fn]
		if in == nil {
			if err := spend(&left.memory, int64(8*m)); err != nil || m == 0 {
				return err
			}
			in = make([]int, m+3)
			for _, s := range of[x.Fn] {
				in[s.A[0]]++
				in[s.B[0]+1]--
			}
			for i := 1; i < len(in); i++ {
				in[i] += in[i-1]
			}
			depth[x.Fn] = in
		}
		for _, s := range x.Stops {
			if s[1] >= 0 && s[1] < len(in) {
				if err := spend(&left.memory, int64(64*in[s[1]])); err != nil {
					return err
				}
			}
		}
	}
	return spend(&left.work, int64(work))
}
