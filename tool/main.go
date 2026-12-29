// codetrace records what one Go test really did, lets an agent explain it with
// checked notes, and shows the result as one readable page.
// The traced repository is never modified: instrumented copies go through -overlay.
package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"
)

//go:embed rt.go.txt
var runtimeSrc []byte

type Fn struct {
	Name    string   `json:"name"`
	Pkg     string   `json:"pkg"`
	File    string   `json:"file"`
	Line    int      `json:"line"` // declaration
	Body    int      `json:"body"` // line of the opening brace
	End     int      `json:"end"`
	Params  []string `json:"params"`
	Results []string `json:"results"`
	Seg     int      `json:"seg"`
	Lit     bool     `json:"lit,omitempty"`
	Defer   bool     `json:"defer,omitempty"`
}
type Seg struct {
	Fn int    `json:"fn"`
	A  [2]int `json:"a"` // start line, col
	B  [2]int `json:"b"` // end, exclusive
}
type Loop struct {
	Fn   int `json:"fn"`
	Line int `json:"line"`
	Body int `json:"body"`
	End  int `json:"end"`
	Seg  int `json:"seg"`
}
type Def struct {
	Sig  string `json:"sig"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	URL  string `json:"url,omitempty"`
}
type Node struct {
	Fn    int      `json:"fn"`
	Up    int      `json:"up"`
	At    int      `json:"at"` // position in the parent's order of events
	From  int      `json:"from"`
	To    int      `json:"to"`
	G     int      `json:"g"`
	Line  int      `json:"line,omitempty"` // call site in the parent
	Via   string   `json:"via,omitempty"`
	Go    bool     `json:"go,omitempty"`
	Bg    bool     `json:"bg,omitempty"`   // of a goroutine from before the focus, placed by time
	Main  bool     `json:"main,omitempty"` // the focus
	In    []string `json:"in"`
	Out   []string `json:"out"`
	Post  []string `json:"post"`
	Panic int      `json:"panic,omitempty"` // line where it panicked
	Open  bool     `json:"open,omitempty"`
	Segs  [][2]int `json:"segs"` // segment, seq
	Vals  []Val    `json:"vals"`
}
type Val struct {
	Q    int      `json:"q"`
	Line int      `json:"line"`
	N    []string `json:"n"`
	V    []string `json:"v"`
}
type Trace struct {
	Version int                 `json:"version"`
	Title   string              `json:"title"`
	Module  string              `json:"module"`
	Root    string              `json:"root"`
	Command string              `json:"command"`
	Date    string              `json:"date"`
	Check   Check               `json:"check"`
	Files   map[string]string   `json:"files"`
	Refs    map[string][][4]int `json:"refs"` // line, col (bytes), length, def
	Defs    []Def               `json:"defs"`
	Fns     []Fn                `json:"fns"`
	Segs    []Seg               `json:"segs"`
	Loops   []Loop              `json:"loops"`
	Nodes   []Node              `json:"nodes"`
	Notes   Notes               `json:"notes"`
}
type Check struct {
	Blocks     int      `json:"blocks"`
	Mismatches []string `json:"mismatches"`
	Outside    []string `json:"outside,omitempty"` // of code that the focus didn't reach
	Enters     int      `json:"enters"`
	Exits      int      `json:"exits"`
}

func die(f string, a ...any) { fmt.Fprintf(os.Stderr, "codetrace: "+f+"\n", a...); os.Exit(1) }
func must(err error) {
	if err != nil {
		die("%v", err)
	}
}

func record(args []string) {
	fl := flag.NewFlagSet("record", flag.ExitOnError)
	dir := fl.String("dir", ".", "module to trace")
	pkg := fl.String("pkg", "./...", "package with the test")
	run := fl.String("run", "", "test name (regexp, as in go test -run)")
	out := fl.String("o", "trace.json", "output file")
	title := fl.String("title", "", "title shown in the viewer")
	open := fl.Bool("view", false, "open the viewer when done")
	root := fl.String("root", "", "path shown in editor links (default: the module path on disk)")
	skip := fl.String("skip", "", "regexp of files to leave out, such as test helpers; generated files always are")
	focus := fl.String("focus", "", "regexp of a call, such as api.server.Create: the page opens on the first one, with what other goroutines did meanwhile")
	red := fl.String("redact", "", "regexp of field and variable names to redact")
	fl.Parse(args)
	if *run == "" {
		die("-run is required")
	}
	abs, err := filepath.Abs(*dir)
	must(err)
	abs, err = filepath.EvalSymlinks(abs)
	must(err)
	tmp, err := os.MkdirTemp("", "codetrace")
	must(err)
	defer os.RemoveAll(tmp)

	var out0 *regexp.Regexp
	if *skip != "" {
		out0, err = regexp.Compile(*skip)
		must(err)
	}
	in := instrument(abs, tmp, out0)
	t := in.t
	t.Version, t.Root, t.Date = 2, abs, time.Now().Format("2006-01-02 15:04")
	if *root != "" {
		t.Root = *root
	}
	t.Command = "go test -run " + *run + " " + *pkg
	t.Title = *title
	if t.Title == "" {
		t.Title = *run
	}

	cov := filepath.Join(tmp, "cov")
	goTest(abs, nil, "-count=1", "-run", *run, "-covermode=count", "-coverpkg=./...", "-coverprofile="+cov, *pkg)
	raw := filepath.Join(tmp, "raw")
	goTest(abs, []string{"ZZTRACE=" + raw, "ZZMOD=" + t.Module, "ZZDIR=" + abs, "ZZREDACT=" + *red},
		"-count=1", "-run", *run, "-vet=off", "-p=1", "-overlay", in.overlay, *pkg)

	var at *regexp.Regexp
	if *focus != "" {
		at, err = regexp.Compile(*focus)
		must(err)
	}
	build(t, raw, *red, at)
	verify(t, cov)
	t.trim()
	n := t.fromCache()
	t.save(*out)
	fmt.Printf("%d calls, %d blocks checked against Go coverage, %d mismatches -> %s\n", t.Check.Enters, t.Check.Blocks, len(t.Check.Mismatches), *out)
	for _, m := range few(t.Check.Mismatches) {
		fmt.Println("  mismatch:", m)
	}
	if n := len(t.Check.Outside); n > 0 {
		fmt.Printf("%d more in code that the focus didn't reach\n", n)
	}
	if n > 0 {
		fmt.Printf("%d function notes reused, their source hasn't changed\n", n)
	}
	if *open {
		view([]string{"-t", *out})
	}
}

// few is the start of a long list, and how much more there is.
func few(s []string) []string {
	if len(s) <= 10 {
		return s
	}
	return append(s[:10:10], fmt.Sprintf("… %d more", len(s)-10))
}

func goTest(dir string, env []string, args ...string) {
	c := exec.Command("go", append([]string{"test"}, args...)...)
	c.Dir, c.Env = dir, append(os.Environ(), env...)
	if b, err := c.CombinedOutput(); err != nil {
		// A failing test is still worth tracing; a build error is not.
		if bytes.Contains(b, []byte("[build failed]")) || bytes.Contains(b, []byte("[setup failed]")) {
			die("%s", b)
		}
		// A crash says why at its start, a failed test at its end.
		if len(b) > 5000 {
			b = append(append(b[:2500:2500], "\n…\n"...), b[len(b)-2500:]...)
		}
		fmt.Fprintf(os.Stderr, "note: the test failed, tracing it anyway:\n%s\n", b)
	}
}

const usage = `codetrace: see what one Go test really did

  codetrace record -run TestName [-pkg ./api] [-view]   record a test into trace.json
  codetrace view                                        open the trace as a page

For an agent that explains the trace:
  codetrace guide              how to write notes
  codetrace outline            the call tree with IDs
  codetrace show ID...         one call: lines that ran, values, results
  codetrace annotate FILE      check notes and add the valid ones ("-" reads stdin)
  codetrace notes              list the notes in the trace

All but record take -t FILE (default trace.json). Add -h to any command for its options.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	a := os.Args[2:]
	switch os.Args[1] {
	case "record":
		record(a)
	case "view":
		view(a)
	case "guide":
		fmt.Print(guide)
	case "outline":
		outline(a)
	case "show":
		show(a)
	case "annotate":
		annotate(a)
	case "notes":
		listNotes(a)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

type ins struct {
	off int
	s   string
}
type instr struct {
	t       *Trace
	overlay string
}

func instrument(abs, tmp string, skip *regexp.Regexp) instr {
	cfg := &packages.Config{Dir: abs, Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
		packages.NeedTypesInfo | packages.NeedModule | packages.NeedImports | packages.NeedDeps}
	pkgs, err := packages.Load(cfg, "./...")
	must(err)
	if packages.PrintErrors(pkgs) > 0 {
		die("the module does not compile")
	}
	t := &Trace{Files: map[string]string{}, Refs: map[string][][4]int{}}
	ov := map[string]string{}
	defs := map[types.Object]int{}
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		t.Module = p.Module.Path
		for _, f := range p.Syntax {
			path := p.Fset.Position(f.Pos()).Filename
			rel, err := filepath.Rel(abs, path)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			rel = filepath.ToSlash(rel)
			if ast.IsGenerated(f) || skip != nil && skip.MatchString(rel) {
				continue
			}
			src, err := os.ReadFile(path)
			must(err)
			t.Files[rel] = string(src)
			refs(t, p, f, rel, abs, defs)
			cgo := false
			for _, im := range f.Imports {
				cgo = cgo || im.Path.Value == `"C"`
			}
			if cgo {
				continue
			}
			q := filepath.Join(tmp, strings.ReplaceAll(rel, "/", "__"))
			must(os.WriteFile(q, rewrite(t, p, f, rel, src), 0o600))
			ov[path] = q
		}
	}
	rt := filepath.Join(tmp, "zz_rt.go")
	must(os.WriteFile(rt, runtimeSrc, 0o600))
	ov[filepath.Join(abs, "zztrace", "rt.go")] = rt
	b, _ := json.Marshal(map[string]any{"Replace": ov})
	o := filepath.Join(tmp, "overlay.json")
	must(os.WriteFile(o, b, 0o600))
	return instr{t, o}
}

func refs(t *Trace, p *packages.Package, f *ast.File, rel, abs string, defs map[types.Object]int) {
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
			pos := p.Fset.Position(o.Pos())
			if r, err := filepath.Rel(abs, pos.Filename); err == nil && !strings.HasPrefix(r, "..") && pos.IsValid() {
				d.File, d.Line = filepath.ToSlash(r), pos.Line
			} else {
				a := o.Name()
				if fn, ok := o.(*types.Func); ok {
					if rv := fn.Signature().Recv(); rv != nil {
						rt := rv.Type()
						if pt, ok := rt.(*types.Pointer); ok {
							rt = pt.Elem()
						}
						if nt, ok := rt.(*types.Named); ok {
							a = nt.Obj().Name() + "." + a
						}
					}
				}
				d.URL = "https://pkg.go.dev/" + o.Pkg().Path() + "#" + a
			}
			k = len(t.Defs)
			defs[o] = k
			t.Defs = append(t.Defs, d)
		}
		x := p.Fset.Position(id.Pos())
		t.Refs[rel] = append(t.Refs[rel], [4]int{x.Line, x.Column, len(id.Name), k})
		return true
	})
}

