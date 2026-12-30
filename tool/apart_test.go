package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// apart runs a test in a process of its own, beside the others: what is tested changes the environment
// and os.Stderr, and may end the process, so two tests can't share one. It starts right away, while the tests that
// aren't apart go on one after another. A test begins with if apart(t) { return }.
// With -parallel 1 or -cover all tests run in one process.
func apart(t *testing.T) bool { return beside(t, &apartGo) }

// apartJVM is apart for tests that run Gradle or Maven, of which only a few have room in memory.
func apartJVM(t *testing.T, tool string) bool {
	return beside(t, map[string]*chan struct{}{"mvn": &apartMaven, "gradle": &apartGradle}[tool])
}

// apartDotnet is apart for tests that build with the .NET SDK, which takes several cores.
func apartDotnet(t *testing.T) bool { return beside(t, &apartNet) }

var apartGo, apartMaven, apartGradle, apartNet chan struct{} // how many run at once

const apartEnv = "CODETRACE_TEST_APART" // where the processes keep what they share

func beside(t *testing.T, slots *chan struct{}) bool {
	t.Helper()
	most := flag.Lookup("test.parallel").Value.(flag.Getter).Get().(int)
	if os.Getenv(apartEnv) != "" || most == 1 || testing.CoverMode() != "" {
		return false
	}
	if apartGo == nil {
		apartGo = make(chan struct{}, min(most, max(2, runtime.NumCPU()*3/4)))
		builds := min(2, max(1, runtime.NumCPU()/4))
		apartMaven, apartGradle = make(chan struct{}, builds), make(chan struct{}, builds)
		apartNet = make(chan struct{}, min(3, max(1, runtime.NumCPU()/2)))
	}
	self, err := os.Executable()
	must(err)
	names := strings.Split(t.Name(), "/")
	for i, n := range names {
		names[i] = "^" + regexp.QuoteMeta(n) + "$"
	}
	// All of this now: the tests that go on change the environment.
	c := exec.Command(self, "-test.v", "-test.count=1", "-test.run="+strings.Join(names, "/"), "-test.short="+strconv.FormatBool(testing.Short()))
	c.Env = append(os.Environ(), apartEnv+"="+sharedDir())
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	end, limited := t.Deadline()
	slot, done := *slots, make(chan error, 1)
	var took time.Duration
	go func() {
		slot <- struct{}{}
		defer func() { <-slot }()
		if limited { // it says where it hangs, and ends what it started
			c.Args = append(c.Args, "-test.timeout="+max(time.Second, time.Until(end)-5*time.Second).String())
		}
		began := time.Now()
		err := c.Run()
		took = time.Since(began)
		done <- err
	}()
	t.Parallel()
	err = <-done
	t.Logf("in a process of its own, %.1fs:\n%s", took.Seconds(), out.String())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--- PASS: "+t.Name()+" ") {
		if !strings.Contains(out.String(), "--- SKIP: "+t.Name()+" ") {
			t.Fatal("it didn't run")
		}
		t.SkipNow()
	}
	return true
}

var ownDir string // to remove at the end
var sharedDir = sync.OnceValue(func() string {
	if d := os.Getenv(apartEnv); d != "" {
		return d
	}
	var err error
	ownDir, err = os.MkdirTemp("", "codetrace-tests")
	must(err)
	return ownDir
})

// shared is a directory that make fills once for all tests, whatever process they run in. They only read it.
func shared(name string, make func(dir string) error) (string, error) {
	d := filepath.Join(sharedDir(), name)
	must(os.MkdirAll(d, 0o700))
	unlock, err := lock(filepath.Join(d, "x"))
	must(err)
	defer unlock()
	made := filepath.Join(d, "made")
	if !exists(d, "done") {
		must(os.RemoveAll(made)) // by a test that failed half way
		must(os.Mkdir(made, 0o700))
		if err := make(made); err != nil {
			return "", err
		}
		must(os.WriteFile(filepath.Join(d, "done"), nil, 0o600))
	}
	return made, nil
}
