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

// TestCSharpLines writes programs with statements over several lines that something in the middle leaves out or throws in.
// The same lines run twice: as they are, which is recorded, and with marks that log each line that is reached. What the
// recording says of each line of each call has to be what the marks say.
func TestCSharpLines(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	files, seed := 2, int64(1)
	if s := os.Getenv("CODETRACE_RANDOM"); s != "" { // files,seed
		fmt.Sscanf(s, "%d,%d", &files, &seed)
	}
	dir := csharpProject(t)
	var plain, marked strings.Builder
	for n := range files {
		g := &csharpRows{r: rand.New(rand.NewSource(seed*1000 + int64(n)))}
		src := g.write()
		addFile(dir, fmt.Sprintf("test/Shop.Tests/Rows%d.cs", n), strings.NewReplacer("NAME", fmt.Sprintf("Rows%d", n)).Replace(rows(src, false)))
		addFile(dir, fmt.Sprintf("test/Shop.Tests/Marked%d.cs", n), strings.NewReplacer("NAME", fmt.Sprintf("Marked%d", n)).Replace(rows(src, true)))
		for f := range csharpRowFns {
			for _, to := range []struct {
				b    *strings.Builder
				name string
			}{{&plain, "Rows"}, {&marked, "Marked"}} {
				fmt.Fprintf(to.b, "        for (var i = 0; i < 12; i++) { M.Start(i * 77 + %d); try { M.Out(\"%[2]d.%[1]d \", %[3]s%[2]d.F%[1]d(i %% 3)); } catch (Exception e) { M.Out(\"%[2]d.%[1]d \", e.GetType().Name); } }\n", f, n, to.name)
			}
		}
	}
	addFile(dir, "test/Shop.Tests/M.cs", csharpMarks)
	addFile(dir, "test/Shop.Tests/LinesTest.cs", "namespace Gen;\n\npublic class LinesTest {\n    [Xunit.Fact] public void All() {\n"+plain.String()+"        var one = M.Said();\n"+marked.String()+"        Xunit.Assert.Equal(M.Said(), one);\n        M.Save();\n    }\n}\n")
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("GEN_LOG", log)
	tr := recorded(t, "-dir", dir, "-run", "LinesTest.All", "-skip", "(M|Marked.*)\\.cs$")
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
	type at struct{ file, line string }
	calls := map[at][]map[int]bool{} // what each call of a function reached
	asked := map[string]map[int]bool{}
	runs := strings.Split(string(b), "----\n")
	for _, l := range strings.Split(strings.TrimSpace(runs[len(runs)-1]), "\n") {
		var file string
		var fn, call, line int
		if n, _ := fmt.Sscan(l, &file, &fn, &call, &line); n < 4 {
			continue
		}
		k := at{file, fmt.Sprint(fn)}
		for len(calls[k]) <= call {
			calls[k] = append(calls[k], map[int]bool{})
		}
		calls[k][call][line] = true
	}
	nodes := map[at][]int{}
	for i, n := range tr.Nodes {
		if f := tr.Fns[n.Fn]; strings.HasPrefix(filepath.Base(f.File), "Rows") && !f.Lit {
			k := at{strings.TrimSuffix(filepath.Base(f.File), ".cs")[4:], fmt.Sprint(f.Line)}
			nodes[k] = append(nodes[k], i)
			if asked[f.File] == nil {
				asked[f.File] = map[int]bool{}
				m, err := os.ReadFile(filepath.Join(dir, strings.Replace(f.File, "Rows", "Marked", 1)))
				must(err)
				for _, x := range regexp.MustCompile(`M\.L\(z, (\d+)\)`).FindAllStringSubmatch(string(m), -1) {
					var l int
					fmt.Sscan(x[1], &l)
					asked[f.File][l] = true
				}
			}
		}
	}
	facts, unknown, bad := 0, 0, 0
	for k, all := range calls {
		if len(nodes[k]) != len(all) {
			t.Errorf("the function at %v ran %d times, recorded %d", k, len(all), len(nodes[k]))
			continue
		}
		slices.SortFunc(nodes[k], func(a, b int) int { return tr.Nodes[a].From - tr.Nodes[b].From })
		for c, reached := range all {
			i := nodes[k][c]
			f := tr.Fns[tr.Nodes[i].Fn]
			text := strings.Split(tr.Files[f.File], "\n")
			for l := f.Line + 1; l < f.End; l++ {
				if !asked[f.File][l] {
					continue
				}
				facts++
				ran, not := tr.prove(&Ev{Call: i, Line: l, Check: "ran"}) == nil, tr.prove(&Ev{Call: i, Line: l, Check: "not_run"}) == nil
				switch {
				case !ran && !not:
					if unknown++; unknown < 6 {
						t.Logf("unknown: %s line %d of\n%s", f.File, l, strings.Join(text[max(0, l-5):l+2], "\n"))
					}
				case ran != reached[l]:
					if bad++; bad < 20 {
						t.Errorf("call %d of %s: line %d is said to have run: %v\n%s", c, f.Name, l, ran, strings.Join(text[max(0, l-6):l+3], "\n"))
					}
				}
			}
		}
	}
	t.Logf("%d facts, %d wrong, %d unknown", facts, bad, unknown)
	if facts < 1000*files || unknown*50 > facts {
		t.Errorf("%d of %d facts are unknown", unknown, facts)
	}
}

