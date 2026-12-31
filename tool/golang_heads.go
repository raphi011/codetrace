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
// condition of the next round logs, or the body if there is none. Some values have to wait until the head is over: see when.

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

// logTime is when the values that a head assigned are logged.
type logTime int

const (
	logSoon  logTime = iota // before anything else runs
	logLate                 // where an if or a loop leads to. A switch doesn't log it: a case can be what didn't get the lock
	logNever                // that would be too soon, or too late
)

// when says that for e, of which rest is what the head still does. To print what is behind a pointer, a map, a list or an
// interface before that could end the program: the condition can be what takes the lock for it, as in if d := desk;
// d.mu.TryLock() { }. After it, e can have another value, unless it is a variable that nobody else changes.
func (h *heads) when(e ast.Expr, rest ...ast.Node) logTime {
	switch {
	case !slices.ContainsFunc(rest, h.runs) || shallow(h.p.TypesInfo.TypeOf(e)):
		return logSoon
	case h.keeps(e):
		return logLate
	}
	return logNever
}

// step says that for what a loop does after a round. It only has to wait if the loop starts with it, too: then it has always
// been logged in each round.
func (h *heads) step(v *ast.ForStmt, e ast.Expr) logTime {
	w := h.when(e, v.Cond)
	if a, ok := v.Init.(*ast.AssignStmt); w == logLate && !(ok && slices.ContainsFunc(a.Lhs, func(l ast.Expr) bool { return pureName(l) == pureName(e) })) {
		return logNever
	}
	return w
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

// ifRest is what an if does until one of its blocks begins: its condition, and the heads of each else if.
func ifRest(v *ast.IfStmt) (rest []ast.Node) {
	rest = append(rest, v.Cond)
	for e, ok := v.Else.(*ast.IfStmt); ok; e, ok = e.Else.(*ast.IfStmt) {
		rest = append(rest, e.Init, e.Cond)
	}
	return
}

// switchRest is what a switch does until then.
func switchRest(s ast.Stmt) (rest []ast.Node) {
	var in []ast.Stmt
	switch v := s.(type) {
	case *ast.SwitchStmt:
		rest, in = append(rest, v.Tag), v.Body.List
	case *ast.TypeSwitchStmt:
		return []ast.Node{v.Assign}
	}
	for _, c := range in {
		for _, e := range c.(*ast.CaseClause).List {
			rest = append(rest, e)
		}
	}
	return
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
