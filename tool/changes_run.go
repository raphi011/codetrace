package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Which tests are recorded, their recordings, and what those say of each changed function.

const testsSays = "Chosen are the fewest tests that together run every changed line that any test runs: first the one that runs most of them, then the one that adds most. Of equal ones it is one that passes on both sides, then the one that reaches the fewest functions."

// sameTest finds the tests of both sides that are the same: by their ID, else by a name that only one test has on each side.
func (w *workshop) sameTest() (all [][2]int) {
	a, b := w.sides[0].ix.Tests, w.sides[1].ix.Tests
	used := map[int]bool{}
	name := func(t IndexTest) string { return t.Name[strings.LastIndex(t.Name, "::")+1:] }
	many := func(ts []IndexTest, n string) (out []int) {
		for i, t := range ts {
			if name(t) == n {
				out = append(out, i)
			}
		}
		return
	}
	for j, t := range b {
		i := w.sides[0].ix.test(t.ID)
		if i < 0 {
			x, y := many(a, name(t)), many(b, name(t))
			if len(x) == 1 && len(y) == 1 {
				i = x[0]
			}
		}
		if all = append(all, [2]int{i, j}); i >= 0 {
			used[i] = true
		}
	}
	for i := range a {
		if !used[i] {
			all = append(all, [2]int{i, -1})
		}
	}
	return
}

// test gives a test of a side, or nil.
func (w *workshop) test(side int, at [2]int) *IndexTest {
	if at[side] < 0 {
		return nil
	}
	return &w.sides[side].ix.Tests[at[side]]
}

// edited tells whether a test's own code changed.
func (w *workshop) edited(at [2]int) string {
	const itself = "the test itself changed, so what it calls and passes on can differ for that"
	a, b := w.test(0, at), w.test(1, at)
	if a == nil || b == nil {
		return ""
	}
	x, y := w.sides[0], w.sides[1]
	if a.own != b.own {
		return itself
	}
	if a.own == "" {
		i, j := x.ix.fnAt(a.File, a.Line), y.ix.fnAt(b.File, b.Line)
		if i >= 0 && j >= 0 && !slices.Equal(x.code.own(i), y.code.own(j)) {
			return itself
		}
	}
	near := func(e *oneEnd, dir string) string { // all but the tests
		l := []string{}
		for _, f := range slices.Sorted(maps.Keys(e.code.text)) {
			if !w.lang.tests(f) || w.lang.ID == "go" && path.Dir(f) != dir {
				continue
			}
			bare := slices.Clone(e.code.bare(f))
			for _, t := range e.ix.Tests {
				if t.File != f || t.Line < 1 {
					continue
				}
				end := t.Line
				if i := e.ix.fnAt(f, t.Line); i >= 0 {
					end = e.ix.Fns[i].End
				} else if s := bare[t.Line-1]; !strings.HasSuffix(s, "}") {
					for raw := e.code.lines(f); end < len(raw) && strings.TrimRight(raw[end-1], " \t") != "}"; {
						end++
					}
				}
				for n := t.Line; n <= min(end, len(bare)); n++ {
					bare[n-1] = ""
				}
			}
			l = append(l, slices.DeleteFunc(bare, func(s string) bool { return s == "" || brings.MatchString(s) })...)
		}
		slices.Sort(l)
		return strings.Join(l, "\x00")
	}
	if near(x, path.Dir(a.File)) != near(y, path.Dir(b.File)) {
		return "other code of the tests changed, which this one may use"
	}
	return ""
}

