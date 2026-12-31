package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// smallModule writes files for a test, by their names.
func smallModule(t *testing.T, files map[string]string) string {
	t.Helper()
	d := t.TempDir()
	must(os.WriteFile(filepath.Join(d, "go.mod"), []byte("module deep\n\ngo 1.25\n"), 0o600))
	for n, s := range files {
		must(os.WriteFile(filepath.Join(d, n), []byte(s), 0o600))
	}
	return d
}

// allAnswers are the answers to all that a page has, in the order of the calls or backwards.
func allAnswers(tr *Trace, back bool) map[string]string {
	o := tr.origins()
	var l []valueSpot
	for i, n := range tr.Nodes {
		for j := range n.In {
			l = append(l, valueSpot{'i', i, j, 0, ""})
		}
		for j := range n.Out {
			l = append(l, valueSpot{'o', i, j, 0, ""})
		}
		for j, v := range n.Vals {
			for k := range v.N {
				l = append(l, valueSpot{'v', i, j, k, ""})
			}
		}
	}
	if back {
		slices.Reverse(l)
	}
	out := map[string]string{}
	for _, s := range l {
		o.ask(s)
	}
	name := func(i int) string { // steps have other numbers when they are asked for in another order
		s, x := o.of[i], o.steps[i]
		return fmt.Sprint(string(s.kind), s.node, " ", s.a, " ", s.b, s.path, " ", x.Kind, " ", x.Name, " ", x.Value, " ", x.Line, " ", x.Round, " ", x.Why, " ", x.q)
	}
	for s, i := range o.at {
		x := o.steps[i]
		t := name(i) + " " + x.How
		for _, k := range append(slices.Clone(x.From), x.Maybe...) {
			t += "\n  <- " + name(k)
		}
		out[fmt.Sprint(s)] = t
	}
	return out
}

func sameAnswers(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	n := 0
	for _, k := range slices.Sorted(maps.Keys(a)) {
		if a[k] != b[k] {
			if n++; n < 4 {
				t.Errorf("%s, %s:\n%s\n%s", what, k, cut(a[k], 600), cut(b[k], 600))
			}
		}
	}
}

const deepGo = `package deep

import "errors"

type Link struct {
	N    int
	Next *Link
}

func Sum(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s += i
	}
	return s
}

func Walk(n, first int) int {
	h := &Link{N: first}
	at := h
	for i := 0; i < n; i++ {
		at.Next = &Link{N: i}
		at = at.Next
	}
	h.Next.N = first
	p := h
	for p.Next != nil {
		p = p.Next
	}
	p.N = first
	return p.N
}

func Down(n int, l *Link) int {
	if n == 0 {
		return l.N
	}
	return Down(n-1, l)
}

func Nested(n int) int {
	last := 0
	for i := range n {
		for j := range n {
			last = i*10 + j
		}
	}
	return last
}

func early(l *Link, stop bool) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("early")
		}
	}()
	l.N = 1
	if stop {
		l.N = risky(l) + 1
	}
	return nil
}

func risky(l *Link) int {
	defer note(l, 5)
	defer note(l, 6)
	if l.N > 0 {
		panic("no")
	}
	return 3
}

func note(l *Link, n int) { l.N = n }

func Early(stop bool) int {
	l := &Link{}
	early(l, stop)
	return l.N
}
`

