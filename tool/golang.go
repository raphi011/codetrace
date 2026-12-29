package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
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

// golang rewrites the source of a module. The copies go through -overlay.
type golang struct{}

var goLang = Lang{ID: "go", Name: "Go", PkgSep: "/", Task: "goroutine", Panicked: "panicked", Syntax: map[string]Syntax{"go": {
	Keywords: strings.Fields("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var"),
	Line:     []string{"//"},
	Block:    [][2]string{{"/*", "*/"}},
	Strings:  []Quote{{Open: "\"", Close: "\"", Escape: true}, {Open: "`", Close: "`", Lines: true}, {Open: "'", Close: "'", Escape: true, Char: true}},
}}}

func (golang) name() string           { return "go" }
func (golang) detect(dir string) bool { return exists(dir, "go.mod") }

func (golang) record(r Request) error {
	tmp, err := scratch()
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var skip, hide *regexp.Regexp
	if r.Skip != "" {
		if skip, err = regexp.Compile(r.Skip); err != nil {
			return err
		}
	}
	if r.Redact != "" {
		if hide, err = regexp.Compile("(?i)" + r.Redact); err != nil {
			return err
		}
	}
	if r.Pkg == "" {
		r.Pkg = "./..."
	}
	m, err := instrument(r.Dir, tmp, skip, hide)
	if err != nil {
		return err
	}
	m.Format, m.Command = format, "go test -run "+r.Run+" "+r.Pkg
	if err := writeJSON(r.Out, "program.json", m.Program); err != nil {
		return err
	}
	// Only the packages that have the test: another one's test binary runs the init code
	// of what it imports, which has nothing to do with this test.
	pkgs, err := withTest(r.Dir, r.Pkg, r.Run)
	if err != nil {
		return err
	}
	cov := filepath.Join(tmp, "cov")
	failed, err := goTest(r, nil, append([]string{"-count=1", "-run", r.Run, "-covermode=atomic", "-coverpkg=./...", "-coverprofile=" + cov}, pkgs...)...)
	if err != nil {
		return err
	}
	if b, err := os.ReadFile(cov); err == nil { // a test that ends the process leaves none
		if err := writeJSON(r.Out, "coverage.json", m.profile(string(b))); err != nil {
			return err
		}
	}
	raw := filepath.Join(tmp, "events")
	if err := os.Mkdir(raw, 0o700); err != nil {
		return err
	}
	again, err := goTest(r, []string{"ZZTRACE=" + raw, "ZZMOD=" + m.Module, "ZZPATH=" + m.path, "ZZDIR=" + r.Dir, "ZZREDACT=" + r.Redact},
		append([]string{"-count=1", "-run", r.Run, "-vet=off", "-p=1", "-overlay", m.overlay}, pkgs...)...)
	if err != nil {
		return err
	}
	said := map[string]string{"test": "passed"}
	if failed != "" || again != "" {
		said["test"] = "failed"
		if r.Redact == "" { // it may hold what is to be hidden
			said["message"] = why(cmp.Or(again, failed))
		}
	}
	if strings.Contains(failed+again, timedOut) {
		n := "The test was stopped after " + brisk(r.limit()) + ", the time limit. What it did until then is recorded. -timeout allows more."
		fmt.Fprintf(os.Stderr, "WARNING: %s\n", n)
		m.Notes = append(m.Notes, n)
		if err := writeJSON(r.Out, "program.json", m.Program); err != nil {
			return err
		}
	}
	if err := writeJSON(r.Out, "outcome.json", said); err != nil {
		return err
	}
	return merge(raw, filepath.Join(r.Out, "events.ndjson"))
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

// merge puts the events of each process after those of the one before, with numbers of their own.
func merge(dir, out string) error {
	fs, err := os.ReadDir(dir) // the names begin with the time a process started
	if err != nil {
		return err
	}
	var b bytes.Buffer
	q, g, tok := 0, 0, 0
	for _, f := range fs {
		r, err := os.Open(filepath.Join(dir, f.Name()))
		if err != nil {
			return err
		}
		q0, g0, tok0 := q, g, tok
		d := json.NewDecoder(r)
		for {
			var e map[string]json.RawMessage
			if err = d.Decode(&e); err != nil {
				break
			}
			for k, x := range map[string]struct {
				last *int
				base int
			}{"q": {&q, q0}, "g": {&g, g0}, "tok": {&tok, tok0}} {
				if n, err := strconv.Atoi(string(e[k])); err == nil && n > 0 {
					e[k] = json.RawMessage(strconv.Itoa(n + x.base))
					*x.last = max(*x.last, n+x.base)
				}
			}
			l, _ := json.Marshal(e)
			b.Write(append(l, '\n'))
		}
		r.Close()
		if err != io.EOF && err != io.ErrUnexpectedEOF { // a killed process may leave half a line
			return fmt.Errorf("%s: %w", f.Name(), err)
		}
	}
	return os.WriteFile(out, b.Bytes(), 0o600)
}

var profileLine = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)

