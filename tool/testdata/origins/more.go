package origins

import (
	_ "embed"
	"errors"
	"slices"
	"sort"
	"strconv"
)

type Outer struct {
	Box
	Tags []string
	Seen map[string]int
	List []Box
	Ptrs []*Box
}

// Bumpy changes its loop variable in the body.
func Bumpy(n int) int {
	last := 0
	for i := 0; i < n; i++ {
		last = i
		i++
	}
	return last
}

func Jump(a int) int {
	x := a
again:
	if x < 10 {
		x = x * 2
		goto again
	}
	return x
}

func Promoted(a, b int) int {
	o := Outer{Box: Box{N: a}}
	o.N = b
	return o.Box.N
}

func PromotedPtr(a, b int) int {
	o := &Outer{Box: Box{N: a}}
	q := &o.Box
	q.N = b
	return o.N
}

func byValue(b Box, n int) int {
	b.N = n
	return b.N
}

func Value(a, b int) int {
	p := Box{N: a}
	byValue(p, b)
	return p.N
}

func (b Box) With(n int) Box {
	b.N = n
	return b
}

func (b *Box) Set(n int) *Box {
	b.N = n
	return b
}

func Methods(a, b, c int) int {
	p := Box{N: a}
	q := p.With(b)
	p.Set(c).Set(a + 1)
	return q.N*100 + p.N
}

func Tally(words []string) int {
	m := map[string]int{}
	for _, w := range words {
		m[w]++
	}
	return m["a"]
}

func Deleted(a int) int {
	m := map[string]int{"x": a}
	delete(m, "x")
	return m["x"]
}

func Cleared(a int) int {
	m := map[string]int{"x": a}
	clear(m)
	return m["x"]
}

func Copied(a, b int) int {
	s := []int{a, a}
	copy(s, []int{b})
	return s[0]
}

func parse(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, errors.New("no number")
	}
	return n, nil
}

func Errs(s, t string) (int, error) {
	n, err := parse(s)
	if err != nil {
		n, err = parse(t)
	}
	return n, err
}

func Sort(list []Box) int {
	slices.SortFunc(list, func(x, y Box) int { return x.N - y.N })
	return list[0].N
}

func SortKeys(m map[string]int) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

func panics(b *Box, n int) int {
	defer func() { _ = recover() }()
	b.N = n
	panic("stop")
}

func Recovered(a, b int) int {
	p := &Box{N: a}
	x := panics(p, b)
	return p.N + x
}

func Nested(a, b int) int {
	o := &Outer{List: []Box{{N: a}, {N: a + 1}}}
	o.List[1].N = b
	for i := range o.List {
		o.List[i].N += 10
	}
	return o.List[1].N
}

func NestedPtr(a, b int) int {
	o := &Outer{Ptrs: []*Box{{N: a}, {N: a + 1}}}
	for _, p := range o.Ptrs {
		p.N = p.N + b
	}
	return o.Ptrs[0].N
}

func RangeCopy(a, b int) int {
	o := &Outer{List: []Box{{N: a}, {N: a}}}
	for _, p := range o.List {
		p.N = b
	}
	return o.List[0].N
}

func Iface(a, b int) int {
	var v any = &Box{N: a}
	if p, ok := v.(*Box); ok {
		p.N = b
	}
	return v.(*Box).N
}

func Switch(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case *Box:
		return x.N
	}
	return 0
}

type Store struct{ boxes map[string]*Box }

func (s *Store) Put(k string, b *Box) { s.boxes[k] = b }
func (s *Store) Get(k string) *Box    { return s.boxes[k] }

func Stores(a, b int) int {
	s := &Store{boxes: map[string]*Box{}}
	s.Put("a", &Box{N: a})
	s.Put("b", &Box{N: b})
	s.Get("a").N = a + 1
	return s.Get("a").N
}

func Loopy(n int) int {
	p := &Box{}
	for i := 0; i < n; i++ {
		q := &Box{N: i, Next: p}
		p = q
	}
	return p.Next.N
}

func Walk(b *Box) int {
	n := 0
	for p := b; p != nil; p = p.Next {
		n += p.N
	}
	return n
}

func Method(a, b int) int {
	p := &Box{N: a}
	f := p.Set
	f(b)
	return p.N
}

func DeferArg(a, b int) (n int) {
	p := &Box{N: a}
	defer p.Set(a)
	p = &Box{N: b}
	return p.N
}

func DeferLoop(a int) int {
	p := &Box{N: a}
	func() {
		for i := range 3 {
			defer p.Set(i)
		}
	}()
	return p.N
}

func Redeclared(a int) int {
	x, y := a, 1
	x, z := y, x
	return x*10 + z
}

func Compound(a, b int) int {
	x := a
	x -= b
	x *= x
	return x
}

func Interleaved(a int) int {
	p := &Box{N: a}
	x := p.N
	p.N = x + 1
	y := p.N
	p.N = y + x
	return p.N
}

func Recur(b *Box, n int) int {
	b.N = n
	if n > 0 {
		Recur(b, n-1)
	}
	return b.N
}

func Local(n int) int {
	x := n
	if n > 0 {
		Local(n - 1)
	}
	return x
}

func SwapFields(a, b int) int {
	p := &Pair{A: a, B: b}
	p.A, p.B = p.B, p.A
	return p.A
}

