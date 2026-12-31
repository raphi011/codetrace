package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	goversion "go/version"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

// goFlow reads from the source of a module where values come from, once rewrite has given numbers to its functions.
type goFlow struct {
	*Flow
	t        *Program
	p        *packages.Package
	info     *types.Info
	file     string
	dir      string
	at       map[string]int // functions by file and where the body begins
	segs     map[int][]int  // by function, without those within an expression
	funcs    map[*types.Func]int
	vars     map[types.Object]int
	typs     typeutil.Map
	class    map[string]int
	named    []*types.Named // of the module
	all      []*packages.Package
	recorded map[*ast.File]string // with their names. Others aren't recorded
	names    *again
	hide     *regexp.Regexp
	consts   map[types.Object]goConst
	canon    map[*types.Var]string // the struct that a field is of, by the names of all its fields
	looked   map[*types.Package]bool
	numbers  map[types.Object]int      // of named types
	embedded map[types.Object]bool     // types that a struct embeds, and
	parts    []*types.Interface        // interfaces that one does
	anyPart  bool                      // a test embeds what can't be looked up
	heads    *heads                    // of the file
	eventful func(ast.Expr) bool       // whether an event can tell what a head assigns, or nil
	step     int                       // the loop that does this after a round, 1 for the first of loops
	tested   map[string]bool           // names that the tests use, whose code isn't recorded
	whole    bool                      // all of the module was read, so nobody else can change what it has
	declared map[types.Object]ast.Node // the function that a variable is of
	boxed    map[types.Object]bool
	odd      map[types.Object]string // what can't be followed
	loose    map[types.Object]bool   // package variables that something may change
	fn       int
	in       [2]int // the lines of the statement
	seg      int
	some     bool
	quiet    bool                // no event tells what is assigned
	selected map[*types.Var]bool // fields that the module names
	others   []types.Type        // that values in the module have, beside named: an interface can hold one
	head     bool                // it is what a loop does before each round
	read     map[ast.Expr]*Ex    // each once, or its calls would be there twice
}

const anyClass = 0 // of what a generic function writes: it can be of each class

// flowOf is nil for a module whose code can't be followed.
func flowOf(t *Program, pkgs []*packages.Package, recorded map[*ast.File]string, names *again, hide *regexp.Regexp, dir, root string) *Flow {
	g := &goFlow{Flow: &Flow{Types: []FlowType{{}}, Vars: []FlowVar{}, Sites: []FlowSite{}, Calls: []FlowCall{}, Rets: []FlowRet{}, Fns: make([]FlowFn, len(t.Fns))}, t: t, dir: dir, all: pkgs, recorded: recorded, names: names, hide: hide, consts: map[types.Object]goConst{}, canon: map[*types.Var]string{}, looked: map[*types.Package]bool{}, numbers: map[types.Object]int{}, embedded: map[types.Object]bool{}, at: map[string]int{}, segs: map[int][]int{},
		funcs: map[*types.Func]int{}, vars: map[types.Object]int{}, class: map[string]int{"": anyClass}, tested: map[string]bool{}, whole: dir == root,
		declared: map[types.Object]ast.Node{}, boxed: map[types.Object]bool{}, odd: map[types.Object]string{}, loose: map[types.Object]bool{}, read: map[ast.Expr]*Ex{}}
	for i, f := range t.Fns {
		a := t.Segs[f.Seg].A
		g.at[fmt.Sprint(f.File, a)] = i
	}
	for i, s := range t.Segs {
		g.segs[s.Fn] = append(g.segs[s.Fn], i)
	}
	var tests []*ast.File
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, "_test.go") {
			if f, _ := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution); f != nil {
				ast.Inspect(f, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						g.tested[id.Name] = true
					}
					return true
				})
				tests = append(tests, f)
			}
		}
		return nil
	})
	each := func(do func(f *ast.File)) {
		for _, p := range pkgs {
			if p.Module == nil {
				continue
			}
			g.p, g.info = p, p.TypesInfo
			for _, f := range p.Syntax {
				g.file = recorded[f]
				do(f)
			}
		}
	}
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		for _, n := range p.Types.Scope().Names() {
			if x, ok := p.Types.Scope().Lookup(n).(*types.TypeName); ok && !x.IsAlias() {
				if n, ok := x.Type().(*types.Named); ok {
					g.named = append(g.named, n)
				}
			}
		}
	}
	g.mentions()
	of := map[*ast.File]*heads{}
	each(func(f *ast.File) { g.declares(f) })
	for _, f := range tests {
		g.embeds(f)
	}
	each(func(f *ast.File) {
		for _, d := range f.Decls {
			if d, ok := d.(*ast.FuncDecl); ok && d.Body != nil && g.file != "" {
				if o, ok := g.info.Defs[d.Name].(*types.Func); ok {
					if i, ok := g.id(d.Body); ok {
						g.funcs[o] = i
					}
				}
			}
		}
		of[f] = headsOf(g.p, f, nil)
		g.heads = of[f]
		g.uses(f)
	})
	each(func(f *ast.File) {
		g.heads = of[f]
		if g.file == "" {
			g.unseen(f)
			return
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					g.body(d.Recv, d.Type, d.Body)
				}
			case *ast.GenDecl:
				g.outer(d)
			}
		}
	})
	g.Flow.unshare()
	return g.Flow
}

// mentions notes which fields the code names, and the types beside those in named that have methods.
func (g *goFlow) mentions() {
	g.selected = map[*types.Var]bool{}
	seen := map[types.Type]bool{}
	for _, n := range g.named {
		seen[n] = true
	}
	var texts []string
	at := map[string]types.Type{}
	add := func(t types.Type) {
		if t == nil {
			return
		}
		t = types.Unalias(t)
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if seen[t] || types.IsInterface(t) {
			return
		}
		if n, ok := t.(*types.Named); ok && seen[n.Origin()] { // a generic one that named has
			return
		}
		seen[t] = true
		if types.NewMethodSet(types.NewPointer(t)).Len() > 0 {
			k := types.TypeString(t, nil)
			for at[k] != nil && !types.Identical(at[k], t) { // of two functions
				k += "'"
			}
			if at[k] == nil {
				texts = append(texts, k)
				at[k] = t
			}
		}
	}
	for _, p := range g.all {
		if p.Module == nil {
			continue
		}
		for _, s := range p.TypesInfo.Selections {
			t := s.Recv()
			for _, i := range s.Index() {
				if q, ok := t.Underlying().(*types.Pointer); ok {
					t = q.Elem()
				}
				u, ok := t.Underlying().(*types.Struct)
				if !ok || i >= u.NumFields() {
					break
				}
				g.selected[u.Field(i).Origin()] = true
				t = u.Field(i).Type()
			}
		}
		for _, o := range p.TypesInfo.Uses {
			if v, ok := o.(*types.Var); ok && v.IsField() { // in T{f: x}
				g.selected[v.Origin()] = true
			}
		}
		for _, t := range p.TypesInfo.Types {
			add(t.Type)
		}
	}
	slices.Sort(texts)
	for _, k := range texts {
		g.others = append(g.others, at[k])
	}
}

// goConst is what a constant was declared with.
type goConst struct {
	info *types.Info
	is   ast.Expr
	seen bool // its file is recorded
}

// declares notes what a file has that can matter anywhere: constants, structs and what they embed.
func (g *goFlow) declares(f *ast.File) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.GenDecl:
			if v.Tok != token.CONST {
				return true
			}
			var last []ast.Expr
			for _, sp := range v.Specs {
				sp := sp.(*ast.ValueSpec)
				if len(sp.Values) > 0 {
					last = sp.Values
				}
				for i, id := range sp.Names {
					if o := g.info.Defs[id]; o != nil && i < len(last) {
						g.consts[o] = goConst{g.info, last[i], g.file != ""}
					}
				}
			}
		case *ast.StructType:
			t := g.info.TypeOf(v)
			if t == nil {
				return true
			}
			g.structs(t)
			for f := range t.(*types.Struct).Fields() {
				if !f.Embedded() {
					continue
				}
				if i, ok := f.Type().Underlying().(*types.Interface); ok {
					g.parts = append(g.parts, i)
				} else if n := namedOf(f.Type()); n != nil {
					g.embedded[n.Origin().Obj()] = true
				}
			}
		}
		return true
	})
}

