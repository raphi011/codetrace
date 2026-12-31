package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// What each test of a Go module reaches: the test program of a package is built once, with Go's coverage of the whole module, and runs
// once for each test. What it does without any test, twice, is subtracted: init functions and TestMain say nothing about a test.

// goLog is put in the place of the package in which Go notes what a test reads. That one only begins when TestMain runs the tests, so what
// was read before would go unnoticed.
//
//go:embed testlog.go.txt
var goLog []byte

// goPackage is what go list says of one.
type goPackage struct {
	ImportPath, Name, Dir string
	Standard              bool
	Match                 []string
	Module                *struct {
		Path, Version, GoVersion, GoMod string
		Replace                         *struct{ Path, Version string }
	}
	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles []string
	TestGoFiles, XTestGoFiles, TestEmbedFiles, XTestEmbedFiles, IgnoredGoFiles, Deps, Imports                           []string
	Error                                                                                                               *struct{ Err string }
}

func (p *goPackage) others() []string {
	return slices.Concat(p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.FFiles, p.SFiles, p.SwigFiles, p.SwigCXXFiles, p.SysoFiles, p.EmbedFiles)
}

func (golang) survey(ix *Index) (*survey, error) {
	env := map[string]string{}
	c := exec.Command("go", "env", "-json")
	c.Dir = ix.Dir
	b, err := c.Output()
	if err == nil {
		err = json.Unmarshal(b, &env)
	}
	if err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	c = exec.Command("go", "list", "-e", "-deps", "-test", "-json=ImportPath,Name,Dir,Standard,Match,Module,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles,SwigFiles,SwigCXXFiles,SysoFiles,EmbedFiles,TestGoFiles,XTestGoFiles,TestEmbedFiles,XTestEmbedFiles,IgnoredGoFiles,Deps,Imports,Error", "./...")
	var no bytes.Buffer
	c.Dir, c.Stderr = ix.Dir, &no
	if b, err = c.Output(); err != nil {
		return nil, fmt.Errorf("go list ./...: %w\n%s", err, ends(no.String()))
	}
	s := &survey{Tool: "Go's coverage", Files: map[string]IndexFile{}, Groups: map[string]surveyGroup{}, Listed: true}
	all := map[string]*goPackage{}
	var ours []*goPackage
	for d := json.NewDecoder(bytes.NewReader(b)); d.More(); {
		p := &goPackage{}
		if err := d.Decode(p); err != nil {
			return nil, err
		}
		all[p.ImportPath] = p
		if p.Match != nil && !strings.HasSuffix(p.ImportPath, "]") && !strings.HasSuffix(p.ImportPath, ".test") && p.Module != nil {
			ours = append(ours, p)
			s.Module = p.Module.Path
		}
		if p.Error != nil && p.Match != nil && !strings.HasSuffix(p.ImportPath, "]") {
			s.Notes = append(s.Notes, "Go says of "+p.ImportPath+": "+oneLine(cut(p.Error.Err, 300)))
		}
	}
	if s.Module == "" {
		return nil, fmt.Errorf("no package of a module in %s", ix.Dir)
	}
	rel := func(p *goPackage, n string) string {
		if !filepath.IsAbs(n) {
			n = filepath.Join(p.Dir, n)
		}
		if r, err := filepath.Rel(ix.Dir, n); err == nil && filepath.IsLocal(r) {
			return filepath.ToSlash(r)
		}
		return ""
	}
	// What was read of a file before counts as long as it's the same.
	var before map[string][]IndexFn
	if ix.Options.Tools == env["GOVERSION"] {
		before = map[string][]IndexFn{}
		for _, f := range ix.Fns {
			before[f.File] = append(before[f.File], f)
		}
	}
	type source struct {
		name string
		f    IndexFile
		fns  []IndexFn
		err  error
	}
	var read []*source
	for _, p := range ours {
		for _, n := range slices.Concat(p.GoFiles, p.CgoFiles) {
			name := rel(p, n)
			src, ok := ix.text[name]
			if !ok { // generated, or left out with -skip
				continue
			}
			x := &source{name: name, f: IndexFile{Hash: hash([]byte(src))}}
			if slices.Contains(p.CgoFiles, n) {
				x.f.Why = "it uses cgo, and such files aren't looked at"
			} else if lineComment.MatchString(src) {
				x.f.Why = "it has //line comments, so the coverage names other lines than it has"
			}
			if was := ix.Files[name]; was.Hash == x.f.Hash && was.Shared != "" && before != nil && (before[name] == nil || before[name][0].Pkg == p.ImportPath) {
				x.f, x.fns = was, before[name]
			}
			x.fns = slices.Clone(x.fns)
			read = append(read, x)
			if x.f.Shared == "" && x.f.Why == "" {
				x.err = errTodo
				x.f.Shared = p.ImportPath // for the reader below
			}
		}
		for _, n := range p.IgnoredGoFiles {
			if name := rel(p, n); ix.text[name] != "" {
				s.Files[name] = IndexFile{Hash: hash([]byte(ix.text[name])), Why: "a build constraint leaves it out here"}
			}
		}
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, x := range read {
		if x.err == nil {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			pkg := x.f.Shared
			x.fns, x.f.Shared, x.err = goFunctions(env["GOTOOLDIR"], ix.Dir, x.name, pkg, ix.text[x.name])
		}()
	}
	wg.Wait()
	for _, x := range read {
		if x.err != nil {
			x.f.Shared, x.f.Why = "", "it can't be read: "+oneLine(cut(x.err.Error(), 300))
		}
		s.Files[x.name] = x.f
		if x.f.Why == "" {
			s.Fns = append(s.Fns, x.fns...)
		}
	}
	// The hash of what is outside of functions, and of all, for each package that a test program can have.
	disk := map[string]string{}
	raw := func(p *goPackage, n string) string {
		if !filepath.IsAbs(n) {
			n = filepath.Join(p.Dir, n)
		}
		if _, ok := disk[n]; !ok {
			disk[n] = hashFile(n)
		}
		return n + " " + disk[n]
	}
	bodies := map[string][]string{}
	for _, f := range s.Fns {
		bodies[f.File] = append(bodies[f.File], f.Name+" "+f.Hash)
	}
	type sums struct{ shared, all string }
	known := map[string]sums{}
	of := func(path string) sums {
		path, _, _ = strings.Cut(path, " [")
		if x, ok := known[path]; ok {
			return x
		}
		p := all[path]
		if p == nil || p.Standard {
			return sums{} // the version of Go tells
		}
		l := []string{path}
		if m := p.Module; m != nil {
			l = append(l, m.GoVersion)
			if inside(env["GOMODCACHE"], p.Dir) {
				l = append(l, fmt.Sprint(m.Path, m.Version, m.Replace))
				known[path] = sums{hash([]byte(strings.Join(l, "\n"))), ""}
				return known[path]
			}
		}
		x := slices.Clone(l)
		for _, n := range slices.Concat(p.GoFiles, p.CgoFiles, p.others()) {
			if f := s.Files[rel(p, n)]; f.Shared != "" && f.Why == "" {
				l, x = append(l, n+" "+f.Shared), append(append(x, n+" "+f.Shared), bodies[rel(p, n)]...)
			} else {
				l, x = append(l, raw(p, n)), append(x, raw(p, n))
			}
		}
		known[path] = sums{hash([]byte(strings.Join(l, "\n"))), hash([]byte(strings.Join(x, "\n")))}
		return known[path]
	}
	var base setup
	set := func(name, text string) { base = append(base, [2]string{name, text}) }
	for _, k := range []string{"GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOWORK", "GOEXPERIMENT", "GOAMD64", "GOARM64", "GOARM", "CC", "CXX", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS", "GODEBUG"} {
		set(k, k+"="+env[k])
	}
	for _, k := range []string{"GODEBUG", "GOMAXPROCS", "GOGC", "GOMEMLIMIT", "GOTRACEBACK"} { // which a program looks at on its own
		set(k, k+"="+os.Getenv(k))
	}
	var replaced map[string]string
	if user := userOverlay(env["GOFLAGS"]); user != "" {
		replaced, _ = overlaid(user, ix.Dir)
		var own []string
		for _, n := range slices.Sorted(maps.Keys(replaced)) {
			set("the -overlay in GOFLAGS", n+" "+hashFile(replaced[n]))
			if r, err := filepath.Rel(ix.Dir, n); err == nil && filepath.IsLocal(r) {
				own = append(own, oneLine(filepath.ToSlash(r)))
			}
		}
		if own != nil {
			s.Notes = append(s.Notes, "An -overlay in GOFLAGS replaces "+listed(own)+". The index is of what is on the disk, as Go's coverage ignores that, so go test without coverage can run other code.")
		}
	}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(ours[0].Module.GoMod), "go.mod")); err == nil {
		for _, l := range godebugLines.FindAllString(string(b), -1) {
			set("the godebug lines of go.mod", l)
		}
	}
	from, can := goFrom(all, s.Module), &goStarters{all: all, replaced: replaced, seen: map[string]bool{}}
	s.Links = func(dir, what string) []string {
		if dir == "" {
			if m := all[what+".test"]; m == nil || slices.ContainsFunc(m.Deps, can.start) {
				return nil
			}
			return slices.Sorted(maps.Keys(s.Groups[what].Pkgs))
		}
		file := ""
		if strings.HasSuffix(what, ".go") {
			dir, file = filepath.Dir(filepath.Join(dir, what)), filepath.Base(what)
			if filepath.IsAbs(what) {
				dir = filepath.Dir(what)
			}
			what = "."
		}
		if strings.Contains(what, "...") {
			return nil
		}
		if filepath.IsAbs(what) || what == "." || what == ".." || strings.HasPrefix(what, "./") || strings.HasPrefix(what, "../") {
			if !filepath.IsAbs(what) {
				what = filepath.Join(dir, what)
			}
			i := slices.IndexFunc(ours, func(p *goPackage) bool { return p.Dir == filepath.Clean(what) })
			if i < 0 {
				return nil
			}
			what = ours[i].ImportPath
		} else if !inside(ix.Dir, dir) || !slices.ContainsFunc(ours, func(p *goPackage) bool { return p.ImportPath == what }) {
			return nil
		}
		var files []string
		if file != "" {
			if files = []string{file}; can.file(filepath.Join(dir, file)) {
				return nil
			}
		}
		l := from(what, files, dir)
		if slices.ContainsFunc(l, can.start) {
			return nil
		}
		return l
	}
	if gaps, err := goGaps(ix.Dir, s.Module, ours, from); err != nil {
		return nil, err
	} else {
		s.Gaps = append(s.Gaps, gaps...)
	}
	for _, p := range ours {
		tests, shared, err := goTests(p, func(n string) string {
			if t, ok := ix.text[rel(p, n)]; ok {
				return t
			}
			b, _ := os.ReadFile(filepath.Join(p.Dir, n)) // generated, or left out
			return string(b)
		})
		if err != nil {
			s.Gaps = append(s.Gaps, Gap{What: p.ImportPath, Why: "they can't be read: " + oneLine(cut(err.Error(), 300)), Pkgs: from(p.ImportPath, slices.Concat(p.TestGoFiles, p.XTestGoFiles), p.Dir)})
			continue
		}
		if len(tests) == 0 {
			continue
		}
		l := slices.Clone(shared)
		for _, n := range slices.Concat(p.TestEmbedFiles, p.XTestEmbedFiles) {
			l = append(l, raw(p, n))
		}
		more, pkgs, plain := slices.Clone(l), map[string]bool{p.ImportPath: true}, false
		if m := all[p.ImportPath+".test"]; m != nil {
			plain = slices.Contains(m.Deps, "plugin")
			for _, d := range m.Deps {
				x := of(d)
				d, _, _ = strings.Cut(d, " [")
				pkgs[d] = true
				l, more = append(l, x.shared), append(more, x.shared, x.all)
			}
		}
		sum := func(short bool, l []string) string {
			return hash([]byte(strings.Join(slices.Concat([]string{fmt.Sprint(short)}, base.texts(), l), "\n")))
		}
		s.Groups[p.ImportPath] = surveyGroup{Shared: sum(ix.Options.Short, l), Both: [2]string{sum(false, l), sum(true, l)}, Code: hash([]byte(strings.Join(l, "\n"))), Set: ix.setup(base), All: sum(ix.Options.Short, more), Pkgs: pkgs, Plain: plain}
		at := "."
		if r := rel(p, p.Dir); r != "." && r != "" {
			at = "./" + r
		}
		for _, t := range tests {
			t.File, t.Pkg, t.Group = rel(p, t.File), at, p.ImportPath
			t.ID = at + " " + t.Name
			if t.Twins {
				s.Notes = append(s.Notes, "Two functions are named "+t.Name+" in the tests of "+p.ImportPath+". go test runs them together, so here they are one test.")
			}
			s.Tests = append(s.Tests, t)
		}
	}
	ix.Options.Tools = env["GOVERSION"]
	return s, nil
}

