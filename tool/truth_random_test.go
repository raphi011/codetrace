package main

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// dice writes a program for truthModule by chance: assignments, pointers, lists, maps, arrays, closures, defers, methods and
// interfaces in any order, where what each value comes from is hard to tell by hand. Variables have a letter for their type.
type dice struct {
	*rand.Rand
	out    []string
	scopes []map[string]byte
	deep   int
	last   *int // name, constant and probe
	lit    *int
	id     *int
	funcs  *[]diceFn
	old    bool // before loops over functions
	loose  bool // something changes the tables
}
type diceFn struct {
	name string
	ps   string // the letters of its parameters
}

// i int, p *Box, s []int, m map[string]int, l []*Box, v Box, q *int, b []Box, o *Out, M map[string]*Box, a [2]int, e *Emb,
// d Alt, k *Link
const diceTypes = `package %s

import (
	"runtime"
	"sort"
	"sync"
	"unsafe"
)

var _ = sort.Ints
var _ unsafe.Pointer

func (b *Box) change(n int) bool {
	b.N = n
	return true
}
func setAt(s []int, i, n int) bool {
	s[i] = n
	return true
}
func setIn(m map[string]int, k string, n int) bool {
	m[k] = n
	return true
}
func seen(id, v int) bool     { return true }
func one(i int) int           { return i }
func does2(f func() any) any { return f() }
func does(f func()) bool {
	f()
	return true
}
func hand(id int, gate, done chan bool, n int) {
	<-gate
	probe(id, n)
	close(done)
}

// rounds changes the box when the loop is left.
func (b *Box) rounds(n int) func(func(int) bool) {
	return func(yield func(int) bool) {
		for i := 0; i < 2; i++ {
			if !yield(i) {
				b.N = n
				return
			}
		}
	}
}

// Acc is what the test calls methods of, see diceCalls.
type Acc struct {
	n int
	b *Box
	m map[string]int
	l []int
	a [2]int
	v Box
}

func NewAcc() *Acc {
	return &Acc{n: S1, b: &Box{N: S2, M: S3}, m: map[string]int{"a": S4, "b": S5}, l: []int{S6, S7}, a: [2]int{S8, S9}, v: Box{S10, S11}}
}

type Cell[T any] struct{ V T }

func (c *Cell[T]) Set(v T) { c.V = v }

func pick[T any](a, b T, first bool) T {
	if first {
		return a
	}
	return b
}

type Holder struct {
	setter
	N int
}

func each(s []int) func(func(int) bool) {
	return func(yield func(int) bool) {
		for _, x := range s {
			if !yield(x) {
				return
			}
		}
	}
}

func last(f func()) {
	c := make(chan bool)
	go func() {
		defer close(c)
		f()
		runtime.Goexit()
	}()
	<-c
}

func group(f func()) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		f()
	}()
	wg.Wait()
}

type Box struct{ N, M int }

func (b *Box) Set(n int) { b.N = n }
func (b *Box) Add(n int) int {
	b.M |= n
	return b.M
}
func (b Box) Get() int { return b.N }

// Alt has the fields of Box.
type Alt Box

func (a *Alt) Set(n int) { a.N = n }
func (a Alt) Get() int   { return a.M }

// Yes is what a condition can be, too.
type Yes bool

func (b *Box) more(n int) Yes {
	b.N |= n
	return b.N > 0
}

// turns has heads whose conditions are of any such type.
func turns[T ~bool](b *Box, x, y int, ask func() T) int {
	for b.N = x; ask(); b.N = y {
	}
	switch b.M |= x; ask() {
	case true:
		b.M = y
	}
	if b.N |= y; ask() {
		return b.N | b.M
	}
	return b.N
}

type Num int

func (n *Num) Put(v int) { *n |= Num(v) }

type Emb struct {
	Box
	Has *Alt
}

type Out struct {
	A Box
	P *Box
	S []int
	R [2]int
	C Num
}

type Link struct {
	N    int
	Next *Link
}

type (
	setter interface{ Set(int) }
	getter interface{ Get() int }
)

func doSet(s setter, n int)     { s.Set(n) }
func doGet(g getter) int        { return g.Get() }
func wrap(f func())             { f() }
func id(n int) int              { return n }
func both(a, b int) (int, int)  { return b, a }
func cond(i int) bool           { return i == 1 }
func reversed(c *Link) *Link {
	var prev *Link
	for c != nil {
		prev, c, c.Next = c, c.Next, prev
	}
	return prev
}
func sum(c *Link) int {
	n := 0
	for ; c != nil; c = c.Next {
		n |= c.N
	}
	return n
}

func named(a, b, c int) (r int) {
	defer func() { r |= a }()
	r = a
	if c == 1 {
		return b
	} else if c == 2 {
		r |= b
	}
	return
}

func wait(f func()) {
	c := make(chan bool)
	go func() {
		f()
		c <- true
	}()
	<-c
}

`

func (d *dice) w(f string, a ...any) { d.out = append(d.out, fmt.Sprintf(f, a...)) }
func (d *dice) name() string         { *d.last++; return fmt.Sprint("x", *d.last) }
func (d *dice) c() string            { *d.lit++; return fmt.Sprint("S", *d.lit%50) }
func (d *dice) one(l ...string) string {
	return l[d.IntN(len(l))]
}

// of is a variable of a type, or empty.
func (d *dice) of(t byte) string {
	var l []string
	for _, s := range d.scopes {
		for _, n := range slices.Sorted(maps.Keys(s)) {
			if s[n] == t {
				l = append(l, n)
			}
		}
	}
	if l == nil {
		return ""
	}
	return d.one(l...)
}
func (d *dice) add(t byte, e string) string {
	n := d.name()
	d.w("%s := %s", n, e)
	d.w("_ = %s", n)
	d.scopes[len(d.scopes)-1][n] = t
	return n
}
func (d *dice) block(n int) {
	d.scopes = append(d.scopes, map[string]byte{})
	d.deep++
	for range n {
		d.statement()
	}
	d.deep--
	d.scopes = d.scopes[:len(d.scopes)-1]
}
func (d *dice) with(n string, t byte, count int) {
	d.scopes = append(d.scopes, map[string]byte{n: t})
	d.w("_ = %s", n)
	d.block(count)
	d.scopes = d.scopes[:len(d.scopes)-1]
}

