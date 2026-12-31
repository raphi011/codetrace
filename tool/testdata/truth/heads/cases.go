// Package heads has what the head of a statement reads before other parts of it change that, and lists and maps of libraries.
package heads

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"unsafe"
)

type Box struct {
	N, M int
	L    []int
	K    map[string]int
	Next *Box
}

func (b *Box) jump(n int) bool { b.N = n; return true }
func (b *Box) put(n int) bool  { b.K["a"] = n; b.L[0] = n; return true }
func (b *Box) get() int        { return b.N }
func fresh() *Box              { return &Box{N: S0, M: S1, L: []int{S2, S3}, K: map[string]int{"a": S4}} }
func change(p *int, n int) bool {
	*p = n
	return true
}
func run(f func()) bool { f(); return true }
func apart(f func()) bool {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		f()
	}()
	wg.Wait()
	return true
}

func H1() int {
	b := fresh()
	if x := b.N | S10; b.jump(S11) {
		return x
	}
	return 0
}
func H2() int {
	b := fresh()
	if x, ok := b.K["a"]; ok && b.put(S11) {
		return x
	}
	return 0
}
func H3() int {
	b := fresh()
	if x := b.L[0]; b.put(S11) {
		return x | b.L[0]
	}
	return 0
}
func H4() int {
	n := S5
	if x := n; run(func() { n = S6 }) {
		return x
	}
	return n
}
func H5() int {
	b := fresh()
	if x := b.N; !b.jump(S11) {
		return 0
	} else if y := b.N; b.jump(S12) {
		return x | y
	}
	return 0
}
func H6() int {
	b := fresh()
	if x := b.N; !b.jump(S11) {
		return 0
	} else {
		return x
	}
}
func H7() int {
	b := fresh()
	if x := b.N; b.jump(S11) {
		if y := b.N; b.jump(S12) {
			if z := b.N; b.jump(S13) {
				return x | y | z
			}
		}
	}
	return 0
}
func H8() int {
	b := fresh()
	if x := b.N; apart(func() { b.N = S11 }) {
		return x
	}
	return 0
}
func H9() int {
	b := fresh()
	if x := b.N; x > 0 &&
		b.jump(S11) {
		return x
	}
	return 0
}
func H10() int {
	b := fresh()
	if b.N = S10; b.jump(S11) {
		return b.N
	}
	return 0
}
func H11() int {
	if x := S10; change(&x, S11) {
		return x
	}
	return 0
}
func H12() int {
	b := fresh()
	switch x := b.N; {
	case b.jump(S11):
		return x
	}
	return 0
}
func H13() int {
	b := fresh()
	switch x := b.N; b.jump(S11) {
	case b.jump(S12):
		return x | b.N
	}
	return 0
}
func H14() int {
	b := fresh()
	var v any = b.N
	switch x := v.(type) {
	case int:
		b.jump(S11)
		v = S12
		return x
	}
	return 0
}
func H15() int {
	b := fresh()
	for x := b.N; b.jump(S11); {
		return x
	}
	return 0
}
func H16() int {
	b := fresh()
	r := 0
	for i, x := 0, b.N; i < 2 && b.jump(S11); i, x = i+1, b.M {
		r |= x
		b.M = S12
	}
	return r
}
func H17() int {
	b := fresh()
	r := 0
	for i := 0; i < 2 && b.jump(S11); i++ {
		if x := b.N; b.jump(S12) {
			r |= x
		}
	}
	return r
}
func H18() int {
	b := fresh()
	c := make(chan int, 1)
	select {
	case c <- both(b.N, b.jump(S11)):
		return b.N
	}
}
func both(n int, _ bool) int { return n }

func hand(gate, done chan bool, n int) {
	<-gate
	probe(1, n)
	close(done)
}
func H19() int {
	b := fresh()
	gate, done := make(chan bool), make(chan bool)
	go hand(gate, done, b.N)
	b.N = S11
	x := b.M
	close(gate)
	<-done
	return x
}
func H20() int {
	b := fresh()
	func() {
		defer probe(2, b.N)
		b.N = S11
	}()
	return b.N
}

