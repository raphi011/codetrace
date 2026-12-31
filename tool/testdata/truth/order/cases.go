package order

import "sync"

type Box struct{ N, M int }

func pick(i int) int {
	if i == 0 {
		return S0
	}
	return S1
}

func deferTwice(base int) {
	for i := range 2 {
		x := pick(i)
		defer func() { probe(base+i, x) }()
	}
}
func DeferLoop() int {
	deferTwice(10)
	deferTwice(20)
	return S0
}
func goTwice(base int) {
	gate := make(chan bool)
	done := make(chan bool)
	for i := range 2 {
		x := pick(i)
		go func() {
			<-gate
			probe(base+i, x)
			done <- true
		}()
	}
	close(gate)
	<-done
	<-done
}
func GoLoop() int {
	goTwice(30)
	goTwice(40)
	return S0
}
func wgTwice(base int) {
	gate := make(chan bool)
	var wg sync.WaitGroup
	for i := range 2 {
		x := pick(i)
		wg.Go(func() {
			<-gate
			probe(base+i, x)
		})
	}
	close(gate)
	wg.Wait()
}
func WgLoop() int {
	wgTwice(50)
	wgTwice(60)
	return S0
}
func fsTwice(base int) {
	var fs []func()
	for i := range 2 {
		x := pick(i)
		fs = append(fs, func() { probe(base+i, x) })
	}
	fs[0]()
	fs[1]()
	for _, f := range fs {
		f()
	}
	for i := range fs {
		fs[i]()
	}
}
func FsLoop() int {
	fsTwice(70)
	fsTwice(80)
	return S0
}
func rec(n, base int, cb func()) {
	x := pick(n)
	f := func() { probe(base, x) }
	if n > 0 {
		rec(n-1, base+1, f)
	}
	if cb != nil {
		cb()
	}
}
func RecClosure() int { rec(1, 90, nil); return S0 }
func recDefer(n, base int) {
	x := pick(n)
	defer func() { probe(base+n, x) }()
	if n > 0 {
		recDefer(n-1, base)
	}
}
func RecDefer() int  { recDefer(1, 100); return S0 }
func mark(v int) int { return v }
func condDefer(c bool, id int) int {
	defer mark(S0)
	return probe(id, b2i(c && mark(S1) > 0))
}
func b2i(b bool) int { return S3 }
func CondDefer() int { return condDefer(false, 110) | condDefer(true, 111) }
func maybe(c bool) int {
	defer mark(S0)
	switch {
	case c:
		return mark(S1)
	}
	return S2
}
func Maybe() int { return maybe(false) }
func DeferLit() int {
	r := &Box{N: S0}
	func() {
		defer func(v int) { r.N = v }(S1)
		r.N = S2
	}()
	return r.N
}
func DeferArgs() int {
	r := &Box{N: S0}
	func() {
		x := S1
		defer r.Set(x)
		x = S2
		r.N = x
	}()
	return r.N
}
func (b *Box) Set(n int)    { b.N = n }
func (b Box) Get() int      { return b.N }
func (b Box) Mut(n int) Box { b.N |= n; return b }
func DeferIntfRecv() int {
	b := Box{N: S0}
	g := b.Get
	b.N = S1
	return g()
}
func ChainM() int { return Box{N: S0}.Mut(S1).Mut(S2).N }

type S interface{ Get() int }

func IfVal() int {
	b := Box{N: S0}
	var s S = b
	b.N = S1
	return s.Get()
}
func IfPtr() int {
	b := &Box{N: S0}
	var s S = b
	b.N = S1
	return s.Get()
}

type W struct{ Box }
type WP struct{ *Box }

func IfPromVal() int {
	w := W{Box{N: S0}}
	var s S = w
	w.N = S1
	return s.Get()
}
func IfPromPtr() int {
	w := WP{&Box{N: S0}}
	var s S = w
	w.N = S1
	return s.Get()
}
func IfPromPtr2() int {
	w := &W{Box{N: S0}}
	var s S = w
	w.Box = Box{N: S1}
	return s.Get()
}

type adder interface{ Set(int) }