const csharpRowFns = 24

// rows writes a source without its marks, or with them:
//
//	#          a statement starts on this line
//	<<x>>      x is evaluated on this line
//	{{x}}      after x comes something on the next line
//	{{x@)      after x comes something on this line
//	[[x]]      as #, in the head of a for
var rowMark = regexp.MustCompile(`#|<<|>>|\{\{|\}\}|@\)|\[\[|\]\]`)

func rows(src []string, marks bool) string {
	var b strings.Builder
	for i, l := range src {
		at := fmt.Sprintf("M.L(z, %d)", i+1)
		b.WriteString(rowMark.ReplaceAllStringFunc(l, func(m string) string {
			if !marks {
				return ""
			}
			switch m {
			case "#":
				return at + "; "
			case "<<":
				return "M.Before(" + at + ", "
			case "{{":
				return "M.After("
			case "}}":
				return fmt.Sprintf(", M.L(z, %d))", i+2)
			case "@)":
				return ", " + at + ")"
			case "[[":
				return at + ", "
			case "]]":
				return ""
			}
			return ")"
		}))
		b.WriteByte('\n')
	}
	s := b.String()
	if !marks {
		return s
	}
	return enterMark.ReplaceAllString(s, "$1 var z = M.In(\"NAME\"[6..], $2);")
}

var enterMark = regexp.MustCompile(`(\{) /\*in (\d+)\*/`)

type csharpRows struct {
	r  *rand.Rand
	l  []string
	id int
}

func (g *csharpRows) one(of ...string) string { return of[g.r.Intn(len(of))] }

// i is an int, which can throw.
func (g *csharpRows) i() string {
	return g.one("M.Pick(4)", "M.One(3)", "One(4)", "Pick(4)", "a[n & 1]", "a[n & 3]", "n", "n", "7", "7", "M.Nul.Length", "(n / M.Zero(3))", "M.Box(4).A", "M.Box(4).P", "(int)M.Obj(3)", "Bad()")
}
func (g *csharpRows) b() string {
	return g.one("M.Q(2)", "M.Q(2)", "M.Q(3)", "Q(2)", "n > 2", "M.Box(4).A > 0", "Bad() > 0", "on", "!on")
}

