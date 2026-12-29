//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
)

// within5 fails a test that would wait forever.
func within5(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan bool)
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what, "takes forever")
	}
}

// The files of a trace can be made up: a pipe, a device, or one of somebody else.
func TestEditingHostile(t *testing.T) {
	top := t.TempDir()
	root := filepath.Join(top, "root")
	must(os.Mkdir(root, 0o700))
	must(os.WriteFile(filepath.Join(top, "secret"), []byte("secret"), 0o600))
	must(os.WriteFile(filepath.Join(root, "new.go"), []byte("something else"), 0o600))
	must(os.WriteFile(filepath.Join(root, "same.go"), []byte("same"), 0o600))
	must(os.Symlink("../secret", filepath.Join(root, "link")))
	must(syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))
	m, ran := desk("linux", "code")
	tr := &Trace{Root: root, Files: map[string]string{"../secret": "secret", "link": "secret", "new.go": "was", "same.go": "same"}}
	e := editing(m, tr)
	if len(e.Files) != 2 || e.Files["same.go"] != fileMark([]byte("same")) || e.Files["new.go"] != "changed" {
		t.Errorf("the page gets %v", e.Files)
	}
	for _, f := range []string{"link", "../secret"} {
		if err := m.openIn(tr, "code", f, 1, 1, true); err == nil || *ran != nil {
			t.Errorf("%s was opened: %v", f, *ran)
			*ran = nil
		}
	}
	tr.Files = map[string]string{"pipe": "x"}
	within5(t, "a pipe", func() {
		if e := editing(m, tr); len(e.Files) != 0 {
			t.Error(e.Files)
		}
		if err := m.openIn(tr, "code", "pipe", 1, 1, true); err == nil {
			t.Error("a pipe was opened")
		}
	})
	within5(t, "a device", func() {
		dev := &Trace{Root: "/dev", Files: map[string]string{"zero": "x", "../dev/zero": "x"}}
		if e := editing(m, dev); len(e.Files) != 0 {
			t.Error(e.Files)
		}
		if err := m.openIn(dev, "code", "zero", 1, 1, true); err == nil {
			t.Error("a device was opened")
		}
	})
}

// What git keeps for itself stays closed, also behind a link that the repository brings along.
func TestFolderGit(t *testing.T) {
	top := t.TempDir()
	must(os.MkdirAll(filepath.Join(top, ".git", "x"), 0o700))
	must(os.Mkdir(filepath.Join(top, "sub"), 0o700))
	must(os.WriteFile(filepath.Join(top, ".git", "config"), []byte("password one\n"), 0o600))
	must(os.WriteFile(filepath.Join(top, "sub", "a.go"), []byte("one\n"), 0o600))
	for name, to := range map[string]string{"settings.txt": ".git/config", "g": ".git", "sub/up": "../g/config", "deep": "g/x/../config", "ok": "sub/a.go", "loop": "loop"} {
		must(os.Symlink(to, filepath.Join(top, filepath.FromSlash(name))))
	}
	must(syscall.Mkfifo(filepath.Join(top, "pipe"), 0o600))
	r, err := os.OpenRoot(top)
	must(err)
	defer r.Close()
	f := &folder{r}
	for _, p := range []string{"settings.txt", "g/config", "sub/up", "deep", "g/x/../config", "g", "loop", "pipe"} {
		within5(t, p, func() {
			if s, err := f.read(p, 0, 0); err == nil {
				t.Errorf("read %s: %q", p, s)
			}
			if s, err := f.grep("one", p, ""); err == nil && !strings.HasPrefix(s, "Nothing") {
				t.Errorf("grep %s: %q", p, s)
			}
			if s, err := f.list(p); err == nil {
				t.Errorf("list %s: %q", p, s)
			}
		})
	}
	if s, err := f.read("ok", 0, 0); err != nil || s != "1\tone\n" {
		t.Errorf("a link inside: %q, %v", s, err)
	}
}

// One long line or a costly pattern doesn't hold up a search.
func TestFolderSlow(t *testing.T) {
	top := t.TempDir()
	must(os.WriteFile(filepath.Join(top, "a.js"), []byte("start "+strings.Repeat("x", maxFile-100)+"\nstart\n"), 0o600))
	r, err := os.OpenRoot(top)
	must(err)
	defer r.Close()
	f, from := &folder{r}, time.Now()
	s, err := f.grep("(x+x+x+x+x+x+){20}y|^start", "", "")
	if d := time.Since(from); err != nil || d > 3*time.Second || strings.Count(s, "a.js:") != 2 || !strings.Contains(s, "long lines") {
		t.Errorf("%v: %.200q, %v", d, s, err)
	}
	from = time.Now()
	if s, err := f.grep("(x+x+x+x+x+x+){20}y", "", ""); err != nil || !strings.HasPrefix(s, "Nothing") || !strings.Contains(s, "long lines") || time.Since(from) > 3*time.Second {
		t.Errorf("%v: %.200q, %v", time.Since(from), s, err)
	}
	for _, p := range []string{strings.Repeat("a", 5000), strings.Repeat(".{900}", 20)} {
		if _, err := f.grep(p, "", ""); err == nil {
			t.Errorf("%.20s… is searched for", p)
		}
	}
}

