package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The folder of an index is in the user's cache, or beside a file that the user named, and can have more in it than what codetrace made.
// So a file only is deleted or replaced if it looks as codetrace writes it, and nothing goes through a link.

var indexStart = regexp.MustCompile(`^\{"index":\d+,`)

// plainFile reads a file, but not through a link.
func plainFile(path string) []byte {
	if i, err := os.Lstat(path); err != nil || !i.Mode().IsRegular() {
		return nil
	}
	b, _ := os.ReadFile(path)
	return b
}

func ownIndex(path string) bool { return indexStart.Match(plainFile(path)) }

func ownPage(path string) bool {
	b := plainFile(path)
	for _, s := range []string{`<meta name="notices" content="`, `id="trace">`, `id="editors">`, `id="atlas">`} {
		if !bytes.Contains(b, []byte(s)) {
			return false
		}
	}
	return true
}

func ownRecording(path string) bool {
	var t struct {
		Version *int
		Root    *string
		Command *string
		Nodes   *json.RawMessage
	}
	return json.Unmarshal(plainFile(path), &t) == nil && t.Version != nil && t.Root != nil && t.Command != nil && t.Nodes != nil
}

const indexMarker = ".codetrace-index"

// indexMarks is what the marker holds. Without it nothing in a folder is deleted, and no index is made in it.
const indexMarks = "codetrace index made this folder, and removes what it made there: codetrace index remove\n"

// hasMarker tells whether a folder is one of ours. Nothing here follows a link.
func hasMarker(dir, name, text string) bool {
	return realFolder(dir) && string(plainFile(filepath.Join(dir, name))) == text
}

func ownHome(home string) bool {
	return changesName.MatchString(home) && realFolder(filepath.Dir(home)) && hasMarker(home, indexMarker, indexMarks)
}

// ownFolder makes the folder of an index if there is none, and one in it. It fails where codetrace doesn't write: in a link, or in a
// folder that somebody else made.
func ownFolder(home string, names ...string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(home)), 0o700); err != nil {
		return "", err
	}
	dir := home
	real := func(d string) error {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if !realFolder(d) {
			return fmt.Errorf("%s has to be a folder, and not a link to one, as codetrace index writes there", d)
		}
		return nil
	}
	if err := errors.Join(real(filepath.Dir(home)), real(home)); err != nil {
		return "", err
	}
	if !ownHome(home) {
		if l, err := os.ReadDir(home); err != nil || slices.ContainsFunc(l, func(e fs.DirEntry) bool { return e.Name() != "index.json.lock" }) {
			return "", fmt.Errorf("%s isn't a folder of codetrace index, as it has no file %s with what that writes. Move it away, or name a file in another folder with CODETRACE_CACHE", home, indexMarker)
		}
		if err := os.WriteFile(filepath.Join(home, indexMarker), []byte(indexMarks), 0o600); err != nil {
			return "", err
		}
	}
	for _, n := range names {
		dir = filepath.Join(dir, n)
		if err := real(dir); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// recordingFile is the form that the names of recordings have in an index. Another one could lead anywhere.
var recordingFile = regexp.MustCompile(`^recordings/[A-Za-z0-9._-]+\.json$`)

// hasRecording tells whether the file of a recording is there, in the folder itself.
func hasRecording(home string, r Recording) bool {
	i, err := os.Lstat(filepath.Join(home, filepath.FromSlash(r.File)))
	return err == nil && i.Mode().IsRegular() && recordingFile.MatchString(r.File) && realFolder(filepath.Join(home, "recordings"))
}

// putPage writes a page to a folder that can be the user's.
func putPage(path, page string) error {
	if _, err := os.Lstat(path); err == nil && !ownPage(path) {
		return fmt.Errorf("%s isn't a page that codetrace wrote, so it stays. Name another folder", path)
	}
	return replaceFile(path, page)
}

// drop deletes the file of a recording that isn't in the index any more.
func drop(home string, r Recording) {
	if p := filepath.Join(home, filepath.FromSlash(r.File)); ownHome(home) && hasRecording(home, r) && ownRecording(p) {
		os.Remove(p)
	}
}

const earlierFolder = "earlier"

// earlierFile is where the last recording of a test with a story is once another has taken its place without one. path refit compares both.
func earlierFile(home, test string) string {
	return filepath.Join(home, earlierFolder, fileName(test)+"-"+sumOf([]byte(test))[:8]+".json")
}

// earlier opens it. There is none if it's nil.
func (ix *Index) earlier(test string) (*Trace, error) {
	home, err := indexHome(ix.Dir)
	if err != nil {
		return nil, err
	}
	p := earlierFile(home, test)
	if !ownHome(home) || !realFolder(filepath.Dir(p)) || !ownRecording(p) {
		return nil, nil
	}
	t := &Trace{}
	if err := json.Unmarshal(plainFile(p), t); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if t.Version != version || t.check(nil) != nil {
		return nil, nil // of another version of codetrace, or not as it was written
	}
	return t, nil
}

// setAside keeps a recording whose story is lost with the one that replaces it, but nothing that this one hides. An earlier one with what is
// hidden now goes, too.
func (ix *Index) setAside(home, test string, by Recording, told bool) error {
	i := ix.before(test)
	told = told && (i < 0 || ix.facts(i).look == nil)
	if t, err := ix.earlier(test); told || err != nil || t != nil && by.hidesMore(t.digest()) {
		ix.forgetEarlier(test)
	}
	if told || i < 0 {
		return nil
	}
	old, f := ix.Recordings[i], ix.facts(i)
	if f.look != nil { // its story was written for the one before that, which stays if it's here
		return nil
	}
	if f.err != nil || len(f.steps) == 0 || f.fault != "" || by.hidesMore(old) {
		return nil
	}
	if _, err := ownFolder(home, earlierFolder); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(old.File)))
	if err != nil {
		return err
	}
	return replaceFile(earlierFile(home, test), string(b))
}

