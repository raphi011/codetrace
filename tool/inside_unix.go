//go:build unix

package main

import "syscall"

const noWait = syscall.O_NONBLOCK // for a pipe that took the file's place