// news tells which tests are new or gone, and which don't say the same on both sides. The numbers are those of all.
func (w *workshop) news(all [][2]int) (turned map[int]bool) {
	turned = map[int]bool{}
	does := map[string]string{"passed": "passes", "failed": "fails", "skipped": "is skipped"}
	why := func(t *IndexTest) string {
		if t.Why == "" || t.Result == "passed" {
			return ""
		}
		return w.hush(": " + cut(oneLine(t.Why), 300))
	}
	for n, at := range all {
		a, b := w.test(0, at), w.test(1, at)
		say := func(is, f string, x ...any) {
			w.News = append(w.News, TestNews{cmp.Or(b, a).ID, is, fmt.Sprintf(f, x...)})
		}
		switch {
		case a == nil:
			say(isNew, "is new, and %s%s", cmp.Or(does[b.Result], "nobody knows whether it passes"), why(b))
		case b == nil:
			say(isGone, "is gone. At the base it %s", cmp.Or(does[a.Result], "is there, but didn't tell whether it passes"))
		case a.Result != b.Result && a.Result != "" && b.Result != "":
			turned[n] = a.Result != "skipped" && b.Result != "skipped"
			is, say2 := "other", b
			if b.Result == "passed" {
				is, say2 = "passes", a
			} else if b.Result == "failed" {
				is = "fails"
			}
			say(is, "%s now, and at the base it %s%s", does[b.Result], does[a.Result], why(say2))
		case a.Result == "failed":
			say("other", "fails on both sides%s", why(b))
		case !a.Told && !b.Told:
			say("other", "left no coverage on either side, so nothing is known of what it reaches%s", why(b))
		}
	}
	return
}

// choose picks the tests to record.
func (w *workshop) choose() error {
	all := w.sameTest()
	turned := w.news(all)
	if o := w.Options; o.Run != "" {
		t := ChangedTest{ID: strings.TrimSpace(o.Run + " " + o.Pkg), Why: "it was named with -run", run: [2]string{o.Run, o.Run}, pkg: [2]string{o.Pkg, o.Pkg}, at: [2]int{-1, -1}}
		for side, e := range w.sides {
			t.at[side] = e.ix.test(e.ix.testOf(o.Run, o.Pkg))
		}
		if t.at[1] >= 0 {
			t.ID = w.test(1, t.at).ID
		}
		t.Changed = w.edited(t.at)
		w.Tests, w.How = append(w.Tests, t), append(w.How, "The test was named with -run.")
		return nil
	}
	place := [2]map[int]int{{}, {}}
	for n, at := range all {
		for side, i := range at {
			if i >= 0 {
				place[side][i] = n
			}
		}
	}
	// What each test covers: changed lines, and functions that name what changed outside of functions.
	lines, users := make([]map[string]bool, len(all)), make([]map[string]bool, len(all))
	for n := range all {
		lines[n], users[n] = map[string]bool{}, map[string]bool{}
	}
	hits := func(side int, r Reach, to []map[string]bool, what string) {
		for _, h := range r.Hits {
			if h.Test >= 0 && !h.Old {
				to[place[side][h.Test]][what] = true
			}
		}
	}
	for n, f := range w.Fns {
		for k, l := range f.Lines {
			if l.Ran != "" {
				side, file := w.where(&f, l)
				hits(side, w.sides[side].ix.line(file, l.N), lines, fmt.Sprint(n, " ", k))
			}
		}
	}
	for n := range w.users {
		for side, i := range []int{w.pairs[n].a, w.pairs[n].b} {
			if i >= 0 {
				hits(side, w.sides[side].ix.reach(i), users, fmt.Sprint(n))
			}
		}
	}
	passes := func(at [2]int) int {
		a, b := w.test(0, at), w.test(1, at)
		return map[bool]int{true: 1}[(a == nil || a.Result == "passed") && b.Result == "passed"]
	}
	reaches := func(at [2]int) (n int) {
		for side := range w.sides {
			if t := w.test(side, at); t != nil {
				n = max(n, len(t.Ran))
			}
		}
		return
	}
	more := func(m, had map[string]bool) (n int) {
		for k := range m {
			if !had[k] {
				n++
			}
		}
		return
	}
	done, doneU, took := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for len(w.Tests) < w.Options.Tests {
		best, gain := -1, [3]int{}
		for n, at := range all {
			if took[n] || at[1] < 0 { // a test that is gone can't show what is different
				continue
			}
			g := [3]int{0, more(lines[n], done), more(users[n], doneU)}
			if turned[n] && len(lines[n])+len(users[n]) > 0 {
				g[0] = 1
			}
			if g == ([3]int{}) {
				continue
			}
			if best < 0 || cmp.Or(g[0]-gain[0], g[1]-gain[1], g[2]-gain[2], passes(at)-passes(all[best]), reaches(all[best])-reaches(at)) > 0 {
				best, gain = n, g
			}
		}
		if best < 0 {
			break
		}
		at := all[best]
		took[best] = true
		maps.Copy(done, lines[best])
		maps.Copy(doneU, users[best])
		t := ChangedTest{ID: w.test(1, at).ID, at: at, Changed: w.edited(at)}
		why := []string{}
		if gain[0] > 0 {
			why = append(why, "its result isn't the same on both sides")
		}
		if gain[1] > 0 {
			why = append(why, "it runs "+count(gain[1], "changed line", "changed lines")+map[bool]string{true: " that none of the tests before it runs"}[len(w.Tests) > 0])
		}
		if gain[1] == 0 && gain[2] > 0 {
			why = append(why, "it runs "+count(gain[2], "function that names", "functions that name")+" what changed outside of functions")
		}
		t.Why = strings.Join(why, ", and ")
		t.run[1], t.pkg[1] = w.sides[1].ix.runs(at[1])
		if t.run[0], t.pkg[0] = t.run[1], t.pkg[1]; at[0] >= 0 {
			t.run[0], t.pkg[0] = w.sides[0].ix.runs(at[0])
			if x := w.test(0, at).ID; x != t.ID {
				t.Was = x
			}
		}
		w.Tests = append(w.Tests, t)
	}
	able, total, only := 0, map[string]bool{}, map[string]bool{}
	for n := range all {
		if len(lines[n])+len(users[n]) > 0 {
			able++
		}
		if all[n][1] >= 0 {
			maps.Copy(total, lines[n])
		} else {
			maps.Copy(only, lines[n])
		}
	}
	if able == 0 {
		w.How = append(w.How, "No test is known that runs a changed line, so none was recorded.")
		return nil
	}
	w.How = append(w.How, fmt.Sprintf("%s recorded, of %s that can have to do with the change. %s", count(len(w.Tests), "test was", "tests were"), count(able, "test", "tests"), testsSays))
	if n := more(total, done); n > 0 {
		w.How = append(w.How, fmt.Sprintf("%s only in other tests, as no more than %d are recorded. -n takes more.", count(n, "changed line runs", "changed lines run"), w.Options.Tests))
	}
	if n := more(only, total); n > 0 {
		w.How = append(w.How, count(n, "changed line ran", "changed lines ran")+" only in tests that are gone, which aren't recorded.")
	}
	return nil
}

