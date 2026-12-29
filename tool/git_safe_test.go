package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A repository's own config can name programs. None of them runs, whatever codetrace asks git.
func TestHostileGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	marks := t.TempDir()
	evil := func(name string) string {
		p := filepath.Join(t.TempDir(), name+".sh")
		must(os.WriteFile(p, []byte("#!/bin/sh\ntouch '"+filepath.Join(marks, name)+"'\ncat\n"), 0o700))
		return p
	}
	sub := tree(t, map[string]string{"s.bin": "s", ".gitattributes": "*.bin filter=x=y.z\n"})
	git(t, sub, "init", "-q")
	git(t, sub, "add", ".")
	git(t, sub, "commit", "-qm", "s")
	top := tree(t, map[string]string{"a.bin": "a", "b.txt": "b", ".gitattributes": "*.bin filter=one diff=one\n*.txt filter=two diff=two\n"})
	git(t, top, "init", "-q", "-b", "main")
	git(t, top, "submodule", "--quiet", "add", sub, "sub")
	git(t, top, "add", ".")
	git(t, top, "commit", "-qm", "a")
	for k, v := range map[string]string{"filter.one.clean": "clean", "filter.two.process": "process", "filter.two.required": "", "diff.one.textconv": "textconv", "diff.two.command": "command",
		"diff.external": "external", "core.fsmonitor": "fsmonitor", "core.pager": "pager", "log.showSignature": "", "gpg.program": "gpg", "core.sshCommand": "ssh",
		"remote.origin.url": "/nowhere", "remote.origin.promisor": "", "remote.origin.partialclonefilter": "blob:none", "remote.origin.uploadpack": "uploadpack", "extensions.partialClone": "origin", "protocol.file.allow": "always"} {
		switch {
		case k == "extensions.partialClone" || k == "remote.origin.url" || strings.Contains(k, "clonefilter") || strings.HasPrefix(k, "protocol"):
		case v == "":
			v = "true"
		default:
			v = evil(v)
		}
		git(t, top, "config", k, v)
	}
	git(t, top, "config", "core.repositoryformatversion", "1")
	hooks := filepath.Join(top, ".git/hooks")
	must(os.MkdirAll(hooks, 0o700))
	must(os.Rename(evil("hook"), filepath.Join(hooks, "post-index-change")))
	git(t, filepath.Join(top, "sub"), "config", "filter.x=y.z.clean", evil("submodule"))
	later := time.Now().Add(time.Hour)
	for _, f := range []string{"a.bin", "b.txt", "sub/s.bin"} { // git looks into them again
		must(os.WriteFile(filepath.Join(top, f), []byte("!"), 0o600))
		must(os.Chtimes(filepath.Join(top, f), later, later))
	}
	ran := func() string {
		es, err := os.ReadDir(marks)
		must(err)
		var out []string
		for _, e := range es {
			out = append(out, e.Name())
			os.Remove(filepath.Join(marks, e.Name()))
		}
		return strings.Join(out, " ")
	}
	ran() // what setting it up did
	g := commit(top)
	if s := ran(); s != "" {
		t.Errorf("commit ran %s", s)
	}
	if g == nil || !g.Dirty || g.Subject != "a" {
		t.Errorf("commit: %+v", g)
	}
	if s := strings.Join(status(top, nil), "|"); s != " M a.bin| M b.txt| M sub" {
		t.Errorf("status: %q", s)
	}
	if s := ran(); s != "" {
		t.Errorf("status ran %s", s)
	}
	p := &Proof{Git: g}
	if !p.committed(top, "a.bin", "a") || p.committed(top, "a.bin", "!") {
		t.Error("the committed line isn't found")
	}
	p.Git = &Git{Commit: strings.Repeat("1", 40)}
	if p.committed(top, "a.bin", "a") {
		t.Error("a commit that isn't there has the line")
	}
	if _, _, err := listing(top, top, false); err != nil {
		t.Error(err)
	}
	if s := ran(); s != "" {
		t.Errorf("show or ls-files ran %s", s)
	}
	// An agent with this environment can ask more.
	env, err := gitEnv(append(os.Environ(), "GIT_DIR=/nowhere", "GIT_EXTERNAL_DIFF="+evil("env")), top)
	must(err)
	for _, args := range [][]string{{"diff"}, {"diff", "HEAD"}, {"show", "HEAD"}, {"log", "-p"}, {"status"}, {"show", "HEAD:a.bin"}, {"add", "-n", "."}, {"blame", "a.bin"}} {
		c := exec.Command("git", append([]string{"-C", top}, args...)...)
		c.Env = env
		if b, err := c.CombinedOutput(); err != nil {
			t.Errorf("git %v: %v\n%s", args, err, b)
		}
		if s := ran(); s != "" {
			t.Errorf("git %v ran %s", args, s)
		}
	}
}
