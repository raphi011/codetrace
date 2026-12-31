// Package origins has a function for each way to be wrong about where a value came from. Many values are equal, as that
// must never be a reason.
package origins

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type Box struct {
	N    int
	Name string
	Next *Box
}

type Pair struct{ A, B int }

var Rate = 7

var limit = 5

func Same(a, b int) int {
	x := a
	y := b
	_ = x
	return y
}

func Shadow(a int) int {
	x := 3
	if a > 0 {
		x := a
		x++
		_ = x
	}
	return x
}

func Reassign(a, b int) int {
	x := a
	x = b
	r := x
	x = a
	_ = x
	return r
}

func Branch(a, b int) int {
	x := a
	if b > 100 {
		x = b
	}
	return x
}

func Loop(list []int) int {
	last := 0
	for _, v := range list {
		if v > 1 {
			last = v
		}
	}
	return last
}

func Fib(n int) int {
	a, b := 0, 1
	for i := 0; i < n; i++ {
		a, b = b, a+b
	}
	return a
}

func Twice(a, b int) (int, int) { return b, a }

func Swap(a, b int) int {
	x, y := Twice(a, b)
	_ = x
	return y
}

func Early(a int) int {
	if a == 1 {
		return 1
	}
	if a > 1 {
		return a
	}
	return 1
}

func Fact(n int) int {
	if n <= 1 {
		return 1
	}
	return n * Fact(n-1)
}

func id(n int) int { return n }

func OneLine(a, b int) int {
	return id(a) - id(b)
}

func Maybe(a, b int) bool { return id(a) > 0 || id(b) > 0 }

func Closure(a int) int {
	n := a
	add := func(d int) { n += d }
	add(2)
	add(2)
	return n
}

func Captured(a int) int {
	n := a
	f := func() int { return n }
	return f()
}

func Makers() int {
	mk := func(n int) func() int { return func() int { return n } }
	f, g := mk(4), mk(4)
	_ = f()
	return g()
}

func Pointer(a, b int) int {
	x := a
	p := &x
	*p = b
	return x
}

func Alias(a, b int) int {
	p := &Box{N: a}
	q := p
	q.N = b
	return p.N
}

func Other(a, b int) int {
	p := &Box{N: a}
	q := &Box{N: a}
	q.N = b
	return p.N
}

func set(b *Box, n int) { b.N = n }

func Mutated(a, b int) int {
	p := &Box{N: a}
	set(p, b)
	return p.N
}

func Given(p, q *Box, n int) int {
	p.N = 1
	q.N = n
	return p.N
}

func Copy(a, b int) int {
	p := Box{N: a}
	q := p
	q.N = b
	return p.N
}

func Whole(a, b int) int {
	p := &Box{N: a}
	*p = Box{N: b}
	return p.N
}

func Linked(a, b int) int {
	p := &Box{Next: &Box{N: a}}
	p.Next = &Box{N: b}
	return p.Next.N
}

func Missing() int {
	p := &Box{Name: "none"}
	return p.N
}

func Lists(a, b int) int {
	s := []int{a, b}
	t := s
	t[0] = b
	return s[1]
}

func Changed(a, b int) int {
	s := []int{a, b}
	t := s
	t[0] = b
	return s[0]
}

func Shared(a, b int) int {
	s := make([]int, 0, 4)
	s = append(s, a)
	t := append(s, a)
	u := append(s, b)
	_ = u
	return t[1]
}

func Grown(a, b int) int {
	var s []int
	s = append(s, a)
	s = append(s, b)
	return s[0]
}

func Slice(a, b int) int {
	s := []int{a, b}
	t := s[1:]
	return t[0]
}

func Map(a, b int) int {
	m := map[string]int{"x": a}
	m["y"] = b
	return m["x"]
}

func Sorted(a, b int) int {
	s := []int{a, b}
	sort.Ints(s)
	return s[0]
}

func Decoded(a int) int {
	p := &Box{N: a}
	_ = json.Unmarshal([]byte(`{"N": 9}`), p)
	return p.N
}

