package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var waited = regexp.MustCompile(` \| waited at [^\n]*?( \| \d+ rounds| \| not run|\n|$)`)

// Code that a recorder gets wrong easily. Each test checks its own results, so it fails if tracing changes one.
func TestCSharpTraps(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	signed(filepath.Join(dir, "test/Traps"))
	run := func(name string, more ...string) *Trace {
		tr := recorded(t, append([]string{"-dir", dir, "-pkg", "Traps", "-run", "TrapsTest." + name}, more...)...)
		if c := tr.Check; tr.Test != "passed" || c.Tool != "Coverlet" || len(c.Mismatches) > 0 || c.Open > 0 {
			t.Errorf("%s: %s %+v", name, tr.Test, c)
		}
		for _, n := range tr.Check.Notes {
			if strings.Contains(n, "isn't recorded") {
				t.Error(n)
			}
		}
		return tr
	}
	tree := func(name, root, want string) {
		t.Helper()
		tr := run(name)
		_, _, _, at := tr.shows(root)
		if len(at) != 1 {
			t.Fatalf("%s: %d calls", root, len(at))
		}
		var b strings.Builder
		tr.tree(at[0], 0, &b)
		got := strings.TrimSpace(waited.ReplaceAllString(b.String(), "$1")) // whether a task is done when it is awaited is luck
		if got != strings.TrimSpace(want) {
			t.Errorf("the calls are\n%s\nand should be\n%s", got, want)
		}
	}
	tree("Throwing", "Traps.TrapsTest.Throwing", `
TrapsTest.Throwing()
  Traps.Retry() -> 3 | 3 rounds
    Traps.Flaky() THREW AN EXCEPTION: "IOException: try 1" | left at static int Flaky() => ++tries < 3 ? throw new IOException("try " + tries) : tries;
    Traps.Flaky() THREW AN EXCEPTION: "IOException: try 2" | left at static int Flaky() => ++tries < 3 ? throw new IOException("try " + tries) : tries;
    Traps.Flaky() -> 3
  Traps.SharedThrow() -> 22 | 3 rounds
    Traps.Shared(n=0) THREW AN EXCEPTION: "InvalidOperationException: shared" | left at static int Shared(int n) => n < 2 ? throw shared : n;
    Traps.Shared(n=1) THREW AN EXCEPTION: "InvalidOperationException: shared" | left at static int Shared(int n) => n < 2 ? throw shared : n;
    Traps.Shared(n=2) -> 2
  Traps.Thrown() -> "inner" | not run: return "none";
    Traps.Wraps() THREW AN EXCEPTION: "InvalidOperationException: outer" | left at catch (Exception e) { throw new InvalidOperationException("outer", e); }
      Traps.Rethrows() THREW AN EXCEPTION: "ArgumentException: inner" | left at throw;
        Traps.Inner() THREW AN EXCEPTION: "ArgumentException: inner" | left at static void Inner() => throw new ArgumentException("inner");
        Traps.Say(s="again")
    Traps.Matches(e="InvalidOperationException: outer") -> true
`)
	tree("Building", "Traps.Traps.Builds", `
Traps.Builds() -> 15
  Traps.Derived.new[int](n=…) THREW AN EXCEPTION: "ArgumentOutOfRangeException: Specified argument was out of… | left at public Derived(int n) : base(Checked(n)) { hooks++; }
    Traps.Derived.Name(s="d") -> "d!"
    Traps.Derived.Checked(n=-1) THREW AN EXCEPTION: "ArgumentOutOfRangeException: Specified argument was out of… | left at static int Checked(int n) => n < 0 ? throw new ArgumentOutOfRangeException(nameof(n)) : n;
  Traps.Derived.new[]()
    Traps.Derived.new[int](n=7)
      Traps.Derived.Name(s="d") -> "d!"
      Traps.Derived.Checked(n=7) -> 7
      Traps.Base.new(n=7)
        Traps.Base.Twice(n=1) -> 2
        Traps.Derived.Hook()
  Traps.Derived.Sum() -> 15
`)
	tree("Nested", "Traps.Traps.OneLine", `
Traps.OneLine() -> 8
  Traps.Pick(n=3) -> 4
    Traps.OneLine.lambda1(a=3) -> func
    Traps.OneLine.lambda2(b=1) -> 4
  Traps.Pick(n=4) -> 4
    Traps.OneLine.lambda3(a=4) -> func
    Traps.OneLine.lambda4(b=1) -> 4
`)
	tree("Referring", "Traps.Traps.Refs", `
Traps.Refs() -> 10 | 2 rounds
  Traps.Largest(all=[3, 9, 4]) -> 9 | 2 rounds
  Traps.Word(s="two words") -> "two"
  Traps.First(p=pointer)
  Traps.Reader.Next(b=…) -> true
  Traps.Reader.Next(b=…) -> true
  Traps.Reader.Next(b=…) -> false
`)
	tree("Reading", "Traps.TrapsTest.Reading", `
TrapsTest.Reading()
  Traps.Reads() -> "One() + 2ReadsTruex => (x + 1)2"
    Traps.One() -> 1
    Traps.Text(n=3, s="One() + 2", line=154, who="Reads") -> "One() + 2ReadsTrue"
  Traps.Stack() -> "Where156"
    Traps.Where() -> "Where156"
`)
	tree("Typing", "Traps.Traps.Kinds", `
Traps.Kinds() -> 23
  Traps.Same[T](x=4) -> 4
  Traps.Made(n=3) -> {N: 3}
    Traps.Square.Make(n=3) -> {N: 3}
  Traps.Square.Area() -> 9
  Traps.Square.op_Addition(a={N: 1}, b={N: 2}) -> {N: 3}
  Traps.Square.op_Implicit(s={N: 3}) -> 3
  Traps.Same[object,int](x="x", n=5) -> 5
`)
	tree("Matching", "Traps.TrapsTest.Matching", `
TrapsTest.Matching()
  Traps.Lazily() -> 1
    Traps.Endless() | 1 rounds
    Traps.Unasked() -> 1
  Traps.Lates() -> "shown then 1"
    Traps.Shown(l={N: 1})
      Traps.Order(s="shown") -> 1
    Traps.Order(s="then") -> 1
    Traps.Order(s="static") -> 1
  Traps.Grades() -> "bad low even odd " | 4 rounds
    Traps.Grade(n=-1) -> "bad" | not run: goto case 2;, return "low";, return "even";, return "odd";
    Traps.Grade(n=1) -> "low" | not run: return "bad";, return "even";, return "odd";
    Traps.Grade(n=8) -> "even" | not run: return "bad";, goto case 2;, return "low";, return "odd";
    Traps.Grade(n=3) -> "odd" | not run: return "bad";, goto case 2;, return "low";, return "even";
`)
	tree("Awaiting", "Traps.TrapsTest.Awaiting", `
TrapsTest.Awaiting()
  Tasks.Errors() -> "no 1, at once" | not run: s += "never";
    Tasks.Fails(n=1) THREW AN EXCEPTION: "InvalidOperationException: no 1" | left at if (n > 0) throw new InvalidOperationException("no " + n); | not run: return n;
    Tasks.Direct(n=1) THREW AN EXCEPTION: "InvalidOperationException: at once" | left at static async Task<int> Direct(int n) => n > 0 ? throw new InvalidOperationException("at once") : n;
  Tasks.Flows() -> 1
    Tasks.Sets()
  Tasks.Cancels() -> "cancelled" | not run: return "done";
    Tasks.Never(stop={cancelled: false}) THREW AN EXCEPTION: "TaskCanceledException: A task was canceled." | left at try { await Task.Delay(-1, stop); }
      Tasks.Work(n=1) -> 1
  Tasks.Closes() -> "c,b later" | 2 rounds
    Tasks.Steps(n=3) | 2 rounds
    Tasks.Door.Dispose()
    Tasks.Door.DisposeAsync()
    Tasks.Door.DisposeAsync()
`)

	tr := run("Sizing")
	for name, want := range map[string]int{"Traps.Traps.Deep": 401, "Traps.Traps.Tick": 1000} {
		if _, _, _, at := tr.shows(name); len(at) != want {
			t.Errorf("%d calls of %s", len(at), name)
		}
	}
	if n := tr.tally(0, func(fn int) bool { return tr.fname(tr.Fns[fn]) == "Traps.Traps.Tick" }).n; n != 3000 {
		t.Errorf("%d calls of Tick", n)
	}
	for _, n := range tr.Nodes {
		for _, v := range n.In {
			if len(v) > 5000 {
				t.Errorf("a value of %d", len(v))
			}
		}
	}

	tr = run("Running", "-focus", "Tasks.Fans")
	fans := map[string]int{}
	for i, n := range tr.Nodes {
		if n.Up < 0 && tr.name(i) != "Traps.TrapsTest.Running" {
			t.Errorf("%s has no caller", tr.name(i))
		}
		fans[tr.name(i)]++
	}
	if fans["Traps.Tasks.Work"] != 22 || fans["Traps.Tasks.Fans.lambda1"] != 8 || fans["Traps.Tasks.Job"] != 4 || fans["Traps.Tasks.Locked"] != 2 {
		t.Errorf("calls %v", fans)
	}

	// What a test that fails says goes nowhere if there are secrets.
	tr = recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "TrapsTest.Leaking", "-redact", "token|word|Login")
	j, err := json.Marshal(tr)
	must(err)
	b, src := string(j), strings.Join(slices.Collect(maps.Values(tr.Files)), "")
	if tr.Test == "passed" || strings.Count(b, "tok-123")+strings.Count(b, "sesame-77") != strings.Count(src, "tok-123")+strings.Count(src, "sesame-77") {
		t.Errorf("%s, and a secret is in the recording", tr.Test)
	}

	tr = recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "TrapsTest.Leaving")
	if _, out, _, _ := tr.shows("Traps.Traps.Thrown"); tr.Test == "passed" || len(out) != 1 || out[0] != `"inner"` {
		t.Errorf("a test that ends the process: %s %v", tr.Test, out)
	}

	start := time.Now()
	tr = recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "TrapsTest.Hanging", "-timeout", "5s")
	if tr.Test == "passed" || !tr.Nodes[0].Open || !strings.Contains(strings.Join(tr.Check.Notes, " "), "5s") || time.Since(start) > 50*time.Second {
		t.Errorf("a test that hangs, after %s: %s %+v", time.Since(start), tr.Test, tr.Check)
	}

	t.Setenv("Configuration", "Release")
	run("Awaiting")
	run("Referring")
	noBuild(t, dir)
}

// signed gives a project a new key for a strong name, in the format that the compiler wants.
func signed(dir string) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	must(err)
	b := []byte{7, 2, 0, 0, 0, 0x24, 0, 0, 'R', 'S', 'A', '2'}
	b = binary.LittleEndian.AppendUint32(b, 2048)
	b = binary.LittleEndian.AppendUint32(b, uint32(k.E))
	for i, n := range []*big.Int{k.N, k.Primes[0], k.Primes[1], k.Precomputed.Dp, k.Precomputed.Dq, k.Precomputed.Qinv, k.D} {
		size := 128
		if i == 0 || i == 6 {
			size = 256
		}
		x := n.FillBytes(make([]byte, size))
		slices.Reverse(x)
		b = append(b, x...)
	}
	must(os.WriteFile(filepath.Join(dir, "key.snk"), b, 0o600))
	p := filepath.Join(dir, "Traps.csproj")
	s, err := os.ReadFile(p)
	must(err)
	must(os.WriteFile(p, []byte(strings.Replace(string(s), "<Nullable>", "<SignAssembly>true</SignAssembly><AssemblyOriginatorKeyFile>key.snk</AssemblyOriginatorKeyFile><Nullable>", 1)), 0o600))
}