func (d *dice) at() int     { return d.IntN(2) }
func (d *dice) nm() string  { return d.one("N", "M") }
func (d *dice) key() string { return d.one(`"a"`, `"b"`) }

func (d *dice) ptr() string {
	var l []string
	if v := d.of('p'); v != "" {
		l = append(l, v, v, v, v)
	}
	if v := d.of('l'); v != "" {
		l = append(l, fmt.Sprintf("%s[%d]", v, d.at()), fmt.Sprintf("%s[len(%s)-1]", v, v))
	}
	if v := d.of('v'); v != "" {
		l = append(l, "(&"+v+")")
	}
	if v := d.of('e'); v != "" {
		l = append(l, "(&"+v+".Box)", "(*Box)("+v+".Has)")
	}
	if v := d.of('d'); v != "" {
		l = append(l, "(*Box)(&"+v+")")
	}
	if l == nil {
		return fmt.Sprintf("(&Box{N: %s, M: %s})", d.c(), d.c())
	}
	return d.one(l...)
}

func (d *dice) place() string {
	l := []string{}
	put := func(n int, f string, a ...any) {
		for range n {
			l = append(l, fmt.Sprintf(f, a...))
		}
	}
	if v := d.of('i'); v != "" {
		put(4, "%s", v)
	}
	if p := d.ptr(); p[0] != '(' {
		put(3, "%s.%s", p, d.nm())
	}
	if v := d.of('s'); v != "" {
		put(1, "%s[%d]", v, d.at())
		put(1, "%s[len(%s)-1]", v, v)
	}
	if v := d.of('a'); v != "" {
		put(2, "%s[%d]", v, d.at())
	}
	if v := d.of('m'); v != "" {
		put(1, "%s[%s]", v, d.key())
	}
	if v := d.of('b'); v != "" {
		put(2, "%s[%d].%s", v, d.at(), d.nm())
	}
	if v := d.of('o'); v != "" {
		put(1, "%s.A.%s", v, d.nm())
		put(1, "%s.P.%s", v, d.nm())
		put(1, "%s.S[%d]", v, d.at())
		put(1, "%s.R[%d]", v, d.at())
	}
	if v := d.of('v'); v != "" {
		put(2, "%s.%s", v, d.nm())
	}
	if v := d.of('d'); v != "" {
		put(1, "%s.%s", v, d.nm())
	}
	if v := d.of('e'); v != "" {
		put(1, "%s.%s", v, d.nm())
		put(1, "%s.Has.%s", v, d.nm())
	}
	if v := d.of('k'); v != "" {
		put(1, "%s.N", v)
		put(1, "%s.Next.N", v)
	}
	if v := d.of('q'); v != "" {
		put(1, "*%s", v)
	}
	if len(l) == 0 {
		return d.add('i', d.c())
	}
	return d.one(l...)
}

func (d *dice) e(deep int) string {
	switch r := d.Float64(); {
	case r < .25 || deep > 2:
		return d.c()
	case r < .7 || deep > 1:
		return d.place()
	case r < .8:
		return d.e(deep+1) + " | " + d.e(deep+1)
	case r < .83:
		return d.table()
	case r < .87:
		if v := d.of('o'); v != "" {
			return "int(" + v + ".C)"
		} else if v := d.of('k'); v != "" {
			return "sum(" + v + ")"
		}
		return "doGet(" + d.get() + ")"
	case r < .96 && len(*d.funcs) > 0:
		return d.call()
	}
	return "id(" + d.e(deep+1) + ")"
}

// diceTables are outside of functions. In each third program something changes some of them.
const diceTables = `
type plan struct {
	Steps []int
	Cost  int
	In    Box
}
type order struct {
	n    int
	code string
}

func letter(i int) string { return []string{"a", "b"}[i] }

var (
	tabList  = []int{S1, S2}
	tabArray = [2]int{S3, S4}
	tabMap   = map[string]int{"a": S5, "b": S6}
	tabLists = map[string][]int{"a": {S7, S8}, "b": {S9, S10}}
	tabGrid  = [][]int{{S11, S12}, {S13, S14}}
	tabWords = map[string]map[string]int{"a": {"a": S15, "b": S16}, "b": {"b": S17}}
	tabPlans = map[string]plan{"a": {[]int{S18, S19}, S20, Box{N: S21}}, "b": {Steps: []int{1: S22, 0: S23}}}
	tabConf  = struct {
		Hosts []int
		Main  Box
	}{[]int{S24, S25}, Box{S26, S27}}
	tabBoxes = []Box{{S28, S29}, {M: S30}}
)
`

// table reads one of them.
func (d *dice) table() string {
	i := func() string { return d.one("0", "1", "one(0)", "one(1)", "(&order{n: 1}).n", "len(tabList)-1") }
	k := func() string {
		return d.one(`"a"`, `"b"`, "letter(0)", "letter(1)", `(&order{code: "b"}).code`)
	}
	switch d.IntN(12) {
	case 0:
		return "tabList[" + i() + "]"
	case 1:
		return "tabArray[" + i() + "]"
	case 2:
		return "tabMap[" + k() + "]"
	case 3, 4:
		return "tabLists[" + k() + "][" + i() + "]"
	case 5:
		return "tabGrid[" + i() + "][" + i() + "]"
	case 6:
		return "tabWords[" + k() + "][" + k() + "]"
	case 7:
		return "tabPlans[" + k() + "].Steps[" + i() + "]"
	case 8:
		return "tabPlans[" + k() + "]" + d.one(".Cost", ".In.N", ".In.M")
	case 9:
		return "tabConf" + d.one(".Hosts["+i()+"]", ".Main.N")
	}
	return "tabBoxes[" + i() + "]." + d.nm()
}

// get is something for a getter, and set for a setter.
func (d *dice) get() string {
	l := []string{d.ptr()}
	for _, t := range "vved" {
		if v := d.of(byte(t)); v != "" {
			l = append(l, v)
		}
	}
	return d.one(l...)
}
func (d *dice) set() string {
	l := []string{d.ptr(), d.ptr()}
	if v := d.of('e'); v != "" {
		l = append(l, v, v+".Has")
	}
	if v := d.of('d'); v != "" {
		l = append(l, "&"+v)
	}
	return d.one(l...)
}