func Tasks(a, b int) int {
	p := &Box{N: a}
	write := func() { p.N = b }
	var wg sync.WaitGroup
	wg.Go(write) // no event of this goroutine is between the write and the end
	wg.Wait()
	return p.N
}

// TasksDone has an event after the write and before it reads.
func TasksDone(a, b int) int {
	p := &Box{N: a}
	write := func() { p.N = b }
	var wg sync.WaitGroup
	wg.Go(write)
	wg.Wait()
	n := 0
	n += p.N
	return n
}

// TasksLate reads before another goroutine writes, and that writes before the statement is over.
func TasksLate(a, b int) bool {
	p := &Box{N: a}
	write := func() { p.N = b }
	ok := p.N == a && pass(write) && b > 0
	return ok
}

func pass(write func()) bool {
	var wg sync.WaitGroup
	wg.Go(write)
	wg.Wait()
	return true
}

func work(p *Box, n int) { p.N = n }

func Started(a, b int) int {
	p := &Box{N: a}
	done := make(chan bool)
	run := func() {
		work(p, b)
		done <- true
	}
	go run()
	<-done
	time.Sleep(20 * time.Millisecond) // so the other one ends first, and each recording is the same
	return p.N
}

func Channel(a int) int {
	c := make(chan int, 1)
	c <- a
	return <-c
}

func Deferred(a int) (n int) {
	defer func() { n++ }()
	return a
}

func Caught(a int) (n int) {
	defer func() {
		if recover() != nil {
			n = a
		}
	}()
	return a / (a - a)
}

func Conv(a int) int64 { return int64(a) * 2 }

func Text(a int) string { return strings.Repeat("ab", a) }

func Global(a int) int { return a * limit }

func Exported(a int) int { return a * Rate }

func Pairs(a, b int) int {
	p := Pair{a, b}
	p.A = 5
	return p.B
}

func Array(a, b int) int {
	x := [2]int{a, b}
	y := x
	y[1] = a
	return x[1]
}

type doer interface{ Do(n int) int }

type real struct{}

func (real) Do(n int) int { return n + 1 }

func Dynamic(a int) int {
	var d doer = real{}
	return d.Do(a)
}

func Outside(d interface{ Do(int) int }, a int) int { return d.Do(a) }

func Hook(f func(*Box), a int) int {
	p := &Box{N: a}
	f(p)
	return p.N
}

func Untouched(f func(), a int) int {
	p := &Box{N: a}
	f()
	return p.N
}

func Login(password string) string {
	token := password
	return token
}

func Rounds(n int) int {
	fs := []func() int{}
	for i := range n {
		fs = append(fs, func() int { return i })
	}
	return fs[1]()
}

func Labels(n int) string {
	s := ""
	for i := range n {
		s = fmt.Sprint(i) + s
	}
	return s
}

func Chain(a, b int) int {
	p := &Box{N: a, Next: &Box{N: b}}
	for p.Next != nil {
		p = p.Next
	}
	return p.N
}

func Inside(a, b int) int {
	p := &Box{N: a}
	return p.N + grow(p, b)
}

func grow(p *Box, n int) int {
	p.N += n
	return p.N
}

func Var(a int) int {
	var x int
	if a > 10 {
		x = a
	}
	return x
}

func Pick(a int) string {
	switch n := a + 1; n {
	case 2:
		return "two"
	default:
		return "many"
	}
}

func Generic(a, b int) int { return first(a, b) }

func first[T any](a, b T) T { return a }

func Spread(a, b int) int {
	s := []int{a}
	s = append(s, []int{b, a}...)
	return s[1]
}

func Header(a int) int {
	n := 0
	for i := id(a); i < id(4); i = id(i) + 1 {
		n = i
	}
	return n
}

func Stored(a, b int) int {
	p := &Box{N: a}
	kept = p
	Bump(b)
	return p.N
}

var kept *Box

func Bump(n int) { kept.N = n }

func Grid(n int) int {
	last, seen := 0, 0
	for i := range n {
		for j := range n + 1 {
			last = i*10 + j
			seen = 1
		}
	}
	return last + seen
}
