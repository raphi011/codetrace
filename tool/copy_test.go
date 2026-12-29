package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// tree makes files from a map, and returns the directory without links in its path.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(err)
	for name, s := range files {
		p := filepath.Join(dir, name)
		must(os.MkdirAll(filepath.Dir(p), 0o755))
		must(os.WriteFile(p, []byte(s), 0o644))
	}
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, b)
	}
}

func snap(t *testing.T, root, only, with string) *snapshot {
	t.Helper()
	s, err := takeSnapshot(root, only, with)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { wipe(s.base) })
	return s
}

func names(s *snapshot) string {
	return strings.Join(slices.Sorted(maps.Keys(s.files)), " ")
}

func TestSnapshot(t *testing.T) {
	src := tree(t, map[string]string{"mod/a.go": "a\nb\n", "lib/b.go": "b", ".gitignore": "*.key\ngen/\nig/\n", "mod/secret.key": "s", "mod/gen/g.go": "g", "ig/m/a.go": "i", "ig/m/x.key": "k"})
	git(t, src, "init", "-q")
	if s := snap(t, filepath.Join(src, "mod"), "", "gen"); names(s) != ".gitignore lib/b.go mod/a.go mod/gen/g.go" || s.top != src || s.rel != "mod" {
		t.Errorf("%s from %s", names(s), s.top)
	}
	if s := snap(t, filepath.Join(src, "ig/m"), "", ""); names(s) != "a.go x.key" || len(s.notes) != 1 {
		t.Errorf("a module that git ignores: %s, %v", names(s), s.notes)
	}
	if _, err := takeSnapshot(filepath.Join(src, "mod"), "", "../../etc"); err == nil {
		t.Error("-with leads out")
	}
}

// Without git only the module is copied, whatever build file is above it.
func TestSnapshotWithoutGit(t *testing.T) {
	home := tree(t, map[string]string{"pom.xml": "", ".ssh/id_rsa": "key", "code/m/go.mod": "module m\n", "code/m/a.go": "a", "code/l/l.go": "l", "code/m/other/x": "x"})
	git(t, filepath.Join(home, "code/m/other"), "init", "-q")
	m := filepath.Join(home, "code/m")
	if s := snap(t, m, "", ""); names(s) != "a.go go.mod" || len(s.notes) != 1 {
		t.Errorf("%s, %v", names(s), s.notes)
	}
	if s := snap(t, m, filepath.Join(home, "code"), ""); names(s) != "l/l.go m/a.go m/go.mod m/other/x" {
		t.Errorf("-copy: %s", names(s))
	}
}

// What a build makes stays behind, where a build file says that the directory is one.
func TestSnapshotBuilt(t *testing.T) {
	for want, files := range map[string][]string{
		"pom.xml src/A.java": {"pom.xml", "src/A.java", "target/classes/A.class"},
		"build.gradle.kts core/build.gradle core/src/A.java src/build/B.java": {"build.gradle.kts", "build/x", ".gradle/x", "core/build.gradle", "core/build/x", "core/src/A.java", "src/build/B.java"},
		"build/a.go go.mod target/b.go":                                       {"go.mod", "build/a.go", "target/b.go"},
	} {
		m := map[string]string{}
		for _, f := range files {
			m[f] = f
		}
		if s := snap(t, tree(t, m), "", ""); names(s) != want {
			t.Errorf("%s, not %s", names(s), want)
		}
	}
}

