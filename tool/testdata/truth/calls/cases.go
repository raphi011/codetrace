// Package calls has functions that the test calls one after the other on what they share.
package calls

import (
	"encoding/json"
	"strings"
	"sync"
)

type Box struct{ N, M int }

type Acc struct {
	n    int
	In   Box
	b    *Box
	m    map[string]int
	l    []int
	a    [2]int
	next *Acc
}

func NewAcc() *Acc {
	return &Acc{n: S1, b: &Box{N: S2, M: S3}, m: map[string]int{"a": S4}, l: []int{S5, S6}}
}
func Plain() Acc                { return Acc{n: S7} }
func (a *Acc) PutN()            { a.n = S8 }
func (a *Acc) GetN() int        { return a.n }
func (a *Acc) PutB()            { a.b.N = S9 }
func (a *Acc) GetB() int        { return a.b.N }
func (a *Acc) GetM() int        { return a.b.M }
func (a *Acc) PutM(k string)    { a.m[k] = S10 }
func (a *Acc) Get(k string) int { return a.m[k] }
func (a *Acc) PutL()            { a.l = append(a.l, S11) }
func (a *Acc) GetL(i int) int   { return a.l[i] }
func (a *Acc) SetL(i int)       { a.l[i] = S12 }
func (a *Acc) PutA(i int)       { a.a[i] = S13 }
func (a *Acc) GetA(i int) int   { return a.a[i] }
func (a *Acc) PutIn()           { a.In.N = S14 }
func (a *Acc) Swap() int {
	was := a.n
	a.n = S15
	return was
}
func (a *Acc) Keep(b *Box) { a.b = b }
func (a *Acc) Link(b *Acc) { a.next = b }
func (a *Acc) Next() int   { return a.next.n }
func (a *Acc) Sum() (r int) {
	for _, x := range a.l {
		r |= x
	}
	return
}
func (a *Acc) Local() int {
	a.PutN()
	return a.GetN()
}
func SetBox(b *Box)              { b.N = S16 }
func GetBox(b *Box) int          { return b.N }
func SetInt(p *int)              { *p = S17 }
func GetInt(p *int) int          { return *p }
func SetAt(l []int, i int)       { l[i] = S18 }
func GetAt(l []int) int          { return l[0] }
func SetIn(m map[string]int)     { m["a"] = S19 }
func GetIn(m map[string]int) int { return m["a"] }
func MakeList() []int            { return []int{S20, S21} }
func Later() func()              { b := &Box{N: S22}; shared = b; return func() { b.N = S23 } }
func Shared() int                { return shared.N }
func Hidden() int                { b := &Box{N: S24}; b.N = S25; return b.N }
func Closed() (func(), func() int) {
	n := S26
	return func() { n = S27 }, func() int { return n }
}

var shared *Box
var pool sync.Pool

func Give() { pool.Put(&Box{N: S28}) }
func Take() int {
	b, ok := pool.Get().(*Box)
	if !ok {
		return S28
	}
	return b.N
}
func Send(c chan *Box)  { c <- &Box{N: S29} }
func Bytes() []byte     { return []byte(strings.Repeat("a", S30)) }
func Fill(b *Box)       { _ = json.Unmarshal([]byte(`{"M": 0}`), b) }
func (b *Box) Set()     { b.N = S31 }
func (b *Box) Get() int { return b.N }

type setter interface{ Set() }

func Via(s setter) { s.Set() }

type Wrap struct{ *Box }

type List[T any] struct{ l []T }

func (l *List[T]) Add(x T)    { l.l = append(l.l, x) }
func (l *List[T]) At(i int) T { return l.l[i] }
func AddTo(l *List[int])      { l.Add(S32) }
func First(l *List[int]) int  { return l.At(0) }
func Fail(b *Box) (err error) {
	defer func() { recover() }()
	b.N = S33
	panic(b)
}
func Throw()               { panic(&Box{N: S34}) }
func Keyed() map[*Box]bool { return map[*Box]bool{{N: S35}: true} }

// The test gives a pointer to a part of the other one, which nothing here tells.
func PartN(p *int, b *Box) int {
	*p = S20
	b.N = S21
	return *p
}
func PartOf(p *int, b *Box) int {
	b.N = S22
	*p = S23
	return b.N
}
func PartL(p *int, l []int) int {
	*p = S24
	l[0] = S25
	return *p
}
