package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// warned runs f and returns what it wrote to stderr.
func warned(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	must(err)
	old := os.Stderr
	os.Stderr = w
	c := make(chan string)
	go func() { b, _ := io.ReadAll(r); c <- string(b) }()
	func() {
		defer func() { os.Stderr = old; w.Close() }()
		f()
	}()
	return <-c
}

// What recordings got wrong once, with the calls as the source has them.
func TestJavaTraps(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	at := filepath.Join(filepath.Dir(dir), "a b") // Maven gets the agent's path in a variable
	must(os.Rename(dir, at))
	tmp := filepath.Join(t.TempDir(), "with space")
	must(os.Mkdir(tmp, 0o700))
	t.Setenv("TMPDIR", tmp)
	tr := recorded(t, "-dir", at, "-run", "TrapsTest.code")
	checkJVM(t, tr, 6, map[string]string{
		"traps.Traps.whileTry": `vals ["24 bad=0" "27 n=2" "27 n=1" "29 e=error(\"IllegalStateException: w\")" "30 bad=1" "27 n=0"]`,
	})
	code := `
TrapsTest.code()
  Traps.whileTry(n=3) -> 1 | 3 rounds
  Traps.eachTry(all=["1", "x", "2"]) -> 103 | 3 rounds
  Traps.retry(fails=2) -> 3 | 3 rounds
    Traps.note(n=1)
    Traps.note(n=2)
  Traps.first(n=2, limit=4) -> 4 | 2 rounds
  Traps.built(n=1) -> "more"
    Traps.note(n=1)
  Traps.shared() THREW AN EXCEPTION: "RuntimeException: shared" | left at throw SHARED; // shared leaves
    Traps.note(n=1)
  Traps.rethrown() THREW AN EXCEPTION: "IllegalStateException: late" | left at throw e; // rethrown leaves | not run: return 0;
    Traps.late(n=1) THREW AN EXCEPTION: "IllegalStateException: late" | left at throw e; // late leaves
      Traps.note(n=2)
    Traps.note(n=7)
  Traps.future() -> 1 | not run: return 0;
    Traps.late(n=1) THREW AN EXCEPTION: "IllegalStateException: late" | left at throw e; // late leaves
      Traps.note(n=2)
    Traps.again(f={failed: error("IllegalStateException: late")}) THREW AN EXCEPTION: "CompletionException: java.lang.IllegalStateException: late" | left at f.join(); // again leaves
      Traps.note(n=3)
  Traps.Op.ADD.apply(a=4, b=5) -> 9
  Traps.Op.MUL.apply(a=1, b=1) -> 1
  Traps.twins() -> 27
    Traps.twins.anonymous1.compare(a=5, b=2) -> 3
    Traps.twins.anonymous2.compare(a=5, b=2) -> -3
  Traps.forkJoin() -> 1
    Traps.Sum.new(a=0, b=2) -> {a: 0, b: 2}
    Traps.Sum.compute() -> 1
      Traps.Sum.new(a=0, b=1) -> {a: 0, b: 1}
      Traps.Sum.new(a=1, b=2) -> {a: 1, b: 2}
      Traps.Sum.compute() -> 0 | not run: int m = (a + b) / 2;, Sum left = new Sum(a, m), right = new Sum(m, b);, left.fork(); // forks, int r = right.compute(); // computes, return r + left.join();
      Traps.Sum.compute() -> 1 | not run: int m = (a + b) / 2;, Sum left = new Sum(a, m), right = new Sum(m, b);, left.fork(); // forks, int r = right.compute(); // computes, return r + left.join();
  Traps.unbraced() -> 4 | 2 rounds | 4 rounds
  Traps.reads() -> 0 | 0 rounds | not run: n += line.length();
  Traps.reads() -> 3 | 2 rounds
  Traps.closed(early=true) -> 1 | not run: throw new IllegalArgumentException("b");, } catch (IllegalArgumentException e) {, if (early) throw e;, // the inner one is closed on the line of the catch, the outer one on that of the }, return 2;
    Traps.Res.close()
    Traps.Res.close()
  Traps.closed(early=false) -> 2
    Traps.Res.close()
    Traps.Res.close()
  Traps.inOneLine() -> 123
    Traps.two() -> 123
      Traps.inOneLine.lambda1() -> 12
        Traps.two() -> 12
          Traps.inOneLine.lambda2() -> 1
            Traps.one(n=1) -> 1
          Traps.inOneLine.lambda3() -> 2
            Traps.one(n=2) -> 2
      Traps.inOneLine.lambda4() -> 3
        Traps.one(n=3) -> 3`
	// The two halves run at once, so either can begin first.
	sameTree(t, tr, "traps.TrapsTest.code", code, regexp.MustCompile(`(?m)^( +Traps\.Sum\.compute\(\) -> 0 .*\n)( +Traps\.Sum\.compute\(\) -> 1 .*\n)`).ReplaceAllString(code, "$2$1"))

	for i, n := range tr.Nodes {
		if n.Up >= 0 && n.Line == 0 {
			t.Errorf("#%d %s has no line", i, tr.name(i))
		}
	}
	// What another JVM did comes after the test that started it.
	tr = recorded(t, "-dir", at, "-run", "TrapsTest.starts")
	if checkJVM(t, tr, 4, nil); tr.name(0) != "traps.TrapsTest.starts" || tr.name(len(tr.Nodes)-2) != "traps.Traps.main" {
		t.Errorf("first %s, last but one %s", tr.name(0), tr.name(len(tr.Nodes)-2))
	}

	// Printing a value takes no lock and calls nothing of the project's.
	tr = recorded(t, "-dir", at, "-run", "TrapsTest.values")
	checkJVM(t, tr, 4, map[string]string{
		"traps.Traps.touched": `out ["0"]`,
		"traps.Traps.locked":  `5 in ["[1]" "map{\"k\": 1}" "[2]" "map{\"h\": 3}" "\"buffer\""] out ["true" "true" "true" "true" "true"]`,
		"traps.Traps.kinds":   `[[7], [null ×512], \"abc\" NUL ×597, [1, 3], [2, 3], [\"u\"]]`,
	})

	// A stack that overflows, and more calls than are recorded.
	tr = recorded(t, "-dir", at, "-run", "TrapsTest.overflows")
	checkJVM(t, tr, 4, map[string]string{"traps.Traps.overflow": `out ["\"so\""]`, "traps.Traps.take": `out ["1"]`, "traps.Traps.deep": "1000 in"})
	tr = recorded(t, "-dir", at, "-run", "TrapsTest.tooMuch")
	checkJVM(t, tr, 4, map[string]string{"traps.Traps.step": "1000 in", "traps.Traps.many": `out ["2500"]`, "traps.Traps.spin": `out ["49999"]`})
	if s := tr.Check.verdict(); !strings.Contains(s, "traps.Traps.step was called 5000 times, 1000 recorded") || !strings.Contains(s, "counted, not recorded") {
		t.Errorf("the limit isn't told: %s", s)
	}
	_, _, _, spin := tr.shows("traps.Traps.spin")
	for _, l := range tr.Loops {
		if n := tr.Nodes[spin[0]]; l.Fn == n.Fn && len(tr.rounds(spin[0], l, n.From, n.To)) != 50000 {
			t.Errorf("spin: %d rounds", len(tr.rounds(spin[0], l, n.From, n.To)))
		}
	}

	// Only the traced run fails.
	if s := warned(t, func() { tr = recorded(t, "-dir", at, "-run", "TrapsTest.notices") }); !strings.Contains(s, "WARNING: The test traps.TrapsTest.notices passed on its own and failed") {
		t.Errorf("no warning: %s", s)
	}
	if s := tr.Check.verdict(); !strings.Contains(s, "tracing probably changed what it did") || tr.Test != "failed" {
		t.Errorf("%s: %s", tr.Test, s)
	}

	// A function that has no room for what recording adds.
	big := filepath.Join(at, "src/test/java/traps/BigTest.java")
	must(os.WriteFile(big, []byte("package traps;\n\nclass BigTest {\n@org.junit.jupiter.api.Test void small() { big(1); }\nstatic int big(int n) {\nint x = 0;\n"+strings.Repeat("x += n * 3 + x;\n", 7000)+"return x;\n}\n}\n"), 0o600))
	tr = recorded(t, "-dir", at, "-run", "BigTest.small")
	checkJVM(t, tr, 1, nil)
	if s := tr.Check.verdict(); !strings.Contains(s, "This isn't recorded: traps.BigTest.big: it is too large to add to.") {
		t.Errorf("too large: %s", s)
	}
	must(os.Remove(big))

	// Code that isn't recorded catches what a lambda throws.
	safe := filepath.Join(at, "src/test/java/traps/SafeTest.java")
	must(os.WriteFile(safe, []byte("package traps;\n\nclass SafeTest {\n@org.junit.jupiter.api.Test void calls() { f(); }\nstatic int f() {\nUnseen.safe(() -> { throw new IllegalStateException(); });\nreturn 2;\n}\n}\n"), 0o600))
	unseen := filepath.Join(at, "src/test/java/traps/Unseen.java")
	must(os.WriteFile(unseen, []byte("package traps;\n\nclass Unseen {\nstatic void safe(Runnable r) {\ntry { r.run(); } catch (IllegalStateException e) { }\n}\n}\n"), 0o600))
	tr = recorded(t, "-dir", at, "-run", "SafeTest.calls", "-skip", "Unseen")
	if checkJVM(t, tr, 0, nil); len(tr.Nodes) != 3 || tr.Nodes[2].Panic == 0 {
		t.Errorf("%d calls", len(tr.Nodes))
	}
	must(errors.Join(os.Remove(safe), os.Remove(unseen)))

	// The test fails and prints a secret.
	os.RemoveAll(filepath.Join(at, "target"))
	s := warned(t, func() {
		tr = recorded(t, "-dir", at, "-run", "TrapsTest.secrets", "-redact", "(^passw[a-z]+$)")
	})
	b, err := json.Marshal(tr.Nodes[1:]) // the test's own says what its assertion does
	must(err)
	if strings.Contains(s+string(b), "hunter2") || !strings.Contains(s, "held back") {
		t.Errorf("a secret in %s\n%s", s, b)
	}
	checkJVM(t, tr, 4, map[string]string{"traps.Traps.login": `in ["traps.Traps.Secret{password: ‹redacted›, name: \"bob\", more: map{\"a\": \"b\", \"password\": ‹redacted›}}, ‹redacted›"] out ["\"bob77\""]`})
	noSecret(t, filepath.Join(at, "target"), "hunter2")
}

