package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Which tests are recorded, their recordings, and what those say of each changed function.

const testsSays = "Chosen are few tests that together run every changed line that any test runs, and read every changed file that any test reads: first those whose result turned, then those that are there on both sides, as only they compare, and of these the one that adds most lines. Of equal ones it is one that passes on both sides, then the one that reaches the fewest functions."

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
		return w.hush(": " + cut(inOneLine(t.Why), 300))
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
		case a.Result != "" && b.Result == "":
			say("other", "%s at the base, and nobody knows what it does now%s", does[a.Result], why(b))
		case a.Result == "" && b.Result != "":
			say("other", "%s now, and nobody knows what it does at the base%s", does[b.Result], why(a))
		case a.Result == "failed" && b.Result == "failed":
			say("other", "fails on both sides%s", why(b))
		case !a.Told && !b.Told:
			say("other", "left no coverage on either side, so nothing is known of what it reaches%s", why(b))
		}
	}
	return
}

// picking is how the tests to record are picked, one after another.
type picking struct {
	all    [][2]int
	turned map[int]bool
	covers [3][]map[string]bool // by test: the changed lines that it runs, the functions that name what changed outside of functions, and the changed files that it reads
	took   []int                // by test in Tests
	lost   map[int]bool         // those with a side that couldn't be recorded: they show no difference
	built  map[int]bool         // by test: what it runs is built in another way now, so all of it can differ
}

// choose finds what each test covers. more then picks them.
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
	p := &picking{all: all, turned: turned, lost: map[int]bool{}}
	w.pick = p
	place := [2]map[int]int{{}, {}}
	for k := range p.covers {
		p.covers[k] = make([]map[string]bool, len(all))
	}
	for n, at := range all {
		for side, i := range at {
			if i >= 0 {
				place[side][i] = n
			}
		}
		for k := range p.covers {
			p.covers[k][n] = map[string]bool{}
		}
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
				hits(side, w.sides[side].ix.line(file, l.N), p.covers[0], fmt.Sprint(n, " ", k))
			}
		}
	}
	for n := range w.users {
		for side, i := range []int{w.pairs[n].a, w.pairs[n].b} {
			if i >= 0 {
				hits(side, w.sides[side].ix.reach(i), p.covers[1], fmt.Sprint(n))
			}
		}
	}
	p.built = map[int]bool{}
	for n, at := range all {
		for side := range w.sides {
			if t := w.test(side, at); t != nil && w.rebuilt[t.Group] {
				p.built[n] = true
			}
		}
	}
	for f := range w.data {
		for n, at := range all {
			for side, e := range w.sides {
				if t := w.test(side, at); t != nil && e.reads(t, f) {
					p.covers[2][n][f] = true
				}
			}
		}
	}
	return nil
}

// concerned tells whether a test can have to do with the change.
func (p *picking) concerned(n int) bool {
	return p.built[n] || len(p.covers[0][n])+len(p.covers[1][n])+len(p.covers[2][n]) > 0
}

// able counts the tests that can have to do with the change.
func (p *picking) able() (n int) {
	for i := range p.all {
		if p.concerned(i) {
			n++
		}
	}
	return
}

func uncovered(m, had map[string]bool) (n int) {
	for k := range m {
		if !had[k] {
			n++
		}
	}
	return
}

// covered is what the tests cover that were picked and can show a difference.
func (p *picking) covered(k int) map[string]bool {
	out := map[string]bool{}
	for _, n := range p.took {
		if !p.lost[n] {
			maps.Copy(out, p.covers[k][n])
		}
	}
	return out
}