func (b *Box) rounds(yield func(int) bool) {
	for i := range 3 {
		if !yield(i) {
			b.N = S11
			return
		}
	}
}
func H21() int {
	b := fresh()
	for range b.rounds {
		return b.N
	}
	return 0
}
func H22() int {
	b := fresh()
	x := 0
	for range b.rounds {
		x = b.N
		break
	}
	return x
}
func H23() (r int) {
	b := fresh()
	defer func() { b.N = S11 }()
	return b.N
}
func H24() int {
	b := fresh()
	b.jump(S11)
	if x := b.N; x > 0 {
		return x
	}
	return 0
}
func H25() int {
	b := fresh()
	if n := (Box{N: S10}); n.jump(S11) {
		return n.N
	}
	return b.N
}
func H26() int {
	b := fresh()
	if c := b; c.jump(S11) {
		return c.N
	}
	return 0
}
func H27() int {
	b := fresh()
	if c := b.Next; c == nil {
		b.Next = &Box{N: S10}
		if c := b.Next; run(func() { b.Next = &Box{N: S11} }) {
			return c.N
		}
	}
	return 0
}
func H28() int {
	x, y := S10, S11
	for i := 0; i < 2 && run(func() { x = x }); i++ {
		x, y = y, x
	}
	return x
}
func H29() int {
	b := fresh()
	for i := 0; i < 2 && b.jump(S11); i++ {
		b.L[0] = b.N
		b.L[1] = S12
	}
	return b.L[0]
}
func H30() int {
	l := []int{S10, S11}
	x := S12
	for i := 0; i < 2 && run(func() { x = l[1] }); i++ {
		l[0], l[1] = x, l[0]
	}
	return x | l[0]
}

func H31() int {
	b := fresh()
	f := func() any { return b.N }
	switch x := f().(type) {
	case int:
		return x
	}
	return 0
}
func boxed(b *Box) any { return b.M }
func H32() int {
	b, r := fresh(), 0
	for i := 0; i < 2; i++ {
		switch x := boxed(b).(type) {
		case string:
			return 0
		case int:
			b.M = S11
			r |= x
		}
	}
	return r
}
func H33() int {
	b := fresh()
	switch x := boxed(b).(type) {
	case int:
		y := boxed(&Box{M: S10})
		return x | y.(int)
	}
	return 0
}

func B1() int {
	l := []int{S0, S1}
	sort.Sort(sort.Reverse(sort.IntSlice(l)))
	return l[0]
}
func B2() int {
	l := []int{S0, S1}
	x := sort.Reverse(sort.IntSlice(l))
	sort.Sort(x)
	return l[0]
}
func B3() int {
	l := []int{S1, S0}
	sort.IntSlice(l).Sort()
	return l[0]
}
func B4() int {
	l := []int{S1, S0}
	var i sort.Interface = sort.IntSlice(l)
	sort.Sort(i)
	return l[0]
}

type byN struct{ sort.IntSlice }

func B5() int {
	l := []int{S1, S0}
	sort.Sort(byN{l})
	return l[0]
}
func B6() int {
	l := []int{S1, S0}
	type local struct{ sort.IntSlice }
	sort.Stable(sort.Interface(local{l}))
	return l[0]
}
func text(s string) (n int) {
	fmt.Sscan(s, &n)
	return
}
func B7() int {
	v := url.Values{"a": {fmt.Sprint(S0)}}
	v.Set("a", fmt.Sprint(S1))
	return text(v["a"][0])
}
func B8() int {
	v := http.Header{"A": {fmt.Sprint(S0)}}
	v.Set("A", fmt.Sprint(S1))
	return text(v["A"][0])
}
func B9() int {
	b := fresh()
	*(*int)(unsafe.Pointer(b)) = S11
	return b.N
}
func B10() int {
	b := fresh()
	unsafe.Slice(&b.N, 2)[1] = S11
	return b.M
}
func B11() int {
	l := []int{S0, S1}
	*unsafe.SliceData(l) = S11
	return l[0]
}
func B12() int {
	b := fresh()
	clear(b.K)
	b.K["b"] = S11
	return b.K["a"] | b.K["b"]
}
func B13() int {
	x := []int{S0, S1}
	b := Box{L: x}
	json.Unmarshal([]byte(`{"L":[1]}`), &b)
	x[0] = S11
	return b.L[0]
}

func first(l []int) int { probeS(3, l); return l[0] }
func B14() int {
	l := []int{S0, S1}
	l[0] = S11
	return first(l)
}
func B15() int {
	b := fresh()
	b.L[1] = S11
	l := b.L
	b.L[0] = S12
	return first(l)
}

func B16() int {
	l := []int{S0, S1}
	f := sort.IntSlice(l).Swap
	f(0, 1)
	return l[0]
}
