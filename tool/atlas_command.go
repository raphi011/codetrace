package main

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The atlas as a page of its own and as text. atlas_serve.go has it in serve.

func atlasCommand(args []string) {
	out, quiet, text, n := "", false, false, 0
	k := take{}
	dir, names, fl := flags("atlas [PACKAGE|FUNCTION]", "one map of a whole project, from its index: packages and which call each other, where to start, what many tests need, what none reaches and what isn't known. It opens a page, and with -text or a name it prints", args, func(fl *flag.FlagSet) {
		fl.BoolVar(&text, "text", false, "print it, for an agent or the terminal")
		fl.StringVar(&out, "o", "", "page to write (default: beside the index, in the user's cache). It has source and names, so keep it out of a repository")
		fl.BoolVar(&quiet, "no-open", false, "only write the page")
		fl.IntVar(&n, "record", 0, "before that, record up to this many tests into the index: "+coverSays)
		fl.StringVar(&k.redact, "redact", "", "for -record: regexp of names whose values to redact. What was redacted in a recording of the test before stays so, unless this is given as ''")
		fl.DurationVar(&k.timeout, "timeout", defaultLimit, "for -record: stop a test after this long")
	})
	if k.said = chosen(fl); n > 0 {
		recordMost(dir, n, k)
	}
	ix, err := openIndex(dir)
	must(err)
	if text || len(names) > 0 {
		a := ix.atlas(inDir(dir))
		if len(names) == 0 {
			a.addPaths(pathsOf(ix.Dir), nil)
			a.addChanges(changesOf(ix.Dir), nil)
			a.print()
		}
		for i, name := range names {
			if i > 0 {
				fmt.Println()
			}
			must(a.about(name))
		}
		if len(names) > 0 {
			a.proofs()
		}
		return
	}
	if out != "" {
		must(mayWrite(out, ourPage, "-o"))
	}
	a := ix.atlas(inDir(ix.Dir))
	a.addPaths(pathsOf(ix.Dir), nil)
	a.addChanges(changesOf(ix.Dir), nil)
	write := func(file, page string) error { return os.WriteFile(file, []byte(page), 0o600) }
	if out == "" {
		home, err := indexHome(ix.Dir)
		must(err)
		home, err = ownFolder(home)
		must(err)
		out = filepath.Join(home, "atlas.html")
		write = putPage
	}
	page, err := a.page(viewer, editing(here()))
	must(err)
	must(write(out, page))
	must(os.Chmod(out, 0o600)) // it can have been there before
	fmt.Println("wrote", absolute(out))
	if !quiet && browse(absolute(out)) != nil {
		fmt.Println("open it in your browser")
	}
}

// page puts the map into the viewer. It is packed like a recording.
func (a *atlas) page(viewer string, edit *Editing) (string, error) {
	b := &bytes.Buffer{}
	e := base64.NewEncoder(base64.StdEncoding, b)
	z, err := gzip.NewWriterLevel(e, gzip.BestSpeed)
	if err != nil {
		return "", err
	}
	if err := errors.Join(json.NewEncoder(z).Encode(a), z.Close(), e.Close()); err != nil {
		return "", err
	}
	before, after, ok := strings.Cut(viewer, `id="atlas">null`)
	if !ok {
		return "", errors.New("the built-in viewer is damaged: it has no place for a map")
	}
	return pageFrom(before+`id="atlas">`+b.String()+after, a.Title, nil, edit)
}

