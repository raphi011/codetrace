//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestInside(t *testing.T) {
	top := t.TempDir()
	root := filepath.Join(top, "root")
	must(os.MkdirAll(filepath.Join(root, "sub"), 0o700))
	must(os.WriteFile(filepath.Join(top, "secret"), []byte("secret"), 0o600))
	must(os.WriteFile(filepath.Join(root, "sub", "a.go"), []byte("12345"), 0o600))
	must(os.Symlink("sub/a.go", filepath.Join(root, "in")))
	must(os.Symlink("../secret", filepath.Join(root, "out")))
	must(os.Symlink("/dev/zero", filepath.Join(root, "zero")))
	must(syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))
	in := func(root, name string, max int64) (string, error) {
		t.Helper()
		type got struct {
			b   []byte
			err error
		}
		c := make(chan got, 1)
		go func() { b, err := readInside(root, name, max); c <- got{b, err} }()
		select {
		case g := <-c:
			return string(g.b), g.err
		case <-time.After(5 * time.Second):
			t.Fatalf("%s blocks", name)
			return "", nil
		}
	}
	for _, name := range []string{"sub/a.go", "in", "sub/../sub/a.go"} {
		if s, err := in(root, name, 5); err != nil || s != "12345" {
			t.Errorf("%s: %q, %v", name, s, err)
		}
	}
	for _, name := range []string{"", ".", "sub", "none", "out", "zero", "pipe", "../secret", filepath.Join(top, "secret"), "sub/../../secret"} {
		if s, err := in(root, name, 100); err == nil {
			t.Errorf("%s: %q", name, s)
		}
	}
	if _, err := in(root, "sub/a.go", 4); !errors.Is(err, errHuge) {
		t.Error("too large:", err)
	}
	if _, err := in("/dev", "zero", 100); err == nil {
		t.Error("a device was read")
	}
}
