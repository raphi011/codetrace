package main

import (
	"fmt"
	"maps"
	"slices"
)

// Flow is what the source says about where values come from: what is assigned where, what an expression reads, how
// arguments map to parameters. An adapter may leave it out, and then nothing tells where a value came from. It never says
// what happened, that is in the calls. ADAPTERS.md describes it, origin.go puts both together.
type Flow struct {
	Types  []FlowType `json:"types"`
	Vars   []FlowVar  `json:"vars"`
	Sites  []FlowSite `json:"sites"`
	Calls  []FlowCall `json:"calls"`
	Rets   []FlowRet  `json:"rets"`
	Fns    []FlowFn   `json:"fns"`              // as many as the program has
	Always []int      `json:"always,omitempty"` // classes that code which isn't recorded writes, at any time. 0 is all of them
	Unseen []string   `json:"unseen,omitempty"` // for each of always a place of such code, as file:line, or nothing
	Alias  []int      `json:"alias,omitempty"`  // classes whose places may also be written through a pointer to one of them
}

// FlowType tells how a part of a value is reached. A class names places in memory: all that have the same field, or that are
// elements of the same kind of list. A write to one can only change what is read of the same class.
type FlowType struct {
	K     string      `json:"k,omitempty"`     // ptr, struct, list or map. Nothing for one without parts that can be followed
	Cell  int         `json:"cell"`            // the class of a place that holds such a value and that a pointer leads to
	El    int         `json:"el,omitempty"`    // of a ptr, list and map: the type it leads to
	In    int         `json:"in,omitempty"`    // of a list and map: the class of its elements. A type without k that has el is an array
	Key   int         `json:"key,omitempty"`   // of a map: the type of its keys, if they lead to something that others can change
	F     []FlowField `json:"f,omitempty"`     // of a struct
	Any   bool        `json:"any,omitempty"`   // what it holds can be of several types, such as an interface
	Named int         `json:"named,omitempty"` // a number above 0 for a type with a name
	Refs  bool        `json:"refs,omitempty"`  // it leads to something that others can change
}

func (t FlowType) array() bool { return t.K == "" && t.El > 0 }

type FlowField struct {
	N string `json:"n"`
	C int    `json:"c"`
	T int    `json:"t"`
}

// FlowVar is one variable, however many have its name.
type FlowVar struct {
	N     string `json:"n"`
	Fn    int    `json:"fn"` // that declares it, or -1
	T     int    `json:"t"`
	P     int    `json:"p,omitempty"`     // 1 for the first of the params of fn, and so on
	Box   bool   `json:"box,omitempty"`   // more than the call itself can change it: an inner function, or who has its address
	Why   string `json:"why,omitempty"`   // nothing can be said about it, and why
	Fixed *Ex    `json:"fixed,omitempty"` // it is outside of functions and always has this value, and nothing changes what that leads to
	File  string `json:"file,omitempty"`  // where that is
}

// Ex is an expression: what its value is made of.
type Ex struct {
	K  string   `json:"k"`
	At [4]int   `json:"at"`           // from line, column to line, column, exclusive
	T  int      `json:"t,omitempty"`  // its type
	V  int      `json:"v,omitempty"`  // a var, a call or a function
	R  int      `json:"r,omitempty"`  // which result of the call
	N  string   `json:"n,omitempty"`  // a field, what isn't recorded, or why nothing can be said
	Op string   `json:"op,omitempty"` // of an op or some: the kind of its operands and the operator, as in "int +", if that is all
	P  bool     `json:"p,omitempty"`  // of a make: what it makes is reached through a pointer. Of a lib: it made this list or map new, and nobody else has it
	X  []*Ex    `json:"x,omitempty"`
	Ks []string `json:"ks,omitempty"` // of a make: the field, index or key of each X
}