// recordMost records the tests that cover chooses. After each it chooses anew, as only the recording tells what is in it.
func recordMost(dir string, n int, k take) {
	seconds(k.timeout)
	ix, a, unlock := changing(dir, "", false)
	defer unlock()
	must(ix.compare(a))
	if ix.Tool == "" {
		die("which tests reach what isn't known for %s, so there is nothing to choose by. Record one that you know: codetrace index record -run TEST", ix.Lang.Name)
	}
	tried := map[string]bool{}
	for i := range n {
		next := ix.cover(1, tried)
		if next == nil {
			if i > 0 {
				break
			}
			for _, t := range ix.Tests {
				if t.State != fresh {
					die("no test is up to date that could add a call. Run them first: codetrace index")
				}
			}
			fmt.Println("nothing to record: of each function that a test which passed reaches, a recording has a call")
			return
		}
		t := ix.Tests[next[0].Test]
		tried[t.ID] = true
		fmt.Printf("%s reaches %s\n", oneLine(t.ID), count(next[0].Adds, "function that no recording has", "functions that no recording has"))
		k.dir, k.skip, k.title = ix.Dir, ix.Options.Skip, t.Name
		k.run, k.pkg = ix.runs(next[0].Test)
		at, tr, kept, err := ix.takeIn(k)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  it can't be recorded: %s\n", calm(err.Error()))
			continue
		}
		if kept {
			continue
		}
		p, err := ix.recording(at)
		must(err)
		fmt.Printf("  %d calls, %s -> %s\n", tr.Check.Enters, tr.Check.brief(), p)
	}
}

// ---- as text

func (a *atlas) fn(i int) string {
	if i < 0 {
		return "outside"
	}
	return a.Fns[i].Name
}
func (a *atlas) place(i int) string { return fmt.Sprintf("%s:%d", a.Fns[i].File, a.Fns[i].Line) }

// proof names a call in a recording, and proofs has the command for each recording that was named: with the path at each call,
// it would be most of the text.
func (a *atlas) proof(rec, call int) string {
	if a.named == nil {
		a.named = map[int]bool{}
	}
	a.named[rec] = true
	if call < 0 {
		return fmt.Sprintf("recording %d", rec+1)
	}
	return fmt.Sprintf("recording %d, call %d", rec+1, call)
}
func (a *atlas) proofs() {
	if len(a.named) == 0 {
		return
	}
	fmt.Println("\nTo see a call: codetrace show -t RECORDING CALL")
	for _, i := range slices.Sorted(maps.Keys(a.named)) {
		r, s := a.Recs[i], ""
		for _, x := range r.Age.Says {
			s += ", " + x
		}
		fmt.Printf("  %d: %s (%s%s)\n", i+1, inShell(r.Path), cmp.Or(r.Test, r.Title), s)
	}
}

// knows says what the map rests on. It comes first, as all else is only as true as this.
func (a *atlas) knows() (l []string) {
	k, s := a.Known, a.Known.States
	if a.Tool != "" {
		l = append(l, fmt.Sprintf("Functions: %d reached by a test, %d that only run before or after the tests, %d reached by none, %s%d unknown.", s[reached], s[atStart], s[unreached], apartSays(s[apartly]), s[unknown]))
	} else {
		l = append(l, fmt.Sprintf("Functions: %d seen in recordings. Which others there are, and what tests reach, isn't known for %s.", len(a.Fns), a.Lang.Name))
	}
	rec := count(len(a.Recs), "recording", "recordings")
	if a.Tool != "" {
		rec += fmt.Sprintf(", with calls of %d of the %s as they are now. %d of %s one that nothing is known to have changed since", k.Recorded, count(len(a.Fns), "function", "functions"), k.Taken, count(k.Tests, "test has", "tests have"))
	}
	l = append(l, "Which function calls which is only known from recordings: "+rec+".", "Where no call is listed, no recording has one. That is no proof that there is none.")
	if k.Stale > 0 {
		l = append(l, fmt.Sprintf("%s to run again, and what that reaches isn't known now.", count(k.Stale, "test has", "tests have")))
	}
	if a.Unlisted {
		l = append(l, "Files with tests have changed, so there may be tests that the index doesn't know.")
	}
	if a.Hidden > 0 {
		l = append(l, fmt.Sprintf("%s in files with tests, which are left out here.", count(a.Hidden, "function is", "functions are")))
	}
	return l
}