var errTodo = errors.New("not read yet")
var godebugLines = regexp.MustCompile(`(?m)^\s*(?:godebug\b.*|default=\S+|\w+=\S+)$`)

// tokens is the code from one place to another as a hash, without comments that say nothing to the compiler and without the breaks of lines.
type tokens struct {
	src  []byte
	list []goToken
}
type goToken struct {
	at   int
	text string
}

func tokensOf(src []byte) *tokens {
	t := &tokens{src: src}
	fset := token.NewFileSet()
	f := fset.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(f, src, func(token.Position, string) {}, scanner.ScanComments)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return t
		}
		if tok == token.COMMENT && !directive.MatchString(lit) {
			continue
		}
		if !tok.IsLiteral() && tok != token.COMMENT {
			lit = tok.String()
		}
		t.list = append(t.list, goToken{f.Offset(pos), lit})
	}
}

var directive = regexp.MustCompile(`^//(?:go:|line |export |\s*\+build )|^/\*line `)

// hash leaves out what is between the pairs of places in without, which are in order.
func (t *tokens) hash(from, to int, without ...[2]int) string {
	var b bytes.Buffer
	left := false // the token before
	for _, x := range t.list {
		if x.at < from || x.at >= to || slices.ContainsFunc(without, func(w [2]int) bool { return w[0] <= x.at && x.at < w[1] }) {
			left = true
			continue
		}
		if left && x.text == ";" { // it ended what was left out
			continue
		}
		left = false
		b.WriteString(x.text)
		b.WriteByte(0)
	}
	return hash(b.Bytes())
}

