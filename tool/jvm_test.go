package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The agent that is embedded was built from the source next to it.
func TestAgent(t *testing.T) {
	h := sha256.New()
	src := os.DirFS("jvm/src")
	must(fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error { // in the order of Build.java
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".java") {
			return err
		}
		b, err := fs.ReadFile(src, p)
		fmt.Fprintf(h, "%s\n%s", p, b)
		return err
	}))
	z, err := zip.NewReader(bytes.NewReader(agentJar), int64(len(agentJar)))
	must(err)
	f, err := z.Open("source.sha256")
	must(err)
	defer f.Close()
	b, err := io.ReadAll(f)
	must(err)
	if strings.TrimSpace(string(b)) != fmt.Sprintf("%x", h.Sum(nil)) {
		t.Error("jvm/agent.jar is older than jvm/src: run jvm/build.sh")
	}
}

func TestParseRun(t *testing.T) {
	for in, want := range map[string]target{
		"CartTest":                    {"CartTest", ""},
		"CartTest.pays":               {"CartTest", "pays"},
		"CartTest#pays":               {"CartTest", "pays"},
		"shop.api.CartTest.pays":      {"shop.api.CartTest", "pays"},
		"shop.CartTest.Inner.pays":    {"shop.CartTest$Inner", "pays"},
		"shop.CartTest$Inner.pays":    {"shop.CartTest$Inner", "pays"},
		"pays":                        {"", "pays"},
		"a cart describes itself":     {"", "a cart describes itself"},
		"CartTest.`a cart, twice`":    {"CartTest", "a cart, twice"},
		"shop.CartTest.it is 1.5 big": {"shop.CartTest", "it is 1.5 big"},
	} {
		if got := parseRun(in); got != want {
			t.Errorf("%s: %+v", in, got)
		}
	}
	if got := patterns("a/A.kt\tshop\nb/B.kt\tshop\nMain.java\t\n"); !slices.Equal(got, []string{"shop.*", "Main*"}) {
		t.Errorf("patterns %v", got)
	}
}

// jvmProject copies an example, so that nothing is built inside this repository.
func jvmProject(t *testing.T, name, tool string) string {
	t.Helper()
	b, err := exec.Command("java", "-version").CombinedOutput()
	if err != nil {
		t.Skip("no JDK")
	}
	if m := regexp.MustCompile(`version "(\d+)`).FindSubmatch(b); m != nil {
		if v, _ := strconv.Atoi(string(m[1])); v < 21 {
			t.Skip("the example needs JDK 21, this is", v)
		}
	}
	if _, err := exec.LookPath(tool); err != nil {
		t.Skip("no " + tool)
	}
	if testing.Short() {
		t.Skip("it runs " + tool)
	}
	t.Setenv("MAVEN_OPTS", os.Getenv("MAVEN_OPTS")+" -XX:TieredStopAtLevel=1 -XX:+UseSerialGC") // half the work for a JVM that ends soon. The test has its own
	kept, err := cached("jacoco-" + jacocoVersion)
	must(err)
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache) // the build goes there
	if d, _ := os.UserCacheDir(); d == cache {
		must(os.MkdirAll(filepath.Join(cache, "codetrace"), 0o700))
		must(os.Symlink(kept, filepath.Join(cache, "codetrace", filepath.Base(kept))))
	}
	dir := filepath.Join(t.TempDir(), name)
	must(os.CopyFS(dir, os.DirFS(filepath.Join("testdata", name))))
	return dir
}

// shows collects what the calls of a function were given, returned and showed.
func (t *Trace) shows(name string) (in, out, vals []string, calls []int) {
	for i, n := range t.Nodes {
		if t.fname(t.Fns[n.Fn]) != name {
			continue
		}
		calls = append(calls, i)
		in, out = append(in, strings.Join(n.In, ", ")), append(out, strings.Join(n.Out, ", ")+n.Threw)
		for _, v := range n.Vals {
			for k := range v.N {
				vals = append(vals, fmt.Sprintf("%d %s=%s", v.Line, v.N[k], v.V[k]))
			}
		}
	}
	return
}

func checkJVM(t *testing.T, tr *Trace, most int, want map[string]string) {
	t.Helper()
	if c := tr.Check; c.Tool != "JaCoCo" || len(c.Mismatches) > 0 || c.Open > 0 || c.Unchecked > most {
		t.Errorf("check: %+v", c)
	}
	for name, w := range want {
		in, out, vals, calls := tr.shows(name)
		if s := fmt.Sprintf("%d in %q out %q vals %q", len(calls), in, out, vals); !strings.Contains(s, w) {
			t.Errorf("%s: no %s in\n%s", name, w, s)
		}
	}
	for _, n := range tr.Nodes {
		if s := fmt.Sprint(n.In, n.Out, n.Post, n.Vals); strings.Contains(s, "tok-123") || strings.Contains(s, "secret-1") {
			t.Errorf("a secret: %s", s)
		}
	}
}

