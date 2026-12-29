package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A proof runs in copies of the code. What git ignores is build output and secrets for the
// most part, so it stays behind, and no link in a copy leads out of it.

const copyLimit = 1 << 30
const changeLimit = 8 << 20 // of the files of -add or -fix, which the review keeps

// snapshot is the code as it was when a proof began. Every recording gets a fresh copy of it.
type snapshot struct {
	top  string // the directory that is copied
	root string // the module in it
	rel  string // the way from top to root
	base string // the first copy. No test runs in it

	files map[string]string // what was copied, from top and with slashes, and its hash
	links map[string]string // links inside, and where they lead in the copy
	left  []string          // links that stayed behind, since they lead elsewhere
	notes []string
}

// entry is a file to copy, and its place in the copy.
type entry struct{ from, to string }

func hasGit(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// inside tells whether a path is dir or below it. Neither may have links in it.
func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

// topOf finds what to copy: what the user named, else the git repository, else the module alone.
func topOf(root, only string) (string, error) {
	if only != "" {
		top, err := filepath.EvalSymlinks(absolute(only))
		if err != nil {
			return "", err
		}
		if !inside(top, root) {
			return "", fmt.Errorf("-copy must have the reviewed module in it: %s", root)
		}
		return top, nil
	}
	s, err := gitOut(root, "rev-parse", "--show-toplevel")
	if err != nil {
		for d := root; ; d = filepath.Dir(d) {
			if hasGit(d) {
				return "", fmt.Errorf("git can't read the repository %s, so what it ignores isn't known. Name what to copy with -copy, all of it is taken then", d)
			}
			if d == filepath.Dir(d) {
				return root, nil
			}
		}
	}
	return filepath.EvalSymlinks(filepath.FromSlash(strings.TrimRight(s, "\r\n")))
}

func absolute(p string) string {
	p, err := filepath.Abs(p)
	must(err)
	return p
}

// built tells whether a directory is where Maven or Gradle put what they make. Without git nothing else says so.
func built(p string) bool {
	switch d := filepath.Dir(p); filepath.Base(p) {
	case "target":
		return exists(d, "pom.xml")
	case "build", ".gradle", ".kotlin":
		return exists(d, "build.gradle.kts", "build.gradle", "settings.gradle.kts", "settings.gradle")
	}
	return false
}

// listing names the files below top: those that git knows or would add, also in submodules, or
// all where there is no git. Other repositories inside, such as worktrees, are left out, unless
// the module is in them, or top isn't in git and all of it was asked for. A module that git
// ignores is listed alone.
func listing(top, root string, all bool) (_ string, paths []string, err error) {
	var repo, tree func(dir string) error
	repo = func(dir string) error {
		s, err := gitOut(dir, "ls-files", "-z", "-co", "--exclude-standard")
		if err != nil {
			return fmt.Errorf("git ls-files in %s: %w", dir, err)
		}
		for _, l := range strings.Split(strings.TrimSuffix(s, "\x00"), "\x00") {
			p := filepath.Join(dir, filepath.FromSlash(l))
			i, err := os.Lstat(p)
			switch {
			case l == "" || err != nil: // deleted, but not in git yet
			case !i.IsDir():
				paths = append(paths, p)
			case strings.HasSuffix(l, "/") && !inside(p, root): // a repository that git doesn't know
			case hasGit(p):
				if err := repo(p); err != nil {
					return err
				}
			}
		}
		return nil
	}
	tree = func(dir string) error {
		return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case !d.IsDir():
				if d.Name() != ".git" {
					paths = append(paths, p)
				}
			case d.Name() == ".git" || d.Name() == "node_modules" || p != dir && built(p):
				return filepath.SkipDir
			case p != dir && hasGit(p):
				if all || inside(p, root) {
					if err := repo(p); err != nil {
						return err
					}
				}
				return filepath.SkipDir
			}
			return nil
		})
	}
	if _, err := gitOut(top, "rev-parse", "--show-toplevel"); err == nil {
		if err := repo(top); err != nil {
			return "", nil, err
		}
		if slices.ContainsFunc(paths, func(p string) bool { return inside(root, p) }) {
			return top, paths, nil
		}
		if paths = nil; !all {
			top = root
		}
	}
	err = tree(top)
	return top, paths, err
}