func (a *atlas) print() {
	fmt.Printf("%s, %s: %s, %s\n", a.Title, a.Lang.Name, count(len(a.Pkgs), "package", "packages"), count(len(a.Fns), "function", "functions"))
	for _, s := range a.knows() {
		fmt.Println(s)
	}
	for _, s := range a.Notes {
		fmt.Println(s)
	}
	for _, f := range few(a.Dark) {
		fmt.Println("Nothing is known of", f)
	}
	if a.Do.Refresh != "" {
		fmt.Println("To bring it up to date:", a.Do.Refresh)
	}
	if a.Do.Record != "" {
		fmt.Println("To see more calls:", a.Do.Record)
	}

	for _, k := range []struct{ kind, head string }{{"path", "Paths, stories in an order for someone new:"}, {"changes", "What branches change, each between two states of the code that needn't be the one here:"}} {
		for i, p := range slices.DeleteFunc(slices.Clone(a.Pages), func(p atlasPage) bool { return p.Kind != k.kind }) {
			if i == 0 {
				fmt.Println("\n" + k.head)
			}
			fmt.Printf("  %s (%s): %s\n", p.Title, p.Say, p.Do)
		}
	}
	if len(a.Starts) > 0 {
		fmt.Println("\nPrograms start in functions named main:")
		a.list(a.Starts, nil)
	}
	if len(a.Flows) > 0 {
		fmt.Println("\nMain flows:", flowsSay+".")
		for _, f := range a.Flows {
			fmt.Printf("  %s (%s), ran %s%s: %s\n", a.fn(f.Fn), a.place(f.Fn), count(f.Runs, "function", "functions"), beforeChange(f.Old), a.proof(f.Recording, f.Call))
			for _, s := range f.Steps {
				how := ""
				if s.Go {
					how = ", started as a " + cmp.Or(a.Lang.Task, "task")
				}
				if s.N > 1 {
					how += fmt.Sprintf(", %d times", s.N)
				}
				fmt.Printf("    %s%s #%d%s\n", strings.Repeat("  ", s.Deep), a.fn(s.Fn), s.Call, how)
			}
			if f.More > 0 {
				fmt.Printf("      … %s\n", count(f.More, "more step", "more steps"))
			}
		}
	}
	if len(a.Doors) > 0 {
		fmt.Println("\nCalled from outside, such as by a test, and by no function that a recording has:")
		a.list(a.Doors, nil)
	}
	fmt.Println("\nPackages. The number behind one that is called is how many pairs of functions call each other in recordings:")
	for i, p := range a.Pkgs {
		fmt.Printf("  %s: %s\n", p.Name, a.sums(p.Fns))
		if p.Doc != "" {
			fmt.Println("    its comment:", p.Doc)
		}
		if s := a.neighbours(i); s != "" {
			fmt.Println("    calls", s)
		}
	}
	for _, h := range a.Hot {
		if len(h.Fns) == 0 {
			continue
		}
		fmt.Printf("\nMost %s: %s.\n", h.By, h.Say)
		a.list(h.Fns, func(f atlasFn) int {
			return map[string]int{"tests": f.Tests, "callers": f.Callers, "calls": f.Calls}[h.By]
		})
	}
	if n := a.Known.States[unreached]; n > 0 {
		why := "" // tests that were skipped, the same for all
		for _, f := range a.Fns {
			if f.State == unreached && f.Why >= 0 {
				why = ", but " + a.Whys[f.Why]
				break
			}
		}
		fmt.Printf("\nNo test reaches %s%s:\n", count(n, "function", "functions"), why)
		for _, p := range a.Pkgs {
			if l := a.in(p.Fns, unreached); len(l) > 0 {
				fmt.Printf("  %s: %s\n", p.Name, a.names(l))
			}
		}
	}
	for _, is := range []string{apartly, unknown} {
		n := a.Known.States[is]
		if n == 0 {
			continue
		}
		if is == apartly {
			fmt.Printf("\nNo test reaches %s in its own process, while tests start programs that could:\n", count(n, "function", "functions"))
		} else {
			fmt.Printf("\nWhether a test reaches %s isn't known:\n", count(n, "function", "functions"))
		}
		why := map[int][]int{}
		for i, f := range a.Fns {
			if f.State == is {
				why[f.Why] = append(why[f.Why], i)
			}
		}
		keys := slices.SortedStableFunc(maps.Keys(why), func(x, y int) int { return cmp.Or(len(why[y])-len(why[x]), x-y) })
		for i, k := range keys {
			if i == 10 {
				fmt.Printf("  … %d more reasons\n", len(keys)-i)
				break
			}
			fmt.Printf("  %s: %s\n", strings.TrimPrefix(a.Whys[k], apartFirst), a.names(why[k]))
		}
	}
	a.proofs()
	fmt.Println("\ncodetrace atlas PACKAGE or FUNCTION tells more of one, codetrace find FUNCTION lists its tests.")
}

