package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Where a command may write in the user's folders.

// mayWrite makes sure that a file which is about to be written is a new one, or one that codetrace made and git doesn't have: all else is
// somebody's work. ours looks at what is in it, and is nil if even codetrace's own has to stay. option is what names another file.
func mayWrite(file string, ours func(b []byte) bool, option string) error {
	file = absolute(file)
	no := func(why string) error {
		return fmt.Errorf("%s %s, so it stays as it is. Name another file with %s", oneLine(file), why, option)
	}
	if s, err := gitOut(filepath.Dir(file), "ls-files", "-z", "--", ":(literal)"+filepath.Base(file)); err == nil && s != "" {
		return no("is tracked by git")
	}
	i, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case i.Mode()&fs.ModeSymlink != 0:
		return no("is a link")
	case !i.Mode().IsRegular():
		return no("is no file")
	case ours == nil:
		return no("exists")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !ours(b) {
		return no("isn't a file that codetrace made")
	}
	return nil
}

// ourPage tells whether something is a page of codetrace, also of an earlier version.
func ourPage(b []byte) bool {
	s := string(b)
	return strings.Contains(s, `<div id="app"></div>`) && strings.Contains(s, `<script type="application/json" id="trace">`) && strings.Contains(s, `<script type="application/json" id="editors">`)
}

// ourChanges tells whether something is a file of codetrace changes, also of an earlier version.
func ourChanges(b []byte) bool {
	var c struct {
		Changes     int
		Title, Root string
		Base, Head  struct{ Name, Commit string }
	}
	return json.Unmarshal(b, &c) == nil && c.Changes > 0 && c.Title != "" && c.Root != "" && c.Base.Commit != "" && c.Head.Commit != ""
}
