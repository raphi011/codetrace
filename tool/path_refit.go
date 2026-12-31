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
	holds := now.refuses(b) == ""
	var old *Trace
	if from != "" {
		if old, _, _ = open("path refit", []string{"-t", from}, nil); old.Lang.ID != now.Lang.ID {
			return fmt.Errorf("%s is a recording of %s", from, old.Lang.Name)
		} else if err := old.check(nil); err != nil {
			return fmt.Errorf("%s: %w", from, err)
		}
	} else if old, err = ix.earlier(ix.Recordings[x.recording].Test); err != nil {
		return err
	} else if old == nil && !holds {
		why := ""
		if now.parallel() {
			why = numbersDiffer + ". "
		}
		return fmt.Errorf("the recording that %s was written for isn't here, so there is nothing to compare with. %sIf you have that recording: -from FILE. Else read the new one with codetrace outline", s.Notes, why)
	}
	if holds {
		if old == nil {
			return errHolds
		} else if d := old.otherCalls(now, b); d.other == nil && d.hidden == nil {
			return errHolds
		}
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
	open, unsure := in.refit(old, now, func(f string, a ...any) { fmt.Println("    " + oneLine(fmt.Sprintf(f, a...))) })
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
	if unsure > 0 {
		fmt.Printf(". Of %s only you can tell whether it's the one that the story means, see DECIDE", count(unsure, "call", "calls"))
	}
	fmt.Printf(". These are proposals: read each step beside the new recording, correct it, and put it in place of %s. Then: codetrace path record %s\n", s.Notes, inShell(p.file))
	if now.Look != nil {
		fmt.Printf("    %s\n", p.lookAt(s))
	}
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

// refit changes the numbers, and returns how many calls and lines are open, and of how many calls the author has to decide.
func (in *notesDraft) refit(old, now *Trace, say func(string, ...any)) (open, unsure int) {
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
	all := m.judge()
	named := map[int][]string{} // where each call is named
	for _, p := range ps {
		if doubt[p] == nil {
			for _, c := range p.calls {
				if !slices.Contains(named[*c], p.name) {
					named[*c] = append(named[*c], p.name)
				}
			}
		}
	}
	by := map[int][]int{}
	for _, n := range m.calls {
		by[all[n].level] = append(by[all[n].level], n)
	}
	open, unsure = len(by[levelOpen]), len(by[levelDecide])+len(by[levelLength])
	say("%s", in.summary(by))
	for _, l := range []int{levelDecide, levelLength, levelOpen} {
		for _, n := range by[l] {
			all[n].say(". It is in "+strings.Join(named[n], ", in "), say)
		}
	}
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
				switch t := all[n]; t.level {
				case levelOpen:
					say("  call %d is OPEN, see above", n)
				case levelDecide, levelLength:
					say("  call %d -> %d, DECIDE: see above", n, m.found[n].now)
				case levelIDs:
					say("  %s. Only times or IDs differ%s", t.head, map[bool]string{true: ", as far as its arguments were recorded: they are cut"}[t.cut])
				default:
					t.say("", say)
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

// summary says how the proposals divide.
func (in *notesDraft) summary(by map[int][]int) string {
	var l []string
	for _, k := range []struct {
		level     int
		one, many string
	}{{levelDecide, "call is for you to DECIDE", "calls are for you to DECIDE"}, {levelLength, "to DECIDE differs only in the length of bytes that aren't recorded", "to DECIDE differ only in the length of bytes that aren't recorded"}, {levelOpen, "is OPEN", "are OPEN"}, {levelIDs, "differs only in times or IDs", "differ only in times or IDs"}, {levelSame, "is as it was", "are as they were"}} {
		if n := len(by[k.level]); n > 0 {
			if l == nil && k.level != levelDecide {
				k.one, k.many = "call "+k.one, "calls "+k.many
			}
			l = append(l, count(n, k.one, k.many))
		}
	}
	return strings.Join(l, ", ")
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

	texts map[string]bool // see holds
}

// traits are what a call can be told by.
type traits struct {
	args, results []string
	ran           map[string]int // the lines, by their text, as they can have moved
	vals          map[string]int
	below, inside map[string]int // the functions that ran below it, and the same with their arguments
}

func newSide(t *Trace) *side {
	s := &side{Trace: t, nth: make([]string, len(t.Nodes)), has: map[int]*traits{}, texts: map[string]bool{}}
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
	evs      map[int][]Ev    // what the notes say of a call
	calls    []int           // that they name
	drawn    map[idPair]bool // see draws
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

// The levels of a proposal, the most urgent first.
const (
	levelOpen   = iota // nothing is proposed
	levelDecide        // it can be another call than the story means
	levelLength        // it can, too, but all that tells is the length of bytes that the recording doesn't hold
	levelIDs           // only times or random IDs differ
	levelSame
)

// proposed is what there is to say of a proposal.
type proposed struct {
	level   int
	head    string
	differs []string
	why     string
	cut     bool // the recorder left out something of its arguments, so only the rest was compared
}

// judge compares each call that the notes name with the one that is proposed for it.
func (m *matcher) judge() map[int]*proposed {
	m.drawn = m.draws()
	out := map[int]*proposed{}
	for _, a := range m.calls {
		out[a] = m.tell(a)
	}
	// An ID that was the same in two calls has to be the same in both now, too.
	votes, from, to, has := map[idPair]int{}, map[string]int{}, map[string]int{}, map[int][]idPair{}
	for _, a := range m.calls {
		if out[a].level == levelOpen {
			continue
		}
		seen := map[idPair]bool{}
		x, y := m.old.of(a), m.now.of(m.found[a].now)
		for _, l := range [][2][]string{{x.args, y.args}, {x.results, y.results}} {
			for i := range min(len(l[0]), len(l[1])) {
				ids, ok := sameButIDs(l[0][i], l[1][i], m.mayBe)
				for _, p := range ids {
					if ok && !seen[p] {
						seen[p] = true
						votes[p]++
						from[p.old]++
						to[p.now]++
						has[a] = append(has[a], p)
					}
				}
			}
		}
	}
	for a, l := range has {
		for _, p := range l {
			if t := out[a]; t.level > levelDecide && t.level < levelSame && (votes[p]*2 <= from[p.old] || votes[p]*2 <= to[p.now]) {
				t.level, t.why = levelDecide, fmt.Sprintf("the ID %s is %s here, and not in the other calls that have it, so this can be another call than the story means", cut(p.old, 40), cut(p.now, 40))
			}
		}
	}
	return out
}

// tell says what is proposed for a call, and what isn't as it was.
func (m *matcher) tell(a int) *proposed {
	f, was := m.found[a], m.old.some([]int{a})
	if f.now < 0 {
		t := &proposed{level: levelOpen, head: fmt.Sprintf("OPEN: call %s: %s", was, f.why)}
		if len(f.many) > 1 {
			t.why = "it can be " + m.now.some(f.many)
		}
		return t
	}
	t := &proposed{level: levelSame, head: fmt.Sprintf("call %s -> %d: %s", was, f.now, f.why)}
	x, y := m.old.of(a), m.now.of(f.now)
	no, above, same := m.where(a, f.now)
	where := no != nil
	got, gave := gives(m.old.Trace, m.now.Trace, a, f.now, m.telling)
	results := m.closeAll(x.results, y.results)
	same = min(same, m.closeArgs(a, f.now))
	no = append(append(append(no, above...), got...), gave...)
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
	if !maps.Equal(x.ran, y.ran) {
		no = append(no, "not the same lines ran: "+cmp.Or(listed(l), "some of them more or less often"))
	}
	if m.old.text(a) != m.now.text(f.now) {
		no = append(no, "the code of the function has changed")
	}
	t.cut = m.old.short(a) || m.now.short(f.now)
	twin := m.twin(a, f.now)
	if twin >= 0 {
		if s := m.ranApart(a, f.now, twin); s != "" {
			no = append(no, s)
		}
	}
	t.differs = no
	const other = ", so this can be another call than the story means"
	switch {
	case where:
		t.why = "its caller or its place isn't the same" + other
	case same == apartMore:
		t.why = "the arguments differ in more than times and IDs" + other
	case results == apartMore:
		t.why = "the result differs in more than times and IDs" + other
	case min(same, results) == apartHidden:
		t.why = m.hidden(a, f.now)
	case l != nil:
		t.why = "not the same lines ran" + other
	case twin >= 0:
		t.why = fmt.Sprintf("call %d has the same caller and the same arguments, too, but for times and IDs, and nothing tells which of them this one was", twin)
	case min(same, results) == apartLengths:
		t.level = levelLength
		t.why = "but for times and IDs, only the length of bytes that the recording doesn't hold differs, so nobody knows whether they are others"
		return t
	case above != nil || got != nil || gave != nil:
		t.level = levelIDs
		return t
	default:
		return t
	}
	t.level = levelDecide
	return t
}

// hidden says what of two calls nobody can compare, as it's redacted.
func (m *matcher) hidden(a, b int) string {
	x, y := m.old.way(a), m.now.way(b)
	for k := 1; k <= min(len(x), len(y)); k++ {
		if i := x[len(x)-k]; m.closeArgs(i, y[len(y)-k]) != apartHidden {
			continue
		} else if k == 1 {
			return "its arguments are redacted, so nobody can compare them"
		} else {
			return "the arguments of " + m.old.Trace.name(i) + ", which it ran in, are redacted, so nobody can compare them"
		}
	}
	if m.closeAll(m.old.of(a).results, m.now.of(b).results) == apartHidden {
		return "its result is redacted, so nobody can compare it"
	}
	return ""
}

// sameNumbers takes for each call of some notes the one with its number, where that is one of the same function.
func (m *matcher) sameNumbers(ps []*passage) {
	for _, p := range ps {
		for _, c := range p.calls {
			n := *c
			if n < 0 || n >= len(m.old.Nodes) || n >= len(m.now.Nodes) || m.found[n] != nil || m.old.name[m.old.Nodes[n].Fn] != m.now.name[m.now.Nodes[n].Fn] {
				continue
			}
			m.want(n)
			m.found[n] = &refound{now: n}
			for _, i := range m.candidates(n) {
				m.may[n] = append(m.may[n], &choice{i: i})
			}
		}
	}
}

// short tells whether the recorder cut something of what a call got.
func (s *side) short(i int) bool {
	return slices.ContainsFunc(s.of(i).args, func(v string) bool { return strings.Contains(v, "…") })
}

func (t *proposed) say(where string, say func(string, ...any)) {
	say("  %s%s", t.head, where)
	if t.differs != nil {
		say("    differs: %s", strings.Join(t.differs, "; "))
	}
	if t.level == levelDecide || t.level == levelLength {
		say("    DECIDE: %s. Only you can tell", t.why)
	} else if t.why != "" {
		say("    %s", t.why)
	}
}

// idForm are values that are others in each run by their form: a time with parts of a second, a UUID, an address, a long number, and
// a long word, which has to look random, too.
var idForm = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d\.\d{3,9}(?:Z| ?[+-]\d\d:?\d\d)?|\b[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\b|\b0x[0-9a-fA-F]{6,16}\b|\b\d{9,}\b|\b[0-9A-Za-z]{16,}\b`)

// idPair is an ID of before and what is in its place now.
type idPair struct{ old, now string }

// likeRandom tells whether an ID can have become another one by chance.
func (p idPair) likeRandom() bool {
	n := 0
	for k := range min(len(p.old), len(p.now)) {
		if p.old[k] != p.now[k] {
			n++
		}
	}
	return n >= 4 && looksRandom(p.old) && looksRandom(p.now)
}

func (p idPair) short() bool { return min(len(p.old), len(p.now)) < 16 }

// draws finds the numbers of 9 digits and more, too short to be IDs by their form, that were shown to be others in each run: one always
// became the same other one, in three calls or more, and neither is anywhere in the other recording.
func (m *matcher) draws() map[idPair]bool {
	calls, from, to := map[idPair]map[int]bool{}, map[string]map[string]bool{}, map[string]map[string]bool{}
	put := func(in map[string]map[string]bool, k, v string) {
		if in[k] == nil {
			in[k] = map[string]bool{}
		}
		in[k][v] = true
	}
	done := map[int]bool{}
	for _, a := range m.calls {
		if m.found[a].now < 0 {
			continue
		}
		x, y := m.old.way(a), m.now.way(m.found[a].now)
		for k := 1; k <= min(len(x), len(y)); k++ {
			i, j := x[len(x)-k], y[len(y)-k]
			if done[i] || m.old.Nodes[i].Fn < 0 {
				break
			}
			done[i] = true
			p, q := m.old.of(i), m.now.of(j)
			for _, l := range [][2][]string{{p.args, q.args}, {p.results, q.results}} {
				for n := range min(len(l[0]), len(l[1])) {
					v, w := idForm.FindAllString(l[0][n], -1), idForm.FindAllString(l[1][n], -1)
					if len(v) != len(w) {
						continue
					}
					for n := range v {
						if d := (idPair{v[n], w[n]}); d.short() && d.likeRandom() && !strings.HasSuffix(d.old, "000") && !strings.HasSuffix(d.now, "000") {
							if calls[d] == nil {
								calls[d] = map[int]bool{}
							}
							calls[d][i] = true
							put(from, d.old, d.now)
							put(to, d.now, d.old)
						}
					}
				}
			}
		}
	}
	out := map[idPair]bool{}
	for d, l := range calls {
		if len(l) >= 3 && len(from[d.old]) == 1 && len(to[d.now]) == 1 && !m.now.holds(d.old) && !m.old.holds(d.now) {
			out[d] = true
		}
	}
	return out
}

// mayBe tells whether an ID can be another one in each run. One that is anywhere in the other recording, or in its code, can't: then
// it's the ID of something else.
func (m *matcher) mayBe(d idPair) bool {
	return (!d.short() || m.drawn[d]) && !m.now.holds(d.old) && !m.old.holds(d.now)
}

// holds tells whether a text is anywhere in a recording: in a value, or in the code.
func (s *side) holds(text string) bool {
	is, ok := s.texts[text]
	if !ok {
		in := func(v string) bool { return strings.Contains(v, text) }
		is = slices.ContainsFunc(s.Trace.Nodes, func(n Node) bool {
			return in(n.Threw) || slices.ContainsFunc(n.In, in) || slices.ContainsFunc(n.Out, in) || slices.ContainsFunc(n.Post, in) || slices.ContainsFunc(n.Vals, func(v Val) bool { return slices.ContainsFunc(v.V, in) })
		})
		for _, code := range s.Trace.Files {
			is = is || in(code)
		}
		s.texts[text] = is
	}
	return is
}

// looksRandom is false for a word such as a name with a number at its end.
func looksRandom(s string) bool {
	turns, digits := 0, 0
	for i := range len(s) {
		is := s[i] >= '0' && s[i] <= '9'
		if is {
			digits++
		}
		if i > 0 && is != (s[i-1] >= '0' && s[i-1] <= '9') {
			turns++
		}
	}
	return digits == len(s) || turns >= 4
}

// sameButIDs tells whether two values are the same but for times and random IDs, and which ID became which. Where it's in doubt it says
// no: IDs that differ in a few characters only are counted up, as in a test that makes its own, and then another one is another thing.
// may tells whether an ID or a time can have become another one. Without it these only have to look so.
func sameButIDs(a, b string, may func(idPair) bool) (ids []idPair, same bool) {
	x, y := idForm.FindAllStringIndex(a, -1), idForm.FindAllStringIndex(b, -1)
	if len(x) != len(y) {
		return nil, a == b
	}
	p, q := 0, 0
	for i := range x {
		if a[p:x[i][0]] != b[q:y[i][0]] {
			return nil, false
		}
		v, w := a[x[i][0]:x[i][1]], b[y[i][0]:y[i][1]]
		p, q = x[i][1], y[i][1]
		time, address := strings.Contains(v, ":"), strings.HasPrefix(v, "0x")
		if time != strings.Contains(w, ":") || address != strings.HasPrefix(w, "0x") || strings.Count(v, "-") != strings.Count(w, "-") && !time {
			return nil, false
		}
		if address {
			continue
		}
		if d := (idPair{v, w}); v != w && (!time && !d.likeRandom() || may == nil && d.short() || may != nil && !may(d)) {
			return nil, false
		}
		if time {
			continue
		}
		ids = append(ids, idPair{v, w})
	}
	return ids, a[p:] == b[q:]
}

// How much two lists of values differ, the most first.
const (
	apartMore    = iota
	apartHidden  // that isn't known: something in them is redacted
	apartLengths // in the length of bytes that the recording doesn't hold, and in times and IDs
	apartIDs     // in times and random IDs only, or not at all
)

// lengthOf is what the recorder writes for bytes that it leaves out. Another length can be another content, so it isn't passed over.
var lengthOf = regexp.MustCompile(`\(\d+ bytes…`)

// telling cuts two values at the difference that says most: past times and IDs, and past lengths, if something else differs, too.
func (m *matcher) telling(p, q string) (string, string) {
	how := m.closeAll([]string{p}, []string{q})
	if how == apartIDs {
		return apartAt(p, q)
	}
	if how == apartMore {
		if v, w := lengthOf.FindAllString(p, -1), lengthOf.FindAllString(q, -1); len(v) == len(w) && !slices.Equal(v, w) {
			p, q = lengthOf.ReplaceAllString(p, "(some bytes…"), lengthOf.ReplaceAllString(q, "(some bytes…")
		}
	}
	x, y := idForm.FindAllString(p, -1), idForm.FindAllString(q, -1)
	if len(x) != len(y) {
		return apartAt(p, q)
	}
	put := func(s string) string {
		i := -1
		return idForm.ReplaceAllStringFunc(s, func(v string) string {
			if i++; x[i] != y[i] {
				if _, same := sameButIDs(x[i], y[i], m.mayBe); same {
					return "ID"
				}
			}
			return v
		})
	}
	return apartAt(put(p), put(q))
}

// hiddenApart tells whether not the same is redacted in two values. Then what one of them shows isn't to be told.
func hiddenApart(a, b string) bool { return strings.Count(a, redacted) != strings.Count(b, redacted) }

func (m *matcher) closeAll(a, b []string) int {
	how := apartIDs
	if len(a) != len(b) {
		return apartMore
	}
	for i, p := range a {
		q := b[i]
		hidden := strings.Contains(p, redacted) || strings.Contains(q, redacted)
		if _, same := sameButIDs(p, q, m.mayBe); same && !hidden {
			continue
		} else if same || hiddenApart(p, q) {
			how = min(how, apartHidden)
			continue
		}
		if _, same := sameButIDs(lengthOf.ReplaceAllString(p, "("), lengthOf.ReplaceAllString(q, "("), m.mayBe); !same {
			return apartMore
		}
		how = min(how, apartLengths)
		if hidden {
			how = apartHidden
		}
	}
	return how
}

// closeArgs tells whether what two calls got only differs in times and random IDs.
func (m *matcher) closeArgs(a, b int) int {
	return m.closeAll(m.old.of(a).args, m.now.of(b).args)
}

// where compares what called two calls, and which of the calls of a function there each is, for them and for all that called them.
// args are the arguments of these that differ, and same tells whether they only do in times and random IDs.
func (m *matcher) where(a, b int) (no, args []string, same int) {
	same = apartIDs
	x, y := m.old.way(a), m.now.way(b)
	for k := 1; k <= max(len(x), len(y)); k++ { // from the call itself up
		up := func(s *side, l []int) string {
			if len(l) <= k {
				return "nobody that is recorded"
			}
			return s.Trace.name(l[len(l)-1-k])
		}
		if len(x) < k || len(y) < k {
			break
		}
		i, j := x[len(x)-k], y[len(y)-k]
		who := ""
		if k > 1 {
			who = m.old.Trace.name(i) + ", which it ran in, "
		}
		if p, q := up(m.old, x), up(m.now, y); p != q {
			return append(no, fmt.Sprintf("%swas called by %s, is called by %s", who, p, q)), args, same
		}
		by := " that " + up(m.old, x) + " called"
		if len(x) <= k {
			by = " that nobody recorded called"
		}
		p, q := m.old.nth[i], m.now.nth[j]
		switch {
		case p == "" && q == "": // twin looks for others
		case p == "" || q == "":
			no = append(no, who+"was one of several"+by+", or is now, and nothing tells their order")
		case p != q:
			no = append(no, fmt.Sprintf("%swas the %s%s, is the %s", who, ordinal(p), by, ordinal(q)))
		}
		if k > 1 {
			if got, _ := gives(m.old.Trace, m.now.Trace, i, j, m.telling); got != nil {
				args = append(args, who+"got other arguments: "+strings.Join(got, ", "))
			}
			same = min(same, m.closeArgs(i, j))
		}
	}
	return
}

// ordinal is a place in words, such as the 1st of 2.
func ordinal(nth string) string {
	n, of, _ := strings.Cut(nth, "/")
	k, _ := strconv.Atoi(n)
	end := "th"
	if k%100 < 11 || k%100 > 13 {
		end = map[int]string{1: "st", 2: "nd", 3: "rd"}[k%10]
		if end == "" {
			end = "th"
		}
	}
	return n + end + " of " + of
}

// twin finds another call that nothing sets apart from the one that is proposed: the same functions called it, and what it and these got
// is the same but for times and IDs. That it's the first or the second of them doesn't tell: they can have changed places.
func (m *matcher) twin(a, b int) int {
	x, y := m.old.way(a), m.now.way(b)
	for _, c := range m.may[a] {
		z := m.now.way(c.i)
		if c.i == b || !slices.EqualFunc(z, y, func(i, j int) bool { return m.now.Nodes[i].Fn == m.now.Nodes[j].Fn }) {
			continue
		}
		apart := false
		for k := 0; k < len(y) && !apart; k++ {
			var was []string
			if len(x) == len(y) {
				was = m.old.of(x[k]).args
			}
			apart = y[k] != z[k] && setApart(was, m.now.of(y[k]).args, m.now.of(z[k]).args)
		}
		if !apart {
			return c.i
		}
	}
	return -1
}

// setApart tells whether what one call got is what the old one got, and another one got something else.
func setApart(was, is, other []string) bool {
	if len(is) != len(other) {
		return true
	}
	for i, v := range is {
		w := other[i]
		if v == w {
			continue
		}
		ids, same := sameButIDs(v, w, func(idPair) bool { return true })
		if !same {
			return true
		}
		if i >= len(was) {
			continue
		}
		had := idForm.FindAllString(was[i], -1)
		for k, d := range ids {
			if len(had) == len(ids) && had[k] == d.now && d.old != d.now {
				return false // the other one has it
			}
			if len(had) == len(ids) && had[k] == d.old && d.old != d.now {
				return true
			}
		}
	}
	return false
}

// ranApart compares what ran with a call and what ran with the one that is proposed for it: what the same call made, and what ran below
// that one of these which leads to it and not to the twin.
func (m *matcher) ranApart(a, b, twin int) string {
	x, y, z := m.old.way(a), m.now.way(b), m.now.way(twin)
	if len(x) != len(y) {
		return ""
	}
	k := 0
	for y[k] == z[k] {
		k++
	}
	left := 0
	var differ func(i, j int, deep bool) string
	differ = func(i, j int, deep bool) string {
		p, q := m.old.kid[i], m.now.kid[j]
		for n := range max(len(p), len(q)) {
			if left--; left < 0 {
				return ""
			}
			is := func(s *side, l []int) string {
				if n >= len(l) {
					return "nothing"
				}
				return s.some(l[n : n+1])
			}
			if n < len(p) && n < len(q) && p[n] == a && q[n] == b {
				if s := differ(a, b, deep); s != "" {
					return s
				}
				continue // of the call itself, all is said
			}
			if n >= len(p) || n >= len(q) || m.old.name[m.old.Nodes[p[n]].Fn] != m.now.name[m.now.Nodes[q[n]].Fn] || m.closeArgs(p[n], q[n]) < apartLengths {
				return fmt.Sprintf("%s ran with it, now %s", is(m.old, p), is(m.now, q))
			}
			if deep {
				if s := differ(p[n], q[n], true); s != "" {
					return s
				}
			}
		}
		return ""
	}
	left = 2000
	if s := differ(x[k], y[k], true); s != "" || k == 0 {
		return s
	}
	left = 2000
	return differ(x[k-1], y[k-1], false)
}

// callDiffers is what a call got and gave that another one of the same function didn't.
func callDiffers(old, now *Trace, a, b int) []string {
	got, gave := gives(old, now, a, b, apartAt)
	return append(got, gave...)
}

func gives(old, now *Trace, a, b int, at func(p, q string) (string, string)) (got, gave []string) {
	x, y := old.Nodes[a], now.Nodes[b]
	params := now.Fns[y.Fn].Params
	differs := func(p, q string) bool {
		return p != q && !hiddenApart(p, q)
	}
	for i := range max(len(x.In), len(y.In)) {
		p, q := "nothing", "nothing"
		if i < len(x.In) {
			p = tidy(x.In[i])
		}
		if i < len(y.In) {
			q = tidy(y.In[i])
		}
		if differs(p, q) {
			name := fmt.Sprintf("argument %d", i+1)
			if i < len(params) {
				name = params[i]
			}
			p, q = at(p, q)
			got = append(got, fmt.Sprintf("%s was %s, is %s", name, p, q))
		}
	}
	came := func(n Node) string {
		var l []string
		for _, v := range n.Out {
			l = append(l, tidy(v))
		}
		if n.Threw != "" {
			l = append(l, "threw "+tidy(n.Threw))
		} else if n.Panic > 0 {
			l = append(l, "left at line "+strconv.Itoa(n.Panic)+" by a failure")
		}
		return cmp.Or(strings.Join(l, ", "), "nothing")
	}
	if p, q := came(x), came(y); differs(p, q) {
		p, q = at(p, q)
		gave = append(gave, fmt.Sprintf("it gave %s, now %s", p, q))
	}
	return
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
