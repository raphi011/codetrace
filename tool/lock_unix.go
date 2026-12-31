//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// lock keeps other reviews from writing next to path. It locks the directory, so no file stays behind.
func lock(path string) (unlock func(), err error) {
	_, unlock, err = lockFor(path)
	return
}

// lockFor also gives the file that is locked. A program that is started with it in ExtraFiles has the lock, too: if codetrace is
// killed, others wait until that program is done.
func lockFor(path string) (held *os.File, unlock func(), err error) {
	return flock(path, syscall.LOCK_EX)
}

// tryLock doesn't wait: the error is errInUse if another one has it.
func tryLock(path string) (unlock func(), err error) {
	_, unlock, err = flock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	return
}

func flock(path string, how int) (d *os.File, unlock func(), err error) {
	if d, err = os.Open(filepath.Dir(path)); err != nil {
		return nil, nil, err
	}
	if err := syscall.Flock(int(d.Fd()), how); err != nil {
		d.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = errInUse
		}
		return nil, nil, err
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
		return nil, nil, err
	}
	return d, func() {
		syscall.Flock(int(d.Fd()), syscall.LOCK_UN) // also for a program that got it and left something running
		d.Close()
	}, nil
}