// takeSnapshot copies the code once. The files in but are codetrace's own.
func takeSnapshot(root, only, with string, but ...string) (*snapshot, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	top, err := topOf(root, only)
	if err != nil {
		return nil, err
	}
	whole := top
	top, paths, err := listing(top, root, only != "")
	if err != nil {
		return nil, err
	}
	s := &snapshot{top: top, root: root, files: map[string]string{}, links: map[string]string{}}
	if s.rel, err = filepath.Rel(top, root); err != nil {
		return nil, err
	}
	if top != whole {
		s.notes = append(s.notes, "git ignores the module, so all that is in it was copied, and nothing else. -copy PARENT copies more")
	} else if only == "" && !hasGit(top) {
		s.notes = append(s.notes, "the module isn't in git, so all that is in it was copied, and nothing else. -copy PARENT copies more")
	}
	var list []entry
	for _, p := range paths {
		if !slices.ContainsFunc(but, func(b string) bool { return b == p }) {
			list = append(list, entry{p, p})
		}
	}
	for _, w := range strings.Split(with, ",") {
		if w == "" {
			continue
		}
		p := filepath.Join(root, w)
		if _, err := os.Lstat(p); err != nil || !inside(top, p) || filepath.IsAbs(w) {
			return nil, fmt.Errorf("-with: %s isn't in %s", w, top)
		}
		from, err := filepath.EvalSymlinks(p) // also what a link leads to: it was asked for
		if err != nil {
			return nil, fmt.Errorf("-with: %w", err)
		}
		n, size := 0, int64(0)
		if err := filepath.WalkDir(from, func(x string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if i, err := d.Info(); err == nil {
				size += i.Size()
			}
			if n++; n > 200_000 || size > copyLimit {
				return fmt.Errorf("-with: %s is too large to copy", w)
			}
			r, err := filepath.Rel(from, x)
			list = append(list, entry{x, filepath.Join(p, r)})
			return err
		}); err != nil {
			return nil, err
		}
	}
	return s, s.fill(list)
}

// fill copies the files into base and sorts out the links.
func (s *snapshot) fill(list []entry) error {
	tmp, err := scratch()
	if err != nil {
		return err
	}
	if s.base, err = filepath.EvalSymlinks(tmp); err != nil {
		return err
	}
	to, err := os.OpenRoot(s.base) // it refuses to write anywhere else
	if err != nil {
		return err
	}
	defer to.Close()
	real := map[string]bool{} // directories that no link leads to
	size := int64(0)
	for _, e := range list {
		rel, err := filepath.Rel(s.top, e.to)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if s.files[name] != "" || s.links[name] != "" { // an index with conflicts has a file three times
			continue
		}
		dir := filepath.Dir(e.from)
		if _, ok := real[dir]; !ok {
			d, err := filepath.EvalSymlinks(dir)
			real[dir] = err == nil && d == dir
		}
		if !real[dir] {
			continue // git remembers a directory that is a link now
		}
		i, err := os.Lstat(e.from)
		if err != nil {
			return err
		}
		if err := to.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
			return err
		}
		if i.Mode()&os.ModeSymlink != 0 {
			at, err := filepath.EvalSymlinks(e.from)
			if err != nil || !inside(s.top, at) {
				if !slices.Contains(s.left, name) {
					s.left = append(s.left, name)
				}
				continue
			}
			in, err := filepath.Rel(filepath.Dir(e.to), at)
			if err != nil {
				return err
			}
			if err := to.Symlink(in, rel); err != nil {
				return err
			}
			s.links[name] = in
			continue
		}
		if !i.Mode().IsRegular() {
			continue
		}
		if size += i.Size(); size > copyLimit {
			return fmt.Errorf("%s has more than %d MB to copy. Name a smaller directory with -copy", s.top, copyLimit>>20)
		}
		if s.files[name], err = copyFile(e.from, to, rel, i); err != nil {
			return err
		}
	}
	slices.Sort(s.left)
	return nil
}

func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b))[:32] }

