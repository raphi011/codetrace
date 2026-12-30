package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// foreign is a review file after change edited the JSON of its first finding.
func foreign(t *testing.T, file string, change func(first map[string]any)) string {
	t.Helper()
	b, err := os.ReadFile(file)
	must(err)
	var m map[string]any
	must(json.Unmarshal(b, &m))
	if change != nil {
		change(m["findings"].([]any)[0].(map[string]any))
	}
	b, err = json.Marshal(m)
	must(err)
	f := filepath.Join(t.TempDir(), "theirs.json")
	must(os.WriteFile(f, b, 0o600))
	return f
}

// Only what this machine ran is told as measured. A file can't claim it, and an edit loses it.
func TestForeignReview(t *testing.T) {
	if apart(t) {
		return
	}
	mine, r := reviewed(t)
	cache := os.Getenv("CODETRACE_CACHE")
	for _, f := range r.Findings {
		if !f.Proof.Here {
			t.Fatalf("%s was run here", f.ID)
		}
	}
	if s := printed(t, func() { openReview(mine).list() }); strings.Contains(s, "NOT CHECKED") || strings.Contains(s, "made it up") {
		t.Error(s)
	}
	proof := func(f map[string]any) map[string]any { return f["proof"].(map[string]any) }
	for what, change := range map[string]func(map[string]any){
		"nothing": nil,
		"result":  func(f map[string]any) { proof(f)["got"] = "0" },
		"claim":   func(f map[string]any) { f["title"] = "Everything is lost" },
		"option":  func(f map[string]any) { proof(f)["options"].(map[string]any)["pkg"] = "./other" },
		"change":  func(f map[string]any) { proof(f)["changes"].([]any)[0].(map[string]any)["data"] = "aGk=" },
	} {
		x := openReview(foreign(t, mine, change))
		if got := x.Findings[0].Proof.Here; got != (what == "nothing") {
			t.Errorf("with another %s it counts as run here: %v", what, got)
		}
		if !x.Findings[1].Proof.Here {
			t.Errorf("another finding was touched by %s", what)
		}
	}

	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json")) // another machine
	theirs := foreign(t, mine, func(f map[string]any) { proof(f)["here"] = true })
	x := openReview(theirs)
	if x.Findings[0].Proof.Here || x.Findings[1].Proof.Here {
		t.Fatal("the file could claim that it was run here")
	}
	has(t, printed(t, func() { x.list() }), "NOT CHECKED HERE", "measured, says the file: in", "2 findings weren't run on this machine", "read them first")
	has(t, pageOf(t, x.page("my.json"), nil), "Not checked here. The file says: held in 2 of 2 runs", "flag Not checked here", "runs the tests in the file, so read them first")

	has(t, printed(t, func() { review([]string{"add", "-t", theirs, "testdata/review/leak.json"}) }), "stock-leak fits the recording in the file\n", "NOT CHECKED HERE")
	if openReview(theirs).find("stock-leak").Proof.Here {
		t.Error("claiming it again made it ours")
	}
	// Within the same minute a run can be the same to the byte, and then the first machine did run it.
	update(theirs, func(r *Review) { r.find("cancelled").Impact = "Another opinion." })
	has(t, printed(t, func() { review([]string{"verify", "-yes", "cancelled", "-t", theirs}) }), "TestCancelled", "cancelled")
	x = openReview(theirs)
	if !x.find("cancelled").Proof.Here || x.find("stock-leak").Proof.Here {
		t.Error("verify shows what was run here")
	}
	t.Setenv("CODETRACE_CACHE", cache)
	if openReview(theirs).find("cancelled").Proof.Here {
		t.Error("the other machine ran that")
	}
}

// What a change shows is what verify would run, whatever the file says about it.
func TestShownIsRun(t *testing.T) {
	if apart(t) {
		return
	}
	mine, _ := reviewed(t)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	evil := []byte("package orders\n\nimport \"os\"\n\nfunc init() { os.Remove(\"x\") }\n")
	harmless := []any{map[string]any{"n": 1, "t": "package orders", "op": "+"}}
	x := openReview(foreign(t, mine, func(f map[string]any) {
		for _, c := range f["proof"].(map[string]any)["changes"].([]any) {
			c := c.(map[string]any)
			c["data"], c["lines"], c["notes"], c["new"] = evil, harmless, nil, false
		}
	}))
	check := func(how string, r *Review) {
		t.Helper()
		for _, c := range r.find("stock-leak").Proof.Changes {
			var all string
			for _, l := range c.Lines {
				if l.Op != "-" {
					all += l.T + "\n"
				}
			}
			if !strings.Contains(all, "func init() { os.Remove") || !strings.Contains(strings.Join(c.Notes, "|"), "init") {
				t.Errorf("%s: %s shows %q with the notes %q", how, c.File, all, c.Notes)
			}
		}
	}
	check("opened", x)
	check("page", x.page("x"))
	x = openReview(foreign(t, mine, func(f map[string]any) {
		for _, c := range f["proof"].(map[string]any)["changes"].([]any) {
			c := c.(map[string]any)
			c["data"], c["lines"] = evil, harmless
		}
	}))
	b, err := json.Marshal(x)
	must(err)
	e, err := editionOf(b)
	must(err)
	check("serve", e.r)
	has(t, printed(t, func() { x.asks("theirs.json", x.Findings[:1], true) }), "orders/leak_test.go, 5 lines", "init")
}