// The kinds of Ex.
const (
	exLit    = "lit"    // stands in the source. N is its value where that is another text
	exVar    = "var"    // reads V
	exOp     = "op"     // made of all X. N can be + - * / % for whole numbers, or len for how many elements X[0] has
	exSome   = "some"   // made of X, but the later ones may not have been looked at
	exField  = "field"  // field N of X[0], or of what that points to
	exStar   = "star"   // what X[0] points to
	exElem   = "elem"   // element X[1] of X[0]
	exRound  = "round"  // the number of the round, from 0
	exCall   = "call"   // result R of call V
	exMake   = "make"   // a new struct, list or map. Fields that aren't among Ks are zero
	exAppend = "append" // list X[0] with the other X added
	exAddr   = "addr"   // a pointer to X[0]
	exZero   = "zero"   // what a variable has before anything is assigned. N can say why it is empty
	exFunc   = "func"   // function V, which holds its receiver X[0] if there is one
	exLib    = "lib"    // N, which isn't recorded, gave it
	exCast   = "cast"   // X[0] if that has the type T, else empty
	exNone   = "none"   // nobody can say, and N is why
)

// FlowSite is a place that writes a variable or something in memory, or that may.
type FlowSite struct {
	Fn    int    `json:"fn"`
	Seg   int    `json:"seg"`
	At    [4]int `json:"at"`             // the statement
	Line  int    `json:"line,omitempty"` // the v event that says it, by its line and a name
	Name  string `json:"name,omitempty"` // nothing if no event does. Then it happened if its segment ran. With a From of none and nothing that it writes, it only says that nobody knows what an event is of
	V     int    `json:"v"`              // the variable that it writes, or a part of, or -1
	To    *Ex    `json:"to,omitempty"`   // the place, unless it is all of the variable
	C     []int  `json:"c,omitempty"`    // the classes that it writes
	All   bool   `json:"all,omitempty"`  // it may write any class
	From  *Ex    `json:"from,omitempty"`
	Next  *Ex    `json:"next,omitempty"`  // of a loop's variable: where it comes from after the first round
	Loop  int    `json:"loop,omitempty"`  // 1 for the first of loops: it is assigned at the start of each round
	Step  int    `json:"step,omitempty"`  // 1 for the first of loops: it is done after a round, and its event, if it has one, comes before the next one
	Some  bool   `json:"some,omitempty"`  // with step: its event can be missing
	Decl  bool   `json:"decl,omitempty"`  // it makes a new variable
	Wild  string `json:"wild,omitempty"`  // who got it and may write it from then on, which nobody sees
	Runs  bool   `json:"runs,omitempty"`  // it may run code that isn't recorded
	Call  int    `json:"call,omitempty"`  // 1 for the first of calls: not if that call is recorded
	Late  bool   `json:"late,omitempty"`  // it is in the head of a loop, so it can happen again until the call ends
	Keeps []int  `json:"keeps,omitempty"` // the classes that can be reached through what it stores in memory
	New   bool   `json:"new,omitempty"`   // of a library that fills what it got: the pointers, lists and maps that it puts there are new
}

// FlowCall is a call in the source.
type FlowCall struct {
	Fn    int    `json:"fn"`
	Seg   int    `json:"seg"`
	At    [4]int `json:"at"`
	In    [2]int `json:"in"`             // the lines of its statement
	To    int    `json:"to"`             // the function, -1 if only the run tells, or -2 if it is of code that isn't recorded
	Name  string `json:"name,omitempty"` // then the method's name, or nothing if it can be any function
	Now   bool   `json:"now,omitempty"`  // the functions that it is given are only called until it returns
	Some  bool   `json:"some,omitempty"` // the statement can run without it, or with several of it
	How   string `json:"how,omitempty"`  // go, defer, or head for one that a loop makes before each round
	Fun   *Ex    `json:"fun,omitempty"`  // what is called, if that is a value
	Recv  bool   `json:"recv,omitempty"` // X[0] is the receiver
	X     []*Ex  `json:"x,omitempty"`
	Whose string `json:"whose"` // for a reader
}

// FlowRet is a return.
type FlowRet struct {
	Fn  int    `json:"fn"`
	Seg int    `json:"seg"`
	At  [4]int `json:"at"`
	X   []*Ex  `json:"x"` // for each of the function's results
}

