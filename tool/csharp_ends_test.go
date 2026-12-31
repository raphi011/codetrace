package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// A build goes on when codetrace is killed, and then has what it builds into for itself until it ends.
func TestLockGoesOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	held, _, err := lockFor(path)
	must(err)
	if held == nil {
		t.Skip("no program can be given a lock here")
	}
	c := exec.Command("sleep", "60")
	c.ExtraFiles = []*os.File{held}
	must(c.Start())
	defer c.Process.Kill()
	held.Close() // all that is left of it when codetrace is killed
	if _, err := tryLock(path); !errors.Is(err, errInUse) {
		t.Errorf("what still runs has lost it: %v", err)
	}
	c.Process.Kill()
	c.Wait()
	unlock, err := tryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

// Two recordings of one project at a time, and one after a recording that was killed while it built.
func TestCSharpTogether(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	needsDotnet(t)
	top := t.TempDir()
	dir := csharpIn(t, top)                                                 // a kill comes while everything is built for the first time
	defer exec.Command("pkill", "-KILL", "-f", regexp.QuoteMeta(top)).Run() // what a recording that was killed had started
	bin := filepath.Join(t.TempDir(), "codetrace")
	if b, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%s", b)
	}
	out := t.TempDir()
	start := func(run, skip string) *exec.Cmd {
		return exec.Command(bin, "record", "-dir", dir, "-pkg", "Shop.Tests", "-run", run, "-skip", skip, "-o", filepath.Join(out, run+".json"))
	}
	look := func(run string) {
		t.Helper()
		tr, _, _ := open("test", []string{"-t", filepath.Join(out, run+".json")}, nil)
		if tr.Test != "passed" || len(tr.Check.Mismatches) > 0 || tr.name(0) != "Tests."+run {
			t.Errorf("%s: %s %s %+v", run, tr.name(0), tr.Test, tr.Check)
		}
	}
	for _, after := range []time.Duration{300 * time.Millisecond, 4 * time.Second} {
		var w sync.WaitGroup
		for i, c := range []*exec.Cmd{start("CheckoutTests.Pays", "Nothing"), start("CartTests.Pays", "Checkout")} {
			w.Go(func() {
				time.Sleep(time.Duration(i) * after)
				if b, err := c.CombinedOutput(); err != nil {
					t.Errorf("%v: %s", err, b)
				}
			})
		}
		w.Wait()
		look("CheckoutTests.Pays")
		look("CartTests.Pays")
	}
	for _, after := range []time.Duration{2 * time.Second, 4 * time.Second, 6 * time.Second} {
		c := start("CheckoutTests.Pays", "Nothing")
		must(c.Start())
		time.Sleep(after)
		c.Process.Kill()
		c.Wait()
		os.Remove(filepath.Join(out, "CartTests.Pays.json"))
		if b, err := start("CartTests.Pays", "Checkout").CombinedOutput(); err != nil {
			t.Fatalf("after a kill at %s: %v: %s", after, err, b)
		}
		look("CartTests.Pays")
	}
}

// Ways for a test to end that no recorder expects, and a run in which another test fails anyway.
func TestCSharpEnds(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	addFile(dir, "test/Shop.Tests/EndTests.cs", `using Xunit;

namespace Shop.Tests;

public class EndTests {
    static int Deeper(int n) => Deeper(n + 1) + 1;
    static int Step(int n) => n + 1;
    [Fact] public void Falls() => Deeper(0);
    [Fact] public void Stops() { Step(1); Environment.FailFast("over"); }
}
public class MixedTests {
    static bool Traced => AppDomain.CurrentDomain.GetAssemblies().Any(a => a.GetName().Name == "codetrace.rt");
    [Fact] public void Broken() => Assert.True(false);
    [Fact] public void Odd() => Assert.False(Traced);
}
`)
	start := time.Now()
	for run, last := range map[string]string{"EndTests.Falls": "Tests.EndTests.Deeper", "EndTests.Stops": "Tests.EndTests.Step"} {
		tr := recorded(t, "-dir", dir, "-pkg", "Shop.Tests", "-run", run)
		notes := strings.Join(tr.Check.Notes, " ")
		if _, _, _, at := tr.shows(last); tr.Test == "passed" || len(at) == 0 || len(tr.Check.Mismatches) > 0 || !strings.Contains(notes, "ended abruptly") || strings.Contains(notes, "time limit") {
			t.Errorf("%s: %s, %d calls, %+v", run, tr.Test, len(at), tr.Check)
		}
	}
	if d := time.Since(start); d > 2*time.Minute {
		t.Errorf("it took %s", d)
	}
	tr := recorded(t, "-dir", dir, "-pkg", "Shop.Tests", "-run", "MixedTests")
	if s := strings.Join(tr.Check.Notes, " "); !strings.Contains(s, "MixedTests.Odd passed on its own and failed while it was recorded") {
		t.Errorf("notes: %s", s)
	}
}
