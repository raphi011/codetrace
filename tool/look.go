package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strings"
)

// look reads a Go file that a proof brings. What would silently give the repository's code another
// meaning is an error, and what a reader should know about is a note. Other languages aren't read.
func look(name string, src []byte, added bool) (notes []string, err error) {
	if path.Ext(name) != ".go" {
		return nil, nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments)
	if err != nil {
		return nil, nil // the build says it better
	}
	say := func(s string, a ...any) {
		if s = fmt.Sprintf(s, a...); !slices.Contains(notes, s) {
			notes = append(notes, s)
		}
	}
	shadow := func(id *ast.Ident) {
		if added && types.Universe.Lookup(id.Name) != nil && err == nil {
			err = fmt.Errorf("declares %s for the whole package, which replaces Go's own there. Give it another name", id.Name)
		}
	}
	methods := map[string][]string{}
	var own []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			switch {
			case d.Recv != nil && len(d.Recv.List) == 1:
				t := strings.TrimPrefix(types.ExprString(d.Recv.List[0].Type), "*")
				methods[t] = append(methods[t], d.Name.Name)
			case d.Name.Name == "init":
				say("has an init function, which runs before the test")
			case d.Name.Name == "TestMain":
				say("has a TestMain, which runs around the test")
			default:
				shadow(d.Name)
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					shadow(s.Name)
					own = append(own, s.Name.Name)
				case *ast.ValueSpec:
					for _, n := range s.Names {
						shadow(n)
					}
					for _, v := range s.Values {
						ast.Inspect(v, func(n ast.Node) bool {
							if _, ok := n.(*ast.CallExpr); ok {
								say("runs code before the test, to set %s", s.Names[0].Name)
							}
							_, lit := n.(*ast.FuncLit)
							return !lit
						})
					}
				case *ast.ImportSpec:
					if s.Path.Value == "\"unsafe\"" || s.Path.Value == "\"C\"" {
						say("imports %s", strings.Trim(s.Path.Value, "\""))
					}
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:linkname") {
				say("uses go:linkname, which reaches into other packages")
			}
		}
	}
	if !added {
		return
	}
	for _, t := range own {
		if m := methods[t]; m != nil {
			say("has a type of its own, %s, with %s. The code may have used it in place of a real one", t, strings.Join(m, ", "))
		}
	}
	// Without types a name that this file doesn't declare is one of the package or an import.
	set := func(e ast.Expr) {
		for x := e; ; {
			switch v := x.(type) {
			case *ast.IndexExpr:
				x = v.X
			case *ast.SelectorExpr:
				x = v.X
			case *ast.StarExpr:
				x = v.X
			case *ast.ParenExpr:
				x = v.X
			case *ast.Ident:
				if v.Obj == nil && v.Name != "_" {
					say("sets %s, a variable of the code", types.ExprString(e))
				}
				return
			default:
				return
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			if v.Tok != token.DEFINE {
				for _, l := range v.Lhs {
					set(l)
				}
			}
		case *ast.IncDecStmt:
			set(v.X)
		case *ast.CallExpr:
			if id, ok := v.Fun.(*ast.Ident); ok && (id.Name == "delete" || id.Name == "clear") && len(v.Args) > 0 {
				set(v.Args[0])
			}
		}
		return true
	})
	return
}
