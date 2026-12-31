package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"
)

//go:embed rt.go.txt
var runtimeSrc []byte

//go:embed rt_objects.go.txt
var objectsSrc []byte

//go:embed rt_noobjects.go.txt
var noObjectsSrc []byte

// golang rewrites the source of a module. The copies go through -overlay.
type golang struct{}

var goLanguage = Language{
	Lang: Lang{ID: "go", Name: "Go", PkgSep: "/", Task: "goroutine", Panicked: "panicked", Nothing: []string{"nil"}, Syntax: map[string]Syntax{"go": {
		Keywords: strings.Fields("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var"),
		Line:     []string{"//"},
		Block:    [][2]string{{"/*", "*/"}},
		Strings:  []Quote{{Open: "\"", Close: "\"", Escape: true}, {Open: "`", Close: "`", Lines: true}, {Open: "'", Close: "'", Escape: true, Char: true}},
	}}},
	Detect:     []string{"go.mod"},
	flows:      true,
	BuildFiles: []string{"go\\.(mod|sum|work|work\\.sum)", "vendor/.*", "[^/]*\\.syso"}, // the linker takes those along
	TestFiles:  []string{"testdata/.*", "[^/]*_test\\.go"},

	plainEnv: []string{"GOPATH|GOROOT|GOCACHE|GOMODCACHE|GOBIN|GOENV|GOPROXY|GOPRIVATE|GONOPROXY|GONOSUMDB|GONOSUMCHECK|GOSUMDB|GOINSECURE|GOAUTH|GOVCS|GOTELEMETRY\\w*"},
	toldEnv:  []string{"CGO_\\w+|GO(OS|ARCH|ARM|ARM64|AMD64|386|DEBUG|MAXPROCS|GC|MEMLIMIT|EXPERIMENT|TOOLCHAIN|RACE|TRACEBACK|FIPS140|WORK|FLAGS)"},
	setEnv:   map[string]string{"GOFLAGS": "-tags="}, // or a value from go env -w would count
	env: func(k, v string) (string, bool) {
		switch k {
		case "GOFLAGS": // could swap any file. The tags are the build's choice
			if m := tagsFlag.FindStringSubmatch(v); m != nil {
				return "-tags=" + m[1], true
			}
			return "-tags=", true
		case "GOWORK":
			return v, v == "off"
		}
		return v, true
	},
	settings: func(dir string) map[string]string {
		m := map[string]string{}
		c := exec.Command("go", "env", "-json", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOWORK", "GOEXPERIMENT")
		c.Dir = dir
		if b, err := c.Output(); err != nil || json.Unmarshal(b, &m) != nil {
			return nil
		}
		if m["GOFLAGS"] == "-tags=" {
			delete(m, "GOFLAGS")
		}
		return m
	},
	elsewhere: func(name string, b []byte) (to []string) {
		if n := path.Base(name); n == "go.mod" || n == "go.work" {
			for _, m := range replaced.FindAllStringSubmatch(string(b), -1) {
				to = append(to, m[1])
			}
		}
		return
	},
}

var tagsFlag = regexp.MustCompile(`(?:^|\s)--?tags=(\S*)`)
var replaced = regexp.MustCompile(`(?m)^\s*(?:(?:replace\s+)?[^\s/]\S*(?:\s+v\S+)?\s*=>|use\b|)\s*"?(/[^/\s"][^\s"]*|\.\.?(?:/[^\s"]*)?)(?:"|\s|$)`)

func (golang) name() string                { return goLanguage.ID }
func (golang) language() (Language, error) { return goLanguage, nil }

// goSession is one recording of a Go module.
type goSession struct {
	*goModule
	r     Request
	pkgs  []string // those that have the test
	cover string   // Go's coverage file
}

func (golang) begin(r Request) (session, error) {
	var hide *regexp.Regexp
	var err error
	if r.RE2 != "" {
		if hide, err = regexp.Compile("(?i)" + r.RE2); err != nil {
			return nil, err
		}
	}
	if r.Pkg == "" {
		r.Pkg = "./..."
	}
	s := &goSession{r: r, cover: filepath.Join(r.Work, "cov")}
	key := strings.Join(append([]string{r.Dir, r.RE2}, r.Files...), "\x00")
	if a := r.again; a != nil {
		if p, ok := a.made[a.code+"\x00"+key].(*prepared); ok {
			if s.goModule, err = p.in(r.Work); err != nil {
				return nil, err
			}
		}
	}
	if s.goModule == nil {
		if s.goModule, err = instrument(r, hide); err != nil {
			return nil, err
		}
		if a := r.again; a != nil {
			p, err := s.goModule.prepared(r.Work)
			if err != nil {
				return nil, err
			}
			a.made[a.code+"\x00"+key] = p
		}
	}
	s.Command = "go test -run " + r.Run + " " + r.Pkg
	// Only the packages that have the test: another one's test binary runs the init code
	// of what it imports, which has nothing to do with this test.
	if a := r.again; a != nil {
		in := a.code + "\x00" + key + "\x00\x00" + r.Pkg + "\x00" + r.Run
		if l, ok := a.made[in].([]string); ok {
			s.pkgs = l
			return s, nil
		}
		defer func() {
			if err == nil {
				a.made[in] = s.pkgs
			}
		}()
	}
	s.pkgs, err = withTest(r.Dir, r.Pkg, r.Run)
	return s, err
}

// test runs go test. A build error is one, a test that fails isn't.
func (s *goSession) test(record bool) (x said, err error) {
	r := s.r
	how, env := []string{"-covermode=atomic", "-coverpkg=./...", "-coverprofile=" + s.cover}, os.Environ()
	if record {
		how = []string{"-vet=off", "-p=1", "-overlay", s.overlay}
		env = append(env, "ZZTRACE="+filepath.Join(r.Out, "events"), "ZZMOD="+s.Module, "ZZPATH="+s.path, "ZZDIR="+r.Dir, "ZZREDACT="+r.RE2, "ZZCALLS="+strconv.Itoa(r.Calls), "ZZOBJECTS="+strconv.Itoa(r.Objects))
	}
	c := exec.Command("go", slices.Concat([]string{"test", "-timeout", r.limit().String(), "-count=1", "-run", r.Run}, how, s.pkgs)...)
	var out bytes.Buffer
	c.Dir, c.Env, c.Stdout, c.Stderr = r.Dir, env, &out, &out
	x.Test = "passed"
	if err := runLimited(c, r.limit()+5*time.Minute, nil); err != nil { // go test stops the test, and has to build it before
		b := out.Bytes()
		if errors.As(err, new(overdue)) {
			return x, fmt.Errorf("go test didn't end: %s\n%s", err, b)
		}
		if bytes.Contains(b, []byte("[build failed]")) || bytes.Contains(b, []byte("[setup failed]")) {
			return x, fmt.Errorf("%s", b)
		}
		x = said{Test: "failed", Late: bytes.Contains(b, []byte("panic: test timed out after ")), Message: why(string(b)), Output: string(b)}
		for _, m := range failedTest.FindAllSubmatch(b, -1) {
			x.Failed = append(x.Failed, string(m[1]))
		}
	}
	return x, nil
}

var failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)