// goFunctions lists the functions of a file with the names that a recording gives them, and the pieces that Go's coverage tells apart.
func goFunctions(tools, dir, name, pkg, src string) (fns []IndexFn, shared string, err error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, "", err
	}
	off := func(p token.Pos) int { return fset.PositionFor(p, false).Offset }
	line := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	at := func(p token.Pos) [2]int { q := fset.PositionFor(p, false); return [2]int{q.Line, q.Column} }
	code := tokensOf([]byte(src))
	var spans [][2][2]int
	add := func(name, of string, n ast.Node, body *ast.BlockStmt, lit bool) {
		fns = append(fns, IndexFn{Name: name, Pkg: pkg, File: f.Name.Name, Line: line(n.Pos()), Body: line(body.Lbrace), End: line(body.Rbrace), Lit: lit, Of: of, Hash: code.hash(off(n.Pos()), off(n.End()))})
		spans = append(spans, [2][2]int{at(body.Lbrace), at(body.Rbrace)})
	}
	var walk func(root ast.Node, name, of string) // numbers literals as rewrite does
	walk = func(root ast.Node, name, of string) {
		n := 0
		ast.Inspect(root, func(x ast.Node) bool {
			l, ok := x.(*ast.FuncLit)
			if ok {
				n++
				nm := fmt.Sprintf("%s.func%d", name, n)
				add(nm, of, l, l.Body, true)
				walk(l.Body, nm, of)
			}
			return !ok
		})
	}
	var bodies [][2]int
	for _, d := range f.Decls {
		switch v := d.(type) {
		case *ast.FuncDecl:
			if v.Body == nil {
				continue
			}
			nm := declName(v)
			add(nm, "", v, v.Body, false)
			walk(v.Body, nm, nm)
			bodies = append(bodies, [2]int{off(v.Body.Lbrace) + 1, off(v.Body.Rbrace)})
		case *ast.GenDecl:
			ast.Inspect(v, func(n ast.Node) bool {
				l, ok := n.(*ast.FuncLit)
				if ok {
					add("init.func", "", l, l.Body, true)
					walk(l.Body, "init.func", "init.func")
				}
				return !ok
			})
		}
	}
	for i := range fns {
		fns[i].File = name
	}
	// Go's own tool says how it splits the code, so what the tests count fits.
	c := exec.Command(filepath.Join(tools, "cover"), "-mode=atomic", "-var=codetrace_pos", filepath.Join(dir, filepath.FromSlash(name)))
	if _, err := os.Stat(c.Path); err != nil { // it is built when it's needed
		c = exec.Command("go", slices.Concat([]string{"tool", "cover"}, c.Args[1:])...)
	}
	var out, no bytes.Buffer
	c.Dir, c.Stdout, c.Stderr = dir, &out, &no
	if err := c.Run(); err != nil {
		return nil, "", fmt.Errorf("go tool cover: %w %s", err, no.String())
	}
	b := out.Bytes()
	i := bytes.LastIndex(b, []byte("\nvar codetrace_pos = struct"))
	if i < 0 {
		return nil, "", errors.New("go tool cover said something new")
	}
	seen := map[[4]int]bool{}
	for _, m := range coverPos.FindAllSubmatch(b[i:], -1) {
		n := [3]int{}
		for k := range n {
			x, err := strconv.ParseInt(string(m[k+1]), 0, 64)
			if err != nil {
				return nil, "", err
			}
			n[k] = int(x)
		}
		p := [4]int{n[0], n[2] & 0xffff, n[1], n[2] >> 16}
		if seen[p] {
			continue
		}
		seen[p] = true
		best := -1
		for k, s := range spans {
			if a := [2]int{p[0], p[1]}; !before(a, s[0]) && !before(s[1], a) && (best < 0 || before(spans[best][0], s[0])) {
				best = k
			}
		}
		if best < 0 {
			return nil, "", fmt.Errorf("go tool cover counts something outside of functions, at line %d", p[0])
		}
		fns[best].Pieces = append(fns[best].Pieces, p)
	}
	for i := range fns {
		slices.SortFunc(fns[i].Pieces, func(a, b [4]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1], a[2]-b[2], a[3]-b[3]) })
	}
	return fns, code.hash(0, len(src), bodies...), nil
}

