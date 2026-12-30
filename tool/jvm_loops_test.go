package main

import (
	"cmp"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestRandomLoops writes functions with loops of all kinds in each other, runs them here and in a
// JVM, and compares the rounds and values that were recorded with those that they had here.
func TestRandomLoops(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	files, seed := 6, int64(1)
	if s := os.Getenv("CODETRACE_LOOPS"); s != "" { // files,seed
		fmt.Sscanf(s, "%d,%d", &files, &seed)
	}
	for _, x := range []struct{ project, tool, src, test, ext, help string }{
		{"jvm-java", "mvn", "src/main/java/gen", "src/test/java/gen/LoopsTest.java", ".java", "Tick.java"},
		{"jvm-kotlin", "gradle", "core/src/main/kotlin/gen", "core/src/test/kotlin/gen/LoopsTest.kt", ".kt", "Tick.kt"},
	} {
		dir := jvmProject(t, x.project, x.tool)
		kotlin := x.ext == ".kt"
		w := func(name, s string) {
			p := filepath.Join(dir, name)
			must(os.MkdirAll(filepath.Dir(p), 0o700))
			must(os.WriteFile(p, []byte(s), 0o600))
		}
		want := map[string]*looped{}
		var calls strings.Builder
		for n := range files {
			g := &loopGen{r: rand.New(rand.NewSource(seed*1000 + int64(n))), kotlin: kotlin}
			class := fmt.Sprintf("G%d", n)
			g.line("package gen%s", g.end())
			g.line(map[bool]string{true: "object " + class + " {", false: "class " + class + " {"}[kotlin])
			for m := range 25 {
				name := fmt.Sprintf("m%d", m)
				r := g.method(name, seed+int64(m))
				want[class+"."+name] = r
				if kotlin {
					fmt.Fprintf(&calls, "        Tick.start(%d); try { %s.%s() } catch (e: RuntimeException) { }\n", seed+int64(m), class, name)
				} else {
					fmt.Fprintf(&calls, "        Tick.start(%d); try { %s.%s(); } catch (RuntimeException e) { }\n", seed+int64(m), class, name)
				}
			}
			g.line("}")
			w(filepath.Join(x.src, class+x.ext), g.b.String())
		}
		if kotlin {
			w(filepath.Join(x.src, x.help), tickKotlin)
			w(x.test, "package gen\n\nclass LoopsTest {\n    @org.junit.jupiter.api.Test fun all() {\n"+calls.String()+"    }\n}\n")
		} else {
			w(filepath.Join(x.src, x.help), tickJava)
			w(x.test, "package gen;\n\nclass LoopsTest {\n    @org.junit.jupiter.api.Test void all() {\n"+calls.String()+"    }\n}\n")
		}
		args := []string{"-dir", dir, "-run", "LoopsTest.all", "-skip", "Tick"}
		if kotlin {
			args = append(args, "-pkg", ":core")
		}
		compareLoops(t, recorded(t, args...), want, x.ext)
	}
}

// compareLoops tells where the recording differs from what the functions did here. A loop may be missing if the
// recording says so, which has to be rare.
func compareLoops(t *testing.T, tr *Trace, want map[string]*looped, ext string) {
	t.Helper()
	if len(tr.Check.Mismatches) > 0 {
		t.Errorf("%s: %v", ext, few(tr.Check.Mismatches))
	}
	all, loops, bad, told := len(want), 0, 0, 0
	for i, n := range tr.Nodes {
		f := tr.Fns[n.Fn]
		r := want[f.Name]
		if r == nil {
			continue
		}
		delete(want, f.Name)
		type at struct {
			q int
			s string
		}
		var got []at
		known := map[int]bool{}
		for _, l := range tr.Loops {
			if l.Fn == n.Fn {
				known[l.Line] = true
				for _, q := range tr.rounds(i, l, n.From, n.To+1) {
					got = append(got, at{q, fmt.Sprintf("round of %d", l.Line)})
				}
			}
		}
		for _, v := range n.Vals {
			if v.N[0] == "x" {
				got = append(got, at{v.Q, "x=" + v.V[0]})
			}
		}
		slices.SortStableFunc(got, func(a, b at) int { return cmp.Compare(a.q, b.q) })
		var have, should []string
		for _, a := range got {
			have = append(have, a.s)
		}
		for l, again := range r.loops {
			loops++
			if again && !known[l] {
				at := fmt.Sprintf("the loop at %s:%d aren't recorded", f.File, l)
				if slices.ContainsFunc(tr.Check.Notes, func(s string) bool { return strings.Contains(s, at) }) {
					told++
					continue
				}
				have = append(have, fmt.Sprintf("the loop at line %d is missing", l))
			}
		}
		for _, e := range r.log {
			if p := strings.Fields(e); len(p) == 3 && p[0] != "round" { // a condition that never has another turn is no loop to the compiler
				if k, _ := strconv.Atoi(p[1]); known[k] == (p[0] == "each") {
					should = append(should, p[2])
				}
				continue
			}
			if l, ok := strings.CutPrefix(e, "round of "); ok {
				if k, _ := strconv.Atoi(l); !known[k] {
					continue
				}
			}
			should = append(should, e)
		}
		if !slices.Equal(have, should) {
			if bad++; bad <= 3 {
				k := 0
				for k < min(len(have), len(should)) && have[k] == should[k] {
					k++
				}
				t.Errorf("%s%s: after %v recorded %v, not %v\n%s", f.Name, ext, have[max(0, k-4):k], have[k:min(len(have), k+4)], should[k:min(len(should), k+4)], numbered(tr, f))
			}
		}
	}
	if len(want) > 0 {
		t.Errorf("%s: %d functions weren't recorded", ext, len(want))
	}
	if told > loops/100 {
		t.Errorf("%s: %d of %d loops have no rounds, as the recording says", ext, told, loops)
	}
	t.Logf("%s: %d loops in %d functions, %d functions differ, %d loops without rounds, as the recording says", ext, loops, all, bad, told)
}

func numbered(tr *Trace, f Fn) string {
	var b strings.Builder
	for k, l := range tr.source(f) {
		fmt.Fprintf(&b, "%4d %s\n", f.Line+k, l)
	}
	return b.String()
}

const tickJava = `package gen;

public class Tick {
    public static class Stop extends RuntimeException { }
    public static class X extends RuntimeException { }
    static int left; static long s;
    static void start(long seed) { s = seed; left = 150; }
    static void tick() { if (left-- <= 0) throw new Stop(); }
    static boolean q() { tick(); s = (s * 1103515245L + 12345L) & 0x7fffffffL; return (s >> 16) % 5 > 1; }
    static int n(int k) { tick(); return k; }
}
`
const tickKotlin = `package gen

object Tick {
    class Stop : RuntimeException()
    class X : RuntimeException()
    var left = 0
    var s = 0L
    fun start(seed: Long) { s = seed; left = 150 }
    fun tick() { if (left-- <= 0) throw Stop() }
    fun q(): Boolean { tick(); s = (s * 1103515245L + 12345L) and 0x7fffffffL; return (s shr 16) % 5 > 1 }
    fun n(k: Int): Int { tick(); return k }
}
`

// looped is what a function should have done.
type looped struct {
	log   []string
	loops map[int]bool // by line, and whether it had another round
	left  int
	s     int64
}
type stopped struct{ why string } // Stop or X, as a panic

func (r *looped) tick() {
	if r.left <= 0 {
		r.left--
		panic(stopped{"Stop"})
	}
	r.left--
}
func (r *looped) q() bool {
	r.tick()
	r.s = (r.s*1103515245 + 12345) & 0x7fffffff
	return (r.s>>16)%5 > 1
}

// exit is how a statement ended: "" at its end, or with break or continue of a loop.
type exit struct {
	word string
	loop int
}
type action func(r *looped) exit

// loopGen writes a program and makes what does the same here.
type loopGen struct {
	r      *rand.Rand
	kotlin bool
	csharp bool // no names for loops
	b      strings.Builder
	n, in  int
	labels []int // the loops around, by line, from the outside in
	named  map[int]bool
	count  int
	room   int
	plain  bool // only loops that end by themselves
}

func (g *loopGen) end() string {
	if g.kotlin {
		return ""
	}
	return ";"
}
func (g *loopGen) line(s string, a ...any) {
	s = fmt.Sprintf(strings.Repeat("    ", g.in)+s+"\n", a...)
	if g.r.Intn(2) == 0 { // a condition over several lines
		next := "\n" + strings.Repeat("    ", g.in+2)
		s = strings.NewReplacer(" && ", next+"&& ", " || ", next+"|| ").Replace(s)
	}
	g.n += strings.Count(s, "\n")
	g.b.WriteString(s)
}

func (g *loopGen) method(name string, seed int64) *looped {
	g.in, g.labels, g.named, g.count, g.room = 1, nil, map[int]bool{}, 0, 5+g.r.Intn(12)
	if g.kotlin {
		g.line("fun %s() {", name)
	} else {
		g.line("static void %s() {", name)
	}
	g.in++
	g.line(map[bool]string{true: "var x = 0", false: "int x = 0;"}[g.kotlin])
	do, _ := g.block(0)
	g.in--
	g.line("}")
	r := &looped{loops: map[int]bool{}, left: 150, s: seed, log: []string{"x=0"}}
	func() {
		defer func() { recover() }()
		do(r)
	}()
	return r
}

// block writes statements. ends tells whether what comes after them can be reached.
func (g *loopGen) block(depth int) (action, bool) {
	var all []action
	ends := true
	for k := 1 + g.r.Intn(3); k > 0 && ends; k-- {
		var x action
		x, ends = g.statement(depth)
		all = append(all, x)
	}
	return func(r *looped) exit {
		for _, x := range all {
			if e := x(r); e.word != "" {
				return e
			}
		}
		return exit{}
	}, ends
}

func (g *loopGen) assign() action {
	g.count++
	k := g.count
	g.line("x = Tick.n(%d)%s", k, g.end())
	return func(r *looped) exit {
		r.tick()
		r.log = append(r.log, fmt.Sprintf("x=%d", k))
		return exit{}
	}
}

// leave is a break or continue of a loop around.
func (g *loopGen) leave() (string, action) {
	word, k := []string{"break", "continue"}[g.r.Intn(2)], len(g.labels)-1
	s := word
	if g.r.Intn(3) == 0 && !g.csharp {
		k = g.r.Intn(len(g.labels))
		s += map[bool]string{true: "@", false: " "}[g.kotlin] + fmt.Sprintf("l%d", g.labels[k])
	}
	l := g.labels[k]
	return s + g.end(), func(r *looped) exit { return exit{word, l} }
}

func (g *loopGen) condition(depth int) (string, func(r *looped) bool) {
	if g.r.Intn(3) > 0 || depth > 1 {
		if g.r.Intn(4) == 0 {
			return "!Tick.q()", func(r *looped) bool { return !r.q() }
		}
		return "Tick.q()", (*looped).q
	}
	a, x := g.condition(depth + 1)
	b, y := g.condition(depth + 1)
	if g.r.Intn(2) == 0 {
		return "(" + a + " && " + b + ")", func(r *looped) bool { return x(r) && y(r) }
	}
	return "(" + a + " || " + b + ")", func(r *looped) bool { return x(r) || y(r) }
}
func bare(s string) string {
	if strings.HasPrefix(s, "(") {
		return s[1 : len(s)-1]
	}
	return s
}

func (g *loopGen) statement(depth int) (action, bool) {
	g.room--
	if g.room < 0 || depth > 5 {
		return g.assign(), true
	}
	switch k := g.r.Intn(12); {
	case k < 6:
		return g.loop(depth)
	case k < 7:
		return g.assign(), true
	case k < 9 && len(g.labels) > 0:
		c, q := g.condition(0)
		s, x := g.leave()
		if g.r.Intn(2) == 0 {
			g.line("if (%s) %s", bare(c), s)
		} else {
			g.line("if (%s) {", bare(c))
			g.line("    %s", s)
			g.line("}")
		}
		return func(r *looped) exit {
			if q(r) {
				return x(r)
			}
			return exit{}
		}, true
	case k < 10:
		c, q := g.condition(0)
		g.line("if (%s) {", bare(c))
		g.in++
		a, one := g.block(depth + 1)
		g.in--
		if g.r.Intn(2) == 0 {
			g.line("}")
			return func(r *looped) exit {
				if q(r) {
					return a(r)
				}
				return exit{}
			}, true
		}
		g.line("} else {")
		g.in++
		b, two := g.block(depth + 1)
		g.in--
		g.line("}")
		return func(r *looped) exit {
			if q(r) {
				return a(r)
			}
			return b(r)
		}, one || two
	}
	return g.try(depth)
}

func (g *loopGen) try(depth int) (action, bool) {
	catches, finally := g.r.Intn(3) > 0, g.r.Intn(2) == 0
	g.line("try {")
	g.in++
	throws := g.r.Intn(2) == 0
	if throws {
		g.line("if (Tick.q()) throw %sTick.X()%s", map[bool]string{true: "", false: "new "}[g.kotlin], g.end())
	}
	body, ends := g.block(depth + 1)
	g.in--
	do := func(r *looped) exit {
		if throws && r.q() {
			panic(stopped{"X"})
		}
		return body(r)
	}
	if catches || !finally {
		g.line(map[bool]string{true: "} catch (e%d: Tick.X) {", false: "} catch (Tick.X e%d) {"}[g.kotlin], g.n)
		g.in++
		handler, on := g.block(depth + 1)
		g.in--
		ends = ends || on
		was := do
		do = func(r *looped) (e exit) {
			caught := false
			func() {
				defer func() {
					if p := recover(); p != nil {
						if p.(stopped).why != "X" {
							panic(p)
						}
						caught = true
					}
				}()
				e = was(r)
			}()
			if caught {
				return handler(r)
			}
			return e
		}
	}
	if finally {
		g.line("} finally {")
		g.in++
		around := g.labels
		was := g.plain
		g.labels, g.plain = nil, true // it doesn't leave the loops around it
		last, on := g.block(depth + 3)
		g.labels, g.plain = around, was
		g.in--
		ends = ends && on
		try := do
		do = func(r *looped) exit {
			var thrown any
			var e exit
			func() {
				defer func() { thrown = recover() }()
				e = try(r)
			}()
			last(r)
			if thrown != nil {
				panic(thrown)
			}
			return e
		}
	}
	g.line("}")
	return do, ends
}

func (g *loopGen) loop(depth int) (action, bool) {
	me := g.n + 1
	if !g.csharp { // every loop has a name, so that any can be left
		me++
		g.line(map[bool]string{true: "l%d@", false: "l%d:"}[g.kotlin], me)
	}
	g.labels = append(g.labels, me)
	defer func() { g.labels = g.labels[:len(g.labels)-1] }()
	inner := func() (action, bool) {
		g.in++
		defer func() { g.in-- }()
		return g.block(depth + 1)
	}
	round := func(r *looped, body action, had *int) (exit, bool) { // true: leave the loop
		if *had++; *had > 1 {
			r.loops[me] = true
		} else if !r.loops[me] {
			r.loops[me] = false
		}
		r.log = append(r.log, fmt.Sprintf("round of %d", me))
		e := body(r)
		if e.word != "" && e.loop == me {
			return exit{}, e.word == "break"
		}
		return e, e.word != ""
	}
	from := g.b.Len()
	leaves := func(word string) bool { // a break or continue of this loop is somewhere in it
		s := g.b.String()[from:]
		if strings.Contains(s, fmt.Sprintf("%s l%d;", word, me)) || strings.Contains(s, fmt.Sprintf("%s@l%d\n", word, me)) {
			return true
		}
		// One without a name counts if no other loop is around it, which its indentation tells.
		depth, loops := 0, []int{}
		for _, l := range strings.Split(s, "\n") {
			x := strings.TrimLeft(l, " ")
			depth = (len(l) - len(x)) / 4
			for len(loops) > 0 && x != "" && depth <= loops[len(loops)-1] {
				loops = loops[:len(loops)-1]
			}
			if strings.HasPrefix(x, "while") || strings.HasPrefix(x, "for") || x == "do {" {
				loops = append(loops, depth)
			}
			if (strings.HasSuffix(x, word+";") || strings.HasSuffix(x, word)) && len(loops) == 1 {
				return true
			}
		}
		return false
	}
	k := g.r.Intn(7)
	if g.plain && (k == 2 || k == 3) {
		k = 4
	}
	switch k {
	case 0, 1:
		c, q := g.condition(0)
		set := ""
		if !g.kotlin && g.r.Intn(3) == 0 { // it is told at the start of the round
			g.count++
			set = fmt.Sprintf("x=%d", g.count)
			g.line("while ((x = Tick.n(%d)) > 0 && %s) {", g.count, c)
			was := q
			q = func(r *looped) bool {
				r.tick()
				r.log = append(r.log, fmt.Sprintf("once %d %s", me, set))
				return was(r)
			}
		} else {
			g.line("while (%s) {", bare(c))
		}
		body, _ := inner()
		g.line("}")
		if set != "" {
			was := body
			body = func(r *looped) exit { r.log = append(r.log, fmt.Sprintf("each %d %s", me, set)); return was(r) }
		}
		return func(r *looped) exit {
			for n := 0; q(r); {
				if e, out := round(r, body, &n); out {
					return e
				}
			}
			return exit{}
		}, true
	case 2, 3:
		g.line(map[bool]string{true: "while (true) {", false: "for (;;) {"}[g.kotlin || k == 3])
		body, _ := inner()
		g.line("}")
		return func(r *looped) exit {
			for n := 0; ; {
				if e, out := round(r, body, &n); out {
					return e
				}
			}
		}, leaves("break")
	case 4:
		n := 1 + g.r.Intn(3) // none at all in while (true) would never end
		i := fmt.Sprintf("i%d", me)
		switch {
		case g.kotlin && g.r.Intn(2) == 0:
			g.line("for (%s in 1..%d) {", i, n)
		case g.kotlin:
			g.line("for (%s in List(%d) { it }) {", i, n)
		default:
			g.line("for (int %s = 0; %s < %d; %s++) {", i, i, n, i)
		}
		body, _ := inner()
		g.line("}")
		return func(r *looped) exit {
			had := 0
			for range n {
				if e, out := round(r, body, &had); out {
					return e
				}
			}
			return exit{}
		}, true
	}
	always := g.r.Intn(4) == 0 && !g.plain
	g.line("do {")
	body, ends := inner()
	ends = ends || leaves("continue")
	c, q := g.condition(0)
	if always {
		c, q = "true", func(*looped) bool { return true }
	}
	g.line("} while (%s)%s", bare(c), g.end())
	return func(r *looped) exit {
		for n := 0; ; {
			if e, out := round(r, body, &n); out {
				return e
			}
			if !q(r) {
				return exit{}
			}
		}
	}, ends && !always || leaves("break")
}