func AddrField(a, b int) int {
	p := &Pair{A: a, B: a}
	q := &p.B
	*q = b
	return p.B
}

func Cond(a, b int) int {
	x := a
	if y := b; y > a {
		x = y
	} else if z := y + 1; z > 0 {
		x = z
	}
	return x
}

func Min(a, b int) int { return min(a, b) }

func LenOf(s []int) int { return len(s) }

func Late(a int) int {
	var f func(int) int
	x := a
	f = func(n int) int {
		if n == 0 {
			return x
		}
		x++
		return f(n - 1)
	}
	return f(2)
}

func Appended(a, b int) int {
	o := &Outer{}
	o.List = append(o.List, Box{N: a})
	o.List = append(o.List, Box{N: b})
	o.List[0].N = b + 1
	return o.List[1].N
}

func Break(list []int, want int) int {
	found := -1
	for i, v := range list {
		if v == want {
			found = i
			break
		}
	}
	return found
}

func Two(a, b int) (int, int) {
	p := &Pair{A: a}
	x := p.A
	p.A = b
	return x, p.A
}

func Assert(v any) int {
	n, ok := v.(int)
	if !ok {
		return n
	}
	return n + 1
}

func get(a int) any { return &Box{N: a} }

func AssertCall(a int) (int, bool) {
	p, ok := get(a).(*Box)
	return p.N, ok
}

func add(a, b int) int { return a + b }

func Again(a, b int) int {
	x := a
	x = add(x, b)
	x = add(x, b)
	return x
}

func Counted(n int) int {
	m := map[string]int{}
	for range n {
		m["n"] = add(m["n"], 2)
	}
	return m["n"]
}

// Wrapped is given a stand-in that calls real.Do itself and returns something else.
func Wrapped(d doer, a int) int { return d.Do(a) }

type keeper interface {
	Keep(b *Box)
	Poke()
}

func Kept(k keeper, a int) int {
	p := &Box{N: a}
	k.Keep(p)
	k.Poke()
	return p.N
}

func put(b *Box, n int) { b.N = n }

func Many(n int) int {
	p := &Box{}
	for i := range n {
		put(p, i)
	}
	return p.N
}

type Account struct{ Name, Password string }

func SignUp(name, word string) *Account {
	a := &Account{Name: name, Password: word}
	return a
}

func Literal(a, b int) int {
	return func(x, y int) int { return y }(a, b)
}

func Inner(a, b int) int {
	x := a
	func() {
		x := b
		_ = x
	}()
	return x
}

func Outer2(a, b int) int {
	x := a
	func() { x = b }()
	return x
}

func PtrPtr(a, b int) int {
	p := &Box{N: a}
	pp := &p
	*pp = &Box{N: b}
	return p.N
}

func Struct(a, b int) Pair {
	p := Pair{A: a}
	q := p
	p.B = b
	q.B = a
	return p
}

// Hold returns a box and a function that changes it, which Use gets back from the test.
func Hold() (*Box, func(int)) {
	b := &Box{}
	return b, func(n int) { b.N = n }
}

func Use(b *Box, set func(int), n int) int {
	b.N = 1
	set(n)
	return b.N
}

type byN []*Box

func (s byN) Len() int           { return len(s) }
func (s byN) Less(i, j int) bool { return s[i].N < s[j].N }
func (s byN) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

// Seen passes its box through a library to Swap.
func Seen(a, b int) int {
	l := []*Box{{N: b}, {N: a}}
	sort.Sort(byN(l))
	return l[0].N
}

func Keys(a, b int) int {
	m := map[int]int{0x10: a}
	m[16] = b
	return m[0x10]
}

func Runes(a, b int) int {
	m := map[rune]int{'a': a}
	m[97] = b
	return m['a']
}

func Any(a, b int) int {
	m := map[any]int{1: a}
	m[int64(1)] = b
	return m[1]
}

func Filled(a int) byte {
	b := []byte{1, 2, 3}
	_ = strconv.AppendInt(b[:0], int64(a), 10)
	return b[0]
}

// Heads reads in the head of a loop, where only the calls are recorded.
func Heads(a, b int) int {
	p := &Box{N: a}
	n := 0
	for p.Left() > 0 {
		p.N -= b
		n++
	}
	return n
}

func (b *Box) Left() int { return b.N }

func HeadCount(n int) int {
	last := 0
	for i := n; id(i) > 0; i-- {
		last = i
	}
	return last
}

//go:embed motto.txt
var motto string

func Embedded() string {
	x := motto
	return x
}

func Cast(a, b int) *Box {
	p := &Box{N: a}
	var v any = p
	p.N = b
	q, ok := v.(*Box)
	_ = ok
	return q
}

func CastNot(a int) int {
	var v any = "a"
	n, _ := v.(int)
	return n
}

func said(v bool) bool { return v }

func Skipped(c bool) (out bool) {
	defer said(true)
	return tells(c && said(true))
}
func tells(v bool) bool { return v }

func Letters() int {
	n := 0
	for i := range "h\u00e9llo" {
		n = i
	}
	return n
}

func Middle(a, b, c int) int {
	l := []int{a, b, c}
	l[len(l)-1] = 5
	return l[len(l)/2]
}

func Held(a, b int) int {
	v := Box{N: a}
	get := v.Got
	v.N = b
	return get()
}

func (b Box) Got() int { return b.N }