var coverPos = regexp.MustCompile(`(?m)^\s*(\d+), (\d+), (0x[0-9a-f]+), // \[\d+\]$`)

// goTests lists the tests of a package, each with the hash of its own code, and the hashes of all else in the files with tests. The coverage
// doesn't count those, so nobody knows which test calls what there. Only another test's own code can't matter, unless something names that.
func goTests(p *goPackage, text func(string) string) (tests []IndexTest, shared []string, err error) {
	type test struct {
		IndexTest
		file, from, to int
		prints         string // what an example has to print, which is in a comment
	}
	var found []test
	var codes []*tokens
	names := map[string]int{}
	for _, l := range [][]string{p.TestGoFiles, p.XTestGoFiles} {
		var files []*ast.File
		fset, at := token.NewFileSet(), map[string]int{}
		for _, n := range l {
			src := text(n)
			f, err := parser.ParseFile(fset, n, src, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, nil, err
			}
			files = append(files, f)
			at[n] = len(codes)
			codes = append(codes, tokensOf([]byte(src)))
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					names[id.Name]++
				}
				return true
			})
		}
		printed, says := map[string]bool{}, map[string]string{} // examples that run
		for _, x := range doc.Examples(files...) {
			printed["Example"+x.Name] = x.Output != "" || x.EmptyOutput
			says["Example"+x.Name] = fmt.Sprint(x.Unordered, x.Output)
		}
		for _, f := range files {
			for _, d := range f.Decls {
				v, ok := d.(*ast.FuncDecl)
				if !ok || v.Recv != nil || v.Body == nil || !goRuns(v, printed) {
					continue
				}
				q := fset.PositionFor(v.Pos(), false)
				found = append(found, test{IndexTest{Name: v.Name.Name, File: q.Filename, Line: q.Line}, at[q.Filename], q.Offset, fset.PositionFor(v.End(), false).Offset, says[v.Name.Name]})
			}
		}
	}
	without := make([][][2]int, len(codes))
	for _, t := range found {
		if names[t.Name] == 1 {
			without[t.file] = append(without[t.file], [2]int{t.from, t.to})
		}
	}
	for i, c := range codes {
		shared = append(shared, c.hash(0, len(c.src), without[i]...))
	}
	for _, t := range found {
		t.own = codes[t.file].hash(t.from, t.to)
		if t.prints != "" {
			t.own = hash([]byte(t.own + "\n" + t.prints))
		}
		// A package and its x_test can both have a test with one name.
		if i := slices.IndexFunc(tests, func(o IndexTest) bool { return o.Name == t.Name }); i >= 0 {
			tests[i].own, tests[i].Twins = hash([]byte(tests[i].own+"\n"+t.own)), true
			continue
		}
		tests = append(tests, t.IndexTest)
	}
	return tests, shared, nil
}

