package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// A recording has the same value over and over. A file has each once, and calls name it by its number.

// pool has what several calls, and several runs in one file, share.
type pool struct {
	Values []string `json:"values"`
	Codes  []code   `json:"codes,omitempty"` // of runs that share a file

	at map[string]int
}

// code is the part of a trace that all runs of the same code have.
type code struct {
	Files map[string]string   `json:"files"`
	Refs  map[string][][4]int `json:"refs"`
	Defs  []Def               `json:"defs"`
	Fns   []Fn                `json:"fns"`
	Segs  []Seg               `json:"segs"`
	Loops []Loop              `json:"loops"`
}

type plainTrace Trace // without its methods
type wireTrace struct {
	plainTrace
	Nodes  []wireNode `json:"nodes"`
	Values []string   `json:"values,omitempty"`
	Code   *int       `json:"code,omitempty"` // in a pool, instead of its own
}
type wireNode struct {
	Node
	In   []int     `json:"in"`
	Out  []int     `json:"out"`
	Post []int     `json:"post"`
	Vals []wireVal `json:"vals"`
}
type wireVal struct {
	Q    int      `json:"q"`
	Line int      `json:"line"`
	N    []string `json:"n"`
	V    []int    `json:"v"`
}

func (p *pool) numbers(vs []string) []int {
	if vs == nil {
		return nil
	}
	if p.at == nil {
		p.at = map[string]int{}
	}
	out := make([]int, len(vs))
	for i, v := range vs {
		n, ok := p.at[v]
		if !ok {
			n = len(p.Values)
			p.at[v], p.Values = n, append(p.Values, v)
		}
		out[i] = n
	}
	return out
}

func (p *pool) pack(t *Trace) wireTrace {
	w := wireTrace{plainTrace: plainTrace(*t)}
	if t.Nodes != nil {
		w.Nodes = make([]wireNode, len(t.Nodes))
	}
	for i, n := range t.Nodes {
		x := wireNode{Node: n, In: p.numbers(n.In), Out: p.numbers(n.Out), Post: p.numbers(n.Post)}
		if n.Vals != nil {
			x.Vals = make([]wireVal, len(n.Vals))
		}
		for k, v := range n.Vals {
			x.Vals[k] = wireVal{v.Q, v.Line, v.N, p.numbers(v.V)}
		}
		w.Nodes[i] = x
	}
	return w
}

// share is pack for a run whose code others may have too.
func (p *pool) share(t *Trace) wireTrace {
	w := p.pack(t)
	c, k := t.code(), 0
	for k < len(p.Codes) && !reflect.DeepEqual(p.Codes[k], c) {
		k++
	}
	if k == len(p.Codes) {
		p.Codes = append(p.Codes, c)
	}
	w.Files, w.Refs, w.Defs, w.Fns, w.Segs, w.Loops, w.Code = nil, nil, nil, nil, nil, nil, &k
	return w
}

func (t *Trace) code() code { return code{t.Files, t.Refs, t.Defs, t.Fns, t.Segs, t.Loops} }

// calm is for all at once: a value can be as long as a book, and a million calls can name it.
func (p *pool) calm() {
	calmList(calm, p.Values)
	for _, c := range p.Codes {
		c.calm()
	}
}

// unpack is the way back. The file can be made up, so a number may stand for nothing, or many for
// a long value. That is taken from left, if there is a limit.
func (p *pool) unpack(w *wireTrace, left *budget) (*Trace, error) {
	t, bad := Trace(w.plainTrace), error(nil)
	if w.Code != nil {
		if *w.Code < 0 || *w.Code >= len(p.Codes) {
			return nil, fmt.Errorf("there is no code %d", *w.Code)
		}
		c := p.Codes[*w.Code]
		t.Files, t.Refs, t.Defs, t.Fns, t.Segs, t.Loops = c.Files, c.Refs, c.Defs, c.Fns, c.Segs, c.Loops
	}
	values := func(ns []int) []string {
		if ns == nil {
			return nil
		}
		out := make([]string, len(ns))
		for i, n := range ns {
			if n < 0 || n >= len(p.Values) {
				bad = fmt.Errorf("a call has the value %d, but there are %d", n, len(p.Values))
				break
			}
			out[i] = p.Values[n]
			if left != nil && bad == nil {
				bad = spend(&left.named, int64(len(out[i])))
			}
		}
		return out
	}
	if w.Nodes != nil {
		t.Nodes = make([]Node, len(w.Nodes))
	}
	for i := range w.Nodes {
		x := &w.Nodes[i]
		n := x.Node
		n.In, n.Out, n.Post = values(x.In), values(x.Out), values(x.Post)
		if x.Vals != nil {
			n.Vals = make([]Val, len(x.Vals))
		}
		for k, v := range x.Vals {
			n.Vals[k] = Val{v.Q, v.Line, v.N, values(v.V)}
		}
		if t.Nodes[i] = n; bad != nil {
			return nil, bad
		}
	}
	return &t, t.settle(left)
}

