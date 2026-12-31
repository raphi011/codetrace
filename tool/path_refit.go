package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A story names calls and lines by number, and a new recording can have others. path refit looks in it for the calls that the story was
// about in the recording of before, and writes a draft of the notes with the new numbers. It's a proposal: two calls can look alike and
// mean something else, and only who reads both can tell. So nothing here adds a story, and what isn't clear has the number -1 in the
// draft, which no recording takes.

const openNumber = -1 // stands in a draft for a call or a line that a person has to find

func pathRefit(args []string) {
	from, out := "", ""
	p, rest := pathArgs("path refit", "compares the recording that a story was written for with the one that is there now, and writes a draft of its notes with the new numbers, for you to read. With the number of a stop after the file, only that one", args, func(fl *flag.FlagSet) {
		fl.StringVar(&from, "from", "", "the recording that the story was written for (default: the one that codetrace set aside when a new one took its place)")
		fl.StringVar(&out, "o", "", "write the draft to this new file (default: beside the notes, as NAME.draft.json)")
	})
	only := 0
	if len(rest) > 0 {
		var err error
		if only, err = strconv.Atoi(rest[0]); err != nil || len(rest) > 1 || only < 1 || only > len(p.Stops) {
			die("path refit takes the number of a stop after the file, 1 to %d", len(p.Stops))
		}
	}
	if only == 0 && (from != "" || out != "") && len(p.Stops) > 1 {
		die("-from and -o are for one stop: give its number after the file")
	}
	dir, err := p.module()
	must(err)
	ix, err := openIndex(dir)
	must(err)
	bad := 0
	for i, s := range p.Stops {
		if only > 0 && only != i+1 {
			continue
		}
		x := p.stop(ix, s)
		fmt.Printf("%2d. %s\n", i+1, x.Test)
		if err := p.refit(ix, s, x, from, out); err != nil {
			fmt.Printf("    %s\n", oneLine(err.Error()))
			if !errors.Is(err, errHolds) {
				bad++
			}
		}
	}
	if bad > 0 {
		cleanup()
		os.Exit(1)
	}
}

var errHolds = errors.New("the story holds on the recording that is there, so there is nothing to refit")

