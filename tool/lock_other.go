//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"fmt"
	"os"
	"time"
)

// lock keeps other reviews from writing path.
func lock(path string) (unlock func(), err error) { return lockFile(path, 100) }

// lockFor has no file to give to a program that is started.
func lockFor(path string) (held *os.File, unlock func(), err error) {
	unlock, err = lock(path)
	return
}

// tryLock doesn't wait: the error is errInUse if another one has it.
func tryLock(path string) (unlock func(), err error) { return lockFile(path, 1) }

func lockFile(path string, times int) (unlock func(), err error) {
	name := path + ".lock"
	for i := range times {
		if i > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			left.Lock()
			left.dirs = append(left.dirs, name) // or it stays when codetrace is stopped
			left.Unlock()
			f.Close()
			return func() { os.Remove(name) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%s: %w. If no other codetrace runs, delete it", name, errInUse)
}