func (s *goSession) finish(check bool) (*Program, *Coverage, error) {
	b, err := os.ReadFile(s.cover)
	if err != nil || !check { // a test that ends the process leaves none
		return s.Program, nil, nil
	}
	return s.Program, s.profile(string(b)), nil
}

// withTest lists the packages of a pattern that have a matching test.
func withTest(dir, pattern, run string) ([]string, error) {
	// Only the part before a slash is about top-level tests.
	top := func(string) bool { return true }
	if i := strings.IndexByte(run, '/'); i < 0 || !strings.ContainsAny(run, "|([") {
		if i >= 0 {
			run = run[:i]
		}
		re, err := regexp.Compile(run)
		if err != nil {
			return nil, err
		}
		top = re.MatchString
	}
	c := exec.Command("go", "list", "-e", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles", pattern)
	c.Dir, c.Stderr = dir, os.Stderr
	b, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s: %w", pattern, err)
	}
	var out []string
	for d := json.NewDecoder(bytes.NewReader(b)); d.More(); {
		var p struct {
			ImportPath, Dir           string
			TestGoFiles, XTestGoFiles []string
		}
		if err := d.Decode(&p); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(append(p.TestGoFiles, p.XTestGoFiles...), func(n string) bool {
			f, _ := parser.ParseFile(token.NewFileSet(), filepath.Join(p.Dir, n), nil, parser.SkipObjectResolution)
			return f != nil && slices.ContainsFunc(f.Decls, func(d ast.Decl) bool {
				fn, ok := d.(*ast.FuncDecl)
				return ok && fn.Recv == nil && testName.MatchString(fn.Name.Name) && top(fn.Name.Name)
			})
		}) {
			out = append(out, p.ImportPath)
		}
	}
	if out == nil {
		return nil, fmt.Errorf("no test matches -run %s in %s", run, pattern)
	}
	return out, nil
}

var testName = regexp.MustCompile("^(Test|Example|Fuzz)")

var profileLine = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)

// profile turns Go's coverage file into blocks.
func (m *goModule) profile(s string) *Coverage {
	c, seen := &Coverage{Tool: "Go's coverage", Blocks: []Block{}}, map[string]int{}
	for _, l := range strings.Split(s, "\n") {
		if x := profileLine.FindStringSubmatch(l); x != nil {
			b := Block{File: strings.TrimPrefix(x[1], m.path+"/"), Cols: []int{0}, Counts: true}
			b.Line, _ = strconv.Atoi(x[2])
			b.Cols[0], _ = strconv.Atoi(x[3])
			b.Hits, _ = strconv.Atoi(x[6])
			if f := m.claims[b.File]; f != "" {
				b.File = f
			}
			if ls := strings.Split(m.Files[b.File], "\n"); x[2] == x[4] && x[3] == x[5] && b.Line <= len(ls) && b.Cols[0] > 0 && strings.HasPrefix(ls[b.Line-1][min(b.Cols[0]-1, len(ls[b.Line-1])):], "{") {
				b.Cols[0]++ // nothing is before a label: it means the inside of the function, but says where that opens
			}
			at := fmt.Sprint(b.File, b.Line, b.Cols) // each test binary has blocks of its own
			if i, ok := seen[at]; ok {
				c.Blocks[i].Hits += b.Hits
				continue
			}
			seen[at] = len(c.Blocks)
			c.Blocks = append(c.Blocks, b)
		}
	}
	return c
}

// goModule is a program with what only this adapter needs to know of it.
type goModule struct {
	*Program
	path    string            // import path of the traced directory
	overlay string            // file for -overlay
	claims  map[string]string // file names that //line comments claim, and the profile takes over, with the real ones
}

// prepared is an instrumented module without the directory that it was written to. Most of the time for a small test goes into reading
// the module with all that it imports.
type prepared struct {
	goModule
	files, overlay map[string]string // by name in the directory, and names there by what they replace
}