func (d *dice) call() string {
	f := (*d.funcs)[d.IntN(len(*d.funcs))]
	var a []string
	for _, t := range f.ps {
		switch t {
		case 'i':
			a = append(a, d.e(3))
		case 'p':
			a = append(a, d.ptr())
		default:
			if v := d.of('s'); v != "" {
				a = append(a, v)
			} else {
				a = append(a, fmt.Sprintf("[]int{%s, %s}", d.c(), d.c()))
			}
		}
	}
	return f.name + "(" + strings.Join(a, ", ") + ")"
}

func (d *dice) probe(e string) {
	*d.id++
	d.w("probe(%d, %s)", *d.id, e)
}

func (d *dice) or(t byte, e string) string {
	if v := d.of(t); v != "" && d.IntN(2) == 0 {
		return v
	}
	return e
}

func (d *dice) statement() {
	k := d.IntN(110)
	if d.deep > 3 && k < 12 {
		k = 20
	}
	switch k {
	case 0, 1:
		d.w("if cond(%d) {", d.IntN(3))
		d.block(1 + d.IntN(3))
		if d.IntN(2) == 0 {
			d.w("} else {")
			d.block(1 + d.IntN(3))
		}
		d.w("}")
	case 2:
		i := d.name()
		d.w("for %s := 0; %s < 2; %s++ {", i, i, i)
		d.block(2 + d.IntN(3))
		if d.IntN(3) == 0 {
			d.w("if %s == %d {\n%s\n}", i, d.at(), d.one("continue", "break"))
		}
		d.w("}")
	case 3, 4: // one of these loops can leave closures behind
		x, t, v := d.of('s'), byte('i'), d.name()
		if x == "" || d.IntN(3) == 0 {
			if x, t = d.of('l'), 'p'; x == "" {
				return
			}
		}
		fs := d.name()
		d.w("var %s []func()", fs)
		d.w("for _, %s := range %s {", v, x)
		d.with(v, t, 1+d.IntN(2))
		if d.IntN(2) == 0 {
			d.w("%s = append(%s, func() {", fs, fs)
			d.deep++
			d.with(v, t, 1+d.IntN(2))
			if t == 'i' {
				d.probe(v)
			} else {
				d.probe(v + "." + d.nm())
			}
			d.deep--
			d.w("})")
		}
		d.w("}")
		d.w("for _, f := range %s {\nf()\n}", fs)
	case 5:
		d.w("switch %d {", d.IntN(3))
		for i := range 2 {
			d.w("case %d:", i)
			d.block(2)
		}
		d.w("default:")
		d.block(1)
		d.w("}")
	case 6, 7:
		f := d.name()
		d.w("%s := func() {", f)
		d.block(1 + d.IntN(3))
		d.w("}")
		for range 2 {
			if d.IntN(2) == 0 {
				d.statement()
			}
			d.w("%s()", f)
		}
	case 8, 9:
		d.w("func() {")
		d.deep++
		d.scopes = append(d.scopes, map[string]byte{})
		switch d.IntN(4) {
		case 0:
			d.w("defer func() {")
			d.block(1 + d.IntN(2))
			d.w("}()")
		case 1:
			v := d.name()
			d.w("for _, %s := range []int{%s, %s} {", v, d.c(), d.c())
			d.scopes = append(d.scopes, map[string]byte{})
			d.w("defer func() {")
			d.deep++
			d.with(v, 'i', 1)
			d.w("%s = %s", d.place(), v)
			d.deep--
			d.w("}()")
			d.scopes = d.scopes[:len(d.scopes)-1]
			d.w("}")
		case 2:
			d.w("defer %s.Set(%s)", d.ptr(), d.e(2))
			d.w("defer doSet(%s, %s)", d.set(), d.e(2))
		}
		d.scopes = d.scopes[:len(d.scopes)-1]
		d.deep--
		d.block(1 + d.IntN(3))
		d.w("}()")
	case 10:
		f, a := d.name(), d.name()
		d.w("%s := func(%s int, %sp *Box) int {", f, a, a)
		d.scopes = append(d.scopes, map[string]byte{a: 'i', a + "p": 'p'})
		d.block(1 + d.IntN(3))
		d.w("return %s", d.e(1))
		d.scopes = d.scopes[:len(d.scopes)-1]
		d.w("}")
		for range 2 {
			d.add('i', fmt.Sprintf("%s(%s, %s)", f, d.e(2), d.ptr()))
		}
	case 11:
		d.w("%s(func() {", d.one("wrap", "wait"))
		d.block(1 + d.IntN(2))
		d.w("})")
	case 12, 13:
		d.add('i', d.e(0))
	case 14:
		d.add('p', d.one(fmt.Sprintf("&Box{N: %s, M: %s}", d.e(1), d.e(2)), fmt.Sprintf("&Box{N: %s}", d.e(1)), d.ptr()))
	case 15:
		d.add('s', d.or('s', fmt.Sprintf(d.one("[]int{%s, %s}", "append([]int(nil), %s, %s)"), d.e(1), d.e(1))))
	case 16:
		d.add('m', d.or('m', fmt.Sprintf(`map[string]int{"a": %s, "b": %s}`, d.e(1), d.e(1))))
	case 17:
		d.add('l', fmt.Sprintf("[]*Box{%s, %s}", d.ptr(), d.ptr()))
	case 18:
		d.add('v', d.or('v', d.one(fmt.Sprintf("Box{N: %s, M: %s}", d.e(1), d.e(1)), "*"+d.ptr())))
	case 19:
		d.add('b', fmt.Sprintf("[]Box{{N: %s}, {%s, %s}}", d.e(2), d.c(), d.c()))
	case 20, 21, 22, 23:
		d.w("%s = %s", d.place(), d.e(0))
	case 24, 25:
		d.w("%s |= %s", d.place(), d.e(1))
	case 26, 27: // several at once, which can be the same
		a, b := d.place(), d.place()
		if d.IntN(2) == 0 {
			d.w("%s, %s = %s, %s", a, b, d.e(2), d.e(2))
		} else {
			d.w("%s, %s = %s, %s", a, b, b, a)
		}
	case 28:
		if v := d.of('p'); v != "" {
			d.w("%s = %s", v, d.ptr())
		}
	case 29:
		if v := d.of('s'); v != "" {
			d.w("if len(%s) < 20 {\n%s = append(%s, %s)\n}", v, v, v, d.e(1)) // a loop could double it each time
		}
	case 30:
		if v := d.of('p'); v != "" {
			d.w("*%s = %s", v, d.or('v', "Box{N: "+d.c()+"}"))
		}
	case 31, 32:
		x := []string{"&" + d.ptr() + "." + d.nm()}
		for _, f := range []string{"i&%s", "s&%s[0]", "a&%s[1]", "o&%s.R[0]"} {
			if v := d.of(f[0]); v != "" {
				x = append(x, fmt.Sprintf(f[1:], v))
			}
		}
		d.add('q', d.one(x...))
	case 33:
		d.w("%s.Set(%s)", d.ptr(), d.e(1))
	case 34:
		d.add('i', d.ptr()+d.one(".Get()", ".Add("+d.e(2)+")"))
	case 35, 36:
		d.w("doSet(%s, %s)", d.set(), d.e(1))
	case 37:
		d.add('i', "doGet("+d.get()+")")
	case 38:
		if v := d.of('b'); v != "" {
			d.add('p', fmt.Sprintf("&%s[%d]", v, d.at()))
		}
	case 39, 40, 41:
		o := d.of('o')
		if o == "" {
			o = d.add('o', fmt.Sprintf("&Out{A: Box{N: %s, M: %s}, P: %s, S: []int{%s, %s}}", d.c(), d.e(2), d.ptr(), d.c(), d.c()))
		}
		switch d.IntN(12) {
		case 0:
			d.w("%s.A = %s", o, d.or('v', "Box{"+d.c()+", "+d.c()+"}"))
		case 1:
			d.add('p', "&"+o+".A")
		case 2:
			d.w("%s.P = %s", o, d.ptr())
		case 3:
			d.add('s', o+".S")
		case 4:
			d.w("if len(%s.S) < 20 {\n%s.S = append(%s.S, %s)\n}", o, o, o, d.e(2))
		case 5:
			d.add('v', o+".A")
		case 6:
			d.w("%s.A.Set(%s)", o, d.e(1))
		case 7, 8:
			d.w("%s.C.Put(%s)", o, d.e(1))
		case 9:
			d.add('a', o+".R")
		case 10:
			d.add('s', o+".R[:]")
		default:
			d.w("%s.R = %s", o, d.or('a', "[2]int{"+d.c()+", "+d.c()+"}"))
		}
	case 42:
		m := d.of('M')
		if m == "" {
			m = d.add('M', fmt.Sprintf(`map[string]*Box{"a": %s, "b": %s}`, d.ptr(), d.ptr()))
		}
		if d.IntN(2) == 0 {
			d.w("%s[%s] = %s", m, d.key(), d.ptr())
		} else {
			d.add('p', m+"["+d.key()+"]")
		}
	case 43:
		if v := d.of('s'); v != "" {
			d.w("for i := range %s {\n%s[i] %s %s\n}", v, v, d.one("=", "|="), d.c())
		}
	case 44:
		if d.deep < 4 {
			v, i := d.name(), d.name()
			d.w("for %s, %s := 0, %s; %s < 3; %s, %s = %s+1, %s {", i, v, d.e(2), i, i, v, i, d.e(2))
			d.with(v, 'i', 2)
			d.w("}")
		}
	case 45:
		v, w := d.name(), d.name()
		d.w("var %s any = %s", v, d.one(d.ptr(), d.e(2)))
		d.w("switch %s := %s.(type) {", w, v)
		d.w("case *Box:\n%s.N = %s", w, d.e(1))
		d.w("case int:")
		d.probe(w)
		d.w("}")
	case 46:
		d.add('i', fmt.Sprintf("named(%s, %s, %d)", d.e(1), d.e(1), d.IntN(3)))
	case 47:
		if v := d.of('m'); v != "" {
			d.w("delete(%s, %s)", v, d.key())
		}
	case 48:
		f, x := d.name(), d.ptr()
		d.w("%s := %s.Set", f, x)
		if d.IntN(2) == 0 {
			d.statement()
		}
		d.w("%s(%s)", f, d.e(1))
		if v := d.of('v'); v != "" {
			g := d.name()
			d.w("%s := %s.Get", g, v)
			d.w("%s.N = %s", v, d.c())
			d.add('i', g+"()")
		}
	case 49:
		d.add('a', d.or('a', fmt.Sprintf("[2]int{%s, %s}", d.e(1), d.e(1))))
	case 50:
		if v := d.of('a'); v != "" {
			d.add('s', v+"[:]")
		}
	case 51:
		d.add('e', fmt.Sprintf("&Emb{Box: Box{N: %s}, Has: (*Alt)(%s)}", d.e(2), d.ptr()))
	case 52:
		d.add('d', d.one("Alt(*"+d.ptr()+")", "Alt{M: "+d.e(2)+"}"))
	case 53:
		k := d.add('k', fmt.Sprintf("&Link{N: %s, Next: &Link{N: %s, Next: &Link{N: %s}}}", d.e(2), d.c(), d.c()))
		if d.IntN(2) == 0 {
			d.add('i', "reversed("+k+").N")
			d.w("%s = &Link{N: %s, Next: %s}", k, d.c(), k)
		}
	case 54:
		if v, t := d.of('i'), d.name(); v != "" {
			d.w("%s, %sb := both(%s, %s)", t, t, v, d.e(2))
			d.w("_, _ = %s, %sb", t, t)
			d.scopes[len(d.scopes)-1][t] = 'i'
			d.scopes[len(d.scopes)-1][t+"b"] = 'i'
		}
	case 55:
		if len(*d.funcs) > 0 {
			d.add('i', d.call())
		}
	case 56:
		if d.IntN(2) == 0 {
			d.add('p', fmt.Sprintf("pick(%s, %s, cond(%d))", d.ptr(), d.ptr(), d.IntN(2)))
		} else {
			d.add('i', fmt.Sprintf("pick(%s, %s, cond(%d))", d.e(2), d.e(2), d.IntN(2)))
		}
	case 57:
		if d.deep < 3 {
			l, i := "L"+d.name(), d.name()
			d.w("%s:\nfor %s := 0; %s < 2; %s++ {\nfor range []int{1, 2} {", l, i, i, i)
			d.block(1 + d.IntN(2))
			d.w("if cond(%s) {\n%s %s\n}", i, d.one("continue", "break"), l)
			d.block(1)
			d.w("}\n}")
		}
	case 58:
		d.w("%s(func() {", d.one("group", "last"))
		d.block(1 + d.IntN(2))
		d.w("})")
	case 59, 60:
		d.w("func() {\ndefer func() {\nrecover()")
		d.block(1 + d.IntN(2))
		d.w("}()")
		d.block(1 + d.IntN(2))
		d.w("if cond(%d) {\npanic(\"stop\")\n}", d.IntN(2))
		d.block(1)
		d.w("}()")
	case 61:
		d.w("func() {\nif cond(%d) {\ndefer func() {", d.IntN(2))
		d.block(1 + d.IntN(2))
		d.w("}()\n}")
		d.block(1 + d.IntN(2))
		d.w("}()")
	case 62:
		h := d.name()
		d.w("%s := %sHolder{setter: %s}", h, d.one("", "&"), d.set())
		if d.IntN(2) == 0 {
			d.statement()
		}
		d.w("%s.Set(%s)", h, d.e(1))
	case 63:
		if v, s := d.name(), d.of('s'); s != "" && !d.old && d.IntN(5) == 0 { // it makes much unknown
			d.w("for %s := range each(%s) {", v, s)
			d.with(v, 'i', 1+d.IntN(2))
			d.w("}")
		}
	case 64:
		c, v := d.name(), d.name()
		d.w("%s := make(chan int, 1)\n%s <- %s\nselect {\ncase %s := <-%s:", c, c, d.e(2), v, c)
		d.with(v, 'i', 1)
		d.w("default:")
		d.block(1)
		d.w("}")
	case 65, 66:
		if v := d.of('s'); v != "" {
			*d.id++
			d.w("probeS(%d, append([]int{}, %s...))", *d.id, v)
		}
	case 67, 68:
		if a, v := d.of('a'), d.of('s'); v != "" && (a == "" || d.IntN(2) == 0) {
			*d.id++
			d.w("probeA(%d, [2]int(%s))", *d.id, v)
		} else if a != "" {
			*d.id++
			d.w("probeA(%d, %s)", *d.id, a)
		}
	case 69:
		if v := d.of('s'); v != "" {
			d.add('a', "[2]int("+v+")")
		}
	case 70:
		p := d.name()
		if a := d.of('a'); a != "" && d.IntN(2) == 0 {
			d.w("%s := &%s", p, a)
		} else if s := d.of('s'); s != "" {
			d.w("%s := (*[2]int)(%s)", p, s)
		} else {
			return
		}
		if d.IntN(2) == 0 {
			d.statement()
		}
		d.w("%s[%d] = %s", p, d.at(), d.e(1))
		d.probe(fmt.Sprintf("%s[%d]", p, d.at()))
	case 71:
		c := d.name()
		d.w("%s := &Cell[int]{V: %s}", c, d.e(2))
		d.w("%s.Set(%s)", c, d.e(2))
		d.add('i', c+".V")
		b := d.name()
		d.w("%s := Cell[*Box]{%s}", b, d.ptr())
		if d.IntN(2) == 0 {
			d.w("%s.Set(%s)", b, d.ptr())
		}
		d.add('p', b+".V")
	case 72:
		if v := d.of('a'); v != "" {
			x := d.name()
			d.w("for _, %s := range %s {", x, v)
			d.with(x, 'i', 2)
			d.w("}")
		}
	case 73, 74, 75, 76, 77, 78: // the head reads something, and the condition changes it
		if d.deep > 3 {
			return
		}
		x, y := d.name(), d.name()
		switch d.IntN(8) {
		case 0, 1:
			d.w("if %s := %s; %s {", x, d.e(1), d.changes())
			d.with(x, 'i', 1+d.IntN(2))
			d.probe(x)
			d.w("}")
		case 2:
			d.w("if %s := %s; !%s {", x, d.e(1), d.changes())
			d.w("} else if %s := %s; %s {", y, d.e(1), d.changes())
			d.with(x, 'i', 1)
			d.probe(x + " | " + y)
			d.w("} else {\n_ = %s\n}", x)
		case 3:
			if m := d.of('m'); m != "" {
				d.w("if %s, ok := %s[%s]; (ok || !ok) && %s {", x, m, d.key(), d.changes())
				d.with(x, 'i', 1)
				d.probe(x)
				d.w("}")
			}
		case 4:
			d.w("switch %s := %s; {\ncase !%s:\ncase %s:", x, d.e(1), d.changes(), d.changes())
			d.with(x, 'i', 1)
			d.probe(x)
			d.w("}")
		case 5:
			d.w("for %s, %s := 0, %s; %s < 2 && %s; %s++ {", y, x, d.e(1), y, d.changes(), y)
			d.probe(x)
			d.with(x, 'i', 1)
			d.w("}")
		case 6:
			p := d.place()
			d.w("if %s = %s; %s {", p, d.e(1), d.changes())
			d.probe(p)
			d.block(1)
			d.w("}")
		case 7:
			d.w("if %s := %s; %s {", x, d.ptr(), d.changes())
			d.with(x, 'p', 1)
			d.probe(x + "." + d.nm())
			d.w("}")
		}
	case 79, 80:
		gate, done := d.name(), d.name()
		*d.id++
		d.w("%s, %s := make(chan bool), make(chan bool)", gate, done)
		d.w("go hand(%d, %s, %s, %s)", *d.id, gate, done, d.e(1))
		d.block(1)
		d.w("close(%s)\n<-%s", gate, done)
	case 81, 82:
		if !d.old {
			p := d.name()
			d.w("%s := %s", p, d.ptr())
			if d.IntN(2) == 0 {
				d.add('i', fmt.Sprintf("func() int {\nfor range %s.rounds(%s) {\nreturn %s\n}\nreturn 0\n}()", p, d.e(2), d.one(p+".N", d.e(1))))
			} else {
				d.w("for range %s.rounds(%s) {", p, d.e(2))
				d.block(1)
				d.w("%s\n}", d.one("break", "continue"))
			}
		}
	case 83:
		if v := d.of('s'); v != "" {
			d.w(d.one("sort.IntSlice(%s).Sort()", "sort.Sort(sort.Reverse(sort.IntSlice(%s)))", "sort.Ints(%s)"), v)
		}
	case 84, 85, 86:
		if v := d.of('s'); v != "" {
			*d.id++
			d.w("probeS(%d, %s)", *d.id, v)
		}
	case 87:
		if d.IntN(3) == 0 {
			d.w("*(*int)(unsafe.Pointer(%s)) = %s", d.ptr(), d.e(1))
		}
	case 88:
		if m := d.of('m'); m != "" && d.IntN(2) == 0 {
			d.w("clear(%s)", m)
		}
	case 89, 90, 91:
		x, y := d.name(), d.name()
		switch d.IntN(5) {
		case 0:
			d.w("%s := letter(%d)", y, d.at())
			d.w("%s := %s[%s]", x, d.one("tabMap", "tabWords[\"a\"]"), y)
			d.probe(x)
		case 1:
			d.w("if %s, ok := %s[(&order{code: letter(%d)}).code]; ok {", x, d.one("tabMap", "tabWords[letter(1)]"), d.at())
			d.probe(x)
			d.w("}")
		case 2:
			d.w("for %s, %s := range %s {", y, x, d.one("tabLists[letter(1)]", "tabGrid[one(1)]", `tabPlans["b"].Steps`, "tabConf.Hosts", "tabList"))
			d.probe(x + " | tabGrid[" + y + "][0]")
			d.w("}")
		case 3:
			d.w("%s := %s", x, d.one("tabPlans[letter(0)].In", "tabBoxes[1]", "tabConf.Main"))
			d.add('v', x)
			d.w("%s.N |= %s", x, d.e(1))
			d.probe(x + "." + d.nm())
		case 4:
			d.w("switch %s := does2(func() any { return %s }).(type) {\ncase int:", x, d.e(1))
			d.probe(x)
			d.w("}")
		}
	case 92:
		if d.loose {
			d.w(d.one("tabList[1] = %s", "tabMap[\"b\"] = %s", "tabLists[letter(0)][1] = %s", "tabGrid[0][1] = %s", "tabPlans[\"a\"].Steps[0] = %s", "tabConf.Main.N = %s", "tabWords[\"a\"][\"a\"] = %s", "tabArray[0] = %s", "tabBoxes[0].N = %s"), d.e(1))
		}
	case 93:
		if d.loose {
			d.add('s', d.one("tabList", "tabLists[\"a\"]", "tabGrid[1]", "tabConf.Hosts"))
		}
	case 94:
		if v := d.of('s'); v != "" {
			x := d.name()
			d.w("%s := sort.IntSlice(%s).Swap", x, v)
			d.block(1)
			d.w("%s(0, 1)", x)
		}
	case 98, 99, 100, 101, 102, 103, 104, 105:
		if d.deep < 4 {
			d.head()
		}
	case 106:
		n, x := d.name(), d.name()
		d.w("%s := 0", n)
		d.w("%s := turns(%s, %s, %s, func() %s { %s++; return %s < %d })", x, d.ptr(), d.e(1), d.e(1), d.one("bool", "Yes"), n, n, 2+d.IntN(3))
		d.probe(x)
	case 107, 108:
		d.lock()
	default:
		d.probe(d.place())
	}
}

