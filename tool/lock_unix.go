//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// lock keeps other reviews from writing next to path. It locks the directory, so no file stays behind.
func lock(path string) (unlock func(), err error) {
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		d.Close()
		return nil, err
	}
	a, err := d.Stat()
	if err == nil {
		var b os.FileInfo
		if b, err = os.Stat(filepath.Dir(path)); err == nil && !os.SameFile(a, b) { // it was deleted meanwhile, and there is another one
			err = os.ErrNotExist
		}
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return func() { d.Close() }, nil
}
