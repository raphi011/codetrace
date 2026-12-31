package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Git is the commit that was checked out when the test ran.
type Git struct {
	Commit  string `json:"commit"`
	Branch  string `json:"branch,omitempty"` // none when a commit itself is checked out
	Subject string `json:"subject"`
	Dirty   bool   `json:"dirty,omitempty"` // the traced directory had changes, so the commit alone isn't what ran
}

const gitTime = 30 * time.Second // for one call
const gitMost = 256 << 20        // bytes that one call may print

// Settings that make git start nothing else and ask nobody. A repository's own config can name a program for each.
var quietGit = [][2]string{
	{"core.fsmonitor", "false"}, {"core.hooksPath", os.DevNull}, {"core.pager", "cat"}, {"core.editor", "true"}, {"core.askPass", ""}, {"core.sshCommand", "false"}, {"core.gitProxy", ""},
	{"core.alternateRefsCommand", "true"}, {"credential.helper", ""}, {"interactive.diffFilter", ""}, {"log.showSignature", "false"},
	{"gpg.program", "false"}, {"gpg.openpgp.program", "false"}, {"gpg.x509.program", "false"}, {"gpg.ssh.program", "false"},
}

// ownDiff is git's own diff in the place of an external one, which gets the path, and then a file, a hash and a mode for each side.
const ownDiff = `f() { git diff --no-index --no-ext-diff --no-textconv -- "$2" "$5"; return 0; }; f`

// What the config of a repository calls by a name that .gitattributes gives, as in filter.NAME.clean.
var namedProgram = regexp.MustCompile(`^(filter|diff|merge)\..*\.(clean|smudge|process|required|textconv|command|driver)$|^diff\.external$`)

// These read neither files of the working tree nor changes, so no filter has a part in them.
var plainGit = []string{"config", "ls-files", "rev-parse", "log", "cat-file", "symbolic-ref", "ls-tree", "merge-base", "rev-list"}

// gitEnv is env for a git that looks at the repository in dir, which can be somebody else's. It reads,
// and starts no program that the repository names: no filters, hooks, pagers, monitors or fetches.
// Give it to anything that may call git there. It fails if the config can't be read.
func gitEnv(env []string, dir string) ([]string, error) {
	return safeGit(env, dir, true)
}

func safeGit(env []string, dir string, filters bool) ([]string, error) {
	var out []string
	for _, v := range env {
		k, _, _ := strings.Cut(v, "=")
		switch {
		case !strings.HasPrefix(k, "GIT_"), k == "GIT_CONFIG_GLOBAL", k == "GIT_CONFIG_SYSTEM", k == "GIT_CONFIG_NOSYSTEM", k == "GIT_CEILING_DIRECTORIES", k == "GIT_EXEC_PATH", k == "GIT_DISCOVERY_ACROSS_FILESYSTEM":
			out = append(out, v) // the others could name another repository, or a program
		}
	}
	out = append(out, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "GIT_EDITOR=true", "GIT_NO_REPLACE_OBJECTS=1", "GIT_ASKPASS=true", "SSH_ASKPASS=true")
	set := slices.Clone(quietGit)
	if filters {
		names, err := programsOf(append(slices.Clone(out), settings(set)...), dir, map[string]bool{})
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			v := ""
			switch {
			case strings.HasSuffix(n, ".required"), strings.HasSuffix(n, ".driver"):
				v = "false"
			case strings.HasSuffix(n, ".textconv"): // an empty one would be started, too
				v = "cat"
			case n == "diff.external", strings.HasSuffix(n, ".command"):
				v = ownDiff
			}
			set = append(set, [2]string{n, v})
		}
	}
	return append(out, settings(set)...), nil
}

// settings gives config to git and to every git that it starts, before what a repository says. Unlike -c it takes any name.
func settings(set [][2]string) []string {
	out := []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(set))}
	for i, x := range set {
		out = append(out, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, x[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, x[1]))
	}
	return out
}

