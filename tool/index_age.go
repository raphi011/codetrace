package main

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// What is still so of a recording. The map, a path, the page of a function and the command line all ask here, so that they say the same of
// the same change. There are three questions, from the widest to the narrowest:
//
//   - Recording.Age: has anything changed that its test ran or depends on? Then it has to be recorded again.
//   - Recording.was: is what a function did there what it does now? Not if it has changed, something that it called, or what is outside of
//     functions.
//   - Recording.apart: is a call from one function to another as it was? For that, only these two and what is outside of functions count.
//
// Each yes to one of the last two is a yes to the first.

// Age is what has changed since a recording was made. A call that it shows did happen all the same.
type Age struct {
	Old  bool     `json:"old,omitempty"`  // something has. Without it nothing has that anybody knows of
	Says []string `json:"says,omitempty"` // what, and what nobody can tell
}

// lapse is why what a function did in a recording isn't what it does now. Those with the same key are of the same code.
type lapse struct{ key, why string }

// apart tells whether one of the two functions of a call isn't what it was, or what is outside of functions.
func (r Recording) apart(e recordedEdge) bool {
	return r.Since.With || r.moved != nil && (r.moved[e.To] || e.From >= 0 && r.moved[e.From])
}

// lapsed is empty for a function whose calls there are as they would be now, as far as anybody knows.
func (r Recording) lapsed(k int) lapse {
	if r.was == nil {
		return lapse{}
	}
	return r.was[k]
}

// since looks at what a recording doesn't have itself: what its test read, what it ran by the coverage, and what was left out.
// at has the functions by their key.
func (ix *Index) since(r *Recording, at map[string]int) {
	x := &r.Since
	for _, n := range slices.Sorted(maps.Keys(r.Reads)) {
		if ix.input(n) != r.Reads[n] {
			kind, name, _ := strings.Cut(n, " ")
			switch kind {
			case "s": // of a language where With doesn't have it
				x.With = true
				continue
			case "e":
				name = "the variable " + name
			}
			x.Reads = append(x.Reads, name)
		}
	}
	x.Reads = slices.Compact(x.Reads)
	has := map[string]bool{}
	for _, f := range r.Fns {
		has[f.Key] = true
	}
	name := func(key string) string {
		if n, ok := at[key]; ok {
			return ix.fname(n)
		}
		_, s, _ := strings.Cut(key, "|")
		return s
	}
	for _, m := range []map[string]string{r.Cover, r.Start} {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if n, ok := at[k]; !has[k] && (!ok || ix.Fns[n].Hash != m[k]) && !slices.Contains(x.Left, name(k)) {
				x.Left = append(x.Left, name(k))
			}
		}
	}
	if r.Cover == nil || x.Short { // with -short a test can reach less than it did in the recording
		x.Unread = true
		for _, f := range slices.Sorted(maps.Keys(r.Left)) {
			if r.Cover != nil && ix.Lang.tests(f) { // Own and With tell of these
				continue
			}
			if hashFile(filepath.Join(ix.Dir, filepath.FromSlash(f))) != r.Left[f] {
				x.Left = append(x.Left, f)
			}
		}
	}

	// What the test reaches by a coverage of the code as it is now.
	i := ix.test(cmp.Or(r.Test, r.Of))
	if i < 0 || !ix.Tests[i].Told || ix.Tests[i].State != fresh || ix.Groups[ix.Tests[i].Group] == nil {
		return
	}
	cover := r.Cover // only a coverage that was made in the same way can tell a difference
	if x.Short != ix.Options.Short {
		cover = nil
	}
	if cover == nil && ix.Options.Short {
		x.Apart = true
		return
	}
	t, keys := ix.Tests[i], ix.keyed
	now, unsure := map[string]bool{}, map[string]bool{}
	for _, p := range t.Ran {
		now[keys[p[0]]] = true
	}
	for _, p := range slices.Concat(t.Maybe, ix.Groups[t.Group].Unsure) {
		unsure[keys[p[0]]] = true
	}
	for _, f := range t.Touch {
		unsure[keys[f]] = true
	}
	was := map[string]bool{}
	if cover != nil {
		for k := range cover {
			was[k] = true
		}
		for k := range now {
			if !was[k] && !unsure[k] {
				x.Other = append(x.Other, name(k))
			}
		}
	} else {
		for _, p := range ix.Groups[t.Group].Start { // the coverage leaves out what also runs without the test, and a recording has it
			unsure[keys[p[0]]] = true
		}
		for _, f := range r.Fns {
			if n, ok := at[f.Key]; ok && f.Calls+f.Counted > 0 && len(ix.Fns[n].Pieces) > 0 {
				was[f.Key] = true
			}
		}
	}
	for k := range was {
		if _, ok := at[k]; ok && !now[k] && !unsure[k] {
			x.Other = append(x.Other, name(k))
		}
	}
	slices.Sort(x.Other)
}

