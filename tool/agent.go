package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

//go:embed guide.md
var guide string

type Notes struct {
	Summary   *Note             `json:"summary,omitempty"`
	Functions map[string]string `json:"functions"`
	List      []Note            `json:"list"`
	Hide      []string          `json:"hide,omitempty"` // functions the page leaves out at first, or pkg.*
	Story     []Step            `json:"story,omitempty"`
}

// Step is one page of the story: what to understand, and the lines that show it.
type Step struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	Why      string `json:"why,omitempty"` // shown as interpretation
	Evidence []Ev   `json:"evidence,omitempty"`
	Show     []Show `json:"show"`
}
type Show struct {
	Call int   `json:"call"`
	From int   `json:"from"`
	To   int   `json:"to"`
	Mark []int `json:"mark,omitempty"`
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
	As    string `json:"as,omitempty"`
	Check string `json:"check,omitempty"`
	Call  int    `json:"call"`
	Line  int    `json:"line,omitempty"`
	Name  string `json:"name,omitempty"`
	Value text   `json:"value,omitempty"`
	Fn    string `json:"fn,omitempty"`
	Round int    `json:"round,omitempty"`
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
	b, err := os.ReadFile(*path)
	if err != nil {
		die("%v. Record one first: codetrace record -run TestName", err)
	}
	t := &Trace{}
	if err := json.Unmarshal(b, t); err != nil || t.Version != 2 {
		die("%s isn't a trace from this version. Record it again.", *path)
	}
	return t, *path, rest
}

// ---- names and values

func last(p string) string            { return p[strings.LastIndexByte(p, '/')+1:] }
func (t *Trace) fname(f Fn) string    { return last(f.Pkg) + "." + f.Name }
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
var typeName = regexp.MustCompile(`\b\w+\.\w+\{`)
var opaque = regexp.MustCompile(`\w+: \{…\}(, )?`)

// tidy drops type names and pointers, as the viewer does.
func tidy(s string) string {
	var b strings.Builder
	at := 0
	clean := func(x string) string {
		x = strings.ReplaceAll(x, "&", "")
		x = typeName.ReplaceAllString(x, "{")
		return opaque.ReplaceAllString(x, "")
	}
	for _, m := range quoted.FindAllStringIndex(s, -1) {
		b.WriteString(clean(s[at:m[0]]))
		b.WriteString(s[m[0]:m[1]])
		at = m[1]
	}
	b.WriteString(clean(s[at:]))
	r := b.String()
	if strings.HasPrefix(r, "error(") {
		r = strings.TrimSuffix(strings.TrimPrefix(r, "error("), ")")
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

func split(s string) (out []string) {
	d, a, q := 0, 0, false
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
		case ',':
			if d == 0 && i+1 < len(s) && s[i+1] == ' ' {
				out = append(out, s[a:i])
				a = i + 2
			}
		}
	}
	return append(out, s[a:])
}

var keyed = regexp.MustCompile(`(?s)^("(?:[^"\\]|\\.)*"|[\w-]+): (.*)$`)
var step = regexp.MustCompile(`^(?:\.(\w+)|\[("(?:[^"\\]|\\.)*"|\d+)\])`)

// field follows .Name, [0] and ["key"] into a tidied value.
func field(v, path string) (string, bool) {
	for path != "" {
		m := step.FindStringSubmatch(path)
		if m == nil {
			return "", false
		}
		path = path[len(m[0]):]
		v = strings.TrimPrefix(v, "map")
		if len(v) < 2 {
			return "", false
		}
		parts := split(v[1 : len(v)-1])
		if i, err := strconv.Atoi(m[2]); err == nil && v[0] == '[' {
			if i >= len(parts) {
				return "", false
			}
			v = parts[i]
			continue
		}
		want, ok := m[1]+m[2], false
		for _, p := range parts {
			if k := keyed.FindStringSubmatch(p); k != nil && k[1] == want {
				v, ok = k[2], true
				break
			}
		}
		if !ok || v == "" {
			return "", false
		}
	}
	return v, true
}

// within looks a name up among recorded names, following fields when the exact name isn't there.
func within(names, vals []string, name string) (string, bool) {
	best, res := -1, ""
	for i, n := range names {
		if i < len(vals) && n != "" && strings.HasPrefix(name, n) && len(n) > best {
			if v, ok := field(tidy(vals[i]), name[len(n):]); ok {
				best, res = len(n), v
			}
		}
	}
	return res, best >= 0
}