func (m *goModule) prepared(dir string) (*prepared, error) {
	p := &prepared{goModule: goModule{Program: deepCopy(m.Program), path: m.path, claims: maps.Clone(m.claims)}, files: map[string]string{}, overlay: map[string]string{}}
	b, err := os.ReadFile(m.overlay)
	if err != nil {
		return nil, err
	}
	var o struct{ Replace map[string]string }
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, err
	}
	for from, to := range o.Replace {
		b, err := os.ReadFile(to)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(to)
		p.files[name], p.overlay[from] = string(b), name
	}
	return p, nil
}

// in writes it to another directory.
func (p *prepared) in(dir string) (*goModule, error) {
	m := &goModule{Program: deepCopy(p.Program), path: p.path, claims: maps.Clone(p.claims), overlay: filepath.Join(dir, "overlay.json")}
	for name, s := range p.files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			return nil, err
		}
	}
	at := map[string]string{}
	for from, name := range p.overlay {
		at[from] = filepath.Join(dir, name)
	}
	b, err := json.Marshal(map[string]any{"Replace": at})
	if err != nil {
		return nil, err
	}
	return m, os.WriteFile(m.overlay, b, 0o600)
}

// deepCopy copies a value with all that it leads to. What isn't exported is only copied itself.
func deepCopy[T any](v T) T {
	var of func(reflect.Value) reflect.Value
	of = func(v reflect.Value) reflect.Value {
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				out.Set(reflect.New(v.Type().Elem()))
				out.Elem().Set(of(v.Elem()))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					out.Field(i).Set(of(v.Field(i)))
				}
			}
		case reflect.Slice:
			if !v.IsNil() {
				out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
				for i := range v.Len() {
					out.Index(i).Set(of(v.Index(i)))
				}
			}
		case reflect.Map:
			if !v.IsNil() {
				out.Set(reflect.MakeMapWithSize(v.Type(), v.Len()))
				for i := v.MapRange(); i.Next(); {
					out.SetMapIndex(i.Key(), of(i.Value()))
				}
			}
		}
		return out
	}
	return of(reflect.ValueOf(&v).Elem()).Interface().(T)
}

type ins struct {
	off int
	s   string
	cut int // so much of the source after it becomes blanks
}

// instrument reads the module and writes instrumented copies to tmp, with an overlay file that swaps them in.
func instrument(r Request, hide *regexp.Regexp) (*goModule, error) {
	abs, tmp, ours := r.Dir, r.Work, map[string]bool{}
	for _, f := range r.Files {
		ours[f] = true
	}
	cfg := &packages.Config{Dir: abs, Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
		packages.NeedTypesInfo | packages.NeedModule | packages.NeedImports | packages.NeedDeps}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	if packages.PrintErrors(pkgs) > 0 {
		return nil, fmt.Errorf("the module does not compile")
	}
	t := &Program{Files: map[string]string{}, Refs: map[string][][4]int{}}
	m := &goModule{Program: t, claims: map[string]string{}}
	ov, root := map[string]string{}, ""
	defs, recorded, names := map[types.Object]int{}, map[*ast.File]string{}, readsAgain(pkgs)
	spans := bytes.NewBufferString("\nvar long = map[string]int{")
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		t.Module, root = p.Module.Path, p.Module.Dir
		zz := beginning(p)
		for _, f := range p.Syntax {
			full := p.Fset.PositionFor(f.Pos(), false).Filename
			rel, err := filepath.Rel(abs, full)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			rel = filepath.ToSlash(rel)
			if ast.IsGenerated(f) || !ours[rel] {
				continue
			}
			src, err := os.ReadFile(full)
			if err != nil {
				return nil, err
			}
			t.Files[rel] = string(src)
			refs(t, p, f, rel, abs, defs)
			cgo := false
			for _, im := range f.Imports {
				cgo = cgo || im.Path.Value == `"C"`
			}
			if cgo {
				continue
			}
			for tf, l := p.Fset.File(f.Pos()), 1; l <= tf.LineCount(); l++ {
				if x, err := filepath.Rel(abs, tf.PositionFor(tf.LineStart(l), true).Filename); err == nil && x != filepath.FromSlash(rel) {
					m.claims[filepath.ToSlash(x)] = rel
				}
			}
			for l, z := range long(p.Fset, f) {
				fmt.Fprintf(spans, "%q: %d, ", rel+":"+strconv.Itoa(l), z)
			}
			q := filepath.Join(tmp, strings.ReplaceAll(rel, "/", "__"))
			if err := os.WriteFile(q, rewrite(t, p, f, rel, zz, src, hide, names), 0o600); err != nil {
				return nil, err
			}
			ov[full], recorded[f] = q, rel
		}
	}
	if root == "" {
		return nil, fmt.Errorf("no package of a module in %s", abs)
	}
	if x, err := filepath.EvalSymlinks(root); err == nil {
		root = x
	}
	sub, err := filepath.Rel(root, abs)
	if err != nil {
		return nil, err
	}
	spans.WriteString("}\n")
	t.Flow = flowOf(t, pkgs, recorded, names, hide, abs, root)
	m.path = path.Join(t.Module, filepath.ToSlash(sub))
	rt := filepath.Join(tmp, "zz_rt.go")
	if err := os.WriteFile(rt, slices.Concat(runtimeSrc, []byte(secrets(t, hide)), spans.Bytes()), 0o600); err != nil {
		return nil, err
	}
	ov[filepath.Join(root, "zztrace", "rt.go")] = rt
	for name, src := range map[string][]byte{"objects.go": objectsSrc, "noobjects.go": noObjectsSrc} {
		f := filepath.Join(tmp, "zz_"+name)
		if err := os.WriteFile(f, src, 0o600); err != nil {
			return nil, err
		}
		ov[filepath.Join(root, "zztrace", name)] = f
	}
	t.Objects = tellsObjects(abs)
	b, _ := json.Marshal(map[string]any{"Replace": ov})
	m.overlay = filepath.Join(tmp, "overlay.json")
	return m, os.WriteFile(m.overlay, b, 0o600)
}