// more picks the next test, unless there are enough or none adds anything. For one that couldn't be recorded another one can stand in.
func (w *workshop) more() bool {
	p := w.pick
	if p == nil || len(p.took)-len(p.lost) >= w.Options.Tests || len(p.took) >= 2*w.Options.Tests {
		return false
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
	done := [3]map[string]bool{p.covered(0), p.covered(1), p.covered(2)}
	ran := map[int]bool{}
	for _, n := range p.took {
		if t := w.test(1, p.all[n]); t != nil {
			for _, r := range t.Ran {
				ran[r[0]] = true
			}
		}
	}
	best, gain := -1, [6]int{}
	for n, at := range p.all {
		if slices.Contains(p.took, n) || at[1] < 0 { // a test that is gone can't show what is different
			continue
		}
		g := [6]int{0, 0, uncovered(p.covers[0][n], done[0]), uncovered(p.covers[1][n], done[1]), uncovered(p.covers[2][n], done[2])}
		if p.built[n] { // then the more it runs that none before it ran, the better
			g[5] = 1
			for _, r := range w.test(1, at).Ran {
				if !ran[r[0]] {
					g[5]++
				}
			}
		}
		if p.turned[n] && p.concerned(n) {
			g[0] = 1
		}
		if g == ([6]int{}) {
			continue
		}
		if at[0] >= 0 {
			g[1] = 1
		}
		if best < 0 || cmp.Or(slices.Compare(g[:], gain[:]), passes(at)-passes(p.all[best]), reaches(p.all[best])-reaches(at)) > 0 {
			best, gain = n, g
		}
	}
	if best < 0 {
		return false
	}
	at := p.all[best]
	t := ChangedTest{ID: w.test(1, at).ID, at: at, Changed: w.edited(at)}
	why := []string{}
	if gain[0] > 0 {
		why = append(why, "its result isn't the same on both sides")
	}
	if gain[2] > 0 {
		why = append(why, "it runs "+count(gain[2], "changed line", "changed lines")+map[bool]string{true: " that none of the tests before it runs"}[len(p.took) > 0])
	}
	if gain[2] == 0 && gain[3] > 0 {
		why = append(why, "it runs "+count(gain[3], "function that names", "functions that name")+" what changed outside of functions")
	}
	if gain[4] > 0 {
		l := []string{}
		for _, f := range slices.Sorted(maps.Keys(p.covers[2][best])) {
			if !done[2][f] {
				l = append(l, f)
			}
		}
		why = append(why, "it reads "+map[bool]string{true: "a changed file", false: "changed files"}[len(l) == 1]+": "+listed(l))
	}
	if gain[5] > 0 && gain[2]+gain[3]+gain[4] == 0 {
		why = append(why, w.buildsSay())
	}
	p.took = append(p.took, best)
	t.Why = strings.Join(why, ", and ")
	t.run[1], t.pkg[1] = w.sides[1].ix.runs(at[1])
	if t.run[0], t.pkg[0] = t.run[1], t.pkg[1]; at[0] >= 0 {
		t.run[0], t.pkg[0] = w.sides[0].ix.runs(at[0])
		if x := w.test(0, at).ID; x != t.ID {
			t.Was = x
		}
	}
	w.Tests = append(w.Tests, t)
	return true
}

func (w *workshop) buildsSay() string {
	return allListed(w.builds) + map[bool]string{true: " changed, which decides what is built", false: " changed, which decide what is built"}[len(w.builds) == 1]
}

// chosen says how the tests were picked and what they leave out.
func (w *workshop) chosen() {
	p := w.pick
	if p == nil {
		return
	}
	able, total, only := p.able(), map[string]bool{}, map[string]bool{}
	for n := range p.all {
		if p.all[n][1] >= 0 {
			maps.Copy(total, p.covers[0][n])
		} else {
			maps.Copy(only, p.covers[0][n])
		}
	}
	switch {
	case w.builds == nil:
	case w.lang.ID == "python":
		w.How = append(w.How, allListed(w.builds)+" changed, but both sides ran with the packages that are installed here. What other versions of them do isn't seen.")
	case len(w.rebuilt) == 0:
		w.How = append(w.How, allListed(w.builds)+" changed, but all tests are still built with the same versions of the same modules.")
	}
	if able == 0 {
		s := "No test is known that has to do with the change, so none was recorded."
		if slices.ContainsFunc(w.sides[:], func(e *oneEnd) bool {
			return slices.ContainsFunc(slices.Collect(maps.Keys(e.ix.Groups)), func(g string) bool { return e.ix.broken(g) != "" })
		}) {
			s = "Of the tests that can run, none is known that has to do with the change, so none was recorded."
		}
		w.How = append(w.How, s)
		return
	}
	w.How = append(w.How, fmt.Sprintf("%s recorded, of %s that can have to do with the change. %s", count(len(w.Tests), "test was", "tests were"), count(able, "test", "tests"), testsSays))
	if n := len(p.built); n > 0 {
		s := ". Tests were added for that, first those that run the most functions which none before them ran."
		if n > len(w.Tests) {
			s = fmt.Sprintf(", so any test can differ for that, also those that weren't recorded. Up to %d are, and those that were added for this are the ones that run the most functions which none before them ran. -n takes more.", w.Options.Tests)
		}
		w.How = append(w.How, w.buildsSay()+s)
	}
	done := map[string]bool{}
	for _, n := range p.took {
		maps.Copy(done, p.covers[0][n])
	}
	if n := uncovered(total, done); n > 0 {
		w.How = append(w.How, fmt.Sprintf("%s only in other tests, as no more than %d are recorded. -n takes more.", count(n, "changed line runs", "changed lines run"), w.Options.Tests))
	}
	if n := uncovered(only, total); n > 0 {
		w.How = append(w.How, count(n, "changed line ran", "changed lines ran")+" only in tests that are gone, which aren't recorded.")
	}
}

// where is the side and the file of a changed line.
func (w *workshop) where(f *ChangedFn, l ChangedLine) (side int, file string) {
	if l.Op == "-" {
		return 0, w.sides[0].code.fns[w.pairs[f.pair].a].File
	}
	return 1, f.File
}

// laid gives the test files that a new test needs, to lay them over the base. Those of the base that the head doesn't have any more go
// away for that: they can declare the same as a file that has another name now.
func (w *workshop) laid(t *ChangedTest) (s *snapshot, out []Change, err error) {
	a, b := w.sides[0].s, w.sides[1].s
	if t.at[0] >= 0 || t.at[1] < 0 {
		return a, nil, nil
	}
	in := path.Dir(w.test(1, t.at).File)
	needs := func(f string) bool {
		return w.lang.tests(f) && (w.lang.ID != "go" || in == "." || strings.HasPrefix(f, in+"/"))
	}
	for _, name := range slices.Sorted(maps.Keys(b.files)) {
		f, ok := b.inModule(name)
		if !ok || !needs(f) || a.files[name] == b.files[name] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.base, filepath.FromSlash(name)))
		if err != nil {
			return nil, nil, err
		}
		out = append(out, Change{File: f, Data: data})
		t.Laid = append(t.Laid, f)
	}
	like := *a
	like.files = maps.Clone(a.files)
	for _, name := range slices.Sorted(maps.Keys(a.files)) {
		if f, ok := a.inModule(name); ok && needs(f) && b.files[name] == "" {
			delete(like.files, name)
			t.Laid = append(t.Laid, "and without "+f)
		}
	}
	return &like, out, nil
}

