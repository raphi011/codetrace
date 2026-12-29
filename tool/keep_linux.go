package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// adopt makes this process the parent of what its children leave behind, also of a program that
// went into a session of its own.
func adopt() {
	const subreaper = 36 // PR_SET_CHILD_SUBREAPER
	syscall.RawSyscall(syscall.SYS_PRCTL, subreaper, 1, 0)
}

// endAll kills everything below this process. New ones can start meanwhile, so it looks again.
func endAll(bool) {
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(2 * time.Millisecond) {
		below := below(os.Getpid())
		if len(below) == 0 {
			return
		}
		for _, p := range below {
			syscall.Kill(p, syscall.SIGKILL)
		}
		for {
			if p, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil); p <= 0 || err != nil {
				break
			}
		}
	}
}

// below are the processes that one started, and those that they did. The dead don't count.
func below(top int) (out []int) {
	of := map[int][]int{}
	all, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, f := range all {
		b, _ := os.ReadFile(f)
		var state string
		var parent int
		// The name comes in brackets and can have any character.
		if _, err := fmt.Sscan(string(b[bytes.LastIndexByte(b, ')')+1:]), &state, &parent); err != nil {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(f)))
		if state == "Z" || state == "X" {
			continue
		}
		of[parent] = append(of[parent], pid)
	}
	for todo := of[top]; len(todo) > 0; todo = todo[1:] {
		out = append(out, todo[0])
		todo = append(todo, of[todo[0]]...)
	}
	return out
}