// long finds the statements over several lines: for each line but the last, which that is. Go says in which order it calls
// functions there, but not when it looks at variables and elements. So when one panics, the lines below can have run or not.
func long(fset *token.FileSet, f *ast.File) map[int]int {
	last := map[int]int{}
	put := func(a, z token.Pos) {
		x, y := fset.PositionFor(a, false).Line, fset.PositionFor(z, false).Line
		for l := x; l < y; l++ {
			last[l] = y
		}
		delete(last, y)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.IfStmt:
			put(v.Pos(), v.Cond.End())
		case *ast.ForStmt:
			put(v.Pos(), v.Body.Lbrace)
		case *ast.RangeStmt:
			put(v.Pos(), v.X.End())
		case *ast.SwitchStmt:
			put(v.Pos(), v.Body.Lbrace)
		case *ast.TypeSwitchStmt:
			put(v.Pos(), v.Body.Lbrace)
		case *ast.CaseClause:
			put(v.Pos(), v.Colon)
		case *ast.BlockStmt, *ast.LabeledStmt, *ast.SelectStmt, *ast.CommClause:
		case ast.Stmt:
			put(v.Pos(), v.End())
		}
		return true
	})
	return last
}

// secrets tells the runtime which parameters and results to redact, which functions, and with which segment one starts.
// It doesn't know their names.
func secrets(t *Program, hide *regexp.Regexp) string {
	var b strings.Builder
	b.WriteString("\nvar entry = []int{")
	for _, f := range t.Fns {
		fmt.Fprintf(&b, "%d, ", f.Seg)
	}
	b.WriteString("}\nvar secrets = map[int][2][]int{")
	var hushed []string
	for i, f := range t.Fns {
		var at [2][]string
		all := secret(hide, f.Name)
		if all {
			hushed = append(hushed, strconv.Itoa(i)+": true")
		}
		for k, names := range [][]string{f.Params, f.Results} {
			for j, n := range names {
				if k == 1 && all || n != "" && secret(hide, n) {
					at[k] = append(at[k], strconv.Itoa(j))
				}
			}
		}
		if at[0] != nil || at[1] != nil {
			fmt.Fprintf(&b, "%d: {{%s}, {%s}}, ", i, strings.Join(at[0], ", "), strings.Join(at[1], ", "))
		}
	}
	return b.String() + "}\nvar hushed = map[int]bool{" + strings.Join(hushed, ", ") + "}\n"
}

// named is a function's name as Fn has it: a method's comes after its type's.
func named(o types.Object) string {
	if fn, ok := o.(*types.Func); ok && fn.Signature().Recv() != nil {
		rt := fn.Signature().Recv().Type()
		if pt, ok := rt.(*types.Pointer); ok {
			rt = pt.Elem()
		}
		if nt, ok := rt.(*types.Named); ok {
			return nt.Obj().Name() + "." + o.Name()
		}
	}
	return o.Name()
}

func declName(d *ast.FuncDecl) string {
	if d.Recv != nil && len(d.Recv.List) > 0 {
		return strings.TrimPrefix(types.ExprString(d.Recv.List[0].Type), "*") + "." + d.Name.Name
	}
	return d.Name.Name
}

// rootVar is the variable that an expression such as x.y.z begins with.
func rootVar(info *types.Info, e ast.Expr) types.Object {
	for {
		switch v := e.(type) {
		case *ast.SelectorExpr:
			e = v.X
		case *ast.Ident:
			return info.ObjectOf(v)
		default:
			return nil
		}
	}
}

// givenOut has the variables whose values the functions that are to be redacted return or panic with.
func givenOut(info *types.Info, f *ast.File, hide *regexp.Regexp) map[types.Object]bool {
	out := map[types.Object]bool{}
	mark := func(n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := info.ObjectOf(id).(*types.Var); ok {
					out[v] = true
				}
			}
			return true
		})
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil || !secret(hide, declName(fd)) {
			continue
		}
		ast.Inspect(fd, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.FuncType:
				if v.Results != nil {
					mark(v.Results)
				}
			case *ast.ReturnStmt:
				mark(v)
			case *ast.CallExpr:
				if isBuiltin(info, v, "panic") {
					mark(v)
				}
			case *ast.AssignStmt:
				if len(v.Rhs) == 1 && isBuiltin(info, v.Rhs[0], "recover") {
					mark(v)
				}
			}
			return true
		})
	}
	return out
}

func isBuiltin(info *types.Info, e ast.Expr, name string) bool {
	if c, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok {
			b, ok := info.Uses[id].(*types.Builtin)
			return ok && b.Name() == name
		}
	}
	return false
}