// noSecret looks into the files that a build left, but for classes.
func noSecret(t *testing.T, dir, secret string) {
	t.Helper()
	must(filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".class") {
			return err
		}
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), secret) {
			t.Errorf("%s has the secret", p)
		}
		return nil
	}))
}

func TestKotlinTraps(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	dir := jvmProject(t, "jvm-kotlin", "gradle")
	tr := recorded(t, "-dir", dir, "-pkg", ":core", "-run", "TrapsTest.code", "-redact", "^token$")
	checkJVM(t, tr, 2, map[string]string{
		"shop.collects.lambda1":  `vals ["77 sum=2" "77 sum=6" "77 sum=12"]`,
		"shop.cancelled.lambda2": `"89 log=1"`,
		"shop.counted.lambda1":   `vals ["101 n=42"]`,
		"shop.Meters.next":       `in ["5"] out ["6"]`,
		"shop.Account.token.get": `out ["‹redacted›"] vals ["118 raw=‹redacted›"]`,
	})
	sameTree(t, tr, "shop.TrapsTest.code.lambda1", `
TrapsTest.code.lambda1() | waited at assertEquals(3, steps(1)), assertEquals(12, collects()), assertEquals(1, cancelled())
  mapped() -> [5]
    mapped.lambda1(x=1) -> 3
      twice(n=1) -> 2
    mapped.lambda2(it=3) -> false
      twice(n=3) -> 6
    mapped.lambda1(x=2) -> 5
      twice(n=2) -> 4
    mapped.lambda2(it=5) -> true
      twice(n=5) -> 10
  sorted(all=["bb", "a"]) -> ["a", "bb"]
    sorted.lambda1(s="a") -> 2
      twice(n=1) -> 2
    sorted.lambda1(s="bb") -> 4
      twice(n=2) -> 4
  Watched.lambda1(old=0, new=4)
    twice(n=4) -> 8
  lengthOr(s=null) -> -1 | not run: note("let"), return it.length // in let
  lengthOr(s="abc") -> 3 | not run: return -1
    note(text="let")
  steps(n=1) -> 3 | waited at val a = slow(n) // first wait, val c = slow(b) // second wait
    slow(n=1) -> 1 | waited at delay(2) // slow waits
    slow(n=2) -> 2 | waited at delay(2) // slow waits
  collects() -> 12 | waited at ticks().flowOn(Dispatchers.Default).collect {
    ticks() -> {block: func, …}
    ticks.lambda1() | waited at delay(3) | 3 rounds
    collects.lambda1(it=1)
      twice(n=1) -> 2
    collects.lambda1(it=2)
      twice(n=2) -> 4
    collects.lambda1(it=3)
      twice(n=3) -> 6
  cancelled() -> 1 | waited at suspend fun cancelled(): Int = coroutineScope {
    cancelled.lambda1() -> 1 | waited at delay(5), job.cancelAndJoin()
      cancelled.lambda2(log=0) THREW AN EXCEPTION: "JobCancellationException: StandaloneCoroutine was cancelle… | left at throw e // cancelled leaves | waited at delay(10_000) | not run: log += 100
  counted() -> 42
    counted.lambda1(n=40, by=2) -> 42
  computed() -> 3
    TrapsTest.code.lambda2(it="key") -> 3
  Meters.next() -> 6
  account() -> 9
    Account.token.set(value=‹redacted›)
    Account.token.get() -> ‹redacted›`)
	// Each of these lambdas is over a hundred lines long.
	long := filepath.Join(dir, "core/src/test/kotlin/shop/LongTest.kt")
	gap := strings.Repeat("\n", 120)
	must(os.WriteFile(long, []byte("package shop\n\nfun hold(n: Int, f: () -> Unit) { f() }\nclass LongTest {\n    @org.junit.jupiter.api.Test fun all() {\n        hold(1) {\n            hold(2) {"+gap+"                hold(3) { twice(3) }\n            }"+gap+"            twice(1)\n        }\n    }\n}\n"), 0o600))
	tr = recorded(t, "-dir", dir, "-pkg", ":core", "-run", "LongTest.all")
	checkJVM(t, tr, 0, nil)
	sameTree(t, tr, "shop.LongTest.all", `
LongTest.all()
  hold(n=1)
    LongTest.all.lambda1()
      hold(n=2)
        LongTest.all.lambda2()
          hold(n=3)
            LongTest.all.lambda3()
              twice(n=3) -> 6
      twice(n=1) -> 2`)
	must(os.Remove(long))
	tr = recorded(t, "-dir", dir, "-pkg", ":core", "-run", "TrapsTest.lambdas")
	checkJVM(t, tr, 2, nil)
	sameTree(t, tr, "shop.TrapsTest.lambdas.lambda1", `
TrapsTest.lambdas.lambda1() | waited at assertEquals(15, given())
  given() -> 15 | waited at }.toList(), return pass(3) + sum + waited[0]
    given.lambda2(it=1, sum=0)
    given.lambda3(n=1) -> false
    given.lambda2(it=2, sum=1)
    given.lambda3(n=2) -> true
    given.lambda4(v=5) -> 6 | waited at val w = slow(v)
      slow(n=5) -> 5 | waited at delay(2) // slow waits
    given.lambda1(x=3) -> 6 | waited at delay(1)
      twice(n=3) -> 6
  inline() -> 4 | 2 rounds | 3 rounds`)
	// A project with a build of its own for its plugins, and with another place for what it builds.
	add := func(name, s string) {
		p := filepath.Join(dir, name)
		must(os.MkdirAll(filepath.Dir(p), 0o700))
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		must(err)
		_, err = f.WriteString(s)
		must(errors.Join(err, f.Close()))
	}
	add("buildSrc/build.gradle.kts", "plugins { java }\n")
	add("buildSrc/src/main/java/Own.java", "public class Own {}\n")
	add("tools/settings.gradle.kts", "")
	add("tools/build.gradle.kts", "plugins { java }\ngroup = \"own\"\n")
	add("tools/src/main/java/Tool.java", "public class Tool {}\n")
	add("settings.gradle.kts", "\nincludeBuild(\"tools\")\n")
	add("core/build.gradle.kts", "\nlayout.buildDirectory = file(\"made\")\ndependencies { implementation(\"own:tools\") }\n"+
		"tasks.register<Test>(\"slowTest\") { dependsOn(tasks.test); testClassesDirs = sourceSets.test.get().output.classesDirs; classpath = sourceSets.test.get().runtimeClasspath; useJUnitPlatform(); reports.html.outputLocation = file(\"made\") }\n")
	defer func() {
		must(filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if n := d.Name(); n == "build" || n == "made" || n == ".gradle" || n == ".kotlin" {
				t.Errorf("%s was left in the project", p)
			}
			return err
		}))
	}()
	tr = recorded(t, "-dir", dir, "-pkg", ":core", "-run", "TrapsTest.when empty.it is 1_5 big")
	if in, _, _, _ := tr.shows("shop.twice"); len(in) != 1 {
		t.Errorf("a nested class in backticks: %d calls", len(in))
	}
	// A review's copy is gone afterwards, and so is what was built of it.
	tmp, err := scratch()
	must(err)
	defer wipe(tmp)
	copied := filepath.Join(tmp, "copy")
	must(os.CopyFS(copied, os.DirFS(dir)))
	builds := func() int {
		d, err := cached("build")
		must(err)
		es, err := os.ReadDir(d)
		must(err)
		return len(es)
	}
	n := builds()
	recorded(t, "-dir", copied, "-pkg", ":core", "-run", "TrapsTest.when empty.it is 1_5 big")
	if m := builds(); m != n {
		t.Errorf("%d directories with builds, %d before the copy", m, n)
	}
	tr = recorded(t, "-dir", dir, "-pkg", ":core:slowTest", "-run", "TrapsTest.when empty.it is 1_5 big")
	if in, _, _, _ := tr.shows("shop.twice"); len(in) != 1 || !strings.HasPrefix(tr.Command, "gradle :core:slowTest ") {
		t.Errorf("a test task: %d calls, %s", len(in), tr.Command)
	}
}

