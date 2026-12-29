//go:build !unix

package main

import "os/exec"

func group(*exec.Cmd)  {}
func kill(c *exec.Cmd) { c.Process.Kill() }
func halt(c *exec.Cmd) { c.Process.Kill() }
func end(int)          {}

func alive(int) bool { return true } // not known
