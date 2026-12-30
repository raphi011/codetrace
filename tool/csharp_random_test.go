package main

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestCSharpRandom writes programs with most statements of C# in each other. They log their own calls,
// results and rounds. Both runs of the test have to log the same, and the recording has to agree with it.
// Coverlet counts the statements of the first one.
func TestCSharpRandom(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	files, seed := 5, int64(1)
	if s := os.Getenv("CODETRACE_RANDOM"); s != "" { // files,seed
		fmt.Sscanf(s, "%d,%d", &files, &seed)
	}
	dir := csharpProject(t)
	var calls strings.Builder
	for n := range files {
		g := &csharpGen{r: rand.New(rand.NewSource(seed*1000 + int64(n))), class: fmt.Sprintf("R%d", n)}
		addFile(dir, "test/Shop.Tests/"+g.class+".cs", g.write())
		for m := range csharpFns {
			fmt.Fprintf(&calls, "        for (var i = 0; i < 4; i++) { Dice.Start(i * 77 + %d); try { %s; } catch (Exception e) when (e is Dice.Stop or Dice.X or InvalidOperationException) { } }\n", m, g.call(m, "3", "i"))
		}
	}
	addFile(dir, "test/Shop.Tests/Dice.cs", csharpDice)
	addFile(dir, "test/Shop.Tests/RandomTest.cs", "namespace Gen;\n\npublic class RandomTest {\n    [Xunit.Fact] public async Task All() {\n"+calls.String()+"        Dice.Save();\n    }\n}\n")
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("GEN_LOG", log)
	tr := recorded(t, "-dir", dir, "-run", "RandomTest.All", "-skip", "Dice")
	if len(tr.Check.Mismatches) > 0 || tr.Test != "passed" {
		t.Errorf("%s: %v %v", tr.Test, few(tr.Check.Mismatches), tr.Check.Causes)
	}
	for _, n := range tr.Check.Notes {
		if strings.HasPrefix(n, "This isn't recorded") {
			t.Error(n)
		}
	}
	b, err := os.ReadFile(log)
	must(err)
	runs := strings.Split(strings.TrimSpace(string(b)), "----\n")
	set := map[string][]string{} // what was assigned, by what to
	for _, l := range strings.Split(runs[len(runs)-1], "\n") {
		if f := strings.Fields(l); len(f) == 3 && f[0] == "set" {
			set[f[1]] = append(set[f[1]], f[2])
		}
	}
	if len(runs) != 3 || runs[1] != runs[2]+"\n" && strings.TrimSpace(runs[1]) != strings.TrimSpace(runs[2]) {
		t.Fatalf("%d logs, or they differ", len(runs)-1)
	}
	type at struct {
		q int
		s string
	}
	var got, sets []at
	rounds := map[string]int{}
	for i, n := range tr.Nodes {
		f := tr.Fns[n.Fn]
		if !strings.HasPrefix(f.Name, "R") || strings.Contains(f.Name, "lambda") || strings.HasPrefix(f.Name, "RandomTest") {
			continue
		}
		for _, l := range tr.Loops {
			if l.Fn == n.Fn {
				rounds[fmt.Sprintf("%s:%d", strings.Split(f.Name, ".")[0], l.Line)] += len(tr.rounds(i, l, n.From, n.To+1))
			}
		}
		for _, v := range n.Vals {
			if k := assigned.FindStringSubmatch(v.N[0]); k != nil {
				sets = append(sets, at{v.Q, strings.Split(f.Name, ".")[0] + "." + k[1] + " " + v.V[0]})
			}
		}
		if len(n.In) != 2 {
			continue
		}
		got = append(got, at{n.From, "in " + f.Name + " " + strings.Join(n.In, " ")})
		if n.Panic == 0 && !n.Dropped && len(n.Out) > 0 {
			got = append(got, at{n.To, "out " + f.Name + " " + n.Out[0]})
		}
	}
	slices.SortFunc(got, func(a, b at) int { return a.q - b.q })
	slices.SortFunc(sets, func(a, b at) int { return a.q - b.q })
	saw := map[string][]string{}
	for _, a := range sets {
		k, v, _ := strings.Cut(a.s, " ")
		saw[k] = append(saw[k], v)
	}
	for k, v := range set {
		if !slices.Equal(saw[k], v) {
			t.Errorf("%s got %v, not %v", k, saw[k], v)
		}
	}
	if len(set) == 0 || len(set) != len(saw) {
		t.Errorf("%d places are assigned, the recording has %d", len(set), len(saw))
	}
	var want []string
	said, maybe := map[string]int{}, map[string]int{}
	for _, l := range strings.Split(strings.TrimSpace(runs[2]), "\n") {
		if l, ok := strings.CutPrefix(l, "round "); ok {
			said[l]++
		} else if l, ok := strings.CutPrefix(l, "maybe "); ok {
			maybe[l]++
		} else if !strings.HasPrefix(l, "say ") && !strings.HasPrefix(l, "set ") {
			want = append(want, l)
		}
	}
	var sure []at
	for _, a := range got { // a result before a finally may never have arrived
		if k := len(sure); (k >= len(want) || want[k] != a.s) && maybe[a.s] > 0 {
			maybe[a.s]--
		} else {
			sure = append(sure, a)
		}
	}
	got = sure
	for k := range max(len(got), len(want)) {
		if k >= len(got) || k >= len(want) || got[k].s != want[k] {
			t.Errorf("after %d of %d and %d: recorded %v, not %v", k, len(got), len(want), got[min(k, len(got)):min(k+3, len(got))], want[min(k, len(want)):min(k+3, len(want))])
			break
		}
	}
	bad := 0
	for l, n := range rounds {
		if said[l] != n {
			if bad++; bad < 8 {
				t.Errorf("the loop at %s has %d rounds, not %d", l, n, said[l])
			}
		}
	}
	t.Logf("%d calls and results, %d loops with %d rounds", len(got), len(rounds), len(want))
}

