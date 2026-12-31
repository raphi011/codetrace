package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A table outside of functions, how code reads it, and how much of that has to be known. Each is alone in its package, as
// one can hide what goes wrong with another.
var tables = []struct{ name, decl, body, want string }{
	{"list", `var roles = []int{S1, S2}`, `return roles[KEY]`, "known"},
	{"array", `var roles = [2]int{S1, S2}`, `return roles[KEY]`, "known"},
	{"table", `var roles = map[int]int{0: S1, 1: S2}`, `return roles[KEY]`, "known"},
	{"texts", `var roles = map[string]int{"a": S1, "b": S2}`, `return roles[TEXT]`, "known"},
	{"lists", `var roles = map[string][]int{"a": {S1, S2}, "b": {S3, S4}}`, `return roles[TEXT][KEY]`, "known"},
	{"grid", `var roles = [][]int{{S1, S2}, {S3, S4}}`, `return roles[KEY][1]`, "known"},
	{"square", `var roles = [2][2]int{{S1, S2}, {S3, S4}}`, `return roles[KEY][1]`, "known"},
	{"words", `var roles = map[string]map[string]int{"a": {"x": S1}, "b": {"x": S2, "y": S3}}`, `return roles[TEXT]["x"]`, "known"},
	{"next", `var roles = map[int][]int{0: {S1}, 1: {S2, S3}}`, "r := 0\n\tfor _, x := range roles[KEY] {\n\t\tr |= x\n\t}\n\treturn r", "known"},
	{"conf", "var roles = struct {\n\tHosts []int\n\tPort  int\n}{[]int{S1, S2}, S3}", `return roles.Hosts[KEY] | roles.Port`, "known"},
	{"plans", "type plan struct {\n\tSteps []int\n\tCost  int\n}\n\nvar roles = map[string]plan{\"a\": {[]int{S1}, S2}, \"b\": {Steps: []int{S3, S4}, Cost: S5}}", "r := roles[TEXT].Cost\n\tfor _, x := range roles[TEXT].Steps {\n\t\tr |= x\n\t}\n\treturn r", "known"},
	{"empty", "type plan struct{ Steps []int; Cost int }\n\nvar roles = map[string]plan{\"a\": {Cost: S1}, \"b\": {Cost: S2}}", `return roles[TEXT].Cost | len(roles[TEXT].Steps)`, ""},
	{"commaOK", `var roles = map[string]int{"a": S1, "b": S2}`, "x, ok := roles[TEXT]\n\tif !ok {\n\t\treturn 0\n\t}\n\treturn x", "known"},
	{"onlyOK", `var roles = map[string]int{"a": S1, "b": S2}`, "if _, ok := roles[TEXT]; ok {\n\t\treturn S3\n\t}\n\treturn 0", ""},
	{"nestedOK", `var roles = map[string][]int{"a": {S1}, "b": {S2, S3}}`, "l, ok := roles[TEXT]\n\tif !ok || len(l) == 0 {\n\t\treturn 0\n\t}\n\treturn roles[TEXT][0]", ""},
	{"named", "type kind string\n\nconst first kind = \"a\"\n\nvar roles = map[kind]int{first: S1, \"b\": S2}", `return roles[kind(TEXT)]`, ""},
	{"other", "var base = [2]int{S1, S2}\n\nvar roles = base[1] | S3", `return roles`, ""},
	{"links", "var base = map[string]int{\"a\": S1}\n\nvar letter = \"a\"\n\nvar roles = []int{base[letter], S2}", `return roles[KEY]`, ""},
	{"length", `var roles = []int{S1, S2}`, `return roles[len(roles)-1]`, "known"},
	{"absent", `var roles = map[string]int{"a": S1, "b": S2}`, `return roles["c"] | roles[TEXT]`, "known"},
	// What something changes:
	{"set", `var roles = map[string][]int{"a": {S1}, "b": {S2, S3}}`, "roles[TEXT][0] = S4\n\treturn roles[TEXT][0]", "unknown"},
	{"shared", `var roles = map[string][]int{"a": {S1}, "b": {S2, S3}}`, "l := roles[TEXT]\n\tl[0] = S4\n\treturn roles[TEXT][0]", "unknown"},
	{"pointers", "type box struct{ N int }\n\nvar roles = map[string]*box{\"a\": {S1}, \"b\": {S2}}", "roles[TEXT].N = S3\n\treturn roles[TEXT].N", "unknown"},
	{"made", "func made() map[string][]int { return map[string][]int{\"a\": {S1}, \"b\": {S2, S3}} }\n\nvar roles = made()", `return roles[TEXT][0]`, "unknown"},
	{"early", "func init() { roles[\"b\"][0] = S4 }\n\nvar roles = map[string][]int{\"a\": {S1}, \"b\": {S2, S3}}", `return roles[TEXT][0]`, "unknown"},
}

const tableKeys = `
type order struct {
	n    int
	code string
	in   *order
}

func one() int     { return 1 }
func text() string { return "b" }
`

