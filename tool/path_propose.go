package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Which tests to tell someone new, and in which order. The coverage knows what each test runs, not what it means, so this is a proposal
// that says how it was made.

const pathSays = `1. The main flow: of the tests that go through at least three quarters of the packages that any one of them goes through, and run at
   least half of the functions that the largest of these runs, the one that runs the fewest functions.
2. Then always the test that runs the most functions that ran in no stop before. If several do, the one with more new packages,
   then the one that runs fewer functions in all.
3. At the end up to two tests whose names sound like a failure: those that run the most code that didn't run before, such as another branch.
   A name is a guess, as the coverage doesn't tell what fails.`

const (
	mainFlow = "main flow"
	addsMost = "adds the most"
	failure  = "failure"
)

type proposal struct {
	test    int
	part    string // one of those above
	fns     map[int]bool
	pieces  map[[2]int]bool
	pkgs    []string
	newFns  int
	newCode int // pieces, of functions that ran before, too
	newPkgs []string
}

var failing = regexp.MustCompile(`^(err|not?|bad|too|cannot|cant|den(y|ied|ies)|(fail|error|refus|reject|invalid|illegal|broken|missing|unknown|without|forbid|unauthor|expire|timeout|conflict|exceed|wrong|panic|unavailable|declin|throw|raise).*)$`)

// soundsBad tells whether a test is about something that goes wrong, by the words of its name.
func soundsBad(name string) bool {
	rs := []rune(name[strings.LastIndex(name, "/")+1:])
	var b strings.Builder
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 && (!unicode.IsUpper(rs[i-1]) || i+1 < len(rs) && unicode.IsLower(rs[i+1])) || !unicode.IsLetter(r) {
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return slices.ContainsFunc(strings.FieldsFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) }), failing.MatchString)
}

// propose picks n tests at most. left says why others weren't looked at.
func (ix *Index) propose(n int) (out []proposal, left []string) {
	own := ix.own()
	var flows, fails []proposal
	why := map[string]int{}
	for i, t := range ix.Tests {
		switch {
		case t.State != fresh:
			why["not up to date"]++
			continue
		case t.Result != "passed":
			why[cmp.Or(t.Result, "without a result")]++
			continue
		case !t.Told:
			why["without a coverage"]++
			continue
		}
		p := proposal{test: i, part: addsMost, fns: map[int]bool{}, pieces: map[[2]int]bool{}}
		for _, x := range t.Ran {
			f := own(x[0])
			if f < 0 {
				continue
			}
			p.fns[f] = true
			x.each(len(ix.Fns[x[0]].Pieces), func(k int) { p.pieces[[2]int{x[0], k}] = true })
		}
		if p.pkgs = ix.pkgsOf(p.fns); len(p.fns) == 0 {
			why["that run no function of the project"]++
		} else if soundsBad(t.Name) {
			p.part = failure
			fails = append(fails, p)
		} else {
			flows = append(flows, p)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(why)) {
		left = append(left, fmt.Sprintf("%d %s", why[k], k))
	}
	last := min(2, len(fails), n/2)
	if len(flows) == 0 {
		flows, fails, last = fails, nil, 0
	}
	if len(flows) == 0 {
		return
	}

	fns, pieces, pkgs := map[int]bool{}, map[[2]int]bool{}, map[string]bool{}
	// take moves one from a list to the path.
	take := func(from *[]proposal, i int) {
		p := (*from)[i]
		*from = slices.Delete(slices.Clone(*from), i, i+1)
		p.newFns, p.newCode = fresher(p.fns, fns), fresher(p.pieces, pieces)
		for _, k := range p.pkgs {
			if !pkgs[k] {
				p.newPkgs = append(p.newPkgs, k)
			}
			pkgs[k] = true
		}
		maps.Copy(fns, p.fns)
		maps.Copy(pieces, p.pieces)
		out = append(out, p)
	}
	wide, large := 0, 0
	for _, p := range flows {
		wide = max(wide, len(p.pkgs))
	}
	through := func(p proposal) bool { return 4*len(p.pkgs) >= 3*wide }
	for _, p := range flows {
		if through(p) {
			large = max(large, len(p.fns))
		}
	}
	first := -1
	for i, p := range flows {
		if through(p) && 2*len(p.fns) >= large && (first < 0 || cmp.Or(len(p.fns)-len(flows[first].fns), len(flows[first].pkgs)-len(p.pkgs)) < 0) {
			first = i
		}
	}
	take(&flows, first)
	out[0].part = mainFlow
	unseen := func(p proposal) (k int) {
		for _, x := range p.pkgs {
			if !pkgs[x] {
				k++
			}
		}
		return
	}
	for len(out) < n-last && len(flows) > 0 {
		best := 0
		for i, p := range flows {
			b := flows[best]
			if cmp.Or(fresher(b.fns, fns)-fresher(p.fns, fns), unseen(b)-unseen(p), len(p.fns)-len(b.fns)) < 0 {
				best = i
			}
		}
		if fresher(flows[best].fns, fns) == 0 {
			break
		}
		take(&flows, best)
	}
	for ; last > 0 && len(fails) > 0; last-- {
		best := 0
		for i, p := range fails {
			b := fails[best]
			if cmp.Or(fresher(b.pieces, pieces)-fresher(p.pieces, pieces), len(p.fns)-len(b.fns)) < 0 {
				best = i
			}
		}
		if fresher(fails[best].pieces, pieces) == 0 {
			break
		}
		take(&fails, best)
	}
	return
}

// fresher counts what isn't in the other one.
func fresher[K comparable](a, was map[K]bool) (n int) {
	for k := range a {
		if !was[k] {
			n++
		}
	}
	return
}

// says is why a test is in the proposal.
func (p proposal) says() string {
	s := fmt.Sprintf("%s: runs %s of %s", p.part, count(len(p.fns), "function", "functions"), count(len(p.pkgs), "package", "packages"))
	if p.part == mainFlow {
		return s
	}
	s += fmt.Sprintf(", %d new", p.newFns)
	if p.newFns == 0 {
		s += ", but " + count(p.newCode, "piece of code that didn't run before", "pieces of code that didn't run before")
	}
	if p.newPkgs != nil {
		s += ". First to reach " + strings.Join(p.newPkgs, ", ")
	}
	return s
}

// asPath is the file to go on with. What only an author knows is empty in it.
func (ix *Index) asPath(ps []proposal, dir, notes string) *Path {
	p := &Path{Path: pathVersion, Dir: dir}
	for _, x := range ps {
		run, pkg := ix.runs(x.test)
		name := fileName(run[strings.LastIndexAny(run, "/:")+1:])
		p.Stops = append(p.Stops, Stop{Run: run, Pkg: pkg, Skip: ix.Options.Skip, Notes: notes + "/" + name + ".json"})
	}
	return p
}
