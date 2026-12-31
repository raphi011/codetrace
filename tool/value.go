package main

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var plainNumber = regexp.MustCompile(`^[+-]?\d+(\.\d+)?([eE][+-]?\d{1,3})?$`)

// whole tells whether a recorded value is all there. A cut or redacted one proves nothing.
func whole(v string) bool {
	return !strings.Contains(v, redacted) && !strings.Contains(v, "…")
}

// equal compares two recorded values by what they mean: 1.50 is 1.5, and a map has no order.
// With loose, a field that only one of two structs has doesn't count: a fix may add one.
func equal(a, b string, loose bool) bool {
	return a == b || differ(norm(a), norm(b), loose, nil) == nil
}

// gap is the first difference between two values: where it is, and what is there in each.
type gap struct{ path, name, a, b string }

func (g *gap) String() string {
	return fmt.Sprintf("%s was %s, there %s", g.path, cut(g.a, 80), cut(g.b, 80))
}

// inside is the same difference, seen from what the value is a part of.
func (g *gap) inside(path, name string) *gap {
	if g.path = path + g.path; g.name == "" {
		g.name = name
	}
	return g
}

// differ finds the first difference of two values. Fields and keys with a name in skip don't count.
func differ(a, b string, loose bool, skip []string) *gap {
	if a == b {
		return nil
	}
	none := &gap{a: a, b: b}
	for _, s := range []*string{&none.a, &none.b} {
		if *s == "" {
			*s = "\"\""
		}
	}
	if plainNumber.MatchString(a) && plainNumber.MatchString(b) {
		x, ok := new(big.Rat).SetString(a)
		y, ok2 := new(big.Rat).SetString(b)
		if ok && ok2 && x.Cmp(y) == 0 {
			return nil
		}
		return none
	}
	x, y, kind := parts(a), parts(b), ""
	if x == nil || y == nil || a[0] != b[0] {
		return none
	}
	switch a[0] {
	case 'm':
		kind = "map"
	case '{':
		kind = "struct"
	}
	if p, q := pairs(x), pairs(y); kind != "" && p != nil && q != nil {
		at := func(k string) (path, name string) {
			name = strings.Trim(k, "\"")
			if kind == "map" {
				return "[" + k + "]", name
			}
			return "." + k, name
		}
		shared, extra := 0, (*gap)(nil)
		seen := map[string]bool{}
		for _, e := range x {
			k, _, _ := pair(e)
			if seen[k] {
				continue
			}
			seen[k] = true
			w, ok := q[k]
			path, name := at(k)
			switch {
			case slices.Contains(skip, name):
			case ok:
				if g := differ(p[k], w, loose, skip); g != nil {
					return g.inside(path, name)
				}
			case kind == "map" || !loose:
				return &gap{path, name, p[k], "missing"}
			}
			if ok {
				shared++
			}
		}
		for _, e := range y {
			k, _, _ := pair(e)
			path, name := at(k)
			if _, ok := p[k]; ok {
				continue
			} else if slices.Contains(skip, name) {
				shared++
			} else if extra == nil {
				extra = &gap{path, name, "missing", q[k]}
			}
		}
		if shared >= len(q) || kind == "struct" && loose && shared > 0 {
			return nil
		}
		return extra
	}
	if n, m := elements(x), elements(y); n != m {
		return &gap{a: count(n, "element", "elements"), b: count(m, "element", "elements")}
	}
	for i, at, n, m := 0, 0, 0, 0; len(x) > 0; { // n and m are left of a run
		p, all := run(x[0])
		q, too := run(y[0])
		if n == 0 {
			n = all
		}
		if m == 0 {
			m = too
		}
		if g := differ(p, q, loose, skip); g != nil {
			return g.inside(fmt.Sprintf("[%d]", at), "")
		}
		i = min(n, m)
		at, n, m = at+i, n-i, m-i
		if n == 0 {
			x = x[1:]
		}
		if m == 0 {
			y = y[1:]
		}
	}
	return nil
}

var times = regexp.MustCompile(`^((?s:.*)[^ ]) ×(\d+)$`)

// run reads an element of a list. 7 ×5 stands for five in a row.
func run(p string) (v string, n int) {
	if m := times.FindStringSubmatch(p); m != nil && !strings.HasSuffix(m[1], " NUL") { // "a" NUL ×9 is one text
		if n, err := strconv.Atoi(m[2]); err == nil && n > 0 {
			return m[1], n
		}
	}
	return p, 1
}

func elements(ps []string) (n int) {
	for _, p := range ps {
		_, k := run(p)
		n += k
	}
	return n
}

// parts are the elements of a list, a map or a struct, and nil for anything else.
func parts(s string) []string {
	s = strings.TrimPrefix(s, "map")
	if len(s) < 2 || !(s[0] == '{' && s[len(s)-1] == '}' || s[0] == '[' && s[len(s)-1] == ']') {
		return nil
	}
	if len(s) == 2 {
		return []string{}
	}
	return split(s[1 : len(s)-1])
}

const severalOf = "{several: ["

// isSeveral tells whether a value from pairs is of several keys.
func isSeveral(v string) bool { return strings.HasPrefix(v, severalOf) }

func pairs(ps []string) map[string]string {
	m, more := map[string]string{}, map[string][]string{}
	for _, p := range ps {
		k, v, ok := pair(p)
		if !ok {
			return nil
		}
		if first, is := m[k]; is && more[k] == nil {
			more[k] = []string{first}
		}
		if m[k] = v; more[k] != nil {
			more[k] = append(more[k], v)
		}
	}
	for k, l := range more { // different keys that look the same, such as two objects: nothing tells which is which
		slices.Sort(l)
		m[k] = severalOf + strings.Join(l, ", ") + "]}"
	}
	return m
}