// forms are statements over several lines. I and C stand for an int and a bool, and $ for a number of its own.
var csharpForms = []string{
	"#n += Add(<<I>>,\n    <<I>>,\n    <<I>>);",
	"#n += M.Add(\n    <<I>>,\n    <<I>>, I);",
	"#if (C\n    && <<C>>\n    || <<C>>) {\n    #n++;\n}",
	"#if (!(C\n    || <<C>>)) {\n    #n++;\n}\nelse if (<<C>>\n    && (<<C>>\n    || <<C>>)) {\n    #n--;\n}",
	"#n += C\n    ? <<I>>\n    : <<C>>\n        ? <<I>>\n        : <<I>>;",
	"#n += (n & 3) switch {\n    0 => <<I>>,\n    1 when <<C>>\n        => <<I>>,\n    1 or 2 => <<I>>,\n    _ => <<I>>\n};",
	"#n += (n & 3) switch {\n    0 => I, 1 => I,\n    > 1 when <<C>> => I,\n    2 => throw <<new M.X(I)>>\n};",
	"#n += M.Maybe(2)\n    ?? <<M.Maybe(I)>>\n    ?? <<I>>;",
	"#n += M.Maybe(2) ?? M.Maybe(\n    <<I>>) ??\n    <<I>>;",
	"#n += M.Box(2)?.Add(\n    <<I>>,\n    <<I>>)\n    ?? <<I>>;",
	"#n += M.Null(2)\n    ?.Me\n    .Add(<<I>>,\n    <<I>>) ?? <<3>>;",
	"#n += {{new M.B {\n    A = <<I>>,\n    In = { A = <<I>>,\n        P = <<I>> },\n    P = <<I>>,\n}@).Sum();",
	"#n += {{new List<int> {\n    <<I>>,\n    <<I>>, I,\n}@).Count;",
	"#int[] c$ = [<<I>>,\n    <<I>>,\n    .. <<M.Ints(I)>>];",
	"#var c$ = new Dictionary<int, long> {\n    { <<I>>, <<I>> },\n    { <<I>>,\n      <<I>> },\n};",
	"#var c$ = new Dictionary<int, long> {\n    [<<I>>] = I,\n    [<<I>>] =\n        <<I>>,\n};",
	"#n += {{a\n    .Where(q => q > M.One(2))}}\n    .Select(q => One(q) + Pick(9))\n    .Sum();",
	"#n += {{{{a.Where(q => q > I)}}\n    .Select(q => q + 1)}}\n    .Sum() + I;",
	"#n += {{{{M.Box(5)}}\n    .Me}}\n    .Add(<<I>>, I);",
	"#var c$ = (<<I>>,\n    <<I>>,\n    x: <<I>>);",
	"#var c$ = new { A = <<I>>,\n    B = <<I>>,\n    E = <<\"x\" + I>>,\n};\n#n += c$.B;",
	"#a[M.One(3) & 1] =\n    <<I>>;",
	"#a[<<I>> &\n    <<1>>] +=\n    <<I>>;",
	"#n += M.Ref({{I}},\n    ref n, {{I}},\n    out var c$, <<I>>) + c$;",
	"#n += M.Add(z: <<I>>,\n    x: <<I>>,\n    y: <<I>>);",
	"#n += ($\"{<<I>>} b\" +\n    <<$\"{I}\">>\n    + <<\"c\">>).Length;",
	"#n += ($@\"a { {{I}} }\n    b { {{I}} }\n    c\").Length;",
	"#n += (new M.R(<<I>>,\n    <<I>>) with {\n    X = <<I>>,\n    Y = <<I>>\n}).X;",
	"#if (M.Box(2) is {\n    A: > 0,\n    P: 1 or\n        2 } c$ && C) {\n    #n += c$.A;\n}",
	"#if (M.Obj(3) is not\n    int c$) {\n    #n++;\n} else {\n    #n += c$;\n}",
	"#n += (int)\n    <<M.Obj(I)>>;",
	"#n -= (I\n    + <<I>>\n    / <<I>>\n    - <<I>>);",
	"#int c$ = <<I>>,\n    d$ = <<I>>,\n    e$ = <<I>>;\n#n += d$;",
	"#for (int c$ = <<I>> & 1,\n    d$ = <<I>>;\n    <<c$ < 3>>\n    && <<d$ != 4>>;\n    [[c$++,\n    M.One(d$)]]) {\n    #n++;\n    #if (C) {\n        #break;\n    }\n}",
	"#foreach (var c$\n    in <<M.Ints(I)>>) {\n    #n += c$;\n}",
	"#using (var c$ =\n    <<M.Disp(I)>>) {\n    #n++;\n}",
	"#using var c$ = M.Disp(\n    <<I>>);\n#n++;",
	"#lock (\n    <<M.Lock(I)>>) {\n    #n++;\n}",
	"#switch (\n    <<I>>) {\n    case 0:\n        #n++;\n        #break;\n    case int c$ when c$ > 3:\n        #n--;\n        #break;\n    default:\n        #n += 2;\n        #break;\n}",
	"#while (C\n    && <<C>>\n    && <<n < 60>>) {\n    #n++;\n}",
	"do {\n    #n++;\n} while (<<C>>\n    && <<n < 60>>);",
	"try {\n    #n += I;\n    #n += I;\n} catch (InvalidOperationException e$) when (<<C>> && e$.Message != \"\") {\n    #n++;\n} catch (NullReferenceException)\n    when (<<C>>) {\n    #n++;\n} finally {\n    #n += 2;\n}",
	"try {\n    #n += M.Add(I,\n        <<I>>,\n        <<I>>);\n    #n++;\n} catch (Exception) {\n    #n++;\n}",
	"#n += new M.K(<<I>>,\n    <<I>>) {\n    A = <<I>>,\n    B = <<I>>\n}.A;",
	"#n += M.Null(2)?.A ?? throw new M.X(\n    <<I>>);",
	"#int? c$ = M.Maybe(2);\n#c$ ??=\n    <<I>>;",
	"#n += M.Call(<<I>>,\n    q => q + 1,\n    <<I>>);",
	"#n += checked(\n    <<I>>\n    + <<I>>);",
	"#n += M.Ints(I)[\n    <<I>>];",
	"#var c$ = new int[\n    <<I>>];",
	"#n += I == 3\n    ? {{<<a>>}}\n        .Skip(I).First()\n    : <<I>>;",
	"#n += -\n    <<I>> * (\n    <<I>> - I);",
	"#M.Null(2)?.Do(\n    <<I>>);",
	"#n = n > 3 && C ? M.Add(\n        <<I>>, I, I)\n    : <<I>>;",
	"#Local$(<<I>>,\n    <<I>>);\nint Local$(int p, int q) => p\n    + q;",
	"#n += M.Later(\n    <<I>>,\n    <<I>>).GetAwaiter().GetResult() +\n    <<I>>;",
	"#if (C) throw new M.X(\n    <<I>>);",
	"#if (C) return Add(\n    <<I>>,\n    <<I>>, I);",
	"#n += (from q in\n    <<M.Ints(I)>>\n    where q > 0\n    select q).Count();",
	"#Func<int, int> c$ = q =>\n    q + 1;\n#n += c$(\n    <<I>>);",
}