// inModule is the name of a copied file from the module on.
func (s *snapshot) inModule(name string) (string, bool) {
	if s.rel == "." {
		return name, true
	}
	return strings.CutPrefix(name, filepath.ToSlash(s.rel)+"/")
}

var complaint = regexp.MustCompile(`(?m)^\S+\.\w+:\d+(:\d+)?: .+$`)

var errEdited = errors.New("the test changes files of the code, so what ran after that wasn't the code any more")

// once records a test on one side in a fresh copy.
func (w *workshop) once(side int, t *ChangedTest, s *snapshot, over []Change) (*Trace, error) {
	if err := w.stand(s, over); err != nil {
		return nil, err
	}
	e := w.sides[side]
	r, err := take{dir: w.dir(), root: w.Root, lang: w.a.name(), pkg: t.pkg[side], run: t.run[side], title: t.ID, skip: w.Options.Skip, redact: w.Options.Redact, hides: w.Options.Hides, again: &readied{s.sum(over), w.made},
		timeout: w.Options.Timeout, git: e.git(), home: e.s.root}.trace()
	if err != nil {
		return nil, err
	}
	if x := s.touched(w.copy, over); x != nil {
		return nil, fmt.Errorf("%w: %s", errEdited, listed(x))
	}
	for name, src := range r.Files {
		if b, err := os.ReadFile(filepath.Join(w.dir(), filepath.FromSlash(name))); err != nil || string([]rune(string(b))) != src {
			return nil, fmt.Errorf("the recording has another %s than the code. The %s adapter is wrong", name, w.a.name())
		}
	}
	return r, nil
}