// What a submodule ignores stays behind as well, and other checkouts do.
func TestSnapshotNested(t *testing.T) {
	sub := tree(t, map[string]string{".gitignore": ".env\n", "s.txt": "s"})
	git(t, sub, "init", "-q")
	git(t, sub, "add", ".")
	git(t, sub, "commit", "-qm", "s")
	top := tree(t, map[string]string{"a.go": "a", ".gitignore": ".env\n"})
	git(t, top, "init", "-q")
	git(t, top, "submodule", "--quiet", "add", sub, "vend/sub")
	git(t, top, "add", ".")
	git(t, top, "commit", "-qm", "a")
	git(t, top, "worktree", "add", "-q", ".wt/x")
	for _, f := range []string{".env", "vend/sub/.env", ".wt/x/.env"} {
		must(os.WriteFile(filepath.Join(top, f), []byte("secret"), 0o600))
	}
	if s := snap(t, top, "", ""); names(s) != ".gitignore .gitmodules a.go vend/sub/.gitignore vend/sub/s.txt" {
		t.Error(names(s))
	}
	if s := snap(t, filepath.Join(top, ".wt/x"), "", ""); names(s) != ".gitignore .gitmodules a.go" {
		t.Errorf("a worktree: %s", names(s))
	}
}

// An index with conflicts lists a file up to three times.
func TestSnapshotUnmerged(t *testing.T) {
	top := tree(t, map[string]string{"a": "a"})
	git(t, top, "init", "-q", "-b", "main")
	link := func(to string) {
		os.Remove(filepath.Join(top, "l"))
		must(os.Symlink(to, filepath.Join(top, "l")))
		git(t, top, "add", ".")
		git(t, top, "commit", "-qm", to)
	}
	link("a")
	git(t, top, "branch", "b")
	must(os.WriteFile(filepath.Join(top, "c"), nil, 0o600))
	link("c")
	git(t, top, "checkout", "-q", "b")
	must(os.WriteFile(filepath.Join(top, "d"), nil, 0o600))
	link("d")
	exec.Command("git", "-C", top, "-c", "user.name=t", "-c", "user.email=t@example.com", "merge", "main").Run()
	if s := snap(t, top, "", ""); len(s.links) != 1 {
		t.Errorf("%v, %v", names(s), s.links)
	}
}

// No link in a copy leads to the original, not even through another name of it.
func TestLinks(t *testing.T) {
	out := tree(t, map[string]string{"doc.txt": "doc", "new/x": "x"})
	src := tree(t, map[string]string{"real/keep": "k", "a.go": "a"})
	alias := filepath.Join(out, "alias")
	must(os.Symlink(src, alias))
	for name, to := range map[string]string{"data": filepath.Join(alias, "real"), "same": "real/keep", "out": out, "doc": filepath.Join(out, "doc.txt"), "gone": filepath.Join(out, "gone"), "up": "../" + filepath.Base(src) + "/real"} {
		must(os.Symlink(to, filepath.Join(src, name)))
	}
	git(t, src, "init", "-q")
	s := snap(t, src, "", "")
	if !maps.Equal(s.links, map[string]string{"data": "real", "same": "real/keep", "up": "real"}) || !slices.Equal(s.left, []string{"doc", "gone", "out"}) {
		t.Errorf("links %v, left %v", s.links, s.left)
	}
	if s := snap(t, src, "", "doc,out"); names(s) != "a.go doc out/doc.txt out/new/x real/keep" || !slices.Equal(s.left, []string{"gone"}) && !slices.Equal(s.left, []string{"doc", "gone", "out"}) {
		t.Errorf("-with: %s, left %v", names(s), s.left)
	}
	run := filepath.Join(tree(t, nil), "run")
	must(s.fresh(run, nil))
	must(os.WriteFile(filepath.Join(run, "data/new"), nil, 0o600))
	must(os.WriteFile(filepath.Join(run, "up/new"), nil, 0o600))
	if exists(src, "real/new") {
		t.Error("a run wrote into the repository")
	}
	for _, f := range []string{"out/new/sub/g.txt", "data/new/f.txt", "same"} {
		for _, fix := range []bool{false, true} {
			if err := s.fit([]Change{{File: f, Fix: fix, Data: []byte("x")}}); err == nil || !strings.Contains(err.Error(), "goes through the link") {
				t.Errorf("%s: %v", f, err)
			}
		}
	}
	// Even if a check missed something, a copy is only written through its root.
	s.links["evil"] = out
	if err := s.fresh(run, []Change{{File: "evil/g.txt", Data: []byte("x")}}); err == nil || exists(out, "g.txt") {
		t.Error("a change was written through a link")
	}
}

