package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Which tests reach a function. A big project has thousands of both, so what all questions need is worked out once.

// turned is what the index says, turned around: by function.
type turned struct {
	ran, maybe    [][]touching // At is a test
	was           [][]int
	start, unsure [][]touching // At is a group in groups
	recs          [][]touching // At is a recording, and K the function in its Fns
	fns           []int        // how many functions each recording has a call of
	groups        []string
	tests         map[string][]int // of a group
	missing       int              // tests of which nobody knows what they reach now
	missingSay    string
	skippedSay    string
	open          []string          // groups
	broken        map[string]bool   // groups that can't be built or can't run now
	plain         []string          // tests of which it isn't known what they started
	blind         []string          // groups of which it isn't known what they read before their tests
	starts        map[string]string // by package: which tests start programs that could run it
}

// touching is a test, a group or a recording with a function.
type touching struct {
	at, k int
	part  part
}

// starting is a test or a group that starts other programs.
type starting struct {
	who   string
	group bool // what runs around its tests
	list  []Start
}

func (ix *Index) knows() *turned {
	ix.asking.Lock()
	defer ix.asking.Unlock()
	if ix.known != nil {
		return ix.known
	}
	n := len(ix.Fns)
	k := &turned{ran: make([][]touching, n), maybe: make([][]touching, n), was: make([][]int, n), start: make([][]touching, n), unsure: make([][]touching, n), recs: make([][]touching, n), tests: map[string][]int{}, broken: map[string]bool{}}
	var starts []starting
	put := func(to [][]touching, at int, l []part) {
		for _, p := range l {
			to[p[0]] = append(to[p[0]], touching{at: at, part: p})
		}
	}
	var missing, skipped []string
	for i, t := range ix.Tests {
		k.tests[t.Group] = append(k.tests[t.Group], i)
		if t.Told {
			put(k.ran, i, t.Ran)
			put(k.maybe, i, t.Maybe)
			for _, f := range t.Was {
				k.was[f] = append(k.was[f], i)
			}
		}
		if !t.Told || t.State != fresh {
			missing = append(missing, t.ID)
		} else if t.Result == "skipped" {
			skipped = append(skipped, t.ID)
		}
		if t.Blind {
			k.plain = append(k.plain, t.ID)
		}
		l := slices.Clone(t.Starts)
		if g := ix.Groups[t.Group]; g != nil { // that is told once, not for each test
			l = slices.DeleteFunc(l, func(s Start) bool { return slices.ContainsFunc(g.Starts, s.same) })
		}
		if len(l) > 0 {
			starts = append(starts, starting{t.ID, false, l})
		}
	}
	k.missing, k.missingSay, k.skippedSay = len(missing), listed(missing), listed(skipped)
	for i, name := range slices.Sorted(maps.Keys(ix.Groups)) {
		g := ix.Groups[name]
		k.groups = append(k.groups, name)
		put(k.start, i, g.Start)
		put(k.unsure, i, g.Unsure)
		if g.Open {
			k.open = append(k.open, name)
		}
		if ix.broken(name) != "" {
			k.broken[name] = true
		}
		if g.Blind {
			k.blind = append(k.blind, name)
		}
		if len(g.Starts) > 0 {
			starts = append(starts, starting{name, true, g.Starts})
		}
	}
	k.starts = map[string]string{}
	for _, f := range ix.Fns {
		if _, ok := k.starts[f.Pkg]; !ok {
			k.starts[f.Pkg] = couldRun(starts, f.Pkg)
		}
	}
	for i, r := range ix.Recordings {
		c := 0
		for f, at := range r.at {
			if r.Fns[f].Calls+r.Fns[f].Counted == 0 {
				continue
			}
			if c++; at >= 0 {
				k.recs[at] = append(k.recs[at], touching{at: i, k: f})
			}
		}
		k.fns = append(k.fns, c)
	}
	ix.known = k
	return k
}

// couldRun names those that start programs which could run functions of a package, or nothing.
func couldRun(all []starting, pkg string) (say string) {
	var tests, around []string
	for _, s := range all {
		var l []Start
		for _, x := range s.list {
			if x.Pkgs == nil || slices.Contains(x.Pkgs, pkg) {
				l = append(l, x)
			}
		}
		if who := s.who + " (" + whats(l) + ")"; l == nil {
		} else if s.group {
			around = append(around, who)
		} else {
			tests = append(tests, who)
		}
	}
	if tests != nil {
		say = count(len(tests), "test starts a program", "tests start programs") + " that could: " + listed(tests)
	}
	if around != nil {
		if say += ". "; tests == nil {
			say = ""
		}
		say += "What runs around the tests of " + listed(around) + " starts such programs" + map[bool]string{true: ", too"}[tests != nil]
	}
	return say
}

// apartFirst begins the reason for Reach.Apart, and then the tests follow.
const apartFirst = "no test reaches it in its own process. "

// apartSays counts the functions that only a program which a test starts could run, as a part of a sentence.
func apartSays(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d by none in its own process while tests start programs that could, ", n)
}