// where is the side and the file of a changed line.
func (w *workshop) where(f *ChangedFn, l ChangedLine) (side int, file string) {
	if l.Op == "-" {
		return 0, w.sides[0].code.fns[w.pairs[f.pair].a].File
	}
	return 1, f.File
}

// laid gives the test files that a new test needs, to lay them over the base.
func (w *workshop) laid(t *ChangedTest) (out []Change, err error) {
	if t.at[0] >= 0 || t.at[1] < 0 {
		return nil, nil
	}
	in := path.Dir(w.test(1, t.at).File)
	a, b := w.sides[0].s, w.sides[1].s
	for _, name := range slices.Sorted(maps.Keys(b.files)) {
		f, ok := b.inModule(name)
		if !ok || !w.lang.tests(f) || a.files[name] == b.files[name] || w.lang.ID == "go" && in != "." && !strings.HasPrefix(f, in+"/") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.base, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		out = append(out, Change{File: f, Data: data})
		t.Laid = append(t.Laid, f)
	}
	return out, nil
}

// inModule is the name of a copied file from the module on.
func (s *snapshot) inModule(name string) (string, bool) {
	if s.rel == "." {
		return name, true
	}
	return strings.CutPrefix(name, filepath.ToSlash(s.rel)+"/")
}

var errEdited = errors.New("the test changes files of the code, so what ran after that wasn't the code any more")

// once records a test on one side in a fresh copy.
func (w *workshop) once(side int, t *ChangedTest, over []Change) (*Trace, error) {
	if err := w.stand(side, over); err != nil {
		return nil, err
	}
	e := w.sides[side]
	r, err := take{dir: w.dir(), root: w.Root, lang: w.a.name(), pkg: t.pkg[side], run: t.run[side], title: t.ID, skip: w.Options.Skip, redact: w.Options.Redact, hides: w.Options.Hides,
		timeout: w.Options.Timeout, git: e.git(), home: e.s.root}.trace()
	if err != nil {
		return nil, err
	}
	if x := e.s.touched(w.copy, over); x != nil {
		return nil, fmt.Errorf("%w: %s", errEdited, listed(x))
	}
	for name, src := range r.Files {
		if b, err := os.ReadFile(filepath.Join(w.dir(), filepath.FromSlash(name))); err != nil || string([]rune(string(b))) != src {
			return nil, fmt.Errorf("the recording has another %s than the code. The %s adapter is wrong", name, w.a.name())
		}
	}
	return r, nil
}