// goRuns tells whether go test runs a function.
func goRuns(f *ast.FuncDecl, printed map[string]bool) bool {
	for prefix, arg := range map[string]string{"Test": "T", "Fuzz": "F", "Example": ""} {
		rest, ok := strings.CutPrefix(f.Name.Name, prefix)
		if r, _ := utf8.DecodeRuneInString(rest); !ok || rest != "" && unicode.IsLower(r) {
			continue
		}
		ps := f.Type.Params.List
		if arg == "" {
			return len(ps) == 0 && printed[f.Name.Name]
		}
		if len(ps) != 1 || len(ps[0].Names) > 1 {
			return false
		}
		s := types.ExprString(ps[0].Type)
		return s == "*"+arg || strings.HasSuffix(s, "."+arg) && s[0] == '*'
	}
	return false
}

// goProgram is the test program of a package.
type goProgram struct {
	ix          *Index
	o           measuring
	dir, exe    string
	at          map[string]map[[4]int]int // the place of each piece in its function, by file as the coverage names it
	fn          map[string]map[[4]int]int
	base, again map[[2]int]int // how often pieces ran without a test
	env         []string

	group  string
	early  bool          // goLog and goStarts are in it
	busy   bool          // something runs in the background before the tests do, or a timer is set
	idle   time.Duration // how long it takes without a test
	waited time.Duration // how long it was watched without one

	build func(exe string) error // without the overlay
	plain *goProgram             // made so, for tests that fail with it
	err   error                  // why that couldn't be made
}