func tableModule() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, x := range tables {
		var b strings.Builder
		fmt.Fprintf(&b, "package %s\n%s\n%s\n", x.name, tableKeys, x.decl)
		for _, k := range [][4]string{ // the name, how the keys are written and what comes before
			{"Param", "k", "s", ""},
			{"Pointer", "o.n", "o.code", "o := &order{n: k, code: s}\n\t_ = o\n\t"},
			{"Deep", "o.in.n", "o.in.code", "o := &order{in: &order{n: k, code: s}}\n\t_ = o\n\t"},
			{"Result", "one()", "text()", ""},
			{"Const", "1", `"b"`, ""},
			{"Var", "i", "c", "i, c := k, s\n\t_, _ = i, c\n\t"},
		} {
			body := k[3] + strings.NewReplacer("KEY", k[1], "TEXT", k[2]).Replace(x.body)
			fmt.Fprintf(&b, "\nfunc %s() int { return by%s(1, \"b\") }\nfunc by%s(k int, s string) int {\n\t%s\n}\n", k[0], k[0], k[0], body)
		}
		out[x.name] = map[string]string{"cases.go": b.String()}
	}
	return out
}

func TestOriginTables(t *testing.T) {
	if apart(t) {
		return
	}
	dir, truth := truthModule(t, tableModule())
	for _, x := range tables {
		out := filepath.Join(t.TempDir(), x.name+".json")
		record([]string{"-dir", dir, "-pkg", "./" + x.name, "-run", "^TestAll$", "-o", out})
		tr, _, _ := open("test", []string{"-t", out}, nil)
		if w := tr.wayBack(&pool{at: map[string]int{}}); w.Why != "" || len(w.Of) == 0 {
			t.Errorf("%s: %+v", x.name, w)
		}
		_, unknown, wrong := judged(tr, truth)
		for _, s := range wrong {
			t.Error(s)
		}
		for _, k := range slices.Sorted(maps.Keys(unknown)) {
			fn := k[len(x.name)+1:]
			t.Log(k, unknown[k])
			if x.want == "known" && fn != "Pointer" && fn != "Deep" { // nothing works out what a pointer leads to for a key
				t.Errorf("%s is unknown: %s", k, unknown[k])
			}
		}
		if x.want == "unknown" && len(unknown) != 6 {
			t.Errorf("%s: only %v are unknown", x.name, unknown)
		}
	}
}

const tableGo = `package deep

import (
	"sort"
	"time"
)

type order struct{ code string }

var rates = map[string]int{"a": 10, "b": 20}

func known(o *order) bool {
	_, ok := rates[o.code]
	return ok
}
func rate(o *order) int { return rates[o.code] }
func wait(d time.Duration) time.Duration { return d }
func short() time.Duration { return wait(3 * time.Microsecond) }
func head() int {
	f := func() any { return 5 }
	switch x := f().(type) {
	case int:
		return x
	}
	return 0
}
func swapped() int {
	l := []int{1, 2}
	f := sort.IntSlice(l).Swap
	f(0, 1)
	return l[0]
}
`

func TestOriginEntries(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"shop.go": tableGo, "shop_test.go": "package deep\n\nimport \"testing\"\n\nfunc TestShop(t *testing.T) {\n\to := &order{\"b\"}\n\tknown(o)\n\trate(o)\n\tshort()\n\thead()\n\tswapped()\n}\n"})
	f := filepath.Join(t.TempDir(), "t.json")
	record([]string{"-dir", dir, "-run", "TestShop", "-o", f})
	tr, _, _ := open("test", []string{"-t", f}, nil)
	ask := func(fn, name string) string {
		i := call(t, tr, "deep."+fn)
		return printed(t, func() { originCommand([]string{fmt.Sprint(i), name, "-t", f}) })
	}
	for _, x := range [][]string{
		{"known", "ok", "unknown: nothing tells which element it is", "shop.go:13]"},
		{"rate", "return", "unknown: nothing tells which element it is", "shop.go:16]"},
		{"wait", "d", "3 * time.Microsecond = 3µs, in the source"},
		{"head", "return", "<- 5, in the source"},
		{"swapped", "return", "unknown: f got it"},
	} {
		s := ask(x[0], x[1])
		has(t, s, append(x[2:], originTrial)...)
		for _, w := range []string{"so it is empty", ":0]", "another value"} {
			if strings.Contains(s, w) {
				t.Errorf("%q is in\n%s", w, s)
			}
		}
	}

	// If it goes wrong, all else is still there.
	i := call(t, tr, "deep.rate")
	flow := *tr.Flow
	flow.Fns, flow.Vars = nil, nil
	tr.Flow = &flow
	if x := tr.pageOrigin(&pool{at: map[string]int{}}); x.Why != originFailed || len(x.Of)+len(x.Steps) > 0 {
		t.Errorf("%+v", x)
	}
	if s, err := packed(tr, nil); err != nil || s == "null" {
		t.Error("there is no page", err)
	}
	if err := tr.answer(valueSpot{'o', i, 0, 0, ""}, false); err == nil || !strings.HasPrefix(err.Error(), originFailed) || strings.Contains(err.Error(), "damaged") {
		t.Error(err)
	}
}