func (g *csharpRows) write() []string {
	g.l = strings.Split("using System.Collections.Generic;\nnamespace Gen;\npublic static class NAME {", "\n")
	for _, s := range []string{"One(int p) => p % 5;", "Bad() => throw new InvalidOperationException(\"bad\");", "Add(int p, int q, int r) => p + (q & 7) + (r & 3);", "Pick(int p) { if (M.Q(p)) throw new InvalidOperationException(\"pick\"); return p; }"} {
		g.l = append(g.l, "    static int "+s)
	}
	g.l = append(g.l, "    static bool Q(int p) => M.Q(p);")
	for f := range csharpRowFns {
		g.l = append(g.l, fmt.Sprintf("    public static int F%d(int d) { /*in %d*/", f, len(g.l)+1), "        #int[] a = { 4, 5 };", "        #var n = d;", "        #var on = M.Q(2);")
		for range 2 + g.r.Intn(3) {
			g.id++
			s := csharpForms[g.r.Intn(len(csharpForms))]
			s = strings.ReplaceAll(s, "$\"", "\x01")
			s = strings.ReplaceAll(s, "$@\"", "\x02")
			s = strings.ReplaceAll(s, "$", fmt.Sprint(g.id))
			s = strings.NewReplacer("\x01", "$\"", "\x02", "$@\"").Replace(s)
			s = regexp.MustCompile(`\b[IC]\b`).ReplaceAllStringFunc(s, func(x string) string {
				if x == "I" {
					return g.i()
				}
				return g.b()
			})
			for _, l := range strings.Split(s, "\n") {
				g.l = append(g.l, "        "+l)
			}
		}
		g.l = append(g.l, "        #return n;", "    }")
	}
	return append(g.l, "}")
}