// hashFile is empty for a file that can't be read.
func hashFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:32]
}

func copyFile(from string, to *os.Root, name string, i os.FileInfo) (string, error) {
	r, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer r.Close()
	w, err := to.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, i.Mode().Perm()|0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(w, h), r); err != nil {
		w.Close()
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:32], to.Chtimes(name, i.ModTime(), i.ModTime()) // build caches look at it
}

// fresh makes a new copy in dir, with the changes laid over it.
func (s *snapshot) fresh(dir string, changes []Change) error {
	if err := wipe(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	to, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer to.Close()
	for name := range s.files {
		name = filepath.FromSlash(name)
		from := filepath.Join(s.base, name)
		i, err := os.Lstat(from)
		if err != nil {
			return err
		}
		if err := to.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		if _, err := copyFile(from, to, name, i); err != nil {
			return err
		}
	}
	for name, l := range s.links {
		name = filepath.FromSlash(name)
		if err := to.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		if err := to.Symlink(l, name); err != nil {
			return err
		}
	}
	for _, c := range changes {
		name := filepath.Join(s.rel, filepath.FromSlash(c.File))
		if err := to.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return err
		}
		mode := os.FileMode(0o600)
		if i, err := to.Stat(name); err == nil {
			mode = i.Mode().Perm()
		}
		if err := to.WriteFile(name, c.Data, mode); err != nil {
			return err
		}
	}
	return nil
}

// touched names the files of a copy that a run changed. What it reads next wouldn't be the code any more.
func (s *snapshot) touched(dir string, changes []Change) (out []string) {
	want := map[string]string{}
	for name, h := range s.files {
		want[name] = h
	}
	for _, c := range changes {
		want[filepath.ToSlash(filepath.Join(s.rel, c.File))] = hash(c.Data)
	}
	for name, h := range want {
		if hashFile(filepath.Join(dir, filepath.FromSlash(name))) != h {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return
}

// wipe removes a directory, also one with directories that a test made read-only.
func wipe(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// ---- what a proof changes

// Build files decide which code runs, so a proof can't bring its own.
var buildFile = regexp.MustCompile("(?i)(^|/)(" +
	"go\\.(mod|sum|work|work\\.sum)|vendor/.*|" +
	"pom\\.xml|[^/]*\\.gradle(\\.kts)?|gradle\\.properties|gradle/.*|gradlew(\\.bat)?|mvnw(\\.cmd)?|\\.mvn/.*|buildsrc/.*|libs\\.versions\\.toml|" +
	"package(-lock)?\\.json|yarn\\.lock|pnpm-[^/]*\\.yaml|\\.npmrc|tsconfig[^/]*\\.json|node_modules/.*|[^/]*\\.config\\.[cm]?[jt]s|" +
	"cargo\\.(toml|lock)|build\\.rs|\\.cargo/.*|pyproject\\.toml|setup\\.(py|cfg)|conftest\\.py|requirements[^/]*\\.txt|" +
	"gemfile(\\.lock)?|composer\\.(json|lock)|[^/]*\\.(csproj|sln|cabal)|makefile|cmakelists\\.txt|build(\\.bazel)?|workspace|\\.git/.*|\\.git" +
	")$")

// Tests say what is right, so a fix can't change them.
var testFile = regexp.MustCompile("(^|/)(" +
	"testdata/.*|src/[^/]*[tT]est/.*|tests?/.*|__tests__/.*|" +
	"[^/]*_(test|spec)\\.[^/]+|test_[^/]+\\.py|[^/]*(Test|Tests|IT|Spec)\\.(java|kt|kts|scala|groovy|cs)|[^/]*\\.(test|spec)\\.[^/]+" +
	")$")

// gather reads the files of -add or -fix.
func gather(dir string, fix bool) (out []Change, err error) {
	flagName := map[bool]string{false: "-add", true: "-fix"}[fix]
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, fmt.Errorf("%s: %w", flagName, err)
	}
	size := int64(0)
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: %s isn't a plain file", flagName, p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if i, err := d.Info(); err != nil {
			return err
		} else if size += i.Size(); size > changeLimit {
			return fmt.Errorf("%s: %s has more than %d MB", flagName, dir, changeLimit>>20)
		}
		b, err := os.ReadFile(p)
		out = append(out, Change{File: filepath.ToSlash(rel), Fix: fix, Data: b})
		return err
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("%s: there are no files in %s", flagName, dir)
	}
	return out, err
}