// hushes tells whether a value is what a function that is to be redacted returned, or a part of it.
func hushes(info *types.Info, e ast.Expr, hide *regexp.Regexp) bool {
	for {
		switch v := e.(type) {
		case *ast.ParenExpr:
			e = v.X
		case *ast.StarExpr:
			e = v.X
		case *ast.UnaryExpr:
			e = v.X
		case *ast.SelectorExpr:
			e = v.X
		case *ast.IndexExpr:
			e = v.X
		case *ast.SliceExpr:
			e = v.X
		case *ast.TypeAssertExpr:
			e = v.X
		case *ast.CallExpr:
			if info.Types[v.Fun].IsType() && len(v.Args) == 1 {
				e = v.Args[0]
				continue
			}
			fun := ast.Unparen(v.Fun)
			switch x := fun.(type) {
			case *ast.IndexExpr:
				fun = x.X
			case *ast.IndexListExpr:
				fun = x.X
			}
			if _, ok := fun.(*ast.CallExpr); ok { // what a function that it gave out returns
				e = fun
				continue
			}
			if s, ok := fun.(*ast.SelectorExpr); ok {
				fun = s.Sel
			}
			id, ok := fun.(*ast.Ident)
			return ok && info.Uses[id] != nil && secret(hide, named(info.Uses[id]))
		default:
			return false
		}
	}
}

func refs(t *Program, p *packages.Package, f *ast.File, rel, abs string, defs map[types.Object]int) {
	qual := func(q *types.Package) string { return q.Name() }
	ast.Inspect(f, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		o := p.TypesInfo.Uses[id]
		if o == nil || o.Pkg() == nil {
			return true
		}
		if _, isPkg := o.(*types.PkgName); isPkg {
			return true
		}
		k, ok := defs[o]
		if !ok {
			d := Def{Kind: kind(o), Sig: types.ObjectString(o, qual)}
			pos := p.Fset.PositionFor(o.Pos(), false)
			if r, err := filepath.Rel(abs, pos.Filename); err == nil && !strings.HasPrefix(r, "..") && pos.IsValid() {
				d.File, d.Line = filepath.ToSlash(r), pos.Line
			} else {
				d.URL = "https://pkg.go.dev/" + o.Pkg().Path() + "#" + named(o)
			}
			k = len(t.Defs)
			defs[o] = k
			t.Defs = append(t.Defs, d)
		}
		x := p.Fset.PositionFor(id.Pos(), false)
		t.Refs[rel] = append(t.Refs[rel], [4]int{x.Line, x.Column, len(id.Name), k})
		return true
	})
}

// kind says what a name stands for, in the words that all languages share.
func kind(o types.Object) string {
	switch v := o.(type) {
	case *types.TypeName:
		return "type"
	case *types.Func, *types.Builtin:
		return "func"
	case *types.Const, *types.Label:
		return "const"
	case *types.Var:
		if v.IsField() {
			return "field"
		}
		return "var"
	}
	return ""
}

// own stands for the beginning of the names that rewrite puts into the code, such as "\x00f". The code can hide any name that it uses,
// also those of Go itself, such as any and true. So rewrite puts in only names of its own, with a beginning that the package doesn't have.
const own = "\x00"

// beginning is that of the names that are put into a package.
func beginning(p *packages.Package) string {
	b := "zz"
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				for strings.HasPrefix(id.Name, b) {
					b += "z"
				}
			}
			return true
		})
	}
	return b
}