// embeds notes the same for a test, of which only the text was read.
func (g *goFlow) embeds(f *ast.File) {
	from := map[string]string{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if from[path.Base(p)] = p; im.Name != nil {
			from[im.Name.Name] = p
		}
	}
	add := func(o types.Object) bool {
		t, ok := o.(*types.TypeName)
		if !ok {
			return false
		}
		if i, ok := t.Type().Underlying().(*types.Interface); ok {
			g.parts = append(g.parts, i)
		} else if n := namedOf(t.Type()); n != nil {
			g.embedded[n.Origin().Obj()] = true
		}
		return true
	}
	own := map[string]bool{} // what the test itself declares
	ast.Inspect(f, func(n ast.Node) bool {
		if t, ok := n.(*ast.TypeSpec); ok {
			if _, i := t.Type.(*ast.InterfaceType); !i {
				own[t.Name.Name] = true
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok {
			return true
		}
		for _, fd := range st.Fields.List {
			if fd.Names != nil {
				continue
			}
			x := fd.Type
			if p, ok := x.(*ast.StarExpr); ok {
				x = p.X
			}
			switch i := x.(type) {
			case *ast.IndexExpr:
				x = i.X
			case *ast.IndexListExpr:
				x = i.X
			}
			found := false
			switch v := x.(type) {
			case *ast.Ident:
				found = own[v.Name]
				for _, p := range g.all {
					if p.Module != nil && add(p.Types.Scope().Lookup(v.Name)) {
						found = true
					}
				}
			case *ast.SelectorExpr:
				if id, ok := v.X.(*ast.Ident); ok {
					packages.Visit(g.all, func(p *packages.Package) bool {
						if p.PkgPath == from[id.Name] && p.Types != nil && add(p.Types.Scope().Lookup(v.Sel.Name)) {
							found = true
						}
						return true
					}, nil)
				}
			}
			g.anyPart = g.anyPart || !found
		}
		return true
	})
}

// embeddable tells whether a call through an interface can be of a method for a part of what the interface holds.
func (g *goFlow) embeddable(n *types.Named) bool {
	return g.anyPart || g.embedded[n.Origin().Obj()] || slices.ContainsFunc(g.parts, func(i *types.Interface) bool { return g.implements(n, i) })
}

// told says whether the value of a constant expression can be: not if a constant in it has a name that is to be redacted,
// or is in a file that isn't recorded, whose name it gives then.
func (g *goFlow) told(info *types.Info, e ast.Expr) (hidden bool, unseen string) {
	done := map[types.Object]bool{}
	var look func(info *types.Info, e ast.Expr)
	look = func(info *types.Info, e ast.Expr) {
		ast.Inspect(e, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			o, ok := info.Uses[id].(*types.Const)
			if !ok || done[o] {
				return true
			}
			done[o] = true
			hidden = hidden || secret(g.hide, o.Name())
			if c, ok := g.consts[o]; ok {
				if !c.seen {
					unseen = cmp.Or(unseen, o.Pkg().Name()+"."+o.Name())
				}
				look(c.info, c.is)
			}
			return true
		})
	}
	look(info, e)
	return
}

func (g *goFlow) pos(x token.Pos) [2]int {
	q := g.p.Fset.PositionFor(x, false)
	return [2]int{q.Line, q.Column}
}
func (g *goFlow) span(n ast.Node) [4]int {
	a, b := g.pos(n.Pos()), g.pos(n.End())
	return [4]int{a[0], a[1], b[0], b[1]}
}
func (g *goFlow) id(b *ast.BlockStmt) (int, bool) {
	i, ok := g.at[fmt.Sprint(g.file, g.pos(b.Lbrace+1))]
	return i, ok
}

// ---- what a variable is

// uses finds which variables more than the function itself can change.
func (g *goFlow) uses(f *ast.File) {
	var stack []ast.Node
	writes := map[types.Object]int{}
	inner := map[types.Object]bool{}
	loops, rounds := map[types.Object]bool{}, map[types.Object]bool{}
	old := g.info.FileVersions[f]
	if old == "" && g.p.Module.GoVersion != "" {
		old = "go" + g.p.Module.GoVersion
	}
	shared := func(e ast.Expr) { // one variable for all rounds of a loop
		if id, ok := e.(*ast.Ident); ok && old != "" && goversion.Compare(old, "go1.22") < 0 {
			if o := g.info.Defs[id]; o != nil {
				rounds[o] = true
			}
		}
	}
	fn := func() ast.Node {
		for i := len(stack) - 1; i >= 0; i-- {
			switch stack[i].(type) {
			case *ast.FuncDecl, *ast.FuncLit:
				return stack[i]
			}
		}
		return nil
	}
	write := func(e ast.Expr) {
		if v := g.held(e); v != nil {
			writes[v]++
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch x := n.(type) {
		case *ast.Ident:
			if o, ok := g.info.Defs[x].(*types.Var); ok && !o.IsField() {
				g.declared[o] = fn()
			} else if o, ok := g.info.Uses[x].(*types.Var); ok && !o.IsField() {
				if o.Parent() != nil && o.Pkg() != nil && o.Parent() == o.Pkg().Scope() {
					if !g.reads(stack, o) {
						g.loose[o] = true
					}
				} else if d, ok := g.declared[o]; ok && d != fn() {
					inner[o] = true
				}
			}
		case *ast.TypeSwitchStmt:
			for _, c := range x.Body.List {
				if o := g.info.Implicits[c]; o != nil {
					g.declared[o] = fn()
				}
			}
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				if id, ok := l.(*ast.Ident); !ok || g.info.Defs[id] == nil {
					write(l)
				}
			}
		case *ast.IncDecStmt:
			write(x.X)
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				shared(x.Key)
				shared(x.Value)
			}
			if x.Tok == token.ASSIGN {
				write(x.Key)
				if x.Value != nil {
					write(x.Value)
				}
			}
		case *ast.ForStmt:
			if a, ok := x.Init.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
				for _, l := range a.Lhs {
					shared(l)
					if id, ok := l.(*ast.Ident); ok && g.info.Defs[id] != nil {
						loops[g.info.Defs[id]] = true
					}
				}
			}
			// The step runs between the rounds. An event tells what it assigned to a name, except to those that each round logs.
			untold := func(e ast.Expr, all, from []ast.Expr) {
				v := g.held(e)
				if v == nil || g.heads.own(x, e) {
					return
				}
				if g.heads.declares(x, v) || !g.heads.parts(x) || !g.logs(e, all, from) || !shallow(g.info.TypeOf(e)) {
					g.odd[v] = "the head of a loop changes it, which isn't recorded"
				}
			}
			switch s := x.Post.(type) {
			case *ast.IncDecStmt:
				untold(s.X, []ast.Expr{s.X}, nil)
			case *ast.AssignStmt:
				for _, l := range s.Lhs {
					untold(l, s.Lhs, s.Rhs)
				}
			}
			if a, ok := x.Init.(*ast.AssignStmt); ok && a.Tok == token.DEFINE && !g.heads.parts(x) {
				for _, l := range a.Lhs {
					if v := g.held(l); v != nil {
						g.odd[v] = "a goto leads to the head of its loop, which isn't recorded"
					}
				}
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				if v := g.held(x.X); v != nil {
					g.boxed[v] = true
				}
				g.aliased(x.X)
			}
		case *ast.SliceExpr:
			if _, ok := g.info.TypeOf(x.X).Underlying().(*types.Array); ok {
				if v := g.held(x.X); v != nil {
					g.odd[v] = "it is an array that a slice shares"
				}
				g.aliased(x.X)
				g.element(g.info.TypeOf(x.X))
			} else if p, ok := g.info.TypeOf(x.X).Underlying().(*types.Pointer); ok {
				g.element(p.Elem())
			}
		case *ast.SelectorExpr:
			if s := g.info.Selections[x]; s != nil && s.Kind() == types.MethodVal {
				if _, ptr := s.Obj().(*types.Func).Signature().Recv().Type().(*types.Pointer); ptr && !isPointer(s.Recv()) {
					if v := g.held(x.X); v != nil {
						g.boxed[v] = true
					}
				}
				if _, ptr := s.Obj().(*types.Func).Signature().Recv().Type().(*types.Pointer); ptr { // it takes the address of what it is called on
					g.aliased(x.X)
					t := s.Recv()
					for _, i := range s.Index()[:len(s.Index())-1] { // and of what is embedded there
						if p, ok := t.Underlying().(*types.Pointer); ok {
							t = p.Elem()
						}
						u, ok := t.Underlying().(*types.Struct)
						if !ok {
							break
						}
						g.alias(g.fieldClass(u.Field(i)))
						t = u.Field(i).Type()
					}
				}
			}
		}
		return true
	})
	for v := range inner {
		if writes[v] > 0 || g.isResult(v) {
			if g.boxed[v] = true; loops[v] {
				g.odd[v] = "each round of the loop has its own, and inner functions use it"
			}
		}
	}
	for v := range rounds {
		if inner[v] || g.boxed[v] {
			g.odd[v] = "all rounds of the loop share it, as they did before Go 1.22"
		}
	}
	for v := range g.boxed {
		if loops[v] {
			g.odd[v] = "each round of the loop has its own, and more than the loop can change it"
		}
	}
}

func (g *goFlow) isResult(o types.Object) bool {
	var t *ast.FuncType
	switch d := g.declared[o].(type) {
	case *ast.FuncDecl:
		t = d.Type
	case *ast.FuncLit:
		t = d.Type
	}
	return t != nil && t.Results != nil && o.Pos() >= t.Results.Pos() && o.Pos() < t.Results.End()
}

func isIdent(e ast.Expr) bool { _, ok := ast.Unparen(e).(*ast.Ident); return ok }

// held is the variable that has the place e in itself, not behind a pointer.
func (g *goFlow) held(e ast.Expr) types.Object {
	for {
		switch v := ast.Unparen(e).(type) {
		case *ast.Ident:
			if o, ok := g.info.ObjectOf(v).(*types.Var); ok && !o.IsField() {
				return o
			}
			return nil
		case *ast.SelectorExpr:
			s := g.info.Selections[v]
			if s == nil { // of a package
				return g.info.Uses[v.Sel]
			}
			if s.Kind() == types.FieldVal && s.Indirect() || isPointer(g.info.TypeOf(v.X)) {
				return nil
			}
			e = v.X
		case *ast.IndexExpr:
			if t := g.info.TypeOf(v.X); t == nil {
				return nil
			} else if _, ok := t.Underlying().(*types.Array); !ok {
				return nil
			}
			e = v.X
		default:
			return nil
		}
	}
}

func (g *goFlow) alias(c int) {
	if !slices.Contains(g.Alias, c) {
		g.Alias = append(g.Alias, c)
	}
}

// element notes that something leads to the elements of an array.
func (g *goFlow) element(t types.Type) {
	if t != nil {
		g.alias(g.Types[g.typ(t)].In)
	}
}

// aliased notes that a pointer to a field or an element exists.
func (g *goFlow) aliased(e ast.Expr) {
	add := g.alias
	switch v := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		if s := g.info.Selections[v]; s != nil && s.Kind() == types.FieldVal {
			add(g.fieldClass(s.Obj().(*types.Var)))
		}
	case *ast.IndexExpr:
		if t := g.info.TypeOf(v.X); t != nil {
			add(g.Types[g.typ(t)].In)
		}
	}
}

// reads tells whether a use of a package variable leaves it as it is, and what is in it too.
func (g *goFlow) reads(stack []ast.Node, o *types.Var) bool {
	i := len(stack) - 1
	if s, ok := stack[i-1].(*ast.SelectorExpr); ok && s.Sel == stack[i] { // pkg.Var
		i--
	}
	t := o.Type()
	for ; i > 0; i-- {
		me := stack[i]
		switch p := stack[i-1].(type) {
		case *ast.ParenExpr:
		case *ast.SelectorExpr:
			s := g.info.Selections[p]
			if s == nil || s.Kind() != types.FieldVal || s.Indirect() || isPointer(t) {
				return false
			}
			t = s.Type()
		case *ast.IndexExpr:
			if p.X != me {
				return flat(t)
			}
			switch x := t.Underlying().(type) {
			case *types.Map:
				t = x.Elem()
			case *types.Slice:
				t = x.Elem()
			case *types.Array:
				t = x.Elem()
			case *types.Basic:
				return true
			default:
				return false
			}
		case *ast.RangeStmt:
			switch x := t.Underlying().(type) {
			case *types.Map:
				return p.X == me && flat(x.Elem()) && flat(x.Key())
			case *types.Slice:
				return p.X == me && flat(x.Elem())
			}
			return p.X == me && flat(t)
		case *ast.CallExpr:
			return slices.Contains(p.Args, ast.Expr(me.(ast.Expr))) && (flat(t) || isBuiltin(g.info, p, "len"))
		case *ast.AssignStmt:
			return slices.Contains(p.Rhs, me.(ast.Expr)) && flat(t)
		case *ast.IncDecStmt, *ast.SliceExpr:
			return false
		case *ast.UnaryExpr:
			return p.Op != token.AND && flat(t)
		default:
			return flat(t)
		}
	}
	return false
}

