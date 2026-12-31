package library

import (
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

type Box struct{ N, M int }
type Arr struct{ A [2]int }
type myErr struct{ n int }

func (e *myErr) Error() string { return "e" }

func L1() int {
	b := []byte{S0, S0}
	io.ReadFull(strings.NewReader("\x02\x02"), b)
	return int(b[0])&^2 | S1
}
func L2() int {
	e := &myErr{S0}
	var t *myErr
	errors.As(error(e), &t)
	t.n = S1
	return e.n
}
func L3() int {
	var o sync.Once
	b := &Box{N: S0}
	o.Do(func() { b.N = S1 })
	return b.N
}
func L4() int {
	l := []*Box{{N: S0}, {N: S1}}
	slices.Reverse(l)
	return l[0].N
}
func L5() int {
	l := []*Box{{N: S0}}
	for _, b := range slices.Backward(l) {
		b.N = S1
	}
	return l[0].N
}
func L6() int {
	var m sync.Map
	b := &Box{N: S0}
	m.Store("a", b)
	v, _ := m.Load("a")
	v.(*Box).N = S1
	return b.N
}
func L7() int {
	c := slices.Clone([]*Box{{N: S0}})
	d := slices.Concat(c, c)
	d[1].N = S1
	return c[0].N
}
func L8() int {
	var p atomic.Pointer[Box]
	b := &Box{N: S0}
	p.Store(b)
	p.Load().N = S1
	return b.N
}
func L9() int {
	l := []Box{{M: 2, N: S0}, {M: 1, N: S1}}
	sort.Slice(l, func(i, j int) bool { return l[i].M < l[j].M })
	return l[0].N
}
func L10() int {
	b := &Box{N: S0}
	e := errors.Join(&holdErr{b})
	var h *holdErr
	errors.As(e, &h)
	h.b.N = S1
	return b.N
}

type holdErr struct{ b *Box }

func (*holdErr) Error() string { return "" }

type Lock struct {
	sync.Mutex
	Box
}

func L11() int {
	l := &Lock{Box: Box{N: S0}}
	l.Lock()
	l.N = S1
	l.Unlock()
	return l.N
}
func C1() int {
	c := make(chan int, 2)
	x := S0
	select {
	case v, ok := <-c:
		_ = ok
		x = v
	default:
		x = S1
	}
	return x
}
func C2() int {
	var x int
	c := make(chan int, 1)
	c <- S0
	x = S1
	select {
	case x = <-c:
	}
	return x
}