const csharpFns = 16

var assigned = regexp.MustCompile(`^(a\d+)[.\[]`)

// csharpGen writes a class. Of its functions some are async, some are iterators, some both.
type csharpGen struct {
	r           *rand.Rand
	class       string
	b           strings.Builder
	n, in, id   int
	async, iter bool
	still       bool
	loops, room int
	finally     int
	guard       int // in a try with a finally, or a using
	name        string
}

func (g *csharpGen) line(s string, a ...any) {
	g.n++
	fmt.Fprintf(&g.b, strings.Repeat("    ", g.in)+s+"\n", a...)
}
func (g *csharpGen) kind(m int) (async, iter bool) { return m%4 == 1 || m%8 == 3, m%4 == 2 || m%8 == 3 }

// call is an expression that calls a function and gives an int.
func (g *csharpGen) call(m int, d, x string) string {
	s := fmt.Sprintf("%s.M%d(%s, %s)", g.class, m, d, x)
	switch async, iter := g.kind(m); {
	case async && iter:
		return "await Dice.Sum(" + s + ")"
	case async:
		return "await " + s
	case iter:
		return s + ".Sum()"
	}
	return s
}

func (g *csharpGen) write() string {
	g.line("namespace Gen;")
	g.line("public record P%s(int A, string? B);", g.class)
	g.line("public class %s {", g.class)
	for m := range csharpFns {
		g.async, g.iter = g.kind(m)
		g.name = fmt.Sprintf("%s.M%d", g.class, m)
		g.in, g.room, g.loops = 1, 8+g.r.Intn(14), 0
		t := "static int"
		switch {
		case g.async && g.iter:
			t = "static async IAsyncEnumerable<int>"
		case g.async:
			t = []string{"static async Task<int>", "static async ValueTask<int>"}[g.r.Intn(2)]
		case g.iter:
			t = "static IEnumerable<int>"
		}
		g.line("public %s M%d(int d, int x) {", t, m)
		g.in++
		g.line("Dice.In(\"%s\", d, x);", g.name)
		if g.block(0) {
			g.end("x")
		}
		g.in--
		g.line("}")
	}
	g.line("static int Twice(int d, ref int x, out int y) { x++; y = d * 2; return x + y; }")
	g.line("static int Odd(object? o) => o switch { int n when n %% 2 == 1 => 1, int and > 4 => 2, string { Length: > 1 } s => s.Length, null => 3, _ => 0 };")
	g.line("}")
	return g.b.String()
}

func (g *csharpGen) end(x string) {
	if g.iter {
		if g.finally == 0 && !g.still {
			g.line("yield break;")
		}
		return
	}
	how := "Out"
	if g.guard > 0 {
		how = "Maybe" // what is in a finally comes after it, and may throw
	}
	g.line("return Dice.%s(\"%s\", %s);", how, g.name, x)
}

func (g *csharpGen) next() int { g.id++; return g.id }

