package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// talliedProgram has the functions a, b, c and mark, and an inner one of a.
func talliedProgram() *Program {
	var fns []Fn
	var segs [][5]int
	for i, n := range []string{"a", "b", "c", "mark"} {
		fns = append(fns, Fn{Name: n, Line: 3*i + 1, Body: 3*i + 1, End: 3*i + 3, Seg: i})
		segs = append(segs, [5]int{i, 3*i + 1, 10, 3*i + 3, 1})
	}
	fns = append(fns, Fn{Name: "a.1", Line: 2, Body: 2, End: 2, Seg: 4, Lit: true, Of: "a"})
	return kt(strings.Repeat("fun n() {\n  x { y }\n}\n", 4), fns, append(segs, [5]int{4, 2, 5, 2, 10}))
}

const fa, fb, fc, mark, made1 = 0, 1, 2, 3, 4

func in(g, fn int) event         { return event{G: g, K: "e", ID: fn} }
func out(g, fn int) event        { return event{G: g, K: "x", ID: fn} }
func task(g, fn, tok int) event  { return event{G: g, K: "e", ID: fn, Tok: tok} }
func starts(g, tok int) event    { return event{G: g, K: "g", ID: 2, Tok: tok} }
func lib(g, fn int) event        { return event{G: g, K: "e", ID: fn, Via: "lib.Pool.run"} }
func tested(g, fn int) event     { return event{G: g, K: "e", ID: fn, CS: []string{"t.kt:9"}} }
func waits(g, fn, tok int) event { return event{G: g, K: "s", ID: fn, Tok: tok} }
func goes(g, fn, tok int) event  { return event{G: g, K: "r", ID: fn, Tok: tok} }

// A count is only a fact if all that the call started is in it. What nothing tells the start of refuses it, and says where that ran.
func TestTally(t *testing.T) {
	own := lib(2, mark)
	own.Own = true
	through := lib(1, mark)
	through.CS = []string{"t.kt:9"}
	for _, x := range []struct {
		name string
		es   []event
		n    int    // calls of mark in the first call of a, or -1
		want string // of the refusal of another number, or of each
	}{
		{"nothing", []event{in(1, fa), out(1, fa)}, 0, "recorded 0"},
		{"calls of calls", []event{in(1, fa), in(1, fb), in(1, mark), out(1, mark), out(1, fb), in(1, mark), out(1, mark), out(1, fa)}, 2, "recorded 2, not 9. It counts what ran in this call and in all that it started: #2; #3"},
		{"a task", []event{in(1, fa), starts(1, 5), task(2, fb, 5), in(2, mark), out(2, mark), out(2, fb), out(1, fa)}, 1, "#2 in the coroutine #1 p.b"},
		{"a task that is it", []event{in(1, fa), starts(1, 5), task(2, mark, 5), out(2, mark), out(1, fa)}, 1, "#1, a coroutine of its own"},
		{"nested, and longer than the call", []event{in(1, fa), starts(1, 5), out(1, fa), task(2, fb, 5), starts(2, 6), out(2, fb), task(3, fc, 6), in(3, mark), out(3, mark), out(3, fc)}, 1, "#3 in the coroutine #2 p.c"},
		{"on the same thread, later", []event{in(1, fa), starts(1, 5), out(1, fa), task(1, fb, 5), in(1, mark), out(1, mark), out(1, fb)}, 1, "recorded 1"},
		{"a library's thread", []event{in(1, fa), lib(2, fb), in(2, mark), out(2, mark), out(2, fb), out(1, fa)}, -1, "sure of 0 calls of p.mark, but 1 more ran in #1 p.b, and nothing tells"},
		{"one that begins later", []event{in(1, fa), out(1, fa), lib(2, mark), out(2, mark)}, -1, "#1 p.mark"},
		{"one from before", []event{lib(2, fb), in(1, fa), in(2, mark), out(2, mark), out(1, fa), out(2, fb)}, 0, "recorded 0"},
		{"another thread that nothing tells of", []event{in(1, fa), in(2, mark), out(2, mark), out(1, fa)}, -1, "#1 p.mark"},
		{"the test did it", []event{in(1, fa), own, out(2, mark), out(1, fa)}, 0, "recorded 0"},
		{"the test goes on", []event{tested(1, fa), out(1, fa), tested(1, mark), out(1, mark)}, 0, "recorded 0"},
		{"the test goes on through a library", []event{tested(1, fa), out(1, fa), through, out(1, mark)}, 0, "recorded 0"},
		{"a loop calls it back", []event{tested(1, fa), out(1, fa), lib(1, mark), out(1, mark)}, -1, "#1 p.mark"},
		{"meanwhile on the same thread", []event{in(1, fa), waits(1, fa, 7), in(1, mark), out(1, mark), goes(1, fa, 7), out(1, fa)}, -1, "#1 p.mark"},
		{"what it starts goes on meanwhile", []event{in(1, fa), waits(1, fa, 7), in(1, fc), out(1, fc), goes(1, fa, 7), in(1, mark), out(1, mark), out(1, fa)}, 1, "recorded 1"},
		{"called back by a loop that another one runs", []event{in(1, fc), in(1, fa), out(1, fa), {K: "e", ID: mark, Back: true}, out(1, mark), out(1, fc)}, -1, "#2 p.mark"},
		{"called back by its own loop", []event{in(1, fa), {K: "e", ID: mark, Back: true}, out(1, mark), out(1, fa)}, 1, "recorded 1"},
		{"in another call", []event{in(1, fb), in(1, fa), out(1, fa), starts(1, 5), out(1, fb), task(2, mark, 5), out(2, mark)}, 0, "recorded 0"},
		{"counted", []event{in(1, fa), {K: "o", ID: mark, Of: 1, Count: 7}, starts(1, 5), task(2, fb, 5), {G: 2, K: "o", ID: mark, Of: 4, Count: 2}, out(2, fb), out(1, fa)}, 9, "9 only counted"},
		{"counted, nobody knows where", []event{in(1, fa), out(1, fa), {K: "o", ID: mark, Count: 7}}, -1, "7 more ran in what was only counted"},
		{"counted on a library's thread", []event{in(1, fa), lib(2, fb), {G: 2, K: "o", ID: mark, Of: 2, Count: 3}, out(2, fb), out(1, fa)}, -1, "3 more ran in #1 p.b"},
		{"handed to a worker", []event{in(3, fc), in(1, fa), in(3, made1), in(3, mark), out(3, mark), out(3, made1), out(1, fa), out(3, fc)}, -1, "#1 p.a.1"},
		{"a worker's own", []event{in(3, fc), in(1, fa), in(3, mark), out(3, mark), out(1, fa), out(3, fc)}, 0, "recorded 0"},
		{"made by it or by the next one", []event{tested(1, fa), out(1, fa), tested(1, fa), lib(2, made1), in(2, mark), out(2, mark), out(2, made1), out(1, fa)}, -1, "#2 p.a.1"},
	} {
		tr := played(t, talliedProgram(), nil, x.es...)
		a := call(t, tr, "p.a")
		for n := 0; n < 10; n++ {
			err := tr.prove(&Ev{Call: a, Check: "calls", Fn: "p.mark", Value: text(fmt.Sprint(n))})
			if (err == nil) != (n == x.n) {
				t.Errorf("%s: %d calls: %v", x.name, n, err)
			}
			if n == 9 && err != nil && !strings.Contains(err.Error(), x.want) {
				t.Errorf("%s: no %q in %v", x.name, x.want, err)
			}
		}
	}
}