// forgetEarlier is for when the recording that is there has a story again.
func (ix *Index) forgetEarlier(test string) {
	home, err := indexHome(ix.Dir)
	if err != nil {
		return
	}
	if p := earlierFile(home, test); ownHome(home) && realFolder(filepath.Dir(p)) && ownRecording(p) {
		os.Remove(p)
	}
}

// removeIndex deletes what codetrace wrote for an index, and tells what else is there.
func removeIndex(home string) (kept []string, err error) {
	if !ownHome(home) {
		return nil, fmt.Errorf("%s isn't a folder that codetrace index made, so nothing there is deleted", home)
	}
	var folder func(rel string)
	folder = func(rel string) {
		es, no := os.ReadDir(filepath.Join(home, rel))
		err = errors.Join(err, no)
		for _, e := range es {
			at := filepath.Join(rel, e.Name())
			path, in := filepath.Join(home, at), filepath.ToSlash(rel)
			ours := false
			switch {
			case e.IsDir():
				if at == "recordings" || at == earlierFolder || at == "behaviour" || at == "pages" || in == "pages" {
					folder(at)
					os.Remove(path) // if nothing is left in it
				}
				if _, no := os.Lstat(path); no == nil {
					if es, _ := os.ReadDir(path); len(es) == 0 || !slices.ContainsFunc(kept, func(k string) bool { return inside(path, k) }) {
						kept = append(kept, path)
					}
				}
				continue
			case at == indexMarker: // the last
				continue
			case in == ".":
				ours = at == "atlas.html" && ownPage(path) || at == "index.json" && ownIndex(path) || at == "index.json.lock"
			case in == "recordings" || in == earlierFolder:
				ours = strings.HasSuffix(at, ".json") && ownRecording(path)
			default:
				ours = strings.HasSuffix(at, ".html") && ownPage(path)
			}
			if ours {
				err = errors.Join(err, os.Remove(path))
			} else {
				kept = append(kept, path)
			}
		}
	}
	folder(".")
	if err == nil && kept == nil { // else the next index can go there
		err = errors.Join(os.Remove(filepath.Join(home, indexMarker)), os.Remove(home))
	}
	return kept, err
}