// changed says that something of what knows gives is another one now.
func (ix *Index) changed() {
	ix.asking.Lock()
	defer ix.asking.Unlock()
	ix.known, ix.at = nil, map[string]int{}
	for i, t := range ix.Tests {
		if _, ok := ix.at[t.ID]; !ok {
			ix.at[t.ID] = i
		}
	}
}

// gapsOf says which tests that aren't known could reach a function, or nothing.
func (ix *Index) gapsOf(f IndexFn) string {
	var whys []string
	by := map[string][]string{}
	for _, g := range ix.Gaps {
		if g.Pkgs != nil && !slices.Contains(g.Pkgs, f.Pkg) {
			continue
		}
		if by[g.Why] == nil {
			whys = append(whys, g.Why)
		}
		by[g.Why] = append(by[g.Why], g.What)
	}
	for i, w := range whys {
		whys[i] = listed(by[w]) + " (" + w + ")"
	}
	return strings.Join(whys, "; ")
}

// notes is what else a reader should know, in sentences.
func (ix *Index) notes() []string {
	out := slices.Clone(ix.Notes)
	var whys []string
	by := map[string][]string{}
	for _, g := range ix.Gaps {
		if by[g.Why] == nil {
			whys = append(whys, g.Why)
		}
		by[g.Why] = append(by[g.Why], g.What)
	}
	for _, w := range whys {
		out = append(out, "Not known are the tests in "+listed(by[w])+": "+w+".")
	}
	var blind []string
	for _, n := range slices.Sorted(maps.Keys(ix.Groups)) {
		if ix.Groups[n].Blind {
			blind = append(blind, n)
		}
	}
	if blind != nil {
		out = append(out, "What the test programs of "+listed(blind)+" read before their tests isn't known, so a change of that goes unnoticed.")
	}
	var plain []string
	for _, t := range ix.Tests {
		if t.Blind {
			plain = append(plain, t.ID)
		}
	}
	if plain != nil {
		out = append(out, "Failed with what the index adds to Go's own library in the test programs, and not without it: "+listed(plain)+". That can be the reason, or they fail now and then anyway. What counts is the run without, in which nobody saw which programs were started.")
	}
	return out
}

// tests counts those that reach a place as it is now, and the recordings that have it without telling of which test they are.
func (r Reach) tests(ix *Index) (n, others int) {
	seen := map[string]bool{}
	for _, h := range r.Hits {
		id := ""
		if h.Test >= 0 {
			id = ix.Tests[h.Test].ID
		} else {
			id = ix.Recordings[h.Recording].Test // of a language whose tests nobody lists
		}
		switch {
		case h.Old:
		case id == "":
			others++
		default:
			seen[id] = true
		}
	}
	return len(seen), others
}

// reach is what is known of a function.
func (ix *Index) reach(fn int) Reach { return ix.reachOf(fn, nil) }