// Work that was placed by its time isn't counted, and a call that the time limit stopped has no number.
func TestTallyUnsure(t *testing.T) {
	tr := played(t, talliedProgram(), nil, in(2, fb), in(1, fa), in(2, mark), out(2, mark), out(1, fa), out(2, fb))
	must(tr.focus(regexp.MustCompile("^p.a$")))
	tr.renumber()
	a := call(t, tr, "p.a")
	for _, n := range []text{"0", "1"} {
		if err := tr.prove(&Ev{Call: a, Check: "calls", Fn: "p.mark", Value: n}); err == nil || !strings.Contains(err.Error(), "p.mark, and nothing tells") {
			t.Errorf("in the background, %s: %v", n, err)
		}
	}
	p := talliedProgram()
	p.Loops = []Loop{{Fn: fa, Seg: 0, Line: 2, Body: 2, End: 2}}
	for _, late := range []bool{false, true} {
		tr := played(t, p, nil, in(1, fa), starts(1, 5), task(2, fb, 5), out(1, fa))
		tr.Check.Late = late
		err := tr.prove(&Ev{Call: 0, Check: "calls", Fn: "p.mark", Value: "0"})
		if late != (err != nil) || late && !strings.Contains(err.Error(), "#1 p.b was still running when the time limit stopped the test") {
			t.Errorf("late %v: %v", late, err)
		}
		tr = played(t, p, nil, in(1, fa))
		tr.Check.Late = late
		if err := tr.prove(&Ev{Call: 0, Check: "rounds", Line: 2, Value: "1"}); late != (err != nil) {
			t.Errorf("rounds, late %v: %v", late, err)
		}
	}
}