const csharpMarks = `using System.Collections.Generic;
namespace Gen;

public static class M {
    public class X(int n) : Exception("x" + n);
    public class B {
        public int A { get; set; }
        public int P { get => Q(5) ? throw new InvalidOperationException("p") : 2; set { if (Q(5)) throw new InvalidOperationException("set"); } }
        public B In => inner ??= new B(); B? inner;
        public B Me => Q(5) ? throw new InvalidOperationException("me") : this;
        public int Sum() => A & 7;
        public int Add(int x, int y) => (x + y) & 7;
        public void Do(int x) { }
    }
    public record R(int X, int Y);
    public class K(int x, int y) { public int A = x, B = y; }
    class D : IDisposable { public void Dispose() { } }
    public static string Nul => Q(3) ? null! : "ab";
    static uint s; static readonly object key = new();
    static readonly System.Text.StringBuilder log = new("----\n"), said = new();
    static readonly Dictionary<string, int> calls = new();
    public static void Start(int seed) { s = (uint)seed * 7919 + 1; }
    public static bool Q(int k) { s ^= s << 13; s ^= s >> 17; s ^= s << 5; return s % (uint)k == 0; }
    public static int Pick(int k) => Q(k) ? throw new InvalidOperationException("pick") : k;
    public static int One(int n) => n % 5;
    public static int Zero(int k) => Q(k) ? 0 : 1;
    public static object Obj(int k) => Q(3) ? "text" : k;
    public static int? Maybe(int k) => Q(2) ? null : k;
    public static B Box(int k) => Q(k) ? null! : new B { A = k & 1 };
    public static B? Null(int k) => Q(2) ? null : new B { A = k };
    public static int[] Ints(int k) => new[] { k & 3, 1, 2 };
    public static object Lock(int k) => key;
    public static IDisposable Disp(int k) => new D();
    public static int Add(int x, int y, int z) => Q(6) ? throw new InvalidOperationException("add") : x + (y & 7) + (z & 3);
    public static int Ref(int x, ref int y, int z, out int o, int w) { o = 1; y++; return (x + z + w) & 7; }
    public static int Call(int x, Func<int, int> f, int y) => f(x) + (y & 3);
    public static async Task<int> Later(int x, int y) { await Task.Yield(); return (x + y) & 7; }

    public static int In(string file, int line) { calls.TryGetValue(file + line, out var n); calls[file + line] = n + 1; all.Add((file, line, n)); return all.Count - 1; }
    static readonly List<(string, int, int)> all = new();
    public static bool L(int z, int line) { var (f, l, n) = all[z]; log.Append(f + " " + l + " " + n + " " + line + "\n"); return true; }
    public static T Before<T>(bool line, T v) => v;
    public static T After<T>(T v, bool line) => v;
    public static void Out(string f, object o) => said.Append(f + o + " " + s + "\n");
    public static string Said() { var t = said.ToString(); said.Clear(); return t; }
    public static void Save() => File.AppendAllText(Environment.GetEnvironmentVariable("GEN_LOG")!, log.ToString());
}
`