// record records each test on both sides.
func (w *workshop) record() (as, bs [][]*Trace, err error) {
	for n := 0; n < len(w.Tests) || w.more(); n++ {
		t := &w.Tests[n]
		most := len(w.Tests) // with -run it is one
		if w.pick != nil {
			most = max(min(w.Options.Tests+len(w.pick.lost), w.pick.able()), n+1)
		}
		w.say("recording test %d of at most %d, %s on each side: %s\n", n+1, most, count(w.Options.Times, "time", "times"), oneLine(t.ID))
		var runs [2][]*Trace
		if err := w.repeat(t, w.Options.Times, &runs); err != nil {
			return nil, nil, err
		}
		if p := w.pick; p != nil && (runs[0] == nil || runs[1] == nil) {
			p.lost[p.took[n]] = true
		}
		first := [2]*Trace{}
		for side, ts := range runs {
			if ts == nil {
				w.say("  %s: %s\n", sideNames[side], t.Missing[side])
				continue
			}
			first[side] = ts[0]
		}
		as, bs = append(as, runs[0]), append(bs, runs[1])
		w.before, w.after = append(w.before, first[0]), append(w.after, first[1])
	}
	w.chosen()
	for side, name := range sideNames {
		if len(w.Tests) > 0 && !slices.ContainsFunc(w.Tests, func(t ChangedTest) bool { return t.Missing[side] == "" }) {
			if side == 0 && w.measured && w.Tests[0].at[1] >= 0 && !slices.ContainsFunc(w.Tests, func(t ChangedTest) bool { return t.at[0] >= 0 || t.Missing[1] != "" }) {
				w.How = append(w.How, map[bool]string{true: "The recorded test is new and doesn't", false: "The recorded tests are new and don't"}[len(w.Tests) == 1]+" run with the old code, so there is nothing to compare.")
				continue
			}
			w.Warn = append(w.Warn, fmt.Sprintf("No test could be recorded in the %s, so nothing is compared. Of the first it says: %s", name, inOneLine(w.Tests[0].Missing[side])))
		}
	}
	return
}