// Kotest only finds a class by its full name.
func TestQualified(t *testing.T) {
	files := map[string]string{"a/ShopTest.kt": "package a.b\nclass ShopTest", "a/TwiceTest.kt": "package a", "b/TwiceTest.java": "package b;"}
	for class, want := range map[string]string{"ShopTest": "a.b.ShopTest", "ShopTest$In": "a.b.ShopTest$In", "TwiceTest": "", "c.ShopTest": "", "": "", "Nope": ""} {
		if s := qualified(class, files); s != want {
			t.Errorf("%s: %q", class, s)
		}
	}
}

// What -redact takes means the same to the core and to the runtime.
func TestJavaRegexp(t *testing.T) {
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("no JDK")
	}
	in, want := []string{}, ""
	res, names := portableRes, portableNames
	for _, r := range res {
		j, err := portable(r)
		must(err)
		in = append(in, j)
		for _, n := range names {
			want += map[bool]string{true: "1", false: "0"}[regexp.MustCompile("(?i)"+r).MatchString(n)]
		}
		want += "\n"
	}
	f := filepath.Join(t.TempDir(), "Re.java")
	q := func(s []string) string { b, _ := json.Marshal(s); return strings.Trim(string(b), "[]") }
	must(os.WriteFile(f, []byte("class Re { public static void main(String[] a) { for (String r : new String[]{"+q(in)+"}) { StringBuilder b = new StringBuilder(); for (String n : new String[]{"+
		q(names)+"}) b.append(java.util.regex.Pattern.compile(r).matcher(n).find() ? 1 : 0); System.out.println(b); } } }"), 0o600))
	got, err := exec.Command("java", "-Dfile.encoding=UTF-8", f).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if string(got) != want {
		g, w := strings.Split(string(got), "\n"), strings.Split(want, "\n")
		for i, r := range res {
			if i < len(g) && g[i] != w[i] {
				t.Errorf("%q as %q\nfinds %s\nnot   %s", r, in[i], g[i], w[i])
			}
		}
	}
}