// lock is a statement whose head assigns what needs a lock. The condition takes that, or a case, or what comes after it.
func (d *dice) lock() {
	v, x, set := d.name(), d.name(), " := "
	take := "func() bool { " + v + ".mu.Lock(); return true }()"
	in := fmt.Sprintf("%s.tags[1] = \"b\"\n%[1]s.n = %s\n%s = %[1]s.n\n%[1]s.mu.Unlock()", v, x, x)
	d.w("%s := %s", x, d.e(1)) // not with the lock, as this can call what wants it, too
	if d.IntN(2) == 0 {
		d.w("var %s *vault", v)
		set = " = "
	}
	k := d.IntN(9)
	if k > 6 && set == " := " { // it is used after the head
		d.w("var %s *vault", v)
		set = " = "
	}
	switch s := v + set + "safe"; k {
	case 5:
		d.w("switch %s; %s.kind {\ncase 1:\n%[2]s.mu.Lock()\n%s\n}", s, v, in)
	case 6:
		d.w("switch %s; %s.what.(type) {\ncase int:\n%[2]s.mu.Lock()\n%s\n}", s, v, in)
	case 7:
		d.w("if %s; %s == nil {\n}\n%[2]s.mu.Lock()\n%s", s, v, in)
	case 8:
		j := d.name()
		d.w("for %s := 0; %[1]s < 3; %[1]s, %s = %[1]s+1, safe {\nif %[2]s != nil {\n%[2]s.mu.Lock()\n%s\n}\n}", j, v, in)
	case 0:
		d.w("if %s; %s {\n%s\n}", s, take, in)
	case 1:
		d.w("if %s; cond(2) {\n} else if %s {\n%s\n}", s, take, in)
	case 2:
		d.w("switch %s; %s {\ncase true:\n%s\n}", s, take, in)
	case 3:
		d.w("switch %s; {\ncase %s:\n%s\n}", s, take, in)
	default:
		d.w("for %s; %s; {\n%s\nbreak\n}", s, take, in)
	}
	d.probe(x)
}