// An agent asks git for the state itself. Nothing that the repository names runs then.
func TestChatGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	c, s, dir := fakeChat(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	mark := filepath.Join(dir, "mark")
	must(os.WriteFile(filepath.Join(c.root, "a.bin"), []byte("a"), 0o600))
	must(os.WriteFile(filepath.Join(c.root, ".gitattributes"), []byte("*.bin filter=x\n"), 0o600))
	git(t, c.root, "init", "-q")
	git(t, c.root, "add", ".")
	git(t, c.root, "commit", "-qm", "a")
	git(t, c.root, "config", "filter.x.clean", "touch '"+mark+"'; cat")
	later := time.Now().Add(time.Hour)
	must(os.WriteFile(filepath.Join(c.root, "a.bin"), []byte("b"), 0o600))
	must(os.Chtimes(filepath.Join(c.root, "a.bin"), later, later))
	got := answers(t, c, s, map[string]any{"agent": "claude", "text": "git"})
	if _, err := os.Stat(mark); err == nil || !slices.Contains(got, answer{"text", " M a.bin\n<nil>"}) {
		t.Errorf("the filter ran: %v, %v", err == nil, got)
	}
}

func TestClaudeGit(t *testing.T) {
	args, _ := claude{}.command(asking{session: "s"})
	i := slices.Index(args, "--disallowedTools")
	if i < 0 || args[i+1] != "Read(**/.git),Read(**/.git/**)" || args[len(args)-2] != "--resume" {
		t.Error(args)
	}
}

// The page limits what it sends, and the server doesn't count on that.
func TestChatRoom(t *testing.T) {
	c, s, dir := fakeChat(t)
	type m = map[string]any
	big := strings.Repeat("é", maxContext-1000)
	got := answers(t, c, s, m{"agent": "claude", "text": "why?", "context": []m{{"name": "first", "text": big}, {"name": "second", "text": strings.Repeat("b", 5000)}, {"name": "third", "text": "zzz"}}})
	g := given(t, dir)
	if !slices.Contains(got, answer{"cut", "second, third"}) || got[len(got)-1].K != "done" {
		t.Error("what was cut isn't told:", got)
	}
	if !strings.Contains(g.Stdin, big) || strings.Contains(g.Stdin, strings.Repeat("b", 1001)) || strings.Contains(g.Stdin, "zzz") || !strings.Contains(g.Stdin, "\n(cut, there is more)") || !strings.Contains(g.Stdin, "third\n\n(not sent") || !strings.HasSuffix(g.Stdin, "The question:\nwhy?") {
		t.Errorf("%d bytes are sent, ending in %q", len(g.Stdin), g.Stdin[max(0, len(g.Stdin)-1500):])
	}
	many := []m{}
	for range 500 {
		many = append(many, m{"name": strings.Repeat("n", 1000), "text": "x"})
	}
	answers(t, c, s, m{"agent": "claude", "text": "why?", "context": many})
	if g := given(t, dir); len(g.Stdin) > maxContext+20000 {
		t.Errorf("names take %d", len(g.Stdin))
	}
	if got := answers(t, c, s, m{"agent": "claude", "text": strings.Repeat("x", maxQuestion+1)}); got[0].K != "refused" {
		t.Error("a very long question is sent")
	}
}

// A file can't write to the terminal of the one who starts serve.
func TestServeSays(t *testing.T) {
	_, _, dir := fakeChat(t)
	self, _ := os.Executable()
	for name, tr := range map[string]any{
		"root":   calling(&Trace{Version: version, Title: "x", Root: "/x\x1b]0;evil\x07\xc2\x9b31m"}, 1),
		"review": &Review{Review: reviewVersion, Title: "x", Root: dir, Findings: []*Finding{{Claims: Claims{ID: "a\x1b[2Jb"}, Proof: Proof{Packed: []byte("x")}}}},
	} {
		f := filepath.Join(t.TempDir(), "t.json")
		must(os.WriteFile(f, []byte(jsonText(tr)), 0o600))
		b, err := exec.Command(self, "serve", "-no-open", "-t", f).CombinedOutput()
		if err == nil || !strings.Contains(string(b), "codetrace: ") || strings.ContainsFunc(string(b), func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
			t.Errorf("%s: %v, %q", name, err, b)
		}
	}
}