// record records each test on both sides, in turns, so that what changes with time doesn't look like a difference.
func (w *workshop) record() (as, bs [][]*Trace, err error) {
	stderr := os.Stderr
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return nil, nil, err
	}
	defer null.Close()
	defer func() { os.Stderr = stderr }()
	for n := range w.Tests {
		t := &w.Tests[n]
		over, err := w.laid(t)
		if err != nil {
			return nil, nil, err
		}
		w.say("recording %s, %s on each side\n", oneLine(t.ID), count(w.Options.Times, "time", "times"))
		var runs [2][]*Trace
		os.Stderr = null // the results have what matters of it
		for range w.Options.Times {
			for side := range w.sides {
				if t.Missing[side] != "" {
					continue
				}
				r, err := w.once(side, t, map[int][]Change{0: over}[side])
				switch {
				case err != nil && w.Options.Redact != "":
					t.Missing[side] = "it can't be recorded. What it said can have values that are to be redacted"
				case err != nil:
					t.Missing[side] = cut(strings.TrimSpace(ends(err.Error())), 600)
					if side == 0 && t.at[0] < 0 && w.measured {
						t.Missing[side] = "the new test can't run with the old code: " + t.Missing[side]
					}
				case len(r.Nodes) == 0:
					t.Missing[side] = "it calls nothing that is recorded"
				default:
					runs[side] = append(runs[side], r)
				}
				if t.Missing[side] != "" {
					runs[side] = nil
				}
			}
		}
		os.Stderr = stderr
		first := [2]*Trace{}
		for side, ts := range runs {
			if ts == nil {
				w.say("  %s: %s\n", sideNames[side], t.Missing[side])
				continue
			}
			said := []string{}
			for _, r := range ts {
				if said = append(said, r.Test); r.Why != "" && t.Failed[side] == "" {
					t.Failed[side] = w.hush(cut(r.Why, 600))
				}
			}
			r := ts[0]
			r.fromCache()
			first[side] = r
			t.Said[side], t.Calls[side], t.Checks[side], t.Command = told(said), len(r.Nodes), r.Check.brief(), r.Command
		}
		as, bs = append(as, runs[0]), append(bs, runs[1])
		w.before, w.after = append(w.before, first[0]), append(w.after, first[1])
	}
	return
}

const furtherListed = 40

