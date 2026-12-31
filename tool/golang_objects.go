package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// What a line set is only told when it is sure which object that was: the runtime looks at it after the statement.

var goRelease = regexp.MustCompile(`^go1\.(\d+)`)

// tellsObjects says whether the Go that runs the test has what rt_objects.go.txt needs.
func tellsObjects(dir string) bool {
	c := exec.Command("go", "env", "GOVERSION")
	c.Dir = dir
	b, _ := c.Output()
	m := goRelease.FindSubmatch(b)
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n >= 26
}

// holders knows of a file's variables which can change behind a statement's back.
type holders struct {
	p     *packages.Package
	fns   []ast.Node                  // functions and literals
	refd  map[types.Object]bool       // something has a pointer to it, or a function literal uses it that didn't declare it
	addr  map[types.Object]bool       // something has a pointer to it
	setIn map[types.Object][]ast.Node // the functions that assign to it
}

func holdersOf(p *packages.Package, f *ast.File) *holders {
	h := &holders{p: p, refd: map[types.Object]bool{}, addr: map[types.Object]bool{}, setIn: map[types.Object][]ast.Node{}}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			h.fns = append(h.fns, n)
		}
		return true
	})
	assigned := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			if o := p.TypesInfo.ObjectOf(id); o != nil {
				h.setIn[o] = append(h.setIn[o], h.around(id.Pos()))
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			if o, ok := p.TypesInfo.Uses[v].(*types.Var); ok && !o.IsField() && !h.global(o) {
				if in, ok := h.around(v.Pos()).(*ast.FuncLit); ok && (o.Pos() < in.Pos() || in.End() <= o.Pos()) {
					h.refd[o] = true
				}
			}
		case *ast.UnaryExpr:
			if v.Op == token.AND {
				h.refers(v.X, true)
			}
		case *ast.SliceExpr:
			h.refers(v.X, isArray(p.TypesInfo.TypeOf(v.X)))
		case *ast.SelectorExpr: // a method with a pointer receiver takes the address of a variable
			if s := p.TypesInfo.Selections[v]; s != nil && s.Kind() == types.MethodVal && !isPointer(s.Recv()) {
				if r := s.Obj().(*types.Func).Signature().Recv(); r != nil && isPointer(r.Type()) {
					h.refers(v.X, true)
				}
			}
		case *ast.AssignStmt:
			for _, e := range v.Lhs {
				assigned(ast.Unparen(e))
			}
		case *ast.IncDecStmt:
			assigned(ast.Unparen(v.X))
		case *ast.RangeStmt:
			assigned(v.Key)
			assigned(v.Value)
		}
		return true
	})
	return h
}

func isArray(t types.Type) bool   { _, ok := t.Underlying().(*types.Array); return ok }
func isPointer(t types.Type) bool { _, ok := t.Underlying().(*types.Pointer); return ok }

// refers notes whose address is taken: the variable that an expression is a part of. Without addr it only counts as used elsewhere.
func (h *holders) refers(e ast.Expr, addr bool) {
	for {
		switch v := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			if t := h.p.TypesInfo.TypeOf(v.X); t != nil && isPointer(t) {
				return
			}
			e = v.X
		case *ast.IndexExpr:
			if t := h.p.TypesInfo.TypeOf(v.X); t == nil {
				return
			} else if _, ok := t.Underlying().(*types.Array); !ok {
				return
			}
			e = v.X
		case *ast.Ident:
			if o := h.p.TypesInfo.ObjectOf(v); o != nil {
				h.refd[o], h.addr[o] = true, h.addr[o] || addr
			}
			return
		default:
			return
		}
	}
}

// around is the innermost function that a place is in.
func (h *holders) around(at token.Pos) (in ast.Node) {
	for _, f := range h.fns {
		if f.Pos() <= at && at < f.End() {
			in = f // an inner one comes later
		}
	}
	return
}

func (h *holders) global(o types.Object) bool { return o.Pkg() != nil && o.Parent() == o.Pkg().Scope() }

