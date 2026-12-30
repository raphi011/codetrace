package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The assemblies that are embedded were built from the source next to them.
func TestCSharpAssemblies(t *testing.T) {
	h := sha256.New()
	for _, d := range []string{"rt", "weave"} {
		must(fs.WalkDir(os.DirFS("csharp"), d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".cs") {
				return err
			}
			b, err := os.ReadFile(filepath.Join("csharp", p))
			fmt.Fprintf(h, "%s\n%s", p, b)
			return err
		}))
	}
	b, err := os.ReadFile("csharp/source.sha256")
	must(err)
	if strings.TrimSpace(string(b)) != fmt.Sprintf("%x", h.Sum(nil)) {
		t.Error("csharp/codetrace.*.dll are older than their source: run csharp/build.sh")
	}
}

// csharpShared is where the example is built, once for all tests of a process.
var csharpShared string

// csharpProject has the example as it is here, and what was built of it before.
func csharpProject(t *testing.T) string {
	t.Helper()
	needsDotnet(t)
	if csharpShared == "" {
		var err error
		csharpShared, err = os.MkdirTemp(sharedDir(), "csharp-")
		must(err)
	}
	return csharpIn(t, csharpShared)
}

func needsDotnet(t *testing.T) {
	t.Helper()
	b, err := exec.Command("dotnet", "--version").Output()
	if err != nil {
		t.Skip("no .NET SDK")
	}
	if v, _ := strconv.Atoi(strings.Split(string(b), ".")[0]); v < 10 {
		t.Skip("the example needs the .NET SDK 10, this is ", strings.TrimSpace(string(b)))
	}
	if testing.Short() {
		t.Skip("it runs dotnet")
	}
}

// csharpIn copies the example to a directory, so that nothing is built inside this repository. What is there and the same stays.
func csharpIn(t *testing.T, top string) string {
	t.Helper()
	kept, err := cached("coverlet-" + coverletVersion)
	must(err)
	cache := filepath.Join(top, "cache")
	t.Setenv("XDG_CACHE_HOME", cache) // the build goes there
	if d, _ := os.UserCacheDir(); d == cache && !there(cache) {
		must(os.MkdirAll(filepath.Join(cache, "codetrace"), 0o700))
		must(os.Symlink(kept, filepath.Join(cache, "codetrace", filepath.Base(kept))))
	}
	dir, from := filepath.Join(top, "a b"), filepath.Join("testdata", "csharp") // a path with a blank
	must(os.MkdirAll(dir, 0o700))
	must(filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		if d.IsDir() {
			if !there(filepath.Join(from, rel)) {
				must(os.RemoveAll(p))
				return fs.SkipDir
			}
			return nil
		}
		b, _ := os.ReadFile(filepath.Join(from, rel))
		if is, err := os.ReadFile(p); err != nil || !bytes.Equal(is, b) {
			return os.Remove(p)
		}
		return nil
	}))
	must(filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(from, p)
		if err != nil || d.IsDir() || there(filepath.Join(dir, rel)) {
			return err
		}
		b, err := os.ReadFile(p)
		addFile(dir, rel, string(b))
		return err
	}))
	return dir
}