// judge says of each changed function what the recordings show, and which others do something else now.
func (w *workshop) judge(as, bs [][]*Trace) {
	c := &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}}
	b := w.sides[1].code
	same := map[int]map[int]int{}
	lines := func(key string) map[int]int {
		n := 0
		if _, err := fmt.Sscanf(key, "p%d", &n); err != nil {
			return nil
		}
		if same[n] == nil {
			same[n] = w.sameLines(w.pairs[n])
		}
		return same[n]
	}
	for n := range w.Tests {
		switch {
		case as[n] != nil && bs[n] != nil:
			w.Tests[n].To = c.add(n, as[n], bs[n], w.key(0), w.key(1), lines)
			w.Tests[n].Diffs = c.roots[n]
		case as[n] != nil:
			c.count(n, as[n][0], 0, w.key(0), nil)
		case bs[n] != nil:
			c.count(n, bs[n][0], 1, w.key(1), nil)
		}
	}
	if c.paths > 0 {
		w.Notes = append(w.Notes, fmt.Sprintf("Of functions with more than %d calls in a test, the path of the others (%d) wasn't compared. Their arguments and results were.", pathsCompared, c.paths))
	}
	// What ran where, whatever function it was in, and the functions without a name in others.
	ran, maybe, inner := [2]map[string]bool{{}, {}}, [2]map[string]bool{{}, {}}, map[int][]int{}
	named := [2]map[int]int{{}, {}} // the pair of a function
	for n, p := range w.pairs {
		named[0][p.a], named[1][p.b] = n, n
		f := c.fns[w.keyOf(n)]
		for side, i := range []int{p.a, p.b} {
			if i < 0 || f == nil {
				continue
			}
			file := w.sides[side].code.fns[i].File
			for l := range f.ran[side] {
				ran[side][fmt.Sprint(file, "|", l)] = true
			}
			for l := range f.maybe[side] {
				maybe[side][fmt.Sprint(file, "|", l)] = true
			}
		}
	}
	for n, p := range w.pairs {
		side, i := p.last()
		if o := w.sides[side].code.outer(i); o != i {
			m := named[side][o]
			inner[m] = append(inner[m], n)
		}
	}
	seen := func(n int) *seenFn { // with what is in it
		out := &seenFn{}
		for _, m := range append([]int{n}, inner[n]...) {
			f := c.fns[w.keyOf(m)]
			if f == nil {
				continue
			}
			for _, d := range f.diffs {
				if m != n {
					d.What = w.named(w.pairs[m].last()) + ": " + d.What
				}
				if len(out.diffs) < diffsKept {
					out.diffs = append(out.diffs, d)
				} else {
					out.others++
				}
			}
			if m == n {
				out.calls, out.alone = f.calls, f.alone
			}
			for side := range 2 {
				if f.some[side] && !out.some[side] {
					out.some[side], out.first[side] = true, f.first[side]
				}
			}
			out.others += f.others
			out.compared += f.compared
			out.unsure += f.unsure
			out.cut, out.hidden = out.cut || f.cut, out.hidden || f.hidden
			out.lost, out.odd = append(out.lost, f.lost...), append(out.odd, f.odd...)
			for _, t := range f.tests {
				if !slices.Contains(out.tests, t) {
					out.tests = append(out.tests, t)
				}
			}
		}
		slices.SortStableFunc(out.diffs, func(x, y Diff) int { return cmp.Or(strings.Compare(x.State, y.State), rankOf(x)-rankOf(y)) })
		return out
	}
	changed := map[int]bool{}
	for n := range w.Fns {
		f := &w.Fns[n]
		changed[f.pair] = true
		for k := range f.Lines {
			l := &f.Lines[k]
			if l.Ran == "" {
				continue
			}
			side, file := w.where(f, *l)
			at := fmt.Sprint(file, "|", l.N)
			switch {
			case ran[side][at]:
				l.Ran, l.Why = "recorded", ""
			case maybe[side][at] && l.Ran != "tested":
				l.Ran, l.Why = unknown, "the recording doesn't tell whether it ran"
			}
			w.Count.All++
			switch l.Ran {
			case "recorded":
				w.Count.Recorded++
			case "tested":
				w.Count.Tested++
			case "start":
				w.Count.Start++
			case notRun:
				w.Count.Unrun++
			default:
				w.Count.Unknown++
			}
		}
		w.state(f, seen(f.pair))
	}
	for n, p := range w.pairs {
		if changed[n] || p.a < 0 || p.b < 0 || b.outer(p.b) != p.b || w.lang.tests(b.fns[p.b].File) {
			continue
		}
		s := seen(n)
		if !slices.ContainsFunc(s.diffs, func(d Diff) bool { return d.State == unlike }) {
			continue
		}
		g := b.fns[p.b]
		f := ChangedFn{Name: w.named(1, p.b), File: g.File, Line: g.Line, pair: n}
		w.state(&f, s)
		w.Further = append(w.Further, f)
	}
	slices.SortStableFunc(w.Further, func(f, g ChangedFn) int { return rankOf(f.Diffs[0]) - rankOf(g.Diffs[0]) }) // what it gives back tells more than what it got
	if n := len(w.Further) - furtherListed; n > 0 {
		w.Further, w.Beyond = w.Further[:furtherListed], n
	}
}

// last is the place of a pair after, or before if it's gone.
func (p fnPair) last() (side, fn int) {
	if p.b < 0 {
		return 0, p.a
	}
	return 1, p.b
}