func (golang) program(ix *Index, group string, o measuring) (program, error) {
	i := slices.IndexFunc(ix.Tests, func(t IndexTest) bool { return t.Group == group })
	p := &goProgram{ix: ix, o: o, group: group, dir: filepath.Join(ix.Dir, filepath.FromSlash(ix.Tests[i].Pkg)), exe: filepath.Join(o.work, "it.test"), at: map[string]map[[4]int]int{}, fn: map[string]map[[4]int]int{}}
	c := exec.Command("go", "env", "GOROOT", "GOMODCACHE", "GOFLAGS")
	c.Dir = ix.Dir // it can want another version of Go
	said, err := c.Output()
	if err != nil {
		return nil, err
	}
	l := append(strings.Split(strings.TrimSpace(string(said)), "\n"), "", "", "")
	goroot, goflags := l[0], l[2]
	std, tool, env := goroot, "go", os.Environ()
	if l[1] != "" && inside(l[1], goroot) { // a downloaded Go, whose files it doesn't let anyone replace. By another way to them it does
		std = filepath.Join(o.work, "go")
		if err := os.Symlink(goroot, std); err == nil {
			tool, env = filepath.Join(std, "bin", "go"), append(env, "GOROOT="+std, "GOTOOLCHAIN=local", "PWD="+ix.Dir)
		} else {
			std = goroot
		}
	}
	build := func(exe, tool string, env []string, more ...string) error {
		c := exec.Command(tool, slices.Concat([]string{"test", "-c", "-o", exe, "-covermode=atomic", "-coverpkg=./..."}, more, []string{group})...)
		var out bytes.Buffer
		c.Dir, c.Env, c.Stdout, c.Stderr = ix.Dir, env, &out, &out
		if err := runLimited(c, o.timeout, nil); err != nil {
			return fmt.Errorf("it can't be built: %w\n%s", err, out.String())
		}
		return nil
	}
	p.build = func(exe string) error {
		if err := build(exe, "go", nil); err != nil {
			return err
		}
		return ix.still()
	}
	if !ix.survey.Groups[group].Plain {
		if overlay, err := goOverlay(std, goflags, ix.Dir, o.work); err == nil {
			p.early = build(p.exe, tool, env, overlay) == nil
		}
	}
	if !p.early {
		err = p.build(p.exe)
	} else {
		err = ix.still()
	}
	if err != nil {
		return nil, err
	}
	for i, f := range ix.Fns {
		k := f.Pkg + "/" + filepath.Base(f.File)
		if p.at[k] == nil {
			p.at[k], p.fn[k] = map[[4]int]int{}, map[[4]int]int{}
		}
		for n, x := range f.Pieces {
			p.at[k][x], p.fn[k][x] = n, i
		}
	}
	p.env = append(os.Environ(), "PWD="+p.dir, "PATH="+filepath.Join(goroot, "bin")+string(filepath.ListSeparator)+os.Getenv("PATH")) // as go test does
	return p, nil
}

// still tells whether the code is what the index has. A program that was built has to be of that.
func (ix *Index) still() error {
	for f, s := range ix.text {
		if b, err := os.ReadFile(filepath.Join(ix.Dir, filepath.FromSlash(f))); err != nil || string(b) != s {
			return errMoving
		}
	}
	return nil
}

func (p *goProgram) close() {}

// plainly runs a test that failed once more, in a program with Go's own files in place of those of the overlay, as they could be the
// reason. ok is false if it fails there, too, or if that can't be told.
func (p *goProgram) plainly(t IndexTest) (m measured, ok bool, err error) {
	if p.plain == nil {
		q := *p
		q.o.work = filepath.Join(p.o.work, "plain")
		q.exe, q.early, q.busy, q.waited = filepath.Join(q.o.work, filepath.Base(p.exe)), false, false, 0
		p.plain = &q
		if q.err = os.Mkdir(q.o.work, 0o700); q.err == nil {
			q.err = q.build(q.exe)
		}
		if q.err == nil {
			_, _, q.err = q.start()
		}
	}
	if errors.Is(p.plain.err, errMoving) {
		return m, false, errMoving
	} else if p.plain.err != nil {
		return m, false, nil
	}
	m, err = p.plain.run(t)
	m.blind = true
	return m, err == nil && (m.result == "passed" || m.result == "skipped"), nil
}

// builds compiles the packages and their tests, but links nothing.
func (golang) builds(ix *Index, groups []string, limit time.Duration) map[string]string {
	no := map[string]string{}
	c := exec.Command("go", append([]string{"list", "-e", "-test", "-export", "-json=ImportPath,Error,DepsErrors", "--"}, groups...)...)
	var out, says bytes.Buffer
	c.Dir, c.Stdout, c.Stderr = ix.Dir, &out, &says
	err := runLimited(c, limit, nil)
	seen := map[string]bool{}
	for d := json.NewDecoder(&out); err == nil && d.More(); {
		var p struct {
			ImportPath string
			Error      *struct{ Err string }
			DepsErrors []struct{ Err string }
		}
		if err = d.Decode(&p); err != nil {
			break
		}
		group, ok := strings.CutSuffix(p.ImportPath, ".test")
		if !ok {
			continue
		}
		seen[group] = true
		if p.Error != nil {
			no[group] = p.Error.Err
		} else if p.DepsErrors != nil {
			no[group] = p.DepsErrors[0].Err
		}
		if no[group] != "" {
			no[group] = "it can't be built: " + cut(strings.TrimSpace(no[group]), 2000)
		}
	}
	for _, g := range groups {
		if err != nil || !seen[g] {
			no[g] = strings.TrimSpace(fmt.Sprintf("it can't be built: go list doesn't say whether it can: %v %s", err, cut(says.String(), 300)))
		}
	}
	return no
}

