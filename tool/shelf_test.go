package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shelfOf is a server for a folder with recordings, below which agents may read.
func shelfOf(t *testing.T) (s *server, dir string, get func(path string) (int, string)) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(err)
	s = newServer("codetrace", map[string]string{"claude": "/bin/false"})
	s.here, s.places, s.work = dir, []string{dir}, t.TempDir()
	h := httptest.NewServer(s)
	t.Cleanup(h.Close)
	s.host = strings.TrimPrefix(h.URL, "http://")
	return s, dir, func(path string) (int, string) {
		r, err := http.Get(h.URL + "/" + s.token + "/" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
}

func store(t *testing.T, path string, v any) {
	t.Helper()
	must(os.MkdirAll(filepath.Dir(path), 0o700))
	b, ok := v.(string)
	if !ok {
		b = jsonText(v)
	}
	must(os.WriteFile(path, []byte(b), 0o600))
}

func TestShelf(t *testing.T) {
	s, dir, get := shelfOf(t)
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	made := func(title, root, date string) *Trace {
		return calling(&Trace{Version: version, Title: title, Root: root, Date: date, Command: "go test -run TestA ./api", Lang: Lang{Name: "Go"},
			Git: &Git{Commit: "abcdef123", Branch: "main", Dirty: true}, Files: map[string]string{"a.go": "one \"two\"\n", "b.go": "was"},
			Notes: Notes{Story: []Step{{Title: "]}\\\""}, {Title: "b"}}}}, 3)
	}
	store(t, at("a.go"), "one \"two\"\n")
	store(t, at("b.go"), "is")
	other := t.TempDir()
	store(t, at("same.json"), made("Same", dir, "2026-01-02 10:00"))
	store(t, at("deep/er/any-name.json"), made("Same", dir, "2026-01-03 10:00"))
	store(t, at("strange.json"), made("Strange", other, "2026-01-01 10:00"))
	store(t, at("package.json"), `{"name":"x","version":"3"}`)
	store(t, at("map.json"), `{"version":3,"file":"x","title":"x"}`)
	store(t, at("list.json"), "[1,2]")
	store(t, at("empty.json"), "")
	for _, d := range []string{"node_modules", ".git", "vendor", "build", "1/2/3/4/5"} {
		store(t, at(d+"/trace.json"), made("Hidden", dir, ""))
	}
	store(t, filepath.Join(other, "out.json"), made("Outside", dir, ""))
	if os.Symlink(filepath.Join(other, "out.json"), at("link.json")) != nil || os.Symlink(other, at("linked")) != nil {
		t.Skip("no links")
	}
	old := made("Old; $(touch x)", dir, "2025-01-01 10:00")
	old.Version, old.Command = 2, "go test -run TestA$(id)|'x' ./api"
	store(t, at("old.json"), old)
	whole := jsonText(made("Half", dir, ""))
	store(t, at("half.json"), whole[:len(whole)-40])
	store(t, at("none.json"), &Trace{Version: version, Title: "None"})
	store(t, at("review.json"), &Review{Review: reviewVersion, Title: "R", Root: dir, Findings: []*Finding{
		{Claims: Claims{ID: "a", Severity: "high"}, Proof: Proof{Proven: true, Adapter: "go, built in", Git: &Git{Commit: "abc"}, Packed: []byte("x")}},
		{Claims: Claims{ID: "b", Severity: "high"}}, {Claims: Claims{ID: "c", Severity: "low"}}}})
	store(t, at("oldreview.json"), `{"review":1,"title":"Old review","root":"/x","findings":[]}`)

	by := map[string]card{}
	l := s.list()
	for _, c := range l.Cards {
		by[c.Name] = c
	}
	if len(l.Cards) != 8 || l.Cut {
		t.Errorf("%d are listed, cut %v: %s", len(l.Cards), l.Cut, jsonText(l.Cards))
	}
	a, b := by["same.json"], by["deep/er/any-name.json"]
	if a.Title != "Same" || b.Title != "Same" || a.ID == b.ID || a.Kind != "trace" || a.Calls != 3 || a.Steps != 2 || a.Changed != 1 || a.Lang != "Go" || a.Git == nil || !a.Git.Dirty || a.Closed+a.Bad != "" {
		t.Errorf("%+v", a)
	}
	if r := by["review.json"]; r.Kind != "review" || r.Findings["high"] != 2 || r.Findings["low"] != 1 || r.Proven != 1 || r.Lang != "Go" || r.Git == nil || r.Bad != "" {
		t.Errorf("%+v", r)
	}
	pos := func(name string) int {
		for i, c := range l.Cards {
			if c.Name == name {
				return i
			}
		}
		return -1
	}
	if pos("deep/er/any-name.json") > pos("same.json") || pos("same.json") > pos("strange.json") {
		t.Error("the newest isn't first")
	}
	if c := by["old.json"]; !strings.Contains(c.Bad, "another version") || c.Do != `codetrace record -run 'TestA$(id)|'\''x'\''' -pkg ./api -o old.json` {
		t.Errorf("%q: %s", c.Bad, c.Do)
	}
	if c := by["half.json"]; c.Bad == "" || c.Title != "Half" || by["none.json"].Bad == "" || by["oldreview.json"].Bad == "" {
		t.Errorf("%+v", c)
	}

	// The page of one that agents may not read says why, and has nothing for asking or editing.
	code, page := get(by["strange.json"].ID + "/")
	if c := by["strange.json"]; !strings.Contains(c.Closed, "isn't the project") || c.Changed != -1 || code != 200 || !strings.Contains(page, `id="chat">null<`) || !strings.Contains(page, `id="editors">null<`) || !strings.Contains(page, "isn't the project") || strings.Contains(page, s.token) {
		t.Errorf("%d, %+v", code, c)
	}
	post := func(path, body string) (int, string) {
		q, _ := http.NewRequest("POST", "http://"+s.host+path, strings.NewReader(body))
		q.Header.Set("Origin", "http://"+s.host)
		q.Header.Set("X-Codetrace", s.token)
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	strange := s.find(by["strange.json"].ID)
	ask := func(hash, more string) string {
		return `{"agent":"claude","text":"x","editor":"vim","file":"a.go","line":1,"col":1` + more + `,"trace":"` + hash + `"}`
	}
	for _, p := range []string{"/ask/" + strange.id, "/edit/" + strange.id} {
		if code, say := post(p, ask(strange.now().hash, "")); code != 403 || !strings.Contains(say, "isn't the project") {
			t.Errorf("%s: %d %s", p, code, say)
		}
	}
	// A page can't ask about another file than its own, nor name one by its path.
	hash := func(id string) string {
		if _, err := s.find(id).page(); err != nil {
			t.Fatal(err)
		}
		return s.find(id).now().hash
	}
	for _, p := range []string{"/ask/" + b.ID, "/ask/" + strange.id + "x", "/ask/", "/ask/..%2Fsame.json"} {
		if code, _ := post(p, ask(hash(a.ID), "")); code < 400 {
			t.Errorf("%s: %d", p, code)
		}
	}
	s.find(a.ID).sessions["s-1"] = "claude"
	if code, say := post("/ask/"+b.ID, ask(hash(b.ID), `,"session":"s-1"`)); code != 400 || !strings.Contains(say, "conversation") {
		t.Errorf("a conversation went to another recording: %d %s", code, say)
	}
	for _, id := range []string{a.ID, b.ID} {
		get(id + "/")
	}
	if len(s.recent) > maxOpen || strange.now().hash != "" {
		t.Error("all recordings stay in memory")
	}
	// It was let go of, and is read again.
	if code, page := get(strange.id + "/"); code != 200 || !strings.Contains(page, "Strange") {
		t.Error("the second time:", code)
	}

	// The list follows the folder.
	store(t, at("new.json"), made("New", dir, ""))
	must(os.Remove(at("same.json")))
	must(os.Remove(at("old.json")))
	must(os.Remove(at("deep/er/any-name.json")))
	must(os.Symlink(filepath.Join(other, "out.json"), at("deep/er/any-name.json")))
	store(t, at("strange.json"), made("Not strange", dir, ""))
	var now shelf
	if _, b := get("list"); json.Unmarshal([]byte(b), &now) != nil || !strings.Contains(b, `"New"`) || strings.Contains(b, `"Same"`) || strings.Contains(b, "Outside") {
		t.Error(b)
	}
	s.keep(strange)
	for _, id := range []string{a.ID, b.ID} { // one is gone, the other a link out of the folder
		s.find(id).drop()
		if code, page := get(id + "/"); code != 404 || !strings.Contains(page, "It can't be opened") || strings.Contains(page, `"title":"Outside"`) {
			t.Errorf("%s: %d", id, code)
		}
	}
	if code, page := get(strange.id + "/"); code != 200 || !strings.Contains(page, `id="chat">{"agents"`) {
		t.Error("it was recorded again here:", code)
	}
	if code, _ := get("nothing/"); code != 404 {
		t.Error(code)
	}
}

// With no time left the list says that there is more, and forgets nothing.
func TestShelfLate(t *testing.T) {
	s, dir, _ := shelfOf(t)
	store(t, filepath.Join(dir, "big.json"), &Trace{Version: version, Title: "Big", Root: dir, Nodes: make([]Node, 60000)})
	c := s.book(filepath.Join(dir, "big.json"), dir)
	over, stop := context.WithCancel(context.Background())
	stop()
	if got, err := s.glance(over, c); err != errLate || got != nil {
		t.Errorf("%v, %v", got, err)
	}
	all := func() shelf { // however long the machine takes
		for {
			if l := s.list(); !l.Cut {
				return l
			}
		}
	}
	if l := all(); len(l.Cards) != 1 || l.Cards[0].Calls != 60000 {
		t.Errorf("%+v", l)
	}

	// What takes longer than the list may is read on, not anew.
	st, err := os.Stat(c.path)
	must(err)
	r := &reading{glanced: glanced{size: st.Size(), mod: st.ModTime()}, stop: func() {}, done: make(chan struct{})}
	clear(s.known)
	s.reads[c.key] = r
	if _, err := s.look(c, r.size, r.mod, time.Now()); err != errLate || s.reads[c.key] != r {
		t.Error("it was given up:", err)
	}
	r.card = &card{Kind: "trace", Title: "Read on", Calls: 1}
	close(r.done)
	if l := all(); len(l.Cards) != 1 || l.Cards[0].Title != "Read on" || len(s.reads) > 0 {
		t.Errorf("%+v", l)
	}

	// Unless the file is another one by now.
	stopped := false
	s.reads[c.key] = &reading{glanced: glanced{size: 1}, stop: func() { stopped = true }, done: make(chan struct{})}
	clear(s.known)
	if l := all(); len(l.Cards) != 1 || l.Cards[0].Calls != 60000 || !stopped {
		t.Errorf("%+v", l)
	}
}

// What the start page says of each, and what its filter finds.
func TestShelfPage(t *testing.T) {
	s, dir, _ := shelfOf(t)
	store(t, filepath.Join(dir, "a.json"), &Trace{Version: version, Title: "Pay " + string(rune(0x202e)) + " it", Root: dir, Date: "2026-01-02 10:00", Git: &Git{Commit: "abcdef123", Branch: "dev"}, Nodes: make([]Node, 1)})
	store(t, filepath.Join(dir, "b.json"), &Trace{Version: version, Title: "Ship", Root: dir, Date: "2026-01-01 10:00", Nodes: make([]Node, 3), Notes: Notes{Story: make([]Step, 1)}})
	store(t, filepath.Join(dir, "c.json"), &Review{Review: reviewVersion, Title: "All", Root: dir, Findings: []*Finding{{Claims: Claims{Severity: "low"}, Proof: Proof{Proven: true}}, {Claims: Claims{Severity: "high"}}}})
	has(t, pageOf(t, map[string]any{"list": s.list()}, nil, "shelf"), `
Review All: 2 findings (1 high, 1 low), 1 proven, says the file
Recording Pay [U+202E] it: 1 call
Story Ship: 1 step, 3 calls
`, "\"pay DEV\" finds a.json\n", "\"b.json\" finds b.json\n", "\"nothing\" finds \n", "\"review\" finds c.json\n")
}
