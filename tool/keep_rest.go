//go:build unix && !linux

package main

import "syscall"

func adopt() {}

// endAll ends the group, this process too. What left the group isn't reached. If codetrace is still
// there, it does this itself.
func endAll(gone bool) {
	if gone {
		syscall.Kill(0, syscall.SIGKILL)
	}
}
