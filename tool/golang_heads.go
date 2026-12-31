package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"slices"

	"golang.org/x/tools/go/packages"
)

// The head of a statement can assign, too. What it assigned is logged before anything else in the head runs, which could
// change it, so rewrite takes some heads apart: switch o.N = 1; o.N { } becomes { o.N = 1; log; switch o.N { } }, with the label
// next to the switch. An if can stay whole, as its condition can log first. So can the step of a for, whose values the
// condition of the next round logs, or the body if there is none.

// heads knows which statements of a file can be taken apart, and what the heads of its loops assign.
type heads struct {
	p      *packages.Package
	f      *ast.File
	labels map[ast.Stmt]*label
	held   *holders // once it is needed
}

// label is that of a statement, and who uses it: a goto, or a break or continue. Only then does it have to be next to the statement.
type label struct {
	*ast.LabeledStmt
	goes, leaves bool
}

func headsOf(p *packages.Package, f *ast.File, held *holders) *heads {
	h := &heads{p, f, map[ast.Stmt]*label{}, held}
	by := map[types.Object]*label{}
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.LabeledStmt); ok {
			k := &label{LabeledStmt: l}
			h.labels[l.Stmt], by[h.p.TypesInfo.Defs[l.Label]] = k, k
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		if b, ok := n.(*ast.BranchStmt); ok && b.Label != nil {
			if k := by[h.p.TypesInfo.Uses[b.Label]]; k != nil {
				k.goes, k.leaves = k.goes || b.Tok == token.GOTO, k.leaves || b.Tok != token.GOTO
			}
		}
		return true
	})
	return h
}

// parts tells whether a statement can be taken apart. A label that a goto and a break use can't be on both sides of what comes first.
func (h *heads) parts(s ast.Stmt) bool {
	k := h.labels[s]
	return k == nil || !k.goes || !k.leaves
}

// declares tells whether the head of a loop makes a variable, and own whether that is what it assigns to all of. Each round logs
// these when it starts.
func (h *heads) declares(v *ast.ForStmt, o types.Object) bool {
	a, ok := v.Init.(*ast.AssignStmt)
	return ok && o != nil && a.Tok == token.DEFINE && slices.ContainsFunc(a.Lhs, func(l ast.Expr) bool { return h.p.TypesInfo.Defs[l.(*ast.Ident)] == o })
}

func (h *heads) own(v *ast.ForStmt, e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && h.declares(v, h.p.TypesInfo.ObjectOf(id))
}

// early tells whether the condition of a loop can change such a variable, which is then logged before that.
func (h *heads) early(v *ast.ForStmt, e ast.Expr) bool {
	return h.own(v, e) && h.runs(v.Cond) && !h.keeps(e)
}

// A value that leads on, through a pointer, a map, a list or an interface, is only read where a block of an if or a round of a
// loop begins. The program can be about to take the lock for what is there, in the head, as in if d := desk; d.mu.TryLock()
// { }, or after it, and to read a map that another goroutine writes to ends it. Anywhere else such a value is only logged if it
// is nil.

// logged says which values a log is for.
type logged int

const (
	logAll  logged = iota // of a statement by itself, or of each round
	logHead               // at once, in the head: what leads nowhere, and nil
	logRest               // in a block of an if: what the head didn't log
)

// holds tells whether e still has the value that it was assigned after the rest of a head: nothing is called there, or it is a
// variable that no call changes.
func (h *heads) holds(e ast.Expr, rest ...ast.Node) bool {
	return !slices.ContainsFunc(rest, h.runs) || h.keeps(e)
}

// quick tells whether the head can log e at once, if only when it is nil.
func (h *heads) quick(e ast.Expr) bool {
	t := h.p.TypesInfo.TypeOf(e)
	return shallow(t) || nilable(t)
}

// rounds tells whether each round of a loop logs e when it starts, and nothing else does: it leads on, and the loop starts by
// assigning it, without making it.
func (h *heads) rounds(v *ast.ForStmt, e ast.Expr) bool {
	a, ok := v.Init.(*ast.AssignStmt)
	if s, is := ast.Unparen(e).(*ast.SelectorExpr); is { // each round has to find the same place
		if !h.keeps(s.X) || h.sets(v, s.X) {
			return false
		}
	}
	return ok && a.Tok != token.DEFINE && !shallow(h.p.TypesInfo.TypeOf(e)) && h.holds(e, v.Cond) &&
		slices.ContainsFunc(a.Lhs, func(l ast.Expr) bool { return pureName(l) != "" && pureName(l) == pureName(e) })
}

// keeps tells whether e is a variable that only the function around it changes, so no call does.
func (h *heads) keeps(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	if h.held == nil {
		h.held = holdersOf(h.p, h.f)
	}
	o, in := h.p.TypesInfo.ObjectOf(id), h.held.around(id.Pos())
	if o == nil || h.held.global(o) || h.held.addr[o] {
		return false
	}
	if !h.held.refd[o] {
		return true
	}
	switch o.Type().Underlying().(type) {
	case *types.Struct, *types.Array: // who sets a part of it isn't known
		return false
	}
	return h.held.around(o.Pos()) == in && !slices.ContainsFunc(h.held.setIn[o], func(f ast.Node) bool { return f != in })
}

// sets tells whether a loop assigns to a variable.
func (h *heads) sets(v *ast.ForStmt, e ast.Expr) (yes bool) {
	o := h.p.TypesInfo.ObjectOf(ast.Unparen(e).(*ast.Ident))
	is := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && h.p.TypesInfo.ObjectOf(id) == o {
			yes = true
		}
	}
	ast.Inspect(v, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				is(ast.Unparen(l))
			}
		case *ast.RangeStmt:
			is(x.Key)
			is(x.Value)
		}
		return true
	})
	return
}

func (h *heads) runs(n ast.Node) bool {
	return n != nil && !reflect.ValueOf(n).IsNil() && (&holders{p: h.p}).runs(n)
}

// shallow tells whether a value can be printed without following anything.
func shallow(t types.Type) bool {
	if t == nil {
		return false
	}
	switch x := t.Underlying().(type) {
	case *types.Basic, *types.Chan, *types.Signature:
		return true
	case *types.Struct:
		for f := range x.Fields() {
			if !shallow(f.Type()) {
				return false
			}
		}
		return true
	case *types.Array:
		return shallow(x.Elem())
	}
	return false
}

func nilable(t types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice, *types.Interface:
		return true
	}
	return false
}

// names tells whether a statement assigns to the variable e, or makes another one with its name.
func (h *heads) names(s ast.Stmt, e ast.Expr) (yes bool) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if a, is := s.(*ast.AssignStmt); is && ok {
		for _, l := range a.Lhs {
			for {
				if x, ok := ast.Unparen(l).(*ast.SelectorExpr); ok {
					l = x.X
				} else if x, ok := ast.Unparen(l).(*ast.IndexExpr); ok {
					l = x.X
				} else {
					break
				}
			}
			x, ok := ast.Unparen(l).(*ast.Ident)
			yes = yes || ok && x.Name == id.Name
		}
	} else if x, is := s.(*ast.IncDecStmt); is && ok {
		y, ok := ast.Unparen(x.X).(*ast.Ident)
		yes = ok && y.Name == id.Name
	}
	return
}