// FlowFn is about the function of the same index.
type FlowFn struct {
	Recv bool  `json:"recv,omitempty"` // it is a method, also if its params don't name the receiver
	Of   int   `json:"of,omitempty"`   // of a method: the number of the type that has it, as named of a type
	Ptr  bool  `json:"ptr,omitempty"`  // its receiver is a pointer to that
	Part bool  `json:"part,omitempty"` // that type can be a part of what an interface holds that it is called through
	Args int   `json:"args,omitempty"` // how many arguments it takes, with the receiver
	Pos  []int `json:"pos,omitempty"`  // for each of its params the place among the arguments, with the receiver first if it has one
	In   []int `json:"in,omitempty"`   // their types
	Out  []int `json:"out,omitempty"`  // of its results
}

// check makes sure that each number stands for something.
func (f *Flow) check(c code) error {
	if len(f.Fns) != len(c.Fns) {
		return fmt.Errorf("flow: it has %d fns, the program %d", len(f.Fns), len(c.Fns))
	}
	if n := len(f.Unseen); n > 0 && n != len(f.Always) {
		return fmt.Errorf("flow.unseen: it has %d places for %d of always", n, len(f.Always))
	}
	typ := func(t int) bool { return t >= 0 && t < len(f.Types) }
	for i, t := range f.Types {
		ok := typ(t.El) && typ(t.Key)
		for _, x := range t.F {
			ok = ok && typ(x.T)
		}
		if !ok || t.Named < 0 {
			return fmt.Errorf("flow.types[%d]: there is no such type in it", i)
		}
	}
	deep := 0
	var ex func(x *Ex) error
	ex = func(x *Ex) error {
		if x == nil {
			return fmt.Errorf("an expression is missing")
		}
		if deep++; deep > 500 {
			return fmt.Errorf("an expression is nested too deep")
		}
		defer func() { deep-- }()
		need := map[string]int{exField: 1, exStar: 1, exElem: 2, exAppend: 1, exAddr: 1, exCast: 1}[x.K]
		switch {
		case !typ(x.T), x.R < 0, x.V < 0, len(x.X) < need, x.K == exMake && len(x.Ks) != len(x.X):
			return fmt.Errorf("%s at %v lacks something", x.K, x.At)
		case x.K == exVar && x.V >= len(f.Vars), x.K == exCall && x.V >= len(f.Calls), x.K == exFunc && x.V >= len(c.Fns):
			return fmt.Errorf("%s at %v: there is no %d", x.K, x.At, x.V)
		case !slices.Contains([]string{exLit, exVar, exOp, exSome, exField, exStar, exElem, exRound, exCall, exMake, exAppend, exAddr, exZero, exFunc, exLib, exCast, exNone}, x.K):
			return fmt.Errorf("%q isn't a kind of expression", x.K)
		}
		for _, y := range x.X {
			if err := ex(y); err != nil {
				return err
			}
		}
		return nil
	}
	each := func(where string, i int, xs ...*Ex) error {
		for _, x := range xs {
			if err := ex(x); err != nil {
				return fmt.Errorf("flow.%s[%d]: %w", where, i, err)
			}
		}
		return nil
	}
	in := func(fn, seg int, at [4]int) bool {
		return fn >= 0 && fn < len(c.Fns) && seg >= 0 && seg < len(c.Segs) && c.Segs[seg].Fn == fn && at[0] > 0 && at[2] >= at[0]
	}
	for i, v := range f.Vars {
		if v.Fn < -1 || v.Fn >= len(c.Fns) || !typ(v.T) || v.P < 0 || v.P > 0 && (v.Fn < 0 || v.P > len(c.Fns[v.Fn].Params)) {
			return fmt.Errorf("flow.vars[%d] %s: it is in no function", i, v.N)
		}
		if v.Fixed != nil {
			if err := each("vars", i, v.Fixed); err != nil {
				return err
			}
		}
	}
	for i, s := range f.Sites {
		if !in(s.Fn, s.Seg, s.At) || s.V < -1 || s.V >= len(f.Vars) || s.Loop < 0 || s.Loop > len(c.Loops) || s.Step < 0 || s.Step > len(c.Loops) || s.Call < 0 || s.Call > len(f.Calls) || s.Wild == "" && s.From == nil || s.V < 0 && s.To == nil && s.Wild == "" && (s.Name == "" || s.From.K != exNone) {
			return fmt.Errorf("flow.sites[%d]: it is nowhere, or writes nothing", i)
		}
		for _, x := range []*Ex{s.To, s.From, s.Next} {
			if x != nil {
				if err := each("sites", i, x); err != nil {
					return err
				}
			}
		}
	}
	for i, s := range f.Sites { // the rounds are counted from when the head began
		if s.Step > 0 && (c.Loops[s.Step-1].Fn != s.Fn || c.Loops[s.Step-1].Seg == s.Seg || s.Loop > 0) {
			return fmt.Errorf("flow.sites[%d]: what a loop does after a round has no loop, and its seg has to be the one that the loop is in", i)
		}
		if s.Loop > 0 && (c.Loops[s.Loop-1].Fn != s.Fn || c.Loops[s.Loop-1].Seg == s.Seg) {
			return fmt.Errorf("flow.sites[%d]: its seg has to be the one that the loop is in, not that of the rounds", i)
		}
	}
	for i, k := range f.Calls {
		if !in(k.Fn, k.Seg, k.At) || k.To < -2 || k.To >= len(c.Fns) {
			return fmt.Errorf("flow.calls[%d]: it is nowhere, or of no function", i)
		}
		if err := each("calls", i, k.X...); err != nil {
			return err
		}
		if k.Fun != nil {
			if err := each("calls", i, k.Fun); err != nil {
				return err
			}
		}
	}
	for i, r := range f.Rets {
		if !in(r.Fn, r.Seg, r.At) || len(r.X) != len(c.Fns[r.Fn].Results) {
			return fmt.Errorf("flow.rets[%d]: it is nowhere, or hasn't one X for each result", i)
		}
		if err := each("rets", i, r.X...); err != nil {
			return err
		}
	}
	for i, x := range f.Fns {
		g := c.Fns[i]
		if len(x.Pos) != len(g.Params) || len(x.In) != len(g.Params) || len(x.Out) != len(g.Results) || !ascends(x.Pos) || x.Of < 0 ||
			slices.ContainsFunc(slices.Concat(x.In, x.Out), func(t int) bool { return !typ(t) }) {
			return fmt.Errorf("flow.fns[%d] %s: pos, in and out need one for each of its params and results", i, g.Name)
		}
	}
	return nil
}