// ---- what ran

func before(a, b [2]int) bool { return a[0] < b[0] || a[0] == b[0] && a[1] < b[1] }

// status says whether a line of call i ran between two events: yes, no, or lit for the code of an inner function.
func (t *Trace) status(i, line, lo, hi int) string {
	n := &t.Nodes[i]
	f := t.Fns[n.Fn]
	src := strings.Split(t.Files[f.File], "\n")[line-1]
	at, best := [2]int{line, len(src) - len(strings.TrimLeft(src, "\t")) + 1}, -1
	for k, s := range t.Segs {
		if t.Fns[s.Fn].File == f.File && !before(at, s.A) && before(at, s.B) && (best < 0 || !before(s.A, t.Segs[best].A)) {
			best = k
		}
	}
	if line == f.Line || line == f.End || best < 0 {
		return "yes"
	}
	if g := t.Fns[t.Segs[best].Fn]; t.Segs[best].Fn != n.Fn {
		if g.Line >= f.Line && g.End <= f.End {
			return "lit"
		}
		return "yes"
	}
	if n.Panic > 0 && line > n.Panic {
		return "no"
	}
	if n.Panic == 0 {
		for _, k := range t.kids(i) {
			if c := t.Nodes[k]; c.Panic > 0 && !c.Go && c.Line < line && c.At >= lo && c.At < hi {
				return "no"
			}
		}
	}
	for _, s := range n.Segs {
		if s[0] == best && s[1] >= lo && s[1] < hi {
			return "yes"
		}
	}
	return "no"
}

func (t *Trace) rounds(i int, l Loop, lo, hi int) (h []int) {
	for _, s := range t.Nodes[i].Segs {
		if s[0] == l.Seg && s[1] >= lo && s[1] < hi {
			h = append(h, s[1])
		}
	}
	return
}