func rewrite(t *Program, p *packages.Package, f *ast.File, rel, zz string, src []byte, hide *regexp.Regexp, names *again) []byte {
	fset := p.Fset
	kept := givenOut(p.TypesInfo, f, hide)
	held := holdersOf(p, f)
	head := headsOf(p, f, held)
	var set ast.Stmt // whose values are logged right after it
	off := func(x token.Pos) int { return fset.PositionFor(x, false).Offset }
	lc := func(x token.Pos) [2]int { q := fset.PositionFor(x, false); return [2]int{q.Line, q.Column} }
	line := func(x token.Pos) int { return fset.PositionFor(x, false).Line }
	var is []ins
	add := func(x token.Pos, s string) { is = append(is, ins{off(x), s, 0}) }
	cut := func(x token.Pos, n int) { is = append(is, ins{off(x), "", n}) }
	add(f.Name.End(), "; import \x00_ "+strconv.Quote(t.Module+"/zztrace"))
	uid := 0
	deferred := map[*ast.FuncLit]bool{}
	joined := map[*ast.FuncLit]string{}

	var pure func(e ast.Expr) string
	pure = func(e ast.Expr) string {
		switch v := e.(type) {
		case *ast.Ident:
			if v.Name != "_" {
				return v.Name
			}
		case *ast.SelectorExpr:
			if x := pure(v.X); x != "" {
				return x + "." + v.Sel.Name
			}
		}
		return ""
	}
	// vals logs those of es that keep wants, or all, right after they were assigned. from is where that came from.
	vals := func(ln int, from []ast.Expr, keep func(ast.Expr) bool, es ...ast.Expr) string {
		var a []string
		hush := slices.ContainsFunc(from, func(e ast.Expr) bool { return hushes(p.TypesInfo, e, hide) })
		caught := hide != nil && len(from) == 1 && isBuiltin(p.TypesInfo, from[0], "recover")
		for _, e := range es {
			if e == nil || keep != nil && !keep(e) {
				continue
			}
			if tt := p.TypesInfo.TypeOf(e); tt != nil {
				if _, fn := tt.Underlying().(*types.Signature); fn {
					continue
				}
			}
			if n := pure(e); n != "" && names.same(p.TypesInfo, es, e, from...) {
				v := n
				if hush || kept[rootVar(p.TypesInfo, e)] {
					v = "\x00_.Hidden{}"
				} else if caught {
					v = "\x00_.Caught(" + n + ")"
				} else if held.shared(e) {
					v = "\x00_.At{&" + n + "}"
				}
				if of, path := held.set(set, e); of != "" && !caught {
					if v == n {
						v = "&" + n
					}
					v = fmt.Sprintf("\x00_.Set{%s, %s, %q}", v, of, path)
				}
				a = append(a, strconv.Quote(n)+", "+v)
			}
		}
		if a == nil {
			return ""
		}
		return fmt.Sprintf("\x00_.V(\x00f, %d, %s); ", ln, strings.Join(a, ", "))
	}
	stmtVals := func(s ast.Stmt, keep func(ast.Expr) bool) string {
		set = s
		defer func() { set = nil }()
		switch v := s.(type) {
		case *ast.AssignStmt:
			return vals(line(v.Pos()), v.Rhs, keep, v.Lhs...)
		case *ast.IncDecStmt:
			return vals(line(v.Pos()), nil, keep, v.X)
		case *ast.DeclStmt:
			if g, ok := v.Decl.(*ast.GenDecl); ok && g.Tok == token.VAR {
				var es, from []ast.Expr
				for _, sp := range g.Specs {
					if vs := sp.(*ast.ValueSpec); len(vs.Values) > 0 {
						from = append(from, vs.Values...)
						for _, n := range vs.Names {
							es = append(es, n)
						}
					}
				}
				return vals(line(v.Pos()), from, keep, es...)
			}
		}
		return ""
	}
	// apart opens a block before a statement, whose label goes next to what is left of it. That comes after the returned text.
	apart := func(s ast.Stmt, at token.Pos) string {
		add(at, "{ ")
		add(s.End(), " }")
		if l := head.labels[s]; l != nil && l.leaves {
			cut(l.Label.Pos(), len(l.Label.Name))
			cut(l.Colon, 1)
			return l.Label.Name + ": "
		}
		return ""
	}
	splits := func(s ast.Stmt) (y bool) {
		ast.Inspect(s, func(n ast.Node) bool {
			switch n.(type) {
			case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit, *ast.LabeledStmt:
				y = true
			}
			return !y
		})
		return
	}
	// list registers the straight-line segments of a statement list.
	list := func(fn int, open, end token.Pos, ss []ast.Stmt, begin, pre string) int {
		first := len(t.Segs)
		t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(open), B: lc(end)})
		cur := first
		if begin != "" {
			add(open, fmt.Sprintf(" \x00_.%s(\x00f, %d); %s", begin, cur, pre))
		}
		for i, s := range ss {
			inner, at, from := s, s.Pos(), s.Pos()
			for l, ok := inner.(*ast.LabeledStmt); ok; l, ok = inner.(*ast.LabeledStmt) {
				inner = l.Stmt
				switch inner.(type) {
				case *ast.LabeledStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt: // it names these for break and continue
					if k := head.labels[inner]; k == nil || k.leaves {
						continue
					}
					from = inner.Pos() // Go's coverage doesn't count here
				}
				at = l.Colon + 1 // where a goto comes in
			}
			begin := func(at, from token.Pos) {
				t.Segs[cur].B = lc(from)
				cur = len(t.Segs)
				t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(from), B: lc(end)})
				add(at, fmt.Sprintf(" \x00_.B(\x00f, %d); ", cur))
			}
			if after := i > 0 && splits(ss[i-1]); after && from != s.Pos() {
				begin(s.Pos(), s.Pos())
				begin(at, from)
			} else if after || at != s.Pos() {
				begin(at, from)
			}
			if g, ok := s.(*ast.GoStmt); ok {
				uid++
				l, lit := g.Call.Fun.(*ast.FuncLit)
				at := fmt.Sprintf("%s:%d", rel, line(g.Pos()))
				if lit {
					v := fmt.Sprintf("\x00g%d", uid)
					joined[l] = v
					add(s.Pos(), fmt.Sprintf("%s := \x00_.Go(\x00f, %d, %q, 1); ", v, line(g.Pos()), at))
				} else {
					add(s.Pos(), fmt.Sprintf("\x00_.Go(\x00f, %d, %q, 0); ", line(g.Pos()), at))
				}
			}
			if _, ok := inner.(*ast.DeferStmt); ok {
				add(s.End(), "; defer \x00_.D(\x00f)")
			}
			if v := stmtVals(s, nil); v != "" {
				add(s.End(), "; "+strings.TrimSuffix(v, "; "))
			}
		}
		return first
	}

	asks := func(log string) string { return strings.TrimSuffix(log, "; ") + " == 0" }
	ats := func(want logTime, rest []ast.Node) func(ast.Expr) bool {
		return func(e ast.Expr) bool { return head.when(e, rest...) == want }
	}
	pres := map[ast.Node]string{} // what a block logs when it starts
	// ifHead logs what the head of an if assigns, of which those that have to wait are for its blocks.
	ifHead := func(v *ast.IfStmt) {
		if v.Init == nil {
			return
		}
		rest := ifRest(v)
		if x := stmtVals(v.Init, ats(logSoon, rest)); x != "" {
			add(v.Cond.Pos(), asks(x)+" && (")
			add(v.Cond.End(), ")")
		}
		pres[v.Body] += stmtVals(v.Init, func(e ast.Expr) bool {
			w := head.when(e, rest...)
			return w == logLate || w == logNever && !head.runs(v.Cond)
		})
		waits := ats(logLate, rest)
		for s := v.Else; s != nil; {
			e, ok := s.(*ast.IfStmt)
			if !ok {
				pres[s] += stmtVals(v.Init, waits)
				return
			}
			was := waits
			waits = func(x ast.Expr) bool { return was(x) && !head.names(e.Init, x) }
			pres[e.Body] += stmtVals(v.Init, waits)
			s = e.Else
		}
	}
	switchHead := func(s ast.Stmt, at token.Pos, init ast.Stmt, rest token.Pos) {
		if init == nil || !head.parts(s) {
			return
		}
		if log := stmtVals(init, ats(logSoon, switchRest(s))); log != "" {
			l := apart(s, at)
			cut(at, len("switch"))
			add(rest, log+l+"switch ")
		}
	}
	// loopHead logs what the head of a loop assigns. each is for the start of its rounds, after are the names that its step logs.
	loopHead := func(v *ast.ForStmt) (each string, after []string) {
		early := func(e ast.Expr) bool { return head.early(v, e) }
		init, _ := v.Init.(*ast.AssignStmt)
		makes := init != nil && init.Tok == token.DEFINE
		if makes {
			each = stmtVals(init, func(e ast.Expr) bool { return !early(e) })
		}
		if !head.parts(v) {
			return
		}
		is := ats(logSoon, []ast.Node{v.Cond})
		steps := func(e ast.Expr) bool { return !head.own(v, e) || early(e) }
		first, moved, step, first2, step2 := "", "", "", "", "" // those with a 2 have to wait
		if makes {
			first = stmtVals(init, func(e ast.Expr) bool { return early(e) && is(e) })
		} else if v.Init != nil {
			moved, first2 = stmtVals(v.Init, is), stmtVals(v.Init, ats(logLate, []ast.Node{v.Cond}))
		}
		if v.Post != nil {
			step = stmtVals(v.Post, func(e ast.Expr) bool { return steps(e) && head.step(v, e) == logSoon })
			step2 = stmtVals(v.Post, func(e ast.Expr) bool { return steps(e) && head.step(v, e) == logLate })
			stmtVals(v.Post, func(e ast.Expr) bool {
				if n := pureName(e); n != "" && steps(e) && head.step(v, e) != logNever {
					after = append(after, n)
				}
				return false
			})
		}
		if first+moved+step+first2+step2 == "" {
			return
		}
		l := apart(v, v.For)
		begin := ""
		// turns logs one thing when it runs first and another one later. Both logs are 0.
		turns := func(first, step string) string {
			if first+step == "" {
				return ""
			}
			uid++
			turn := fmt.Sprintf("\x00h%d", uid)
			begin += turn + " := \x00_.Turn{}; "
			begun := "\x00_.First(&" + turn + ")"
			switch {
			case step == "":
				return "(" + begun + " != 0 || " + asks(first) + ")"
			case first == "":
				return "(" + begun + " == 0 || " + asks(step) + ")"
			}
			return "(" + begun + " == 0 && " + asks(first) + " || " + asks(step) + ")"
		}
		sooner, later := turns(first, step), turns(first2, step2)
		if begin += l; moved == "" {
			add(v.For, begin)
		} else { // the source goes on with a ; or a new line that stands for one
			cut(v.For, len("for"))
			add(v.Init.End(), "; "+moved+begin+"for _ = 0")
		}
		switch {
		case v.Cond == nil && sooner != "":
			add(v.Body.Lbrace+1, " _ = "+sooner+"; ")
		case v.Cond != nil && sooner+later != "":
			if sooner != "" {
				sooner += " && "
			}
			if later != "" {
				later = " && " + later
			}
			add(v.Cond.Pos(), sooner+"(")
			add(v.Cond.End(), ")"+later)
		}
		return
	}
	fields := func(fl *ast.FieldList) (names []string) {
		if fl == nil {
			return
		}
		for _, fd := range fl.List {
			for _, id := range fd.Names {
				if id.Name != "_" {
					names = append(names, id.Name)
				}
			}
		}
		return
	}
	// of is the named function around a literal.
	enter := func(name, of string, decl token.Pos, recv *ast.FieldList, ft *ast.FuncType, body *ast.BlockStmt, lit *ast.FuncLit) int {
		id := len(t.Fns)
		self := fields(recv)
		params := append(self, fields(ft.Params)...)
		var show, res []string
		if r := ft.Results; r != nil {
			for i, fd := range r.List {
				if len(fd.Names) == 0 {
					uid++
					n := fmt.Sprintf("\x00o%d", uid)
					if !r.Opening.IsValid() {
						n = "(" + n
						add(fd.End(), ")")
					}
					add(fd.Pos(), n+" ")
					res, show = append(res, strings.TrimPrefix(n, "(")), append(show, "")
				}
				for _, x := range fd.Names {
					if x.Name != "_" {
						res, show = append(res, x.Name), append(show, x.Name)
					}
				}
				_ = i
			}
		}
		t.Fns = append(t.Fns, Fn{Name: name, Pkg: p.PkgPath, File: rel, Line: line(decl), Body: line(body.Lbrace), End: line(body.Rbrace),
			Params: params, Results: show, Recv: len(self) > 0, Lit: lit != nil, Of: of, Defer: deferred[lit]})
		join := ""
		if v := joined[lit]; lit != nil && v != "" {
			join = "\x00_.Join(" + v + "); "
		}
		in := strings.Join(params, ", ")
		c := in
		if c != "" {
			c = ", " + c
		}
		add(body.Lbrace+1, fmt.Sprintf(" %s\x00f := \x00_.Enter(%d%s); defer func() { \x00_.Exit(\x00f, \x00_.L{%s}, \x00_.L{%s}) }(); ", join, id, c, strings.Join(res, ", "), in))
		seg := list(id, body.Lbrace+1, body.Rbrace, body.List, "", "")
		t.Fns[id].Seg = seg
		return id
	}

	// walk visits one function body; nested literals recurse with their own id.
	var walk func(n ast.Node, fn int, name, of string)
	walk = func(root ast.Node, fn int, name, of string) {
		lits := 0
		block := func(b *ast.BlockStmt, pre string) int { return list(fn, b.Lbrace+1, b.Rbrace, b.List, "B", pre) }
		done := map[*ast.BlockStmt]bool{}
		ast.Inspect(root, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.DeferStmt:
				if l, ok := v.Call.Fun.(*ast.FuncLit); ok {
					deferred[l] = true
				}
			case *ast.FuncLit:
				lits++
				nm := fmt.Sprintf("%s.func%d", name, lits)
				id := enter(nm, of, v.Pos(), nil, v.Type, v.Body, v)
				walk(v.Body, id, nm, of)
				return false
			case *ast.IfStmt:
				ifHead(v)
				if e, ok := v.Else.(*ast.IfStmt); ok {
					// Its condition runs less often than the code around it, so it is a segment, in a block of its own.
					add(e.Pos(), fmt.Sprintf("{ \x00_.B(\x00f, %d); ", len(t.Segs)))
					add(e.End(), " }")
					t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(e.Pos()), B: lc(e.Body.Lbrace + 1)})
				}
			case *ast.BinaryExpr: // the second part of a && b doesn't always run. It is a segment if it has lines of its own
				if (v.Op == token.LAND || v.Op == token.LOR) && line(v.Y.Pos()) > line(v.X.End()) && p.TypesInfo.Types[v].Value == nil {
					add(v.Y.Pos(), fmt.Sprintf("\x00_.T(\x00f, %d) == 0 && ", len(t.Segs)))
					t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(v.Y.Pos()), B: lc(v.Y.End()), Part: true})
				}
			case *ast.ForStmt:
				each, after := loopHead(v)
				s := block(v.Body, each)
				done[v.Body] = true
				t.Loops = append(t.Loops, Loop{Fn: fn, Line: line(v.Pos()), Body: line(v.Body.Lbrace), End: line(v.Body.Rbrace), Seg: s, After: after})
			case *ast.RangeStmt:
				pre := ""
				if v.Tok != token.ILLEGAL {
					pre = vals(line(v.Pos()), []ast.Expr{v.X}, nil, v.Key, v.Value)
				}
				begin := "B"
				if x := p.TypesInfo.TypeOf(v.X); x != nil {
					if _, over := x.Underlying().(*types.Signature); over {
						begin = "R"
					}
				}
				s := list(fn, v.Body.Lbrace+1, v.Body.Rbrace, v.Body.List, begin, pre)
				done[v.Body] = true
				t.Loops = append(t.Loops, Loop{Fn: fn, Line: line(v.Pos()), Body: line(v.Body.Lbrace), End: line(v.Body.Rbrace), Seg: s})
			case *ast.CaseClause:
				list(fn, v.Colon+1, v.End()+1, v.Body, "B", "")
			case *ast.CommClause:
				list(fn, v.Colon+1, v.End()+1, v.Body, "B", "")
			case *ast.SwitchStmt:
				rest := v.Body.Lbrace
				if v.Tag != nil {
					rest = v.Tag.Pos()
				}
				switchHead(v, v.Switch, v.Init, rest)
				done[v.Body] = true
			case *ast.TypeSwitchStmt:
				switchHead(v, v.Switch, v.Init, v.Assign.Pos())
				done[v.Body] = true
			case *ast.SelectStmt:
				done[v.Body] = true
			case *ast.BlockStmt:
				if n != root && !done[v] {
					block(v, pres[v])
				}
			}
			return true
		})
	}
	for _, d := range f.Decls {
		switch v := d.(type) {
		case *ast.FuncDecl:
			if v.Body == nil {
				continue
			}
			nm := declName(v)
			id := enter(nm, "", v.Pos(), v.Recv, v.Type, v.Body, nil)
			walk(v.Body, id, nm, nm)
		case *ast.GenDecl:
			ast.Inspect(v, func(n ast.Node) bool {
				if l, ok := n.(*ast.FuncLit); ok {
					id := enter("init.func", "", l.Pos(), nil, l.Type, l.Body, l)
					walk(l.Body, id, "init.func", "init.func")
					return false
				}
				return true
			})
		}
	}
	sort.SliceStable(is, func(i, j int) bool { return is[i].off < is[j].off })
	var b bytes.Buffer
	last := 0
	for _, i := range is {
		b.Write(src[last:i.off])
		b.WriteString(strings.ReplaceAll(i.s, own, zz))
		last = i.off + i.cut
		b.WriteString(strings.Repeat(" ", i.cut))
	}
	b.Write(src[last:])
	b.WriteString("\nvar _ = " + zz + "_.B\n")
	return lineComment.ReplaceAllFunc(b.Bytes(), func(m []byte) []byte { return bytes.Replace(m, []byte("line"), []byte("LINE"), 1) })
}

// lineComment is a comment that would make the runtime report other lines than ours.
var lineComment = regexp.MustCompile(`(?m)^//line |/\*line `)

// goSays are lines that say how the test went, not why.
var goSays = regexp.MustCompile(`^\s*(?:=== |--- |\?\s|ok\s|PASS$|FAIL|coverage:|exit status|testing: warning|warning: GOCOVERDIR|\d+ calls)|^\s*$`)

// why is what a failed test said: its first lines, or the panic.
func why(out string) string {
	var ls []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "panic: ") {
			return l
		}
		if !goSays.MatchString(l) && len(ls) < 5 {
			ls = append(ls, strings.TrimSpace(l))
		}
	}
	return strings.Join(ls, "\n")
}