// profile turns Go's coverage file into blocks.
func (m *goModule) profile(s string) Coverage {
	c, seen := Coverage{Tool: "Go's coverage", Counts: true, Blocks: []Block{}}, map[Block]int{}
	for _, l := range strings.Split(s, "\n") {
		if x := profileLine.FindStringSubmatch(l); x != nil {
			b := Block{File: strings.TrimPrefix(x[1], m.path+"/")}
			b.Line, _ = strconv.Atoi(x[2])
			b.Col, _ = strconv.Atoi(x[3])
			b.Hits, _ = strconv.Atoi(x[6])
			if f := m.claims[b.File]; f != "" {
				b.File = f
			}
			at := b // each test binary has blocks of its own
			at.Hits = 0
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

type ins struct {
	off int
	s   string
}

// instrument reads the module and writes instrumented copies to tmp, with an overlay file that swaps them in.
func instrument(abs, tmp string, skip, hide *regexp.Regexp) (*goModule, error) {
	cfg := &packages.Config{Dir: abs, Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
		packages.NeedTypesInfo | packages.NeedModule | packages.NeedImports | packages.NeedDeps}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	if packages.PrintErrors(pkgs) > 0 {
		return nil, fmt.Errorf("the module does not compile")
	}
	t := &Program{Lang: goLang, Files: map[string]string{}, Refs: map[string][][4]int{}}
	m := &goModule{Program: t, claims: map[string]string{}}
	ov, root := map[string]string{}, ""
	defs := map[types.Object]int{}
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		t.Module, root = p.Module.Path, p.Module.Dir
		for _, f := range p.Syntax {
			full := p.Fset.PositionFor(f.Pos(), false).Filename
			rel, err := filepath.Rel(abs, full)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			rel = filepath.ToSlash(rel)
			if ast.IsGenerated(f) || skip != nil && skip.MatchString(rel) {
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
			q := filepath.Join(tmp, strings.ReplaceAll(rel, "/", "__"))
			if err := os.WriteFile(q, rewrite(t, p, f, rel, src, hide), 0o600); err != nil {
				return nil, err
			}
			ov[full] = q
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
	m.path = path.Join(t.Module, filepath.ToSlash(sub))
	rt := filepath.Join(tmp, "zz_rt.go")
	if err := os.WriteFile(rt, append(slices.Clone(runtimeSrc), secrets(t, hide)...), 0o600); err != nil {
		return nil, err
	}
	ov[filepath.Join(root, "zztrace", "rt.go")] = rt
	b, _ := json.Marshal(map[string]any{"Replace": ov})
	m.overlay = filepath.Join(tmp, "overlay.json")
	return m, os.WriteFile(m.overlay, b, 0o600)
}

// secrets tells the runtime which parameters and results to redact, and which functions. It doesn't know their names.
func secrets(t *Program, hide *regexp.Regexp) string {
	var b strings.Builder
	b.WriteString("\nvar secrets = map[int][2][]int{")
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
			d := Def{Sig: types.ObjectString(o, qual)}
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

func rewrite(t *Program, p *packages.Package, f *ast.File, rel string, src []byte, hide *regexp.Regexp) []byte {
	fset := p.Fset
	kept := givenOut(p.TypesInfo, f, hide)
	off := func(x token.Pos) int { return fset.PositionFor(x, false).Offset }
	lc := func(x token.Pos) [2]int { q := fset.PositionFor(x, false); return [2]int{q.Line, q.Column} }
	line := func(x token.Pos) int { return fset.PositionFor(x, false).Line }
	var is []ins
	add := func(x token.Pos, s string) { is = append(is, ins{off(x), s}) }
	add(f.Name.End(), `; import zz_ "`+t.Module+`/zztrace"`)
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
	// vals logs what was assigned, and from is where it came from.
	vals := func(ln int, from []ast.Expr, es ...ast.Expr) string {
		var a []string
		hush := slices.ContainsFunc(from, func(e ast.Expr) bool { return hushes(p.TypesInfo, e, hide) })
		caught := hide != nil && len(from) == 1 && isBuiltin(p.TypesInfo, from[0], "recover")
		for _, e := range es {
			if e == nil {
				continue
			}
			if tt := p.TypesInfo.TypeOf(e); tt != nil {
				if _, fn := tt.Underlying().(*types.Signature); fn {
					continue
				}
			}
			if n := pure(e); n != "" {
				v := n
				if hush || kept[rootVar(p.TypesInfo, e)] {
					v = "zz_.Hidden{}"
				} else if caught {
					v = "zz_.Caught(" + n + ")"
				}
				a = append(a, strconv.Quote(n)+", "+v)
			}
		}
		if a == nil {
			return ""
		}
		return fmt.Sprintf("zz_.V(%d, %s); ", ln, strings.Join(a, ", "))
	}
	stmtVals := func(s ast.Stmt) string {
		switch v := s.(type) {
		case *ast.AssignStmt:
			return vals(line(v.Pos()), v.Rhs, v.Lhs...)
		case *ast.IncDecStmt:
			return vals(line(v.Pos()), nil, v.X)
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
				return vals(line(v.Pos()), from, es...)
			}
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
	list := func(fn int, open, end token.Pos, ss []ast.Stmt, entered bool, pre string) int {
		first := len(t.Segs)
		t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(open), B: lc(end)})
		cur := first
		if !entered {
			add(open, fmt.Sprintf(" zz_.B(%d); %s", cur, pre))
		}
		for i, s := range ss {
			if i > 0 && splits(ss[i-1]) {
				t.Segs[cur].B = lc(s.Pos())
				cur = len(t.Segs)
				t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(s.Pos()), B: lc(end)})
				add(s.Pos(), fmt.Sprintf("zz_.B(%d); ", cur))
			}
			if i > 0 && !splits(ss[i-1]) && callsIn(ss[i-1]) {
				add(s.Pos(), fmt.Sprintf("zz_.A(%d); ", line(s.Pos())))
			}
			if g, ok := s.(*ast.GoStmt); ok {
				uid++
				l, lit := g.Call.Fun.(*ast.FuncLit)
				at := fmt.Sprintf("%s:%d", rel, line(g.Pos()))
				if lit {
					v := fmt.Sprintf("zzg%d", uid)
					joined[l] = v
					add(s.Pos(), fmt.Sprintf("%s := zz_.Go(%d, %q, true); ", v, line(g.Pos()), at))
				} else {
					add(s.Pos(), fmt.Sprintf("zz_.Go(%d, %q, false); ", line(g.Pos()), at))
				}
			}
			if v := stmtVals(s); v != "" {
				add(s.End(), "; "+strings.TrimSuffix(v, "; "))
			}
		}
		return first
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
					n := fmt.Sprintf("zzo%d", uid)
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
			join = "zz_.Join(" + v + "); "
		}
		in := strings.Join(params, ", ")
		c := in
		if c != "" {
			c = ", " + c
		}
		add(body.Lbrace+1, fmt.Sprintf(" %szzf := zz_.Enter(%d%s); defer func() { zz_.Exit(zzf, []any{%s}, []any{%s}) }(); ", join, id, c, strings.Join(res, ", "), in))
		seg := list(id, body.Lbrace+1, body.Rbrace, body.List, true, "")
		t.Fns[id].Seg = seg
		return id
	}

	// walk visits one function body; nested literals recurse with their own id.
	var walk func(n ast.Node, fn int, name, of string)
	walk = func(root ast.Node, fn int, name, of string) {
		lits := 0
		block := func(b *ast.BlockStmt, pre string) int { return list(fn, b.Lbrace+1, b.Rbrace, b.List, false, pre) }
		pres := map[*ast.BlockStmt]string{}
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
				pre := pres[v.Body]
				if v.Init != nil {
					pre += stmtVals(v.Init)
				}
				pres[v.Body] = pre
				switch e := v.Else.(type) {
				case *ast.BlockStmt:
					pres[e] = pre
				case *ast.IfStmt:
					pres[e.Body] = pre
					// Its condition runs less often than the code around it, so it is a segment, in a block of its own.
					add(e.Pos(), fmt.Sprintf("{ zz_.B(%d); ", len(t.Segs)))
					add(e.End(), " }")
					t.Segs = append(t.Segs, Seg{Fn: fn, A: lc(e.Pos()), B: lc(e.Body.Lbrace + 1)})
				}
			case *ast.ForStmt:
				if v.Init != nil {
					pres[v.Body] = stmtVals(v.Init)
				}
				s := block(v.Body, pres[v.Body])
				pres[v.Body] = "done"
				t.Loops = append(t.Loops, Loop{fn, line(v.Pos()), line(v.Body.Lbrace), line(v.Body.Rbrace), s})
			case *ast.RangeStmt:
				pre := ""
				if v.Tok != token.ILLEGAL {
					pre = vals(line(v.Pos()), []ast.Expr{v.X}, v.Key, v.Value)
				}
				s := block(v.Body, pre)
				pres[v.Body] = "done"
				t.Loops = append(t.Loops, Loop{fn, line(v.Pos()), line(v.Body.Lbrace), line(v.Body.Rbrace), s})
			case *ast.CaseClause:
				list(fn, v.Colon+1, v.End()+1, v.Body, false, "")
			case *ast.CommClause:
				list(fn, v.Colon+1, v.End()+1, v.Body, false, "")
			case *ast.SwitchStmt:
				pres[v.Body] = "done"
			case *ast.TypeSwitchStmt:
				pres[v.Body] = "done"
			case *ast.SelectStmt:
				pres[v.Body] = "done"
			case *ast.BlockStmt:
				if n != root && pres[v] != "done" {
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
		b.WriteString(i.s)
		last = i.off
	}
	b.Write(src[last:])
	b.WriteString("\nvar _ = zz_.B\n")
	return lineComment.ReplaceAllFunc(b.Bytes(), func(m []byte) []byte { return bytes.Replace(m, []byte("line"), []byte("LINE"), 1) })
}

func callsIn(s ast.Stmt) (y bool) {
	ast.Inspect(s, func(n ast.Node) bool {
		_, call := n.(*ast.CallExpr)
		y = y || call
		return !y
	})
	return
}

// lineComment is a comment that would make the runtime report other lines than ours.
var lineComment = regexp.MustCompile(`(?m)^//line |/\*line `)

const timedOut = "panic: test timed out after "

// goSays are lines that say how the test went, not why.
var goSays = regexp.MustCompile(`^\s*(?:=== |--- |\?\s|ok\s|PASS$|FAIL|coverage:|exit status|testing: warning|\d+ calls)|^\s*$`)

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

// goTest runs go test and returns what a test that failed said.
func goTest(r Request, env []string, args ...string) (failed string, err error) {
	c := exec.Command("go", append([]string{"test", "-timeout", r.limit().String()}, args...)...)
	c.Dir, c.Env = r.Dir, append(os.Environ(), env...)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := runLimited(c, r.limit()+5*time.Minute, nil); err != nil { // go test stops the test, and has to build it before
		b := out.Bytes()
		if errors.As(err, new(overdue)) {
			return "", fmt.Errorf("go test didn't end: %w\n%s", err, b)
		}
		// A failing test is still worth tracing; a build error is not.
		if bytes.Contains(b, []byte("[build failed]")) || bytes.Contains(b, []byte("[setup failed]")) {
			return "", fmt.Errorf("%s", b)
		}
		failed = string(b) + "\n"
		if r.Redact != "" {
			b = []byte(heldBack)
		}
		// A crash says why at its start, a failed test at its end.
		if len(b) > 5000 {
			b = append(append(b[:2500:2500], "\n…\n"...), b[len(b)-2500:]...)
		}
		fmt.Fprintf(os.Stderr, "note: the test failed, tracing it anyway:\n%s\n", b)
	}
	return failed, nil
}