func ascends(l []int) bool {
	return slices.IsSorted(l) && len(slices.Compact(slices.Clone(l))) == len(l) && (len(l) == 0 || l[0] >= 0)
}

// unshare gives each place an expression of its own, as it has when the recording is read from a file. What was found out
// about one is kept by its address, so the work, and where that ends, would differ otherwise.
func (f *Flow) unshare() {
	var ex func(x *Ex) *Ex
	all := func(l []*Ex) []*Ex {
		l = slices.Clone(l)
		for i := range l {
			l[i] = ex(l[i])
		}
		return l
	}
	ex = func(x *Ex) *Ex {
		if x == nil {
			return nil
		}
		y := *x
		y.X = all(x.X)
		return &y
	}
	for i := range f.Vars {
		f.Vars[i].Fixed = ex(f.Vars[i].Fixed)
	}
	for i := range f.Sites {
		s := &f.Sites[i]
		s.To, s.From, s.Next = ex(s.To), ex(s.From), ex(s.Next)
	}
	for i := range f.Calls {
		f.Calls[i].X, f.Calls[i].Fun = all(f.Calls[i].X), ex(f.Calls[i].Fun)
	}
	for i := range f.Rets {
		f.Rets[i].X = all(f.Rets[i].X)
	}
}

// trim drops what is about functions that never ran: they are most of a large module.
func (f *Flow) trim(t *Trace) {
	ran := map[int]bool{}
	for _, n := range t.Nodes {
		ran[n.Fn] = true
		for _, r := range n.Rest {
			ran[r.Fn] = true
		}
	}
	for _, r := range t.Rest {
		ran[r.Fn] = true
	}
	for i, g := range t.Fns { // a call of it wasn't even counted
		if slices.Contains(t.Unknown, t.fname(g)) {
			ran[i] = true
		}
	}
	// Expressions and sites name calls by their place in the list, so those keep it by getting a new number.
	at, calls := map[int]int{}, []FlowCall{}
	for i, c := range f.Calls {
		if ran[c.Fn] {
			at[i] = len(calls)
			calls = append(calls, c)
		}
	}
	seen := map[*Ex]bool{}
	var ex func(x *Ex)
	ex = func(x *Ex) {
		if x == nil || seen[x] {
			return
		}
		if seen[x] = true; x.K == exCall {
			x.V = at[x.V]
		}
		for _, y := range x.X {
			ex(y)
		}
	}
	f.Calls = calls
	for _, c := range f.Calls {
		ex(c.Fun)
		for _, x := range c.X {
			ex(x)
		}
	}
	f.Sites = slices.DeleteFunc(f.Sites, func(s FlowSite) bool { return !ran[s.Fn] })
	for i := range f.Sites {
		s := &f.Sites[i]
		ex(s.To)
		ex(s.From)
		if ex(s.Next); s.Call > 0 {
			s.Call = at[s.Call-1] + 1
		}
	}
	f.Rets = slices.DeleteFunc(f.Rets, func(r FlowRet) bool { return !ran[r.Fn] })
	for _, r := range f.Rets {
		for _, x := range r.X {
			ex(x)
		}
	}
	for i := range f.Vars { // what is outside of functions calls none that is recorded
		if v := &f.Vars[i]; v.Fn >= 0 && !ran[v.Fn] {
			v.Fixed = nil
		}
	}
}