// one runs the program with one test, or with none, and gives how often each piece ran, or nothing if it didn't get to tell. With wait it
// lets that pass before the tests.
func (p *goProgram) one(run string, wait time.Duration) (hits map[[2]int]int, m measured, out string, err error) {
	cover, log, early, starts := filepath.Join(p.o.work, "cover"), filepath.Join(p.o.work, "log"), filepath.Join(p.o.work, "early"), filepath.Join(p.o.work, "starts")
	if err := errors.Join(os.RemoveAll(cover), os.RemoveAll(log), os.RemoveAll(early), os.RemoveAll(starts)); err != nil {
		return nil, m, "", err
	}
	args := []string{"-test.paniconexit0", "-test.v", "-test.run=" + run, "-test.timeout=" + p.o.timeout.String(), "-test.coverprofile=" + cover, "-test.testlogfile=" + log}
	if p.ix.Options.Short {
		args = append(args, "-test.short")
	}
	c := exec.Command(p.exe, args...)
	var b bytes.Buffer
	c.Dir, c.Env, c.Stdout, c.Stderr = p.dir, p.env, &b, &b
	if p.early { // what is in it takes these out again, so that no test sees them
		c.Env = append(slices.Clone(p.env), "CODETRACE_EARLY="+early, "CODETRACE_STARTS="+starts, fmt.Sprint("CODETRACE_WAIT=", int64(wait)))
	}
	began := time.Now()
	no := runLimited(c, p.o.timeout+time.Minute, nil)
	m.took, out = time.Since(began), b.String()
	if no != nil && !errors.As(no, new(*exec.ExitError)) && !errors.As(no, new(overdue)) {
		return nil, m, out, no
	}
	m.result = "passed"
	if no != nil {
		m.result = "failed"
	}
	first, _ := os.ReadFile(early)
	if l, err := os.ReadFile(log); err == nil {
		s, busy := strings.CutSuffix(string(first), "busy\n")
		p.busy = p.busy || busy
		m.reads = p.reads(s + string(l))
	}
	if b, err := os.ReadFile(starts); err == nil {
		l := goStarted(string(b))
		m.starts = p.starts(l)
		for _, s := range l { // Go's log has its name, and not where that is from
			if rel, err := filepath.Rel(p.ix.Dir, s.Path); err == nil && inside(p.ix.repository(), s.Path) && !inside(p.o.work, s.Path) {
				m.reads = append(m.reads, "f "+filepath.ToSlash(rel))
			}
		}
	}
	prof, err := os.ReadFile(cover)
	if err != nil || len(prof) == 0 {
		return nil, m, out, nil
	}
	hits, err = p.hits(string(prof))
	return hits, m, out, err
}

// hits reads a coverage in Go's text format.
func (p *goProgram) hits(prof string) (map[[2]int]int, error) {
	hits := map[[2]int]int{}
	for _, l := range strings.Split(prof, "\n") {
		x := profilePiece.FindStringSubmatch(l)
		if x == nil || p.at[x[1]] == nil { // of a file that the index leaves out
			continue
		}
		var at [4]int
		for i := range at {
			at[i], _ = strconv.Atoi(x[i+2])
		}
		k, ok := p.at[x[1]][at]
		if !ok {
			return nil, fmt.Errorf("the coverage of %s has a piece at %d:%d that the code hasn't. This is a mistake of codetrace", x[1], at[0], at[1])
		}
		n, err := strconv.Atoi(x[6])
		if err != nil {
			return nil, err
		}
		hits[[2]int{p.fn[x[1]][at], k}] += n
	}
	return hits, nil
}

// around gives what runs before and after the tests. The coverage of a test is written before TestMain goes on, so this one is taken when
// the program ends. It only does that when it lists its tests, here none.
func (p *goProgram) around() (map[[2]int]int, error) {
	dir, text := filepath.Join(p.o.work, "around"), filepath.Join(p.o.work, "around.txt")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	c := exec.Command(p.exe, "-test.paniconexit0", "-test.list=^$")
	var b bytes.Buffer
	c.Dir, c.Env, c.Stdout, c.Stderr = p.dir, append(slices.Clone(p.env), "GOCOVERDIR="+dir), &b, &b
	if err := runLimited(c, p.o.timeout, nil); err != nil {
		return nil, err
	}
	c = exec.Command("go", "tool", "covdata", "textfmt", "-i="+dir, "-o="+text)
	c.Dir = p.ix.Dir
	if err := runChild(c); err != nil {
		return nil, err
	}
	prof, err := os.ReadFile(text)
	if err != nil {
		return nil, err
	}
	hits, err := p.hits(string(prof))
	if err == nil && len(hits) == 0 && len(p.base) > 0 {
		err = errors.New("it has no coverage")
	}
	return hits, err
}

var profilePiece = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)

// reads are the files and variables that a test looked at, as Go's own cache of test results has them. Those outside of the repository
// don't count.
func (p *goProgram) reads(log string) (out []string) {
	top, pwd := p.ix.repository(), p.dir
	for _, l := range strings.Split(log, "\n") {
		op, name, ok := strings.Cut(l, " ")
		if !ok || strings.ContainsAny(name, "\r\n") {
			continue
		}
		if op == "getenv" {
			if name != "PWD" { // it's ours
				out = append(out, "e "+name)
			}
			continue
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(pwd, name)
		}
		if op == "chdir" {
			pwd = name
			continue
		}
		rel, err := filepath.Rel(p.ix.Dir, name)
		if err != nil || !inside(top, name) || inside(p.o.work, name) {
			continue
		}
		switch op {
		case "open":
			out = append(out, "f "+filepath.ToSlash(rel))
		case "stat":
			out = append(out, "x "+filepath.ToSlash(rel))
		}
	}
	return out
}