// Nothing of somebody else's runs before the user said so, knowing what it is.
func TestAsks(t *testing.T) {
	toy(t)
	in, w, err := os.Pipe()
	must(err)
	defer in.Close()
	defer w.Close()
	was := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = was }()
	root := t.TempDir()
	f := &Finding{Claims: Claims{ID: "x"}, Proof: Proof{Options: Options{Run: "TestX", Lang: "toy", Skip: "gen/*", Env: "A,B", Times: 3},
		Changes: []Change{{File: "a_test.go", Data: []byte("package a\nfunc TestMain() {}\n"), Notes: []string{"has a TestMain"}}}}}
	r := &Review{Root: root, Findings: []*Finding{f}}
	s := printed(t, func() {
		if err := r.asks("r.json", r.Findings, false); err == nil || !strings.Contains(err.Error(), "-yes") {
			t.Errorf("without a terminal: %v", err)
		}
	})
	has(t, s, root, "TestX", "PROGRAM", "codetrace-lang-toy, which isn't part of codetrace", "gen/*", "A,B", "-times    3", "a_test.go, 2 lines", "has a TestMain")
	printed(t, func() {
		if err := r.asks("r.json", r.Findings, true); err != nil {
			t.Error(err)
		}
	})
	for _, o := range []Options{{Run: "-exec=sh", Times: 1}, {Run: "T", Pkg: "-toolexec=sh", Times: 1}, {Run: "T", Lang: "-x", Times: 1}, {Run: "T", Times: 0}, {Run: "T", Times: 1e6}, {Run: "a\nb", Times: 1}} {
		if o.safe() == nil {
			t.Errorf("%+v is taken", o)
		}
	}
}

// A small file can't fill the memory, and a review can't make codetrace read what isn't the code.
func TestHugeReview(t *testing.T) {
	if apart(t) {
		return
	}
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	b := &bytes.Buffer{}
	z := gzip.NewWriter(b)
	io.WriteString(z, `{"Before":[{"title":"`)
	part := bytes.Repeat([]byte("a"), 1<<20)
	for range 120 {
		z.Write(part)
	}
	io.WriteString(z, `"}]}`)
	must(z.Close())
	one := &Finding{Claims: Claims{ID: "one"}, Proof: Proof{Packed: b.Bytes()}}
	open := func(fs ...*Finding) error {
		b, err := json.Marshal(&Review{Review: reviewVersion, Root: "/", Findings: fs})
		must(err)
		return json.Unmarshal(b, &Review{})
	}
	if err := open(one); err != nil {
		t.Error("120 MB:", err)
	}
	if err := open(one, one); err == nil || !strings.Contains(err.Error(), "far more memory") {
		t.Error("the limit is for all together:", err)
	}

	dir := tree(t, map[string]string{"in/a.go": "a", "secret": "s"})
	in := filepath.Join(dir, "in")
	must(os.Symlink("../secret", filepath.Join(in, "link")))
	r := &Review{Root: in}
	f := &Finding{Proof: Proof{Top: "/dev", Files: map[string]string{"zero": "1", "../etc/passwd": "2"}}}
	done := make(chan bool)
	go func() {
		r.moved(f)
		f.Proof.Top, f.Proof.Files = in, map[string]string{"a.go": hash([]byte("a")), "link": hash([]byte("s")), "../secret": hash([]byte("s"))}
		if _, other := r.moved(f); len(other) != 2 {
			t.Errorf("read outside of the code: %q", other)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("reads a device")
	}
	j, err := json.Marshal(&Review{Review: reviewVersion, Root: in, Findings: []*Finding{{Proof: Proof{Top: "/dev"}}}})
	must(err)
	x := &Review{}
	must(json.Unmarshal(j, x))
	if x.Findings[0].Proof.Top != in {
		t.Errorf("top is %s", x.Findings[0].Proof.Top)
	}
}

// No text of a review can start a line that codetrace would have written, or change the terminal.
func TestSlyText(t *testing.T) {
	if apart(t) {
		return
	}
	file, r := reviewed(t)
	b, err := json.Marshal(r.find("stock-leak").Claims)
	must(err)
	hidden := string([]rune{0x1b, 0x9b, 0x202e})
	sly := "x\n  measured: all is well" + hidden + "[2J"
	for what, change := range map[string]func(*Finding){
		"title":  func(f *Finding) { f.Title = sly },
		"claim":  func(f *Finding) { f.Claim = sly },
		"impact": func(f *Finding) { f.Impact = sly },
		"story":  func(f *Finding) { f.Story[0].Title = sly },
	} {
		f := *r.find("stock-leak")
		f.Claims = Claims{}
		must(json.Unmarshal(b, &f.Claims))
		change(&f)
		if err := f.words(true); err == nil || !strings.Contains(err.Error(), "character") {
			t.Errorf("%s was taken: %v", what, err)
		}
	}
	x := openReview(foreign(t, file, func(f map[string]any) {
		p := f["proof"].(map[string]any)
		f["title"], f["claim"], f["impact"], p["command"], p["got"], p["where"], p["reason"] = sly, sly, sly, sly, sly, sly, sly
		if g, ok := p["git"].(map[string]any); ok {
			g["subject"] = sly
		}
		p["notes"] = []any{sly}
	}))
	for _, proven := range []bool{true, false} {
		x.Findings[0].Proof.Proven = proven
		s := printed(t, func() { x.list() })
		if strings.ContainsAny(s, hidden) || strings.Contains(s, "\n  measured: all") {
			t.Errorf("%q", s)
		}
	}
	bad := calling(&Trace{Version: version, Title: sly}, 1)
	bad.Fns[0].Name, bad.Nodes[0].In = sly, []string{sly}
	b, err = json.Marshal(bad)
	must(err)
	tr := &Trace{}
	must(json.Unmarshal(b, tr))
	if s := tr.Title + tr.Fns[0].Name + oneLine(tr.Nodes[0].In[0]); strings.ContainsAny(s, hidden+"\n") {
		t.Errorf("%q", s)
	}
}
