package plain

import "sync"

type Num int

func (n *Num) Set(v int) { *n = Num(v) }

type Has struct {
	Count Num
	Arr   [2]int
	Boxes [2]Box
}
type Box struct{ N, M int }

func NumField() int {
	h := &Has{Count: S0}
	h.Count.Set(S1)
	return int(h.Count)
}
func NumElem() int {
	l := []Num{S0}
	l[0].Set(S1)
	return int(l[0])
}
func NumVar() int {
	var n Num = S0
	n.Set(S1)
	return int(n)
}
func sum(a [2]int) int {
	r := 0
	for _, v := range a {
		r |= v
	}
	return r
}
func ArrPtr() int {
	a := [2]int{S0, S1}
	p := &a[0]
	*p = S2
	return sum(a)
}
func ArrField() int {
	h := &Has{Arr: [2]int{S0, S1}}
	p := &h.Arr[0]
	*p = S2
	return sum(h.Arr)
}
func ArrSlice() int {
	h := &Has{Arr: [2]int{S0, S1}}
	t := h.Arr[:]
	t[0] = S2
	return sum(h.Arr)
}
func ArrStruct() int {
	a := [2]Box{{N: S0}, {N: S1}}
	p := &a[0]
	p.N = S2
	r := 0
	for _, b := range a {
		r |= b.N
	}
	return r
}
func AnonStruct() int {
	p := &struct{ N int }{S0}
	setAnon(p)
	return p.N
}
func setAnon(p *struct{ N int }) { p.N = S1 }

type Twin struct{ N, M int }
type Alias Box

func ConvPtr() int {
	b := &Box{N: S0}
	t := (*Twin)(b)
	t.N = S1
	return b.N
}
func ConvWhole() int {
	b := &Box{N: S0}
	t := (*Alias)(b)
	*t = Alias{N: S1}
	return b.N
}
func SamePtrs() int {
	p := &Box{N: S0}
	q := p
	p.N, q.N = S1, S2
	return p.N
}
func SamePtrs2() int {
	l := []int{S0, S0}
	i, j := 0, 0
	l[i], l[j] = S1, S2
	return l[0]
}
func use(p *int, v int) { *p = v }

var srcs = 0

func pick(i int) int {
	if i == 0 {
		return S0
	}
	return S1
}

func DeferCap() int {
	r := []int{0, 0}
	k := 0
	func() {
		for i := range 2 {
			x := pick(i)
			defer func() {
				y := x
				_ = y
				k++
				if k == 2 {
					r = []int{y}
				}
			}()
		}
	}()
	return r[0]
}
func mark(v int) int   { return v }
func one(v int) bool   { return v != 0 }
func same(v bool) bool { return v }

func DeferSame() (r int) {
	x := deferSame(false)
	return x
}
func deferSame(c bool) int {
	defer mark(S0)
	return b2i(c && mark(S1) > 0) | S2
}
func b2i(b bool) int { return S3 }

func GoCap() int {
	gate := make(chan bool)
	out := make(chan int)
	var wg sync.WaitGroup
	r := [2]int{}
	for i := range 2 {
		x := pick(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			y := x
			r[i] = y
		}()
	}
	close(gate)
	wg.Wait()
	_ = out
	return r[0]
}
func CastChanged() int {
	b := &Box{N: S0}
	var v any = b
	b.N = S1
	b.M = 5
	p, ok := v.(*Box)
	_ = ok
	return p.N
}
func FuncList() int {
	var fs []func() int
	for i := range 2 {
		x := pick(i)
		fs = append(fs, func() int { return x })
	}
	return fs[0]()
}
func FuncVar() int {
	var f func() int
	for i := range 2 {
		x := pick(i)
		if i == 0 {
			f = func() int { return x }
		}
	}
	return f()
}
func PtrLoop() int {
	var ps []*int
	for i := range 2 {
		x := pick(i)
		ps = append(ps, &x)
	}
	*ps[0] = S2
	return *ps[1]
}
func StructCopyPtr() int {
	a := Box{N: S0}
	p := &a
	c := *p
	p.N = S1
	return c.N
}

type Emb struct {
	*Box
	X int
}

func EmbPtr() int {
	b := &Box{N: S0}
	e := Emb{Box: b}
	f := e
	f.N = S1
	return e.N
}

type setter interface{ Put(int) }