func (p *goProgram) start() (m measured, _ []IndexTest, err error) {
	var out string
	if p.base, m, out, err = p.one("^$", 0); err != nil {
		return m, nil, err
	}
	if p.base == nil {
		return m, nil, fmt.Errorf("it doesn't come to its end without a test, so nobody can tell what a test of it adds:\n%s", ends(out))
	}
	p.idle = m.took
	var more measured
	if p.again, more, _, err = p.one("^$", 200*time.Millisecond); err != nil {
		return m, nil, err
	}
	m.reads, m.starts, m.told, m.blind = append(m.reads, more.reads...), oneEach(slices.Concat(m.starts, more.starts)), true, !p.early
	p.waited = 200 * time.Millisecond
	if p.busy {
		if err := p.watch(time.Second); err != nil {
			return m, nil, err
		}
	}
	var ran, odd [][2]int
	for k, n := range p.base {
		if n != p.again[k] {
			odd = append(odd, k)
		} else if n > 0 {
			ran = append(ran, k)
		}
	}
	after, err := p.around()
	m.open = err != nil
	for k, n := range after {
		if n > 0 && p.base[k] == 0 && p.again[k] == 0 {
			ran = append(ran, k)
		}
	}
	m.ran, m.maybe = p.parts(ran), p.parts(odd)
	return m, nil, nil
}

// watch lets the program wait without a test. What runs more often then does so by itself, so when it runs during a test, nobody can tell
// whether that called it.
func (p *goProgram) watch(d time.Duration) error {
	d = min(d, p.o.timeout/2)
	if d <= p.waited {
		return nil
	}
	hits, _, _, err := p.one("^$", d)
	for k, n := range hits {
		if n != p.base[k] {
			p.again[k] = n
		}
	}
	p.waited = d
	return err
}

func (p *goProgram) run(t IndexTest) (measured, error) {
	hits, m, out, err := p.one("^"+regexp.QuoteMeta(t.Name)+"$", 0)
	if own := m.took - p.idle; err == nil && (p.busy || !p.early) && own > p.waited {
		err = p.watch(own + own/4 + 100*time.Millisecond)
	}
	if err != nil {
		return m, err
	}
	how, skips, all := "", 0, 0
	for _, x := range regexp.MustCompile(`(?m)--- (PASS|FAIL|SKIP): `+regexp.QuoteMeta(t.Name)+` \(`).FindAllStringSubmatch(out, -1) {
		how = x[1] // the last is the test's own, others are of what it started
		if all++; how == "SKIP" {
			skips++
		}
	}
	if t.Twins && skips < all && how == "SKIP" { // the other one ran
		how = "PASS"
	}
	switch {
	case how == "" && m.result == "passed":
		m.result, m.why = "", "the program doesn't have this test"
		return m, nil
	case m.result == "failed" && strings.Contains(out, "panic: test timed out after "):
		m.why = "it was stopped after " + brisk(p.o.timeout) + ", the time limit"
		return m, nil // it can have a coverage, which ends where it was stopped
	case m.result == "failed":
		if p.early {
			if x, ok, err := p.plainly(t); ok || err != nil {
				return x, err
			}
		}
		m.why = cut(why(out), 1000)
	case how == "SKIP":
		m.result, m.why = "skipped", cut(why(out), 300)
	}
	if hits == nil {
		m.why = strings.TrimSuffix("it left no coverage, as the program ended too early: "+m.why, ": ")
		return m, nil
	}
	m.told = true
	var ran, maybe [][2]int
	for k, n := range hits {
		if a, b := p.base[k], p.again[k]; a != b { // what the start does isn't the same each time
			if n > 0 {
				maybe = append(maybe, k)
			}
		} else if n > a && a > 0 && !p.early { // it isn't known whether something runs in the background
			maybe = append(maybe, k)
		} else if n > a {
			ran = append(ran, k)
		}
	}
	m.ran, m.maybe = p.parts(ran), p.parts(maybe)
	return m, nil
}

func (p *goProgram) parts(l [][2]int) []part { return partsOf(p.ix, l) }

// partsOf groups pieces, each a function and the place in it, by function.
func partsOf(ix *Index, l [][2]int) (out []part) {
	slices.SortFunc(l, func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) })
	for i := 0; i < len(l); {
		x := part{l[i][0]}
		for ; i < len(l) && l[i][0] == x[0]; i++ {
			x = append(x, l[i][1])
		}
		if len(x)-1 == len(ix.Fns[x[0]].Pieces) {
			x = x[:1]
		}
		out = append(out, x)
	}
	return
}