// assigns is a statement for a head: to one or several places, which it returns too.
func (d *dice) assigns() (s string, to []string) {
	p, q := d.place(), d.place()
	switch d.IntN(7) {
	case 0:
		return fmt.Sprintf("%s |= %s", p, d.e(1)), []string{p}
	case 1:
		return fmt.Sprintf("%s, %s = %s, %s", p, q, d.e(2), d.e(2)), []string{p, q}
	case 2:
		return fmt.Sprintf("%s, %s = %s, %s", p, q, q, p), []string{p, q}
	case 3:
		return fmt.Sprintf("%s, %s = both(%s, %s)", p, q, d.e(2), d.e(2)), []string{p, q}
	case 4:
		if v := d.of('p'); v != "" {
			return fmt.Sprintf("%s = %s", v, d.ptr()), []string{v + "." + d.nm()}
		}
	}
	return fmt.Sprintf("%s = %s", p, d.e(1)), []string{p}
}

// head is a statement whose head assigns to what is there already, with a condition that can change it.
func (d *dice) head() {
	s, to := d.assigns()
	probe := func() {
		if d.IntN(2) == 0 {
			d.probe(d.one(to...))
		}
	}
	asks := func(is string) string {
		if !strings.Contains(to[0], "(") && d.IntN(2) == 0 {
			*d.id++
			is = fmt.Sprintf("seen(%d, %s) && %s", *d.id, to[0], is)
		}
		if d.IntN(2) == 0 {
			return is + " && " + d.changes()
		}
		return is
	}
	named := func(is string) string { // of a type of its own
		switch d.IntN(4) {
		case 0:
			return "Yes(" + is + ")"
		case 1:
			return "Yes(" + is + ") && " + d.ptr() + ".more(" + d.e(2) + ")"
		}
		return is
	}
	label, leave := "", ""
	if d.IntN(3) == 0 {
		label = "L" + d.name()
		leave = " " + label
		label += ":\n"
	}
	n := d.name()
	switch d.IntN(7) {
	case 0, 1:
		d.w("if %s; %s {", s, named(asks(fmt.Sprintf("cond(%d)", d.IntN(2)))))
		probe()
		d.block(1)
		if s, more := d.assigns(); d.IntN(2) == 0 {
			d.w("} else if %s; %s {", s, named(asks(fmt.Sprintf("cond(%d)", d.IntN(2)))))
			to = append(to, more...)
			probe()
			d.block(1)
		}
		d.w("} else {")
		probe()
		d.block(1)
		d.w("}")
	case 2:
		tag := d.one("", fmt.Sprintf("cond(%d)", d.IntN(2)), "true", d.changes())
		d.w("%sswitch %s; %s {\ncase %s:", label, s, tag, asks(fmt.Sprintf("cond(%d)", d.IntN(2))))
		probe()
		if leave != "" {
			d.w("for range []int{1, 2} {\nbreak%s\n}", leave)
		}
		d.block(1)
		d.w("default:")
		probe()
		d.block(1)
		d.w("}")
	case 3:
		v := d.one(d.ptr(), d.e(2))
		d.w("%sswitch %s; %s := does2(func() any { return %s }).(type) {\ncase *Box:\n%s.N = %s", label, s, n, v, n, d.e(1))
		if leave != "" {
			d.w("for range []int{1, 2} {\nbreak%s\n}", leave)
		}
		d.w("case int:")
		d.probe(n)
		probe()
		d.w("}")
	default:
		step, more := d.assigns()
		if d.IntN(4) == 0 {
			s = ""
		}
		if d.IntN(5) == 0 {
			step = ""
		}
		to = append(to, more...)
		switch d.IntN(4) {
		case 0: // the rounds have a variable of their own, too
			i := d.name()
			d.w("%s := 0", n)
			d.w("%sfor %s := %s; %s; %s, %s = %s, %s {", label, i, d.e(1), asks(n+" < 2"), i, more[0], d.e(2), i)
			d.w("%s++", n)
			d.probe(i)
		case 1:
			d.w("%s := 0", n)
			d.w("%sfor %s; ; %s {\nif %s++; %s > 2 {\nbreak\n}", label, s, step, n, n)
		default:
			d.w("%s := 0", n)
			d.w("%sfor %s; %s; %s {\n%s++", label, s, named(asks(n+" < 3")), step, n)
		}
		probe()
		d.block(1)
		if leave != "" {
			d.w("for range []int{1, 2} {\nif cond(%s) {\n%s%s\n}\n}", n, d.one("continue", "break"), leave)
		} else if d.IntN(2) == 0 {
			d.w("if cond(%s) {\n%s\n}", n, d.one("continue", "break"))
		}
		d.block(1)
		d.w("}")
	}
	probe()
}