// flat tells that a value leads to nothing that can be changed.
func flat(t types.Type) bool {
	switch x := t.Underlying().(type) {
	case *types.Basic:
		return x.Kind() != types.UnsafePointer
	case *types.Struct:
		for f := range x.Fields() {
			if !flat(f.Type()) {
				return false
			}
		}
		return true
	case *types.Array:
		return flat(x.Elem())
	}
	return false
}

// ---- types and classes

func (g *goFlow) classOf(key string) int {
	c, ok := g.class[key]
	if !ok {
		c = len(g.class)
		g.class[key] = c
	}
	return c
}

// Structs that have the same fields can be converted into each other, and pointers to them. So a class is about the names of
// all fields, and what is of a named type is in the class of what that stands for.

// structs notes the fields of each struct that is in a type.
func (g *goFlow) structs(t types.Type) {
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if seen[t] {
			return
		}
		seen[t] = true
		switch u := types.Unalias(t).(type) {
		case *types.Named:
			if u.Obj().Pkg() != nil && len(seen) > 1 && g.looked[u.Obj().Pkg()] {
				return
			}
			walk(u.Origin().Underlying())
		case *types.Pointer:
			walk(u.Elem())
		case *types.Slice:
			walk(u.Elem())
		case *types.Array:
			walk(u.Elem())
		case *types.Chan:
			walk(u.Elem())
		case *types.Map:
			walk(u.Key())
			walk(u.Elem())
		case *types.Signature:
			for v := range u.Params().Variables() {
				walk(v.Type())
			}
			for v := range u.Results().Variables() {
				walk(v.Type())
			}
		case *types.Struct:
			k := fieldNames(u)
			for f := range u.Fields() {
				g.canon[f.Origin()] = k
				walk(f.Type())
			}
		}
	}
	walk(t)
}

func fieldNames(s *types.Struct) string {
	var b strings.Builder
	b.WriteString("struct{")
	for f := range s.Fields() {
		b.WriteString(f.Name() + ";")
	}
	return b.String() + "}"
}

func (g *goFlow) fieldClass(v *types.Var) int {
	v = v.Origin()
	k, ok := g.canon[v]
	if !ok && v.Pkg() != nil && !g.looked[v.Pkg()] {
		g.looked[v.Pkg()] = true
		for _, n := range v.Pkg().Scope().Names() {
			if o, ok := v.Pkg().Scope().Lookup(n).(*types.TypeName); ok {
				g.structs(types.Unalias(o.Type()).Underlying())
			}
		}
		k, ok = g.canon[v]
	}
	if !ok { // nothing tells which others are like it
		return anyClass
	}
	return g.classOf("field " + v.Name() + " of " + k)
}

// key names a type, the same for all that a generic one stands for and that can be converted into each other, or is empty if
// it can be any.
func (g *goFlow) key(t types.Type) string { return g.keyIn(t, 0) }

func (g *goFlow) keyIn(t types.Type, deep int) string {
	if deep > 12 { // it has itself in it
		return "..."
	}
	of := func(before string, ts ...types.Type) string {
		for _, t := range ts {
			k := g.keyIn(t, deep+1)
			if k == "" {
				return ""
			}
			before += k + " "
		}
		return before
	}
	switch x := types.Unalias(t).(type) {
	case *types.TypeParam:
		return ""
	case *types.Named:
		return g.keyIn(x.Underlying(), deep)
	case *types.Pointer:
		return of("*", x.Elem())
	case *types.Slice:
		return of("[]", x.Elem())
	case *types.Array:
		return of(fmt.Sprintf("[%d]", x.Len()), x.Elem())
	case *types.Chan:
		return of("chan ", x.Elem())
	case *types.Map:
		return of("map ", x.Key(), x.Elem())
	case *types.Basic:
		return types.Typ[x.Kind()].Name() // byte is uint8
	case *types.Struct:
		return fieldNames(x)
	case *types.Interface:
		var ms []string
		for m := range x.Methods() {
			ms = append(ms, m.Name())
		}
		return "interface{" + strings.Join(ms, ";") + "}"
	case *types.Signature:
		return "func"
	}
	return ""
}

func (g *goFlow) cell(t types.Type) int {
	if k := g.key(t); k != "" {
		return g.classOf("cell " + k)
	}
	return anyClass
}

func (g *goFlow) typ(t types.Type) int {
	if t == nil {
		return 0
	}
	if i, ok := g.typs.At(t).(int); ok {
		return i
	}
	i := len(g.Types)
	g.typs.Set(t, i)
	g.Types = append(g.Types, FlowType{})
	x := FlowType{Cell: g.cell(t), Refs: !flat(t)}
	in := func(t types.Type) int {
		if k := g.key(t); k != "" {
			return g.classOf("in " + k)
		}
		return anyClass
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		x.Named = g.number(n)
	}
	if _, ok := types.Unalias(t).(*types.TypeParam); ok || types.IsInterface(t) {
		x.Any = true
	} else {
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			x.K, x.El = "ptr", g.typ(u.Elem())
		case *types.Slice:
			x.K, x.El, x.In = "list", g.typ(u.Elem()), in(u.Elem())
		case *types.Map:
			x.K, x.El, x.In = "map", g.typ(u.Elem()), in(u.Elem())
			if !flat(u.Key()) {
				x.Key = g.typ(u.Key())
			}
		case *types.Array:
			x.El, x.In = g.typ(u.Elem()), in(u.Elem())
		case *types.Struct:
			x.K = "struct"
			for f := range u.Fields() {
				x.F = append(x.F, FlowField{f.Name(), g.fieldClass(f), g.typ(f.Type())})
			}
		}
	}
	g.Types[i] = x
	return i
}

// number is a number for a named type, the same for all that a generic one stands for.
func (g *goFlow) number(n *types.Named) int {
	o := n.Origin().Obj()
	if g.numbers[o] == 0 {
		g.numbers[o] = len(g.numbers) + 1
	}
	return g.numbers[o]
}

// reach are the classes that who gets a value of a type can write. All of them if it can be anything.
//
// What a library's struct holds is only followed through the fields that the module names itself. For the others, it was noted
// when the module put something there. A library's lists and maps are like any others.
func (g *goFlow) reach(t types.Type) (cs []int, all bool) {
	out, seen, fields := map[int]bool{}, map[types.Type]bool{}, map[*types.Var]bool{}
	var walk func(t types.Type, held bool)
	walk = func(t types.Type, held bool) { // held: it is in a place that can be written
		if t == nil || all {
			return
		}
		if held {
			if out[g.cell(t)] = true; g.key(t) == "" {
				all = true
			}
		}
		k := types.Unalias(t)
		lib := false
		if n, ok := k.(*types.Named); ok && !g.own(n) {
			_, lib = n.Underlying().(*types.Struct)
		}
		if seen[k] && !held {
			return
		}
		was := seen[k]
		seen[k] = true
		switch u := k.Underlying().(type) {
		case *types.Pointer:
			if !was {
				walk(u.Elem(), true)
			}
		case *types.Slice:
			if !was {
				out[g.Types[g.typ(k)].In] = true
				walk(u.Elem(), true)
			}
		case *types.Map:
			if !was {
				out[g.Types[g.typ(k)].In] = true
				walk(u.Elem(), true)
				walk(u.Key(), false)
			}
		case *types.Chan:
			walk(u.Elem(), false)
		case *types.Array:
			if held {
				out[g.Types[g.typ(k)].In] = true
			}
			walk(u.Elem(), held)
		case *types.Struct:
			for f := range u.Fields() {
				if lib && !g.selected[f.Origin()] {
					continue
				}
				if held {
					if fields[f] {
						continue
					}
					c := g.fieldClass(f)
					fields[f], out[c] = true, true
					all = all || c == anyClass
				} else if was {
					continue
				}
				if lib && types.IsInterface(f.Type()) { // that was noted then
					continue
				}
				walk(f.Type(), held)
			}
		case *types.Basic:
			all = all || u.Kind() == types.UnsafePointer
		case *types.Interface:
			if _, ok := k.(*types.TypeParam); ok || u.Empty() {
				all = true
				return
			}
			if was {
				return
			}
			for _, n := range g.named {
				if g.implements(n, u) {
					walk(types.NewPointer(n), false)
				}
			}
			for _, t := range g.others {
				if types.Implements(t, u) || types.Implements(types.NewPointer(t), u) {
					walk(types.NewPointer(t), false)
				}
			}
		}
	}
	walk(t, false)
	return slices.Sorted(maps.Keys(out)), all
}

func classes(cs []int, all bool) []int {
	if all {
		return []int{anyClass}
	}
	return cs
}

// own tells whether a type is of the module.
func (g *goFlow) own(n *types.Named) bool {
	return slices.ContainsFunc(g.all, func(p *packages.Package) bool { return p.Module != nil && p.Types == n.Obj().Pkg() })
}

func (g *goFlow) implements(n *types.Named, i *types.Interface) bool {
	ptr := types.NewPointer(n)
	if n.TypeParams().Len() == 0 {
		return types.Implements(ptr, i)
	}
	for m := range i.Methods() {
		if o, _, _ := types.LookupFieldOrMethod(ptr, true, m.Pkg(), m.Name()); o == nil {
			return false
		}
	}
	return true
}

// ---- code that isn't recorded

// unseen is for a file of the module that isn't recorded, such as a generated one: nobody sees when it writes.
func (g *goFlow) unseen(f *ast.File) {
	at := g.p.Fset.PositionFor(f.Pos(), false).Filename
	if rel, err := filepath.Rel(g.dir, at); err == nil {
		at = filepath.ToSlash(rel)
	}
	line := 0
	wild := func(cs ...int) {
		for _, c := range cs {
			if !slices.Contains(g.Always, c) {
				g.Always, g.Unseen = append(g.Always, c), append(g.Unseen, fmt.Sprint(at, ":", line))
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			return true
		}
		line = g.pos(n.Pos())[0]
		var to []ast.Expr
		switch x := n.(type) {
		case *ast.AssignStmt:
			to = x.Lhs
		case *ast.IncDecStmt:
			to = []ast.Expr{x.X}
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				to = []ast.Expr{x.X}
			}
		case *ast.CallExpr:
			for _, b := range []string{"append", "copy", "clear", "delete"} {
				if isBuiltin(g.info, x, b) && len(x.Args) > 0 {
					wild(g.Types[g.typ(g.info.TypeOf(x.Args[0]))].In)
				}
			}
			for _, a := range x.Args {
				if s, ok := g.info.TypeOf(x.Fun).(*types.Signature); ok && s != nil && !g.mine(x) {
					if cs, all := g.reach(g.info.TypeOf(a)); all {
						wild(anyClass)
					} else {
						wild(cs...)
					}
				}
			}
		}
		for _, e := range to {
			switch v := ast.Unparen(e).(type) {
			case *ast.SelectorExpr:
				if s := g.info.Selections[v]; s != nil && s.Kind() == types.FieldVal {
					wild(g.fieldClass(s.Obj().(*types.Var)))
				}
			case *ast.IndexExpr:
				if t := g.info.TypeOf(v.X); t != nil {
					wild(g.Types[g.typ(t)].In)
				}
			case *ast.StarExpr:
				wild(g.Flow.under(g.typ(g.info.TypeOf(v)))...)
			}
		}
		return true
	})
}

