package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var errHuge = errors.New("is too large to read")

// openInside opens a file that a trace or a review names, which can be made up. So it has to be a
// local path that no link leads out of root, and a plain file of at most max bytes: a device can
// go on forever, and opening a pipe waits for its other end. name has slashes, as in a trace.
// Read with a limit all the same, or use readInside: the file can grow meanwhile.
func openInside(root, name string, max int64) (*os.File, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return openBelow(r, name, max)
}

// openBelow is openInside for a root that is open already.
func openBelow(r *os.Root, name string, max int64) (*os.File, error) {
	p := filepath.FromSlash(name)
	if !filepath.IsLocal(p) {
		return nil, fmt.Errorf("%q isn't a path in this folder", name)
	}
	fits := func(s os.FileInfo, err error) error {
		switch {
		case err != nil:
			return err
		case !s.Mode().IsRegular():
			return fmt.Errorf("%q isn't a file", name)
		case s.Size() > max:
			return fmt.Errorf("%q %w", name, errHuge)
		}
		return nil
	}
	// Looking first spares a device from being opened. What counts is what was opened.
	if err := fits(r.Stat(p)); err != nil {
		return nil, err
	}
	f, err := r.OpenFile(p, os.O_RDONLY|noWait, 0)
	if err != nil {
		return nil, err
	}
	if err := fits(f.Stat()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// readInside is all of such a file.
func readInside(root, name string, max int64) ([]byte, error) {
	f, err := openInside(root, name, max)
	if err != nil {
		return nil, err
	}
	return readAll(f, name, max)
}

func readAll(f *os.File, name string, max int64) ([]byte, error) {
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err == nil && int64(len(b)) > max {
		return nil, fmt.Errorf("%q %w", name, errHuge)
	}
	return b, err
}