// value is an int.
func (g *csharpGen) value(depth int) string {
	if depth > 2 {
		return []string{"x", "d", "1", "x + d", "Dice.N(3)"}[g.r.Intn(5)]
	}
	a := func() string { return g.value(depth + 1) }
	switch g.r.Intn(17) {
	case 0:
		return fmt.Sprintf("(%s ? %s : %s)", g.cond(1), a(), a())
	case 1:
		return fmt.Sprintf("(%s switch { 0 => %s, 1 or 2 => %s, var k%d when k%[4]d > 5 => k%[4]d, _ => %[5]s })", a(), a(), a(), g.next(), a())
	case 2:
		return fmt.Sprintf("(Dice.Maybe() ?? %s)", a())
	case 3:
		return fmt.Sprintf("(Dice.Text()?.Length ?? %s)", a())
	case 4:
		return fmt.Sprintf("new[] { %s, %s, 3 }.Where(v => v > d).Select(v => v + 1).Sum()", a(), a())
	case 5, 6, 7:
		m := g.r.Intn(csharpFns)
		if async, _ := g.kind(m); async && !g.async {
			return a()
		}
		return "(d > 0 ? " + g.call(m, "d - 1", a()) + " : 0)"
	case 8:
		return fmt.Sprintf("Odd(%s)", []string{a(), "null", "\"ab\"", "d"}[g.r.Intn(4)])
	case 9:
		return fmt.Sprintf("(new P%s(%s, null) with { B = $\"{%s}\" }).A", g.class, a(), a())
	case 10:
		if g.async {
			return "await Task.FromResult(" + a() + ")"
		}
		return "Math.Max(" + a() + ", " + a() + ")"
	case 11:
		return "((Func<int, int>)(v => v + d))(" + a() + ")"
	}
	return a()
}

func (g *csharpGen) cond(depth int) string {
	switch n := g.r.Intn(6); {
	case n < 3 || depth > 2:
		return "Dice.Q()"
	case n == 3:
		return "(" + g.cond(depth+1) + " && " + g.cond(depth+1) + ")"
	case n == 4:
		return "(" + g.cond(depth+1) + " || " + g.cond(depth+1) + ")"
	}
	return fmt.Sprintf("%s > %d", g.value(depth+1), g.r.Intn(6))
}

// block writes statements, and tells whether what follows can be reached.
func (g *csharpGen) block(depth int) bool {
	for k := 1 + g.r.Intn(4); k > 0; k-- {
		if !g.statement(depth) {
			return false
		}
	}
	return true
}
func (g *csharpGen) inner(depth int) bool {
	g.in++
	defer func() { g.in-- }()
	return g.block(depth + 1)
}

// round opens the body of a loop.
func (g *csharpGen) round(depth int, close string) {
	at := g.n
	g.in++
	g.line("Dice.Round(\"%s:%d\");", g.class, at)
	g.in--
	was := g.loops
	g.loops = 1
	g.inner(depth)
	g.loops = was
	g.line(close)
}

