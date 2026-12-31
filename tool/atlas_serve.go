package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The atlas in serve:
//
//	KEY/map-ID/                     the map of a project, made from its index and its code as they are now
//	KEY/map-ID/call/RECORDING/CALL  leads to a call in a recording of its index
//
// ID is from the folder's name in the cache, so that it stays the same, and it only leads to an index of the project that serve was
// started in or was given a folder of.

const mapPrefix = "map-"

// indexedProject is one with an index. Its map leads to all that is known of it.
type indexedProject struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Dir        string `json:"dir"`
	Date       string `json:"date"`
	Recordings int    `json:"recordings"`

	home string // of its index
}

// projects are those with an index that lie in the repository in which serve was started, or in a folder that was named. An address
// can only lead to one of these.
func (s *server) projects() []indexedProject {
	out := []indexedProject{}
	home, err := indexHome(s.here)
	if err != nil {
		return out
	}
	all, _ := filepath.Glob(filepath.Join(filepath.Dir(home), "*", "index.json"))
	for _, f := range all {
		home := filepath.Dir(f)
		dir, err := indexDir(f) // which stands at its start. Those of other projects aren't read further
		if err != nil {
			continue
		}
		if own, err := indexHome(dir); err != nil || own != home {
			continue
		}
		if root, err := readable(dir, "", s.here, s.home); err != nil || root != dir {
			continue
		}
		if !slices.ContainsFunc(append([]string{topRepository(s.here)}, s.places...), func(d string) bool {
			d, err := realDir(d)
			return err == nil && inside(d, dir)
		}) {
			continue
		}
		var x struct {
			Module, Date string
			Recordings   []struct{}
		}
		if b, err := os.ReadFile(f); err != nil || json.Unmarshal(b, &x) != nil {
			continue
		}
		out = append(out, indexedProject{ID: sumOf([]byte(dir))[:12], Name: oneLine(cmp.Or(x.Module, filepath.Base(dir))), Dir: dir, Date: x.Date, Recordings: len(x.Recordings), home: home})
	}
	slices.SortFunc(out, func(a, b indexedProject) int { return strings.Compare(a.Dir, b.Dir) })
	return out
}

// showMap answers what is asked below the address of a map.
func (s *server) showMap(w http.ResponseWriter, r *http.Request, id string, rest []string) {
	fail := func(why string) {
		h := w.Header()
		h.Set("Content-Security-Policy", servedCSP+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, s.listPage(why))
	}
	all := s.projects()
	i := slices.IndexFunc(all, func(p indexedProject) bool { return p.ID == id })
	if i < 0 {
		fail("There is no map with this address: its index is gone, or it isn't of the project that serve was started in.")
		return
	}
	m := all[i]
	switch {
	case len(rest) == 1 && rest[0] == "":
		ix, err := openIndex(m.Dir)
		if err != nil {
			fail("The map can't be made: " + err.Error() + ".")
			return
		}
		a := ix.atlas(inDir(ix.Dir))
		href := func(file string) string { return "../" + s.book(file, filepath.Dir(file)).id + "/" }
		a.addPaths(pathsOf(ix.Dir, s.places...), href)
		a.addChanges(changesOf(ix.Dir, s.places...), href)
		page, err := s.mapPage(a, m)
		if err != nil {
			fail("The map can't be made: " + err.Error() + ".")
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", csp+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	case len(rest) == 3 && rest[0] == "call":
		to, err := s.toCall(m, rest[1], rest[2])
		if err != nil {
			fail(err.Error())
			return
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
	default:
		http.NotFound(w, r)
	}
}

func (s *server) mapPage(a *atlas, m indexedProject) (string, error) {
	p, ok := put(viewer, "shelf", map[string]any{"id": mapPrefix + m.ID, "project": m.ID})
	if !ok {
		return "", fmt.Errorf("the built-in viewer is damaged")
	}
	d := here()
	if s.desk != nil {
		d = *s.desk
	}
	return a.page(p, editing(d))
}

// toCall is the address of a call. The name of a recording's file has the hash of what is in it, so a map from before it was recorded
// anew leads to nothing, and never to another call.
func (s *server) toCall(m indexedProject, name, call string) (string, error) {
	gone := fmt.Errorf("The index doesn't have this recording any more. Reload the map.")
	ix, err := loadIndex(m.Dir)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.File == "recordings/"+name+".json" })
	if i < 0 {
		return "", gone
	}
	t, err := ix.trace(i)
	if err != nil {
		return "", err
	}
	n, err := strconv.Atoi(call)
	if err != nil || n < 0 || n >= len(t.Nodes) {
		return "", fmt.Errorf("The recording has no call %s.", oneLine(call))
	}
	c := s.book(filepath.Join(m.home, "recordings", name+".json"), m.home)
	return "/" + s.token + "/" + c.id + "/#at=read." + strconv.Itoa(n), nil
}
