package main

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// fileLines is what a file has on each of its lines.
type fileLines struct {
	raw  []string
	code []bool  // it has code of its own, not only brackets, comments and words such as else
	asks [][]int // the segments that tell whether it ran, and -2 less one without which it didn't, if it can run without theirs
}

// knownLines keeps the lines of the files of a trace.
type knownLines struct {
	sync.Mutex
	files map[string]*fileLines
}

// lines finds them. A line can begin with the end of one block and have the code of another one, as in } else if x {,
// so it is the segments with code on it that count, not the one that it begins in.
func (t *Trace) lines(file string) *fileLines {
	if t.known == nil {
		t.known = &knownLines{}
	}
	t.known.Lock()
	defer t.known.Unlock()
	if l := t.known.files[file]; l != nil {
		return l
	}
	src := t.Files[file]
	l := &fileLines{raw: strings.Split(src, "\n")}
	n := len(l.raw)
	l.code, l.asks = make([]bool, n), make([][]int, n)
	if t.known.files == nil {
		t.known.files = map[string]*fileLines{}
	}
	t.known.files[file] = l
	segs := t.segsOf(file)
	slices.SortStableFunc(segs, func(a, b int) int {
		x, y := t.Segs[a].A, t.Segs[b].A
		return cmp.Or(x[0]-y[0], x[1]-y[1])
	})
	var open []int
	in := func(l []int, at [2]int) []int { // adds the innermost there. It is asked from the top of the file to its end
		for len(segs) > 0 && !before(at, t.Segs[segs[0]].A) {
			open, segs = append(open, segs[0]), segs[1:]
		}
		for len(open) > 0 {
			k := open[len(open)-1]
			if s := t.Segs[k]; before(at, s.B) || at == s.A {
				if slices.Contains(l, k) {
					return l
				} else if s.Under != nil {
					return append(l, k, -2-*s.Under)
				}
				return append(l, k)
			}
			open = open[:len(open)-1]
		}
		return l
	}
	head := -1 // a line with only else or such, which is for what follows
	what := coding(src, t.Lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")])
	for i, at := 0, 0; i < n; i++ {
		var own []int
		from := indent(l.raw[i])
		first, only := in(nil, [2]int{i + 1, from + 1}), false
		for c := from; c < len(l.raw[i]); c++ {
			switch what[at+c] {
			case stands:
				only = true
			case does:
				l.code[i] = true
				own = in(own, [2]int{i + 1, c + 1})
			}
		}
		at += len(l.raw[i]) + 1
		switch {
		case l.code[i]:
			if l.asks[i] = own; head >= 0 {
				l.asks[head] = append(l.asks[head], own...)
			}
			head = -1
		default:
			if l.asks[i] = first; only {
				head = i
			}
		}
	}
	return l
}

const (
	does   byte = 1
	stands byte = 2 // words that do nothing themselves
)

var aWord = regexp.MustCompile(`^[\pL\pN_$]+`)
var regexLit = regexp.MustCompile(`^/(?:[^\\/\[\n*]|\\[^\n]|\[(?:[^\]\\\n]|\\[^\n])*\])(?:[^\\/\[\n]|\\[^\n]|\[(?:[^\]\\\n]|\\[^\n])*\])*/\w*`)
var oneChar = regexp.MustCompile(`^(?:\\(?:u\{?[\da-fA-F]+\}?|U[\da-fA-F]{8}|x[\da-fA-F]+|[0-7]+|[^\n])|[^\\\n])`)

// structural are words that a line can have without any code. The label of a case is like them: what is asked there is
// asked when the switch begins.
var structural = strings.Fields("else try finally do default begin end then")

// coding tells for each byte of a source what it is: code that does something, a word that only stands there, or neither, such as space, brackets and comments.
func coding(src string, x Syntax) []byte {
	out := make([]byte, len(src)+1)
	mark := func(a, b int, k byte) {
		for ; a < min(b, len(src)); a++ {
			out[a] = k
		}
	}
	quotes := slices.Clone(x.Strings)
	slices.SortStableFunc(quotes, func(a, b Quote) int { return len(b.Open) - len(a.Open) })
	var read func(i int, end string, deep int) int
	text := func(i int, q Quote, deep int) int { // where it ends, or i if it isn't one
		j := i + len(q.Open)
		if q.Char {
			if m := oneChar.FindString(src[j:]); m != "" && strings.HasPrefix(src[j+len(m):], q.Close) {
				j += len(m) + len(q.Close)
				mark(i, j, does)
				return j
			}
			return i
		}
		a := i
	next:
		for j < len(src) {
			switch {
			case q.Escape && src[j] == '\\':
				j += 2
				continue
			case strings.HasPrefix(src[j:], q.Close):
				j += len(q.Close)
				break next
			case src[j] == '\n' && !q.Lines:
				break next
			}
			for _, h := range q.Holes {
				if h[1] != "" && deep < 50 && strings.HasPrefix(src[j:], h[0]) {
					mark(a, j, does)
					j = read(j+len(h[0]), h[1], deep+1)
					a = j
					continue next
				}
			}
			j++
		}
		mark(a, j, does)
		return min(j, len(src))
	}
	read = func(i int, end string, deep int) int {
		value, label, level, depth := false, -1, 0, 0 // the token before was a value, so a slash divides
	next:
		for i < len(src) {
			c := src[i]
			if end != "" && depth == 0 && strings.HasPrefix(src[i:], end) {
				return i
			}
			rest := ""
			for _, s := range x.Line {
				if len(s) > len(rest) && strings.HasPrefix(src[i:], s) {
					rest = s
				}
			}
			for _, b := range x.Block {
				if len(b[0]) > len(rest) && strings.HasPrefix(src[i:], b[0]) {
					i += len(b[0])
					for n := 1; i < len(src) && n > 0; {
						switch {
						case strings.HasPrefix(src[i:], b[1]):
							n--
							i += len(b[1])
						case x.Nested && strings.HasPrefix(src[i:], b[0]):
							n++
							i += len(b[0])
						default:
							i++
						}
					}
					continue next
				}
			}
			if rest != "" {
				if n := strings.IndexByte(src[i:], '\n'); n >= 0 {
					i += n
					continue
				}
				return len(src)
			}
			for _, q := range quotes {
				if strings.HasPrefix(src[i:], q.Open) {
					if j := text(i, q, deep); j > i {
						i, value = j, true
						continue next
					}
				}
			}
			if x.Regex && !value && c == '/' {
				if m := regexLit.FindString(src[i:]); m != "" {
					mark(i, i+len(m), does)
					i, value = i+len(m), true
					continue
				}
			}
			if w := aWord.FindString(src[i:min(len(src), i+400)]); w != "" {
				is, key := does, slices.Contains(x.Keywords, w)
				if key && slices.Contains(structural, w) {
					is = stands
				}
				if key && w == "case" {
					label, level = i, depth
				}
				mark(i, i+len(w), is)
				i, value = i+len(w), !key
				continue
			}
			switch c {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			case '\n':
				if s := strings.TrimRight(src[:i], " \t\r"); label >= 0 && !strings.HasSuffix(s, ",") && !strings.HasSuffix(s, "|") {
					label = -1 // Ruby's case has none
				}
			}
			if label >= 0 && depth == level && (c == ':' && !strings.HasPrefix(src[i:], ":=") || strings.HasPrefix(src[i:], "->") || strings.HasPrefix(src[i:], "=>")) {
				for k := label; k < i; k++ {
					if out[k] == does {
						out[k] = stands
					}
				}
				label = -1
			}
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				value = c == ')' || c == ']' || c == '}'
			}
			i++
		}
		return i
	}
	read(0, "", 0)
	return out
}