// changes is a condition that is true and changes something first.
func (d *dice) changes() string {
	l := []string{fmt.Sprintf("%s.change(%s)", d.ptr(), d.e(2))}
	if v := d.of('s'); v != "" {
		l = append(l, fmt.Sprintf("setAt(%s, %d, %s)", v, d.at(), d.e(2)))
	}
	if v := d.of('m'); v != "" {
		l = append(l, fmt.Sprintf("setIn(%s, %s, %s)", v, d.key(), d.e(2)))
	}
	if v := d.of('i'); v != "" {
		l = append(l, fmt.Sprintf("does(func() { %s = %s })", v, d.e(2)))
	}
	l = append(l, fmt.Sprintf("does(func() { %s(func() { %s = %s }) })", d.one("wait", "group"), d.place(), d.e(2)))
	return d.one(l...)
}

// diceProgram has a function Top. Every fourth one has the loop variables of old, which all rounds share.
func diceProgram(seed uint64, p string) string {
	last, lit, id, funcs := 0, 0, 0, []diceFn{}
	r := rand.New(rand.NewPCG(seed, 1))
	head := ""
	if seed%4 == 1 {
		head = "//go:build go1.21\n\n"
	}
	s := head + fmt.Sprintf(diceTypes, p) + diceTables
	for i := range 2 + r.IntN(4) {
		d := &dice{Rand: r, scopes: []map[string]byte{{}}, last: &last, lit: &lit, id: &id, funcs: &funcs, old: head != "", loose: seed%3 == 0}
		f := diceFn{name: fmt.Sprint("f", i)}
		var ps []string
		for range 1 + r.IntN(3) {
			t, n := "iiipps"[r.IntN(6)], d.name()
			f.ps += string(t)
			d.scopes[0][n] = t
			ps = append(ps, n+" "+map[byte]string{'i': "int", 'p': "*Box", 's': "[]int"}[t])
		}
		for range 4 + r.IntN(9) {
			d.statement()
		}
		d.probe(d.place())
		d.w("return %s", d.e(0))
		s += "func " + f.name + "(" + strings.Join(ps, ", ") + ") int {\n" + strings.Join(d.out, "\n") + "\n}\n\n"
		funcs = append(funcs, f)
	}
	for i := range diceMethods {
		d := &dice{Rand: r, scopes: []map[string]byte{{"y": 'i', "x.n": 'i', "x.b": 'p', "x.m": 'm', "x.l": 's', "x.a": 'a', "x.v": 'v'}}, last: &last, lit: &lit, id: &id, funcs: &funcs, old: head != "", loose: seed%3 == 0}
		for range 1 + r.IntN(4) {
			d.statement()
		}
		d.w("return %s", d.place())
		s += fmt.Sprintf("func (x *Acc) M%d(y int) int {\n%s\n}\n\n", i, strings.Join(d.out, "\n"))
	}
	for i := range diceShared {
		d := &dice{Rand: r, scopes: []map[string]byte{{"q": 'q', "w": 'p', "x.n": 'i', "x.b": 'p', "x.l": 's', "x.a": 'a', "x.v": 'v'}}, last: &last, lit: &lit, id: &id, funcs: &funcs, old: head != "", loose: seed%3 == 0}
		d.w("*q = %s", d.e(1))
		for range 1 + r.IntN(3) {
			d.statement()
		}
		d.w("return %s", d.one("*q", "*q", "w.N", d.place()))
		s += fmt.Sprintf("func G%d(q *int, w *Box, x *Acc) int {\n%s\n}\n\n", i, strings.Join(d.out, "\n"))
	}
	d := &dice{Rand: r, scopes: []map[string]byte{{}}, last: &last, lit: &lit, id: &id, funcs: &funcs, old: head != "", loose: seed%3 == 0}
	d.w("r := 0")
	for range 3 {
		d.w("r |= %s", d.call())
	}
	return s + "func Top() int {\n" + strings.Join(d.out, "\n") + "\nreturn r\n}\n"
}