func beforeChange(old bool) string {
	if old {
		return ", before a change"
	}
	return ""
}

func (a *atlas) list(l []int, n func(atlasFn) int) {
	for k, i := range l {
		if k == 10 {
			fmt.Printf("  … %d more\n", len(l)-k)
			break
		}
		s := ""
		if n != nil {
			s = fmt.Sprintf("%d  ", n(a.Fns[i]))
		}
		fmt.Printf("  %s%s (%s)\n", s, a.fn(i), a.place(i))
	}
}
func (a *atlas) names(l []int) string {
	var s []string
	for _, i := range l {
		s = append(s, a.fn(i))
	}
	return listed(s)
}
func (a *atlas) in(l []int, state string) (out []int) {
	for _, i := range l {
		if a.Fns[i].State == state {
			out = append(out, i)
		}
	}
	return
}

// sums is how many functions are in which state.
func (a *atlas) sums(l []int) string {
	s := count(len(l), "function", "functions")
	for _, x := range [][2]string{{reached, "reached by a test"}, {atStart, "only before or after the tests"}, {unreached, "reached by none"}, {apartly, "by none in its own process"}, {unknown, "unknown"}} {
		if n := len(a.in(l, x[0])); n > 0 {
			s += fmt.Sprintf(", %d %s", n, x[1])
		}
	}
	return s
}

// neighbours are the packages that one calls.
func (a *atlas) neighbours(pkg int) string {
	n, old := map[int]int{}, map[int]bool{}
	for _, e := range a.Edges {
		if e.From < 0 || a.Fns[e.From].Pkg != pkg || a.Fns[e.To].Pkg == pkg {
			continue
		}
		if e.Old {
			old[a.Fns[e.To].Pkg] = true
		} else {
			n[a.Fns[e.To].Pkg]++
		}
	}
	var l []string
	for _, p := range slices.SortedStableFunc(maps.Keys(n), func(x, y int) int { return cmp.Or(n[y]-n[x], x-y) }) {
		l = append(l, fmt.Sprintf("%s (%d)", a.Pkgs[p].Name, n[p]))
	}
	for _, p := range slices.Sorted(maps.Keys(old)) {
		if n[p] == 0 {
			l = append(l, a.Pkgs[p].Name+" (before a change)")
		}
	}
	return strings.Join(l, ", ")
}

// pkg finds a package by its path, with or without the module, or by its last name if only one has it.
func (a *atlas) pkg(name string) int {
	name = strings.TrimSuffix(name, "/")
	if s := strings.TrimPrefix(name, "./"); s != name {
		name = cmp.Or(s, ".")
	}
	found := -1
	for i, p := range a.Pkgs {
		if p.Path == name || p.Name == name {
			return i
		}
		if sep := cmp.Or(a.Lang.PkgSep, "/"); strings.HasSuffix(p.Path, sep+name) {
			if found >= 0 {
				found = -2
			} else if found == -1 {
				found = i
			}
		}
	}
	return max(found, -1)
}

// about prints one package or function.
func (a *atlas) about(name string) error {
	if p := a.pkg(name); p >= 0 {
		a.printPkg(p)
		return nil
	}
	fns, err := a.ix.find(name)
	if err != nil {
		return fmt.Errorf("there is no package %s, and %w", name, err)
	}
	for k, i := range fns {
		if k > 0 {
			fmt.Println()
		}
		if a.at[i] < 0 {
			fmt.Printf("%s is in a file with tests, which are left out of the map\n", oneLine(a.ix.fname(i)))
		} else {
			a.printFn(a.at[i])
		}
	}
	return nil
}