// A call that moved to where nothing tells its start is no call that is gone, and isn't one of the test now.
func TestTallyChanged(t *testing.T) {
	before := []event{in(1, fa), starts(1, 5), task(2, mark, 5), out(2, mark), out(1, fa)}
	after := []event{in(1, fa), lib(2, mark), out(2, mark), out(1, fa)}
	key := func(t *Trace, i int) string { return "p" + t.Fns[i].Name }
	compared := func(a, b []event) (*comparison, string) {
		c := &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}}
		c.add(0, []*Trace{played(t, talliedProgram(), nil, a...)}, []*Trace{played(t, talliedProgram(), nil, b...)}, key, key, func(string) map[int]int { return nil })
		return c, strings.Join(c.fns["pa"].lost, "; ")
	}
	for i, x := range [][2][]event{{before, after}, {after, before}} {
		c, lost := compared(x[0], x[1])
		for _, d := range append(c.fns["pa"].diffs, c.roots[0]...) {
			if d.Kind == "calls" {
				t.Errorf("%d: %+v", i, d)
			}
		}
		if !strings.Contains(lost, "nothing tells what started #1 p.mark") {
			t.Errorf("%d: %q", i, lost)
		}
	}
	c, lost := compared(before, []event{in(1, fa), out(1, fa)})
	if d := c.fns["pa"].diffs; len(d) != 1 || d[0].A != "called 1 time" || d[0].B != notCalled || lost != "" {
		t.Errorf("one that is gone: %+v %q", d, lost)
	}
}

// Go's recorder tells what a test itself started, and what only a library did.
func TestTallyGo(t *testing.T) {
	if apart(t) {
		return
	}
	dir := tree(t, map[string]string{"go.mod": "module shop\n\ngo 1.25\n", "shop.go": `package shop

import "sync"

func Mark() {}

func Plain(done chan bool) {
	go func() {
		go func() { Mark(); done <- true }()
	}()
	<-done
}

func Late(gate chan bool, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() { defer wg.Done(); <-gate; Mark() }()
}

func Pool() {
	var wg sync.WaitGroup
	wg.Go(func() { Mark() })
	wg.Wait()
}

func None() {}
`, "shop_test.go": `package shop

import (
	"sync"
	"testing"
)

func TestAll(t *testing.T) {
	None()
	Plain(make(chan bool))
	gate, wg := make(chan bool), &sync.WaitGroup{}
	Late(gate, wg)
	gate <- true
	wg.Wait()
	t.Run("sub", func(t *testing.T) { Mark() })
	done := make(chan bool)
	go func() { Mark(); done <- true }()
	<-done
	Pool()
}
`})
	tr := recorded(t, "-dir", dir, "-run", "TestAll")
	for name, n := range map[string]int{"None": 0, "Plain": 1, "Late": 1, "Pool": -1} {
		for k := range 3 {
			err := tr.prove(&Ev{Call: call(t, tr, "shop."+name), Check: "calls", Fn: "shop.Mark", Value: text(fmt.Sprint(k))})
			if (err == nil) != (k == n) {
				t.Errorf("%s: %d calls: %v", name, k, err)
			}
			if n < 0 && !strings.Contains(fmt.Sprint(err), "shop.Pool.func1") {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	has(t, printed(t, func() { tr.print(call(t, tr, "shop.Pool"), 0, false) }), "ran meanwhile, and nothing tells what started it: #")
}

// A callback of asyncio's loop has no known start, though a test's code is on the stack below the loop.
func TestTallyPython(t *testing.T) {
	dir := pythonProject(t, "python-kit", true)
	must(os.WriteFile(filepath.Join(dir, "shop.py"), []byte("import asyncio\n\n\ndef mark():\n    return 1\n\n\ndef soon():\n    asyncio.get_running_loop().call_soon(mark)\n\n\ndef none():\n    return 0\n\n\nasync def tasks():\n    await asyncio.create_task(later())\n\n\nasync def later():\n    await asyncio.sleep(0)\n    mark()\n"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "test_shop.py"), []byte("import asyncio\n\nimport shop\n\n\nasync def work():\n    await shop.tasks()\n    shop.none()\n    shop.mark()\n\n\nasync def more():\n    shop.soon()\n    await asyncio.sleep(0.01)\n\n\ndef test_work():\n    asyncio.run(work())\n\n\ndef test_more():\n    asyncio.run(more())\n"), 0o600))
	work, more := recorded(t, "-lang", "python", "-dir", dir, "-run", "test_work"), recorded(t, "-lang", "python", "-dir", dir, "-run", "test_more")
	for name, n := range map[string]int{"shop.tasks": 1, "shop.none": 0, "test_shop.test_work": 2, "test_shop.test_more": 1, "shop.soon": -1} {
		tr := work
		if name == "shop.soon" || name == "test_shop.test_more" {
			tr = more
		}
		for k := range 3 {
			err := tr.prove(&Ev{Call: call(t, tr, name), Check: "calls", Fn: "shop.mark", Value: text(fmt.Sprint(k))})
			if (err == nil) != (k == n) {
				t.Errorf("%s: %d calls: %v", name, k, err)
			}
		}
	}
}