// ---- what the code does

// body reads one function. Those in it are read where they stand.
func (g *goFlow) body(recv *ast.FieldList, t *ast.FuncType, b *ast.BlockStmt) {
	id, ok := g.id(b)
	if !ok {
		return
	}
	was := *g
	defer func() { g.fn, g.in, g.seg, g.some, g.head = was.fn, was.in, was.seg, was.some, was.head }()
	g.fn, g.some, g.head = id, false, false
	x := FlowFn{Recv: recv != nil, Pos: []int{}, In: []int{}, Out: []int{}}
	at := 0
	for _, l := range []*ast.FieldList{recv, t.Params} {
		if l == nil {
			continue
		}
		for _, f := range l.List {
			for _, n := range f.Names {
				if n.Name != "_" {
					x.Pos, x.In = append(x.Pos, at), append(x.In, g.typ(g.info.TypeOf(n)))
					g.Vars[g.variable(g.info.Defs[n])].P = len(x.Pos)
				}
				at++
			}
			if f.Names == nil {
				at++
			}
		}
	}
	var named []types.Object
	if t.Results != nil {
		for _, f := range t.Results.List {
			for _, n := range f.Names {
				if n.Name != "_" {
					x.Out = append(x.Out, g.typ(g.info.TypeOf(n)))
					named = append(named, g.info.Defs[n])
				}
			}
			if f.Names == nil {
				x.Out = append(x.Out, g.typ(g.info.TypeOf(f.Type)))
			}
		}
	}
	x.Args = at
	if recv != nil && len(recv.List) == 1 {
		if t := g.info.TypeOf(recv.List[0].Type); t != nil {
			if n := namedOf(t); n != nil {
				x.Of, x.Ptr, x.Part = g.number(n), isPointer(t), g.embeddable(n)
			}
		}
	}
	g.Fns[id] = x
	g.seg = g.t.Fns[id].Seg
	for _, o := range named {
		a := g.pos(b.Lbrace)
		at := [4]int{a[0], a[1], a[0], a[1]}
		g.site(FlowSite{At: at, V: g.variable(o), From: &Ex{K: exZero, At: at, T: g.typ(o.Type())}, Decl: true})
	}
	g.block(b.List, named)
}

// segAt is the segment that a statement is in.
func (g *goFlow) segAt(x token.Pos) int {
	at, best := g.pos(x), -1
	for _, i := range g.segs[g.fn] {
		if s := g.t.Segs[i]; !before(at, s.A) && (before(at, s.B) || at == s.A) && !g.part(i) && (best < 0 || !before(s.A, g.t.Segs[best].A)) {
			best = i
		}
	}
	return max(best, 0)
}

// part tells whether a segment is a part of an expression.
func (g *goFlow) part(i int) bool { return g.t.Segs[i].Part }

func (g *goFlow) variable(o types.Object) int {
	if i, ok := g.vars[o]; ok {
		return i
	}
	i := len(g.Vars)
	g.vars[o] = i
	v := FlowVar{N: o.Name(), Fn: g.fn, T: g.typ(o.Type()), Box: g.boxed[o], Why: g.odd[o]}
	switch d := g.declared[o].(type) {
	case *ast.FuncDecl:
		if k, ok := g.id(d.Body); d.Body != nil && ok {
			v.Fn = k
		}
	case *ast.FuncLit:
		if k, ok := g.id(d.Body); ok {
			v.Fn = k
		}
	}
	g.Vars = append(g.Vars, v)
	return i
}

func (g *goFlow) site(s FlowSite) {
	s.Fn, s.Seg, s.Late = g.fn, g.seg, s.Late || g.head
	g.Sites = append(g.Sites, s)
}

func (g *goFlow) block(ss []ast.Stmt, named []types.Object) {
	for _, s := range ss {
		g.stmt(s, named)
	}
}

func (g *goFlow) lines(a, z token.Pos) { g.in = [2]int{g.pos(a)[0], g.pos(z)[0]} }

func (g *goFlow) stmt(s ast.Stmt, named []types.Object) {
	if s == nil {
		return
	}
	g.seg, g.some = g.segAt(s.Pos()), false
	g.lines(s.Pos(), s.End())
	switch v := s.(type) {
	case *ast.LabeledStmt:
		if g.stmt(v.Stmt, named); true {
			return
		}
	case *ast.BlockStmt:
		g.block(v.List, named)
	case *ast.ExprStmt:
		g.ex(v.X)
	case *ast.SendStmt:
		g.ex(v.Chan)
		g.ex(v.Value)
		cs, all := g.reach(g.info.TypeOf(v.Value))
		g.wild(FlowSite{At: g.span(v), C: cs, All: all, Keeps: classes(cs, all), Wild: "it was sent through a channel"})
	case *ast.DeferStmt:
		g.call(v.Call, "defer")
	case *ast.GoStmt:
		g.call(v.Call, "go")
	case *ast.ReturnStmt:
		at := g.span(v)
		r := FlowRet{Fn: g.fn, Seg: g.seg, At: at, X: []*Ex{}}
		n := len(g.Fns[g.fn].Out)
		switch {
		case len(named) > 0: // a function that runs on the way out can still change them
			var xs []*Ex
			for _, e := range v.Results {
				xs = append(xs, g.ex(e))
			}
			for i, o := range named {
				x := &Ex{K: exVar, At: at, T: g.typ(o.Type()), V: g.variable(o)}
				if g.boxed[o] {
					x = g.none(at, "an inner function can change the result on the way out")
				} else if len(xs) == n {
					x = xs[i]
				} else if len(xs) == 1 {
					x = nth(xs[0], i, g.typ(o.Type()))
				} else if len(xs) > 0 { // some results have the name _
					x = g.none(at, "some of the results have no name")
				}
				r.X = append(r.X, x)
			}
		case len(v.Results) == 1 && n > 1:
			x := g.ex(v.Results[0])
			for i := range n {
				r.X = append(r.X, nth(x, i, g.Fns[g.fn].Out[i]))
			}
		default:
			for _, e := range v.Results {
				r.X = append(r.X, g.ex(e))
			}
		}
		for len(r.X) < n {
			r.X = append(r.X, g.none(at, "the result has no name"))
		}
		r.X = r.X[:n]
		g.Rets = append(g.Rets, r)
	case *ast.AssignStmt:
		g.assign(v)
	case *ast.IncDecStmt:
		one := g.one(v)
		g.write(v, v.X, &Ex{K: exOp, At: g.span(v), T: g.typ(g.info.TypeOf(v.X)), X: []*Ex{g.ex(v.X), one}, Op: g.operator(counting(v.Tok), v.X)}, true)
	case *ast.DeclStmt:
		d, ok := v.Decl.(*ast.GenDecl)
		if !ok || d.Tok != token.VAR {
			return
		}
		for _, sp := range d.Specs {
			vs := sp.(*ast.ValueSpec)
			var xs []*Ex
			for _, e := range vs.Values {
				xs = append(xs, g.ex(e))
			}
			for i, n := range vs.Names {
				if n.Name == "_" {
					continue
				}
				var x *Ex
				switch {
				case len(xs) == len(vs.Names):
					x = xs[i]
				case len(xs) == 1:
					x = nth(xs[0], i, g.typ(g.info.TypeOf(n)))
				default:
					x = &Ex{K: exZero, At: g.span(n), T: g.typ(g.info.TypeOf(n))}
				}
				g.write(v, n, x, len(xs) > 0)
			}
		}
	case *ast.IfStmt:
		g.lines(v.Pos(), v.Cond.End())
		if v.Init != nil {
			g.eventful = func(e ast.Expr) bool { return g.heads.quick(e) || g.heads.holds(e, v.Cond) }
			g.simple(v.Init)
			g.eventful = nil
		}
		g.ex(v.Cond)
		g.block(v.Body.List, named)
		if v.Else != nil {
			g.stmt(v.Else, named)
		}
	case *ast.SwitchStmt:
		g.lines(v.Pos(), v.Body.Lbrace)
		if v.Init != nil {
			g.before(v, v.Init)
		}
		if v.Tag != nil {
			g.ex(v.Tag)
		}
		seg := g.seg
		for _, c := range v.Body.List {
			c := c.(*ast.CaseClause)
			g.seg, g.some = seg, true
			g.lines(c.Pos(), c.Colon)
			for _, e := range c.List {
				g.ex(e)
			}
		}
		for _, c := range v.Body.List {
			g.block(c.(*ast.CaseClause).Body, named)
		}
	case *ast.TypeSwitchStmt:
		g.lines(v.Pos(), v.Body.Lbrace)
		if v.Init != nil {
			g.before(v, v.Init)
		}
		var x ast.Expr
		switch a := v.Assign.(type) {
		case *ast.ExprStmt:
			x = a.X
		case *ast.AssignStmt:
			x = a.Rhs[0]
		}
		from := g.ex(ast.Unparen(x).(*ast.TypeAssertExpr).X)
		for _, c := range v.Body.List {
			c := c.(*ast.CaseClause)
			if o := g.info.Implicits[c]; o != nil {
				g.seg = g.segFrom(c.Colon + 1)
				x := *from
				x.T = g.typ(o.Type())
				g.Sites = append(g.Sites, FlowSite{Fn: g.fn, Seg: g.seg, At: g.start(g.seg), V: g.variable(o), From: &x, Decl: true})
			}
			g.block(c.Body, named)
		}
	case *ast.SelectStmt:
		seg := g.seg
		for _, c := range v.Body.List {
			c := c.(*ast.CommClause)
			g.seg, g.some = seg, true
			g.lines(c.Pos(), c.Colon)
			at := g.span(c)
			switch s := c.Comm.(type) {
			case *ast.SendStmt:
				g.ex(s.Chan)
				g.ex(s.Value)
				cs, all := g.reach(g.info.TypeOf(s.Value))
				g.seg = g.segFrom(c.Colon + 1)
				g.wild(FlowSite{At: g.start(g.seg), C: cs, All: all, Keeps: classes(cs, all), Wild: "it was sent through a channel"})
			case *ast.ExprStmt:
				g.ex(s.X)
			case *ast.AssignStmt:
				g.ex(s.Rhs[0])
				g.seg = g.segFrom(c.Colon + 1)
				for _, l := range s.Lhs {
					g.write(s, l, g.none(at, "it came through a channel"), false)
				}
			}
		}
		for _, c := range v.Body.List {
			g.block(c.(*ast.CommClause).Body, named)
		}
	case *ast.ForStmt:
		g.loop(v, named)
	case *ast.RangeStmt:
		g.ranges(v, named)
	}
}

