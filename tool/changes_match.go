package main

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Which function before is which one after. A name that is there on both sides settles it. For the others the code has to be the same, or
// much alike with no other candidate near: what can be two is matched with none, and the page says so.

// codeSide is the code of one side, as functions.
type codeSide struct {
	text  map[string]string // of the source files, with \n at the ends of lines
	fns   []IndexFn
	lang  Lang
	words map[int][]string
	code  map[string][]string // by file: the lines with only what does something
}

func newCode(text map[string]string, fns []IndexFn, lang Lang) *codeSide {
	c := &codeSide{text: map[string]string{}, fns: fns, lang: lang, words: map[int][]string{}, code: map[string][]string{}}
	for f, s := range text {
		c.text[f] = strings.ReplaceAll(s, "\r\n", "\n")
	}
	return c
}

func (c *codeSide) lines(file string) []string { return strings.Split(c.text[file], "\n") }

// bare are the lines of a file without comments. Spaces in strings are other characters there.
func (c *codeSide) bare(file string) []string {
	if l, ok := c.code[file]; ok {
		return l
	}
	src := c.text[file]
	what := coding(src, c.lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")])
	comments := commentsOf(src, c.lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")], what)
	b := []byte(src)
	for i := range b {
		switch {
		case b[i] == '\n':
		case comments[i]:
			b[i] = ' '
		case b[i] == ' ' && what[i] != 0: // it is in a string, where it counts
			b[i] = 1
		case b[i] == '\t' && what[i] != 0:
			b[i] = 2
		}
	}
	l := strings.Split(string(b), "\n")
	for i := range l {
		l[i] = strings.TrimSpace(l[i])
	}
	c.code[file] = l
	return l
}

// commentsOf tells which bytes are in a comment: those that coding counts as nothing, and that aren't space or a sign that can stand in code.
// A comment begins with one of the language's marks, and goes on to where code does.
func commentsOf(src string, x Syntax, what []byte) []bool {
	out := make([]bool, len(src))
	for i := 0; i < len(src); {
		if what[i] != 0 {
			i++
			continue
		}
		to := 0
		for _, s := range x.Line {
			if strings.HasPrefix(src[i:], s) {
				if to = strings.IndexByte(src[i:], '\n'); to < 0 {
					to = len(src) - i
				}
			}
		}
		for _, b := range x.Block {
			if strings.HasPrefix(src[i:], b[0]) {
				to = len(b[0])
				for to < len(src)-i && !strings.HasPrefix(src[i+to:], b[1]) {
					to++
				}
				to = min(to+len(b[1]), len(src)-i)
			}
		}
		for k := i; k < i+to; k++ {
			out[k] = true
		}
		i += max(to, 1)
	}
	return out
}

// own are the words of a function, without its own name.
func (c *codeSide) own(i int) []string {
	if w, ok := c.words[i]; ok {
		return w
	}
	f := c.fns[i]
	l := c.bare(f.File)
	name := f.Name[strings.LastIndex(f.Name, ".")+1:]
	out := []string{}
	for n := f.Line; n <= f.End && n <= len(l); n++ {
		for _, w := range splitWords(l[n-1]) {
			if w == name && !f.Lit {
				w = "·"
			}
			out = append(out, w)
		}
		if len(l[n-1]) > 0 { // the end of a line can end a statement
			out = append(out, "⏎")
		}
		if indentCounts(f.File) && len(l[n-1]) > 0 { // there, how deep a line is indented says what it does
			out = append(out, fmt.Sprint("⇥", indent(c.lines(f.File)[n-1])-indent(c.lines(f.File)[f.Line-1])))
		}
	}
	c.words[i] = out
	return out
}

func indentCounts(file string) bool { return strings.HasSuffix(file, ".py") }

func splitWords(s string) (out []string) {
	for i := 0; i < len(s); {
		if w := quoted.FindStringIndex(s[i:]); w != nil && w[0] == 0 {
			out = append(out, s[i:i+w[1]])
			i += w[1]
			continue
		}
		if w := aWord.FindString(s[i:]); w != "" {
			out = append(out, w)
			i += len(w)
			continue
		}
		if s[i] != ' ' && s[i] != '\t' {
			out = append(out, s[i:i+1])
		}
		i++
	}
	return
}

// alike is how much of two lists of words is the same, from 0 to 1, whatever their order.
func alike(a, b []string) float64 {
	n, both := map[string]int{}, 0
	for _, w := range a {
		n[w]++
	}
	for _, w := range b {
		if n[w] > 0 {
			n[w]--
			both++
		}
	}
	return 2 * float64(both) / float64(max(1, len(a)+len(b)))
}

// threes are all runs of three words. Short functions share most words, but not in the same order.
func threes(l []string) (out []string) {
	for i := 0; i+3 <= len(l); i++ {
		out = append(out, strings.Join(l[i:i+3], " "))
	}
	return
}

// fnPair is a function on both sides, and how that is known if it isn't by its name and place.
type fnPair struct {
	a, b int // in fns, or -1 for one that is gone or new
	how  string
	open string // why nothing could be matched, though something may be the same function
	same bool   // its code is the same, whatever its name, place and comments
}

const (
	alikeAt     = 0.75 // to be taken for the same function under another name. Two that check the same errors have much in common
	alikeFile   = 0.5  // and for the same file
	alikeAhead  = 0.15 // and that much more than any other
	alikeWords  = 24   // with fewer words, anything is like anything
	alikeAtMost = 300  // functions on each side that are compared
)

// matchFns pairs the functions of both sides. moved are the files that have another name now.
func matchFns(a, b *codeSide, moved map[string]string) []fnPair {
	to, from := map[int]int{}, map[int]int{}
	how, open := map[int]string{}, map[int]string{} // open: by b, or by -1-a
	pair := func(i, j int, s string) { to[i], from[j], how[i] = j, i, s }
	group := func(c *codeSide, had map[int]int, lit bool, key func(int, IndexFn) string) map[string][]int {
		m := map[string][]int{}
		for i, f := range c.fns {
			if _, ok := had[i]; !ok && f.Lit == lit && !f.Old {
				if k := key(i, f); k != "" {
					m[k] = append(m[k], i)
				}
			}
		}
		return m
	}
	types := renamedTypes(a, b)
	// One of each on both sides.
	single := func(lit bool, says func(x, y IndexFn) string, key func(c *codeSide) func(int, IndexFn) string) {
		x, y := group(a, to, lit, key(a)), group(b, from, lit, key(b))
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if len(x[k]) == 1 && len(y[k]) == 1 {
				pair(x[k][0], y[k][0], says(a.fns[x[k][0]], b.fns[y[k][0]]))
			}
		}
	}
	file := func(c *codeSide, f string) string { // under the new name
		if c == a {
			return cmp.Or(moved[f], f)
		}
		return f
	}
	words := func(c *codeSide, i int) string { return strings.Join(c.own(i), " ") }
	none := func(x, y IndexFn) string { return "" }
	place := func(x, y IndexFn) string {
		s := []string{}
		if x.Name != y.Name {
			s = append(s, "it was "+x.Name)
		}
		if x.File != y.File {
			s = append(s, "it was in "+x.File)
		}
		return strings.Join(s, ", ")
	}
	body := func(x, y IndexFn) string {
		return strings.TrimSuffix("the only one with the same code: "+place(x, y), ": ")
	}
	single(false, none, func(c *codeSide) func(int, IndexFn) string {
		return func(_ int, f IndexFn) string { return f.Pkg + "|" + file(c, f.File) + "|" + f.Name }
	})
	single(false, none, func(c *codeSide) func(int, IndexFn) string { // several init functions
		return func(i int, f IndexFn) string {
			return f.Pkg + "|" + file(c, f.File) + "|" + f.Name + "|" + words(c, i)
		}
	})
	single(false, place, func(c *codeSide) func(int, IndexFn) string {
		return func(_ int, f IndexFn) string { return f.Pkg + "|" + f.Name }
	})
	single(false, place, func(c *codeSide) func(int, IndexFn) string {
		return func(_ int, f IndexFn) string { return file(c, f.File) + "|" + f.Name }
	})
	single(false, place, func(c *codeSide) func(int, IndexFn) string { // methods of a type that only has another name
		return func(_ int, f IndexFn) string {
			on, name, ok := cutLast(f.Name)
			if !ok {
				return ""
			}
			pkg := ""
			if c.lang.ID == "go" {
				pkg = c.clause(f.File)
			}
			if c == a {
				on = typeWord.ReplaceAllStringFunc(on, func(t string) string {
					return strings.TrimPrefix(cmp.Or(types[pkg+t], t), pkg)
				})
			}
			return f.Pkg + "|" + on + "." + name
		}
	})
	single(false, body, func(c *codeSide) func(int, IndexFn) string {
		return func(i int, f IndexFn) string {
			if len(c.own(i)) < alikeWords {
				return ""
			}
			return f.Name + "|" + words(c, i)
		}
	})
	single(false, body, func(c *codeSide) func(int, IndexFn) string {
		return func(i int, f IndexFn) string {
			if len(c.own(i)) < alikeWords {
				return ""
			}
			return words(c, i)
		}
	})
	// Now what is only much alike.
	left := func(c *codeSide, had map[int]int) (l []int) {
		for i, f := range c.fns {
			if _, ok := had[i]; !ok && !f.Lit && !f.Old && len(c.own(i)) >= alikeWords {
				l = append(l, i)
			}
		}
		return
	}
	x, y := left(a, to), left(b, from)
	if len(x) <= alikeAtMost && len(y) <= alikeAtMost {
		score := func(i, j int) float64 {
			f, g := a.fns[i], b.fns[j]
			if f.Pkg != g.Pkg && file(a, f.File) != g.File {
				return 0
			}
			return alike(threes(a.own(i)), threes(b.own(j)))
		}
		best := func(l []int, of func(int) float64) (k int, s, next float64) {
			k = -1
			for _, i := range l {
				if v := of(i); v > s {
					k, s, next = i, v, s
				} else if v > next {
					next = v
				}
			}
			return
		}
		type found struct {
			i, j int
			s    float64
		}
		var all []found
		for _, i := range x {
			j, s, next := best(y, func(j int) float64 { return score(i, j) })
			if s < alikeAt {
				continue
			}
			k, _, other := best(x, func(i int) float64 { return score(i, j) })
			if k != i || s-next < alikeAhead || s-other < alikeAhead {
				open[-1-i] = "it is like " + b.fns[j].Name + ", but not only like that one, so nothing tells which became which"
				if open[j] == "" {
					open[j] = "it is like " + a.fns[i].Name + ", but not only like that one, so nothing tells which became which"
				}
				continue
			}
			all = append(all, found{i, j, s})
		}
		for _, f := range all {
			pair(f.i, f.j, fmt.Sprintf("%d%% of its code is the same, so it may be the same function: %s", int(f.s*100), place(a.fns[f.i], b.fns[f.j])))
			delete(open, f.j)
		}
	} else {
		for _, i := range x {
			open[-1-i] = "there are too many new and gone functions to look for it under another name"
		}
		for _, j := range y {
			open[j] = "there are too many new and gone functions to look for it under another name"
		}
	}
	// Functions in functions have numbers for names, which change when one is added. They are matched only in functions that are.
	outer := func(c *codeSide) map[int]int {
		m := map[int]int{}
		for i, f := range c.fns {
			if !f.Lit {
				continue
			}
			m[i] = -1
			for k, g := range c.fns {
				if !g.Lit && g.File == f.File && g.Line <= f.Line && f.End <= g.End && (m[i] < 0 || g.Line > c.fns[m[i]].Line) {
					m[i] = k
				}
			}
		}
		return m
	}
	inA, inB := outer(a), outer(b)
	around := func(c *codeSide, i int) string {
		k := inA[i]
		if c == b {
			k = inB[i]
		}
		if k < 0 {
			return "·" + file(c, c.fns[i].File)
		}
		if c == b {
			return fmt.Sprint(k)
		}
		if j, ok := to[k]; ok {
			return fmt.Sprint(j)
		}
		return ""
	}
	single(true, none, func(c *codeSide) func(int, IndexFn) string {
		return func(i int, f IndexFn) string {
			if s := around(c, i); s != "" {
				return s + "|" + cmp.Or(f.Hash, words(c, i))
			}
			return ""
		}
	})
	p := func(c *codeSide) func(int, IndexFn) string {
		return func(i int, f IndexFn) string { return around(c, i) }
	}
	x2, y2 := group(a, to, true, p(a)), group(b, from, true, p(b))
	for _, k := range slices.Sorted(maps.Keys(x2)) {
		if len(x2[k]) == len(y2[k]) { // as many on both sides, so the first is the first
			for n, i := range x2[k] {
				pair(i, y2[k][n], "")
			}
			continue
		}
		for _, i := range x2[k] {
			open[-1-i] = "it has no name, and there are more or fewer such functions around it now"
		}
		for _, j := range y2[k] {
			open[j] = "it has no name, and there are more or fewer such functions around it now"
		}
	}
	var out []fnPair
	for j, f := range b.fns {
		if f.Old {
			continue
		}
		i, ok := from[j]
		if !ok {
			out = append(out, fnPair{a: -1, b: j, open: open[j]})
			continue
		}
		out = append(out, fnPair{a: i, b: j, how: how[i], same: a.fns[i].Hash != "" && a.fns[i].Hash == f.Hash || slices.Equal(a.own(i), b.own(j))})
	}
	for i, f := range a.fns {
		if _, ok := to[i]; !ok && !f.Old {
			out = append(out, fnPair{a: i, b: -1, open: open[-1-i]})
		}
	}
	return out
}

// movedFiles finds source files that have another name now: with the same text, or most of it, and no other like it.
func movedFiles(a, b map[string]string) map[string]string {
	var gone, came []string
	for f := range a {
		if _, ok := b[f]; !ok {
			gone = append(gone, f)
		}
	}
	for f := range b {
		if _, ok := a[f]; !ok {
			came = append(came, f)
		}
	}
	slices.Sort(gone)
	slices.Sort(came)
	out := map[string]string{}
	if len(gone)*len(came) > 10_000 {
		return out
	}
	lines := map[string][]string{}
	of := func(f, src string) []string {
		if lines[f] == nil {
			lines[f] = strings.Split(src, "\n")
		}
		return lines[f]
	}
	for _, f := range gone {
		best, s, next := "", 0.0, 0.0
		for _, g := range came {
			if filepath.Ext(f) != filepath.Ext(g) {
				continue
			}
			if v := alike(of(f, a[f]), of(g, b[g])); v > s {
				best, s, next = g, v, s
			} else {
				next = max(next, v)
			}
		}
		if s >= alikeFile && s-next >= alikeAhead && !slices.Contains(slices.Collect(maps.Values(out)), best) {
			out[f] = best
		}
	}
	return out
}

var declared = regexp.MustCompile(`^(?:[a-z]+ )*(type|class|record|struct|interface|enum) ([\pL_$][\pL\pN_$]*)`)

// typesOf are the types that a side declares, by the names that values have, each with its code and that of its methods. Its own name isn't in it.
func (c *codeSide) typesOf() map[string]string {
	out := map[string]string{}
	twice := map[string]bool{}
	for _, f := range slices.Sorted(maps.Keys(c.text)) {
		bare, raw, pkg := c.bare(f), c.lines(f), ""
		for i, l := range bare {
			if s, ok := strings.CutPrefix(l, "package "); ok && c.lang.ID == "go" {
				pkg = strings.TrimSpace(s) + "."
			}
			m := declared.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			end := i + 1
			if indentCounts(f) {
				for end < len(bare) && (bare[end] == "" || indent(raw[end]) > indent(raw[i])) {
					end++
				}
			} else {
				open := strings.Count(l, "{") - strings.Count(l, "}")
				for ; open > 0 && end < len(bare); end++ {
					open += strings.Count(bare[end], "{") - strings.Count(bare[end], "}")
				}
			}
			own := func(lines []string) string {
				w := []string{}
				for _, l := range lines {
					for _, x := range append(splitWords(l), "⏎") {
						if x == m[2] {
							x = "·"
						}
						w = append(w, x)
					}
				}
				return strings.Join(w, " ")
			}
			parts := []string{}
			for _, g := range c.fns {
				if on, _, ok := strings.Cut(strings.Trim(g.Name, "(*"), "."); ok && strings.TrimRight(on, ")") == m[2] && !g.Lit && path.Dir(g.File) == path.Dir(f) && c.lang.ID == "go" {
					parts = append(parts, own(c.bare(g.File)[g.Line-1:g.End]))
				}
			}
			slices.Sort(parts)
			k := pkg + m[2]
			twice[k] = twice[k] || out[k] != ""
			out[k] = own(bare[i:end]) + "\x00" + strings.Join(parts, "\x00")
		}
	}
	for k := range twice {
		if twice[k] {
			out[k] = "?" + k // nothing is like it
		}
	}
	return out
}

// renamedTypes are types that only have another name now: with the same fields and methods, and no other that is like them.
func renamedTypes(a, b *codeSide) map[string]string {
	x, y, out := a.typesOf(), b.typesOf(), map[string]string{}
	like := map[string][2][]string{}
	for side, m := range []map[string]string{x, y} {
		other := []map[string]string{y, x}[side]
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if _, ok := other[k]; !ok {
				l := like[m[k]]
				l[side] = append(l[side], k)
				like[m[k]] = l
			}
		}
	}
	for _, l := range like {
		if len(l[0]) == 1 && len(l[1]) == 1 {
			out[l[0][0]] = l[1][0]
		}
	}
	return out
}

var typeWord = regexp.MustCompile(`[\pL_$][\pL\pN_$]*`)

func cutLast(name string) (on, last string, ok bool) {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return "", name, false
	}
	return name[:i], name[i+1:], true
}

// clause is the name of a Go file's package with a dot, as values have it.
func (c *codeSide) clause(file string) string {
	for _, l := range c.bare(file) {
		if s, ok := strings.CutPrefix(l, "package "); ok {
			return strings.TrimSpace(s) + "."
		}
	}
	return ""
}

var genericType = regexp.MustCompile(`^\s*(?:type\s+)?([\pL_][\pL\pN_]*)\[[\pL_][\pL\pN_]*(?:\s*,\s*[\pL_][\pL\pN_]*)*\s+[^\]]+`)

// generics are the types of which a value's name doesn't tell what they were made for.
func (c *codeSide) generics() map[string]bool {
	out := map[string]bool{}
	if c.lang.ID != "go" {
		return out
	}
	for f := range c.text {
		for _, l := range c.bare(f) {
			if m := genericType.FindStringSubmatch(l); m != nil {
				out[m[1]] = true
			}
		}
	}
	return out
}
