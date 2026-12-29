//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package main

import (
	"fmt"
	"os"
	"time"
)

// lock keeps other reviews from writing path.
func lock(path string) (unlock func(), err error) {
	name := path + ".lock"
	for range 100 {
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
		time.Sleep(100 * time.Millisecond)
	}
	return nil, fmt.Errorf("%s is in use. If no other codetrace runs, delete it", name)
}