// segFrom is the segment that starts at a place, and start is that place.
func (g *goFlow) segFrom(x token.Pos) int {
	at := g.pos(x)
	for _, i := range g.segs[g.fn] {
		if g.t.Segs[i].A == at {
			return i
		}
	}
	return g.seg
}
func (g *goFlow) start(seg int) [4]int {
	a := g.t.Segs[seg].A
	return [4]int{a[0], a[1], a[0], a[1]}
}

// simple is a statement in the head of another one.
func (g *goFlow) simple(s ast.Stmt) {
	in := g.in
	seg := g.seg
	g.stmt(s, nil)
	g.in, g.seg = in, seg
}

// before is a statement in the head of one that is taken apart to log it, if it can be.
func (g *goFlow) before(of, s ast.Stmt) {
	l, loop := of.(*ast.ForStmt)
	g.quiet, g.eventful = !g.heads.parts(of), func(e ast.Expr) bool { return g.heads.quick(e) && !(loop && g.heads.rounds(l, e)) }
	g.simple(s)
	g.quiet, g.eventful = false, nil
}

func (g *goFlow) assign(v *ast.AssignStmt) {
	if v.Tok != token.ASSIGN && v.Tok != token.DEFINE {
		x := g.ex(v.Lhs[0])
		g.write(v, v.Lhs[0], &Ex{K: exOp, At: g.span(v), T: x.T, X: []*Ex{x, g.ex(v.Rhs[0])}, Op: g.operator(assigning(v.Tok), v.Lhs[0], v.Rhs[0])}, true)
		return
	}
	var xs []*Ex
	for _, e := range v.Rhs {
		xs = append(xs, g.ex(e))
	}
	for i, l := range v.Lhs {
		x := xs[0]
		if len(xs) == len(v.Lhs) {
			x = xs[i]
		} else {
			x = nth(x, i, g.typ(g.info.TypeOf(l)))
		}
		g.write(v, l, x, true)
	}
}

// nth is one of several that an expression has. The second of v, ok := m[k] only tells whether there was one.
func nth(x *Ex, i, t int) *Ex {
	y := *x
	switch {
	case x.K == exCall:
		y.R, y.T = i, t
	case i > 0 && x.K != exNone && x.K != exLib:
		return &Ex{K: exOp, At: x.At, T: t, X: []*Ex{x}}
	}
	return &y
}

// pureName is what rewrite logs a place as, or nothing.
func pureName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		if v.Name != "_" {
			return v.Name
		}
	case *ast.SelectorExpr:
		if x := pureName(v.X); x != "" {
			return x + "." + v.Sel.Name
		}
	}
	return ""
}

// write is an assignment of x to e in statement s.
func (g *goFlow) write(s ast.Node, e ast.Expr, x *Ex, logged bool) {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok && id.Name == "_" {
		return
	}
	w := FlowSite{At: g.span(s), V: -1, From: x}
	all, from := []ast.Expr{e}, []ast.Expr(nil)
	if a, ok := s.(*ast.AssignStmt); ok {
		all, from = a.Lhs, a.Rhs
	}
	if logged && !g.quiet && (g.eventful == nil || g.eventful(e)) && g.logs(e, all, from) {
		if w.Name = pureName(e); w.Name != "" {
			w.Line = w.At[0]
		}
	}
	if g.place(&w, e); g.step > 0 {
		w.Step, w.Some = g.step, w.Name != "" && !shallow(g.info.TypeOf(e))
		if g.quiet {
			w.From = g.none(w.At, "a goto leads to the head of the loop, and nothing tells whether it did this then")
		}
	}
	g.site(w)
}

// logs tells whether an event says what was assigned to e, one of all that a statement assigns from the others.
func (g *goFlow) logs(e ast.Expr, all, from []ast.Expr) bool {
	_, fn := g.info.TypeOf(e).Underlying().(*types.Signature)
	return !fn && pureName(e) != "" && g.names.same(g.info, all, e, from...)
}

// place says what a site writes.
func (g *goFlow) place(w *FlowSite, e ast.Expr) {
	e = ast.Unparen(e)
	if id, ok := e.(*ast.Ident); ok {
		o := g.info.ObjectOf(id)
		if o.Parent() == o.Pkg().Scope() {
			w.Wild, w.To = "a package variable holds it", nil
			w.Keeps, w.All = g.reach(o.Type())
			w.C, w.Keeps = w.Keeps, nil
			return
		}
		w.V, w.Decl = g.variable(o), g.info.Defs[id] != nil
		if g.boxed[o] {
			w.C = []int{g.cell(o.Type())}
		}
		return
	}
	w.To = g.ex(e)
	if o := g.held(e); o != nil {
		if o.Pkg() != nil && o.Parent() == o.Pkg().Scope() {
			w.Wild = "a package variable holds it"
			w.C, w.All = g.reach(g.info.TypeOf(e))
			return
		}
		if w.V = g.variable(o); !g.boxed[o] {
			return
		}
		w.V = -1
	}
	switch v := e.(type) {
	case *ast.SelectorExpr:
		if s := g.info.Selections[v]; s != nil {
			w.C = []int{g.fieldClass(s.Obj().(*types.Var))}
		}
	case *ast.IndexExpr:
		w.C = []int{g.Types[g.typ(g.info.TypeOf(v.X))].In}
	case *ast.StarExpr:
		w.C = []int{g.cell(g.info.TypeOf(v))}
	}
	w.All = w.C == nil || slices.Contains(w.C, anyClass)
	w.Keeps = classes(g.reach(g.info.TypeOf(e)))
	if v, ok := e.(*ast.IndexExpr); ok {
		if m, ok := g.info.TypeOf(v.X).Underlying().(*types.Map); ok && !flat(m.Key()) {
			w.Keeps = append(w.Keeps, classes(g.reach(m.Key()))...)
		}
	}
}

func (g *goFlow) wild(s FlowSite) {
	if len(s.C) > 0 || s.All || s.Runs {
		s.V = -1
		g.site(s)
	}
}

func (g *goFlow) loop(v *ast.ForStmt, named []types.Object) {
	g.lines(v.Pos(), v.Body.Lbrace)
	seg, body := g.seg, g.segFrom(v.Body.Lbrace+1)
	k := 1 + slices.IndexFunc(g.t.Loops, func(l Loop) bool { return l.Seg == body })
	var first *ast.AssignStmt
	from := map[types.Object]*Ex{}
	if a, ok := v.Init.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
		first = a
		var xs []*Ex
		for _, e := range a.Rhs {
			xs = append(xs, g.ex(e))
		}
		for i, l := range a.Lhs {
			if o := g.held(l); o != nil {
				if x := xs[0]; len(xs) == len(a.Lhs) {
					from[o] = xs[i]
				} else {
					from[o] = nth(x, i, g.typ(o.Type()))
				}
			}
		}
	} else if v.Init != nil {
		g.before(v, v.Init)
	}
	g.seg, g.some, g.head = seg, true, true
	told := func(e ast.Expr) bool { return g.heads.quick(e) && !g.heads.rounds(v, e) }
	if v.Cond != nil {
		g.ex(v.Cond)
	}
	next := map[types.Object]*Ex{}
	switch s := v.Post.(type) {
	case *ast.IncDecStmt:
		x := &Ex{K: exOp, At: g.span(s), T: g.typ(g.info.TypeOf(s.X)), X: []*Ex{g.ex(s.X), g.one(s)}, Op: g.operator(counting(s.Tok), s.X)}
		if g.heads.own(v, s.X) {
			next[g.held(s.X)] = x
		} else {
			g.step, g.quiet, g.eventful = k, !g.heads.parts(v), told
			g.write(s, s.X, x, true)
		}
	case *ast.AssignStmt:
		var xs []*Ex
		for _, e := range s.Rhs {
			xs = append(xs, g.ex(e))
		}
		for i, l := range s.Lhs {
			x := xs[min(i, len(xs)-1)]
			if len(xs) < len(s.Lhs) {
				x = nth(xs[0], i, g.typ(g.info.TypeOf(l)))
			} else if s.Tok != token.ASSIGN {
				x = &Ex{K: exOp, At: g.span(s), T: x.T, X: []*Ex{g.ex(l), x}, Op: g.operator(assigning(s.Tok), l, s.Rhs[0])}
			}
			if g.heads.own(v, l) {
				next[g.held(l)] = x
			} else {
				g.step, g.quiet, g.eventful = k, !g.heads.parts(v), told
				g.write(s, l, x, true)
			}
		}
	case nil:
	default:
		g.simple(s)
	}
	g.seg, g.head, g.step, g.quiet, g.eventful = seg, false, 0, false, nil
	if a, ok := v.Init.(*ast.AssignStmt); ok { // what isn't followed, but can be taken for what else assigns that name on that line
		for _, l := range a.Lhs {
			if (g.heads.early(v, l) || g.heads.rounds(v, l)) && g.logs(l, a.Lhs, a.Rhs) {
				at := g.span(a)
				g.Sites = append(g.Sites, FlowSite{Fn: g.fn, Seg: body, At: at, V: -1, Line: at[0], Name: pureName(l), From: g.none(at, "the head of a loop gave it, and nothing tells in which round")})
			}
		}
	}
	if first != nil {
		for i, l := range first.Lhs {
			o := g.held(l)
			if o == nil || slices.IndexFunc(first.Lhs[:i], func(e ast.Expr) bool { return g.held(e) == o }) >= 0 {
				continue
			}
			w := FlowSite{At: g.span(first), V: g.variable(o), From: from[o], Next: next[o], Loop: k, Decl: true}
			if w.Next == nil {
				w.Next = &Ex{K: exVar, At: g.span(l), T: g.typ(o.Type()), V: w.V}
			}
			if _, fn := o.Type().Underlying().(*types.Signature); fn {
				g.Vars[w.V].Why = "it is a function that the head of a loop changes"
			} else if !g.heads.early(v, l) {
				w.Line, w.Name = w.At[0], pureName(l)
			}
			g.site(w)
		}
	}
	g.block(v.Body.List, named)
}