// programsOf lists the settings that name programs, in the repository of dir and in the submodules below it.
func programsOf(env []string, dir string, seen map[string]bool) ([]string, error) {
	if seen[dir] || len(seen) > 500 {
		return nil, nil
	}
	seen[dir] = true
	s, err := runGit(env, dir, "config", "-z", "--name-only", "--list")
	if err != nil {
		return nil, fmt.Errorf("git can't read its config in %s: %w", dir, err)
	}
	var out []string
	for _, n := range strings.Split(s, "\x00") {
		if namedProgram.MatchString(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	s, err = runGit(env, dir, "ls-files", "-s", "-z", "--full-name", ":/")
	if err != nil { // no repository, or one without files
		return out, nil
	}
	top, err := runGit(env, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return out, nil
	}
	for _, l := range strings.Split(s, "\x00") {
		if _, name, ok := strings.Cut(l, "\t"); ok && strings.HasPrefix(l, "160000 ") {
			if sub := filepath.Join(strings.TrimRight(top, "\r\n"), filepath.FromSlash(name)); hasGit(sub) {
				more, err := programsOf(env, sub, seen)
				if err != nil {
					return nil, err
				}
				out = append(out, more...)
			}
		}
	}
	return out, nil
}

// gitOut asks git about the repository in dir. All calls of git go through it.
func gitOut(dir string, args ...string) (string, error) {
	env, err := safeGit(os.Environ(), dir, !slices.Contains(plainGit, args[0]))
	if err != nil {
		return "", err
	}
	return runGit(env, dir, args...)
}

func runGit(env []string, dir string, args ...string) (string, error) {
	return feedGit(env, dir, nil, args...)
}

// feedGit is runGit with something to read.
func feedGit(env []string, dir string, in io.Reader, args ...string) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), gitTime)
	defer stop()
	c := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "--no-optional-locks", "-C", dir}, args...)...)
	c.Stdin = in
	c.Env, c.WaitDelay = env, time.Second // or what it started could keep the pipe open
	out := &most{left: gitMost}
	c.Stdout = out
	err := c.Run()
	return out.String(), err
}

// most is a buffer that takes only so much.
type most struct {
	bytes.Buffer
	left int
}

func (m *most) Write(b []byte) (int, error) {
	if m.left -= len(b); m.left < 0 {
		return 0, errors.New("git printed too much")
	}
	return m.Buffer.Write(b)
}

// commit reads the state of a directory's repository and changes nothing in it. Without
// git, a repository or a commit there is none. The files in but, which codetrace writes
// itself, don't count as changes.
func commit(dir string, but ...string) *Git {
	git := func(args ...string) (string, bool) {
		s, err := gitOut(dir, args...)
		return strings.TrimRight(s, "\r\n"), err == nil
	}
	head, ok := git("log", "-1", "--no-show-signature", "--format=%H %s")
	if !ok {
		return nil
	}
	args := []string{"status", "--porcelain", "--untracked-files=normal", "--", "."}
	for _, f := range but {
		if abs, err := filepath.Abs(f); err == nil {
			if d, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
				if rel, err := filepath.Rel(dir, filepath.Join(d, filepath.Base(abs))); err == nil && filepath.IsLocal(rel) {
					args = append(args, ":(exclude,literal)"+filepath.ToSlash(rel))
				}
			}
		}
	}
	changes, ok := git(args...)
	if !ok {
		return nil // half of it could mislead
	}
	g := &Git{Dirty: changes != ""}
	g.Commit, g.Subject, _ = strings.Cut(head, " ")
	g.Branch, _ = git("symbolic-ref", "--short", "-q", "HEAD")
	return g
}

func (g *Git) String() string {
	s := g.Commit[:min(10, len(g.Commit))]
	if g.Branch != "" {
		s += " on " + g.Branch
	}
	s += " (" + g.Subject + ")"
	if g.Dirty {
		s += " with uncommitted changes, so the commit alone isn't what ran"
	}
	return s
}