// diceVault is what another goroutine writes to all the time, so whoever reads it without its lock ends the program.
const diceVault = `// Code generated for a test. DO NOT EDIT.

package %s

import (
	"sync"
	"time"
)

type vault struct {
	mu   sync.Mutex
	tags map[int]string
	n    int
	kind int
	what any
}

var safe = &vault{kind: 1, what: 2, tags: map[int]string{}}

func init() {
	go func() {
		for {
			safe.mu.Lock()
			for i := 0; i < 200; i++ {
				safe.tags[i%%50] = "a"
				delete(safe.tags, i%%7)
			}
			safe.mu.Unlock()
			time.Sleep(10 * time.Microsecond)
		}
	}()
}
`

const (
	diceMethods = 3
	diceShared  = 2 // functions that get pointers to parts of what they also get, which only the test makes
)

// diceCalls is a test that calls the methods on two objects by turns, and changes them itself in between.
func diceCalls(seed uint64, p string) string {
	r := rand.New(rand.NewPCG(seed, 2))
	var b strings.Builder
	c := func() string { return fmt.Sprint("S", 50+r.IntN(12)) }
	fmt.Fprintf(&b, "package %s\n\nfunc callsAcc(note func(string, int)) {\n\tx0, x1 := NewAcc(), NewAcc()\n", p)
	if r.IntN(2) == 0 {
		fmt.Fprintf(&b, "\tx1 = &Acc{n: %s, b: &Box{%s, %s}, m: map[string]int{\"a\": %s}, l: []int{%s, %s}, v: Box{N: %s}}\n", c(), c(), c(), c(), c(), c(), c())
	}
	for range 12 {
		i := r.IntN(2)
		switch k := r.IntN(diceMethods); r.IntN(10) {
		case 3, 4:
			q := []string{"n", "b.N", "l[1]", "a[0]", "v.N", "v.M"}[r.IntN(6)]
			w := []string{"x%d.b", "&x%d.v"}[r.IntN(2)]
			fmt.Fprintf(&b, "\tnote(\"G%d\", G%[1]d(&x%d.%s, "+w+", x%d))\n", k%diceShared, r.IntN(2), q, r.IntN(2), i)
		case 0:
			fmt.Fprintf(&b, "\tx%d.%s = x%d.%[2]s\n", i, []string{"n", "b", "m", "l", "a", "v"}[r.IntN(6)], 1-i)
		case 1:
			fmt.Fprintf(&b, "\tx%d.%s = %s\n", i, []string{"n", "b.N", `m["a"]`, "l[1]", "a[0]", "v.M"}[r.IntN(6)], c())
		case 2:
			fmt.Fprintf(&b, "\tx%d.b = &x%d.v\n", i, r.IntN(2))
		default:
			fmt.Fprintf(&b, "\tnote(\"Acc.M%d\", x%d.M%[1]d(%[3]s))\n", k, i, c())
		}
	}
	return b.String() + "\t_, _ = x0, x1\n}\n"
}