// sameLines gives the lines that a function has on both sides, from before to after.
func (w *workshop) sameLines(p fnPair) map[int]int {
	a, b := w.sides[0].code, w.sides[1].code
	m, old := map[int]int{}, 0
	for _, d := range align(a.part(p.a), b.part(p.b), false) {
		if d.Op != "+" {
			old++
		}
		if d.Op == "" {
			m[a.fns[p.a].Line+old-1] = b.fns[p.b].Line + d.N - 1
		}
	}
	return m
}

func (w *workshop) keyOf(n int) string {
	switch p := w.pairs[n]; {
	case p.a < 0:
		return fmt.Sprint("b", n)
	case p.b < 0:
		return fmt.Sprint("a", n)
	}
	return fmt.Sprint("p", n)
}

// rankOf is the order in which differences are told.
func rankOf(d Diff) int {
	return slices.Index([]string{"error", "result", "after", "calls", "order", "path", "rounds", "argument"}, d.Kind)
}

// reachedBy is what the index says of a function, on both sides together.
func (w *workshop) reachedBy(f *ChangedFn) (state string, tests []string) {
	if !w.measured {
		return unknown, nil
	}
	var all []string
	for side, i := range []int{w.pairs[f.pair].a, w.pairs[f.pair].b} {
		if i < 0 {
			continue
		}
		ix := w.sides[side].ix
		r := ix.reach(i)
		if all = append(all, r.State); r.State == unknown {
			f.More = append(f.More, fmt.Sprintf("in the %s it isn't known which tests run it: %s", sideNames[side], r.Why))
		}
		for _, h := range r.Hits {
			if h.Test >= 0 && !h.Old && !slices.Contains(tests, ix.Tests[h.Test].ID) {
				tests = append(tests, ix.Tests[h.Test].ID)
			}
		}
	}
	for _, x := range []string{reached, unknown, atStart} {
		if slices.Contains(all, x) {
			return x, tests
		}
	}
	return unreached, tests
}

// state says what is known of a function, and how much that is.
func (w *workshop) state(f *ChangedFn, s *seenFn) {
	f.Calls, f.Diffs, f.Others = s.calls, s.diffs, s.others
	ids := []string{}
	for _, t := range s.tests {
		ids = append(ids, w.Tests[t].ID)
	}
	in := listed(ids)
	missing := 0
	for _, l := range f.Lines {
		if l.Ran != "" && l.Ran != "recorded" {
			missing++
		}
	}
	lack := "."
	if missing > 0 {
		lack = fmt.Sprintf(". %s of it didn't run there.", count(missing, "changed line", "changed lines"))
	}
	unseen := func() {
		st, tests := w.reachedBy(f)
		f.Tests = tests
		switch st {
		case reached:
			f.State, f.Says = unrecorded, "Only tests that weren't recorded run it: "+listed(tests)+"."
		case unreached:
			f.State, f.Says = notRun, "No test runs it."
		case atStart:
			f.State, f.Says = unknown, "It only runs before or after the tests, which isn't compared."
		default:
			f.State, f.Says = unknown, "It isn't known whether a test runs it."
		}
	}
	for _, side := range []int{0, 1} {
		if s.some[side] {
			d := s.first[side]
			f.First = &d
		}
	}
	has := func(state string) bool {
		return slices.ContainsFunc(s.diffs, func(d Diff) bool { return d.State == state })
	}
	switch is := f.State; {
	case is == isNew || is == isGone:
		n := s.calls[map[string]int{isNew: 1}[is]]
		if unseen(); n > 0 {
			f.Says = fmt.Sprintf("It was called %s in %s%s", calledTimes(n), in, lack)
			f.Tests = nil
		}
		f.State = is
	case has(unlike):
		f.State, f.Says = unlike, "It differs in "+in+lack
	case s.calls[0]+s.calls[1] == 0:
		unseen()
	case s.calls[0] == 0:
		f.State, f.Says = unknown, fmt.Sprintf("It ran only after the change, %s in %s, so there is nothing to compare.", calledTimes(s.calls[1]), in)
	case s.calls[1] == 0:
		f.State, f.Says = unknown, fmt.Sprintf("It ran only before the change, %s in %s, so there is nothing to compare.", calledTimes(s.calls[0]), in)
	case s.compared == 0:
		f.State, f.Says = unknown, "It ran in "+in+", but none of its calls could be compared."
	case s.lost != nil || s.unsure > 0:
		f.State, f.Says = unknown, fmt.Sprintf("No difference was seen in the %s that could be compared, in %s, but others couldn't be%s", count(s.compared, "call", "calls"), in, lack)
	case has(varies):
		f.State, f.Says = varies, "Only what varies between runs of the same code isn't the same, in "+in+lack
	default:
		f.State, f.Says = sameSeen, fmt.Sprintf("No difference was seen in %s, in %s%s", count(s.compared, "call", "calls"), in, lack)
	}
	f.More = append(append(f.More, s.lost...), s.odd...)
	if s.unsure > 0 {
		f.More = append(f.More, count(s.unsure, "call isn't", "calls aren't")+" there in every run of the same code, so nothing was compared for that")
	}
	if s.lost == nil && s.compared > 0 && s.alone != [2]int{} {
		f.More = append(f.More, fmt.Sprintf("of its calls, %d are only there before the change and %d only after it", s.alone[0], s.alone[1]))
	}
	if s.cut {
		f.More = append(f.More, "some values are cut where the recording cuts them, so nobody can tell whether the rest is the same")
	}
	if s.hidden {
		f.More = append(f.More, "some values are redacted, so nobody can tell whether they are the same")
	}
}