func IfPromSet() int {
	w := &W{Box{N: S0}}
	var s adder = w
	s.Set(S1)
	return w.N
}

type wrap struct{ adder }

func IfPromIf() int {
	b := &Box{N: S0}
	var s adder = wrap{b}
	s.Set(S1)
	return b.N
}
func OneLineArgs() int {
	b := &Box{N: S0}
	return pair(b.N, setr(b, S1))
}
func setr(b *Box, n int) int { b.N = n; return S2 }
func pair(a, b int) int      { return a | b }
func OneLine3() int {
	b := &Box{N: S0}
	b.Set(S1)
	x := b.N
	b.Set(S2)
	return x
}
func OneLine4() int {
	x := mark(S0)
	if x > 0 {
		x = mark(S1)
	}
	for i := range 2 {
		x = mark(pick(i))
	}
	return x
}
func SwitchInit() int {
	x := S0
	switch y := mark(S1); {
	case y > 0:
		x = y
	default:
		x = S2
	}
	return x
}

type Deep struct{ A struct{ B struct{ C int } } }

func DeepF() int {
	var d Deep
	d.A.B.C = S0
	e := d.A
	d.A.B.C = S1
	p := &d.A.B
	p.C = S2
	return e.B.C | d.A.B.C
}
func ZeroAfter() int {
	b := &Box{N: S0}
	*b = Box{M: S1}
	b.M |= S2
	return b.N | b.M
}
func MapOfStr() int {
	m := map[string]*Box{}
	for i, k := range []string{"a", "b", "a"} {
		if _, ok := m[k]; !ok {
			m[k] = &Box{N: pick(i)}
		} else {
			m[k].N = S2
		}
	}
	return m["b"].N | m["a"].N
}
func Slices2D() int {
	g := [][]int{{S0, S1}, {S2, S3}}
	g[0], g[1] = g[1], g[0]
	g[0][0] = S4
	return g[1][0] | g[0][1]
}
func AppendSpread() int {
	a := []int{S0, S1}
	b := append([]int{}, a...)
	a[0] = S2
	b = append(b, a...)
	return b[2] | b[1]
}
func Labels() int {
	x := S0
outer:
	for i := range 3 {
		for j := range 3 {
			if j == 1 {
				continue outer
			}
			if i == 2 {
				break outer
			}
			x = pick(i)
		}
		x = S2
	}
	return x
}
func PtrCmp() int {
	a, b := S0, S1
	p, q := &a, &b
	p, q = q, p
	*p = S2
	return a | b
}
func ParamWrite() int { return pw(S0, S1) }
func pw(a, b int) int { p := &a; *p = b; b = S2; return a }
func ResPtr() int {
	b := &Box{N: S0}
	*ref(b) = S1
	return b.N
}
func ref(b *Box) *int { return &b.N }
func ResPtrOp() int {
	b := &Box{N: S0}
	*ref(b) |= S1
	return b.N
}
func IncPtr() int {
	b := &Box{}
	(*ref(b))++
	return b.N | S0
}
func VarDecl() int {
	var a, b = S0, S1
	var c int
	if a > 0 {
		c = b
	}
	return c
}
func StructEq() int {
	a := Box{S0, S1}
	b := a
	a.N, a.M = a.M, a.N
	return a.N | b.M
}
func FnSwap() int {
	f, g := func() int { return S0 }, func() int { return S1 }
	f, g = g, f
	return f()
}
func Panics() int {
	b := &Box{N: S0}
	func() { defer func() { b.N = recover().(int) }(); panic(S1) }()
	return b.N
}
func PanicRes() int { return pr() }
func pr() (n int) {
	n = S0
	defer func() { recover() }()
	n = S1
	panic("x")
}
func MapLoopDel() int {
	m := map[string]int{"a": S0, "b": S1}
	delete(m, "a")
	return m["a"] | m["b"]
}
func MakeLen() int {
	s := make([]int, 2)
	s = append(s, S0)
	s[1] = S1
	return s[2] | s[1]
}
func ClosureCounter() int {
	mk := func(v int) func() int { return func() int { v |= S1; return v } }
	a, b := mk(S0), mk(S2)
	b()
	return a()
}