// The answers don't depend on what was asked before, and are the same for a recording as it was made and as it was saved.
func TestOriginSteady(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"deep.go": deepGo, "deep_test.go": `package deep

import "testing"

func TestDeep(t *testing.T) {
	Sum(500)
	Walk(700, 4)
	Down(900, &Link{N: 2})
	Nested(3)
	Early(true)
	Early(false)
}
`})
	made := capture(take{dir: dir, pkg: "./...", run: "TestDeep", timeout: time.Minute})
	b, err := json.Marshal(made)
	must(err)
	saved := &Trace{}
	must(json.Unmarshal(b, saved))
	a := allAnswers(made, false)
	sameAnswers(t, "saved", a, allAnswers(saved, false))
	sameAnswers(t, "backwards", a, allAnswers(saved, true))
	var work [2]int // where that runs out, the page ends
	for k, tr := range []*Trace{made, saved} {
		o := tr.origins()
		for i, n := range tr.Nodes {
			for j := range n.Vals {
				o.ask(valueSpot{'v', i, j, 0, ""})
			}
		}
		work[k] = o.work
	}
	if work[0] != work[1] {
		t.Errorf("it takes %d steps of work, and %d once it is saved", work[0], work[1])
	}
	made.Flow.unshared(t)

	o := saved.origins()
	got := map[string]string{}
	for i, n := range saved.Nodes {
		if n.Up < 0 {
			for j := range n.Out {
				got[saved.name(i)] += cut(o.way(o.ask(valueSpot{'o', i, j, 0, ""}), map[int]bool{}), 90) + "\n"
			}
		}
	}
	for name, want := range map[string]string{"deep.Walk": "out(deep.Walk) <- p.N+12 <- in(first) <- outside\n", "deep.Down": "out(deep.Down)"} {
		if !strings.HasPrefix(got[name], want) {
			t.Errorf("%s: %s", name, got[name])
		}
	}
	for name, s := range got {
		if strings.Contains(s, tooMuchWork) || strings.Contains(s, tooFar) {
			t.Errorf("%s: %s", name, s)
		}
	}
	if !strings.HasPrefix(got["deep.Early"], "l.N") && !strings.Contains(got["deep.Early"], "unknown") {
		t.Errorf("Early: %s", got["deep.Early"])
	}

	// A round is that of the loop around it, in the round of the one around that.
	p := saved.pageOrigin(&pool{})
	rounds := map[string]bool{}
	for _, x := range p.Steps {
		if x.Call >= 0 && saved.name(x.Call) == "deep.Nested" && x.Kind == "var" && x.Round > 0 {
			rounds[fmt.Sprint(x.Line-saved.Fns[saved.Nodes[x.Call].Fn].Line, "/", x.Round)] = true
		}
	}
	if !rounds["4/3"] || rounds["4/4"] || rounds["4/9"] {
		t.Errorf("rounds in the page: %v", rounds)
	}
}

// unshared fails if two places share an expression, which they don't in a file.
func (f *Flow) unshared(t *testing.T) {
	t.Helper()
	seen := map[*Ex]bool{}
	var ex func(xs ...*Ex)
	ex = func(xs ...*Ex) {
		for _, x := range xs {
			if x == nil {
				continue
			}
			if seen[x] {
				t.Errorf("%s at %v is shared", x.K, x.At)
				return
			}
			seen[x] = true
			ex(x.X...)
		}
	}
	for _, v := range f.Vars {
		ex(v.Fixed)
	}
	for _, s := range f.Sites {
		ex(s.To, s.From, s.Next)
	}
	for _, c := range f.Calls {
		ex(append(slices.Clone(c.X), c.Fun)...)
	}
	for _, r := range f.Rets {
		ex(r.X...)
	}
}

// The way through a long loop takes work for each round, not for each round and all before it.
// longGo has loops where each round needs what an earlier one wrote, or all of them.
const longGo = `package deep

func Added(n int) int {
	b := &Link{}
	for i := 0; i < n; i++ {
		b.N += i
	}
	return b.N
}

func Grown(n int) int {
	var l []int
	for i := 0; i < n; i++ {
		l = append(l, i)
	}
	return l[n/2]
}

func Behind(n int) int {
	h := &Link{N: 7}
	t := h
	for i := 0; i < n; i++ {
		t.Next = &Link{N: i}
		t = t.Next
	}
	return h.Next.Next.N
}
`