func (t *Trace) MarshalJSON() ([]byte, error) {
	p := &pool{}
	w := p.pack(t)
	w.Values = p.Values
	return json.Marshal(w)
}

// settle makes what was read fit to work with, or tells why it isn't.
func (t *Trace) settle(left *budget) error {
	if t.Version != version && t.Version != 3 {
		*t = Trace{Version: t.Version} // who opens it says that it's from another version
		return nil
	}
	t.Version = version
	t.calm()
	if err := t.check(left); err != nil {
		return err
	}
	t.leave()
	return nil
}

// settleOld is for one that has its own values and code.
func (t *Trace) settleOld(left *budget) error {
	t.code().calm()
	for _, n := range t.Nodes {
		for _, l := range [][]string{n.In, n.Out, n.Post} {
			calmList(calm, l)
		}
		for _, v := range n.Vals {
			calmList(calm, v.V)
		}
	}
	return t.settle(left)
}

// UnmarshalJSON reads a trace that anybody can have written. A value can have lines, so who prints
// one has to take care of them.
func (t *Trace) UnmarshalJSON(b []byte) error {
	left := budgetFor(len(b), false)
	switch v := versionOf(b); v {
	case 3: // it has each value where it was
		if _, err := left.weigh(bytes.NewReader(b), t); err != nil {
			return err
		}
		if err := json.Unmarshal(b, (*plainTrace)(t)); err != nil {
			return err
		}
		t.Version = v
		return t.settleOld(left)
	case version:
		if _, err := left.weigh(bytes.NewReader(b), t); err != nil {
			return err
		}
		w := &wireTrace{}
		if err := json.Unmarshal(b, w); err != nil {
			return err
		}
		if w.Code != nil {
			return fmt.Errorf("its code is somewhere else")
		}
		w.Version = v
		p := &pool{Values: w.Values}
		p.calm()
		(*Trace)(&w.plainTrace).code().calm()
		x, err := p.unpack(w, left)
		if err != nil {
			return err
		}
		*t = *x
	default:
		*t = Trace{Version: v}
	}
	return nil
}

// versionOf reads no more than it has to: codetrace writes the version first.
func versionOf(b []byte) (v int) {
	d := json.NewDecoder(bytes.NewReader(b))
	if _, err := d.Token(); err != nil {
		return 0
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return 0
		}
		if s, ok := k.(string); ok && strings.EqualFold(s, "version") {
			d.Decode(&v)
			return v
		}
		var skip json.RawMessage
		if d.Decode(&skip) != nil {
			return 0
		}
	}
	return 0
}

// runs are all recordings of a proof. A later claim can name any call, so none is left out.
type runs struct{ Before, After []*Trace }
type wireRuns struct {
	pool
	Before, After []*wireTrace
}

func (r runs) MarshalJSON() ([]byte, error) {
	w := wireRuns{}
	each := func(ts []*Trace) (out []*wireTrace) {
		for _, t := range ts {
			x := w.share(t)
			out = append(out, &x)
		}
		return
	}
	w.Before, w.After = each(r.Before), each(r.After)
	return json.Marshal(w)
}

const maxTimes = 100 // that a proof can run

// readRuns is the way back, within a limit unless this machine recorded them.
func readRuns(b []byte, review int, left *budget) (r runs, err error) {
	w := &wireRuns{}
	var old struct{ Before, After []*plainTrace } // until version 2 each had its own values and code
	if review == 2 {
		err = json.Unmarshal(b, &old)
	} else {
		err = json.Unmarshal(b, w)
	}
	if err != nil {
		return r, err
	}
	if n := max(len(w.Before), len(w.After), len(old.Before), len(old.After)); n > maxTimes {
		return r, fmt.Errorf("they are %d, but a proof runs at most %d times", n, maxTimes)
	}
	w.calm()
	for _, x := range []struct {
		from []*wireTrace
		old  []*plainTrace
		to   *[]*Trace
	}{{w.Before, old.Before, &r.Before}, {w.After, old.After, &r.After}} {
		for _, f := range x.from {
			if f == nil {
				return r, fmt.Errorf("one is empty")
			}
			if f.Code == nil {
				(*Trace)(&f.plainTrace).code().calm()
			}
			t, err := w.unpack(f, left)
			if err != nil {
				return r, err
			}
			*x.to = append(*x.to, t)
		}
		for _, f := range x.old {
			if f == nil {
				return r, fmt.Errorf("one is empty")
			}
			t := (*Trace)(f)
			if err := t.settleOld(left); err != nil {
				return r, err
			}
			*x.to = append(*x.to, t)
		}
	}
	return r, nil
}
