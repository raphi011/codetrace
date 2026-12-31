package main

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Tests of a Go project that go test doesn't run here: those that a build constraint leaves out, those that can't be read, and those of
// other modules below this one. Each can only reach the packages that it is linked with, so all others still can be known.

// goFrom gives the packages of the project that tests in some files of a folder can reach, or nil for all.
func goFrom(all map[string]*goPackage, module string) func(pkg string, files []string, dir string) []string {
	return func(pkg string, files []string, dir string) []string {
		out := map[string]bool{pkg: true}
		add := func(p string) bool {
			g := all[p]
			if g == nil {
				return !strings.HasPrefix(p+"/", module+"/") // one of others has nothing of the project
			}
			out[p] = true
			for _, d := range g.Deps {
				d, _, _ = strings.Cut(d, " [")
				if x := all[d]; x == nil || !x.Standard {
					out[d] = true
				}
			}
			return true
		}
		if all[pkg] != nil {
			add(pkg)
		}
		for _, n := range files {
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, n), nil, parser.ImportsOnly)
			if err != nil {
				return nil
			}
			for _, i := range f.Imports {
				if p, err := strconv.Unquote(i.Path.Value); err != nil || p != pkg && !add(p) {
					return nil
				}
			}
		}
		l := []string{}
		for p := range out {
			l = append(l, p)
		}
		slices.Sort(l)
		return l
	}
}

var moduleLine = regexp.MustCompile(`(?m)^\s*module\s+"?([^\s"]+)`)

// goGaps looks for files with tests that go list doesn't have.
func goGaps(dir, module string, ours []*goPackage, from func(string, []string, string) []string) (out []Gap, err error) {
	known, mine := map[string]bool{}, map[string]bool{}
	for _, p := range ours {
		mine[p.ImportPath] = true
		for _, n := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
			known[filepath.Join(p.Dir, n)] = true
		}
	}
	type nested struct {
		dir   string
		files []string
		tests bool
	}
	var mods []*nested
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := d.Name()
		if d.IsDir() {
			if p != dir && (n[0] == '.' || n[0] == '_' || n == "testdata" || n == "vendor" || n == "node_modules") {
				return fs.SkipDir
			}
			if p != dir && exists(p, "go.mod") {
				mods = append(mods, &nested{dir: p})
			}
			return nil
		}
		if n[0] == '.' || n[0] == '_' || !strings.HasSuffix(n, ".go") || !d.Type().IsRegular() || known[p] {
			return nil
		}
		for i := len(mods) - 1; i >= 0; i-- { // the innermost comes last
			if m := mods[i]; inside(m.dir, p) {
				m.files = append(m.files, p)
				m.tests = m.tests || strings.HasSuffix(n, "_test.go") && goHasTests(p) != ""
				return nil
			}
		}
		if !strings.HasSuffix(n, "_test.go") {
			return nil
		}
		if why := goHasTests(p); why != "" {
			rel, _ := filepath.Rel(dir, p)
			pkg := module
			if d := filepath.ToSlash(filepath.Dir(rel)); d != "." {
				pkg += "/" + d
			}
			out = append(out, Gap{What: filepath.ToSlash(rel), Why: why, Pkgs: from(pkg, []string{filepath.Base(p)}, filepath.Dir(p))})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, m := range mods {
		if !m.tests || slices.ContainsFunc(m.files, func(f string) bool { return known[f] }) {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(m.dir, "go.mod"))
		own := ""
		if x := moduleLine.FindSubmatch(b); x != nil {
			own = string(x[1])
		}
		pkgs, all := map[string]bool{}, false
		for _, n := range m.files {
			f, err := parser.ParseFile(token.NewFileSet(), n, nil, parser.ImportsOnly)
			if err != nil {
				all = true
				continue
			}
			for _, i := range f.Imports {
				p, _ := strconv.Unquote(i.Path.Value)
				switch {
				case mine[p]:
					for _, d := range from(p, nil, "") {
						pkgs[d] = true
					}
				case own != "" && strings.HasPrefix(p+"/", own+"/"):
				case strings.HasPrefix(p+"/", module+"/"):
					all = true
				}
			}
		}
		needs := strings.Contains(string(moduleLine.ReplaceAll(b, nil)), module)
		if len(pkgs) == 0 && !all && !needs {
			continue
		}
		rel, _ := filepath.Rel(dir, m.dir)
		g := Gap{What: filepath.ToSlash(rel), Why: "it is a module of its own, which has an index of its own"}
		if len(pkgs) > 0 && !all {
			for p := range pkgs {
				g.Pkgs = append(g.Pkgs, p)
			}
			slices.Sort(g.Pkgs)
		}
		out = append(out, g)
	}
	return out, nil
}

// goHasTests says why tests in a file that go list leaves out aren't known, or nothing if it has none.
func goHasTests(path string) string {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return "it can't be read"
	}
	printed := map[string]bool{}
	for _, x := range doc.Examples(f) {
		printed["Example"+x.Name] = x.Output != "" || x.EmptyOutput
	}
	for _, d := range f.Decls {
		if v, ok := d.(*ast.FuncDecl); ok && v.Recv == nil && v.Body != nil && goRuns(v, printed) {
			return "a build constraint leaves it out here"
		}
	}
	return ""
}