// reachOf asks about a function, or about some of its pieces.
func (ix *Index) reachOf(fn int, pieces []int) (r Reach) {
	r.Fn = fn
	f, k := ix.Fns[fn], ix.knows()
	in := func(l []touching, at int) (part, bool) {
		i, ok := slices.BinarySearchFunc(l, at, func(p touching, at int) int { return p.at - at }) // they are in order, and each is there once
		if !ok {
			return nil, false
		}
		p := l[i].part
		return p, pieces == nil || len(p) == 1 || slices.ContainsFunc(pieces, func(x int) bool { return slices.Contains(p[1:], x) })
	}
	ask := map[int]bool{} // the tests that have anything to do with it
	recorded := map[int]Hit{}
	loose := 0 // of recordings that nobody can say the test of
	undated := 0
	if pieces == nil {
		for _, p := range k.recs[fn] {
			x := ix.Recordings[p.at]
			h := Hit{Test: ix.test(cmp.Or(x.Test, x.Of)), Recording: p.at, Call: x.Fns[p.k].First, Fns: k.fns[p.at], Old: x.Age.Old || f.Old}
			if ix.Tool != "" && !x.Since.Known && !h.Old { // only the coverage can tell that it still is so
				h.Old, h.Undated = true, true
			}
			if h.Test >= 0 && k.broken[ix.Tests[h.Test].Group] {
				h.Old = true
			}
			if h.Test < 0 {
				r.Hits = append(r.Hits, h)
				loose++
			} else if was, ok := recorded[h.Test]; !ok || was.Old && !h.Old {
				recorded[h.Test], ask[h.Test] = h, true
			}
		}
		for _, i := range k.was[fn] {
			ask[i] = true
		}
	}
	for _, l := range [][]touching{k.ran[fn], k.maybe[fn]} {
		for _, p := range l {
			ask[p.at] = true
		}
	}
	for _, p := range k.unsure[fn] {
		for _, i := range k.tests[k.groups[p.at]] {
			ask[i] = true
		}
	}
	sure := false
	odd := "" // a recording and the coverage of one test say the opposite, and nothing tells why
	for _, i := range slices.Sorted(maps.Keys(ask)) {
		t := ix.Tests[i]
		h, ok := recorded[i]
		if !ok {
			h.Recording, h.Call = -1, -1
		}
		h.Test = i
		p, ran := in(k.ran[fn], i)
		_, maybe := in(k.maybe[fn], i)
		if !maybe && t.Told {
			maybe = slices.ContainsFunc(k.unsure[fn], func(p touching) bool {
				_, is := in([]touching{p}, p.at)
				return is && k.groups[p.at] == t.Group
			})
		}
		switch {
		case ran && (t.State == fresh || !ok || h.Old):
			h.Undated = false
			h.Old, h.Of, h.Fns, h.Ran = t.State != fresh, len(f.Pieces), len(t.Ran), p.n(len(f.Pieces))
			r.Hits = append(r.Hits, h)
			sure = sure || !h.Old
		case ok && !h.Old && t.State != fresh: // it was recorded after the coverage
			r.Hits = append(r.Hits, h)
		case pieces == nil && slices.Contains(k.was[fn], i):
			h.Old, h.Fns = true, len(t.Ran)+len(t.Was)
			r.Hits = append(r.Hits, h)
		case ok:
			if t.Told && t.State == fresh && len(f.Pieces) > 0 && !maybe && !slices.Contains(t.Touch, fn) { // the coverage would have it
				if !h.Old {
					odd = "a recording of " + t.ID + " has it, and the coverage of the same test doesn't"
				}
				h.Old, h.Gone, h.Undated = true, true, false
			}
			if r.Hits = append(r.Hits, h); maybe {
				r.Maybe = append(r.Maybe, i)
			}
		case maybe:
			r.Maybe = append(r.Maybe, i)
		}
	}
	gaps := ix.gapsOf(f)
	if loose > 0 && !sure && ix.Tool != "" && len(f.Pieces) > 0 && k.missing == 0 && gaps == "" && !ix.Unlisted && r.Maybe == nil {
		for i := range r.Hits { // it was one of these tests, and none reaches it now
			if h := &r.Hits[i]; h.Test < 0 {
				if !h.Old || h.Undated {
					odd = "a recording has it, and the coverage of no test does"
				}
				h.Old, h.Gone, h.Undated = true, true, false
			}
		}
	}
	slices.SortStableFunc(r.Hits, ix.better)
	starts := k.starts[f.Pkg]
	start := slices.ContainsFunc(k.start[fn], func(p touching) bool { _, is := in([]touching{p}, p.at); return is })
	before := 0
	for _, h := range r.Hits {
		if h.Undated {
			undated++
		} else if h.Old && !h.Gone {
			before++
		}
	}
	switch {
	case slices.ContainsFunc(r.Hits, func(h Hit) bool { return !h.Old }):
		r.State = reached
	case before > 0:
		r.State, r.Why = unknown, count(before, "test", "tests")+" reached it before something changed"
	case undated > 0:
		r.State, r.Why = unknown, "only "+count(undated, "recording has it, and nobody knows whether something changed since that", "recordings have it, and nobody knows whether something changed since those")
	case odd != "":
		r.State, r.Why = unknown, odd+", though nothing is known to have changed"
	case ix.Files[f.File].Why != "":
		r.State, r.Why = unknown, ix.Files[f.File].Why
	case ix.Tool == "":
		r.State, r.Why = unknown, "only recordings tell what a test of "+ix.Lang.Name+" reaches, and none that is here has it"
	case r.Maybe != nil:
		r.State, r.Why = unknown, "the coverage can't tell whether "+count(len(r.Maybe), "test runs", "tests run")+" it"
	case len(f.Pieces) == 0:
		r.State, r.Why = unknown, "the coverage doesn't tell of it"
	case ix.Unlisted:
		r.State, r.Why = unknown, "files with tests have changed, so there may be new ones"
	case k.missing > 0:
		r.State, r.Why = unknown, "no test that is known reaches it, but of "+count(k.missing, "test", "tests")+" it isn't known: "+k.missingSay
	case gaps != "":
		r.State, r.Why = unknown, "no test that is known reaches it, but not all are known: "+gaps
	case k.blind != nil:
		r.State, r.Why = unknown, "no test reaches it, but what the test programs of "+listed(k.blind)+" read before their tests isn't known, so a change of that would go unnoticed"
	case k.plain != nil:
		r.State, r.Why = unknown, "no test reaches it, but nobody saw which programs "+listed(k.plain)+" started"
	case starts != "":
		r.State, r.Why, r.Apart = unknown, apartFirst+starts, true
	case start:
		r.State = atStart
	case k.open != nil:
		r.State, r.Why = unknown, "no test reaches it, but it isn't known what runs after the tests of "+listed(k.open)
	default:
		r.State = unreached
		var l []string
		if k.skippedSay != "" {
			l = append(l, "skipped were "+k.skippedSay)
		}
		if n := len(r.Hits); n > 0 {
			l = append(l, "it ran in "+count(n, "recording", "recordings")+" of before a change")
		}
		r.Why = strings.Join(l, ", and ")
	}
	return r
}