// What programs made by chance return is made of what codetrace says, or it says that it doesn't know. For a longer run, set
// CODETRACE_DICE to the first seed and the number of programs, such as 1000+3000.
func TestOriginRandom(t *testing.T) {
	if apart(t) {
		return
	}
	first, n := uint64(1), 16
	if a, b, ok := strings.Cut(os.Getenv("CODETRACE_DICE"), "+"); ok {
		k, err := strconv.Atoi(a)
		must(err)
		n, err = strconv.Atoi(b)
		must(err)
		first = uint64(k)
	}
	right, unsure, bad, saw := 0, 0, 0, 0
	reasons := map[string]int{}
	for ; n > 0; n -= 30 {
		pkgs := map[string]map[string]string{}
		for range min(n, 30) {
			p := fmt.Sprint("p", first)
			pkgs[p] = map[string]string{"cases.go": diceProgram(first, p), "vault_gen.go": fmt.Sprintf(diceVault, p), "calls_test.go": diceCalls(first, p)}
			first++
		}
		dir, truth := truthModule(t, pkgs)
		saw += sameRecorded(t, dir, pkgs, truth)
		truthNumbers(dir, pkgs, false)
		if d := os.Getenv("CODETRACE_KEEP"); d != "" {
			must(os.CopyFS(filepath.Join(d, fmt.Sprint(first)), os.DirFS(dir)))
		}
		good, unknown, wrong := judged(recorded(t, "-dir", dir, "-run", "^TestAll$"), truth)
		right, unsure, bad = right+good, unsure+len(unknown), bad+len(wrong)
		for _, w := range wrong {
			t.Error(w)
		}
		for _, why := range unknown {
			reasons[placed.ReplaceAllString(why, "@")]++
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(reasons), func(a, b string) int { return reasons[b] - reasons[a] })[:min(12, len(reasons))] {
		t.Logf("%5d %s", reasons[k], k)
	}
	t.Logf("%d right, %d unknown, %d wrong, %d values of heads", right, unsure, bad, saw)
	if saw < 20 {
		t.Error("few heads assigned to a name, so this shows little about their values")
	}
	if right < unsure/4 {
		t.Error("most are unknown, so this shows little")
	}
}
