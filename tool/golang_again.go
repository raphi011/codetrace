package main

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

// again tells which names still stand for the same place after a statement. The recorder reads what was assigned by its
// name, right after that. In prev, c, c.next = c, c.next, prev the name c.next then leads to another node, or to none, and
// reading it would end the test. Such a value isn't recorded.
type again struct {
	set   map[*types.Var]bool // fields that something assigns, or has the address of
	inner map[types.Object]bool
	mine  map[*types.Package]bool
}

func readsAgain(pkgs []*packages.Package) *again {
	a := &again{map[*types.Var]bool{}, map[types.Object]bool{}, map[*types.Package]bool{}}
	for _, p := range pkgs {
		if p.Module == nil {
			continue
		}
		a.mine[p.Types] = true
		info := p.TypesInfo
		for _, f := range p.Syntax {
			var lits []*ast.FuncLit
			to := func(e ast.Expr) {
				if e == nil {
					return
				}
				switch v := ast.Unparen(e).(type) {
				case *ast.SelectorExpr:
					if s := info.Selections[v]; s != nil && s.Kind() == types.FieldVal {
						a.set[s.Obj().(*types.Var).Origin()] = true
					}
				case *ast.Ident:
					if o := info.Uses[v]; o != nil && len(lits) > 0 && o.Pos() < lits[len(lits)-1].Pos() {
						a.inner[o] = true
					}
				}
				if t := info.TypeOf(e); t != nil { // all of it at once
					a.fields(t, func(f *types.Var) { a.set[f] = true })
				}
			}
			var stack []ast.Node
			ast.Inspect(f, func(n ast.Node) bool {
				if n == nil {
					if l, ok := stack[len(stack)-1].(*ast.FuncLit); ok && lits[len(lits)-1] == l {
						lits = lits[:len(lits)-1]
					}
					stack = stack[:len(stack)-1]
					return true
				}
				stack = append(stack, n)
				switch v := n.(type) {
				case *ast.FuncLit:
					lits = append(lits, v)
				case *ast.AssignStmt:
					for _, l := range v.Lhs {
						to(l)
					}
				case *ast.IncDecStmt:
					to(v.X)
				case *ast.RangeStmt:
					to(v.Key)
					to(v.Value)
				case *ast.UnaryExpr:
					if v.Op == token.AND {
						to(v.X)
						if id, ok := ast.Unparen(v.X).(*ast.Ident); ok {
							a.inner[info.ObjectOf(id)] = true
						}
					}
				}
				return true
			})
		}
	}
	return a
}

// fields goes through the fields that a value has in itself.
func (a *again) fields(t types.Type, do func(*types.Var)) {
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if seen[t] {
			return
		}
		seen[t] = true
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for f := range u.Fields() {
				do(f.Origin())
				walk(f.Type())
			}
		case *types.Array:
			walk(u.Elem())
		}
	}
	walk(t)
}

// same tells whether e, one of what a statement assigns, is still the place that it assigned. from is what else ran before
// it is read.
func (a *again) same(info *types.Info, all []ast.Expr, e ast.Expr, from ...ast.Expr) bool {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return true
	}
	// What the name goes through on its way.
	way, kinds := map[*types.Var]bool{}, []types.Type{}
	var root types.Object
	for x := ast.Expr(s); x != nil; {
		switch v := ast.Unparen(x).(type) {
		case *ast.SelectorExpr:
			sel := info.Selections[v]
			if sel == nil { // of a package
				root, x = info.Uses[v.Sel], nil
				continue
			}
			t := sel.Recv()
			for i, k := range sel.Index() {
				if p, ok := t.Underlying().(*types.Pointer); ok {
					kinds = append(kinds, t)
					t = p.Elem()
				}
				u, ok := t.Underlying().(*types.Struct)
				if !ok {
					return false
				}
				f := u.Field(k)
				if t = f.Type(); i < len(sel.Index())-1 || v != s {
					way[f.Origin()] = true
				}
			}
			x = v.X
		case *ast.Ident:
			root, x = info.ObjectOf(v), nil
		default:
			return false
		}
	}
	hits := func(l ast.Expr) (hit bool) {
		switch v := ast.Unparen(l).(type) {
		case *ast.Ident:
			if v.Name == "_" {
				return false
			}
			if info.ObjectOf(v) == root {
				return true
			}
		case *ast.SelectorExpr:
			if x := info.Selections[v]; x != nil && way[x.Obj().(*types.Var).Origin()] {
				return true
			} else if x == nil && info.Uses[v.Sel] == root {
				return true
			}
		default:
			for _, k := range kinds {
				if t := info.TypeOf(l); t == nil || types.Identical(k, t) {
					return true
				}
			}
		}
		if t := info.TypeOf(l); t != nil {
			a.fields(t, func(f *types.Var) { hit = hit || way[f] })
		}
		return
	}
	for _, l := range all {
		if l != nil && hits(l) {
			return false
		}
	}
	calls := false
	for _, x := range from {
		if x == nil {
			continue
		}
		ast.Inspect(x, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.UnaryExpr:
				calls = calls || v.Op == token.ARROW // others run meanwhile
			case *ast.CallExpr:
				if tv := info.Types[v.Fun]; !tv.IsType() && !tv.IsBuiltin() {
					calls = true
				}
			}
			return !calls
		})
	}
	if !calls {
		return true
	}
	if root == nil || a.inner[root] || root.Pkg() != nil && root.Parent() == root.Pkg().Scope() {
		return false
	}
	for f := range way {
		if a.set[f] || !a.mine[f.Pkg()] {
			return false
		}
	}
	return true
}