func (g *csharpGen) statement(depth int) bool {
	g.room--
	if g.room < 0 || depth > 4 {
		g.line("x = (x * 7 + %s) %% 1000;", g.value(2))
		return true
	}
	switch k := g.r.Intn(30); k {
	case 0, 1:
		g.line("if (%s) {", g.cond(0))
		a, b := g.inner(depth), true
		switch g.r.Intn(3) {
		case 0:
			g.line("} else {")
			b = g.inner(depth)
			g.line("}")
		case 1:
			g.line("}")
			g.line("else if (%s) x = %s;", g.cond(1), g.value(1))
			g.line("else x -= %s;", g.value(1))
		default:
			g.line("}")
		}
		return a || b
	case 2:
		g.line("while (%s) {", g.cond(0))
		g.round(depth, "}")
	case 3:
		g.line("for (int i%d = 0, j%[1]d = %d; i%[1]d < j%[1]d; i%[1]d++) {", g.next(), g.r.Intn(4))
		g.round(depth, "}")
	case 4:
		g.line("foreach (var v%d in %s) {", g.next(), []string{"new[] { 1, x }", "Enumerable.Range(0, 3).Where(v => v != 1)", "new List<int> { d, x, 5 }", "\"abc\""}[g.r.Intn(4)])
		g.round(depth, "}")
	case 5:
		m := 2 + 4*g.r.Intn(csharpFns/4)
		if d := g.next(); g.async && g.r.Intn(2) == 0 {
			g.line("if (d > 0) await foreach (var v%d in M3(d - 1, x)) {", d)
		} else {
			g.line("if (d > 0) foreach (var v%d in M%d(d - 1, x)) {", d, m)
		}
		g.round(depth, "}")
	case 6:
		g.line("do {")
		at := g.n
		g.in++
		g.line("Dice.Round(\"%s:%d\");", g.class, at)
		g.in--
		was := g.loops
		g.loops = 1
		g.inner(depth)
		g.loops = was
		g.line("} while (%s);", g.cond(0))
	case 7, 8:
		if g.loops > 0 {
			g.line("if (%s) %s;", g.cond(1), []string{"break", "continue"}[g.r.Intn(2)])
		}
	case 9, 10:
		return g.try(depth)
	case 11:
		g.line("switch (%s) {", g.value(1))
		was := g.loops
		g.loops = 0
		g.line("    case 0:")
		g.line("    case int n%d when n%[1]d %% 5 == 2:", g.next())
		g.in++
		if g.inner(depth) {
			g.line("    break;")
		}
		g.line("case 1: x += %s; goto case 3;", g.value(1))
		g.line("case 3:")
		if g.inner(depth) {
			g.line("    break;")
		}
		g.line("default:")
		g.line("    x++;")
		g.line("    break;")
		g.in--
		g.loops = was
		g.line("}")
	case 12:
		if g.finally == 0 && !(g.iter && g.still) {
			g.line("if (%s) {", g.cond(1))
			g.in++
			g.end(g.value(1))
			g.in--
			g.line("}")
		}
	case 13:
		g.line("if (%s) throw new Dice.X(%s);", g.cond(1), g.value(2))
	case 14:
		n := g.next()
		if g.async && g.r.Intn(2) == 0 {
			g.line("await using (var u%d = new Dice.Late(%d)) {", n, n)
		} else {
			g.line("using (var u%d = new Dice.Closes(%d)) {", n, n)
		}
		g.guard++
		on := g.inner(depth)
		g.guard--
		g.line("}")
		return on
	case 15:
		n := g.next()
		g.line("int L%d(int a) { if (a > 5) return a; return a + x; }", n)
		g.line("x = L%d(%s) %% 1000;", n, g.value(1))
	case 16:
		n := g.next()
		g.line("Func<int, int> f%d = a => { var b = a + 1; if (b > 4) return b; return b * 2; };", n)
		g.line("x += f%d(%s) %% 10;", n, g.value(1))
	case 17:
		n := g.next()
		g.line("var (p%d, q%[1]d) = (%s, %s);", n, g.value(1), g.value(1))
		g.line("x = (p%d + q%[1]d) %% 1000;", n)
	case 18:
		n := g.next()
		g.line("x = Twice(%s, ref x, out var o%d) + o%[2]d;", g.value(1), n)
		g.line("x %%= 1000;")
	case 19:
		n := g.next()
		g.line("var t%d = %d;", n, g.r.Intn(3))
		g.line("again%d:", n)
		g.line("x++;")
		g.line("if (--t%d > 0) goto again%[1]d;", n)
	case 20, 21:
		switch {
		case g.iter && g.finally == 0 && !g.still:
			g.line("yield return %s;", g.value(1))
		case g.async:
			if k := g.r.Intn(4); k < 3 {
				g.line([]string{"await Task.Yield();", "await Task.Delay(1);", "await Task.CompletedTask;"}[k])
			} else {
				g.line("x = await Dice.Later(%s) %% 1000;", g.value(1))
			}
		}
	case 22:
		g.line("lock (Dice.Key) { x += 2; x ^= 1; }")
	case 23:
		n := g.next()
		g.line("var c%d = new int?[] { x, null, d };", n)
		g.line("c%d[1] ??= %s;", n, g.value(1))
		g.line("x = c%d.Sum(v => v ?? 0) %% 1000;", n)
	case 24, 25, 26: // where it goes depends on what is assigned
		n, v := g.next(), g.value(1)
		set := fmt.Sprintf("Dice.Set(\"%s.a%d\", %s)", g.class, n, v)
		switch g.r.Intn(6) {
		case 0:
			g.line("var a%d = new int[8];", n)
			g.line("a%d[x & 7] = x = %s;", n, set)
			g.line("x = (x + a%d.Sum()) %% 1000;", n)
		case 1:
			g.line("var a%d = new Dice.Node();", n)
			g.line("var h%d = a%[1]d;", n)
			g.line("a%d.Next.N = (a%[1]d = new Dice.Node()).N = %s;", n, set)
			g.line("x = (h%d.Next.N + a%[1]d.N * 3) %% 1000;", n)
		case 2:
			g.line("var a%d = new Dice.Box { V = d };", n)
			g.line("a%d.V = %s;", n, set)
			g.line("a%d.Add(x);", n)
			g.line("x = a%d.V %% 1000;", n)
		case 3:
			g.line("var a%d = new Dice.Node();", n)
			g.line("a%d.Twice = %s;", n, set)
			g.line("x = a%d.Twice %% 1000;", n)
		case 4:
			g.line("var a%d = new Dice.Node[] { new(), null! };", n)
			g.line("try { a%d[x & 1].N = %s; } catch (NullReferenceException) { }", n, strings.Replace(set, "Set(", "Sets(a"+fmt.Sprint(n)+"[x & 1], ", 1))
		default:
			g.line("int[] a%d = [0, 0, %s];", n, strings.Replace(v, "Set", "", 1))
			g.line("var i%d = 1;", n)
			g.line("a%d[i%[1]d++] = i%[1]d + %s - i%[1]d;", n, set)
			g.line("x = a%d[1] %% 1000;", n)
		}
	default:
		g.line("x = (x * 7 + %s) %% 1000;", g.value(0))
	}
	return true
}

