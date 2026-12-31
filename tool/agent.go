package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type Notes struct {
	Summary   *Note             `json:"summary,omitempty"`
	Functions map[string]string `json:"functions"`
	List      []Note            `json:"list"`
	Hide      []string          `json:"hide,omitempty"` // functions the page leaves out at first, or pkg.*
	Story     []Step            `json:"story,omitempty"`
}

// Step is one part of the story: what to understand, and the lines that show it.
type Step struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	Why      string `json:"why,omitempty"` // shown as interpretation
	Evidence []Ev   `json:"evidence,omitempty"`
	Show     []Show `json:"show"`
}
type Show struct {
	In   string `json:"in,omitempty"`   // after: the run with the fix, in a finding
	Text string `json:"text,omitempty"` // stands above the lines
	Call int    `json:"call"`
	From int    `json:"from"`
	To   int    `json:"to"`
	Mark []int  `json:"mark,omitempty"`
}

// texts are all words of a step that stand among its code.
func (s *Step) texts() (out []*string) {
	for i := range s.Show {
		out = append(out, &s.Show[i].Text)
	}
	return
}

type Note struct {
	ID       string `json:"id,omitempty"`
	Call     int    `json:"call"`
	Line     int    `json:"line,omitempty"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Evidence []Ev   `json:"evidence,omitempty"`
}
type Ev struct {
	In    string `json:"in,omitempty"` // as in Show
	As    string `json:"as,omitempty"`
	Check string `json:"check,omitempty"`
	Call  int    `json:"call"`
	Line  int    `json:"line,omitempty"`
	Name  string `json:"name,omitempty"`
	Value text   `json:"value,omitempty"`
	Fn    string `json:"fn,omitempty"`
	Round int    `json:"round,omitempty"`

	many bool // the name had several values there, and this is one of them
}

// text accepts "903", 903 and true alike.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = text(s)
		return nil
	}
	*t = text(b)
	return nil
}

// ---- loading and saving

func (t *Trace) save(path string) {
	if t.Notes.Functions == nil {
		t.Notes.Functions = map[string]string{}
	}
	if t.Notes.List == nil {
		t.Notes.List = []Note{}
	}
	b, err := json.Marshal(t)
	must(err)
	tmp := path + ".tmp"
	must(os.WriteFile(tmp, b, 0o600))
	must(os.Rename(tmp, path))
}

// open parses flags in any position and loads the trace.
func open(name string, args []string, more func(*flag.FlagSet)) (*Trace, string, []string) {
	fl := flag.NewFlagSet(name, flag.ExitOnError)
	path := fl.String("t", "trace.json", "trace file")
	if more != nil {
		more(fl)
	}
	var rest []string
	for {
		must(fl.Parse(args))
		if fl.NArg() == 0 {
			break
		}
		rest = append(rest, fl.Arg(0))
		args = fl.Args()[1:]
	}
	if f, id, ok := strings.Cut(*path, "#"); ok {
		if b, err := os.ReadFile(f); err == nil && isChanges(b) {
			t, err := openChanges(f).run(id)
			must(err)
			return t, *path, rest
		}
		return openReview(f).trace(id), *path, rest
	}
	b, err := os.ReadFile(*path)
	if err != nil {
		die("%v. Record one first: codetrace record -run TestName", err)
	}
	if isChanges(b) {
		die("%s has what a branch changes, with several recordings. Name a test by its number, as in -t '%s#1', or '%[1]s#1/after' for the run after the change", *path, *path)
	}
	if isReview(b) {
		die("%s is a review. Name a finding, as in -t '%s#ID', or '%[1]s#ID/after' for the run with its fix", *path, *path)
	}
	t := &Trace{}
	if err := json.Unmarshal(b, t); err != nil {
		die("%s can't be read: %v", *path, err)
	}
	if t.Version != version {
		die("%s isn't a trace from this version. Record it again.", *path)
	}
	return t, *path, rest
}

// ---- names and values

func (t *Trace) fname(f Fn) string {
	if f.Pkg == "" {
		return f.Name
	}
	if i := strings.LastIndex(f.Pkg, t.Lang.PkgSep); i >= 0 {
		return f.Pkg[i+len(t.Lang.PkgSep):] + "." + f.Name
	}
	return f.Pkg + "." + f.Name
}
func (t *Trace) name(i int) string    { return t.fname(t.Fns[t.Nodes[i].Fn]) }
func (t *Trace) source(f Fn) []string { return strings.Split(t.Files[f.File], "\n")[f.Line-1 : f.End] }

// hides tells whether the notes hide a function.
func (t *Trace) hides(name string) bool {
	for _, h := range t.Notes.Hide {
		if h == name || strings.HasSuffix(h, ".*") && strings.HasPrefix(name, h[:len(h)-1]) {
			return true
		}
	}
	return false
}

// callTree has the calls that each call made in their order, and those that nothing here made.
func (t *Trace) callTree() (kids [][]int, roots []int) {
	kids = make([][]int, len(t.Nodes))
	for i, n := range t.Nodes {
		if n.Up < 0 {
			roots = append(roots, i)
		} else {
			kids[n.Up] = append(kids[n.Up], i)
		}
	}
	for _, k := range append(kids[:len(kids):len(kids)], roots) {
		sort.SliceStable(k, func(a, b int) bool { return t.Nodes[k[a]].At < t.Nodes[k[b]].At })
	}
	return
}

func (t *Trace) kids(i int) (k []int) {
	for j := range t.Nodes {
		if t.Nodes[j].Up == i {
			k = append(k, j)
		}
	}
	sort.SliceStable(k, func(a, b int) bool { return t.Nodes[k[a]].At < t.Nodes[k[b]].At })
	return
}

var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

const typeText = `(?:[\pL\pN_$]+(?:<[^"{}]*>)?\.)*[\pL\pN_$]+(?:<[^"{}]*>|\[[^"{}]*\])?` // the name of a type, also Box<int[]> and Box[int]

var typeName = regexp.MustCompile(typeText + `\{`)
var opaque = regexp.MustCompile(`[\pL\pN_$]+: \{…\}(, )?`)

// tidy drops type names and pointers. The viewer has it too, and how a value is taken apart, as it
// shows any part of one. testdata/values.json holds what both have to make of a value.
func tidy(s string) string {
	var b strings.Builder
	at := 0
	clean := func(x string) string {
		x = strings.ReplaceAll(x, "&", "")
		x = typeName.ReplaceAllStringFunc(x, func(s string) string {
			if s == "map{" {
				return s
			}
			return "{"
		})
		return opaque.ReplaceAllString(x, "")
	}
	for _, m := range quoted.FindAllStringIndex(s, -1) {
		b.WriteString(clean(s[at:m[0]]))
		b.WriteString(s[m[0]:m[1]])
		at = m[1]
	}
	b.WriteString(clean(s[at:]))
	r := b.String()
	if x, ok := strings.CutPrefix(r, "error("); ok && strings.HasSuffix(x, ")") {
		return x[:len(x)-1]
	}
	return r
}
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
func dull(s string) bool { return s == "{…}" || s == "func" || s == "{}" }

// outside finds the first separator that isn't in a text or in brackets, or -1.
func outside(s, sep string) int {
	d, q := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q {
			if c == '\\' {
				i++
			} else if c == '"' {
				q = false
			}
			continue
		}
		switch c {
		case '"':
			q = true
		case '{', '[', '(':
			d++
		case '}', ']', ')':
			d--
		default:
			if d == 0 && strings.HasPrefix(s[i:], sep) {
				return i
			}
		}
	}
	return -1
}

func split(s string) (out []string) {
	for {
		i := outside(s, ", ")
		if i < 0 {
			return append(out, s)
		}
		out, s = append(out, s[:i]), s[i+2:]
	}
}

// pair splits a field or an entry of a map. A key can be a struct.
func pair(s string) (k, v string, ok bool) {
	if i := outside(s, ": "); i > 0 {
		return s[:i], s[i+2:], true
	}
	return "", "", false
}

var closes = regexp.MustCompile(`^\s*(?:\}|(end)\b)`) // a line that ends a block
var step = regexp.MustCompile(`^(?:\.([\pL\pN_$]+)|\[("(?:[^"\\]|\\.)*"|\d+)\])`)

// field follows .Name, [0] and ["key"] into a tidied value. A field that a base class hides has a name such as Base.id. Of two with one
// name nobody can tell which is meant, so there is none.
func field(v, path string) (string, bool) {
	v, err := fieldOf(v, path)
	return v, err == nil
}

var errNoField = errors.New("there is no such field")

func fieldOf(v, path string) (string, error) {
	for path != "" {
		m := step.FindStringSubmatch(path)
		if m == nil {
			return "", errNoField
		}
		if n, ok := (&reader{s: v}).name(); ok { // map, or what tidy left of a type
			v = v[n:]
		}
		if len(v) < 2 {
			return "", errNoField
		}
		parts := split(v[1 : len(v)-1])
		if path[0] == '.' {
			hits, rest, x := 0, path[1:], ""
			for _, p := range parts {
				k, is, ok := pair(p)
				if after, has := strings.CutPrefix(rest, k); ok && has && (after == "" || after[0] == '.' || after[0] == '[') {
					hits, x, path = hits+1, is, after
				}
			}
			if v = x; hits != 1 || v == "" {
				return "", errNoField
			}
			continue
		}
		path = path[len(m[0]):]
		if i, err := strconv.Atoi(m[2]); err == nil && v[0] == '[' {
			v = ""
			for _, p := range parts {
				x, n := run(p)
				if strings.HasPrefix(x, "…") {
					break // what follows was left out
				}
				if i < n {
					v = x
					break
				}
				i -= n
			}
			if v == "" {
				return "", errNoField
			}
			continue
		}
		n := 0
		for _, p := range parts {
			if k, x, is := pair(p); is && k == m[2] {
				v = x
				n++
			}
		}
		if n > 1 { // such as 1 and int64(1), or two objects
			return "", fmt.Errorf("several have the key %s, and nothing tells which one is meant", cut(m[2], 60))
		}
		if n == 0 || v == "" {
			return "", errNoField
		}
	}
	return v, nil
}

// within looks a name up among recorded names, following fields when the exact name isn't there.
func within(names, vals []string, name string) (string, bool) {
	v, err := withinOf(names, vals, name)
	return v, err == nil
}

func withinOf(names, vals []string, name string) (res string, err error) {
	best := -1
	err = errNoField
	for i, n := range names {
		if i < len(vals) && n != "" && strings.HasPrefix(name, n) && len(n) > best {
			if v, no := fieldOf(tidy(vals[i]), name[len(n):]); no == nil {
				best, res, err = len(n), v, nil
			} else if best < 0 && no != errNoField {
				err = no
			}
		}
	}
	return
}

// ---- what ran

func before(a, b [2]int) bool { return a[0] < b[0] || a[0] == b[0] && a[1] < b[1] }

// status says whether a line of call i ran between two events: yes, no, unknown, or lit for the code of an inner function.
func (t *Trace) status(i, line, lo, hi int) string {
	n := &t.Nodes[i]
	f := t.Fns[n.Fn]
	l := t.lines(f.File)
	asks := l.asks[line-1]
	if line == f.Line || line == f.End && t.closes(f.File, l.raw[line-1]) || len(asks) == 0 {
		return "yes"
	}
	how, whole, own := "", "", false // of the parts in this round, and of those that the round is a part of
	for _, s := range asks {
		blind := s < 0
		if blind {
			s = -2 - s
		}
		if t.Segs[s].Fn != n.Fn {
			continue
		}
		own = true
		to, from := &how, lo
		if t.around(i, s, lo) {
			to, from = &whole, n.From
		}
		is := t.ran(i, s, line, from, hi)
		if blind && is == "yes" {
			is = "unknown"
		}
		if *to == "" || is == "yes" || is == "unknown" && *to == "no" {
			*to = is
		}
	}
	if g := t.Fns[t.Segs[max(asks[0], -2-asks[0])].Fn]; !own && g.Line >= f.Line && g.End <= f.End {
		return "lit"
	}
	return cmp.Or(how, whole, "yes")
}

// unsure tells why it isn't known whether a line of call i ran.
func (t *Trace) unsure(i, line int) string {
	if slices.ContainsFunc(t.lines(t.Fns[t.Nodes[i].Fn].File).asks[line-1], func(s int) bool { return s < -1 }) {
		return "the compiled code doesn't tell"
	}
	if !t.Nodes[i].Open {
		return "the recording doesn't tell"
	}
	return "the call never ended, and nothing tells how far it got"
}

// around tells whether a segment has the loop in it that has a round from lo on. It started before all of them,
// as the head of a loop that is an expression does: [x for x in xs]. The same goes for a part of the head of any other.
func (t *Trace) around(i, seg, lo int) bool {
	n := t.Nodes[i]
	k, ok := slices.BinarySearchFunc(n.Segs, lo, func(s [2]int, q int) int { return s[1] - q })
	if !ok || lo == n.From || n.Segs[k][0] == seg {
		return false
	}
	in, s := t.Segs[n.Segs[k][0]], t.Segs[seg]
	return !before(in.A, s.A) && !before(s.B, in.B) || slices.ContainsFunc(t.Loops, func(l Loop) bool { return l.Seg == n.Segs[k][0] && t.heads(l, seg) })
}

// heads tells whether a segment is a part of what a loop asks before each round. In [x + 1 for x in xs] over several lines
// the element is before what begins the round, too, but below the last line of the head.
func (t *Trace) heads(l Loop, seg int) bool {
	s := t.Segs[seg]
	return s.Fn == l.Fn && s.A[0] >= l.Line && !before([2]int{l.Body + 1, 1}, s.B) && !before(t.Segs[l.Seg].A, s.B)
}

// loopAt is the loop that starts at a line, or -1. Of several there the outermost has the others in its rounds.
func (t *Trace) loopAt(fn, line int) int {
	return slices.IndexFunc(t.Loops, func(l Loop) bool { return l.Fn == fn && l.Line == line && l.End > line })
}

func (t *Trace) rounds(i int, l Loop, lo, hi int) (h []int) {
	for _, s := range t.Nodes[i].Segs {
		if s[0] == l.Seg && s[1] >= lo && s[1] < hi {
			h = append(h, s[1])
		}
	}
	return
}

// loopOf is the innermost loop around a line of call i, or -1.
func (t *Trace) loopOf(i, line int) int {
	best := -1
	for k, l := range t.Loops {
		if l.Fn == t.Nodes[i].Fn && line >= l.Line && line <= l.End && (best < 0 || l.Line > t.Loops[best].Line) {
			best = k
		}
	}
	return best
}

// roundOf returns the round of the innermost loop around a line in which event q happened.
func (t *Trace) roundOf(i, line, q int) int {
	n, l, r := t.Nodes[i], t.loopOf(i, line), 0
	if l < 0 {
		return 0
	}
	for _, h := range t.rounds(i, t.Loops[l], n.From, n.To+1) {
		if h <= q {
			r++
		}
	}
	return r
}

// ---- outline and show

func (t *Trace) args(i, max int) string {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	recv := f.Recv
	var a []string
	for j, v := range n.In {
		if x := tidy(v); !dull(x) && !(recv && j == 0) && j < len(f.Params) {
			a = append(a, f.Params[j]+"="+cut(oneLine(x), max))
		}
	}
	return strings.Join(a, ", ")
}
func (t *Trace) result(i, max int) string {
	n := t.Nodes[i]
	if n.Panic > 0 {
		if n.Threw != "" {
			return " " + strings.ToUpper(t.Lang.Panicked) + ": " + cut(oneLine(tidy(n.Threw)), max)
		}
		return " " + strings.ToUpper(t.Lang.Panicked)
	}
	var a []string
	for _, v := range n.Out {
		a = append(a, cut(oneLine(tidy(v)), max))
	}
	if a == nil {
		return ""
	}
	return " -> " + strings.Join(a, ", ")
}

// paths gives calls that took the same path, with all that they called, the same number.
func (t *Trace) paths(kids [][]int) []int {
	ids, out := map[string]int{}, make([]int, len(t.Nodes))
	for i := len(out) - 1; i >= 0; i-- { // a call comes before those that it made
		n := t.Nodes[i]
		seen, b := map[int]bool{}, fmt.Appendln(nil, n.Fn, n.Panic > 0)
		for _, s := range n.Segs {
			if !seen[s[0]] {
				seen[s[0]] = true
				b = fmt.Append(b, s[0], ",")
			}
		}
		for _, k := range kids[i] {
			b = fmt.Append(b, "(", out[k])
		}
		b = append(b, strings.Join(t.uncalled(n.Rest, 0, math.MaxInt), ",")...)
		id, ok := ids[string(b)]
		if !ok {
			id = len(ids)
			ids[string(b)] = id
		}
		out[i] = id
	}
	return out
}

// uncalled says which calls between two events were only counted.
func (t *Trace) uncalled(rest []Rest, lo, hi int) (s []string) {
	type at struct{ fn, line int }
	sum, order := map[at]int{}, []at{}
	for _, r := range rest {
		k := at{r.Fn, r.Line}
		if r.By >= 0 {
			k.line = -1
		}
		if r.Q < lo || r.Q >= hi {
			continue
		}
		if sum[k] == 0 {
			order = append(order, k)
		}
		sum[k] += r.N
	}
	slices.SortStableFunc(order, func(a, b at) int { return cmp.Compare(min(b.line, 0), min(a.line, 0)) })
	for _, k := range order {
		x := fmt.Sprintf("+ %s of %s", count(sum[k], "more call", "more calls"), t.fname(t.Fns[k.fn]))
		if k.line > 0 {
			x += fmt.Sprintf(" at line %d", k.line)
		} else if k.line < 0 {
			x += " inside of such calls"
		}
		s = append(s, x+", counted but not recorded")
	}
	return s
}

func outline(args []string) {
	all, differ := false, false
	t, _, _ := open("outline", args, func(f *flag.FlagSet) {
		f.BoolVar(&all, "all", false, "with a focus: also the calls outside it, and always: what hidden calls called")
		f.BoolVar(&differ, "mismatches", false, "only list where the recording and the coverage tool differ, by what they have in common")
	})
	if differ {
		fmt.Printf("%s: %s\n", t.Title, t.Check.brief())
		t.Check.differ("", true)
		return
	}
	fmt.Printf("%s: %d calls. %s\n", t.Title, len(t.Nodes), t.Check.verdict())
	if t.Git != nil {
		fmt.Printf("Recorded at commit %s.\n", t.Git)
	}
	fmt.Print("Marks: [explain] needs a function note, [done] has one, [small] is trivial, [hidden] is left out of the page, [=N] took the same path as call N.\n\n")
	kids, roots := t.callTree()
	paths := t.paths(kids)
	first, mark := map[int]int{}, map[string]bool{}
	var walk func(i, d int)
	group := func(k []int, d int) {
		for a := 0; a < len(k); {
			b := a + 1
			for b < len(k) && paths[k[b]] == paths[k[a]] && t.Nodes[k[b]].Line == t.Nodes[k[a]].Line {
				b++
			}
			if b-a > 4 {
				walk(k[a], d)
				fmt.Printf("%s... %d more like it, #%d to #%d\n", strings.Repeat("  ", d), b-a-2, k[a+1], k[b-2])
				walk(k[b-1], d)
			} else {
				for _, x := range k[a:b] {
					walk(x, d)
				}
			}
			a = b
		}
	}
	walk = func(i, d int) {
		n := t.Nodes[i]
		f := t.Fns[n.Fn]
		s, nm, m := paths[i], t.name(i), ""
		k := kids[i]
		if x, ok := first[s]; ok {
			m = fmt.Sprintf(" [=%d]", x)
		} else {
			first[s] = i
			if !mark[nm] {
				mark[nm] = true
				switch {
				case t.hides(nm):
				case t.Notes.Functions[nm] != "":
					m = " [done]"
				case f.End-f.Line <= 3 && len(k) == 0:
					m = " [small]"
				default:
					m = " [explain]"
				}
			}
		}
		g := ""
		if n.Bg {
			g = " (background " + t.Lang.Task + ", meanwhile)"
		} else if n.Go {
			g = " (" + t.Lang.Task + ")"
			if n.Back {
				g = " (" + t.Lang.Task + " that this call started, maybe for another)"
			}
		} else if f.Defer {
			g = " (deferred)"
		} else if n.Via != "" {
			g = " (via " + n.Via[strings.LastIndexByte(n.Via, '/')+1:] + ")"
		}
		if len(n.Waits) > 0 {
			g += fmt.Sprintf(" (suspended %d×)", len(n.Waits))
		}
		if n.Dropped {
			g += " (cancelled)"
		}
		if t.hides(nm) {
			m += " [hidden]"
		}
		fmt.Printf("%s#%d %s(%s)%s%s%s\n", strings.Repeat("  ", d), i, nm, t.args(i, 50), t.result(i, 60), g, m)
		if t.hides(nm) && !all {
			return
		}
		group(k, d+1)
		for _, x := range t.uncalled(n.Rest, 0, math.MaxInt) {
			fmt.Printf("%s%s\n", strings.Repeat("  ", d+1), x)
		}
	}
	for _, r := range roots {
		if t.Nodes[r].Main && !all {
			if n := len(roots) - 1; n > 0 {
				fmt.Printf("Only the focus is listed. %s started outside the focus. List them with outline -all.\n\n", count(n, "more call was", "more calls were"))
			}
			roots = []int{r}
			break
		}
	}
	group(roots, 0)
	for _, x := range t.uncalled(t.Rest, 0, math.MaxInt) {
		fmt.Println(x)
	}
}

func show(args []string) {
	round, full := 0, false
	t, _, ids := open("show", args, func(f *flag.FlagSet) {
		f.IntVar(&round, "round", 0, "for long loops: show this round")
		f.BoolVar(&full, "full", false, "show long values whole")
	})
	if len(ids) == 0 {
		die("which call? codetrace show ID, with an ID from codetrace outline")
	}
	for x, a := range ids {
		i, err := strconv.Atoi(strings.TrimPrefix(a, "#"))
		if err != nil || i < 0 || i >= len(t.Nodes) {
			die("no call %s, IDs go from 0 to %d", a, len(t.Nodes)-1)
		}
		if x > 0 {
			fmt.Println()
		}
		t.print(i, round, full)
	}
}

const shown = 160 // characters of a value, unless all of it is asked for

// closes tells whether a line ends a block, with } or where the language has it with end.
func (t *Trace) closes(file, line string) bool {
	m := closes.FindStringSubmatch(line)
	return m != nil && (m[1] == "" || slices.Contains(t.Lang.Syntax[strings.TrimPrefix(filepath.Ext(file), ".")].Keywords, "end"))
}

func (t *Trace) print(i, pick int, full bool) {
	long := 0
	short := func(s string) string {
		s = oneLine(s)
		if n := len([]rune(s)); full || n <= shown {
			return s
		}
		long++
		return cut(s, shown)
	}
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	raw := strings.Split(t.Files[f.File], "\n")
	fmt.Printf("#%d %s  %s:%d", i, t.name(i), f.File, f.Line)
	if n.Up >= 0 {
		fmt.Printf("  called by #%d %s at line %d", n.Up, t.name(n.Up), n.Line)
	}
	fmt.Println()
	if x := t.Notes.Functions[t.name(i)]; x != "" {
		fmt.Println("note:", oneLine(x))
	}
	for j, v := range n.In {
		if j < len(f.Params) && !dull(tidy(v)) {
			fmt.Printf("  %s = %s%s\n", f.Params[j], short(tidy(v)), t.objectOf(i, "in", f.Params[j]))
		}
	}
	kids, used := t.kids(i), map[int]bool{}
	// gets is what each name got last on these lines, and when.
	type value struct {
		q    int
		name string
		v    string
	}
	gets := func(line, last, lo, hi int, keep func(name string) bool) (got []value) {
		at := map[string]int{}
		for _, v := range n.Vals {
			if v.Line < line || v.Line > last || v.Q < lo || v.Q >= hi {
				continue
			}
			for k, x := range v.N {
				if !keep(x) {
					continue
				}
				if _, ok := at[x]; !ok {
					at[x], got = len(got), append(got, value{name: x})
				}
				got[at[x]].q, got[at[x]].v = v.Q, tidy(v.V[k])
			}
		}
		return
	}
	say := func(l []value) string {
		var a []string
		for _, x := range l {
			if !dull(x.v) {
				a = append(a, x.name+" = "+short(x.v))
			}
		}
		return strings.Join(a, "; ")
	}
	all := func(string) bool { return true }
	some := func(a, z, lo, hi int, keep func(name string) bool) string { return say(gets(a, z, lo, hi, keep)) }
	vals := func(line, lo, hi int) string { return some(line, line, lo, hi, all) }
	level := levels(raw)
	base := level(raw[f.Line-1])
	line := func(l int, tail string) {
		s := raw[l-1]
		if tail != "" {
			tail = "    // " + tail
		}
		fmt.Printf("%5d  %s%s%s\n", l, strings.Repeat("  ", max(0, level(s)-base)), strings.TrimLeft(s, "\t "), tail)
	}
	rest := func(l, lo, hi int) (rs []Rest) {
		for _, r := range n.Rest {
			if r.Line == l && r.Q >= lo && r.Q < hi {
				rs = append(rs, r)
			}
		}
		return
	}
	// told prints a line, and the others up to to, with what it called and what it assigned, in the order that this happened. The
	// values are those up to till.
	told := func(l, to, lo, hi, till int) {
		type step struct {
			q  int
			do func()
		}
		var at []int
		for _, k := range kids {
			if c := t.Nodes[k]; c.Line == l && c.At >= lo && c.At < hi {
				at = append(at, k)
				used[k] = true
			}
		}
		var steps []step
		for x, k := range at {
			steps = append(steps, step{t.Nodes[k].At, func() {
				if len(at) > 6 && x == 3 {
					fmt.Printf("         ... %d more calls\n", len(at)-4)
				}
				if len(at) <= 6 || x < 3 || x == len(at)-1 {
					fmt.Printf("         => #%d %s(%s)%s\n", k, t.name(k), t.args(k, 60), t.result(k, 80))
				}
			}})
		}
		if more := rest(l, lo, hi); len(more) > 0 {
			steps = append(steps, step{more[0].Q, func() {
				for _, x := range t.uncalled(more, lo, hi) {
					fmt.Printf("         => %s\n", x)
				}
			}})
		}
		slices.SortStableFunc(steps, func(a, b step) int { return a.q - b.q })
		vs := gets(l, l, lo, till, all)
		until := func(q int) string {
			var now, later []value
			for _, v := range vs {
				if v.q < q {
					now = append(now, v)
				} else {
					later = append(later, v)
				}
			}
			vs = later
			return say(now)
		}
		first := math.MaxInt
		if len(steps) > 0 {
			first = steps[0].q
		}
		line(l, until(first))
		for j := l + 1; j <= to; j++ {
			line(j, vals(j, lo, till))
		}
		for x, s := range steps {
			s.do()
			next := math.MaxInt
			if x+1 < len(steps) {
				next = steps[x+1].q
			}
			if v := until(next); v != "" {
				fmt.Println("         then", v)
			}
		}
	}
	var body func(a, b, lo, hi int)
	body = func(a, b, lo, hi int) {
		for l := a; l <= b; l++ {
			if strings.TrimSpace(raw[l-1]) == "" {
				continue
			}
			if st := t.status(i, l, lo, hi); st != "yes" {
				e := l
				for e < b && (strings.TrimSpace(raw[e]) == "" || t.status(i, e+1, lo, hi) == st) {
					e++
				}
				w := map[string]string{"no": "didn't run", "lit": "belongs to an inner function", "unknown": "may have run: " + t.unsure(i, l)}[st]
				if l == e {
					fmt.Printf("         [line %d %s]\n", l, w)
				} else {
					fmt.Printf("         [lines %d-%d %s]\n", l, e, strings.Replace(w, "belongs", "belong", 1))
				}
				l = e
				continue
			}
			if loop := t.loopAt(n.Fn, l); loop >= 0 {
				x := t.Loops[loop]
				hits := t.rounds(i, x, lo, hi)
				after := func(n string) bool { return slices.Contains(x.After, n) }
				first := hi
				if len(hits) > 0 {
					first = hits[0]
				}
				told(l, x.Body, lo, hi, first)
				last := x.End // of the lines in a round
				if t.closes(f.File, raw[x.End-1]) {
					last--
				}
				if len(hits) == 0 {
					fmt.Println("         [no rounds]")
				}
				for r, h := range hits {
					end := hi
					if r+1 < len(hits) {
						end = hits[r+1]
					}
					long := len(hits) > 4
					if long && !(r == 0 || r == len(hits)-1 || r+1 == pick) {
						for _, k := range kids {
							if c := t.Nodes[k]; c.At >= h && c.At < end {
								used[k] = true
							}
						}
						if r == 1 {
							fmt.Printf("       -- rounds left out, see one with -round N\n")
						}
						continue
					}
					fmt.Printf("       -- round %d of %d: %s\n", r+1, len(hits), some(l, l, h, end, func(n string) bool { return !after(n) }))
					body(x.Body+1, last, h, end)
					if s := some(l, x.Body, h, end, after); s != "" {
						fmt.Printf("         after the round: %s\n", s)
					}
				}
				if last < x.End {
					told(x.End, x.End, lo, hi, hi) // what a loop inside an expression came to
				}
				l = x.End
				continue
			}
			if l == f.Line {
				told(l, l, lo, hi, lo)
				continue
			}
			told(l, l, lo, hi, hi)
		}
	}
	body(f.Line, f.End, n.From, n.To+1)
	for _, k := range kids {
		if !used[k] {
			fmt.Printf("         => #%d %s(%s)%s\n", k, t.name(k), t.args(k, 60), t.result(k, 80))
		}
	}
	for _, x := range t.uncalled(rest(0, 0, math.MaxInt), 0, math.MaxInt) {
		fmt.Printf("         => %s\n", x)
	}
	if l := t.meanwhile(i); l != nil {
		fmt.Printf("  ran meanwhile, and nothing tells what started it: %s\n", strings.Join(few(l), ", "))
	}
	if n.Panic > 0 {
		fmt.Printf("  %s at line %d\n", t.Lang.Panicked, n.Panic)
		if n.Threw != "" {
			fmt.Printf("  threw = %s\n", short(tidy(n.Threw)))
		}
	}
	for j, v := range n.Out {
		nm := "return"
		if len(n.Out) > 1 {
			nm = fmt.Sprintf("return.%d", j)
		}
		as := nm
		if j < len(f.Results) && f.Results[j] != "" {
			as = f.Results[j]
		}
		fmt.Printf("  %s = %s%s\n", nm, short(tidy(v)), t.objectOf(i, "out", as))
	}
	for j, v := range n.Post {
		if j < len(f.Params) && j < len(n.In) && tidy(v) != tidy(n.In[j]) {
			fmt.Printf("  after %s = %s\n", f.Params[j], short(tidy(v)))
		}
	}
	for _, x := range t.Notes.List {
		if x.Call == i {
			fmt.Printf("  %s %s line %d: %s\n", x.ID, x.Kind, x.Line, oneLine(x.Text))
		}
	}
	if long > 0 {
		fmt.Printf("%s cut at %d characters: show -full %d has all of them\n", count(long, "value was", "values were"), shown, i)
	}
}

// ---- notes

func (t *Trace) hash(f Fn) string {
	h := sha256.Sum256([]byte(strings.Join(t.source(f), "\n")))
	return fmt.Sprintf("%s|%s|%x", t.Module, t.fname(f), h[:8])
}
func cachePath() string {
	if p := os.Getenv("CODETRACE_CACHE"); p != "" {
		return p
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "codetrace", "functions.json")
}
func readCache() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(cachePath()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}
func (t *Trace) fromCache() (n int) {
	c := readCache()
	t.Notes.Functions = map[string]string{}
	for _, x := range t.Nodes {
		f := t.Fns[x.Fn]
		if s := c[t.hash(f)]; s != "" && t.Notes.Functions[t.fname(f)] == "" {
			t.Notes.Functions[t.fname(f)] = s
			n++
		}
		if c[t.hash(f)+"|hide"] != "" && !t.hides(t.fname(f)) {
			t.Notes.Hide = append(t.Notes.Hide, t.fname(f))
		}
	}
	return
}
func (t *Trace) toCache(hide bool) {
	p := cachePath()
	if p == "" {
		return
	}
	c := readCache()
	for _, f := range t.Fns {
		if t.Files[f.File] == "" {
			continue // no call reached the file, so the trace leaves it out
		}
		if s := t.Notes.Functions[t.fname(f)]; s != "" {
			c[t.hash(f)] = s
		}
		if hide && t.hides(t.fname(f)) {
			c[t.hash(f)+"|hide"] = "1"
		} else if hide {
			delete(c, t.hash(f)+"|hide")
		}
	}
	b, _ := json.MarshalIndent(c, "", " ")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, b, 0o600) // only a cache: a failure costs a rewrite, nothing else
}

func norm(s string) string {
	s = tidy(strings.TrimSpace(s))
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}

var special = regexp.MustCompile(`^(?:return(?:[.\[]|$)|threw(?:[.\[]|$)|after )`) // names of what isn't a variable

// fits tells whether evidence has what its check asks for, and nothing that this wouldn't look at.
func (e *Ev) fits(threw bool) error {
	kind, needs, may := e.Check, "", ""
	switch e.Check {
	case "ran", "not_run":
		needs, may = "line", "round"
	case "rounds":
		needs, may = "line", "value"
	case "calls":
		needs, may = "fn", "value"
	case "panicked":
		may = "line"
	case "returned":
	case "", "value":
		kind, needs, may = "a value", "name value", "line round"
		if m := special.FindString(e.Name); m != "" && (threw || !strings.HasPrefix(m, "threw")) {
			kind, may = strings.Trim(m, " .["), ""
		}
	default:
		return fmt.Errorf("unknown check %q", e.Check)
	}
	for _, k := range []struct {
		name string
		has  bool
	}{{"line", e.Line != 0}, {"name", e.Name != ""}, {"value", e.Value != ""}, {"fn", e.Fn != ""}, {"round", e.Round != 0}} {
		need := slices.Contains(strings.Fields(needs), k.name)
		if need && !k.has && k.name != "name" && k.name != "value" {
			return fmt.Errorf("the check %s needs %s", kind, k.name)
		}
		if k.has && !need && !slices.Contains(strings.Fields(may), k.name) {
			return fmt.Errorf("%s says nothing for %s: leave it out", k.name, kind)
		}
	}
	if e.Round < 0 || e.Round > 0 && e.Line == 0 {
		return fmt.Errorf("round counts from 1, and is of the loop around a line: give that, too")
	}
	return nil
}

// prove checks one piece of evidence against the recording and fills in the recorded value.
func (t *Trace) prove(e *Ev) error {
	if e.In != "" {
		o, err := t.in(e.In)
		if err != nil {
			return err
		}
		c := *e
		c.In = ""
		if err := o.prove(&c); err != nil {
			return fmt.Errorf("with the fix: %w", err)
		}
		c.In = e.In
		*e = c
		return nil
	}
	if e.Call < 0 || e.Call >= len(t.Nodes) {
		return fmt.Errorf("there is no call %d", e.Call)
	}
	n := t.Nodes[e.Call]
	f := t.Fns[n.Fn]
	where := fmt.Sprintf("call %d (%s)", e.Call, t.name(e.Call))
	inside := func() error {
		if e.Line < f.Line || e.Line > f.End {
			return fmt.Errorf("line %d isn't in %s, which spans lines %d to %d", e.Line, where, f.Line, f.End)
		}
		return nil
	}
	want := func(got string) error {
		if e.Value != "" && !equal(string(e.Value), got, false) {
			return otherValue{fmt.Errorf("%s: recorded %s, not %s", where, got, e.Value)}
		}
		e.Value = text(got)
		return nil
	}
	if err := e.fits(n.Threw != ""); err != nil {
		return err
	}
	switch e.Check {
	case "ran", "not_run":
		if err := inside(); err != nil {
			return err
		}
		if !t.lines(f.File).code[e.Line-1] {
			return fmt.Errorf("line %d has no code of its own, so nothing tells whether it ran: take one that has", e.Line)
		}
		lo, hi := n.From, n.To+1
		if e.Round > 0 {
			l := t.loopOf(e.Call, e.Line)
			if l < 0 || t.Loops[l].Line == e.Line || slices.ContainsFunc(t.lines(f.File).asks[e.Line-1], func(s int) bool { return t.heads(t.Loops[l], max(s, -2-s)) }) {
				return fmt.Errorf("line %d isn't in the body of a loop, so it has no round %d", e.Line, e.Round)
			}
			rs := append(t.rounds(e.Call, t.Loops[l], lo, hi), hi)
			if e.Round >= len(rs) {
				return fmt.Errorf("the loop at line %d had %s in %s, not %d", t.Loops[l].Line, count(len(rs)-1, "round", "rounds"), where, e.Round)
			}
			lo, hi = rs[e.Round-1], rs[e.Round]
			where += fmt.Sprintf(", round %d", e.Round)
		}
		st := t.status(e.Call, e.Line, lo, hi)
		if st == "lit" {
			return fmt.Errorf("line %d belongs to an inner function, check its own call instead", e.Line)
		}
		if st == "unknown" {
			return fmt.Errorf("line %d of %s may have run or not: %s", e.Line, where, t.unsure(e.Call, e.Line))
		}
		if (st == "yes") != (e.Check == "ran") {
			return fmt.Errorf("line %d of %s: ran = %s", e.Line, where, st)
		}
		return nil
	case "panicked":
		if n.Panic == 0 {
			return fmt.Errorf("%s never %s", where, t.Lang.Panicked)
		}
		if e.Line > 0 && e.Line != n.Panic {
			return fmt.Errorf("%s %s at line %d, not %d", where, t.Lang.Panicked, n.Panic, e.Line)
		}
		e.Line = n.Panic
		return nil
	case "returned":
		if n.Panic > 0 {
			return fmt.Errorf("%s %s", where, t.Lang.Panicked)
		}
		if n.Open || n.Dropped {
			return fmt.Errorf("%s never ended", where)
		}
		return nil
	case "rounds":
		if t.Check.Late && n.Open {
			return fmt.Errorf("%s was still running when the time limit stopped the test, so how many rounds it would have had isn't known", where)
		}
		var had []int
		for _, l := range t.Loops {
			if l.Fn == n.Fn && l.Line == e.Line {
				had = append(had, len(t.rounds(e.Call, l, n.From, n.To+1)))
			}
		}
		if len(slices.Compact(slices.Clone(had))) > 1 {
			return fmt.Errorf("line %d of %s has %d loops, with %s rounds. Say it with calls or values", e.Line, where, len(had), strings.Trim(fmt.Sprint(had), "[]"))
		} else if had != nil {
			return want(strconv.Itoa(had[0]))
		}
		for _, n := range t.Check.Notes { // such as rounds that aren't recorded
			if strings.Contains(n, fmt.Sprintf("loop at %s:%d ", f.File, e.Line)) {
				return errors.New(n)
			}
		}
		return fmt.Errorf("%s has no loop at line %d", where, e.Line)
	case "calls":
		known := false
		for _, x := range t.Fns {
			known = known || t.fname(x) == e.Fn
		}
		if !known {
			return fmt.Errorf("no function %q in this module, use the names from outline", e.Fn)
		}
		if slices.Contains(t.Unknown, e.Fn) {
			return fmt.Errorf("some calls of %s were left out of the recording without a count, so how often it was called isn't known", e.Fn)
		}
		is := func(fn int) bool { return t.fname(t.Fns[fn]) == e.Fn }
		c := t.tally(e.Call, is)
		if err := t.settled(e.Call, c, e.Fn); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if err := want(strconv.Itoa(c.n)); err != nil {
			return fmt.Errorf("%w%s", err, t.listed(e.Call, c))
		}
		return nil
	}
	e.Check = ""
	if e.Name == "" || e.Value == "" {
		return fmt.Errorf(`evidence needs a name and a value. An empty text is "\"\""`)
	}
	var got []string
	var unclear error // which one is meant
	see := func(v string, err error) {
		if err == nil {
			got = append(got, v)
		} else if err != errNoField {
			unclear = err
		}
	}
	switch {
	case e.Name == "return" || strings.HasPrefix(e.Name, "return.") || strings.HasPrefix(e.Name, "return["):
		nm, k := e.Name, 0
		if m := regexp.MustCompile(`^return\.(\d+)`).FindStringSubmatch(nm); m != nil {
			k, _ = strconv.Atoi(m[1])
			nm = nm[len(m[0]):]
		} else {
			if len(n.Out) > 1 {
				return fmt.Errorf("%s has %d results, use return.0 to return.%d", where, len(n.Out), len(n.Out)-1)
			}
			nm = nm[len("return"):]
		}
		if k < len(n.Out) {
			see(fieldOf(tidy(n.Out[k]), nm))
		}
		if n.Panic > 0 {
			return fmt.Errorf("%s %s, so it returned nothing", where, t.Lang.Panicked)
		}
	case n.Threw != "" && (e.Name == "threw" || strings.HasPrefix(e.Name, "threw.")):
		see(fieldOf(tidy(n.Threw), e.Name[len("threw"):]))
	case strings.HasPrefix(e.Name, "after "):
		see(withinOf(f.Params, n.Post, e.Name[6:]))
	default:
		if e.Line > 0 {
			if err := inside(); err != nil {
				return err
			}
		}
		if e.Round > 0 && t.loopOf(e.Call, e.Line) < 0 {
			return fmt.Errorf("line %d isn't in a loop, so it has no round %d", e.Line, e.Round)
		}
		if (e.Line == 0 || e.Line == f.Line) && e.Round == 0 {
			see(withinOf(f.Params, n.In, e.Name))
		}
		if e.Line > 0 {
			for _, v := range n.Vals {
				if v.Line == e.Line {
					if e.Round == 0 || t.roundOf(e.Call, e.Line, v.Q) == e.Round {
						see(withinOf(v.N, v.V, e.Name))
					}
				}
			}
		}
	}
	if unclear != nil {
		return fmt.Errorf("%s in %s: %w", e.Name, where, unclear)
	}
	if len(got) == 0 {
		var lines []string
		seen := map[int]bool{}
		for _, v := range n.Vals {
			if _, ok := within(v.N, v.V, e.Name); ok && !seen[v.Line] {
				seen[v.Line] = true
				lines = append(lines, strconv.Itoa(v.Line))
			}
		}
		hint := ""
		if lines != nil {
			hint = ", but it was at line " + strings.Join(lines, ", ")
		} else if _, ok := within(f.Params, n.In, e.Name); ok {
			hint = ", but it is an argument: leave out line"
		}
		return fmt.Errorf("%s: %s wasn't recorded there%s", where, e.Name, hint)
	}
	w := norm(string(e.Value))
	for _, g := range got {
		if norm(g) == w || equal(g, w, false) {
			e.Value = text(g)
			e.many = slices.ContainsFunc(got, func(o string) bool { return !equal(o, g, false) })
			return nil
		}
	}
	return otherValue{fmt.Errorf("%s: %s was %s, not %s", where, e.Name, cut(strings.Join(got, ", then "), 200), cut(string(e.Value), 80))}
}

// otherValue is evidence that names a value which isn't there.
type otherValue struct{ error }

var hole = regexp.MustCompile(`\{([^{}]+)\}`)
var number = regexp.MustCompile(`(?:^|[^\pL\pN_])(\d+(?:[.,]\d+)*)(\pL*)`)

// numbers finds those in a text or in source. 10k is 10000, not 10.
func numbers(s string) map[string]bool {
	m := map[string]bool{}
	for _, x := range number.FindAllStringSubmatch(s, -1) {
		n := x[1]
		switch x[2] {
		case "k", "K":
			n += "000"
		case "m", "M":
			n += "000000"
		}
		m[n] = true
	}
	return m
}

func (t *Trace) checkNote(n *Note, summary bool) error {
	n.Text = strings.TrimSpace(n.Text)
	if n.Text == "" {
		return fmt.Errorf("the text is empty")
	}
	if summary {
		n.Kind = "fact"
	} else {
		if n.Kind != "fact" && n.Kind != "why" && n.Kind != "risk" {
			return fmt.Errorf("kind must be fact, why or risk, not %q", n.Kind)
		}
		if n.Call < 0 || n.Call >= len(t.Nodes) {
			return fmt.Errorf("there is no call %d", n.Call)
		}
		if f := t.Fns[t.Nodes[n.Call].Fn]; n.Line != 0 {
			if n.Line < f.Line || n.Line > f.End {
				return fmt.Errorf("line %d isn't in call %d, which spans lines %d to %d", n.Line, n.Call, f.Line, f.End)
			}
			switch t.status(n.Call, n.Line, t.Nodes[n.Call].From, t.Nodes[n.Call].To+1) {
			case "no":
				return fmt.Errorf("line %d didn't run in call %d, put the note on a line that did", n.Line, n.Call)
			case "lit":
				return fmt.Errorf("line %d belongs to an inner function, put the note on its own call", n.Line)
			case "unknown":
				return fmt.Errorf("line %d may have run or not in call %d: %s. Put the note on a line that did", n.Line, n.Call, t.unsure(n.Call, n.Line))
			}
		}
	}
	limit := 320
	if summary {
		limit = 500
	}
	if l := len([]rune(n.Text)); l > limit {
		return fmt.Errorf("%d characters, the limit is %d", l, limit)
	}
	if n.Kind == "fact" && len(n.Evidence) == 0 {
		return fmt.Errorf("a fact needs evidence")
	}
	ok, src := map[string]bool{}, ""
	if !summary {
		src = strings.Join(t.source(t.Fns[t.Nodes[n.Call].Fn]), "\n")
	}
	for i := range n.Evidence {
		e := &n.Evidence[i]
		if err := t.prove(e); err != nil {
			return fmt.Errorf("evidence %d: %w", i+1, err)
		}
		for x := range numbers(string(e.Value)) {
			ok[x] = true
		}
		if summary {
			src += strings.Join(t.source(t.Fns[t.Nodes[e.Call].Fn]), "\n")
		}
	}
	for _, m := range hole.FindAllStringSubmatch(n.Text, -1) {
		found := false
		for _, e := range n.Evidence {
			found = found || e.As == m[1] || e.As == "" && e.Name == m[1]
		}
		if !found {
			return fmt.Errorf("{%s} has no evidence with that name", m[1])
		}
	}
	if n.Kind == "fact" {
		inSrc := numbers(src)
		for x := range numbers(hole.ReplaceAllString(n.Text, "")) {
			if !ok[x] && !inSrc[x] {
				return fmt.Errorf("the number %s is in neither the evidence nor the source", x)
			}
		}
	}
	h := sha256.Sum256([]byte(fmt.Sprint(n.Call, n.Line, n.Kind, n.Text)))
	n.ID = fmt.Sprintf("n%x", h[:3])
	return nil
}

// checkStep checks a step's code and values. Its text explains code, so it needs evidence only for values.
func (t *Trace) checkStep(s *Step) error {
	s.Title, s.Text, s.Why = strings.TrimSpace(s.Title), strings.TrimSpace(s.Text), strings.TrimSpace(s.Why)
	for _, x := range []struct {
		name, text string
		min, max   int
	}{{"title", s.Title, 1, 60}, {"text", s.Text, 1, 1200}, {"why", s.Why, 0, 600}} {
		if l := len([]rune(x.text)); l < x.min || l > x.max {
			return fmt.Errorf("the %s has %d characters, it must have %d to %d", x.name, l, x.min, x.max)
		}
	}
	if len(s.Show) == 0 {
		return fmt.Errorf("it shows no code")
	}
	src, lines, texts := "", 0, s.Text
	for _, x := range s.texts() {
		*x = strings.TrimSpace(*x)
		texts += "\n" + *x
	}
	for i, w := range s.Show {
		if l := len([]rune(w.Text)); l > 800 {
			return fmt.Errorf("the text of show %d has %d characters, it must have at most 800", i+1, l)
		}
		t, err := t.in(w.In)
		if err != nil {
			return err
		}
		if w.Call < 0 || w.Call >= len(t.Nodes) {
			return fmt.Errorf("there is no call %d", w.Call)
		}
		f := t.Fns[t.Nodes[w.Call].Fn]
		if w.From < f.Line || w.To > f.End || w.From > w.To {
			return fmt.Errorf("lines %d to %d aren't in call %d (%s), which spans lines %d to %d", w.From, w.To, w.Call, t.name(w.Call), f.Line, f.End)
		}
		for _, m := range w.Mark {
			if m < w.From || m > w.To {
				return fmt.Errorf("marked line %d isn't among the lines %d to %d", m, w.From, w.To)
			}
		}
		lines += w.To - w.From + 1
		src += strings.Join(t.source(f), "\n") + "\n"
	}
	if lines > 50 {
		return fmt.Errorf("it shows %d lines, the limit is 50: show only what the text talks about", lines)
	}
	for i := range s.Evidence {
		if err := t.prove(&s.Evidence[i]); err != nil {
			return fmt.Errorf("evidence %d: %w", i+1, err)
		}
	}
	return grounded(texts, s.Why, s.Evidence, src)
}

// with is a run that knows the one with the fix, if there is one.
func (t *Trace) with(after []*Trace) *Trace {
	c := *t
	if len(after) > 0 {
		c.after = after[0]
	}
	return &c
}

var nothing = regexp.MustCompile(`^[\s{}()\[\],;]*$`)

// blank tells which marked lines of a step have nothing to see.
func (t *Trace) blank(s Step) (out []string) {
	for _, w := range s.Show {
		r, err := t.in(w.In)
		if err != nil || w.Call < 0 || w.Call >= len(r.Nodes) {
			continue
		}
		lines := strings.Split(r.Files[r.Fns[r.Nodes[w.Call].Fn].File], "\n")
		for _, m := range w.Mark {
			if m < 1 || m > len(lines) || !nothing.MatchString(lines[m-1]) {
				continue
			}
			is := "is empty"
			if x := strings.TrimSpace(lines[m-1]); x != "" {
				is = "is only " + x
			}
			out = append(out, fmt.Sprintf("marked line %d of call %d %s. Mark the line that the text is about", m, w.Call, is))
		}
	}
	return
}

// grounded checks that every {name} has a value, and that a number in the text comes from the evidence or the source.
func grounded(text, why string, evs []Ev, src string) error {
	ok := map[string]bool{}
	for _, e := range evs {
		for x := range numbers(string(e.Value)) {
			ok[x] = true
		}
	}
	for _, m := range hole.FindAllStringSubmatch(text+why, -1) {
		if !slices.ContainsFunc(evs, func(e Ev) bool { return e.As == m[1] || e.As == "" && e.Name == m[1] }) {
			return fmt.Errorf("{%s} has no evidence with that name", m[1])
		}
	}
	inSrc := numbers(src)
	for x := range numbers(hole.ReplaceAllString(text, "")) {
		if !ok[x] && !inSrc[x] {
			return fmt.Errorf("the number %s is in neither the evidence nor the source", x)
		}
	}
	return nil
}

func annotate(args []string) {
	drop, clear := "", false
	t, path, rest := open("annotate", args, func(f *flag.FlagSet) {
		f.StringVar(&drop, "drop", "", "remove notes with these IDs, separated by commas")
		f.BoolVar(&clear, "clear", false, "remove all notes first")
	})
	if strings.Contains(path, "#") {
		die("this is a part of a file with several runs. A finding gets its story with codetrace review add, and a branch its words with codetrace changes annotate")
	}
	added, bad, hide := 0, 0, false
	if clear {
		t.Notes = Notes{Functions: map[string]string{}}
	}
	for _, d := range strings.Split(drop, ",") {
		if d == "" {
			continue
		}
		k := t.Notes.List[:0]
		for _, n := range t.Notes.List {
			if n.ID != d {
				k = append(k, n)
			}
		}
		if len(k) == len(t.Notes.List) {
			fmt.Println("no note", d)
			bad++
		}
		t.Notes.List = k
	}
	if len(rest) == 0 && drop == "" && !clear {
		die("which file? codetrace annotate notes.json. The format is in codetrace guide notes")
	}
	for _, p := range rest {
		var b []byte
		var err error
		if p == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(p)
		}
		must(err)
		n, no, h := t.addNotes(p, b)
		added, bad, hide = added+n, bad+no, hide || h
	}
	t.save(path)
	t.toCache(hide)
	fmt.Printf("%d added, %d rejected\n", added, bad)
	if bad > 0 {
		os.Exit(1)
	}
}

// addNotes takes those notes of a file that hold, and says why not of the others. hide tells whether it says what to hide.
func (t *Trace) addNotes(p string, b []byte) (added, bad int, hide bool) {
	return t.takeNotes(p, b, func(f string, a ...any) { fmt.Printf(f+"\n", a...) })
}

func (t *Trace) takeNotes(p string, b []byte, say func(string, ...any)) (added, bad int, hide bool) {
	var in struct {
		Summary   *Note `json:"summary"`
		Functions []struct {
			Fn   string `json:"fn"`
			Text string `json:"text"`
		} `json:"functions"`
		Notes []Note    `json:"notes"`
		Hide  *[]string `json:"hide"`
		Story *[]Step   `json:"story"`
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		die("%s: %v. The format is in codetrace guide notes", p, err)
	}
	reject := func(what string, err error) {
		bad++
		say("rejected %s: %v", what, err)
	}
	if in.Summary != nil {
		if err := t.checkNote(in.Summary, true); err != nil {
			reject("summary", err)
		} else {
			t.Notes.Summary = in.Summary
			added++
		}
	}
	for _, f := range in.Functions {
		var fn *Fn
		for i := range t.Fns {
			if t.fname(t.Fns[i]) == f.Fn {
				fn = &t.Fns[i]
			}
		}
		err := error(nil)
		switch {
		case fn == nil:
			err = fmt.Errorf("no such function, use the names from outline")
		case len([]rune(f.Text)) > 320 || strings.TrimSpace(f.Text) == "":
			err = fmt.Errorf("the text must have 1 to 320 characters")
		default:
			src := numbers(strings.Join(t.source(*fn), "\n"))
			for x := range numbers(f.Text) {
				if !src[x] {
					err = fmt.Errorf("the number %s isn't in its source. Values from this run belong in a fact", x)
				}
			}
		}
		if err != nil {
			reject("functions, "+f.Fn, err)
			continue
		}
		t.Notes.Functions[f.Fn] = strings.TrimSpace(f.Text)
		added++
	}
	if in.Hide != nil {
		hide, t.Notes.Hide = true, nil
		for _, h := range *in.Hide {
			one, known, main := &Trace{Notes: Notes{Hide: []string{h}}}, false, false
			for _, n := range t.Nodes {
				if one.hides(t.fname(t.Fns[n.Fn])) {
					known, main = true, main || n.Main
				}
			}
			if !known {
				reject("hide, "+h, fmt.Errorf("no such function was called, use the names from outline, or pkg.*"))
			} else if main {
				reject("hide, "+h, fmt.Errorf("it is the call the page is about"))
			} else {
				t.Notes.Hide = append(t.Notes.Hide, h)
				added++
			}
		}
	}
	if in.Story != nil { // whole or not at all: a story with a gap doesn't hold together
		was := bad
		for i := range *in.Story {
			if err := t.checkStep(&(*in.Story)[i]); err != nil {
				reject(fmt.Sprintf("story[%d], %q", i, (*in.Story)[i].Title), err)
			}
		}
		if bad == was {
			t.Notes.Story = *in.Story
			added += len(*in.Story)
			for i, s := range t.Notes.Story {
				for _, w := range t.blank(s) {
					say("warning: story[%d], %q: %s", i, s.Title, w)
				}
			}
		} else {
			say("the story wasn't changed, all of its steps must hold")
		}
	}
	for i := range in.Notes {
		n := in.Notes[i]
		if err := t.checkNote(&n, false); err != nil {
			reject(fmt.Sprintf("notes[%d], %s at call %d line %d", i, n.Kind, n.Call, n.Line), err)
			continue
		}
		k := t.Notes.List[:0]
		for _, o := range t.Notes.List {
			if o.Call != n.Call || o.Line != n.Line || o.Kind != n.Kind {
				k = append(k, o)
			}
		}
		t.Notes.List = append(k, n)
		added++
	}
	sort.SliceStable(t.Notes.List, func(a, b int) bool {
		x, y := t.Notes.List[a], t.Notes.List[b]
		return x.Call < y.Call || x.Call == y.Call && x.Line < y.Line
	})
	return
}

func fill(n Note) string {
	b, at := strings.Builder{}, 0
	for _, m := range hole.FindAllStringSubmatchIndex(n.Text, -1) {
		b.WriteString(n.Text[at:m[0]])
		at = m[1]
		v, k := n.Text[m[0]:m[1]], n.Text[m[2]:m[3]]
		for _, e := range n.Evidence {
			if e.As == k || e.As == "" && e.Name == k {
				if v = norm(string(e.Value)); v == "" && !strings.HasSuffix(b.String(), `"`) { // or the author has quotes there
					v = `""`
				}
				break
			}
		}
		b.WriteString(v)
	}
	return b.String() + n.Text[at:]
}

func listNotes(args []string) {
	t, _, _ := open("notes", args, nil)
	if s := t.Notes.Summary; s != nil {
		fmt.Printf("summary: %s\n", oneLine(fill(*s)))
	}
	var ks []string
	for k := range t.Notes.Functions {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		fmt.Printf("%s: %s\n", k, oneLine(t.Notes.Functions[k]))
	}
	if len(t.Notes.Hide) > 0 {
		fmt.Printf("hidden: %s\n", strings.Join(t.Notes.Hide, ", "))
	}
	for i, s := range t.Notes.Story {
		fmt.Printf("story %d, %s: %s\n", i+1, s.Title, oneLine(fill(Note{Text: s.Text, Evidence: s.Evidence})))
		for _, w := range s.Show {
			if w.Text != "" {
				fmt.Printf("  at #%d, lines %d to %d: %s\n", w.Call, w.From, w.To, oneLine(fill(Note{Text: w.Text, Evidence: s.Evidence})))
			}
		}
	}
	for _, n := range t.Notes.List {
		fmt.Printf("%s  #%d %s line %d  %s: %s\n", n.ID, n.Call, t.name(n.Call), n.Line, n.Kind, oneLine(fill(n)))
	}
}
