package main

import (
	"go/ast"
	"go/token"
	"go/types"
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
	if !h.own(v, e) || v.Cond == nil || !h.parts(v) || !(&holders{p: h.p}).runs(v.Cond) {
		return false
	}
	if h.held == nil {
		h.held = holdersOf(h.p, h.f)
	}
	o := h.p.TypesInfo.ObjectOf(ast.Unparen(e).(*ast.Ident))
	return h.held.addr[o] || h.held.refd[o] && len(h.held.setIn[o]) > 1
}