// refit writes the draft for one stop and says how it came to each number.
func (p *Path) refit(ix *Index, s Stop, x StopReport, from, out string) error {
	switch {
	case x.recording < 0:
		return fmt.Errorf("it has no recording here: codetrace path record %s", inShell(p.file))
	case x.other:
		return fmt.Errorf("its recording was made with other options than the stop has: codetrace path record %s", inShell(p.file))
	case s.Notes == "":
		return errors.New("the stop names no file with notes")
	}
	b, _, err := p.story(s)
	if err != nil {
		return err
	} else if b == nil {
		return fmt.Errorf("there is no %s", s.Notes)
	}
	now, err := ix.trace(x.recording)
	if err != nil {
		return err
	}
	if now.refuses(b) == "" {
		return errHolds
	}
	var old *Trace
	if from != "" {
		if old, _, _ = open("path refit", []string{"-t", from}, nil); old.Lang.ID != now.Lang.ID {
			return fmt.Errorf("%s is a recording of %s", from, old.Lang.Name)
		} else if err := old.check(nil); err != nil {
			return fmt.Errorf("%s: %w", from, err)
		}
	} else if old, err = ix.earlier(ix.Recordings[x.recording].Test); err != nil {
		return err
	} else if old == nil {
		return fmt.Errorf("the recording that %s was written for isn't here, so there is nothing to compare with. %s. If you have that recording: -from FILE. Else read the new one with codetrace outline", s.Notes, numbersDiffer)
	}
	if out == "" {
		out = filepath.Join(filepath.Dir(p.file), filepath.FromSlash(strings.TrimSuffix(s.Notes, ".json")+".draft.json"))
	}
	if err := mayWrite(out, nil, "-o"); err != nil {
		return err
	}
	in := &notesDraft{}
	if err := json.Unmarshal(b, in); err != nil {
		return fmt.Errorf("%s: %w", s.Notes, err)
	}
	fmt.Printf("    from the recording of %s to that of %s\n", old.Date, now.Date)
	open := in.refit(old, now, func(f string, a ...any) { fmt.Println("    " + oneLine(fmt.Sprintf(f, a...))) })
	if b, err = indented(in); err != nil {
		return err
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("    wrote %s, a draft", out)
	if open > 0 {
		fmt.Printf(" in which %s -1, as you have to find %s", count(open, "number is", "numbers are"), map[bool]string{true: "it", false: "them"}[open == 1])
	}
	fmt.Printf(". These are proposals: read each step beside the new recording, correct it, and put it in place of %s. Then: codetrace path record %s\n", s.Notes, inShell(p.file))
	return nil
}

// notesDraft is a file with notes as its author wrote it.
type notesDraft struct {
	Summary   *Note           `json:"summary,omitempty"`
	Functions json.RawMessage `json:"functions,omitempty"`
	Notes     []Note          `json:"notes,omitempty"`
	Hide      json.RawMessage `json:"hide,omitempty"`
	Story     []Step          `json:"story,omitempty"`
}

// passage is a step, a note or the summary, with the places where it names calls and lines.
type passage struct {
	name  string
	calls []*int
	lines []lineIn
	evs   []*Ev
	check func(*Trace) error // on a copy
}
type lineIn struct {
	call  int
	lines []*int
}

func (in *notesDraft) passages() (out []*passage) {
	evidence := func(p *passage, evs []Ev) {
		for i := range evs {
			if e := &evs[i]; e.In == "" {
				p.calls, p.evs = append(p.calls, &e.Call), append(p.evs, e)
				if e.Line > 0 {
					p.lines = append(p.lines, lineIn{e.Call, []*int{&e.Line}})
				}
			}
		}
	}
	for i := range in.Story {
		s := &in.Story[i]
		p := &passage{name: fmt.Sprintf("step %d, %q", i+1, s.Title), check: func(t *Trace) error {
			c := *s
			c.Evidence = slices.Clone(s.Evidence)
			c.Show = slices.Clone(s.Show)
			return t.checkStep(&c)
		}}
		for k := range s.Show {
			if w := &s.Show[k]; w.In == "" {
				l := lineIn{w.Call, []*int{&w.From, &w.To}}
				for m := range w.Mark {
					l.lines = append(l.lines, &w.Mark[m])
				}
				p.calls, p.lines = append(p.calls, &w.Call), append(p.lines, l)
			}
		}
		evidence(p, s.Evidence)
		out = append(out, p)
	}
	note := func(name string, n *Note, summary bool) {
		p := &passage{name: name, check: func(t *Trace) error {
			c := *n
			c.Evidence = slices.Clone(n.Evidence)
			return t.checkNote(&c, summary)
		}}
		if !summary {
			p.calls = append(p.calls, &n.Call)
			if n.Line > 0 {
				p.lines = append(p.lines, lineIn{n.Call, []*int{&n.Line}})
			}
		}
		evidence(p, n.Evidence)
		out = append(out, p)
	}
	if in.Summary != nil {
		note("the summary", in.Summary, true)
	}
	for i := range in.Notes {
		note(fmt.Sprintf("note %d", i+1), &in.Notes[i], false)
	}
	return
}

// refit changes the numbers, and returns how many calls and lines are open.
func (in *notesDraft) refit(old, now *Trace, say func(string, ...any)) (open int) {
	ps := in.passages()
	m := newMatcher(old, now)
	doubt := map[*passage]error{} // what isn't about the old recording
	for _, p := range ps {
		if doubt[p] = p.check(old); doubt[p] != nil {
			continue
		}
		for _, c := range p.calls {
			m.want(*c)
		}
		for _, e := range p.evs {
			m.evs[e.Call] = append(m.evs[e.Call], *e)
		}
	}
	m.match()
	told := map[int]string{}
	for _, p := range ps {
		say("%s", p.name)
		if err := doubt[p]; err != nil {
			say("  OPEN: it doesn't hold on the recording of before (%v), so nobody can tell of which its numbers are", err)
			if err := p.check(now); err != nil {
				say("  on the new one it doesn't hold either: %v", err)
				for _, c := range p.calls {
					*c = openNumber
				}
				open += len(p.calls)
			} else {
				say("  on the new one it does, so they stay")
			}
			continue
		}
		seen := map[int]bool{}
		for _, c := range p.calls {
			if n := *c; !seen[n] {
				seen[n] = true
				f := m.found[n]
				if at, ok := told[n]; ok {
					say("  call %d: as in %s", n, at)
				} else {
					told[n] = p.name
					f.tell(m, n, say)
				}
				if f.now < 0 {
					open++
				}
			}
		}
		lines, gap := map[string]bool{}, false
		for _, l := range p.lines {
			f := m.found[l.call]
			if f.now < 0 {
				gap = true
				for _, x := range l.lines {
					*x = openNumber
				}
				continue
			}
			for _, x := range l.lines {
				to := m.line(l.call, f.now, *x)
				if s := fmt.Sprintf("  line %d of %s is line %d now", *x, m.now.Trace.name(f.now), to); to != *x && !lines[s] {
					if lines[s] = true; to < 0 {
						s = fmt.Sprintf("  OPEN: line %d of %s has changed or is gone: %s", *x, m.now.Trace.name(f.now), cut(strings.TrimSpace(m.old.at(l.call, *x)), 80))
						open++
					}
					say("%s", s)
				}
				*x, gap = to, gap || to < 0
			}
		}
		for _, c := range p.calls {
			*c = m.found[*c].now
			gap = gap || *c < 0
		}
		if err := p.check(now); err == nil {
			say("  it holds with these numbers. Read whether it is still about the same")
		} else if !gap {
			say("  it doesn't hold with these numbers: %v", err)
			if errors.As(err, &otherValue{}) {
				say("  %s", cantLast)
			}
		}
	}
	return
}

// at is a line of the function of a call.
func (s *side) at(call, line int) string {
	l := strings.Split(s.Files[s.Fns[s.Nodes[call].Fn].File], "\n")
	if line < 1 || line > len(l) {
		return ""
	}
	return l[line-1]
}

// ---- which call it is

// side is one of the two recordings.
type side struct {
	*Trace
	key  []string // of each function: its file and name, for one without a name with its code
	name []string // without that, and without the file
	kid  [][]int
	nth  []string // which of how many alike a call is that the same call made, or empty where no code decides that
	has  map[int]*traits
}

// traits are what a call can be told by.
type traits struct {
	args, results []string
	ran           map[string]int // the lines, by their text, as they can have moved
	vals          map[string]int
	below, inside map[string]int // the functions that ran below it, and the same with their arguments
}

func newSide(t *Trace) *side {
	s := &side{Trace: t, nth: make([]string, len(t.Nodes)), has: map[int]*traits{}}
	s.kid, _ = t.callTree()
	s.key = keys(len(t.Fns), func(i int) (string, string, int) {
		return t.Fns[i].File, strings.TrimPrefix(t.Fns[i].Pkg+"."+t.Fns[i].Name, "."), t.Fns[i].Line
	})
	files := map[string][]string{}
	for i, f := range t.Fns {
		_, name, _ := strings.Cut(s.key[i], "|")
		s.name = append(s.name, name)
		if f.Lit { // its name is a number, which goes to another one when the code changes
			if files[f.File] == nil {
				files[f.File] = strings.Split(t.Files[f.File], "\n")
			}
			s.key[i] += "~" + sumOfLines(files[f.File], f.Line, f.End)
		}
	}
	type kind struct{ up, fn int }
	by := map[kind][]int{}
	for i, n := range t.Nodes {
		by[kind{n.Up, n.Fn}] = append(by[kind{n.Up, n.Fn}], i)
	}
	for k, l := range by {
		if len(l) > 1 && slices.ContainsFunc(l, func(i int) bool {
			n := t.Nodes[i]
			return n.Bg || k.up < 0 && (n.Via != "" || n.G != t.Nodes[l[0]].G)
		}) {
			continue
		}
		slices.SortStableFunc(l, func(a, b int) int { return t.Nodes[a].At - t.Nodes[b].At })
		for n, i := range l {
			s.nth[i] = fmt.Sprintf("%d/%d", n+1, len(l))
		}
	}
	return s
}

func (s *side) of(i int) *traits {
	if t := s.has[i]; t != nil {
		return t
	}
	n := s.Nodes[i]
	t := &traits{results: slices.Clone(n.Out), ran: map[string]int{}, vals: map[string]int{}, below: map[string]int{}, inside: map[string]int{}}
	for _, v := range n.In {
		t.args = append(t.args, tidy(v))
	}
	for k, v := range t.results {
		t.results[k] = tidy(v)
	}
	if n.Threw != "" {
		t.results = append(t.results, "threw "+tidy(n.Threw))
	}
	lines := s.source(s.Fns[n.Fn])
	for _, g := range n.Segs {
		if at := s.Segs[g[0]].A[0] - s.Fns[n.Fn].Line; at >= 0 && at < len(lines) {
			t.ran[strings.TrimSpace(lines[at])]++
		}
	}
	for _, v := range n.Vals[:min(len(n.Vals), 300)] {
		for k := range v.N {
			if k < len(v.V) {
				t.vals[v.N[k]+"="+tidy(v.V[k])]++
			}
		}
	}
	left := 400
	var add func(i int)
	add = func(i int) {
		for _, k := range s.kid[i] {
			if left--; left < 0 {
				return
			}
			name := s.name[s.Nodes[k].Fn]
			t.below[name]++
			t.inside[name+"("+tidy(strings.Join(s.Nodes[k].In, ", "))+")"]++
			add(k)
		}
	}
	add(i)
	s.has[i] = t
	return t
}

// way is all calls from the first one to this.
func (s *side) way(i int) (l []int) {
	for ; i >= 0; i = s.Nodes[i].Up {
		l = append(l, i)
	}
	slices.Reverse(l)
	return
}

// above tells how many calls one is below another, or 0 if it isn't.
func (s *side) above(up, i int) int {
	for n := 1; ; n++ {
		if i = s.Nodes[i].Up; i < 0 {
			return 0
		} else if i == up {
			return n
		}
	}
}

func (s *side) some(l []int) string {
	var out []string
	for _, i := range l {
		out = append(out, fmt.Sprintf("%d %s(%s)", i, s.Trace.name(i), s.Trace.args(i, 60)))
	}
	return listed(out)
}

type matcher struct {
	old, now *side
	evs      map[int][]Ev // what the notes say of a call
	calls    []int        // that they name
	found    map[int]*refound
	used     map[int]int
	may      map[int][]*choice
	moved    map[[3]int]int // of an old function, a new one and a line
	last     map[int]bool   // the function was found only by a part of its name
}

// refound is what became of a call. now is -1 if it's open.
type refound struct {
	now  int
	why  string
	many []int // those that it can be, best first
}

// choice is a call that another one can be, and how much they are alike, by what.
type choice struct {
	i     int
	alike map[string]float64
	sum   float64
	holds bool
}

// marks are what calls are compared by, how much each counts, and its name for the reader.
var marks = []struct {
	name   string
	weight float64
}{
	{"what called it", 3}, {"its arguments", 3}, {"the arguments of what called it", 2}, {"the lines that ran", 2}, {"what ran below it", 2},
	{"its result", 1}, {"the values in it", 1}, {"its order among the calls beside it", 0.5}, {"where it is to the other calls of the notes", 2},
}

const clearly = 0.12 // so much more like the old call the best one has to be than the next

func newMatcher(old, now *Trace) *matcher {
	return &matcher{old: newSide(old), now: newSide(now), evs: map[int][]Ev{}, found: map[int]*refound{}, used: map[int]int{}, may: map[int][]*choice{}, moved: map[[3]int]int{}, last: map[int]bool{}}
}

func (m *matcher) want(call int) {
	if !slices.Contains(m.calls, call) {
		m.calls = append(m.calls, call)
	}
}

var volatile = regexp.MustCompile(`0x[0-9a-fA-F]+|\b[0-9a-fA-F]*\d[0-9a-fA-F-]{7,}\b|\d+`)

// likeness tells how much two values are alike: 1 if they are the same, and never that for others.
func likeness(a, b string) float64 {
	if a == b {
		return 1
	}
	x, y := volatile.ReplaceAllString(a, "0"), volatile.ReplaceAllString(b, "0")
	if x == y { // only a number, a time or an ID differs, and nobody knows whether it has to
		return 0.7
	}
	return 0.6 * share(words(x), words(y))
}

var inWords = regexp.MustCompile(`[\pL\pN_]+`)

func words(s string) map[string]int {
	out := map[string]int{}
	for _, w := range inWords.FindAllString(cut(s, 2000), -1) {
		out[w]++
	}
	return out
}

func share(a, b map[string]int) float64 {
	both, all := 0, 0
	for k, n := range a {
		both, all = both+min(n, b[k]), all+max(n, b[k])
	}
	for k, n := range b {
		if a[k] == 0 {
			all += n
		}
	}
	if all == 0 {
		return 1
	}
	return float64(both) / float64(all)
}

func nearAll(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	sum := 0.0
	for i := range min(len(a), len(b)) {
		sum += likeness(a[i], b[i])
	}
	return sum / float64(max(len(a), len(b)))
}

// candidates are the calls of the same function: by its place and name, or if there is none by its name alone.
func (m *matcher) candidates(call int) (out []int) {
	fn := m.old.Nodes[call].Fn
	for _, by := range []struct{ old, now []string }{{m.old.key, m.now.key}, {m.old.name, m.now.name}} {
		for i, n := range m.now.Nodes {
			if by.now[n.Fn] == by.old[fn] {
				out = append(out, i)
			}
		}
		if out != nil || slices.Contains(by.now, by.old[fn]) {
			return
		}
		m.last[call] = true
	}
	return
}

func (m *matcher) compare(a, b int) *choice {
	c := &choice{i: b, alike: map[string]float64{}}
	x, y := m.old.of(a), m.now.of(b)
	wa, wb := m.old.way(a), m.now.way(b)
	wa, wb = wa[:len(wa)-1], wb[:len(wb)-1]
	same, args := 0, 0.0
	for k := 1; k <= min(len(wa), len(wb)); k++ { // from the nearest one up
		p, q := wa[len(wa)-k], wb[len(wb)-k]
		if m.old.name[m.old.Nodes[p].Fn] != m.now.name[m.now.Nodes[q].Fn] {
			break
		}
		same++
		args += nearAll(m.old.of(p).args, m.now.of(q).args)
	}
	how := 1.0
	if n, o := m.old.Nodes[a], m.now.Nodes[b]; n.Go != o.Go || n.Bg != o.Bg {
		how = 0.7
	}
	c.alike["what called it"], c.alike["the arguments of what called it"] = how, 1
	if most := max(len(wa), len(wb)); most > 0 {
		c.alike["what called it"] *= float64(same) / float64(most)
		c.alike["the arguments of what called it"] = args / float64(most)
	}
	c.alike["its arguments"] = nearAll(x.args, y.args)
	c.alike["its result"] = nearAll(x.results, y.results)
	c.alike["the lines that ran"] = share(x.ran, y.ran)
	c.alike["the values in it"] = share(x.vals, y.vals)
	c.alike["what ran below it"] = (share(x.below, y.below) + share(x.inside, y.inside)) / 2
	if p, q := m.old.nth[a], m.now.nth[b]; p != "" && p == q {
		c.alike["its order among the calls beside it"] = 1
	}
	return c
}

// beside compares where a call is to those that are found: in one of them, around it, or below the same call of a function.
func (m *matcher) beside(a, b int) float64 {
	fits, all := 0, 0
	for o, f := range m.found {
		if f.now < 0 || o == a {
			continue
		}
		all++
		x, y := m.nearest(m.old, a, o), m.nearest(m.now, b, f.now)
		if x == y {
			fits++
		}
	}
	if all == 0 {
		return 1
	}
	return float64(fits) / float64(all)
}

// nearest is the function of the last call that two are both in, and how far up it is from each.
func (m *matcher) nearest(s *side, a, b int) string {
	x, y := s.way(a), s.way(b)
	k := 0
	for k < len(x) && k < len(y) && x[k] == y[k] {
		k++
	}
	if k == 0 {
		return ""
	}
	return fmt.Sprint(s.name[s.Nodes[x[k-1]].Fn], len(x)-k, len(y)-k)
}

// allowed is false for a call that can't be the one: it's taken, or not in or around the calls that the old one was in or around.
func (m *matcher) allowed(a, b int) bool {
	if _, ok := m.used[b]; ok {
		return false
	}
	for o, f := range m.found {
		if f.now >= 0 && ((m.old.above(o, a) > 0) != (m.now.above(f.now, b) > 0) || (m.old.above(a, o) > 0) != (m.now.above(b, f.now) > 0)) {
			return false
		}
	}
	return true
}

// match decides the clearest call first, as each that is found tells something of the others.
func (m *matcher) match() {
	for _, a := range m.calls {
		m.may[a] = []*choice{}
		for _, b := range m.candidates(a) {
			c := m.compare(a, b)
			c.holds = !slices.ContainsFunc(m.evs[a], func(e Ev) bool {
				e.Call = b
				if e.Line > 0 {
					if e.Line = m.line(a, b, e.Line); e.Line < 0 {
						return false // nothing tells
					}
				}
				return m.now.prove(&e) != nil
			})
			m.may[a] = append(m.may[a], c)
		}
	}
	for len(m.found) < len(m.calls) {
		best, lead, sure := 0, -1.0, []*choice(nil)
		for _, a := range m.calls {
			if m.found[a] != nil {
				continue
			}
			l := m.ranked(a)
			d := 0.0
			if len(l) == 1 {
				d = 100
			} else if len(l) > 1 {
				if d = l[0].sum - l[1].sum; l[0].holds && !l[1].holds {
					d += 10
				}
			}
			if d > lead {
				best, lead, sure = a, d, l
			}
		}
		f := &refound{now: openNumber}
		m.found[best] = f
		for _, c := range sure {
			if len(f.many) == 0 || sure[0].holds == c.holds && sure[0].sum-c.sum < clearly {
				f.many = append(f.many, c.i)
			}
		}
		switch name := m.old.Trace.name(best); {
		case len(m.may[best]) == 0:
			f.why = name + " has no call in the new recording. It was renamed, or it isn't called any more"
		case len(sure) == 0:
			f.why = fmt.Sprintf("no call of %s is in or around the calls found before it as the old one was", name)
		case len(f.many) > 1:
			f.why = fmt.Sprintf("%d calls of %s are as much like it", len(f.many), name)
		default:
			f.now = sure[0].i
			f.why = m.because(best, sure)
			m.used[f.now] = best
		}
	}
}

// ranked are the calls that one can be, best first.
func (m *matcher) ranked(a int) (l []*choice) {
	for _, c := range m.may[a] {
		if !m.allowed(a, c.i) {
			continue
		}
		c.alike["where it is to the other calls of the notes"] = m.beside(a, c.i)
		c.sum = 0
		for _, k := range marks {
			c.sum += k.weight * c.alike[k.name]
		}
		l = append(l, c)
	}
	slices.SortStableFunc(l, func(a, b *choice) int {
		if a.holds != b.holds {
			return map[bool]int{true: -1, false: 1}[a.holds]
		}
		return cmp.Compare(b.sum, a.sum)
	})
	return
}

// because says what decided.
func (m *matcher) because(a int, l []*choice) (why string) {
	name := m.old.Trace.name(a)
	switch {
	case len(m.may[a]) == 1:
		why = "the only call of " + name
	case len(l) == 1:
		why = fmt.Sprintf("of %d calls of %s the only one that is in or around the calls found before it as the old one was", len(m.may[a]), name)
	case l[0].holds && !l[1].holds && len(m.evs[a]) > 0:
		why = fmt.Sprintf("of %d calls of %s the only one for which the evidence holds", len(m.may[a]), name)
	default:
		var by []string
		for _, k := range marks {
			if k.weight*(l[0].alike[k.name]-l[1].alike[k.name]) > 0.05 {
				by = append(by, k.name)
			}
		}
		why = fmt.Sprintf("of %d calls of %s the most like it, by %s. The next is %s", len(m.may[a]), name, strings.Join(by, ", "), m.now.some([]int{l[1].i}))
	}
	if m.last[a] {
		why += ". Its function isn't at its place or as it was any more, and this one has the same name"
	}
	return
}

// tell says what is proposed for a call, and what isn't as it was.
func (f *refound) tell(m *matcher, a int, say func(string, ...any)) {
	was := m.old.some([]int{a})
	if f.now < 0 {
		say("  OPEN: call %s: %s", was, f.why)
		if len(f.many) > 1 {
			say("    it can be %s", m.now.some(f.many))
		}
		return
	}
	say("  call %s -> %d: %s", was, f.now, f.why)
	x, y := m.old.of(a), m.now.of(f.now)
	var no []string
	params := m.now.Fns[m.now.Nodes[f.now].Fn].Params
	for i := range max(len(x.args), len(y.args)) {
		p, q := "nothing", "nothing"
		if i < len(x.args) {
			p = x.args[i]
		}
		if i < len(y.args) {
			q = y.args[i]
		}
		if p != q {
			name := fmt.Sprintf("argument %d", i+1)
			if i < len(params) {
				name = params[i]
			}
			p, q = apartAt(p, q)
			no = append(no, fmt.Sprintf("%s was %s, is %s", name, p, q))
		}
	}
	if p, q := strings.Join(x.results, ", "), strings.Join(y.results, ", "); p != q {
		p, q = apartAt(cmp.Or(p, "nothing"), cmp.Or(q, "nothing"))
		no = append(no, fmt.Sprintf("it gave %s, now %s", p, q))
	}
	if !maps.Equal(x.ran, y.ran) {
		var l []string
		for _, k := range slices.Sorted(maps.Keys(x.ran)) {
			if y.ran[k] == 0 {
				l = append(l, "without "+strconv.Quote(cut(k, 60)))
			}
		}
		for _, k := range slices.Sorted(maps.Keys(y.ran)) {
			if x.ran[k] == 0 {
				l = append(l, "with "+strconv.Quote(cut(k, 60)))
			}
		}
		no = append(no, "not the same lines ran: "+cmp.Or(listed(l), "some of them more or less often"))
	}
	if m.old.text(a) != m.now.text(f.now) {
		no = append(no, "the code of the function has changed")
	}
	if no != nil {
		say("    differs: %s", strings.Join(no, "; "))
	}
}

// apartAt cuts two values so that the first difference can be seen.
func apartAt(a, b string) (string, string) {
	x, y := []rune(a), []rune(b)
	k := 0
	for k < len(x) && k < len(y) && x[k] == y[k] {
		k++
	}
	part := func(r []rune) string {
		if from := k - 30; from > 0 && len(r) > 80 {
			return "…" + cut(string(r[min(from, len(r)):]), 80)
		}
		return cut(string(r), 80)
	}
	return part(x), part(y)
}

func (s *side) text(call int) string {
	return strings.Join(s.source(s.Fns[s.Nodes[call].Fn]), "\n")
}

// line follows a line of a function to where it is now, or -1.
func (m *matcher) line(a, b, line int) int {
	f, g := m.old.Fns[m.old.Nodes[a].Fn], m.now.Fns[m.now.Nodes[b].Fn]
	if line < f.Line || line > f.End {
		return openNumber
	}
	k := [3]int{m.old.Nodes[a].Fn, m.now.Nodes[b].Fn, line}
	at, ok := m.moved[k]
	if !ok {
		at, _ = moveLine(m.old.text(a), m.now.text(b), line-f.Line+1)
		m.moved[k] = at
	}
	if at > 0 {
		return at + g.Line - 1
	}
	return openNumber
}