// fit checks changes against the code and works out what they change in it.
func (s *snapshot) fit(changes []Change) error {
	for i := range changes {
		c := &changes[i]
		flagName := map[bool]string{false: "-add", true: "-fix"}[c.Fix]
		no := func(f string, a ...any) error {
			return fmt.Errorf("%s: %s %s", flagName, c.File, fmt.Sprintf(f, a...))
		}
		if !filepath.IsLocal(filepath.FromSlash(c.File)) {
			return no("isn't a path inside the module")
		}
		there := false
		p := s.root
		for _, part := range strings.Split(c.File, "/") {
			p = filepath.Join(p, part)
			i, err := os.Lstat(p)
			if err == nil && i.Mode()&os.ModeSymlink != 0 {
				return no("goes through the link %s. Name the file that it leads to", p)
			}
			there = err == nil
		}
		at := filepath.ToSlash(filepath.Join(s.rel, c.File))
		_, copied := s.files[at]
		switch {
		case c.Fix && testFile.MatchString(c.File):
			return no("is a test or its data. A fix changes the code, the test must be the same with and without it")
		case c.Fix && slices.ContainsFunc(changes, func(x Change) bool { return !x.Fix && x.File == c.File }):
			return no("is from -add. The proof must be the same with and without the fix")
		case c.Fix && there && !copied:
			return no("is in the repository, but not in the copy, since git ignores it. Copy it with -with")
		case !c.Fix && there:
			return no("is in the repository already. A proof runs its code as it is: use a new file, or -fix for a change")
		case !c.Fix && buildFile.MatchString(c.File):
			return no("decides which code is built, so a proof can't add it")
		}
		var old []byte
		if copied {
			var err error
			if old, err = os.ReadFile(filepath.Join(s.base, filepath.FromSlash(at))); err != nil {
				return err
			}
			if bytes.Equal(old, c.Data) {
				return no("is the same as in the repository")
			}
		}
		notes, err := look(c.File, c.Data, !c.Fix)
		if err != nil {
			return no("%v", err)
		}
		if copied {
			was, _ := look(c.File, old, false)
			notes = slices.DeleteFunc(notes, func(n string) bool { return slices.Contains(was, n) })
		}
		c.New, c.Notes, c.Lines = !copied, notes, near(align(string(old), string(c.Data), !copied))
	}
	return nil
}

var replaced = regexp.MustCompile(`(?m)^\s*(?:(?:replace\s+)?[^\s/]\S*(?:\s+v\S+)?\s*=>|use\b|)\s*"?(/[^/\s"][^\s"]*|\.\.?(?:/[^\s"]*)?)(?:"|\s|$)`)

// outside looks for code that a build of the copy would miss, or take from somewhere else.
func (s *snapshot) outside() error {
	for name := range s.files {
		if b := filepath.Base(name); b != "go.mod" && b != "go.work" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.base, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		for _, m := range replaced.FindAllStringSubmatch(string(b), -1) {
			to := filepath.FromSlash(m[1])
			if filepath.IsAbs(to) {
				s.notes = append(s.notes, fmt.Sprintf("%s replaces a module with %s, which isn't copied: its code comes from there", name, to))
				continue
			}
			at := filepath.Join(s.top, filepath.Dir(filepath.FromSlash(name)), to)
			if inside(s.top, at) || !inside(s.root, filepath.Join(s.top, filepath.FromSlash(name))) {
				continue
			}
			parent := s.top
			for !inside(parent, at) {
				parent = filepath.Dir(parent)
			}
			return fmt.Errorf("%s needs %s, which isn't in %s. Copy both with -copy %s", name, m[1], s.top, parent)
		}
	}
	return nil
}

// ---- the environment of a proof

