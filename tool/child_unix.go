//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// group gives a program a process group, so that kill reaches what it starts.
func group(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func kill(c *exec.Cmd)  { syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
func halt(c *exec.Cmd)  { syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }

// end asks a process to end.
func end(pid int) { syscall.Kill(pid, syscall.SIGTERM) }

func alive(pid int) bool { return syscall.Kill(pid, 0) != syscall.ESRCH }