// ours tells whether a type is a struct with a name, of this module.
func (h *holders) ours(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || h.p.Module == nil {
		return false
	}
	_, ok = n.Underlying().(*types.Struct)
	path := strings.TrimSuffix(n.Obj().Pkg().Path(), "_test")
	return ok && (path == h.p.Module.Path || strings.HasPrefix(path, h.p.Module.Path+"/"))
}

// shared tells whether an expression is a variable that holds a struct which something has a pointer to: then it is an object.
func (h *holders) shared(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := h.p.TypesInfo.ObjectOf(id).(*types.Var)
	return ok && (h.refd[v] || h.global(v)) && h.ours(v.Type())
}

// set is the object, as an expression for a pointer to it, whose field a statement set by assigning to e, and the path of
// the field in it. It is empty if that expression could mean another object after the statement.
func (h *holders) set(s ast.Stmt, e ast.Expr) (of, path string) {
	info := h.p.TypesInfo
	var from, lhs []ast.Expr
	switch v := s.(type) {
	case *ast.AssignStmt:
		from, lhs = v.Rhs, v.Lhs
	case *ast.IncDecStmt:
		lhs = []ast.Expr{v.X}
	default:
		return
	}
	if _, ok := e.(*ast.SelectorExpr); !ok {
		return
	}
	var sels []*ast.SelectorExpr
	x := e
	for {
		v, ok := x.(*ast.SelectorExpr)
		if !ok || info.Selections[v] == nil { // or a variable of another package
			break
		}
		sels, x = append(sels, v), v.X
	}
	id, ok := x.(*ast.Ident)
	if !ok {
		s, ok := x.(*ast.SelectorExpr)
		if !ok {
			return
		}
		id = s.Sel
	}
	root, ok := info.ObjectOf(id).(*types.Var)
	if !ok || len(sels) == 0 {
		return
	}
	// Through each field, also of embedded structs, which the source doesn't name. of is the last pointer on the way.
	text, t := types.ExprString(x), root.Type()
	var names, way []string // of the fields since of, and before it
	of, owner := "&"+text, t
	for i := len(sels) - 1; i >= 0; i-- {
		for _, k := range info.Selections[sels[i]].Index() {
			if p, ok := t.Underlying().(*types.Pointer); ok {
				way, names = append(way, names...), nil
				of, t = text, p.Elem()
				owner = t
			}
			st, ok := t.Underlying().(*types.Struct)
			if !ok {
				return "", ""
			}
			f := st.Field(k)
			if !f.Exported() && f.Pkg() != h.p.Types {
				return "", ""
			}
			names, text, t = append(names, f.Name()), text+"."+f.Name(), f.Type()
		}
	}
	if !h.ours(owner) {
		return "", ""
	}
	path = strings.Join(names, ".")
	if of[0] == '&' { // the variable is the object
		if !h.refd[root] && !h.global(root) {
			return "", ""
		}
		return of, path
	}
	calm := !slices.ContainsFunc(from, func(e ast.Expr) bool { return h.runs(e) })
	if len(way) > 0 { // what is on the way could have been set as well
		_, isStruct := t.Underlying().(*types.Struct)
		_, isArray := t.Underlying().(*types.Array)
		if len(lhs) > 1 || !calm || isStruct || isArray || slices.Contains(way, names[len(names)-1]) {
			return "", ""
		}
		return of, path
	}
	if len(lhs) == 1 && calm {
		return of, path
	}
	in := h.around(e.Pos())
	if h.global(root) || h.refd[root] || slices.ContainsFunc(h.setIn[root], func(f ast.Node) bool { return f != in }) ||
		slices.ContainsFunc(lhs, func(l ast.Expr) bool { i, ok := ast.Unparen(l).(*ast.Ident); return ok && info.ObjectOf(i) == root }) {
		return "", ""
	}
	return of, path
}

// runs tells whether an expression, or a statement in a head, can run other code: by a call, or by waiting for a channel.
func (h *holders) runs(e ast.Node) (yes bool) {
	ast.Inspect(e, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if h.p.TypesInfo.Types[v.Fun].IsType() || h.p.TypesInfo.Types[v.Fun].IsBuiltin() {
				return true
			}
			yes = true
		case *ast.UnaryExpr:
			yes = yes || v.Op == token.ARROW
		}
		return !yes
	})
	return
}