func there(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestKitCSharp(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	if bad := failures(t, "csharp", csharpProject(t)); bad != nil {
		t.Error(bad)
	}
}

func addFile(dir, name, s string) {
	p := filepath.Join(dir, name)
	must(os.MkdirAll(filepath.Dir(p), 0o700))
	must(os.WriteFile(p, []byte(s), 0o600))
}

// The five ways to run a test, both of .NET's test platforms, and an object that must not print itself.
func TestCSharp(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	old := []string{filepath.Join(dir, "src/Shop/obj"), filepath.Join(dir, "test/Shop.Tests/bin")} // of the user's own build
	for _, d := range old {
		addFile(d, "Debug/net10.0/Old.cs", "[assembly: System.Reflection.AssemblyTitle(\"old\")]\nclass {")
	}
	tr := recorded(t, "-dir", dir, "-run", "CheckoutTests.Pays", "-redact", "token")
	checkCSharp(t, tr, map[string]string{
		"Shop.Checkout.Pay":      `out ["28.50"]`,
		"Shop.Checkout.Discount": "rate=0.05",
		"Shop.Checkout.Kind":     `out ["\"big\"" "\"big\""]`,
		"Shop.Checkout.Reserve":  "ink is gone",
		"Shop.Checkout.Digits":   `in ["\"a1b22\", 1, …"]`,
		"Shop.Checkout.Watch":    `yield=\"tick 1\"`,
		"Shop.Order.new":         redacted,
	})
	if _, _, _, at := tr.shows("Shop.Order.ToString"); at != nil {
		t.Error("the recording printed an order")
	}
	_, _, _, work := tr.shows("Shop.Checkout.Work")
	_, _, _, parallel := tr.shows("Shop.Checkout.Parallel")
	if len(work) != 5 || len(parallel) != 1 {
		t.Fatalf("work %v in %v", work, parallel)
	}
	for _, i := range work {
		up := i
		for up >= 0 && up != parallel[0] {
			up = tr.Nodes[up].Up
		}
		if up < 0 {
			t.Errorf("work #%d isn't part of parallel", i)
		}
	}
	for _, x := range []struct{ pkg, run, fn, want string }{
		{"", "CartFixture.Adds", "Shop.Cart.Total", "sum="},
		{"test/Shop.MSTest", "CartTest", "Shop.Cart.new", "in ["},
		{"Shop.V3@net10.0", "HasNoTotal", "Shop.Cart.Total", `out ["0"]`},
		{"", "Runs", "Program.Main", "out ["},
		{"", "CheckoutTests.Throws", "Shop.Cart.Add", "ArgumentNullException"},
	} {
		tr = recorded(t, "-dir", dir, "-pkg", x.pkg, "-run", x.run, "-redact", "token")
		checkCSharp(t, tr, map[string]string{x.fn: x.want})
		if tr.Test != "passed" {
			t.Errorf("%s %s", x.run, tr.Test)
		}
	}
	if tr = recorded(t, "-dir", dir, "-run", "CheckoutTests.Fails"); tr.Test == "passed" {
		t.Error("a failed test passed")
	}
	// NUnit makes the cases of all tests to find one of them.
	addFile(dir, "test/Shop.NUnit/Many.cs", `using NUnit.Framework;

namespace Shop.NUnit;

public class Many
{
    static string[] Cases() => [.. Enumerable.Range(0, 9000).Select(i => One(i) + Two(i) + Three(i))];
    static string One(int i) { var s = "one"; for (var k = 0; k < 9; k++) s += i; return s; }
    static string Two(int i) { var s = "two"; for (var k = 0; k < 9; k++) s += i; return s; }
    static string Three(int i) { var s = "three"; for (var k = 0; k < 9; k++) s += i; return s; }

    [TestCaseSource(nameof(Cases))]
    public void Has(string s) { }
}
`)
	tr = recorded(t, "-dir", dir, "-run", "CartFixture.Adds", "-redact", "token")
	checkCSharp(t, tr, map[string]string{"Shop.Cart.Total": "sum="})
	if notes := strings.Join(tr.Check.Notes, " "); tr.Test != "passed" || len(tr.Nodes) > 200 || !strings.Contains(notes, "apart from the test") {
		t.Errorf("%s, %d calls: %s", tr.Test, len(tr.Nodes), notes)
	}
	record := func(pkg, run string) string {
		files, err := csharpLanguage.sources(dir, nil)
		must(err)
		_, err = Request{Dir: dir, Files: files, Pkg: pkg, Run: run, Calls: callLimit, Out: t.TempDir(), Work: t.TempDir()}.make(csharp{}, csharpLanguage)
		return fmt.Sprint(err)
	}
	for _, x := range [][3]string{
		{"", "CartTests.Nope", "CartTests.Nope"},
		{"Nope", "Pays", "Nope"},
		{"", "Pays|Adds", "Pays|Adds"},
		{"Shop.Tests@net8.0", "Pays", "only net10.0"},
	} {
		if s := record(x[0], x[1]); !strings.Contains(s, x[2]) || strings.Contains(s, "goroutine") {
			t.Errorf("%v: %s", x, s)
		}
	}
	addFile(dir, "src/Shop/Wrong.cs", "class Wrong { int n = \"no\"; }\n")
	if s := record("", "CartTests.Pays"); !strings.Contains(s, "Wrong.cs(1,23): error CS0029") {
		t.Errorf("a broken build: %s", s)
	}
	for _, d := range old {
		must(os.RemoveAll(d))
	}
	noBuild(t, dir)
}

// A review of a project without git: what it built is no change, and the fix is proven in a copy.
func TestCSharpReview(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	addFile(dir, "src/Shop/bin/Debug/x", "")
	add := t.TempDir()
	const file = "test/Shop.Tests/FreeTests.cs"
	addFile(add, file, "using Xunit;\n\nnamespace Shop.Tests;\n\npublic class FreeTests\n{\n    [Fact]\n    public void Adds() => Assert.Equal(1000, new Cart(\"t\").Add(new Item(\"pen\", 1000)).Total() + 0 * Checked());\n    static int Checked() => new Cart(\"t\").Add(new Item(\"pen\", 1001)).Total() == 1001 ? 1 : throw new InvalidOperationException(\"a cent too many made it cheaper\");\n}\n")
	src, err := os.ReadFile(filepath.Join(dir, "src/Shop/Cart.cs"))
	must(err)
	fix := t.TempDir()
	addFile(fix, "src/Shop/Cart.cs", strings.Replace(string(src), "sum > 1000", "sum > 1001", 1))
	f := filepath.Join(t.TempDir(), "review.json")
	review([]string{"start", "-t", f, "-dir", dir})
	printed(t, func() {
		review([]string{"run", "cheap", "-t", f, "-run", "FreeTests.Adds", "-add", add, "-fix", fix, "-times", "1", "-timeout", "5m"})
	})
	x := openReview(f).find("cheap")
	before, after := x.Proof.Before[0], x.Proof.After[0]
	if before.Test == "passed" || after.Test != "passed" {
		t.Errorf("before %s, after %s", before.Test, after.Test)
	}
	if _, out, _, _ := before.shows("Shop.Cart.Total"); !slices.Contains(out, "951") {
		t.Errorf("before: %v", out)
	}
	if _, out, _, _ := after.shows("Shop.Cart.Total"); !slices.Contains(out, "1001") {
		t.Errorf("after: %v", out)
	}
}

func TestCSharpUnits(t *testing.T) {
	for _, p := range []string{"src/A/A.csproj", "x.slnx", "Directory.Build.props", "global.json", "nuget.config", "src/packages.lock.json", "my.targets",
		"test/A/A.csproj.user", "Directory.Build.rsp", "MSBuild.rsp", "Shared.projitems", "build.proj", ".editorconfig", "src/.globalconfig", "a.globalconfig", "ci.runsettings", ".config/dotnet-tools.json",
		"Directory.Solution.targets", "test/A/xunit.runner.json", "test/A/A.xunit.runner.json", "A.testconfig.json", "testconfig.json", "Properties/launchSettings.json", "dotnet.config", "a.ruleset", "packages.config", "A.slnf"} {
		if !buildFile().MatchString(p) {
			t.Errorf("%s is no build file", p)
		}
	}
	for _, p := range []string{"src/A/Props.cs", "src/A/User.cs", "src/A/appsettings.json"} {
		if buildFile().MatchString(p) {
			t.Errorf("%s is a build file", p)
		}
	}
	for p, want := range map[string]bool{"src/Core.Tests/Helper.cs": true, "src/CoreTests/Helper.cs": true, "src/Core.UnitTests/A/B.cs": true, "src/core-tests/B.cs": true, "src/Core/Contest/A.cs": false, "src/Core/Test.cs": true, "src/Core/Greatest.cs": false} {
		if testFile().MatchString(p) != want {
			t.Errorf("testFile(%s) isn't %v", p, want)
		}
	}
	for s, want := range map[string][]string{
		"  Failed A.B.C [4 ms]\n  Passed A.B.D [1 ms]\n  Failed A.B.E(x: \"a [b]\") [< 1 ms]\nTotal tests: 3\n     Failed: 2\n": {"A.B.C", "A.B.E(x: \"a [b]\")"},
		"failed A.B (12ms)\n  Xunit.Sdk\npassed A.C (1ms)\n":                                                                    {"A.B"},
		"    A.B.C(n: 1) [FAIL]\n":   {"A.B.C(n: 1)"},
		"Failed!  - Failed:     1\n": nil,
	} {
		if got := failedTests(s); !slices.Equal(got, want) {
			t.Errorf("failed: %q, not %q", got, want)
		}
	}
	dir := t.TempDir()
	addFile(dir, "a/A.csproj", "<Project/>")
	for p, want := range map[string]bool{"a/bin": true, "a/obj": true, "bin": false, "a/src": false} {
		if got := slices.ContainsFunc(csharpLanguage.Made, func(m Made) bool { return m.is(filepath.Join(dir, p)) }); got != want {
			t.Errorf("made(%s) isn't %v", p, want)
		}
	}
}

func TestCSharpLoops(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	files, seed := 6, int64(1)
	if s := os.Getenv("CODETRACE_LOOPS"); s != "" { // files,seed
		fmt.Sscanf(s, "%d,%d", &files, &seed)
	}
	dir := csharpProject(t)
	want := map[string]*looped{}
	var calls strings.Builder
	for n := range files {
		g := &loopGen{r: rand.New(rand.NewSource(seed*1000 + int64(n))), csharp: true}
		class := fmt.Sprintf("G%d", n)
		g.line("namespace Gen;")
		g.line("public class %s {", class)
		for m := range 25 {
			name := fmt.Sprintf("m%d", m)
			want[class+"."+name] = g.method(name, seed+int64(m))
			fmt.Fprintf(&calls, "        Tick.Start(%d); try { %s.%s(); } catch (Exception) { }\n", seed+int64(m), class, name)
		}
		g.line("}")
		addFile(dir, "test/Shop.Tests/"+class+".cs", strings.ReplaceAll(g.b.String(), "static void", "public static void"))
	}
	addFile(dir, "test/Shop.Tests/Tick.cs", tickCSharp)
	addFile(dir, "test/Shop.Tests/LoopsTest.cs", "namespace Gen;\n\npublic class LoopsTest {\n    [Xunit.Fact] public void All() {\n"+calls.String()+"    }\n}\n")
	compareLoops(t, recorded(t, "-dir", dir, "-run", "LoopsTest.All", "-skip", "Tick"), want, ".cs")
}

const tickCSharp = `namespace Gen;

public static class Tick {
    public class Stop : Exception { }
    public class X : Exception { }
    static int left; static long s;
    public static void Start(long seed) { s = seed; left = 150; }
    static void tick() { if (left-- <= 0) throw new Stop(); }
    public static bool q() { tick(); s = (s * 1103515245L + 12345L) & 0x7fffffffL; return (s >> 16) % 5 > 1; }
    public static int n(int k) { tick(); return k; }
}
`

func checkCSharp(t *testing.T, tr *Trace, want map[string]string) {
	t.Helper()
	if c := tr.Check; c.Tool != "Coverlet" || len(c.Mismatches) > 0 || c.Open > 0 {
		t.Errorf("check: %+v", c)
	}
	for name, w := range want {
		in, out, vals, calls := tr.shows(name)
		if s := fmt.Sprintf("%d in %q out %q vals %q", len(calls), in, out, vals); !strings.Contains(s, w) {
			t.Errorf("%s: no %s in\n%s", name, w, s)
		}
	}
	for i, n := range tr.Nodes {
		if s := fmt.Sprint(n.In, n.Out, n.Post, n.Vals); strings.Contains(s, "tok-123") {
			t.Errorf("a secret: %s", s)
		}
		if n.Up >= 0 && n.Line == 0 {
			t.Errorf("#%d %s has no line", i, tr.name(i))
		}
	}
}

// noBuild fails if a recording left something in the project.
func noBuild(t *testing.T, dir string) {
	t.Helper()
	must(filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && slices.Contains([]string{"bin", "obj", "TestResults", "artifacts"}, d.Name()) {
			t.Errorf("%s was made", p)
		}
		return err
	}))
}