func (b *Box) Put(n int) { b.N = n }
func Iface() int {
	b := &Box{N: S0}
	var s setter = b
	s.Put(S1)
	return b.N
}
func IfaceEmb() int {
	b := &Box{N: S0}
	e := &Emb{Box: b}
	var s setter = e
	s.Put(S1)
	return b.N
}
func MethodVal() int {
	b := &Box{N: S0}
	f := b.Put
	f(S1)
	return b.N
}
func MethodExpr() int {
	b := &Box{N: S0}
	(*Box).Put(b, S1)
	return b.N
}
func Goto() int {
	i := 0
	x := S0
	y := 0
loop:
	y = x
	x = S1
	i++
	if i < 2 {
		goto loop
	}
	return y
}
func Fall() int {
	x := S0
	switch {
	case x > 0:
		x = S1
		fallthrough
	case false:
		y := x
		x = S2
		return y
	}
	return x
}

type Set[T any] struct{ v T }

func (s *Set[T]) Put(v T) { s.v = v }
func (s *Set[T]) Get() T  { return s.v }
func Gen() int {
	s := &Set[int]{v: S0}
	s.Put(S1)
	return s.Get()
}
func assign[T any](p *T, v T) { *p = v }
func GenPtr() int {
	b := &Box{N: S0}
	assign(&b.N, S1)
	return b.N
}
func vari(xs ...int) int { xs[0] = S2; return xs[1] }
func Vari() int {
	l := []int{S0, S1}
	vari(l...)
	return l[0]
}
func seq(yield func(int) bool) {
	if yield(S0) {
		yield(S1)
	}
}
func RangeFunc() int {
	x := S2
	n := 0
	for v := range seq {
		if n == 0 {
			x = v
		}
		n++
	}
	return x
}
func RangeStr() int {
	x := 0
	l := []int{S0, S1, S2, S3}
	for i := range "aéb" {
		x = l[i]
	}
	return x
}
func RangeAssign() int {
	var i, v int
	l := []int{S0, S1, S2}
	for i, v = range l {
		if i == 1 {
			break
		}
	}
	return v
}
func RangeMutate() int {
	l := []int{S0, S1, S2}
	r := 0
	for i, v := range l {
		if i == 0 {
			l[1] = S3
		}
		if i == 1 {
			r = v
		}
	}
	return r
}
func RangeReslice() int {
	l := []int{S0, S1}
	r := 0
	for i, v := range l {
		l = []int{S2, S3}
		if i == 1 {
			r = v
		}
	}
	return r
}
func AppendCap() int {
	s := make([]int, 1, 4)
	s[0] = S0
	t := append(s, S1)
	t[0] = S2
	return s[0]
}
func AppendCap2() int {
	s := make([]int, 0, 4)
	a := append(s, S0)
	b := append(s, S1)
	_ = b
	return a[0]
}
func NamedDefer() (r int) {
	defer use(&r, S1)
	return S0
}
func NamedDefer2() (r int) {
	defer func() { r = S1 }()
	r = S0
	return
}
func Reverse() int {
	type node struct {
		v    int
		next *node
	}
	c := &node{S0, &node{S1, nil}}
	var prev *node
	for c != nil {
		n := c.next
		c.next, prev = prev, c
		c = n
	}
	return prev.v
}
func SwapEl() int {
	l := []int{S0, S1}
	i, j := 0, 1
	l[i], l[j] = l[j], l[i]
	return l[0]
}
func OpOrder() int {
	x := S0
	x |= func() int { x = S1; return S2 }()
	return x
}
func NestedMap() int {
	m := map[string]map[string]int{"a": {"x": S0}, "b": {"x": S1}}
	m["a"]["x"] = S2
	return m["b"]["x"]
}
func MapStruct() int {
	m := map[string]*Box{"a": {N: S0}}
	b := m["a"]
	m["a"] = &Box{N: S1}
	b.N = S2
	return m["a"].N
}
func StructInMap() int {
	m := map[string]Box{"a": {N: S0}}
	b := m["a"]
	b.N = S1
	return m["a"].N
}
func ForPtr() int {
	b := &Box{N: S0}
	for i := 0; i < 2; i, b.N = i+1, S1 {
	}
	return b.N
}
func PtrToPtrField() int {
	h := &struct{ b *Box }{&Box{N: S0}}
	p := &h.b
	*p = &Box{N: S1}
	return h.b.N
}
func Rec(n int, p *Box) int {
	x := p.N
	if n > 0 {
		p.N = S1
		Rec(n-1, p)
	}
	return x
}
func RecTop() int { return Rec(2, &Box{N: S0}) }
func ChanPtr() int {
	b := &Box{N: S0}
	c := make(chan *Box, 1)
	c <- b
	(<-c).N = S1
	return b.N
}
func SelectSend() int {
	x := S0
	c := make(chan int, 1)
	select {
	case c <- x:
		x = S1
	default:
		x = S2
	}
	return x
}
func PanicVal() int {
	x := S0
	func() {
		defer func() { recover() }()
		x = S1
		var p *Box
		p.N = 1
		x = S2
	}()
	return x
}
func ClosureParam() int {
	x := S0
	run := func(f func()) { f() }
	run(func() { x = S1 })
	return x
}
func Shadow() int {
	x := S0
	if x := S1; x > 0 {
		x = S2
		_ = x
	}
	return x
}
func PtrRecvField() int {
	h := &struct{ B Box }{Box{N: S0}}
	h.B.Put(S1)
	return h.B.N
}
func PtrRecvEl() int {
	l := []Box{{N: S0}}
	l[0].Put(S1)
	return l[0].N
}
func CastPtr() int {
	var v any = &Box{N: S0}
	switch b := v.(type) {
	case *Box:
		b.N = S1
	}
	return v.(*Box).N
}
func ClearMap() int {
	m := map[string]int{"a": S0}
	n := m
	clear(n)
	return m["a"] | S1
}
func FnField() int {
	b := &struct {
		f func(int)
		n int
	}{n: S0}
	b.f = func(v int) { b.n = v }
	b.f(S1)
	return b.n
}
func MinMax() int { x, y := S0, S1; return min(x, y) | max(x, y) }