// Threads, streams, anonymous classes, switches, exceptions and an object that must not print itself.
func TestJava(t *testing.T) {
	if apartJVM(t, "mvn") {
		return
	}
	dir := jvmProject(t, "jvm-java", "mvn")
	tr := recorded(t, "-dir", dir, "-run", "CheckoutTest.pays", "-redact", "token")
	checkJVM(t, tr, 2, map[string]string{
		"shop.Checkout.pay":      `out ["18.0500"]`,
		"shop.Checkout.kind":     `out ["\"big\"" "\"big\""]`,
		"shop.Checkout.reserve":  "is gone",
		"shop.Checkout.discount": "rate=0.05",
		"shop.Order.new":         redacted,
	})
	_, _, _, work := tr.shows("shop.Checkout.work")
	_, _, _, parallel := tr.shows("shop.Checkout.parallel")
	if len(work) != 6 || len(parallel) != 1 {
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
	// A test that fails is worth a look as well.
	tr = recorded(t, "-dir", dir, "-run", "fails")
	if _, out, _, _ := tr.shows("shop.Checkout.reserve"); len(out) != 1 || !strings.Contains(out[0], "ink is gone") {
		t.Errorf("reserve: %v", out)
	}
	_, err := jvmRun(t, dir, "CheckoutTest.nope")
	if err == nil || !strings.Contains(err.Error(), "no test matches") {
		t.Errorf("no test: %v", err)
	}
}

// Inlined lambdas, coroutines on other threads, one that is cancelled and one that is forgotten.
func TestKotlin(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	dir := jvmProject(t, "jvm-kotlin", "gradle")
	tr := recorded(t, "-dir", dir, "-pkg", ":core", "-run", "a cart describes itself", "-redact", "token")
	checkJVM(t, tr, 1, map[string]string{
		"shop.describe": `55 item=shop.Item{sku: \"pen\"`,
		"shop.size":     "small",
		"shop.Cart.new": redacted,
	})
	tr = recorded(t, "-dir", dir, "-pkg", ":core", "-run", "CartTest.checksOut", "-redact", "token")
	checkJVM(t, tr, 2, map[string]string{
		"shop.checkout": `out ["shop.Result.Paid{total: 705}"]`,
		"shop.fetch":    "20 name=",
		"shop.loop":     `out ["6"]`,
		"shop.caught":   `out ["-1"]`,
		"shop.fail":     "ink is gone",
		"shop.tail":     "item 3!",
	})
	_, out, _, never := tr.shows("shop.never")
	if len(never) != 2 || !strings.Contains(out[0], "Cancel") || !tr.Nodes[never[1]].Dropped {
		t.Errorf("never: %v %v", never, out)
	}
	for _, name := range []string{"build", ".gradle", ".kotlin", "core/build"} {
		if exists(dir, name) {
			t.Errorf("%s was left in the project", name)
		}
	}
	src := filepath.Join(dir, "core/src/main/kotlin/shop/Cart.kt")
	b, err := os.ReadFile(src)
	must(err)
	must(os.WriteFile(src, append(b, "\nval wrong: Int = \"no\"\n"...), 0o600))
	_, err = jvmRun(t, dir, "CartTest")
	if err == nil || !strings.Contains(err.Error(), "Cart.kt:") || !strings.Contains(err.Error(), "type mismatch") {
		t.Errorf("a broken build: %v", err)
	}
}

func jvmRun(t *testing.T, dir, run string) (*recording, error) {
	files, err := jvmLanguage.sources(dir, nil)
	must(err)
	return Request{Dir: dir, Files: files, Run: run, Calls: callLimit, Out: t.TempDir(), Work: t.TempDir()}.make(jvm{}, jvmLanguage)
}

// tree writes the calls below one: values, where an exception left them or they waited, the
// rounds of their loops, and the lines that didn't run.
func (t *Trace) tree(i, d int, b *strings.Builder) {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	src := strings.Split(t.Files[f.File], "\n")
	at := func(l int) string {
		if l < 1 {
			return "?"
		}
		return strings.TrimSpace(src[l-1])
	}
	fmt.Fprintf(b, "%s%s(%s)%s", strings.Repeat("  ", d), f.Name, t.args(i, 60), t.result(i, 60))
	if n.Panic > 0 {
		fmt.Fprintf(b, " | left at %s", at(n.Panic))
	}
	var waits []string
	for _, w := range n.Waits {
		if s := at(w[2]); !slices.Contains(waits, s) {
			waits = append(waits, s)
		}
	}
	if waits != nil {
		fmt.Fprintf(b, " | waited at %s", strings.Join(waits, ", "))
	}
	for _, l := range t.Loops {
		if l.Fn == n.Fn && t.Fns[n.Fn].File != "" {
			fmt.Fprintf(b, " | %d rounds", len(t.rounds(i, l, n.From, n.To+1)))
		}
	}
	var not []string
	for l := f.Line; l <= f.End; l++ {
		if at(l) != "}" && at(l) != "" && t.status(i, l, 0, n.To+1) == "no" {
			not = append(not, at(l))
		}
	}
	if not != nil {
		fmt.Fprintf(b, " | not run: %s", strings.Join(not, ", "))
	}
	b.WriteString("\n")
	for _, k := range t.kids(i) {
		t.tree(k, d+1, b)
	}
}

// sameTree compares the calls below root. There can be several right ones, when threads race.
func sameTree(t *testing.T, tr *Trace, root string, want ...string) {
	t.Helper()
	_, _, _, at := tr.shows(root)
	if len(at) != 1 {
		t.Fatalf("%s: %d calls", root, len(at))
	}
	var b strings.Builder
	tr.tree(at[0], 0, &b)
	if got := strings.TrimSpace(b.String()); !slices.ContainsFunc(want, func(w string) bool { return got == strings.TrimSpace(w) }) {
		t.Errorf("the calls are\n%s\nand should be\n%s", got, want[0])
	}
}
