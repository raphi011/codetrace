package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const headsGo = `package deep

import (
	"net/url"
	"sort"
	"unsafe"
)

type Counter struct{ n int }

func (c *Counter) jump(to int) bool { c.n = to; return true }

func If() int {
	c := &Counter{n: 10}
	if next := c.n + 1; c.jump(500) {
		return next
	}
	return 0
}
func Shaky() int {
	c := &Counter{}
	if c.n = 10; c.jump(500) {
		return 1
	}
	return 0
}
func Guarded(a int) int {
	b := a * 3
	return b
}
func Sorted(a, b int) int {
	l := []int{a, b}
	sort.Sort(sort.Reverse(sort.IntSlice(l)))
	return l[0]
}
func Values() string {
	v := url.Values{"a": {"x"}}
	v.Set("a", "y")
	return v["a"][0]
}
func Unsafe() int {
	c := &Counter{n: 10}
	*(*int)(unsafe.Pointer(c)) = 20
	return c.n
}
func Clear() int {
	m := map[string]int{"a": 1}
	clear(m)
	return len(m)
}
func Pass(a int) int {
	l := []int{1, 2}
	l[0] = a
	return first(l)
}
func first(l []int) int { return l[0] }
`

const headsTest = `package deep

import "testing"

func TestHeads(t *testing.T) {
	If()
	Shaky()
	Guarded(5)
	Sorted(1, 2)
	Values()
	Unsafe()
	Clear()
	Pass(7)
}
`

// What the head of a statement reads is from before its condition ran, which is logged earlier.
func TestOriginHeads(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"heads.go": headsGo, "heads_test.go": headsTest})
	f := filepath.Join(t.TempDir(), "t.json")
	record([]string{"-dir", dir, "-run", "TestHeads", "-o", f})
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
	next := ask("If", "return")
	has(t, next, "next = 11", "10, in the source")
	lacks(next, "500", "unknown")
	field := ask("Shaky", "c.n")
	has(t, field, "c.n = 10", "10, in the source")
	lacks(field, "500", "unknown")

	has(t, ask("Sorted", "return"), "unknown", "sort.Sort got it")
	has(t, ask("Values", "return"), "unknown", "v.Set got it")
	has(t, ask("Unsafe", "return"), "unknown", "heads.go:43")
	has(t, ask("Clear", "return"), "unknown: clear changed it")
	has(t, ask("first", "l"), "l[0]", "a = 7  [given to")

	// If the values that were found give another result, something is wrong, whatever it is.
	i := call(t, tr, "deep.Guarded")
	lacks(ask("Guarded", "b"), "unknown")
	for j, v := range tr.Nodes[i].Vals {
		if v.N[0] == "b" {
			tr.Nodes[i].Vals[j].V[0] = "16"
			o := tr.origins()
			x := o.steps[o.steps[o.ask(valueSpot{'v', i, j, 0, ""})].From[0]]
			if x.Kind != "unknown" || !strings.HasSuffix(x.Why, "it would be 15") {
				t.Errorf("%+v", x)
			}
		}
	}
}

func TestCalculate(t *testing.T) {
	for _, x := range [][5]string{ // the operator, what it is applied to, what that gives and what contradicts it
		{"int +", "500", "1", "501", "11"},
		{"int -", "3", "", "-3", "3"},
		{"int /", "-7", "2", "-3", "-4"},
		{"int %", "-7", "2", "-1", "1"},
		{"int /", "7", "0", "", ""},
		{"int <<", "1", "10", "1024", "0"},
		{"int &^", "7", "2", "5", "2"},
		{"int <", "2", "10", "true", "false"},
		{"int +", "Day(2)", "1", "", ""},
		{"text +", `"a"`, `"b"`, `"ab"`, `"b"`},
		{"text <", `"a"`, `"b"`, "true", "false"},
		{"text +", `"a…"`, `"b"`, "", ""},
		{"text +", redacted, `"b"`, "", ""},
		{"bool !", "true", "", "false", "true"},
		{"bool &&", "true", "false", "false", "true"},
		{"", "1", "2", "", ""},
	} {
		in := []string{x[1]}
		if x[2] != "" {
			in = append(in, x[2])
		}
		if got := calculate(x[0], in); got != x[3] {
			t.Errorf("%v gives %q", x, got)
		}
		if contradicts(x[0], x[3], x[3]) || x[4] != "" && !contradicts(x[0], x[4], x[3]) {
			t.Errorf("%v: what contradicts it is wrong", x)
		}
	}
	if contradicts("whole +", "44", calculate("whole +", []string{"200", "100"})) { // of 8 bits
		t.Error("a small number can lose its upper bits")
	}
}
