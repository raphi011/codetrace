package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The page of a function: written as a file, or shown by serve. There its address is behaviour/PROJECT/?fn=KEY below the server's key,
// with the key of the function from ix.keys(), and without one it is the list of all functions.

// behaviourPage is the viewer with what is to be shown of functions.
func behaviourPage(data map[string]any, title string) (string, error) {
	p, ok := put(viewer, "behaviour", data)
	if !ok {
		return "", errors.New("the built-in viewer is damaged")
	}
	return pageFrom(p, title, nil, nil)
}

// webPath is a path as a relative link.
func webPath(p string) string {
	l := strings.Split(filepath.ToSlash(p), "/")
	for i := range l {
		l[i] = url.PathEscape(l[i])
	}
	return strings.Join(l, "/")
}

// pageMark is what the address of a page has of its recording, so that an old link isn't taken for a place in a new one. It is mark in
// viewer/src/lib/address.ts.
func pageMark(t *Trace) string {
	h := uint32(0x811c9dc5)
	add := func(s string) {
		for _, c := range utf16.Encode([]rune(s)) {
			h = (h ^ uint32(c)) * 0x01000193
		}
	}
	files := []string{}
	for f := range t.Files {
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b string) int { return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b))) })
	for _, f := range files {
		add(f + "\n" + strconv.Itoa(strings.Count(t.Files[f], "\n")+1))
	}
	for _, f := range t.Fns {
		add(fmt.Sprintf("%s.%s:%d", f.Pkg, f.Name, f.Line))
	}
	for _, n := range t.Nodes {
		add(fmt.Sprintf("%d,%d,%d;", n.Fn, n.Up, n.Line))
	}
	add(strconv.Itoa(len(t.Defs)))
	return strconv.FormatUint(uint64(h), 36)
}

// indexedProject is a project with an index that serve may show.
type indexedProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	dir  string
}

// projects are those with an index that lie in the project in which serve was started, as for what agents may read. The id means
// something only for this folder, so an address can't name another one.
func (s *server) projects() (out []indexedProject) {
	home, err := indexHome(s.here)
	if err != nil {
		return nil
	}
	all, _ := filepath.Glob(filepath.Join(filepath.Dir(home), "*", "index.json"))
	for _, p := range all {
		dir, err := indexDir(p)
		if err != nil {
			continue
		}
		if own, err := indexHome(dir); err != nil || own != filepath.Dir(p) {
			continue
		}
		if root, err := readable("", dir, s.here, s.home); err != nil || root != dir {
			continue
		}
		name := filepath.Base(dir)
		if rel, err := filepath.Rel(topRepository(s.here), dir); err == nil && rel != "." {
			name = filepath.ToSlash(rel)
		}
		out = append(out, indexedProject{sumOf([]byte(dir))[:12], oneLine(name), dir})
	}
	slices.SortFunc(out, func(a, b indexedProject) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// indexDir reads of which folder an index is. That comes right after its version.
func indexDir(path string) (dir string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<16))
	for _, want := range []any{json.Delim('{'), "index", float64(indexVersion), "dir"} {
		if t, err := d.Token(); err != nil || t != want {
			return "", errors.New("this is no index")
		}
	}
	return dir, d.Decode(&dir)
}

// listedFn is a function in the list.
type listedFn struct {
	Name    string `json:"name"`
	Key     string `json:"key"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	State   string `json:"state"`
	Tests   int    `json:"tests"`
	Calls   int    `json:"calls"` // in recordings of the function as it is now
	Counted int    `json:"counted"`
	Old     int    `json:"old"` // calls in others
}

func (ix *Index) listFns() []listedFn {
	keys := ix.keys()
	out := make([]listedFn, len(ix.Fns))
	for i, f := range ix.Fns {
		r := ix.reach(i)
		x := listedFn{Name: oneLine(ix.fname(i)), Key: keys[i], File: oneLine(f.File), Line: f.Line, State: r.State}
		for _, h := range r.Hits {
			if !h.Old && h.Test >= 0 {
				x.Tests++
			}
		}
		for _, s := range ix.recordingsOf(i) {
			if s.Old || ix.Recordings[s.Recording].Since.With {
				x.Old += s.Calls + s.Counted
			} else {
				x.Calls, x.Counted = x.Calls+s.Calls, x.Counted+s.Counted
			}
		}
		out[i] = x
	}
	slices.SortStableFunc(out, func(a, b listedFn) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	return out
}

// behaviour answers with the page of a function, or with the list of all.
func (s *server) behaviour(w http.ResponseWriter, r *http.Request, project string) {
	data, title := map[string]any{"served": true}, "Functions"
	fail := func(say string) {
		w.WriteHeader(http.StatusNotFound)
		data["note"] = oneLine(strings.ToUpper(say[:1]) + say[1:] + ".")
	}
	h := w.Header()
	h.Set("Content-Security-Policy", csp+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Content-Type", "text/html; charset=utf-8")
	if err := s.behaviourOf(data, &title, project, r.URL.Query().Get("fn")); err != nil {
		fail(err.Error())
	}
	p, err := behaviourPage(data, title)
	if err != nil {
		p = err.Error()
	}
	io.WriteString(w, p)
}

func (s *server) behaviourOf(data map[string]any, title *string, project, key string) error {
	all := s.projects()
	i := slices.IndexFunc(all, func(p indexedProject) bool { return p.ID == project })
	if i < 0 {
		return errors.New("there is no index of such a project here. codetrace index makes one")
	}
	data["project"] = all[i].Name
	s.behaving.Lock() // it can start the language's tools and needs memory for the recordings
	defer s.behaving.Unlock()
	ix, err := openIndex(all[i].dir)
	if err != nil {
		return fmt.Errorf("the index can't be read: %w", err)
	}
	data["lang"] = ix.Lang
	if key == "" {
		data["fns"] = ix.listFns()
		return nil
	}
	fn := slices.Index(ix.keys(), key)
	if fn < 0 {
		data["fns"] = ix.listFns()
		return errors.New("the index has no such function any more. These are all that it has")
	}
	home, err := indexHome(ix.Dir)
	if err != nil {
		return err
	}
	b := ix.observe(fn)
	for i := range b.Recordings {
		r := &b.Recordings[i]
		r.Href = "../../" + s.book(r.File, filepath.Join(home, "recordings")).id + "/"
	}
	data["fn"], *title = b, b.Name
	return nil
}