func TestOriginLong(t *testing.T) {
	if apart(t) {
		return
	}
	work := func(n int) int {
		dir := smallModule(t, map[string]string{"deep.go": deepGo, "long.go": longGo, "deep_test.go": fmt.Sprintf("package deep\n\nimport \"testing\"\n\nfunc TestDeep(t *testing.T) { n := %d; Sum(n); Added(n); Grown(n / 4); Behind(n) }\n", n)})
		tr := recorded(t, "-dir", dir, "-run", "TestDeep")
		o := tr.origins()
		for i := range tr.Nodes {
			if len(tr.Nodes[i].Out) > 0 {
				if s := o.way(o.ask(valueSpot{'o', i, 0, 0, ""}), map[int]bool{}); strings.Contains(s, "unknown") {
					t.Errorf("%d rounds: %s", n, cut(s, 300))
				}
			}
		}
		return o.work
	}
	a, b := work(2000), work(20000)
	if b > 14*a || b > 300*20000 {
		t.Errorf("2000 rounds take %d steps of work, and 20000 take %d", a, b)
	}
}

// What a name hides, or what is in a file that isn't recorded, isn't in the recording as the value of a constant either.
func TestOriginSecrets(t *testing.T) {
	if apart(t) {
		return
	}
	files := map[string]string{
		"key.go": "// Code generated by hand. DO NOT EDIT.\n\npackage deep\n\nconst Pass = \"made-up-pass\"\nconst Other = \"made-up-other\"\n",
		"a.go": `package deep

const (
	apiKey = "made-up-key"
	folded = "x-" + apiKey
	twice  = folded + "-y"
	id     = 7
)

func Send() int {
	return post(apiKey) + post(folded) + post(twice+"!") + post(Pass) + post("a "+Pass) + post(Other) + id
}
func post(token string) int { return len(token) }

func Find(token string) int {
	m := map[string]int{token: 1}
	delete(m, folded)
	return m[apiKey] + map[string]int{apiKey: 1, twice: 2, Other: 3}[token]
}
`,
		"a_test.go": "package deep\n\nimport \"testing\"\n\nfunc TestDeep(t *testing.T) {\n\tSend()\n\tFind(\"\")\n}\n",
	}
	find := func(hide string, all bool) (found []string) {
		dir := smallModule(t, files)
		out := t.TempDir()
		r := Request{Dir: dir, Files: []string{"a.go", "a_test.go"}, Pkg: ".", Run: "TestDeep", Calls: callLimit, Out: out, Work: t.TempDir()}
		if hide != "" {
			var err error
			r, err = r.hiding(hide)
			must(err)
		}
		rec, err := r.make(golang{}, goLanguage)
		must(err)
		b, err := json.Marshal(rec.Program.Flow)
		must(err)
		texts := map[string]string{"flow": string(b)}
		if all {
			must(filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					b, err = os.ReadFile(p)
					texts[filepath.Base(p)] = string(b)
				}
				return err
			}))
			trace := filepath.Join(t.TempDir(), "trace.json")
			record([]string{"-dir", dir, "-run", "TestDeep", "-redact", hide, "-o", trace})
			view([]string{"-t", trace, "-no-open"})
			for _, f := range []string{"trace.json", "trace.html"} {
				b, err := os.ReadFile(filepath.Join(filepath.Dir(trace), f))
				must(err)
				texts[f] = string(b)
			}
		}
		if s := texts["flow"]; !strings.Contains(s, `"7"`) {
			t.Error("the flow has no constants at all")
		}
		for name, s := range texts {
			for _, l := range strings.Split(s, "\n") {
				if i := strings.Index(l, "made-up"); i >= 0 {
					// The source itself is in a recording, as the help says.
					if strings.Contains(l, "apiKey = \\\"made-up-key") || strings.Contains(l, "apiKey = \"made-up-key") {
						l = strings.ReplaceAll(strings.ReplaceAll(l, "apiKey = \\\"made-up-key", ""), "apiKey = \"made-up-key", "")
						if i = strings.Index(l, "made-up"); i < 0 {
							continue
						}
					}
					found = append(found, name+": "+l[max(0, i-60):min(len(l), i+40)])
				}
			}
		}
		return
	}
	for _, s := range find("(?i)^(apikey|token)$", true) {
		t.Error("with -redact: ", s)
	}
	for _, s := range find("", false) { // made-up-key is no secret then
		if strings.Contains(s, "pass") || strings.Contains(s, "other") {
			t.Error("of a file that isn't recorded: ", s)
		}
	}
}
