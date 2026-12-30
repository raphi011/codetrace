package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunLimited(t *testing.T) {
	if apart(t) {
		return
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	mark := filepath.Join(t.TempDir(), "mark")
	began := time.Now()
	c := exec.Command("sh", "-c", "(sleep 3; echo late > '"+mark+"') & sleep 60")
	if err := runLimited(c, 300*time.Millisecond, nil); !errors.As(err, new(overdue)) || !strings.Contains(err.Error(), "stopped after 300ms") {
		t.Errorf("not stopped: %v", err)
	}
	if d := time.Since(began); d > 3*time.Second {
		t.Errorf("it took %s", d)
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(mark); err == nil {
		t.Error("what it started went on")
	}
	if err := runLimited(exec.Command("sh", "-c", "exit 3"), time.Minute, nil); err == nil || errors.As(err, new(overdue)) {
		t.Errorf("a failure is %v", err)
	}
	if s := brisk(10*time.Minute) + " " + brisk(2*time.Hour) + " " + brisk(90*time.Second); s != "10m 2h 1m30s" {
		t.Error(s)
	}
}

func hangs(t *testing.T, tr *Trace, said, fn string) {
	t.Helper()
	if s := tr.Check.verdict(); !strings.Contains(s, "The test was stopped after "+said+", the time limit") || tr.Test != "failed" || !strings.Contains(tr.Why, "time") {
		t.Errorf("%s, %q: %s", tr.Test, tr.Why, s)
	}
	if _, _, _, c := tr.shows(fn); len(c) != 1 {
		t.Errorf("what it did before: %d calls of %s", len(c), fn)
	}
}

func TestGoLimit(t *testing.T) {
	if apart(t) {
		return
	}
	dir := tree(t, map[string]string{"go.mod": "module m\n\ngo 1.24\n", "a.go": "package m\n\nfunc one() int { return 1 }\n",
		"a_test.go": "package m\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestHangs(t *testing.T) {\n\tone()\n\ttime.Sleep(time.Minute)\n}\n"})
	hangs(t, recorded(t, "-dir", dir, "-run", "TestHangs", "-timeout", "2s"), "2s", "m.one")
}

func TestJVMLimit(t *testing.T) {
	java := "package traps;\n\nclass HangTest {\n    @org.junit.jupiter.api.Test void waits() throws Exception {\n        Many.late();\n        Thread.sleep(300_000);\n    }\n}\n"
	kotlin := "package shop\n\nclass HangTest {\n    @org.junit.jupiter.api.Test\n    fun waits() {\n        twice(2)\n        Thread.sleep(300_000)\n    }\n}\n"
	for _, x := range []struct{ project, tool, file, src, quick, fn string }{
		{"jvm-java", "mvn", "src/test/java/traps/HangTest.java", java, "CheckoutTest", "traps.Many.late"},
		{"jvm-kotlin", "gradle", "core/src/test/kotlin/shop/HangTest.kt", kotlin, "CartTest", "shop.twice"},
	} {
		t.Run(x.tool, func(t *testing.T) {
			if apartJVM(t, x.tool) {
				return
			}
			dir := jvmProject(t, x.project, x.tool)
			args := []string{"-dir", dir}
			if x.tool == "gradle" {
				args = append(args, "-pkg", ":core")
			}
			recorded(t, append(args, "-run", x.quick)...) // the first build takes long
			must(os.WriteFile(filepath.Join(dir, x.file), []byte(x.src), 0o600))
			began := time.Now() // two builds and runs, so the limit is enough for one, however busy the machine is
			recorded(t, append(args, "-run", x.quick)...)
			limit := brisk((time.Since(began) + 3*time.Second).Round(time.Second))
			tr := recorded(t, append(args, "-run", "HangTest.waits", "-timeout", limit)...)
			if hangs(t, tr, limit, x.fn); !tr.Nodes[0].Open {
				t.Error("the test isn't open")
			}
			time.Sleep(2 * time.Second)
			ps, _ := filepath.Glob("/proc/[0-9]*/cwd")
			for _, p := range ps {
				at, _ := os.Readlink(p)
				b, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "cmdline"))
				if s := string(b); strings.HasPrefix(at, dir) && (strings.Contains(s, "GradleWorkerMain") || strings.Contains(s, "surefire")) {
					t.Errorf("%s is still there", filepath.Dir(p))
				}
			}
		})
	}
}