// What a program may need to run at all. Anything else could decide what the tested code
// does, so it has to be named with -env.
var plainEnv = regexp.MustCompile("^(PATH|HOME|USER|LOGNAME|SHELL|TERM|COLORTERM|HOSTNAME|SYSTEMROOT|SYSTEMDRIVE|WINDIR|COMSPEC|PATHEXT|USERPROFILE|APPDATA|LOCALAPPDATA|PROGRAM\\w*|HOMEDRIVE|HOMEPATH|" +
	"XDG_\\w+|SSL_CERT_\\w+|\\w+_[pP][rR][oO][xX][yY]|NIX_\\w+|MISE_\\w+|ASDF_\\w+|SDKMAN_\\w+|LD_LIBRARY_PATH|DYLD_LIBRARY_PATH|PKG_CONFIG_PATH|CC|CXX|CPATH|LIBRARY_PATH|DEVELOPER_DIR|SDKROOT|CODETRACE_\\w+|" +
	"CARGO_HOME|RUSTUP_\\w+|GOPATH|GOROOT|GOCACHE|GOMODCACHE|GOBIN|GOENV|GOPROXY|GOPRIVATE|GONOPROXY|GONOSUMDB|GONOSUMCHECK|GOSUMDB|GOINSECURE|GOAUTH|GOVCS|GOTELEMETRY\\w*)$")

// What a program needs and what can change a result, so the review tells it.
var toldEnv = regexp.MustCompile("^(LANG|LANGUAGE|LC_\\w+|TZ|CGO_\\w+|GO(OS|ARCH|ARM|ARM64|AMD64|386|DEBUG|MAXPROCS|GC|MEMLIMIT|EXPERIMENT|TOOLCHAIN|RACE|TRACEBACK|FIPS140|WORK|FLAGS)|" +
	"JAVA_HOME|JDK_HOME|JAVA_TOOL_OPTIONS|JDK_JAVA_OPTIONS|_JAVA_OPTIONS|MAVEN_\\w+|M2_HOME|GRADLE_\\w+|KOTLIN_HOME|RUSTFLAGS|CARGO_\\w+|NODE_\\w+|PYTHON\\w+|VIRTUAL_ENV)$")

var tagsFlag = regexp.MustCompile(`(?:^|\s)--?tags=(\S*)`)
var private = regexp.MustCompile(`(?i)pass|secret|token|key|credential|auth|://[^/\s]*@`)

// confine limits the environment of this process and all that it starts, until undo.
// What it returns goes into the review.
func confine(tmp, more string) (told map[string]string, left []string, undo func()) {
	was := os.Environ()
	undo = func() {
		os.Clearenv()
		for _, v := range was {
			if k, x, ok := cutEnv(v); ok {
				os.Setenv(k, x)
			}
		}
	}
	told = map[string]string{}
	named := strings.Split(more, ",")
	os.Clearenv()
	for _, v := range was {
		k, x, ok := cutEnv(v)
		switch {
		case !ok || k == "TMPDIR" || k == "TMP" || k == "TEMP":
			continue
		case slices.Contains(named, k):
			told[k] = "(passed on with -env)"
		case plainEnv.MatchString(k):
		case !toldEnv.MatchString(k):
			left = append(left, k)
			continue
		case k == "GOFLAGS": // could swap any file. The tags are the build's choice
			if m := tagsFlag.FindStringSubmatch(x); m != nil {
				x = "-tags=" + m[1]
			} else {
				x = "-tags="
			}
			told[k] = x
		case k == "GOWORK" && x != "off":
			left = append(left, k)
			continue
		case private.MatchString(k + "=" + x):
			told[k] = "(set, and not shown)"
		default:
			told[k] = x
		}
		os.Setenv(k, x)
	}
	if told["GOFLAGS"] == "" {
		os.Setenv("GOFLAGS", "-tags=") // or a value from go env -w would count
	}
	os.Setenv("TMPDIR", tmp)
	if os.PathSeparator == '\\' {
		os.Setenv("TMP", tmp)
		os.Setenv("TEMP", tmp)
	}
	slices.Sort(left)
	return
}

// cutEnv splits NAME=value. On Windows some names start with =.
func cutEnv(s string) (k, v string, ok bool) {
	k, v, ok = strings.Cut(s, "=")
	return k, v, ok && k != ""
}