func (g *csharpGen) try(depth int) bool {
	catches, finally := g.r.Intn(3) > 0, g.r.Intn(2) == 0
	if !catches {
		finally = true
	}
	was := g.still
	g.still = was || catches // there it can't yield
	if finally {
		g.guard++
	}
	g.line("try {")
	ends := g.inner(depth)
	if catches {
		n := g.next()
		on := false
		if g.r.Intn(2) == 0 {
			g.line("} catch (Dice.X e%d) when (Dice.Say(\"asks %[1]d\", e%[1]d.N > 1 || %s || Odd(x) == 1)) {", n, g.syncCond())
			on = g.inner(depth)
		}
		g.line("} catch (Dice.X) {")
		if g.inner(depth) {
			on = true
			if g.r.Intn(4) == 0 {
				g.line("    if (Dice.Q()) throw;")
			}
		}
		ends = ends || on
	}
	g.still = was
	if finally {
		g.guard--
		g.line("} finally {")
		g.line("    Dice.Say(\"finally %d\", true);", g.next())
		g.finally++
		loops := g.loops
		g.loops = 0
		ends = g.inner(depth+1) && ends
		g.loops = loops
		g.finally--
	}
	g.line("}")
	return ends
}
func (g *csharpGen) syncCond() string {
	was := g.async
	g.async = false
	defer func() { g.async = was }()
	return g.cond(1)
}

const csharpDice = `namespace Gen;

public static class Dice {
    public class Stop : Exception { }
    public class X(int n) : Exception("x" + n) { public int N = n; }
    public class Closes(int n) : IDisposable { public int N = n; public void Dispose() { s++; Say("closes " + N, true); } }
    public class Late(int n) : IAsyncDisposable { public int N = n; public async ValueTask DisposeAsync() { s++; Say("closes " + N, true); await Task.Yield(); } }
    public static readonly object Key = new();
    static readonly System.Text.StringBuilder log = new("----\n");
    static int left; static long s;
    public static void Start(long seed) { s = seed; left = 300; }
    static long Next() { if (left-- <= 0) throw new Stop(); s = (s * 1103515245L + 12345L) & 0x7fffffffL; return s >> 16; }
    public static bool Q() => Next() % 5 > 2;
    public static int N(int n) => (int)(Next() % n);
    public static int? Maybe() => Q() ? 4 : null;
    public static string? Text() => Q() ? "text" : null;
    public static async Task<int> Later(int n) { if (Q()) await Task.Yield(); return n; }
    public static async Task<int> Sum(IAsyncEnumerable<int> all) { var n = 0; await foreach (var x in all) n += x; return n; }
    public static void In(string f, int d, int x) { log.Append("in " + f + " " + d + " " + x + "\n"); if (left-- <= 0) throw new Stop(); }
    public static int Out(string f, int x) { log.Append("out " + f + " " + x + "\n"); return x; }
    public static int Maybe(string f, int x) { log.Append("maybe out " + f + " " + x + "\n"); return x; }
    public static bool Say(string s, bool yes) { log.Append("say " + s + " " + yes + "\n"); return yes; }
    public static int Set(string s, int v) { log.Append("set " + s + " " + v + "\n"); return v; }
    public static int Sets(object? o, string s, int v) => o == null ? v : Set(s, v);
    public class Node { public int N; int t; public Node Next => this; public int Twice { get { s++; return t; } set { s++; t = value * 2; } } }
    public struct Box { public int V; public void Add(int n) { V += n; } }
    public static void Round(string l) { log.Append("round " + l + "\n"); if (left-- <= 0) throw new Stop(); }
    public static void Save() => File.AppendAllText(Environment.GetEnvironmentVariable("GEN_LOG")!, log.ToString());
}
`