func (f *Flow) calm() {
	calmList(oneLine, f.Unseen)
	seen := map[*Ex]bool{}
	var ex func(x *Ex)
	ex = func(x *Ex) {
		if x == nil || seen[x] {
			return
		}
		seen[x] = true
		calmAll(oneLine, &x.N, &x.Op)
		calmList(oneLine, x.Ks)
		for _, y := range x.X {
			ex(y)
		}
	}
	for i := range f.Types {
		for k := range f.Types[i].F {
			f.Types[i].F[k].N = oneLine(f.Types[i].F[k].N)
		}
	}
	for i := range f.Vars {
		v := &f.Vars[i]
		calmAll(oneLine, &v.N, &v.Why, &v.File)
		ex(v.Fixed)
	}
	for i := range f.Sites {
		s := &f.Sites[i]
		calmAll(oneLine, &s.Name, &s.Wild)
		ex(s.To)
		ex(s.From)
		ex(s.Next)
	}
	for i := range f.Calls {
		c := &f.Calls[i]
		calmAll(oneLine, &c.Name, &c.How, &c.Whose)
		ex(c.Fun)
		for _, x := range c.X {
			ex(x)
		}
	}
	for _, r := range f.Rets {
		for _, x := range r.X {
			ex(x)
		}
	}
}

// under are the classes that a value of a type has in itself, without what it points to.
func (f *Flow) under(t int) []int {
	out, seen := map[int]bool{}, map[int]bool{}
	var walk func(t int)
	walk = func(t int) {
		if seen[t] {
			return
		}
		seen[t] = true
		out[f.Types[t].Cell] = true
		for _, x := range f.Types[t].F {
			out[x.C] = true
			walk(x.T)
		}
		if f.Types[t].array() {
			out[f.Types[t].In] = true
			walk(f.Types[t].El)
		}
	}
	walk(t)
	return slices.Sorted(maps.Keys(out))
}

// reach are the classes that a value of a type has in itself or leads to, or 0 if those can be any.
func (f *Flow) reach(t int) []int {
	out, seen := map[int]bool{}, map[int]bool{}
	var walk func(t int)
	walk = func(t int) {
		x := f.Types[t]
		if seen[t] {
			return
		}
		seen[t] = true
		for _, c := range f.under(t) {
			out[c] = true
		}
		if x.Refs && x.K == "" && !x.array() { // an interface, a function or a channel
			out[0] = true
		}
		if x.K == "list" || x.K == "map" {
			out[x.In] = true
		}
		if x.El > 0 {
			walk(x.El)
		}
		if x.Key > 0 {
			walk(x.Key)
		}
		for _, y := range x.F {
			walk(y.T)
		}
	}
	walk(t)
	return slices.Sorted(maps.Keys(out))
}
