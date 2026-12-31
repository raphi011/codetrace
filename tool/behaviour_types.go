package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Which parameters of a Go function can hold two values that are written the same and aren't: any(1) and any(int64(1)), two errors with
// one text, or pointers to two variables with one value.

// lookalikes are those parameters of a function, by the types in its source. One whose type can't be found is among them.
func (t *Trace) lookalikes(fn int) map[string]bool {
	out := map[string]bool{}
	if t.Lang.ID != "go" {
		return out
	}
	f := t.Fns[fn]
	x := &goTypes{t: t, files: map[string]*ast.File{}, on: map[string]bool{}}
	file := x.file(f.File)
	known := map[string]bool{}
	if file != nil {
		ast.Inspect(file, func(n ast.Node) bool {
			var ft *ast.FuncType
			switch v := n.(type) {
			case *ast.FuncDecl:
				ft = v.Type
			case *ast.FuncLit:
				ft = v.Type
			default:
				return true
			}
			if x.set.Position(n.Pos()).Line != f.Line {
				return true
			}
			shared := []string{} // slices and maps: two of them can be the same one
			for _, p := range ft.Params.List {
				is := x.kind(p.Type, f.File)
				for _, n := range p.Names {
					known[n.Name] = true
					if is == typeOpen {
						out[n.Name] = true
					} else if is == typeShared {
						shared = append(shared, n.Name)
					}
				}
			}
			if len(shared) > 1 {
				for _, n := range shared {
					out[n] = true
				}
			}
			return true
		})
	}
	for i, n := range f.Params {
		if !known[n] && (i > 0 || !f.Recv) {
			out[n] = true
		}
	}
	return out
}

const (
	typePlain  = iota // what is recorded in full says all of a value
	typeShared        // it is a slice or a map, or has one, of such values
	typeOpen          // two values can look the same
)

type goTypes struct {
	t     *Trace
	set   *token.FileSet
	files map[string]*ast.File
	on    map[string]bool // the types that are being looked at
}

func (x *goTypes) file(name string) *ast.File {
	if x.set == nil {
		x.set = token.NewFileSet()
	}
	f, ok := x.files[name]
	if !ok && x.t.Files[name] != "" {
		f, _ = parser.ParseFile(x.set, name, x.t.Files[name], parser.SkipObjectResolution)
	}
	x.files[name] = f
	return f
}

var plainTypes = strings.Fields("bool string byte rune int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 uintptr float32 float64 complex64 complex128")

func (x *goTypes) kind(e ast.Expr, file string) int {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return x.kind(v.X, file)
	case *ast.Ellipsis:
		return max(typeShared, x.kind(v.Elt, file))
	case *ast.ArrayType:
		if v.Len != nil {
			return x.kind(v.Elt, file)
		}
		return max(typeShared, x.kind(v.Elt, file))
	case *ast.MapType:
		return max(typeShared, x.kind(v.Key, file), x.kind(v.Value, file))
	case *ast.StructType:
		is := typePlain
		for _, f := range v.Fields.List {
			is = max(is, x.kind(f.Type, file))
		}
		return is
	case *ast.Ident:
		if is, ok := x.named(path.Dir(file), v.Name); ok {
			return is
		}
		if slices.Contains(plainTypes, v.Name) {
			return typePlain
		}
	case *ast.SelectorExpr:
		pkg, ok := v.X.(*ast.Ident)
		f := x.file(file)
		if !ok || f == nil {
			return typeOpen
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil || i.Name != nil && i.Name.Name != pkg.Name || i.Name == nil && path.Base(p) != pkg.Name {
				continue
			}
			if p == "time" && slices.Contains([]string{"Duration", "Month", "Weekday"}, v.Sel.Name) {
				return typePlain
			}
			if d, ok := strings.CutPrefix(p+"/", x.t.Module+"/"); ok {
				if is, ok := x.named(path.Clean(d), v.Sel.Name); ok {
					return is
				}
			}
		}
	}
	return typeOpen
}

// named looks for a type of a package in the files that the recording has.
func (x *goTypes) named(dir, name string) (is int, ok bool) {
	k := dir + " " + name
	if x.on[k] {
		return typePlain, true // it is in itself, and the rest of it tells
	}
	x.on[k] = true
	defer delete(x.on, k)
	for f := range x.t.Files {
		if path.Dir(f) != dir {
			continue
		}
		file := x.file(f)
		if file == nil {
			continue
		}
		for _, d := range file.Decls {
			g, is := d.(*ast.GenDecl)
			if !is {
				continue
			}
			for _, s := range g.Specs {
				if t, is := s.(*ast.TypeSpec); is && t.Name.Name == name {
					if t.TypeParams != nil {
						return typeOpen, true
					}
					return x.kind(t.Type, f), true
				}
			}
		}
	}
	return typeOpen, false
}