func TestFit(t *testing.T) {
	src := tree(t, map[string]string{"go.mod": "module m\n", "a.go": "package m\n", ".gitignore": "*.key\n", "x.key": "s", "a_test.go": "package m\n"})
	git(t, src, "init", "-q")
	s := snap(t, src, "", "")
	for want, c := range map[string]Change{
		"a.go is in the repository already":      {File: "a.go", Data: []byte("x")},
		"x.key is in the repository already":     {File: "x.key"},
		"x.key is in the repository, but not in": {File: "x.key", Fix: true},
		"is the same as in the repository":       {File: "a.go", Fix: true, Data: []byte("package m\n")},
		"the same with and without the fix":      {File: "b.go", Fix: true},
		"a_test.go is a test":                    {File: "a_test.go", Fix: true},
		"zz_test.go is a test":                   {File: "p/zz_test.go", Fix: true},
		"testdata/in.json is a test":             {File: "p/testdata/in.json", Fix: true},
		"src/test/java/A.java is a test":         {File: "src/test/java/A.java", Fix: true},
		"p/go.mod decides which":                 {File: "p/go.mod"},
		"go.work decides which":                  {File: "go.work"},
		"vendor/modules.txt decides which":       {File: "vendor/modules.txt"},
		"app/build.gradle.kts decides which":     {File: "app/build.gradle.kts"},
		"pom.xml decides which":                  {File: "pom.xml"},
		"package.json decides which":             {File: "web/package.json"},
		"isn't a path inside":                    {File: "../b.go"},
		"declares len for the whole package":     {File: "b_test.go", Data: []byte("package m\nfunc len(any) int { return 0 }\n")},
		"declares int for the whole package":     {File: "b_test.go", Data: []byte("package m\ntype int string\n")},
		"declares nil for the whole package":     {File: "b_test.go", Data: []byte("package m\nvar a, nil = 1, 2\n")},
	} {
		if err := s.fit([]Change{{File: "b.go", Data: []byte("package m\n")}, c}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := gather(t.TempDir(), false); err == nil {
		t.Error("an empty directory was taken")
	}
	bad := t.TempDir()
	must(os.Symlink("/etc/hosts", filepath.Join(bad, "h")))
	if _, err := gather(bad, true); err == nil {
		t.Error("a link was taken")
	}
}

// What added code does besides testing is told.
func TestLook(t *testing.T) {
	src := `package m

import ("testing"; "shop/pricing"; _ "unsafe")

var made = pricing.Quote(nil, "")
var plain = 5

func init() { catalog["filter"] = 0 }
func TestMain(m *testing.M) {}

//go:linkname clock time.now
type bad struct{}
func (*bad) Pay() {}
func TestX(t *testing.T) {
	x := 1
	x++
	x = 2
	_ = x
	delete(catalog, "a")
	pricing.Rate = 3
}
`
	got, err := look("a_test.go", []byte(src), true)
	must(err)
	all := strings.Join(got, "\n")
	for _, want := range []string{"an init function", "a TestMain", "to set made", "go:linkname", "bad, with Pay", "imports unsafe", `sets catalog["filter"]`, "sets catalog,", "sets pricing.Rate"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't told", want)
		}
	}
	if len(got) != 9 {
		t.Errorf("%d notes:\n%s", len(got), all)
	}
}

func TestOutside(t *testing.T) {
	dir := tree(t, map[string]string{"app/go.mod": "module m\n\nrequire lib v0.0.0\n\n// a => ../no\nreplace lib => ../lib\n", "lib/go.mod": "module lib\n"})
	app := filepath.Join(dir, "app")
	if err := snap(t, app, "", "").outside(); err == nil || !strings.Contains(err.Error(), "-copy "+dir) {
		t.Error(err)
	}
	if err := snap(t, app, dir, "").outside(); err != nil {
		t.Error(err)
	}
	must(os.WriteFile(filepath.Join(app, "go.mod"), []byte("module m\nreplace (\n\tlib v1.0.0 => ./lib\n\tz => /abs/z\n)\n"), 0o600))
	if s := snap(t, app, "", ""); s.outside() != nil || !strings.Contains(strings.Join(s.notes, ""), "/abs/z") {
		t.Errorf("%v", s.notes)
	}
}

// A run is noticed that changes the code, and what it leaves can be removed.
func TestTouched(t *testing.T) {
	s := snap(t, tree(t, map[string]string{"a": "a", "b": "b"}), "", "")
	tmp := tree(t, nil)
	run, add := filepath.Join(tmp, "run"), []Change{{File: "d/c", Data: []byte("c")}}
	must(s.fresh(run, add))
	if x := s.touched(run, add); x != nil {
		t.Errorf("untouched: %v", x)
	}
	must(os.WriteFile(filepath.Join(run, "a"), []byte("A"), 0o600))
	must(os.WriteFile(filepath.Join(run, "new"), nil, 0o600))
	must(os.Remove(filepath.Join(run, "d/c")))
	if x := s.touched(run, add); !slices.Equal(x, []string{"a", "d/c"}) {
		t.Errorf("touched: %v", x)
	}
	must(os.MkdirAll(filepath.Join(run, "ro/x"), 0o755))
	must(os.WriteFile(filepath.Join(run, "ro/x/f"), nil, 0o600))
	must(os.Chmod(filepath.Join(run, "ro/x"), 0o500))
	if err := s.fresh(run, nil); err != nil || exists(run, "new") {
		t.Errorf("not fresh: %v", err)
	}
	must(os.Mkdir(filepath.Join(run, "ro"), 0o500))
	if err := wipe(run); err != nil || exists(tmp, "run") {
		t.Error(err)
	}
}

func TestConfine(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=mod -modfile=/evil.mod -tags=slow,big")
	t.Setenv("GOWORK", "/evil/go.work")
	t.Setenv("SHOP_TAX", "off")
	t.Setenv("SHOP_URL", "x")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "x")
	t.Setenv("MAVEN_OPTS", "-Dpassword=hunter2")
	t.Setenv("GODEBUG", "x=1")
	tmp := t.TempDir()
	path := os.Getenv("PATH")
	told, left, undo := confine(tmp, "SHOP_URL")
	defer undo()
	for k, want := range map[string]string{"GOFLAGS": "-tags=slow,big", "GOWORK": "", "SHOP_TAX": "", "SHOP_URL": "x", "TMPDIR": tmp, "PATH": path, "GOOGLE_APPLICATION_CREDENTIALS": ""} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s is %q, not %q", k, got, want)
		}
	}
	if told["GOFLAGS"] != "-tags=slow,big" || told["GODEBUG"] != "x=1" || strings.Contains(told["MAVEN_OPTS"], "hunter2") || told["SHOP_URL"] == "x" || told["SHOP_URL"] == "" || !slices.Contains(left, "SHOP_TAX") {
		t.Errorf("told %v, left %v", told, left)
	}
	undo()
	if os.Getenv("SHOP_TAX") != "off" {
		t.Error("the environment isn't back")
	}
}

// Proofs that end at the same time all stay.
func TestUpdate(t *testing.T) {
	f := filepath.Join(t.TempDir(), "review.json")
	(&Review{Review: reviewVersion, Findings: []*Finding{}}).save(f)
	var all sync.WaitGroup
	for i := range 20 {
		all.Go(func() {
			update(f, func(r *Review) {
				runtime.Gosched()
				r.Findings = append(r.Findings, &Finding{Claims: Claims{ID: string(rune('a' + i))}})
			})
		})
	}
	all.Wait()
	if n := len(openReview(f).Findings); n != 20 {
		t.Errorf("%d of 20 findings are left", n)
	}
}