func (g *goFlow) ranges(v *ast.RangeStmt, named []types.Object) {
	g.lines(v.Pos(), v.X.End())
	x := g.ex(v.X)
	k := 1 + slices.IndexFunc(g.t.Loops, func(l Loop) bool { return l.Seg == g.segFrom(v.Body.Lbrace+1) })
	at := g.span(v.X)
	key, val := &Ex{K: exRound, At: at}, g.none(at, "a function gave it to the loop")
	switch t := g.info.TypeOf(v.X).Underlying().(type) {
	case *types.Slice:
		val = &Ex{K: exElem, At: at, T: g.typ(t.Elem()), X: []*Ex{x, {K: exRound, At: at}}}
	case *types.Array:
		val = &Ex{K: exElem, At: at, T: g.typ(t.Elem()), X: []*Ex{x, {K: exRound, At: at}}}
	case *types.Pointer:
		val = g.none(at, "it is an element of an array")
	case *types.Map:
		key = g.none(at, "which entry of a map a round gets isn't followed")
		val = key
	case *types.Basic:
		if t.Info()&types.IsString != 0 {
			val = &Ex{K: exOp, At: at, T: g.typ(types.Typ[types.Int32]), X: []*Ex{x}}
			key = &Ex{K: exOp, At: at, T: g.typ(types.Typ[types.Int]), X: []*Ex{x}} // letters can be several bytes long
		}
	case *types.Chan:
		key = g.none(at, "it came through a channel")
	default:
		key = val
		g.wild(FlowSite{At: at, Runs: true, Late: true, Wild: "a function gave the rounds of a loop"})
	}
	head := g.span(v)
	head[2], head[3] = at[2], at[3]
	seg := g.seg
	for i, e := range []ast.Expr{v.Key, v.Value} {
		if e == nil {
			continue
		}
		if id, ok := ast.Unparen(e).(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		from := []*Ex{key, val}[i]
		w := FlowSite{At: head, V: -1, From: from, Next: from, Loop: k}
		if g.place(&w, e); w.To == nil && w.V >= 0 {
			if t := g.info.TypeOf(e); t != nil {
				if _, fn := t.Underlying().(*types.Signature); !fn {
					w.Line, w.Name = head[0], pureName(e)
				}
			}
		} else {
			w.Loop, w.Next = 0, nil
		}
		g.seg = seg
		if w.Loop == 0 {
			g.seg = g.segFrom(v.Body.Lbrace + 1)
		}
		g.site(w)
	}
	g.block(v.Body.List, named)
}

// outer reads what is declared outside of functions.
func (g *goFlow) outer(d *ast.GenDecl) {
	ast.Inspect(d, func(n ast.Node) bool {
		if l, ok := n.(*ast.FuncLit); ok {
			g.body(nil, l.Type, l.Body)
			return false
		}
		return true
	})
}

// fixed says what a package variable has, if nothing ever changes it.
func (g *goFlow) fixed(o *types.Var) (x *Ex, file, why string) {
	why = "a package variable, which other code can change"
	if g.loose[o] || g.tested[o.Name()] || o.Exported() && !g.whole {
		return nil, "", why
	}
	for _, p := range g.all {
		if p.Types != o.Pkg() {
			continue
		}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				d, ok := d.(*ast.GenDecl)
				if !ok || d.Tok != token.VAR {
					continue
				}
				for _, s := range d.Specs {
					s := s.(*ast.ValueSpec)
					for i, n := range s.Names {
						if p.TypesInfo.Defs[n] != o {
							continue
						}
						for _, doc := range []*ast.CommentGroup{d.Doc, s.Doc} {
							if doc != nil && slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.HasPrefix(c.Text, "//go:embed ") }) {
								return &Ex{K: exLib, At: [4]int{1, 1, 1, 1}, N: "a file, by go:embed"}, g.recorded[f], ""
							}
						}
						if g.recorded[f] == "" || len(s.Values) != len(s.Names) && len(s.Values) > 0 {
							return nil, "", "a package variable whose value isn't followed"
						}
						was := *g
						g.p, g.info, g.file, g.fn = p, p.TypesInfo, g.recorded[f], -1
						if x = (&Ex{K: exZero, At: g.span(n), T: g.typ(o.Type())}); len(s.Values) > 0 {
							x = g.constant(s.Values[i])
						}
						g.p, g.info, g.file, g.fn = was.p, was.info, was.file, was.fn
						return x, g.recorded[f], ""
					}
				}
			}
		}
	}
	return nil, "", why
}

// constant is an expression outside of functions. Calls there run before the test.
func (g *goFlow) constant(e ast.Expr) *Ex {
	at := g.span(e)
	calls := false
	ast.Inspect(e, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && !g.info.Types[c.Fun].IsType() {
			calls = true
		}
		if _, ok := n.(*ast.FuncLit); ok {
			calls = true
		}
		return !calls
	})
	if calls {
		return g.none(at, "it was worked out before the test")
	}
	return g.ex(e)
}

// ---- expressions

func (g *goFlow) none(at [4]int, why string) *Ex { return &Ex{K: exNone, At: at, N: why} }

func (g *goFlow) ex(e ast.Expr) *Ex {
	if x := g.read[e]; x != nil {
		return x
	}
	x := g.expr(e)
	g.read[e] = x
	if x.At == [4]int{} {
		x.At = g.span(e)
	}
	if x.T == 0 {
		x.T = g.typ(g.info.TypeOf(e))
	}
	return x
}

// one is what ++ adds. It has no text of its own.
func (g *goFlow) one(s *ast.IncDecStmt) *Ex {
	at := g.pos(s.TokPos)
	return &Ex{K: exLit, At: [4]int{at[0], at[1], at[0], at[1]}, N: "1"}
}

func (g *goFlow) exs(es ...ast.Expr) (xs []*Ex) {
	for _, e := range es {
		if e != nil {
			xs = append(xs, g.ex(e))
		}
	}
	return
}

func (g *goFlow) expr(e ast.Expr) *Ex {
	at := g.span(e)
	if tv := g.info.Types[e]; tv.Value != nil {
		x := &Ex{K: exLit}
		if hidden, unseen := g.told(g.info, e); hidden {
			x.N = redacted
			return x
		} else if unseen != "" {
			return &Ex{K: exLib, N: unseen}
		}
		if n, ok := constant.Int64Val(constant.ToInt(tv.Value)); ok && isDuration(tv.Type) { // it is recorded as such a text
			x.N = time.Duration(n).String()
		} else if v := tv.Value.ExactString(); tv.Value.Kind() == constant.Float {
			x.N = tv.Value.String()
		} else if l, lit := ast.Unparen(e).(*ast.BasicLit); !lit || l.Value != v {
			x.N = v
		}
		return x
	} else if tv.IsNil() {
		return &Ex{K: exLit}
	}
	switch v := e.(type) {
	case *ast.ParenExpr:
		return g.ex(v.X)
	case *ast.Ident:
		return g.name(v, v)
	case *ast.FuncLit:
		id, ok := g.id(v.Body)
		if !ok {
			return g.none(at, "it is a function that isn't recorded")
		}
		g.body(nil, v.Type, v.Body)
		return &Ex{K: exFunc, V: id}
	case *ast.CompositeLit:
		return g.made(v, false)
	case *ast.SelectorExpr:
		s := g.info.Selections[v]
		if s == nil {
			return g.name(v.Sel, v)
		}
		if s.Kind() != types.FieldVal {
			if m, ok := s.Obj().(*types.Func); ok && s.Kind() == types.MethodVal {
				if i, ok := g.funcs[m.Origin()]; ok {
					return &Ex{K: exFunc, V: i, X: []*Ex{g.receiver(v, s)}}
				}
			}
			g.ex(v.X)
			if s.Kind() == types.MethodVal { // whoever calls it later has what it is a method of
				cs, all := g.reach(s.Recv())
				if !isPointer(s.Recv()) && !types.IsInterface(s.Recv()) {
					c, a := g.reach(types.NewPointer(s.Recv()))
					cs, all = append(cs, c...), all || a
				}
				if cs = classes(cs, all); len(cs) > 0 {
					g.site(FlowSite{At: at, V: -1, Keeps: cs, Wild: "it was given away"})
				}
			}
			return g.none(at, "it is a method")
		}
		return g.fields(v, s.Index())
	case *ast.IndexExpr:
		t := g.info.TypeOf(v.X)
		if t == nil || g.info.Types[v.Index].IsType() {
			return g.none(at, "it is a function")
		}
		x, i := g.ex(v.X), g.ex(v.Index)
		if m, ok := t.Underlying().(*types.Map); ok && types.IsInterface(m.Key()) { // 1 and int64(1) look the same
			i = g.none(i.At, "its key can have any type")
		}
		switch t.Underlying().(type) {
		case *types.Slice, *types.Map, *types.Array:
			return &Ex{K: exElem, X: []*Ex{x, i}}
		case *types.Pointer:
			return g.none(at, "it is an element of an array")
		case *types.Signature:
			return g.none(at, "it is a function")
		case *types.Basic:
			return &Ex{K: exOp, X: []*Ex{x, i}}
		default:
			return g.none(at, "it is an element of an array")
		}
	case *ast.IndexListExpr:
		return g.none(at, "it is a function")
	case *ast.SliceExpr:
		xs := g.exs(v.X)
		for _, i := range []ast.Expr{v.Low, v.High, v.Max} {
			if i != nil {
				xs = append(xs, g.ex(i))
			}
		}
		return &Ex{K: exOp, X: xs}
	case *ast.StarExpr:
		return &Ex{K: exStar, X: g.exs(v.X)}
	case *ast.UnaryExpr:
		switch v.Op {
		case token.AND:
			if l, ok := ast.Unparen(v.X).(*ast.CompositeLit); ok {
				x := g.made(l, true)
				x.At, x.T = at, g.typ(g.info.TypeOf(v))
				return x
			}
			return &Ex{K: exAddr, X: g.exs(v.X)}
		case token.ARROW:
			g.ex(v.X)
			return g.none(at, "it came through a channel")
		}
		return &Ex{K: exOp, X: g.exs(v.X), Op: g.operator(v.Op, v.X)}
	case *ast.BinaryExpr:
		if v.Op == token.LAND || v.Op == token.LOR {
			x, was := g.ex(v.X), g.some
			g.some = true
			y := g.ex(v.Y)
			g.some = was
			return &Ex{K: exSome, X: []*Ex{x, y}, Op: g.operator(v.Op, v.X, v.Y)}
		}
		x := &Ex{K: exOp, X: g.exs(v.X, v.Y), Op: g.operator(v.Op, v.X, v.Y)}
		if b, ok := g.info.TypeOf(v).Underlying().(*types.Basic); ok && (b.Kind() == types.Int || b.Kind() == types.Int64) && slices.Contains([]token.Token{token.ADD, token.SUB, token.MUL, token.QUO, token.REM}, v.Op) {
			x.N = v.Op.String()
		}
		return x
	case *ast.TypeAssertExpr:
		x := *g.ex(v.X)
		x.T = g.typ(g.info.TypeOf(v.Type))
		if isTuple(g.info.TypeOf(v)) { // v, ok := x.(T)
			return &Ex{K: exCast, T: x.T, X: []*Ex{&x}}
		}
		return &x
	case *ast.CallExpr:
		return g.call(v, "")
	}
	return g.none(at, "codetrace doesn't follow such an expression")
}