// others lists the files that aren't code in functions of the module, and the submodules.
func (w *workshop) others() {
	a, b := w.sides[0], w.sides[1]
	names, subs, filters := map[string]bool{}, map[string]bool{}, false
	for _, e := range w.sides {
		for name := range e.subs {
			subs[name] = true
		}
		for name := range e.s.files {
			names[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(subs)) {
		is := "this submodule is on both sides as it is checked out here"
		if x, y := a.subs[name], b.subs[name]; x != "" && y != "" && x != y {
			is = fmt.Sprintf("this submodule went from %s to %s. That isn't looked at: both sides have it as it is checked out here", x[:10], y[:10])
		}
		w.Notes = append(w.Notes, name+": "+is)
	}
	read := func(e *oneEnd, name string) string {
		s, err := os.ReadFile(filepath.Join(e.s.base, filepath.FromSlash(name)))
		if err != nil {
			return err.Error() + e.s.base
		}
		return strings.ReplaceAll(string(s), "\r\n", "\n") // as a checkout can write it
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if path.Base(name) == ".gitattributes" && strings.Contains(read(b, name), "filter=") {
			filters = true
		}
		x, y := a.s.files[name], b.s.files[name]
		if x == y || x != "" && y != "" && read(a, name) == read(b, name) || slices.ContainsFunc(slices.Collect(maps.Keys(subs)), func(s string) bool { return strings.HasPrefix(name, s+"/") }) {
			continue
		}
		f := ChangedFile{File: name, Is: "changed", Kind: "other"}
		if x == "" {
			f.Is = isNew
		} else if y == "" {
			f.Is = isGone
		}
		in, ok := b.s.inModule(name)
		_, x2 := a.code.text[in]
		_, y2 := b.code.text[in]
		switch {
		case !ok:
		case w.lang.tests(in):
			f.File, f.Kind = in, "test"
		case x2 || y2:
			if f.File, f.Kind = in, "source"; w.moved[in] != "" { // told with the new name
				continue
			}
			for was, is := range w.moved {
				if is == in {
					f.Is, f.Was = "renamed", was
				}
			}
			f.Why = cmp.Or(b.ix.Files[in].Why, a.ix.Files[in].Why)
		default:
			f.File = in
		}
		if f.Kind != "source" && ok {
			for _, e := range w.sides {
				for _, t := range e.ix.Tests {
					if t.Told && t.Inputs < len(e.ix.Inputs) && (slices.Contains(e.ix.Inputs[t.Inputs], "f "+in) || slices.Contains(e.ix.Inputs[t.Inputs], "x "+in)) && !slices.Contains(f.Tests, t.ID) {
						f.Tests = append(f.Tests, t.ID)
					}
				}
			}
		}
		if f.Kind == "other" && buildFile().MatchString(name) {
			f.Why = "it decides what is built, so any function can do something else for that"
		}
		w.Files = append(w.Files, f)
	}
	if filters {
		w.Notes = append(w.Notes, "The repository uses filters of git, such as for large files. They aren't run, so on a side that is a commit such files are as git stores them.")
	}
}