func (a *atlas) printPkg(p int) {
	fmt.Printf("%s: %s\n", a.Pkgs[p].Path, a.sums(a.Pkgs[p].Fns))
	if s := a.Pkgs[p].Doc; s != "" {
		fmt.Println("Its comment:", s)
	}
	fmt.Println("Calls are those that recordings have. Where none is listed, that is no proof that there is none.")
	from := []string{}
	for i := range a.Pkgs {
		n := 0
		for _, e := range a.Edges {
			if e.From >= 0 && !e.Old && i != p && a.Fns[e.From].Pkg == i && a.Fns[e.To].Pkg == p {
				n++
			}
		}
		if n > 0 {
			from = append(from, fmt.Sprintf("%s (%d)", a.Pkgs[i].Name, n))
		}
	}
	if len(from) > 0 {
		fmt.Println("Called by", strings.Join(from, ", "))
	}
	if s := a.neighbours(p); s != "" {
		fmt.Println("Calls", s)
	}
	file := ""
	for _, i := range a.Pkgs[p].Fns {
		f := a.Fns[i]
		if f.File != file {
			file = f.File
			fmt.Printf("\n%s\n", file)
		}
		fmt.Printf("  %d %s: %s\n", f.Line, f.Own, a.state(f))
		var l []string
		for _, e := range a.Edges {
			if e.From == i && !e.Old {
				l = append(l, a.fn(e.To))
			}
		}
		if len(l) > 0 {
			fmt.Println("      calls", listed(l))
		}
	}
}

// state says what is known of whether tests reach a function.
func (a *atlas) state(f atlasFn) string {
	s := ""
	switch f.State {
	case reached:
		if s = "reached by " + count(f.Tests, "test", "tests"); f.Tests == 0 {
			s = "seen in a recording that doesn't tell of which test it is"
		}
	case atStart:
		s = "only runs before or after the tests"
	case unreached:
		s = "no test reaches it"
	case apartly:
		return a.Whys[f.Why]
	default:
		s = "unknown"
	}
	if f.Why >= 0 {
		s += ": " + a.Whys[f.Why]
	}
	return s
}

func (a *atlas) printFn(i int) {
	f := a.Fns[i]
	fmt.Printf("%s (%s): %s\n", f.Name, a.place(i), a.state(f))
	for _, out := range []bool{false, true} {
		l, n := []string{}, 0
		for _, e := range a.Edges {
			if out && e.From != i || !out && e.To != i {
				continue
			}
			if n++; len(l) == 20 {
				continue
			}
			who, p := a.fn(e.From), e.Seen[0]
			if out {
				who = a.fn(e.To)
			}
			if e.From < 0 {
				who = "outside, such as a test"
			}
			l = append(l, who+a.how(e.From, p)+beforeChange(e.Old)+": "+a.proof(p.Recording, p.Call))
		}
		if n == 0 {
			fmt.Printf("No recording has %s. That is no proof that there is none.\n", map[bool]string{true: "a call that it makes", false: "a call of it"}[out])
			continue
		}
		fmt.Println(map[bool]string{true: "Calls:", false: "Called by:"}[out])
		for _, s := range l {
			fmt.Println(" ", s)
		}
		if n > len(l) {
			fmt.Printf("  … %d more\n", n-len(l))
		}
	}
	at := inShell(fmt.Sprintf("%s:%d", f.File, f.Line))
	fmt.Printf("Its tests: codetrace find%s %s\n", a.opt, at)
	fmt.Printf("What it was given and what came of it: codetrace behaviour%s %s\n", a.opt, at)
}

// how says what is known of the way from one to the other.
func (a *atlas) how(from int, p atlasProof) string {
	s := ""
	if p.Line > 0 {
		s += fmt.Sprintf(" at line %d", p.Line)
	}
	switch {
	case p.Via != "":
		s += " through " + p.Via
	case p.Line == 0 && from >= 0:
		s += ", perhaps with code in between that isn't recorded"
	}
	if p.Go {
		s += ", started as a " + cmp.Or(a.Lang.Task, "task")
	}
	if p.Counted {
		s += ", counted and not recorded"
	}
	return s
}
