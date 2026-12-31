package main

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// nest is an object, by its place in a pool, or a list.
type nest struct {
	of   int
	list []*nest // nil for an object
	same bool    // the code has all of its elements in one variable
}

const nestPool = 6

func randomNest(r *rand.Rand, deep int) *nest {
	x := &nest{list: []*nest{}}
	for range max(1, r.Intn(5)-1) {
		var one *nest
		if deep == 0 || r.Intn(4) == 0 {
			one = &nest{of: r.Intn(nestPool)}
		} else {
			one = randomNest(r, deep-1)
		}
		n := []int{1, 1, 2, 4, 4, 4, 5}[r.Intn(7)] // from 4 on they are written once
		same := r.Intn(3) == 0
		if same && len(x.list) == 0 {
			x.same = true
		}
		for range n {
			if !same && n > 1 { // it looks the same, but other objects are in it
				one = one.other(r)
			}
			x.list = append(x.list, one)
		}
		if x.same {
			break
		}
	}
	return x
}

func (x *nest) other(r *rand.Rand) *nest {
	if x.list == nil {
		return &nest{of: r.Intn(nestPool)}
	}
	y := &nest{list: []*nest{}}
	for _, e := range x.list {
		y.list = append(y.list, e.other(r))
	}
	return y
}

// text is with the values of the objects, or with their numbers if there are any.
func (x *nest) text(ids []int, n []int) string {
	if x.list == nil {
		if ids != nil {
			return "E #" + strconv.Itoa(ids[x.of])
		}
		return fmt.Sprintf("E{n: %d}", n[x.of])
	}
	var out []string
	for _, e := range x.list {
		out = append(out, e.text(ids, n))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// vague tells whether equal neighbours are in others, so that not all numbers can be told.
func (x *nest) vague(n []int, in bool) bool {
	count, last := 0, ""
	for _, e := range x.list {
		if s := e.text(nil, n); s == last {
			count++
		} else {
			count, last = 1, s
		}
		if count == 4 && (in || e.vague(n, true)) || e.vague(n, in) {
			return true
		}
	}
	return false
}

func (x *nest) code(list, rep string) string {
	if x.list == nil {
		return fmt.Sprintf("e%d", x.of)
	}
	if x.same && len(x.list) > 1 {
		return fmt.Sprintf(rep, x.list[0].code(list, rep), len(x.list))
	}
	var out []string
	for _, e := range x.list {
		out = append(out, e.code(list, rep))
	}
	return fmt.Sprintf(list, strings.Join(out, ", "))
}

// checkNests puts lists of all shapes into an object, step by step, and compares its history with what was there.
func checkNests(t *testing.T, list, rep string, write func(steps []string) *Trace) {
	t.Helper()
	count, seed := 150, int64(1)
	if s := os.Getenv("CODETRACE_NESTS"); s != "" { // steps,seed
		fmt.Sscanf(s, "%d,%d", &count, &seed)
	}
	r := rand.New(rand.NewSource(seed))
	n := make([]int, nestPool)
	type state struct {
		x *nest
		n []int
	}
	four := &nest{list: []*nest{{of: 0}, {of: 1}, {of: 2}, {of: 3}}}
	in := &nest{list: []*nest{four, four, four, four}, same: true} // as many as in each
	first := []*nest{four, in, four, {list: []*nest{in, in, in, in}, same: true}, four, {list: []*nest{in, in, in, in, in}, same: true}, four}
	var was []state
	var steps []string
	for k := range count {
		x, code := (*nest)(nil), ""
		for i := range n { // most of them look alike most of the time
			if v := max(r.Intn(12)-10, 0); r.Intn(4) == 0 && n[i] != v {
				n[i] = v
				code += fmt.Sprintf("e%d.n = %d; ", i, v)
			}
		}
		switch c := r.Intn(4); {
		case k < len(first):
			x, code = first[k], ""
			clear(n)
		case k > 0 && c == 0:
			x = was[k-1].x // new lists with the same in them
		case k > 0 && c == 1:
			x = was[k-1].x.other(r)
		default:
			x = randomNest(r, r.Intn(3))
		}
		was = append(was, state{x, slices.Clone(n)})
		steps = append(steps, code+"h.l = "+x.code(list, rep)+"; look(h)")
	}
	tr := write(steps)
	// step is the one that a call belongs to, or -1.
	step := func(call int) int {
		for ; call >= 0; call = tr.Nodes[call].Up {
			f := strings.ToLower(tr.Fns[tr.Nodes[call].Fn].Name)
			if _, no, ok := strings.Cut(f[strings.LastIndexByte(f, '.')+1:], "step"); ok {
				k, err := strconv.Atoi(no)
				must(err)
				return k
			}
		}
		return -1
	}
	// Before the first step, the objects of the pool are passed one by one.
	ids := make([]int, nestPool)
	var pool []*Object
	for _, o := range tr.objectsOf("E") {
		for _, e := range o.Entries {
			if f := strings.ToLower(tr.Fns[tr.Nodes[e.Call].Fn].Name); strings.HasSuffix(f, "begin") && e.How == "in" {
				k, err := strconv.Atoi(e.Name[len(e.Name)-1:])
				must(err)
				ids[k], pool = o.ID, append(pool, o)
				break
			}
		}
	}
	if len(pool) != nestPool || slices.Contains(ids, 0) {
		t.Fatalf("the objects are %v", ids)
	}
	truth := func(k int) string {
		return was[k].x.text(ids, nil)
	}
	holders := tr.objectsOf("H")
	if len(holders) != 1 {
		t.Fatalf("%d holders", len(holders))
	}
	told := map[int]bool{}
	right, wrong := 0, 0
	bad := func(s string, args ...any) {
		if wrong++; wrong <= 5 {
			t.Errorf(s, args...)
		}
	}
	for _, e := range holders[0].Entries {
		if e.Field != "l" {
			continue
		}
		k, from := step(e.Call), step(e.From.Call)
		if k < 0 || from < 0 {
			continue // it was filled for the first time
		}
		told[k] = true
		if right++; truth(k) == truth(from) {
			bad("step %d: %s -> %s, but it has the same objects since step %d: %s", k, e.Old, e.New, from, truth(k))
		}
		for s, at := range map[string]int{e.Old: from, e.New: k} {
			if !strings.Contains(s, "#?") && len(s) < maxPart && !strings.Contains(s, "…") && spread(s) != truth(at) {
				bad("step %d: %s, and it was %s", at, s, truth(at))
			}
		}
	}
	missing, cut := 0, map[int]bool{}
	for i, x := range tr.Nodes {
		if strings.HasSuffix(tr.Fns[x.Fn].Name, "look") && strings.Contains(x.In[0], "…") {
			cut[step(i)] = true
		}
	}
	for k := 1; k < count; k++ {
		if told[k] || truth(k) == truth(k-1) {
			continue
		}
		if missing++; !cut[k] && !cut[k-1] && !was[k].x.vague(was[k].n, false) && !was[k-1].x.vague(was[k-1].n, false) {
			bad("step %d: nothing says that %s became %s", k, truth(k-1), truth(k))
		}
	}
	for i, o := range pool {
		now, changed := "0", 0
		for _, e := range o.Entries {
			if e.Field == "" {
				continue
			}
			k := step(e.Call)
			if k < 0 { // they are passed once more in the end
				k = count - 1
			}
			if e.Field != "n" || e.New != strconv.Itoa(was[k].n[i]) || e.Old != now {
				bad("e%d in step %d: %+v", i, k, e)
			}
			now, changed = e.New, changed+1
		}
		if now != strconv.Itoa(n[i]) {
			bad("e%d is %d in the end, not %s after %d changes", i, n[i], now, changed)
		}
	}
	t.Logf("%d changes told, %d unknown", right, missing)
	if right < count/4 || missing == 0 || wrong > 5 {
		t.Errorf("%d changes told, %d unknown, %d wrong", right, missing, wrong)
	}
}

// spread writes each of equal neighbours on its own.
func spread(v string) string {
	if !strings.HasPrefix(v, "[") {
		return v
	}
	var out []string
	for _, p := range split(v[1 : len(v)-1]) {
		x, n := run(p)
		for range n {
			out = append(out, spread(x))
		}
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func stepLines(steps []string, f string) string {
	var b strings.Builder
	for k, s := range steps {
		fmt.Fprintf(&b, f+"\n", k, s)
	}
	return b.String()
}

func TestHistoryNestsPython(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	checkNests(t, "[%s]", "[%s] * %d", func(steps []string) *Trace {
		calls := ""
		for k := range steps {
			calls += fmt.Sprintf("        step%d()\n", k)
		}
		addFile(dir, "test_nests.py", `import unittest


class E:
    def __init__(self):
        self.n = 0


class H:
    def __init__(self):
        self.l = None


e0, e1, e2, e3, e4, e5, h = E(), E(), E(), E(), E(), E(), H()


def look(x):
    pass


def begin(e0, e1, e2, e3, e4, e5):
    pass


`+stepLines(steps, "def step%d():\n    %s\n\n")+`
class NestsTest(unittest.TestCase):
    def test_nests(self):
        begin(e0, e1, e2, e3, e4, e5)
`+calls+"        begin(e0, e1, e2, e3, e4, e5)\n")
		return recorded(t, "-dir", dir, "-run", "NestsTest.test_nests")
	})
}

func TestHistoryNestsJava(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	checkNests(t, "List.of(%s)", "new ArrayList<>(Collections.nCopies(%[2]d, %[1]s))", func(steps []string) *Trace {
		calls := ""
		for k := range steps {
			calls += fmt.Sprintf("        step%d();\n", k)
		}
		addFile(dir, "src/test/java/gen/NestsTest.java", `package gen;

import java.util.*;

class NestsTest {
    static class E { int n; }
    static class H { Object l; }
    static final E e0 = new E(), e1 = new E(), e2 = new E(), e3 = new E(), e4 = new E(), e5 = new E();
    static final H h = new H();
    static void look(H x) { }
    static void begin(E e0, E e1, E e2, E e3, E e4, E e5) { }
`+stepLines(steps, "    static void step%d() { %s; }")+`
    @org.junit.jupiter.api.Test void nests() {
        begin(e0, e1, e2, e3, e4, e5);
`+calls+"        begin(e0, e1, e2, e3, e4, e5);\n    }\n}\n")
		return recorded(t, "-dir", dir, "-run", "NestsTest.nests")
	})
}

func TestHistoryNestsCSharp(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	checkNests(t, "new object[] { %s }", "Enumerable.Repeat<object>(%s, %d).ToArray()", func(steps []string) *Trace {
		calls := ""
		for k := range steps {
			calls += fmt.Sprintf("        Step%d();\n", k)
		}
		addFile(dir, "test/Traps/NestsTest.cs", `using Xunit;

namespace Traps;

public class NestsTest
{
    class E { public int n; }
    class H { public object? l; }
    static readonly E e0 = new(), e1 = new(), e2 = new(), e3 = new(), e4 = new(), e5 = new();
    static readonly H h = new();
    static void look(H x) { }
    static void Begin(E e0, E e1, E e2, E e3, E e4, E e5) { }
`+stepLines(steps, "    static void Step%d() { %s; }")+`
    [Fact]
    public void Nests()
    {
        Begin(e0, e1, e2, e3, e4, e5);
`+calls+"        Begin(e0, e1, e2, e3, e4, e5);\n    }\n}\n")
		return recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "NestsTest.Nests")
	})
}