// repeat records a test some times on both sides, in turns, so that what changes with time doesn't look like a difference.
func (w *workshop) repeat(t *ChangedTest, times int, runs *[2][]*Trace) error {
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer null.Close()
	t.Laid = nil
	base, over, err := w.laid(t)
	if err != nil {
		return err
	}
	stderr := os.Stderr
	defer func() { os.Stderr = stderr }()
	os.Stderr = null // the results have what matters of it
	for n := range times {
		for k := range w.sides {
			side := (k + n) % 2 // or what is another way each time, such as a cache that is filled and emptied, looks like a difference
			e := w.sides[side]
			if t.Missing[side] != "" {
				continue
			}
			s, lay := e.s, []Change(nil)
			if side == 0 {
				s, lay = base, over
			}
			r, err := w.once(side, t, s, lay)
			if no := w.still(); no != nil {
				return no
			}
			switch {
			case err != nil && w.Options.Redact != "":
				t.Missing[side] = "it can't be recorded. What it said can have values that are to be redacted"
			case err != nil:
				said := strings.TrimSpace(ends(err.Error()))
				t.Missing[side] = cut(said, 600)
				if side == 0 && t.at[0] < 0 && w.measured {
					if m := complaint.FindString(said); m != "" { // what a compiler says first tells enough
						t.Missing[side] = cut(strings.TrimSpace(m), 300)
					}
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
	t.Runs += times
	for side, ts := range runs {
		if ts == nil {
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
		t.Said[side], t.Calls[side], t.Checks[side], t.Command = told(said), len(r.Nodes), r.Check.brief(), r.Command
	}
	return nil
}

const sureTimes = 7 // on each side. Something with two outcomes that are equally likely then looks like a change once in 2^13 times

// confirm records those tests again that show a difference, as with a few runs chance can look like one. Only what holds in all runs stays.
func (w *workshop) confirm(as, bs [][]*Trace) error {
	more := sureTimes - w.Options.Times
	var again []int
	for n := range w.Tests {
		if as[n] == nil || bs[n] == nil {
			continue
		}
		c := w.comparison()
		c.add(n, as[n], bs[n], w.key(0), w.key(1), w.lines())
		if !slices.ContainsFunc(c.roots[n], func(d Diff) bool { return d.State == unlike }) && !slices.ContainsFunc(slices.Collect(maps.Values(c.fns)), func(f *seenFn) bool { return len(f.unlikeIn) > 0 }) {
			continue
		}
		again = append(again, n)
	}
	if more > 0 && again != nil {
		w.say("%s: running that %s more on each side, to rule out chance\n", count(len(again), "test shows a difference", "tests show a difference"), count(more, "time", "times"))
	}
	for k, n := range again {
		if more <= 0 {
			break
		}
		w.say("  %d of %d: %s\n", k+1, len(again), oneLine(w.Tests[n].ID))
		runs := [2][]*Trace{as[n], bs[n]}
		if err := w.repeat(&w.Tests[n], more, &runs); err != nil {
			return err
		}
		as[n], bs[n] = runs[0], runs[1]
		for side, l := range []*[]*Trace{&w.before, &w.after} {
			if runs[side] == nil { // it can't be compared then, and nor can what was seen
				(*l)[n] = nil
			}
		}
	}
	if again != nil {
		k := max(sureTimes, w.Options.Times)
		w.How = append(w.How, fmt.Sprintf("Tests with a difference ran %d times on each side, and only what held each time is told as one. Chance can still look like that: something that comes out one way or the other like a coin does it once in %d times. -times makes it rarer.", k, 1<<min(2*k-1, 40)))
	}
	for i := range w.News {
		for n, t := range w.Tests {
			if t.ID == w.News[i].ID && as[n] != nil && bs[n] != nil && (w.News[i].Is == "fails" || w.News[i].Is == "passes" || w.News[i].Is == "other") {
				w.News[i].Says += fmt.Sprintf(". Recorded, it %s at the base and %s in the head", t.Said[0], t.Said[1])
			}
		}
	}
	return nil
}

func (w *workshop) comparison() *comparison {
	return &comparison{fns: map[string]*seenFn{}, roots: map[int][]Diff{}, types: renamedTypes(w.sides[0].code, w.sides[1].code), generic: w.sides[1].code.generics()}
}

// lines gives for a pair of functions the lines that both have.
func (w *workshop) lines() func(key string) map[int]int {
	same := map[int]map[int]int{}
	return func(key string) map[int]int {
		n := 0
		if _, err := fmt.Sscanf(key, "p%d", &n); err != nil {
			return nil
		}
		if same[n] == nil {
			same[n] = w.sameLines(w.pairs[n])
		}
		return same[n]
	}
}

const furtherListed = 40

// judge says of each changed function what the recordings show, and which others do something else now.
func (w *workshop) judge(as, bs [][]*Trace) {
	c, lines, b := w.comparison(), w.lines(), w.sides[1].code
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
		out := &seenFn{in: map[int]bool{}, unlikeIn: map[int]bool{}}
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
			maps.Copy(out.in, f.in)
			maps.Copy(out.unlikeIn, f.unlikeIn)
			out.pathless += f.pathless
			for side := range 2 {
				out.rest[side] += f.rest[side]
			}
			out.errs = out.errs || f.errs
			for _, p := range f.bare {
				if m != n {
					p = w.named(w.pairs[m].last()) + ": " + p
				}
				if !slices.Contains(out.bare, p) {
					out.bare = append(out.bare, p)
				}
			}
			for _, t := range f.types {
				if !slices.Contains(out.types, t) {
					out.types = append(out.types, t)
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
	recorded := [2]map[int]bool{{}, {}} // tests of the index
	for n, t := range w.Tests {
		for side, l := range [][][]*Trace{as, bs} {
			if l[n] != nil && t.at[side] >= 0 {
				recorded[side][t.at[side]] = true
			}
		}
	}
	hidden := 0
	for _, f := range c.fns {
		if f.hidden {
			hidden++
		}
	}
	if hidden > 0 {
		why := ""
		if w.Options.Hides != nil {
			why = " Some of these names were given before, for this file or for recordings in the index."
		}
		w.Warn = append(w.Warn, fmt.Sprintf("In %s some values are redacted, so they weren't compared and can differ unseen: -redact %s.%s", count(hidden, "function", "functions"), inShell(w.Options.Redact), why))
	}
	changed := map[int]bool{}
	for n := range w.Fns {
		f := &w.Fns[n]
		changed[f.pair] = true
		s := seen(f.pair)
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
			case l.Ran == "tested": // the index knows that a piece of code began, and the recording how far it got
				others, some := false, false
				r := w.sides[side].ix.line(file, l.N)
				for _, h := range r.Hits {
					if h.Test >= 0 && recorded[side][h.Test] {
						some = true
					} else if !h.Old {
						others = true
					}
				}
				switch {
				case some && s.rest[side] > 0:
					l.Ran, l.Why = unknown, "it may have run in a call that was only counted"
				case others:
				case some && maybe[side][at]:
					l.Ran, l.Why = unknown, "the recording doesn't tell whether it ran"
				case some && w.doubt(side, r) != "":
					l.Ran, l.Why = unknown, "in the recorded tests an error or the like left the code before this line, and "+w.doubt(side, r)
				case some:
					l.Ran, l.Why = notRun, "a test began the code that it is in, but an error or the like left that before this line"
				}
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
		w.state(f, s)
		f.unfold()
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

// unfold adds the lines to the diff that a difference is about, with one on each side.
func (f *ChangedFn) unfold() {
	named := map[int]bool{}
	for _, d := range f.Diffs {
		for _, x := range append([]Diff{d}, d.So...) {
			if x.Kind == "path" || x.Kind == "rounds" {
				for _, l := range x.lines {
					named[l-1], named[l], named[l+1] = true, true, true
				}
			}
		}
	}
	var out []ChangedLine
	k := 0
	for _, d := range f.all {
		switch {
		case k < len(f.Lines) && f.Lines[k].Op == d.Op && f.Lines[k].T == d.T && (d.Op == "-" || f.Lines[k].N == d.N):
			out = append(out, f.Lines[k])
			k++
		case d.Op == "" && named[d.N]:
			out = append(out, ChangedLine{DiffLine: d})
		}
	}
	if k == len(f.Lines) && f.all != nil {
		f.Lines = out
	}
}

// doubt says why other tests than those that are known to can run a place, or nothing.
func (w *workshop) doubt(side int, r Reach) string {
	ix := w.sides[side].ix
	if r.Fn < 0 {
		return "it isn't known which others run it"
	}
	f, k := ix.Fns[r.Fn], ix.knows()
	switch gaps := ix.gapsOf(f); {
	case gaps != "":
		return "not all tests are known: " + gaps
	case r.Maybe != nil:
		return "the coverage can't tell whether " + count(len(r.Maybe), "more test runs", "more tests run") + " it"
	case ix.Unlisted:
		return "there may be new tests"
	case k.missing > 0:
		return "of " + count(k.missing, "test", "tests") + " it isn't known: " + k.missingSay
	case k.blind != nil:
		return "what the tests of " + listed(k.blind) + " read before they begin isn't known"
	case k.starts[f.Pkg] != "":
		return "what a program does that a test starts isn't seen"
	}
	return ""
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
	return slices.Index([]string{"error", "result", "type", "after", "calls", "order", "path", "rounds", "argument"}, d.Kind)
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
	if f.broken {
		return
	}
	names := func(l []int) string {
		ids := []string{}
		for _, t := range l {
			ids = append(ids, w.Tests[t].ID)
		}
		return listed(ids)
	}
	in := names(s.tests)
	if s.compared > 0 { // the others show nothing of what is different
		in = names(slices.Sorted(maps.Keys(s.in)))
	}
	missing, blank := 0, 0
	for _, l := range f.Lines {
		if l.Ran == unknown {
			blank++
		} else if l.Ran != "" && l.Ran != "recorded" {
			missing++
		}
	}
	lack := "."
	if missing > 0 {
		lack += fmt.Sprintf(" %s of it didn't run there.", count(missing, "changed line", "changed lines"))
	}
	if blank > 0 {
		lack += fmt.Sprintf(" Of %s of it that isn't known.", count(blank, "changed line", "changed lines"))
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
		var same []int
		for t := range s.in {
			if !s.unlikeIn[t] {
				same = append(same, t)
			}
		}
		if slices.Sort(same); same != nil {
			lack = ", but not in " + names(same) + lack
		}
		f.State, f.Says = unlike, "It differs in "+names(slices.Sorted(maps.Keys(s.unlikeIn)))+lack
	case s.calls[0]+s.calls[1] == 0:
		unseen()
	case s.calls[0] == 0:
		f.State, f.Says = unknown, fmt.Sprintf("It ran only after the change, %s in %s, so there is nothing to compare.", calledTimes(s.calls[1]), in)
	case s.calls[1] == 0:
		f.State, f.Says = unknown, fmt.Sprintf("It ran only before the change, %s in %s, so there is nothing to compare.", calledTimes(s.calls[0]), in)
	case s.compared == 0:
		f.State, f.Says = unknown, "It ran in "+in+", but none of its calls could be compared."
	case s.rest != [2]int{}:
		f.State, f.Says = unknown, fmt.Sprintf("No difference was seen in the %s that could be compared, in %s, but there were more, which were only counted%s", count(s.compared, "call", "calls"), in, lack)
	case s.lost != nil || s.unsure > 0:
		f.State, f.Says = unknown, fmt.Sprintf("No difference was seen in the %s that could be compared, in %s, but others couldn't be%s", count(s.compared, "call", "calls"), in, lack)
	case has(varies):
		f.State, f.Says = varies, "Only what varies between runs of the same code isn't the same, in "+in+lack
	default:
		f.State, f.Says = sameSeen, fmt.Sprintf("No difference was seen in %s, in %s%s", count(s.compared, "call", "calls"), in, lack)
	}
	f.More = append(append(append(f.More, s.lost...), s.odd...), s.types...)
	if s.rest != [2]int{} {
		f.More = append(f.More, fmt.Sprintf("with many calls only the first are recorded. %d more before and %d more after were counted, and nobody knows what they did", s.rest[0], s.rest[1]))
	}
	if s.pathless > 0 {
		f.More = append(f.More, fmt.Sprintf("of %s only arguments and results were compared, not which lines ran", count(s.pathless, "call", "calls")))
	}
	if s.unsure > 0 {
		f.More = append(f.More, count(s.unsure, "call isn't", "calls aren't")+" there in every run of the same code, so nothing was compared for that")
	}
	if s.lost == nil && s.compared > 0 && s.alone != [2]int{} {
		f.More = append(f.More, fmt.Sprintf("of its calls, %d are only there before the change and %d only after it", s.alone[0], s.alone[1]))
	}
	if f.State != unlike && s.bare != nil {
		f.More = append(f.More, fmt.Sprintf("the recording doesn't tell the whole type of %s, so it can be of another type now with the same text", listed(s.bare)))
	}
	if f.State != unlike && s.errs {
		f.More = append(f.More, "only the text of errors is compared, so they can be of another type now, or wrap others")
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
	subs, filters := map[string]bool{}, false
	there := func(s *snapshot, name string) bool { return s.files[name] != "" || s.points[name] != "" }
	for _, e := range w.sides {
		for name := range e.subs {
			subs[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(subs)) {
		is := "this submodule is on both sides as it is checked out here"
		if x, y := a.subs[name], b.subs[name]; x != "" && y != "" && x != y {
			is = fmt.Sprintf("this submodule went from %s to %s. That isn't looked at: both sides have it as it is checked out here", x[:10], y[:10])
		}
		w.Notes = append(w.Notes, name+": "+is)
	}
	for _, name := range w.names() {
		if path.Base(name) == ".gitattributes" {
			if s, err := os.ReadFile(filepath.Join(b.s.base, filepath.FromSlash(name))); err == nil && strings.Contains(string(s), "filter=") {
				filters = true
			}
		}
		is := w.became(name)
		if is == "" || slices.ContainsFunc(slices.Collect(maps.Keys(subs)), func(s string) bool { return strings.HasPrefix(name, s+"/") }) {
			continue
		}
		f := ChangedFile{File: name, Is: "changed", Kind: "other"}
		if x := there(a.s, name); !x {
			f.Is = isNew
		} else if !there(b.s, name) {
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
			f.Why = cmp.Or(b.ix.Files[in].Why, a.ix.Files[in].Why, strings.TrimSpace(is))
		default:
			f.File = in
		}
		if f.Kind != "source" && ok {
			for _, e := range w.sides {
				for _, t := range e.ix.Tests {
					if e.reads(&t, in) && !slices.Contains(f.Tests, t.ID) {
						f.Tests = append(f.Tests, t.ID)
					}
				}
			}
		}
		if f.Kind != "source" {
			f.Why = cmp.Or(w.data[in], strings.TrimSpace(is))
		}
		if f.Kind == "other" && buildFile().MatchString(name) {
			f.Why = "it decides what is built, so any function can do something else for that"
			if w.lang.ID == "go" && w.measured && len(w.rebuilt) == 0 && slices.Contains(w.builds, f.File) {
				f.Why = "it decides what is built, but no test is built with anything else for that"
			}
		}
		w.Files = append(w.Files, f)
	}
	if filters {
		w.Notes = append(w.Notes, "The repository uses filters of git, such as for large files. They aren't run, so on a side that is a commit such files are as git stores them.")
	}
}