// setup is what tests depend on besides code, such as versions and variables that a language looks at on its own: a name for the
// reader, and the text that counts.
type setup [][2]string

func (s setup) texts() (l []string) {
	for _, x := range s {
		l = append(l, x[1])
	}
	return
}

const indexSkip = "the -skip of the index" // what it leaves out is only known as a whole file, so its functions can't be told apart

// setup gives them as the index keeps them: with a hash, as a value can be anything.
func (ix *Index) setup(s setup) map[string]string {
	by := map[string]string{indexSkip: ix.Options.Skip}
	for _, x := range s {
		by[x[0]] += x[1] + "\n"
	}
	for k, v := range by {
		by[k] = hash([]byte(v))
	}
	return by
}

// setupDiffers names what isn't the same in both.
func setupDiffers(a, b map[string]string) (l []string) {
	for k := range a {
		if a[k] != b[k] {
			l = append(l, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			l = append(l, k)
		}
	}
	slices.Sort(l)
	return l
}

// settings says what has changed, with Set.
func (s Since) settings() string {
	say := changedSay(s.Set)
	if slices.Contains(s.Set, indexSkip) {
		say += ", so nobody can tell whether code outside of functions has, too"
	} else if s.Rest {
		say += ", and so has something outside of the functions that ran: a type, a variable or a helper of the tests"
	}
	return say
}

func changedSay(l []string) string {
	return oneLine(listed(l)) + map[bool]string{true: " has changed", false: " have changed"}[len(l) == 1]
}

// ages works out all of this, once the functions of the recordings have their place.
func (ix *Index) ages() {
	now := make([]string, len(ix.Fns)) // the hashes of the functions
	files := map[string][]int{}
	for i, f := range ix.Fns {
		files[f.File] = append(files[f.File], i)
	}
	for f, fns := range files {
		l := strings.Split(ix.text[f], "\n")
		for _, i := range fns {
			now[i] = sumOfLines(l, ix.Fns[i].Line, ix.Fns[i].End)
		}
	}
	for i := range ix.Recordings {
		r := &ix.Recordings[i]
		r.moved, r.was = make([]bool, len(r.Fns)), make([]lapse, len(r.Fns))
		any := false
		for k, f := range r.Fns {
			n := r.at[k]
			r.moved[k] = n < 0 || ix.Fns[n].Old || f.Source != now[n]
			any = any || r.moved[k]
		}
		for k, f := range r.Fns {
			switch {
			case r.moved[k] && r.at[k] >= 0 && f.Source == "":
				r.was[k] = lapse{"code", "the recording doesn't have its code, so nobody can tell whether it was the same"}
			case r.moved[k]:
				r.was[k] = lapse{"code " + f.Source, "the function was different then"}
			case any && r.Below == nil:
				r.was[k] = lapse{"unsure", "the function was as it is now, but nobody can tell that of what it called: the index doesn't say what that was"}
			case any:
				r.was[k] = ix.below(*r, k)
			}
			if r.was[k].key == "" && r.Since.Left != nil {
				r.was[k] = lapse{"left " + strings.Join(r.Since.Left, "\n"), "the function was as it is now, but the recording left out something that has changed, and nobody can tell whether the function depends on it: " + oneLine(listed(r.Since.Left))}
			}
			if r.was[k].key == "" && r.Since.With {
				why := "a type, a variable, a helper of the tests, the language or a library has changed"
				if r.Since.Set != nil {
					why = r.Since.settings()
				}
				r.was[k] = lapse{"with", "the function was as it is now, but " + why + ", which it can depend on"}
			}
		}
		r.Age = ix.age(*r)
	}
}

// below looks at the functions that calls of one called, themselves or through others.
func (ix *Index) below(r Recording, k int) lapse {
	var gone, unsure []string
	for _, b := range r.Below[k] {
		if name := ix.recordedName(r.Fns[b]); r.moved[b] && r.at[b] >= 0 && r.Fns[b].Source == "" {
			unsure = append(unsure, name)
		} else if r.moved[b] {
			gone = append(gone, name)
		}
	}
	for _, l := range []*[]string{&gone, &unsure} {
		slices.Sort(*l)
		*l = slices.Compact(*l)
	}
	if gone != nil {
		return lapse{"below " + strings.Join(gone, "\n"), "the function was as it is now, but not what it called: " + oneLine(listed(gone))}
	} else if unsure != nil {
		return lapse{"unsure", "the function was as it is now, but nobody can tell that of what it called: " + oneLine(listed(unsure))}
	}
	return lapse{}
}

func (ix *Index) recordedName(f RecordedFn) string {
	return (&Trace{Lang: ix.Lang}).fname(Fn{Pkg: f.Pkg, Name: f.Name})
}

func (ix *Index) age(r Recording) (a Age) {
	var fns, gone, more []string
	for k, f := range r.Fns {
		if at := r.at[k]; at < 0 {
			gone = append(gone, ix.recordedName(f))
		} else if r.moved[k] {
			fns = append(fns, ix.fname(at))
		}
	}
	if fns != nil {
		more = append(more, listed(fns)+map[bool]string{true: " has changed", false: " have changed"}[len(fns) == 1])
	}
	if gone != nil {
		more = append(more, listed(gone)+map[bool]string{true: " is gone", false: " are gone"}[len(gone) == 1])
	}
	if r.Since.Test {
		more = append(more, "the test itself has changed")
	}
	if more == nil && !r.Since.Known && len(r.Changed) > 0 { // else it's other functions in these files, which didn't run
		more = append(more, "none of the functions that ran has changed, but something else in "+listed(r.Changed)+" has")
	}
	if r.Since.Set != nil {
		more = append(more, r.Since.settings())
	} else if more == nil && r.Since.With {
		more = append(more, "something that it depends on has changed outside of the functions that ran: a type, a variable, a helper of the tests, a version, or a setting such as GOFLAGS")
	}
	if l := r.Since.Left; l != nil {
		more = append(more, listed(l)+map[bool]string{true: ", which the recording left out, has changed", false: ", which the recording left out, have changed"}[len(l) == 1])
	}
	if l := r.Since.Reads; l != nil {
		more = append(more, "what its test read has changed: "+listed(l))
	}
	if l := r.Since.Other; l != nil && more == nil {
		more = append(more, "its test reaches other functions now: the difference is "+listed(l))
	}
	if more != nil {
		a.Old, a.Says = true, []string{"since it was recorded, " + oneLine(strings.Join(more, ", and "))}
	}
	if i := ix.test(cmp.Or(r.Test, r.Of)); i >= 0 && ix.broken(ix.Tests[i].Group) != "" {
		a.Says = append(a.Says, "its test can't be built or can't run with the code as it is now, so nobody knows whether it still does this")
	}
	if r.Since.Apart {
		a.Says = append(a.Says, "whether its test still reaches the same functions isn't known: the index runs the tests with -short, and a recording is without")
	}
	switch {
	case !r.Since.Known:
		a.Says = append(a.Says, "whether the test, what it read or code outside of functions has changed since isn't known")
	case r.Since.Unread:
		a.Says = append(a.Says, "whether files or variables that its test read have changed since isn't known")
	}
	return a
}

// below lists for each function those that ran below its calls, by themselves or through others. A call that was placed by its time
// is below none. fn gives the place of a function in the recording's list, which has n.
func (t *Trace) below(fn func(int) int, n int) [][]int {
	type chain struct {
		up *chain
		fn int
	}
	// Each way to a function is looked at once, however many calls took it.
	known, on := map[chain]*chain{}, make([]*chain, len(t.Nodes))
	in := make([]map[int]bool, n)
	var add func(up *chain, fn int) *chain
	add = func(up *chain, fn int) *chain {
		c, ok := known[chain{up, fn}]
		if ok {
			return c
		}
		c = &chain{up, fn}
		for x := up; x != nil; x = x.up {
			if x.fn == fn {
				c = up // it was already there, so nothing is new below
				break
			}
		}
		known[chain{up, fn}] = c
		for x := up; x != nil; x = x.up {
			if x.fn != fn {
				if in[x.fn] == nil {
					in[x.fn] = map[int]bool{}
				}
				in[x.fn][fn] = true
			}
		}
		return c
	}
	rest := func(up *chain, rs []Rest) {
		for _, r := range rs {
			at := up
			if r.By >= 0 {
				at = add(up, fn(r.By))
			}
			add(at, fn(r.Fn))
		}
	}
	for i, x := range t.Nodes { // a call comes before those that it made
		var up *chain
		if x.Up >= 0 && !x.Bg {
			up = on[x.Up]
		}
		on[i] = add(up, fn(x.Fn))
		rest(on[i], x.Rest)
	}
	rest(nil, t.Rest)
	out := make([][]int, n)
	for k, m := range in {
		out[k] = []int{}
		for f := range m {
			out[k] = append(out[k], f)
		}
		slices.Sort(out[k])
	}
	return out
}
