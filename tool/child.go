package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// What must not outlive codetrace, however it ends: directories with copies of the source
// and of recorded values, and the programs that write to them.
var left struct {
	sync.Mutex
	dirs     []string
	children map[*exec.Cmd]bool
	once     sync.Once
	daemon   bool // a program that outlives its caller for a moment, and writes to the directories
}

// scratch makes a directory that is gone when codetrace ends.
func scratch() (string, error) {
	left.once.Do(func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			<-c
			cleanup()
			os.Exit(130)
		}()
	})
	left.Lock()
	defer left.Unlock()
	d, err := os.MkdirTemp("", "codetrace")
	if err == nil {
		left.dirs = append(left.dirs, d)
	}
	return d, err
}

func cleanup() {
	left.Lock() // and keep it: nothing new starts now
	for c := range left.children {
		kill(c)
	}
	for i := 0; ; i++ {
		for _, d := range left.dirs {
			wipe(d)
		}
		if !left.daemon || len(left.children) == 0 || i == 15 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// defaultLimit is how long a program that runs the test may take, unless -timeout says otherwise.
const defaultLimit = 10 * time.Minute

// overdue is the error of a program that took too long.
type overdue struct{ limit time.Duration }

func (o overdue) Error() string {
	return fmt.Sprintf("it was stopped after %s, the time limit. -timeout allows more", brisk(o.limit))
}

// brisk is a duration without the zeros at its end.
func brisk(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = s[:len(s)-2]
	}
	if strings.HasSuffix(s, "h0m") {
		s = s[:len(s)-2]
	}
	return s
}

// runLimited is runChild with a time limit. Then before is called, and the program is asked to end, and made to.
func runLimited(c *exec.Cmd, limit time.Duration, before func()) error {
	done, late := make(chan struct{}), make(chan bool, 1)
	started := make(chan struct{})
	go func() {
		t := time.NewTimer(limit)
		defer t.Stop()
		select {
		case <-done:
			late <- false
			return
		case <-t.C:
		}
		late <- true
		select {
		case <-done:
			return
		case <-started:
		}
		if before != nil {
			before()
		}
		halt(c)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			kill(c)
		}
	}()
	err := startAndWait(c, started)
	close(done)
	if <-late {
		return overdue{limit}
	}
	return err
}

// runChild runs a program that is stopped, with all that it started, when codetrace is.
func runChild(c *exec.Cmd) error { return startAndWait(c, nil) }

func startAndWait(c *exec.Cmd, started chan struct{}) error {
	group(c)
	left.Lock()
	err := c.Start()
	if err == nil {
		if left.children == nil {
			left.children = map[*exec.Cmd]bool{}
		}
		left.children[c] = true
	}
	left.Unlock()
	if err != nil {
		return err
	}
	if started != nil {
		close(started)
	}
	err = c.Wait()
	left.Lock()
	delete(left.children, c)
	left.Unlock()
	return err
}
