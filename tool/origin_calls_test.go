package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const callsGo = `package deep

import (
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"strings"
)

type Acc struct {
	n int
	m map[string]int
}

func (a *Acc) Put(k string, n int) { a.m[k] = n }
func (a *Acc) Get(k string) int    { return a.m[k] }
func (a *Acc) Set(n int)           { a.n = n }
func (a *Acc) N() int              { return a.n }

type Stack struct{ l []int }

func NewStack(n int) *Stack   { return &Stack{l: []int{n}} }
func (s *Stack) First() int   { return s.l[0] }
func (s *Stack) Clean() (n int) {
	b := &Stack{l: []int{1}}
	b.l[0] = 2
	return b.l[0]
}

type Lone struct{ n int }

func Alone() int {
	l := &Lone{}
	l.n = 4
	return l.n
}
func Read(l *Lone) int { return l.n }

func Count(a string) int {
	m := map[string]bool{}
	m[a] = true
	return len(m)
}
func Text(a int) string {
	b := []byte("hello")
	b[0] = byte(a)
	return string(b)
}
func Spread(a int) []int {
	l := []int{1, 2}
	l[0] = a
	return append([]int{}, l...)
}
func Array(a int) [2]int {
	l := []int{1, 2}
	l[1] = a
	return [2]int(l)
}
func Ranged(a int) (last int) {
	l := [2]int{10, 20}
	l[1] = 30
	l[1] = a
	for _, v := range l {
		last = v
	}
	return last
}

type request struct {
	Name  string
	Items []item
}
type item struct{ Size int }
type server struct{ limit int }

func (s *server) serve(r *http.Request) (string, int, int) {
	ctx := r.Context()
	_ = ctx
	limit := s.limit
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return "", 0, 0
	}
	return req.Name, req.Items[0].Size, limit
}
func Default(r io.Reader, a string) string {
	req := request{Name: a}
	_ = json.NewDecoder(r).Decode(&req)
	return req.Name
}
func Kept(a int) int {
	n := 0
	f := flag.NewFlagSet("", flag.ContinueOnError)
	f.IntVar(&n, "n", 0, "")
	n = a
	_ = f.Set("n", "7")
	return n
}
func Parts(s string) string {
	l := strings.Split(s, ",")
	return l[1]
}
`

const callsTest = `package deep

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCalls(t *testing.T) {
	s, other := &Acc{m: map[string]int{}}, &Acc{n: 3}
	s.Put("a", 5)
	s.Put("b", 6)
	s.Get("a")
	s.Set(8)
	other.N()
	s.N()
	NewStack(9).First()
	s2 := &Stack{l: []int{1}}
	s2.Clean()
	Alone()
	Read(&Lone{n: 4})
	Count("k")
	Text(65)
	Spread(3)
	Array(3)
	Ranged(3)
	(&server{2}).serve(httptest.NewRequest("POST", "/", strings.NewReader("{\"Name\": \"x\", \"Items\": [{\"Size\": 3}]}")))
	Default(strings.NewReader("{}"), "y")
	Kept(3)
	Parts("a,b")
}
`

// What several calls from a test share, lists and maps that are used as a whole, and what libraries fill.
func TestOriginCalls(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"calls.go": callsGo, "calls_test.go": callsTest})
	f := filepath.Join(t.TempDir(), "t.json")
	record([]string{"-dir", dir, "-run", "TestCalls", "-o", f})
	tr, _, _ := open("test", []string{"-t", f}, nil)
	ask := func(fn, name string) string {
		return printed(t, func() { originCommand([]string{strconv.Itoa(call(t, tr, "deep."+fn)), name, "-t", f}) })
	}
	lacks := func(s string, words ...string) {
		t.Helper()
		for _, w := range words {
			if strings.Contains(s, w) {
				t.Errorf("%q is in\n%s", w, s)
			}
		}
	}

	get := ask("Acc.Get", "return")
	has(t, get, "result = 5", `unknown: ["a"] came from outside, but recorded code can have put it there before: deep.Acc.Put at calls.go:`)
	lacks(get, "nothing that is recorded")
	n := tr.Nodes[call(t, tr, "deep.Acc.N")]
	if n.Out[0] != "3" {
		t.Fatal("the first call of N is of the other one")
	}
	lacks(ask("Acc.N", "return"), "unknown", "Acc.Set") // the numbers of objects tell that Set was called on another
	second := 0
	for i, n := range tr.Nodes {
		if tr.Fns[n.Fn].Name == "Acc.N" {
			second = i
		}
	}
	has(t, printed(t, func() { originCommand([]string{strconv.Itoa(second), "return", "-t", f}) }), "result = 8", "deep.Acc.Set at calls.go:", "same value, not proven: a.n = 8")
	has(t, ask("Stack.First", "return"), "unknown", "deep.NewStack at calls.go:")
	lacks(ask("Read", "return"), "unknown") // what Alone made never left it

	count := ask("Count", "return")
	has(t, count, "a = \"k\"  [given to")
	lacks(count, "unknown")
	has(t, count, "m = map{}", "note: this is about the whole. What is in it can have been changed since.")
	has(t, ask("Text", "return"), "b[0]", "a = 65  [given to")
	spread := ask("Spread", "return")
	has(t, spread, "l[0]", "a = 3  [given to")
	if strings.Count(spread, "this is about the whole") != 2 {
		t.Error("each step that is about a whole says so:\n", spread)
	}
	has(t, ask("Array", "return"), "l[1]", "a = 3  [given to")
	ranged := ask("Ranged", "return")
	has(t, ranged, "a = 3  [given to")
	lacks(ranged, "10", "20", "30", "unknown")

	has(t, ask("server.serve", "return.0"), "from outside: json.NewDecoder(r.Body).Decode")
	size := ask("server.serve", "return.1")
	has(t, size, "from outside")
	lacks(size, "unknown")
	lacks(ask("server.serve", "return.2"), "unknown") // r.Context changes nothing
	has(t, ask("Default", "return"), "from outside: json.NewDecoder(r).Decode", "a = \"y\"  [given to")
	has(t, ask("Kept", "return"), "unknown", "f.Set got it")
	has(t, ask("Parts", "return"), "from outside: strings.Split")
}