func rewrite(t *Trace, p *packages.Package, f *ast.File, rel string, src []byte) []byte {
	fset := p.Fset
	off := func(x token.Pos) int { return fset.Position(x).Offset }
	lc := func(x token.Pos) [2]int { q := fset.Position(x); return [2]int{q.Line, q.Column} }
	line := func(x token.Pos) int { return fset.Position(x).Line }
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
	vals := func(ln int, es ...ast.Expr) string {
		var a []string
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
				a = append(a, strconv.Quote(n)+", "+n)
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
			return vals(line(v.Pos()), v.Lhs...)
		case *ast.IncDecStmt:
			return vals(line(v.Pos()), v.X)
		case *ast.DeclStmt:
			if g, ok := v.Decl.(*ast.GenDecl); ok && g.Tok == token.VAR {
				var es []ast.Expr
				for _, sp := range g.Specs {
					if vs := sp.(*ast.ValueSpec); len(vs.Values) > 0 {
						for _, n := range vs.Names {
							es = append(es, n)
						}
					}
				}
				return vals(line(v.Pos()), es...)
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
	enter := func(name string, decl token.Pos, recv *ast.FieldList, ft *ast.FuncType, body *ast.BlockStmt, lit *ast.FuncLit) int {
		id := len(t.Fns)
		params := append(fields(recv), fields(ft.Params)...)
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
			Params: params, Results: show, Lit: lit != nil, Defer: deferred[lit]})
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
	var walk func(n ast.Node, fn int, name string)
	walk = func(root ast.Node, fn int, name string) {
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
				id := enter(nm, v.Pos(), nil, v.Type, v.Body, v)
				walk(v.Body, id, nm)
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
					pre = vals(line(v.Pos()), v.Key, v.Value)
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
			nm := v.Name.Name
			if v.Recv != nil && len(v.Recv.List) > 0 {
				nm = strings.TrimPrefix(types.ExprString(v.Recv.List[0].Type), "*") + "." + nm
			}
			id := enter(nm, v.Pos(), v.Recv, v.Type, v.Body, nil)
			walk(v.Body, id, nm)
		case *ast.GenDecl:
			ast.Inspect(v, func(n ast.Node) bool {
				if l, ok := n.(*ast.FuncLit); ok {
					id := enter("init.func", l.Pos(), nil, l.Type, l.Body, l)
					walk(l.Body, id, "init.func")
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
	return b.Bytes()
}

type rawEv struct {
	Q, G, ID, Tok int
	K, Via        string
	In, Out, N    []string
	CS            []string
}

func build(t *Trace, raw, red string, focus *regexp.Regexp) {
	f, err := os.Open(raw)
	if err != nil {
		die("nothing was recorded: does -run match a test, and does it reach code in this module?")
	}
	defer f.Close()
	var hide *regexp.Regexp
	if red != "" {
		hide = regexp.MustCompile("(?i)" + red)
	}
	mask := func(names, v []string) []string {
		for i := range v {
			if hide != nil && i < len(names) && hide.MatchString(names[i]) {
				v[i] = "‹redacted›"
			}
		}
		if v == nil {
			v = []string{}
		}
		return v
	}
	st := map[int][]int{}
	type spawn struct{ node, line, q int }
	gos := map[int]spawn{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<28)
	last := 0
	for sc.Scan() {
		var e rawEv
		must(json.Unmarshal(sc.Bytes(), &e))
		last = e.Q
		s := st[e.G]
		top := -1
		if len(s) > 0 {
			top = s[len(s)-1]
		}
		switch e.K {
		case "e":
			t.Check.Enters++
			fn := t.Fns[e.ID]
			n := Node{Fn: e.ID, Up: top, At: e.Q, From: e.Q, G: e.G, In: mask(fn.Params, e.In), Via: e.Via, Segs: [][2]int{{fn.Seg, e.Q}}, Out: []string{}, Post: []string{}, Vals: []Val{}}
			if top >= 0 {
				p := t.Fns[t.Nodes[top].Fn]
				for _, c := range e.CS {
					i := strings.LastIndexByte(c, ':')
					l, _ := strconv.Atoi(c[i+1:])
					if c[:i] == p.File && l >= p.Line && l <= p.End {
						n.Line = l
						break
					}
				}
			} else if g, ok := gos[e.Tok]; ok && e.Tok > 0 {
				n.Up, n.Line, n.At, n.Go, n.Via = g.node, g.line, g.q, true, ""
			}
			st[e.G] = append(s, len(t.Nodes))
			t.Nodes = append(t.Nodes, n)
		case "x", "p":
			t.Check.Exits++
			if top < 0 || t.Nodes[top].Fn != e.ID {
				die("unbalanced trace at event %d", e.Q)
			}
			n := &t.Nodes[top]
			fn := t.Fns[n.Fn]
			n.To, n.Out, n.Post = e.Q, mask(fn.Results, e.Out), mask(fn.Params, e.In)
			if e.K == "p" {
				n.Panic = fn.End
				for _, c := range e.CS {
					i := strings.LastIndexByte(c, ':')
					l, _ := strconv.Atoi(c[i+1:])
					if c[:i] == fn.File && l >= fn.Line && l <= fn.End {
						n.Panic = l
						break
					}
				}
			}
			st[e.G] = s[:len(s)-1]
		case "b":
			if top >= 0 {
				t.Nodes[top].Segs = append(t.Nodes[top].Segs, [2]int{e.ID, e.Q})
			}
		case "v":
			if top >= 0 {
				t.Nodes[top].Vals = append(t.Nodes[top].Vals, Val{e.Q, e.ID, e.N, e.In})
			}
		case "g":
			gos[e.Tok] = spawn{top, e.ID, e.Q}
		}
	}
	must(sc.Err())
	for i := range t.Nodes {
		if t.Nodes[i].To == 0 {
			t.Nodes[i].To, t.Nodes[i].Open = last+1, true
		}
	}
	if focus != nil {
		t.focus(focus)
	}
	t.renumber()
}

// focus makes the first matching call's tree the main one. What goroutines from
// before it began to do while it ran, such as a queue's worker, moves in under the
// call that was open then. That it belongs to the request is likely, not proven, so
// the page says only that it ran in the background meanwhile.
func (t *Trace) focus(re *regexp.Regexp) {
	m := -1
	for i := range t.Nodes {
		if re.MatchString(t.name(i)) {
			m = i
			break
		}
	}
	if m < 0 {
		die("-focus: no recorded call matches %s", re)
	}
	top := func(i int) int {
		for t.Nodes[i].Up >= 0 {
			i = t.Nodes[i].Up
		}
		return i
	}
	m = top(m)
	t.Nodes[m].Main = true
	from, to, g := t.Nodes[m].From, t.Nodes[m].To, t.Nodes[m].G
	began := func(n Node) int { // a goroutine with its go statement, however late it first ran
		if n.Go {
			return n.At
		}
		return n.From
	}
	move := map[int]int{}
	for i, n := range t.Nodes {
		if n.G == g || began(n) < from || n.From > to || n.Up < 0 || began(t.Nodes[n.Up]) >= from || top(i) == m {
			continue
		}
		in := m
		for j, x := range t.Nodes {
			if x.G == g && x.From < n.From && x.To > n.From && x.From > t.Nodes[in].From {
				in = j
			}
		}
		move[i] = in
	}
	for i, in := range move {
		n := &t.Nodes[i]
		n.Up, n.Go, n.Bg, n.Via, n.Line = in, true, true, "", t.lineAt(in, n.From)
	}
}

// lineAt is the last line that call i is known to have reached at event q.
func (t *Trace) lineAt(i, q int) int {
	n := t.Nodes[i]
	line, last := t.Fns[n.Fn].Line, 0
	see := func(at, l int) {
		if at < q && at >= last && l > 0 {
			line, last = l, at
		}
	}
	for _, s := range n.Segs {
		see(s[1], t.Segs[s[0]].A[0])
	}
	for _, v := range n.Vals {
		see(v.Q, v.Line)
	}
	for _, k := range t.Nodes {
		if k.Up == i && !k.Bg {
			see(k.From, k.Line)
		}
	}
	return line
}

// trim leaves out the source of files that no recorded call is in. In a large
// module they are most of the trace. A definition there keeps its signature.
func (t *Trace) trim() {
	keep := map[string]bool{}
	for _, n := range t.Nodes {
		keep[t.Fns[n.Fn].File] = true
	}
	for f := range t.Files {
		if !keep[f] {
			delete(t.Files, f)
			delete(t.Refs, f)
		}
	}
	for i := range t.Defs {
		if d := &t.Defs[i]; d.File != "" && !keep[d.File] {
			d.File, d.Line = "", 0
		}
	}
}

// renumber gives calls the IDs they have in reading order. A goroutine counts from its go
// statement, so its ID doesn't depend on when it happened to start.
func (t *Trace) renumber() {
	kids := map[int][]int{}
	for i, n := range t.Nodes {
		kids[n.Up] = append(kids[n.Up], i)
	}
	out := make([]Node, 0, len(t.Nodes))
	var walk func(old, up int)
	walk = func(old, up int) {
		id := len(out)
		n := t.Nodes[old]
		n.Up = up
		out = append(out, n)
		for _, k := range kids[old] {
			walk(k, id)
		}
	}
	for _, k := range kids {
		sort.SliceStable(k, func(a, b int) bool { return t.Nodes[k[a]].At < t.Nodes[k[b]].At })
	}
	for _, r := range kids[-1] {
		walk(r, -1)
	}
	t.Nodes = out
}

// verify compares block counts with Go's own coverage counters from a separate, untouched run.
func verify(t *Trace, cov string) {
	t.Check.Mismatches = []string{}
	b, err := os.ReadFile(cov)
	must(err)
	hits, inside, focused := map[int]int{}, map[int]bool{}, false
	in := make([]bool, len(t.Nodes)) // a parent comes before its calls
	for i, n := range t.Nodes {
		in[i] = n.Main || n.Up >= 0 && in[n.Up]
		focused = focused || n.Main
		for _, s := range n.Segs {
			hits[s[0]]++
			inside[s[0]] = inside[s[0]] || in[i]
		}
	}
	re := regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)
	less := func(a, b [2]int) bool { return a[0] < b[0] || a[0] == b[0] && a[1] < b[1] }
	for _, l := range strings.Split(string(b), "\n") {
		m := re.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		file := strings.TrimPrefix(m[1], t.Module+"/")
		if _, ok := t.Files[file]; !ok {
			continue // left out: generated or skipped
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		want, _ := strconv.Atoi(m[6])
		at, best := [2]int{ln, col}, -1
		for i, s := range t.Segs {
			if t.Fns[s.Fn].File == file && !less(at, s.A) && (less(at, s.B) || at == s.A) && (best < 0 || !less(s.A, t.Segs[best].A)) {
				best = i
			}
		}
		t.Check.Blocks++
		if best < 0 {
			t.Check.Mismatches = append(t.Check.Mismatches, fmt.Sprintf("%s:%d not instrumented", file, ln))
		} else if hits[best] != want {
			s := fmt.Sprintf("%s:%d trace %d, coverage %d", file, ln, hits[best], want)
			if focused && !inside[best] {
				t.Check.Outside = append(t.Check.Outside, s)
			} else {
				t.Check.Mismatches = append(t.Check.Mismatches, s)
			}
		}
	}
	if t.Check.Enters != t.Check.Exits {
		t.Check.Mismatches = append(t.Check.Mismatches, fmt.Sprintf("%d calls still open at the end", t.Check.Enters-t.Check.Exits))
	}
}