var glob = map[string]int{"a": S0}
var gl = S1

func Glob() int { return glob["a"] | gl }

type Tree struct {
	L, R *Tree
	V    int
}

func (t *Tree) Ins(k, v int) *Tree {
	if t == nil {
		return &Tree{V: v}
	}
	if k&1 == 0 {
		t.L = t.L.Ins(k>>1, v)
	} else {
		t.R = t.R.Ins(k>>1, v)
	}
	return t
}
func Trees() int {
	var t *Tree
	t = t.Ins(0, S0)
	t = t.Ins(0, S1)
	t = t.Ins(1, S2)
	return t.L.V
}
func MultiLine() int {
	x := S0
	y := mark(
		x) | mark(
		S1)
	return y
}
func Loop2() int {
	r := 0
	for i, x := 0, S0; i < 3; i++ {
		r = x
		x = S1
	}
	return r
}
func CloseLoop() int {
	r := 0
	for i := 0; i < 2; i++ {
		x := S0
		if i == 1 {
			x = S1
		}
		f := func() int { return x }
		x = pick(i)
		r = f()
	}
	return r
}
func Named() (a, b int) { a, b = S0, S1; return b, a }
func Named2() int       { a, _ := Named(); return a }
func Tern(c bool) (r int) {
	if r = S0; c {
		return
	}
	r = S1
	return
}
func Tern2() int { return Tern(false) }

func DeferCap2() (r int) {
	b := &Box{}
	deferCap(b)
	return b.N
}
func deferCap(b *Box) {
	for i := range 2 {
		x := pick(i)
		defer func() { b.N = x }()
	}
}
func deferCap3(b *Box) {
	for i := range 2 {
		x := pick(i)
		defer func() {
			if b.M == 1 {
				b.N = x
			}
			b.M++
		}()
	}
}
func DeferCap3() int {
	b := &Box{}
	deferCap3(b)
	return b.N
}
func DeferCap4() int {
	b := &Box{}
	func() {
		for i := range 2 {
			x := pick(i)
			defer func() {
				if b.M == 1 {
					b.N = mark(x)
				}
				b.M++
			}()
		}
	}()
	return b.N
}
func GoCap2() int {
	gate := make(chan bool)
	done := make(chan bool)
	b := &Box{}
	for i := range 2 {
		x := pick(i)
		go func() {
			<-gate
			if i == 0 {
				b.N = mark(x)
			}
			done <- true
		}()
	}
	close(gate)
	<-done
	<-done
	return b.N
}
func WgCap() int {
	gate := make(chan bool)
	var wg sync.WaitGroup
	b := &Box{}
	for i := range 2 {
		x := pick(i)
		wg.Go(func() {
			<-gate
			if i == 0 {
				b.N = mark(x)
			}
		})
	}
	close(gate)
	wg.Wait()
	return b.N
}