// roundOf returns the round of the innermost loop around a line in which event q happened.
func (t *Trace) roundOf(i, line, q int) int {
	n, best := t.Nodes[i], -1
	for k, l := range t.Loops {
		if l.Fn == n.Fn && line >= l.Line && line <= l.End && (best < 0 || l.Line > t.Loops[best].Line) {
			best = k
		}
	}
	if best < 0 {
		return 0
	}
	r := 0
	for _, h := range t.rounds(i, t.Loops[best], n.From, n.To+1) {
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
	recv := strings.Contains(f.Name, ".") && !f.Lit && len(n.In) > 1
	var a []string
	for j, v := range n.In {
		if x := tidy(v); !dull(x) && !(recv && j == 0) && j < len(f.Params) {
			a = append(a, f.Params[j]+"="+cut(x, max))
		}
	}
	return strings.Join(a, ", ")
}
func (t *Trace) result(i, max int) string {
	n := t.Nodes[i]
	if n.Panic > 0 {
		return " PANICKED"
	}
	var a []string
	for _, v := range n.Out {
		a = append(a, cut(tidy(v), max))
	}
	if a == nil {
		return ""
	}
	return " -> " + strings.Join(a, ", ")
}
func (t *Trace) sig(i int) string {
	n := t.Nodes[i]
	seen, b := map[int]bool{}, fmt.Sprint(n.Fn, n.Panic > 0)
	for _, s := range n.Segs {
		if !seen[s[0]] {
			seen[s[0]] = true
			b += fmt.Sprint(",", s[0])
		}
	}
	for _, k := range t.kids(i) {
		b += "(" + t.sig(k) + ")"
	}
	return b
}

func outline(args []string) {
	all := false
	t, _, _ := open("outline", args, func(f *flag.FlagSet) {
		f.BoolVar(&all, "all", false, "with a focus: also the calls outside it, and always: what hidden calls called")
	})
	fmt.Printf("%s: %d calls. ", t.Title, len(t.Nodes))
	if len(t.Check.Mismatches) == 0 {
		fmt.Printf("The recording is complete.\n")
	} else {
		fmt.Printf("WARNING, %d counts differ from Go's coverage: %s\n", len(t.Check.Mismatches), strings.Join(few(t.Check.Mismatches), "; "))
	}
	fmt.Print("Marks: [explain] needs a function note, [done] has one, [small] is trivial, [hidden] is left out of the page, [=N] took the same path as call N.\n\n")
	first, mark := map[string]int{}, map[string]bool{}
	var walk func(i, d int)
	group := func(k []int, d int) {
		for a := 0; a < len(k); {
			b := a + 1
			for b < len(k) && t.sig(k[b]) == t.sig(k[a]) && t.Nodes[k[b]].Line == t.Nodes[k[a]].Line {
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
		s, nm, m := t.sig(i), t.name(i), ""
		k := t.kids(i)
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
			g = " (background goroutine, meanwhile)"
		} else if n.Go {
			g = " (goroutine)"
		} else if f.Defer {
			g = " (deferred)"
		} else if n.Via != "" {
			g = " (via " + last(n.Via) + ")"
		}
		if t.hides(nm) {
			m += " [hidden]"
		}
		fmt.Printf("%s#%d %s(%s)%s%s%s\n", strings.Repeat("  ", d), i, nm, t.args(i, 50), t.result(i, 60), g, m)
		if t.hides(nm) && !all {
			return
		}
		group(k, d+1)
	}
	roots := t.kids(-1)
	for _, r := range roots {
		if t.Nodes[r].Main && !all {
			fmt.Printf("Only the focus is listed. The %d other calls that nothing recorded made: outline -all.\n\n", len(roots)-1)
			roots = []int{r}
			break
		}
	}
	group(roots, 0)
}

func show(args []string) {
	round := 0
	t, _, ids := open("show", args, func(f *flag.FlagSet) { f.IntVar(&round, "round", 0, "for long loops: show this round") })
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
		t.print(i, round)
	}
}

func (t *Trace) print(i, pick int) {
	n := t.Nodes[i]
	f := t.Fns[n.Fn]
	raw := strings.Split(t.Files[f.File], "\n")
	fmt.Printf("#%d %s  %s:%d", i, t.name(i), f.File, f.Line)
	if n.Up >= 0 {
		fmt.Printf("  called by #%d %s at line %d", n.Up, t.name(n.Up), n.Line)
	}
	fmt.Println()
	if x := t.Notes.Functions[t.name(i)]; x != "" {
		fmt.Println("note:", x)
	}
	for j, v := range n.In {
		if j < len(f.Params) && !dull(tidy(v)) {
			fmt.Printf("  %s = %s\n", f.Params[j], cut(tidy(v), 600))
		}
	}
	kids, used := t.kids(i), map[int]bool{}
	vals := func(line, lo, hi int) string {
		m, order := map[string]string{}, []string{}
		for _, v := range n.Vals {
			if v.Line == line && v.Q >= lo && v.Q < hi {
				for k, x := range v.N {
					if _, ok := m[x]; !ok {
						order = append(order, x)
					}
					m[x] = tidy(v.V[k])
				}
			}
		}
		var a []string
		for _, k := range order {
			if !dull(m[k]) {
				a = append(a, k+" = "+cut(m[k], 300))
			}
		}
		return strings.Join(a, "; ")
	}
	base := len(raw[f.Line-1]) - len(strings.TrimLeft(raw[f.Line-1], "\t"))
	line := func(l int, tail string) {
		s := raw[l-1]
		tabs := len(s) - len(strings.TrimLeft(s, "\t"))
		if tail != "" {
			tail = "    // " + tail
		}
		fmt.Printf("%5d  %s%s%s\n", l, strings.Repeat("  ", max(0, tabs-base)), strings.TrimLeft(s, "\t"), tail)
	}
	calls := func(l, lo, hi int) bool {
		var at []int
		for _, k := range kids {
			if c := t.Nodes[k]; c.Line == l && c.At >= lo && c.At < hi {
				at = append(at, k)
				used[k] = true
			}
		}
		for x, k := range at {
			if len(at) > 6 && x == 3 {
				fmt.Printf("         ... %d more calls\n", len(at)-4)
			}
			if len(at) > 6 && x >= 3 && x < len(at)-1 {
				continue
			}
			fmt.Printf("         => #%d %s(%s)%s\n", k, t.name(k), t.args(k, 60), t.result(k, 80))
		}
		return len(at) > 0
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
				w := "didn't run"
				if st == "lit" {
					w = "belongs to an inner function"
				}
				if l == e {
					fmt.Printf("         [line %d %s]\n", l, w)
				} else {
					fmt.Printf("         [lines %d-%d %s]\n", l, e, strings.Replace(w, "belongs", "belong", 1))
				}
				l = e
				continue
			}
			loop := -1
			for k, x := range t.Loops {
				if x.Fn == n.Fn && x.Line == l && x.End > l {
					loop = k
				}
			}
			if loop >= 0 {
				x := t.Loops[loop]
				for j := l; j <= x.Body; j++ {
					line(j, "")
				}
				calls(l, lo, hi)
				hits := t.rounds(i, x, lo, hi)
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
					fmt.Printf("       -- round %d of %d: %s\n", r+1, len(hits), vals(l, h, end))
					body(x.Body+1, x.End-1, h, end)
				}
				line(x.End, "")
				l = x.End
				continue
			}
			if l == f.Line {
				line(l, "")
				calls(l, lo, hi)
				continue
			}
			v := vals(l, lo, hi)
			has := false
			for _, k := range kids {
				if c := t.Nodes[k]; c.Line == l && c.At >= lo && c.At < hi {
					has = true
				}
			}
			if !has {
				line(l, v)
				continue
			}
			line(l, "")
			calls(l, lo, hi)
			if v != "" {
				fmt.Println("         then", v)
			}
		}
	}
	body(f.Line, f.End, n.From, n.To+1)
	for _, k := range kids {
		if !used[k] {
			fmt.Printf("         => #%d %s(%s)%s\n", k, t.name(k), t.args(k, 60), t.result(k, 80))
		}
	}
	if n.Panic > 0 {
		fmt.Printf("  panicked at line %d\n", n.Panic)
	}
	for j, v := range n.Out {
		nm := "return"
		if len(n.Out) > 1 {
			nm = fmt.Sprintf("return.%d", j)
		}
		fmt.Printf("  %s = %s\n", nm, cut(tidy(v), 600))
	}
	for j, v := range n.Post {
		if j < len(f.Params) && j < len(n.In) && tidy(v) != tidy(n.In[j]) {
			fmt.Printf("  after %s = %s\n", f.Params[j], cut(tidy(v), 600))
		}
	}
	for _, x := range t.Notes.List {
		if x.Call == i {
			fmt.Printf("  %s %s line %d: %s\n", x.ID, x.Kind, x.Line, x.Text)
		}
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

// prove checks one piece of evidence against the recording and fills in the recorded value.
func (t *Trace) prove(e *Ev) error {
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
		if e.Value != "" && norm(string(e.Value)) != got {
			return fmt.Errorf("%s: recorded %s, not %s", where, got, e.Value)
		}
		e.Value = text(got)
		return nil
	}
	switch e.Check {
	case "ran", "not_run":
		if err := inside(); err != nil {
			return err
		}
		st := t.status(e.Call, e.Line, n.From, n.To+1)
		if st == "lit" {
			return fmt.Errorf("line %d belongs to an inner function, check its own call instead", e.Line)
		}
		if (st == "yes") != (e.Check == "ran") {
			return fmt.Errorf("line %d of %s: ran = %s", e.Line, where, st)
		}
		return nil
	case "panicked":
		if n.Panic == 0 {
			return fmt.Errorf("%s didn't panic", where)
		}
		e.Line = n.Panic
		return nil
	case "rounds":
		for _, l := range t.Loops {
			if l.Fn == n.Fn && l.Line == e.Line {
				return want(strconv.Itoa(len(t.rounds(e.Call, l, n.From, n.To+1))))
			}
		}
		return fmt.Errorf("%s has no loop at line %d", where, e.Line)
	case "calls":
		c, known := 0, false
		for _, x := range t.Fns {
			known = known || t.fname(x) == e.Fn
		}
		if !known {
			return fmt.Errorf("no function %q in this module, use the names from outline", e.Fn)
		}
		for j := range t.Nodes {
			if t.name(j) != e.Fn {
				continue
			}
			for u := t.Nodes[j].Up; u >= 0; u = t.Nodes[u].Up {
				if u == e.Call {
					c++
					break
				}
			}
		}
		return want(strconv.Itoa(c))
	case "", "value":
		e.Check = ""
	default:
		return fmt.Errorf("unknown check %q", e.Check)
	}
	if e.Name == "" || e.Value == "" {
		return fmt.Errorf("evidence needs a name and a value")
	}
	var got []string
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
			if v, ok := field(tidy(n.Out[k]), nm); ok {
				got = append(got, v)
			}
		}
		if n.Panic > 0 {
			return fmt.Errorf("%s panicked, so it returned nothing", where)
		}
	case strings.HasPrefix(e.Name, "after "):
		if v, ok := within(f.Params, n.Post, e.Name[6:]); ok {
			got = append(got, v)
		}
	default:
		if e.Line > 0 {
			if err := inside(); err != nil {
				return err
			}
		}
		if e.Line == 0 || e.Line == f.Line {
			if v, ok := within(f.Params, n.In, e.Name); ok {
				got = append(got, v)
			}
		}
		if e.Line > 0 {
			for _, v := range n.Vals {
				if v.Line == e.Line {
					if x, ok := within(v.N, v.V, e.Name); ok && (e.Round == 0 || t.roundOf(e.Call, e.Line, v.Q) == e.Round) {
						got = append(got, x)
					}
				}
			}
		}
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
		if norm(g) == w {
			e.Value = text(g)
			return nil
		}
	}
	return fmt.Errorf("%s: %s was %s, not %s", where, e.Name, cut(strings.Join(got, ", then "), 200), cut(string(e.Value), 80))
}