// operator names an operator on plain operands, or nothing. What fractions give can't be checked from their texts.
func (g *goFlow) operator(op token.Token, xs ...ast.Expr) string {
	kind := ""
	for _, x := range xs {
		t := g.info.TypeOf(x)
		if t == nil {
			return ""
		}
		b, ok := t.Underlying().(*types.Basic)
		if !ok {
			return ""
		}
		k := ""
		switch {
		case b.Info()&types.IsBoolean != 0:
			k = "bool"
		case b.Info()&types.IsString != 0:
			k = "text"
		case b.Info()&types.IsInteger != 0:
			if k = "whole"; b.Kind() == types.Int || b.Kind() == types.Int64 || b.Kind() == types.UntypedInt || b.Kind() == types.UntypedRune {
				k = "int"
			}
		default:
			return ""
		}
		if kind = cmp.Or(kind, k); k != kind {
			if k == "bool" || k == "text" || kind == "bool" || kind == "text" {
				return ""
			}
			kind = "whole" // the count of a shift can have another type
		}
	}
	return kind + " " + op.String()
}

// assigning is the operator of += and the like, and counting that of ++ and --.
func assigning(t token.Token) token.Token { return t - token.ADD_ASSIGN + token.ADD }
func counting(t token.Token) token.Token {
	if t == token.DEC {
		return token.SUB
	}
	return token.ADD
}

func isDuration(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Duration"
}

func (g *goFlow) name(id *ast.Ident, e ast.Expr) *Ex {
	at := g.span(e)
	switch o := g.info.ObjectOf(id).(type) {
	case *types.Var:
		if o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return &Ex{K: exVar, V: g.variable(o)}
		}
		if !slices.ContainsFunc(g.all, func(p *packages.Package) bool { return p.Types == o.Pkg() && p.Module != nil }) {
			return &Ex{K: exLib, N: o.Pkg().Name() + "." + o.Name()}
		}
		if _, ok := g.vars[o]; !ok {
			i := g.variable(o)
			g.Vars[i].Fn = -1
			x, file, why := g.fixed(o)
			v := &g.Vars[i]
			v.Fixed, v.File, v.Why = x, file, why
		}
		return &Ex{K: exVar, V: g.vars[o]}
	case *types.Func:
		return g.none(at, "it is a function")
	}
	return g.none(at, "codetrace doesn't follow such a name")
}

// fields is a field, with the embedded ones on the way to it.
func (g *goFlow) fields(v *ast.SelectorExpr, index []int) *Ex {
	x, at := g.ex(v.X), g.span(v)
	t := g.info.TypeOf(v.X)
	for _, i := range index {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		s, ok := t.Underlying().(*types.Struct)
		if !ok {
			return g.none(at, "codetrace doesn't follow such a field")
		}
		f := s.Field(i)
		t = f.Type()
		x = &Ex{K: exField, At: at, T: g.typ(t), N: f.Name(), X: []*Ex{x}}
	}
	return x
}

func namedOf(t types.Type) *types.Named {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	n, _ := types.Unalias(t).(*types.Named)
	return n
}

func (g *goFlow) made(v *ast.CompositeLit, ptr bool) *Ex {
	x := &Ex{K: exMake, At: g.span(v), T: g.typ(g.info.TypeOf(v)), P: ptr, X: []*Ex{}, Ks: []string{}}
	t := g.info.TypeOf(v).Underlying()
	if p, ok := t.(*types.Pointer); ok { // {…} in a list of pointers
		t, x.P = p.Elem().Underlying(), true
	}
	at := 0
	for i, e := range v.Elts {
		k := ""
		kv, ok := e.(*ast.KeyValueExpr)
		if ok {
			e = kv.Value
		}
		switch u := t.(type) {
		case *types.Struct:
			if k = u.Field(min(i, u.NumFields()-1)).Name(); ok {
				k = kv.Key.(*ast.Ident).Name
			}
		case *types.Map:
			if g.ex(kv.Key).K == exLit && g.ex(kv.Key).N != redacted && g.info.Types[kv.Key].Value != nil {
				k = g.info.Types[kv.Key].Value.ExactString()
			}
			x.P = true
		default:
			if ok {
				n, _ := constant.Int64Val(g.info.Types[kv.Key].Value)
				at = int(n)
			}
			k = strconv.Itoa(at)
			if at++; true {
				_, slice := t.(*types.Slice)
				x.P = x.P || slice
			}
		}
		x.X, x.Ks = append(x.X, g.ex(e)), append(x.Ks, k)
	}
	if n := namedOf(g.info.TypeOf(v)); n != nil && !g.own(n) && len(v.Elts) > 0 && g.fn >= 0 {
		for _, e := range v.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				e = kv.Value
			}
			cs, all := g.reach(g.info.TypeOf(e))
			g.wild(FlowSite{At: g.span(v), C: cs, All: all, Wild: "it was put into a " + n.Obj().Name() + ", which is a library's"})
		}
	}
	x.N = strconv.Itoa(at)
	return x
}

// fills are those among them that write into a list they are given.
var fills = regexp.MustCompile(`\.(Append\w*|EncodeRune|Expand\w*|Unmarshal\w*|GobDecode)$|\.Reader\.`)

// changesNothing has the functions of the standard library that change nothing of what they get.
var changesNothing = regexp.MustCompile(`^(fmt\.(Print|Sprint|Fprint|Errorf)|errors\.(New|Is|Join|Unwrap)|bytes\.(Equal|Compare|Contains|Count|HasPrefix|HasSuffix|Index|LastIndex)|reflect\.(TypeOf|Type\.|Value\.(Type|Kind|Len|NumField|IsNil|IsValid|IsZero|String|Int|Uint|Float|Bool)$)|(strings|strconv|math|math/bits|unicode|unicode/utf8|time|path|path/filepath|regexp|cmp|context|testing|log|log/slog|sync)\.|encoding/json\.(Marshal|NewDecoder$|NewEncoder$)|net/http\.(StatusText|Request\.(Context|PathValue|UserAgent|Referer|Cookie|Cookies|BasicAuth)|Header\.(Get|Values))$|net/url\.(URL\.(Query|String)|Values\.(Get|Has|Encode))$|reflect\.DeepEqual|runtime\.(Goexit|Gosched|KeepAlive|NumGoroutine|NumCPU|GOMAXPROCS|Caller)$|(slices|maps)\.(Contains|Index|Equal|Compare|Max|Min|IsSorted|BinarySearch|Clone|Keys|Values|Concat|Collect))`)

// callsNow has functions of the standard library that call a function they are given only until they return.
var callsNow = regexp.MustCompile(`^(sort|slices|strings|bytes|maps)\.|^sync\.(Once\.Do|Map\.Range)$|^path/filepath\.Walk|^io/fs\.WalkDir$|^go/ast\.(Inspect|Walk)$|^regexp\.Regexp\.Replace`)

// makesNew has functions of the standard library whose list or map nobody else has.
var makesNew = regexp.MustCompile(`^(strings\.(Split|SplitN|SplitAfter|SplitAfterN|Fields|FieldsFunc)|regexp\.Regexp\.(Split|Find(All)?String(Submatch)?(Index)?)|os\.(ReadFile|Environ)|io\.ReadAll|encoding/json\.Marshal(Indent)?|encoding/hex\.DecodeString|encoding/base64\.Encoding\.DecodeString|path/filepath\.Glob|bytes\.Clone|slices\.(Clone|Concat|Collect|Sorted)|maps\.Clone)$`)

// keepsNothing has functions of the standard library that are done with what they are given when they return. sort.Reverse
// and what gives an iterator keep it, and who reads from a given reader hands it the list to fill.
var keepsNothing = regexp.MustCompile(`^(encoding/(json|xml)\.(Unmarshal|Decoder\.Decode)|encoding/binary\.Read|fmt\.(Scan|Sscan|Fscan)(f|ln)?|` +
	`sort\.(Sort|Stable|Slice|SliceStable|Ints|Strings|Float64s|Find|Search\w*|(Slice|Ints|Strings|Float64s)?(Is|Are)Sorted|(Int|String|Float64)Slice\.\w+)|` +
	`slices\.(Sort|SortFunc|SortStableFunc|Reverse|Delete|DeleteFunc|Compact|CompactFunc|Clip|Grow)|maps\.DeleteFunc)$`)

// fillsNew has those among them that put only copies into what they are given.
var fillsNew = regexp.MustCompile(`^(encoding/json\.|fmt\.)`)

func holdsFlat(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return flat(u.Elem())
	case *types.Map:
		return flat(u.Elem()) && flat(u.Key())
	}
	return false
}

// mine tells whether a call is of a function that is recorded.
func (g *goFlow) mine(c *ast.CallExpr) bool {
	f := typeutil.StaticCallee(g.info, c)
	if f == nil {
		return false
	}
	_, ok := g.funcs[f.Origin()]
	return ok
}