var hole = regexp.MustCompile(`\{([^{}]+)\}`)
var number = regexp.MustCompile(`\b\d+(?:[.,]\d+)*\b`)

func numbers(s string) map[string]bool {
	m := map[string]bool{}
	for _, x := range number.FindAllString(s, -1) {
		m[x] = true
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
			if st := t.status(n.Call, n.Line, t.Nodes[n.Call].From, t.Nodes[n.Call].To+1); st != "yes" {
				return fmt.Errorf("line %d didn't run in call %d, put the note on a line that did", n.Line, n.Call)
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
	}{{"title", s.Title, 1, 60}, {"text", s.Text, 1, 700}, {"why", s.Why, 0, 400}} {
		if l := len([]rune(x.text)); l < x.min || l > x.max {
			return fmt.Errorf("the %s has %d characters, it must have %d to %d", x.name, l, x.min, x.max)
		}
	}
	if len(s.Show) == 0 {
		return fmt.Errorf("it shows no code")
	}
	ok, src, lines := map[string]bool{}, "", 0
	for _, w := range s.Show {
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
		for x := range numbers(string(s.Evidence[i].Value)) {
			ok[x] = true
		}
	}
	for _, m := range hole.FindAllStringSubmatch(s.Text+s.Why, -1) {
		if !slices.ContainsFunc(s.Evidence, func(e Ev) bool { return e.As == m[1] || e.As == "" && e.Name == m[1] }) {
			return fmt.Errorf("{%s} has no evidence with that name", m[1])
		}
	}
	inSrc := numbers(src)
	for x := range numbers(hole.ReplaceAllString(s.Text, "")) {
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
		die("which file? codetrace annotate notes.json. The format is in codetrace guide")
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
			die("%s: %v. The format is in codetrace guide", p, err)
		}
		reject := func(what string, err error) {
			bad++
			fmt.Printf("rejected %s: %v\n", what, err)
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
			} else {
				fmt.Println("the story wasn't changed, all of its steps must hold")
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
	}
	sort.SliceStable(t.Notes.List, func(a, b int) bool {
		x, y := t.Notes.List[a], t.Notes.List[b]
		return x.Call < y.Call || x.Call == y.Call && x.Line < y.Line
	})
	t.save(path)
	t.toCache(hide)
	fmt.Printf("%d added, %d rejected\n", added, bad)
	if bad > 0 {
		os.Exit(1)
	}
}

func fill(n Note) string {
	return hole.ReplaceAllStringFunc(n.Text, func(m string) string {
		for _, e := range n.Evidence {
			if k := m[1 : len(m)-1]; e.As == k || e.As == "" && e.Name == k {
				return norm(string(e.Value))
			}
		}
		return m
	})
}

func listNotes(args []string) {
	t, _, _ := open("notes", args, nil)
	if s := t.Notes.Summary; s != nil {
		fmt.Printf("summary: %s\n", fill(*s))
	}
	var ks []string
	for k := range t.Notes.Functions {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		fmt.Printf("%s: %s\n", k, t.Notes.Functions[k])
	}
	if len(t.Notes.Hide) > 0 {
		fmt.Printf("hidden: %s\n", strings.Join(t.Notes.Hide, ", "))
	}
	for i, s := range t.Notes.Story {
		fmt.Printf("story %d, %s: %s\n", i+1, s.Title, fill(Note{Text: s.Text, Evidence: s.Evidence}))
	}
	for _, n := range t.Notes.List {
		fmt.Printf("%s  #%d %s line %d  %s: %s\n", n.ID, n.Call, t.name(n.Call), n.Line, n.Kind, fill(n))
	}
}