func (g *goFlow) call(c *ast.CallExpr, how string) *Ex {
	at := g.span(c)
	if g.info.Types[c.Fun].IsType() {
		x := g.ex(c.Args[0])
		if b, ok := g.info.TypeOf(c).Underlying().(*types.Basic); ok && b.Kind() == types.UnsafePointer {
			g.unsafe(at)
		}
		return g.converted(x, g.info.TypeOf(c.Args[0]), g.info.TypeOf(c), at)
	}
	fun := ast.Unparen(c.Fun)
	if id, ok := fun.(*ast.Ident); ok {
		if b, ok := g.info.Uses[id].(*types.Builtin); ok {
			return g.builtin(b.Name(), c)
		}
	}
	if g.head && how == "" {
		how = "head"
	}
	if s, ok := fun.(*ast.SelectorExpr); ok {
		if b, ok := g.info.Uses[s.Sel].(*types.Builtin); ok { // of unsafe
			xs := g.exs(c.Args...)
			if v := g.info.Types[c].Value; v == nil && len(xs) > 0 {
				g.unsafe(at)
			}
			return g.none(at, "codetrace doesn't follow unsafe."+b.Name())
		}
	}
	k := FlowCall{Fn: g.fn, Seg: g.seg, At: at, In: g.in, To: -1, Some: g.some, How: how, X: []*Ex{}, Whose: types.ExprString(c.Fun)}
	if len(k.Whose) > 80 || strings.Contains(k.Whose, "\n") {
		k.Whose = "a function"
	}
	lib, f := "", typeutil.Callee(g.info, c)
	var recv types.Type
	if s, ok := fun.(*ast.SelectorExpr); ok {
		if sel := g.info.Selections[s]; sel != nil && sel.Kind() == types.MethodVal {
			recv = sel.Obj().(*types.Func).Signature().Recv().Type()
			k.X, k.Recv = append(k.X, g.receiver(s, sel)), true
		} else if sel != nil {
			k.Fun = g.ex(s)
		}
	} else if l, ok := fun.(*ast.FuncLit); ok {
		if g.ex(l); true {
			k.To, _ = g.id(l.Body)
		}
	} else if _, ok := f.(*types.Func); !ok {
		k.Fun = g.ex(fun)
	}
	switch f := f.(type) {
	case *types.Func:
		if i, ok := g.funcs[f.Origin()]; ok {
			k.To = i
		} else if recv != nil && types.IsInterface(recv) {
			k.Name = f.Name()
		} else if lib = f.Name(); f.Pkg() != nil {
			lib = f.Pkg().Path() + "." + named(f)
		}
		if k.Recv == false && f.Signature().Recv() != nil { // T.Method(x)
			k.Recv = true
		}
	}
	sig, _ := g.info.TypeOf(c.Fun).Underlying().(*types.Signature)
	args := g.exs(c.Args...)
	if n := len(args); n == 1 && sig != nil && args[0].K == exCall && sig.Params().Len()+b2i(sig.Variadic()) > 1 && isTuple(g.info.TypeOf(c.Args[0])) { // f(g())
		t := g.info.TypeOf(c.Args[0]).(*types.Tuple)
		x := args[0]
		args = nil
		for i := range t.Len() {
			args = append(args, nth(x, i, g.typ(t.At(i).Type())))
		}
	}
	if sig != nil && sig.Variadic() && !c.Ellipsis.IsValid() {
		if m := sig.Params().Len() - 1; m <= len(args) {
			l := &Ex{K: exMake, At: at, T: g.typ(sig.Params().At(m).Type()), P: true, X: []*Ex{}, Ks: []string{}}
			for i, x := range args[m:] {
				l.X, l.Ks = append(l.X, x), append(l.Ks, strconv.Itoa(i))
			}
			l.N = strconv.Itoa(len(l.X))
			if len(l.X) == 0 {
				l = &Ex{K: exZero, At: at, T: l.T}
			}
			args = append(args[:m:m], l)
		}
	}
	k.X = append(k.X, args...)
	if lib != "" {
		k.To, k.Now = -2, callsNow.MatchString(lib) && !strings.HasSuffix(lib, "Seq")
	}
	n := len(g.Calls)
	g.Calls = append(g.Calls, k)
	if strings.HasPrefix(lib, "sync.") || strings.HasPrefix(lib, "context.With") { // it gives that to others later
		for _, a := range c.Args {
			if cs := classes(g.reach(g.info.TypeOf(a))); len(cs) > 0 {
				g.site(FlowSite{At: at, V: -1, Keeps: cs, Wild: "it was given away"})
			}
		}
	}
	if k.To < 0 && !(lib != "" && changesNothing.MatchString(lib) && !fills.MatchString(lib)) {
		g.given(c, k, n, lib)
	}
	if lib != "" {
		x := &Ex{K: exLib, At: at, N: path.Base(lib)}
		if makesNew.MatchString(lib) && sig != nil && sig.Results().Len() > 0 {
			switch t := g.info.TypeOf(c).(type) {
			case *types.Tuple:
				x.P = holdsFlat(t.At(0).Type())
			default:
				x.P = holdsFlat(t)
			}
		}
		return x
	}
	return &Ex{K: exCall, At: at, V: n, T: g.typ(g.info.TypeOf(c))}
}

// unsafe is for code that takes the address of something out of the types: what is next to it can be reached from there, too,
// as anything else.
func (g *goFlow) unsafe(at [4]int) {
	g.wild(FlowSite{At: at, All: true, Keeps: []int{anyClass}, Wild: "unsafe.Pointer leads to it"})
}

// receiver is what a method is called on.
func (g *goFlow) receiver(s *ast.SelectorExpr, sel *types.Selection) *Ex {
	x := g.fields(s, sel.Index()[:len(sel.Index())-1])
	t := sel.Obj().(*types.Func).Signature().Recv().Type()
	if isPointer(t) && x.T > 0 && g.Types[x.T].K != "ptr" {
		return &Ex{K: exAddr, At: x.At, T: g.typ(t), X: []*Ex{x}}
	} else if !isPointer(t) && g.Types[x.T].K == "ptr" && !types.IsInterface(t) {
		return &Ex{K: exStar, At: x.At, T: g.typ(t), X: []*Ex{x}}
	}
	return x
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
func isTuple(t types.Type) bool { _, ok := t.(*types.Tuple); return ok }

// given says what a function can change that isn't recorded, or may not be.
func (g *goFlow) given(c *ast.CallExpr, k FlowCall, n int, lib string) {
	done := keepsNothing.MatchString(lib)
	why := k.Whose + " got it, and what that does isn't recorded"
	call := n + 1
	g.wild(FlowSite{At: k.At, Call: call, Runs: true, Wild: why})
	ts := []types.Type{}
	if s, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok && k.Recv && len(k.X) > len(c.Args) {
		ts = append(ts, g.info.TypeOf(s.X))
	}
	for _, a := range c.Args {
		ts = append(ts, g.info.TypeOf(a))
	}
	for i, t := range ts {
		if t == nil {
			continue
		}
		cs, all := g.reach(t)
		if tu, ok := t.(*types.Tuple); ok {
			for v := range tu.Variables() {
				c, a := g.reach(v.Type())
				cs, all = append(cs, c...), all || a
			}
		}
		if i == 0 && len(ts) > len(c.Args) && !isPointer(t) { // x.M() with a pointer to x
			c, a := g.reach(types.NewPointer(t))
			cs, all = append(cs, c...), all || a
		}
		w := FlowSite{At: k.At, C: cs, All: all, Wild: why, Call: call}
		if !done {
			w.Keeps = classes(cs, all)
		}
		if p, ok := t.Underlying().(*types.Pointer); ok && i < len(k.X) && len(ts) == len(k.X) && !types.IsInterface(p.Elem()) {
			// What it points to itself, and then what can be reached from there.
			v := w
			v.New = done && fillsNew.MatchString(lib)
			v.To = &Ex{K: exStar, At: k.X[i].At, T: g.typ(p.Elem()), X: []*Ex{k.X[i]}}
			v.C, v.All = g.Flow.under(g.typ(p.Elem())), false
			if n := namedOf(p.Elem()); (n == nil || g.own(n) || flat(p.Elem())) && !slices.Contains(v.C, anyClass) {
				g.wild(v)
				w.C, w.All = g.reach(p.Elem())
			}
		}
		g.wild(w)
	}
}

// converted is a conversion. It keeps the value unless it makes another one of it.
func (g *goFlow) converted(x *Ex, from, to types.Type, at [4]int) *Ex {
	a, b := from.Underlying(), to.Underlying()
	_, basic := b.(*types.Basic)
	_, any := types.Unalias(to).(*types.TypeParam)
	if holds := types.IsInterface(to) && !any; types.Identical(from, to) || types.Identical(a, b) && !basic && !any || holds { // another basic type may show the value in another way
		y := *x
		if !holds { // the interface has a value of the type that it was given
			y.T = g.typ(to)
		}
		if y.K != exLit {
			y.At = at
		}
		return &y
	}
	return &Ex{K: exOp, At: at, T: g.typ(to), X: []*Ex{x}}
}

func (g *goFlow) builtin(name string, c *ast.CallExpr) *Ex {
	at := g.span(c)
	switch name {
	case "append":
		x := &Ex{K: exAppend, At: at, X: g.exs(c.Args...)}
		if c.Ellipsis.IsValid() {
			x.N = "..."
		}
		t := g.Types[g.typ(g.info.TypeOf(c))]
		g.wild(FlowSite{At: at, C: []int{t.In}, All: t.In == anyClass, Wild: "append"})
		return x
	case "new":
		if tv := g.info.Types[c.Args[0]]; tv.IsType() {
			return &Ex{K: exMake, P: true, X: []*Ex{}, Ks: []string{}}
		}
		return &Ex{K: exMake, P: true, X: g.exs(c.Args[0]), Ks: []string{""}}
	case "make":
		g.exs(c.Args[1:]...)
		x := &Ex{K: exMake, P: true, X: []*Ex{}, Ks: []string{}, N: "?"} // N is how long a list is
		if len(c.Args) > 1 {
			if v := g.info.Types[c.Args[1]].Value; v != nil && g.ex(c.Args[1]).K == exLit && g.ex(c.Args[1]).N != redacted {
				x.N = v.ExactString()
			}
		}
		return x
	case "copy", "clear", "delete":
		xs := g.exs(c.Args...)
		t := g.Types[g.typ(g.info.TypeOf(c.Args[0]))]
		if m, ok := g.info.TypeOf(c.Args[0]).Underlying().(*types.Map); ok && name == "delete" && !types.IsInterface(m.Key()) {
			g.site(FlowSite{At: at, V: -1, C: []int{t.In}, All: t.In == anyClass, To: &Ex{K: exElem, At: at, T: g.typ(m.Elem()), X: xs}, From: &Ex{K: exZero, At: at, T: g.typ(m.Elem()), N: "delete took it out, so it is empty"}})
			return &Ex{K: exOp, X: xs}
		}
		g.site(FlowSite{At: at, V: -1, C: []int{t.In}, All: t.In == anyClass, To: &Ex{K: exElem, At: xs[0].At, X: []*Ex{xs[0], g.none(at, name+" changed it")}}, Keeps: classes(g.reach(g.info.TypeOf(c.Args[0]))), From: g.none(at, name+" changed it")})
		return &Ex{K: exOp, X: xs}
	case "recover":
		return g.none(at, "it is what a panic had")
	case "len":
		return &Ex{K: exOp, N: "len", X: g.exs(c.Args...)}
	case "cap", "min", "max", "real", "imag", "complex":
		return &Ex{K: exOp, X: g.exs(c.Args...)}
	case "panic":
		if cs := classes(g.reach(g.info.TypeOf(c.Args[0]))); len(cs) > 0 { // who catches it has it
			g.site(FlowSite{At: at, V: -1, Keeps: cs, Wild: "it was given away"})
		}
	}
	g.exs(c.Args...)
	return g.none(at, "codetrace doesn't follow "+name)
}
