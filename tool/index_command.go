package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const indexUsage = `codetrace index: which tests reach which code of a project

  codetrace index [-dir DIR]             make the index, or run again those tests that have to
  codetrace index status                 what it knows, and what isn't up to date. Runs nothing
  codetrace index record -run TestName   record a test into the index: only recordings show which function called which
  codetrace index add FILE...            copy recordings into the index
  codetrace index remove                 delete the index with its recordings
  codetrace find FUNCTION                the tests that reach a function, best first

It is kept in the user's cache, not in the project. A test runs on its own under the language's coverage, and again only
after a change that it can have to do with. Add -h to any of them for its options.
`

func indexCommand(args []string) {
	what := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		what, args = args[0], args[1:]
	}
	switch what {
	case "":
		indexRefresh(args)
	case "status":
		indexStatus(args)
	case "record":
		indexRecord(args)
	case "add":
		indexAdd(args)
	case "remove":
		indexRemove(args)
	case "help":
		fmt.Print(indexUsage)
	default:
		fmt.Fprint(os.Stderr, indexUsage)
		os.Exit(2)
	}
}

// flags parses options that can stand among the other arguments.
func flags(name, does string, args []string, more func(*flag.FlagSet)) (dir string, rest []string, fl *flag.FlagSet) {
	fl = flag.NewFlagSet(name, flag.ExitOnError)
	fl.Usage = func() { fmt.Fprintf(fl.Output(), "codetrace %s: %s\n", name, does); fl.PrintDefaults() }
	d := fl.String("dir", ".", "module of the index")
	if more != nil {
		more(fl)
	}
	for {
		must(fl.Parse(args))
		if fl.NArg() == 0 {
			return *d, rest, fl
		}
		rest = append(rest, fl.Arg(0))
		args = fl.Args()[1:]
	}
}

// chosen are the options that the user gave.
func chosen(fl *flag.FlagSet) map[string]bool {
	set := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { set[f.Name] = true })
	return set
}

// owning keeps others from changing an index until the end. While it waited, the index can have been removed, and with it the folder that
// was locked.
func owning(home string) (unlock func(), err error) {
	for range 100 {
		if _, err := ownFolder(home); err != nil && !errors.Is(err, fs.ErrNotExist) { // it can go while this one looks
			return nil, err
		}
		if unlock, err = lock(filepath.Join(home, "index.json")); err == nil || !errors.Is(err, fs.ErrNotExist) {
			return unlock, err
		}
	}
	return nil, err
}

// changing opens the index to change it, and keeps others from doing so until the end. Without one it is made.
func changing(dir, lang string, anew bool) (ix *Index, a adapter, unlock func()) {
	dir, err := realDir(dir)
	must(err)
	a, err = pick(lang, dir)
	must(err)
	home, err := indexHome(dir)
	must(err)
	unlock, err = owning(home)
	must(err)
	ix, err = loadIndex(dir)
	if errors.Is(err, errNoIndex) || err != nil && anew && !errors.Is(err, errNotOurs) {
		ix, err = &Index{Version: indexVersion, Dir: dir}, nil
	}
	must(err)
	if lang == "" && ix.Adapter != "" {
		a, err = pick(ix.Adapter, dir)
		must(err)
	} else if ix.Adapter != "" && ix.Adapter != a.name() {
		die("this index is of %s. codetrace index remove deletes it, then it can be made for another language", ix.Lang.Name)
	}
	if ix.Groups == nil {
		ix.Groups = map[string]*TestGroup{}
	}
	return ix, a, unlock
}

func indexRefresh(args []string) {
	o := refresh{say: func(f string, a ...any) { fmt.Fprint(os.Stderr, calm(fmt.Sprintf(f, a...))) }}
	var lang, pkg, run *string
	var skip string
	var short bool
	dir, rest, fl := flags("index", "which tests reach which code. Runs each test on its own under the language's coverage, and later only those that changes can have to do with", args, func(fl *flag.FlagSet) {
		fl.Usage = func() { fmt.Fprint(fl.Output(), indexUsage, "\nOptions of index:\n"); fl.PrintDefaults() }
		lang = fl.String("lang", "", "language: "+builtin()+" (default: by the build file)")
		pkg = fl.String("pkg", "", "run only the tests of this package or file, such as ./api. The others stay as they are")
		run = fl.String("run", "", "regexp of the names of tests: run only these")
		fl.BoolVar(&o.all, "all", false, "run all tests again, also those that nothing changed for")
		fl.BoolVar(&o.failed, "failed", false, "run those again, too, that failed, were skipped or left no coverage")
		fl.BoolVar(&short, "short", false, "run the tests as go test -short does. It stays so until -short=false")
		fl.StringVar(&skip, "skip", "", "regexp of files to leave out. It stays so until -skip ''")
		fl.DurationVar(&o.timeout, "timeout", defaultLimit, "stop a test after this long")
		fl.IntVar(&o.workers, "p", defaultWorkers(), "how many packages to test at once, as in go test -p. Tests of one package never run at once, nor do those of Python")
	})
	if len(rest) > 0 {
		die("index has no command %s. codetrace index help lists them", rest[0])
	}
	seconds(o.timeout)
	ix, a, unlock := changing(dir, *lang, o.all)
	defer unlock()
	set := chosen(fl)
	if set["skip"] {
		ix.Options.Skip = skip
	}
	if set["short"] {
		ix.Options.Short = short
	}
	if ix.Options.Short && a.name() != "go" {
		die("-short is for Go")
	}
	must(ix.compare(a))
	if *pkg != "" || *run != "" {
		re, err := regexp.Compile(*run)
		must(err)
		p := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(*pkg)), "/")
		o.in = func(t IndexTest) bool {
			at := strings.TrimPrefix(t.Pkg, "./")
			ok := *pkg == "" || p == at || *pkg == t.Group || p == t.File || strings.HasPrefix(t.File, p+"/") && ix.Lang.ID != "go"
			if below, all := strings.CutSuffix(p, "/..."); all {
				ok = ok || at == below || strings.HasPrefix(at, below+"/")
			} else if p == "..." {
				ok = true
			}
			return ok && re.MatchString(t.Name)
		}
		if ix.survey != nil && ix.survey.Listed && !slices.ContainsFunc(ix.Tests, o.in) {
			die("no test of the project matches")
		}
	}
	n, err := ix.refresh(a, o)
	must(err)
	fmt.Printf("%s run, %d up to date%s\n", count(len(n.ran), "test", "tests"), n.kept, map[bool]string{true: fmt.Sprintf(", %d not", n.left)}[n.left > 0])
	ix.summary()
	if len(ix.Recordings) == 0 && slices.ContainsFunc(ix.Tests, func(t IndexTest) bool { return t.Result == "passed" }) {
		fmt.Printf("to see who calls whom: codetrace atlas -record 5%s\n", fromHere(ix.Dir))
	}
}

// summary says what the index knows, and what it doesn't.
func (ix *Index) summary() {
	if ix.Tool != "" {
		n, none, apart := map[string]int{}, []string{}, 0
		for i := range ix.Fns {
			r := ix.reach(i)
			if n[r.State]++; r.State == unreached {
				none = append(none, ix.fname(i))
			} else if r.Apart {
				apart++
			}
		}
		fmt.Printf("%s: %d reached by a test, %d that only run before or after the tests, %d reached by none, %s%d unknown\n", count(len(ix.Fns), "function", "functions"), n[reached], n[atStart], n[unreached], apartSays(apart), n[unknown]-apart)
		if len(none) > 0 {
			fmt.Printf("  by none: %s\n", oneLine(listed(none)))
		}
		var mute, old, skipped []string
		for _, t := range ix.Tests {
			if t.State == fresh && t.Result == "skipped" {
				skipped = append(skipped, t.ID)
			}
			if t.State != fresh {
				old = append(old, t.ID)
			} else if !t.Told {
				mute = append(mute, t.ID)
			}
		}
		if len(old) > 0 {
			fmt.Printf("%s to run: %s\n", count(len(old), "test", "tests"), oneLine(listed(old)))
			if l := ix.set(); l != nil {
				fmt.Printf("  since they ran, %s. That counts as a change for all tests\n", changedSay(l))
			}
		}
		if ix.Unlisted {
			fmt.Println("files with tests have changed, so there may be new tests")
		}
		if len(mute) > 0 {
			fmt.Printf("%s nobody knows what they reach: %s\n", count(len(mute), "test ran, but", "tests ran, but"), oneLine(listed(mute)))
		}
		if len(skipped) > 0 {
			fmt.Printf("%s skipped: %s\n", count(len(skipped), "test was", "tests were"), oneLine(listed(skipped)))
		}
		for _, s := range ix.brokenSays() {
			fmt.Println(calm(s))
		}
		for _, f := range few(ix.dark()) {
			fmt.Println("  not looked at:", oneLine(f))
		}
	} else {
		fmt.Printf("which tests reach what isn't known for %s, only what recordings show\n", ix.Lang.Name)
	}
	lost := 0
	for _, r := range ix.Recordings {
		if r.Age.Old {
			lost++
		}
	}
	fmt.Printf("%s", count(len(ix.Recordings), "recording", "recordings"))
	if lost > 0 {
		fmt.Printf(", %d to make again, as something has changed since", lost)
	}
	fmt.Printf(", with calls between %s\n", count(len(slices.DeleteFunc(ix.edges(), func(e Edge) bool { return e.From < 0 })), "pair of functions", "pairs of functions"))
	for _, n := range ix.notes() {
		fmt.Println(calm(n))
	}
	home, _ := indexHome(ix.Dir)
	fmt.Println("->", home)
}

// set names the versions and settings that aren't what they were when tests ran.
func (ix *Index) set() (l []string) {
	for n, g := range ix.Groups {
		if s, ok := ix.survey.Groups[n]; ok && g.Set != nil && g.Sum != "" {
			l = append(l, setupDiffers(g.Set, s.Set)...)
		}
	}
	slices.Sort(l)
	return slices.Compact(l)
}

// dark lists the files that nothing is known of.
func (ix *Index) dark() (out []string) {
	for f, x := range ix.Files {
		if x.Why != "" {
			out = append(out, f+": "+x.Why)
		}
	}
	slices.Sort(out)
	return
}

func indexStatus(args []string) {
	dir, _, _ := flags("index status", "what the index knows, and what isn't up to date. It runs no test", args, nil)
	ix, err := openIndex(dir)
	must(err)
	ix.summary()
	for i, r := range ix.Recordings {
		p, _ := ix.recording(i)
		s := ""
		for _, x := range r.Age.Says {
			s += ", " + x
		}
		fmt.Println(" ", oneLine(fmt.Sprintf("%s, %s, %d calls%s: %s", r.Title, r.Date, r.Calls, s, p)))
	}
}

func indexRecord(args []string) {
	k := take{}
	dir, rest, fl := flags("index record", "record a test into the index, as codetrace record does", args, func(fl *flag.FlagSet) {
		fl.StringVar(&k.lang, "lang", "", "language: "+builtin()+", or NAME for the program codetrace-lang-NAME (default: by the build file)")
		fl.StringVar(&k.pkg, "pkg", "", "package or project with the test, as for record")
		fl.StringVar(&k.run, "run", "", "test name, as for record. Of one test alone, or the index can't say which it was")
		fl.StringVar(&k.title, "title", "", "title of the recording")
		fl.StringVar(&k.skip, "skip", "", "regexp of files to leave out (default: as in the recording of this test that is there)")
		fl.StringVar(&k.redact, "redact", "", "regexp of the names of fields, variables and functions whose values or results to redact. What was redacted in the recording that is there stays so, unless this is given as ''")
		fl.DurationVar(&k.timeout, "timeout", defaultLimit, "stop the test after this long, as for record")
		fl.BoolVar(&k.anew, "new", false, "take the new recording also if the one that is there has a story that is lost with it. Without this, that one stays while the code hasn't changed")
	})
	if k.run == "" || len(rest) > 0 {
		die("index record needs -run, and takes no other argument")
	}
	k.dir, k.said = dir, chosen(fl)
	ix, a, unlock := changing(dir, k.lang, false)
	defer unlock()
	must(ix.compare(a))
	_, _, err := ix.record(k)
	must(err)
}

// record makes a whole recording and takes it in, or keeps the one that is there.
func (ix *Index) record(k take) (at int, kept bool, err error) {
	if i := ix.test(ix.testOf(k.run, k.pkg)); i >= 0 && k.title == "" { // not the regexp for it
		k.title = ix.Tests[i].Name
	}
	i, t, kept, err := ix.takeIn(k)
	if err != nil {
		return -1, false, err
	}
	if kept {
		return i, true, nil
	}
	p, err := ix.recording(i)
	if err != nil {
		return -1, false, err
	}
	fmt.Printf("%d calls, %s -> %s\n", t.Check.Enters, t.Check.brief(), p)
	if of := ix.Recordings[i].Of; of != "" {
		fmt.Printf("it is of a part of %s, so it doesn't count as the recording of that\n", oneLine(of))
	} else if ix.Recordings[i].Test == "" {
		fmt.Printf("%s doesn't name exactly one test that the index knows, so the recording counts for none\n", oneLine(k.run))
	}
	return i, false, nil
}

func indexAdd(args []string) {
	lang := ""
	dir, files, _ := flags("index add", "copy recordings into the index", args, func(fl *flag.FlagSet) {
		fl.StringVar(&lang, "lang", "", "language: "+builtin()+", or NAME for the program codetrace-lang-NAME (default: by the build file)")
	})
	if len(files) == 0 {
		die("index add needs the file of a recording")
	}
	dir, err := realDir(dir)
	must(err)
	var ts []*Trace
	for _, f := range files {
		t, _, _ := open("index add", []string{"-t", f}, nil)
		if t.Root != dir {
			die("%s is a recording of %s, not of %s", f, oneLine(t.Root), dir)
		}
		if err := t.check(nil); err != nil {
			die("%s: %v", f, err)
		}
		ts = append(ts, t)
	}
	ix, a, unlock := changing(dir, lang, false)
	defer unlock()
	must(ix.compare(a))
	for i, t := range ts {
		if t.Lang.ID != ix.Lang.ID {
			die("%s is of %s, and the index of %s", files[i], oneLine(t.Lang.Name), ix.Lang.Name)
		}
		test := ""
		if m := goCommand.FindStringSubmatch(t.Command); m != nil {
			test = ix.testOf(m[1], m[2])
		}
		if o := ix.before(test); o >= 0 && t.digest().lessHidden(ix.Recordings[o]) {
			die("%s: %v", files[i], errLessHidden)
		}
		if l, _ := ix.redactions(-1); t.digest().lessHidden(Recording{Redact: l}) {
			fmt.Printf("%s: it can show values that other recordings of the index have redacted, with -redact %s\n", files[i], oneLine(inShell(strings.Join(l, "|"))))
		}
		k, err := ix.keepRecording(t, test, false)
		must(err)
		p, err := ix.recording(k)
		must(err)
		if test == "" {
			test = "a test that the index can't tell"
		}
		fmt.Printf("%s: %d calls of %s -> %s\n", files[i], len(t.Nodes), test, p)
	}
}

// indexRemove deletes only what codetrace wrote: see index_home.go.
func indexRemove(args []string) {
	dir, _, _ := flags("index remove", "delete the index with its recordings", args, nil)
	dir, err := realDir(dir)
	must(err)
	home, err := indexHome(dir)
	must(err)
	if !exists(home, "index.json") {
		die("%v", &noIndex{fromHere(dir)})
	}
	if !ownHome(home) {
		die("%s isn't a folder that codetrace index made, so nothing there is deleted", home)
	}
	unlock, err := owning(home) // whoever makes or changes it comes to the end first
	must(err)
	defer unlock()
	kept, err := removeIndex(home)
	must(err)
	fmt.Println("deleted the index in", home)
	if kept != nil {
		fmt.Println("this isn't from codetrace, so it stays:", oneLine(listed(kept)))
	}
}

func find(args []string) {
	var most *int
	var rec *bool
	k := take{timeout: defaultLimit}
	dir, names, fl := flags("find FUNCTION", "the tests that reach a function, best first: "+betterSays+". The function is named as in Service.Create, or by its place, as in orders/orders.go:40", args, func(fl *flag.FlagSet) {
		most = fl.Int("n", 10, "how many tests to list")
		rec = fl.Bool("record", false, "record the first of them into the index")
		fl.StringVar(&k.redact, "redact", "", "for -record: regexp of names whose values to redact. What was redacted in a recording of the test before stays so, unless this is given as ''")
	})
	if len(names) != 1 {
		die("find needs one function, such as codetrace find Service.Create")
	}
	ix, err := openIndex(dir)
	must(err)
	fns, err := ix.find(names[0])
	must(err)
	if *rec && len(fns) > 1 {
		die("%s are %d functions. Name the one to record", names[0], len(fns))
	}
	for i, fn := range fns {
		if i > 0 {
			fmt.Println()
		}
		ix.found(fn, *most)
	}
	if !*rec {
		return
	}
	r := ix.reach(fns[0])
	i := slices.IndexFunc(r.Hits, func(h Hit) bool { return h.Test >= 0 })
	if i < 0 {
		die("no test is known to reach it")
	}
	test := ix.Tests[r.Hits[i].Test]
	ix, _, unlock := changing(dir, "", false)
	defer unlock()
	a, err := pick(ix.Adapter, ix.Dir)
	must(err)
	must(ix.compare(a))
	at := ix.test(test.ID)
	if at < 0 {
		die("%s is gone", test.ID)
	}
	k.dir, k.skip, k.said = ix.Dir, ix.Options.Skip, chosen(fl)
	k.run, k.pkg = ix.runs(at)
	k.title = test.Name
	_, _, err = ix.record(k)
	must(err)
}

// found prints what is known of a function.
func (ix *Index) found(fn, most int) {
	f, r := ix.Fns[fn], ix.reach(fn)
	fmt.Print(oneLine(fmt.Sprintf("%s (%s:%d): ", ix.fname(fn), f.File, f.Line)))
	switch n, others := r.tests(ix); r.State {
	case reached:
		if fmt.Print("reached by "); n > 0 {
			fmt.Print(count(n, "test", "tests"))
		}
		if n > 0 && others > 0 {
			fmt.Print(", and seen in ")
		}
		if others > 0 {
			fmt.Print(count(others, "recording that doesn't tell of which test it is", "recordings that don't tell of which tests they are"))
		}
	case atStart:
		fmt.Print("only runs before or after the tests, not in one")
	case unreached:
		fmt.Print("no test reaches it")
	default:
		if !r.Apart {
			fmt.Print("unknown")
		}
	}
	if r.Apart {
		fmt.Print(oneLine(r.Why))
	} else if r.Why != "" {
		fmt.Printf(": %s", oneLine(r.Why))
	}
	fmt.Println()
	if len(r.Hits) > 1 {
		fmt.Println("best first:", betterSays)
	}
	for i, h := range r.Hits {
		if i == most {
			fmt.Printf("  … %d more, -n shows them\n", len(r.Hits)-i)
			break
		}
		name, s := "a test that the index can't tell", []string{}
		if h.Test >= 0 {
			t := ix.Tests[h.Test]
			if name = t.ID; t.Result != "passed" && t.Result != "" {
				s = append(s, t.Result)
			}
			if t.Blind { // see plainly
				s = append(s, "failed at first and "+t.Result+" when it ran again without what the index adds to Go's own library, so it may be flaky")
			}
		}
		if h.Of > 0 {
			s = append(s, fmt.Sprintf("runs %d of its %s", h.Ran, count(h.Of, "piece", "pieces")))
		} else if !h.Old {
			s = append(s, "seen in a recording")
		}
		s = append(s, count(h.Fns, "function", "functions")+" in all")
		if h.Gone {
			s = append(s, "only in a recording. By its coverage it doesn't reach it now")
		} else if h.Undated {
			s = append(s, "and nobody knows whether something changed since")
		} else if h.Old {
			s = append(s, "before a change")
		}
		fmt.Println(" ", oneLine(name+": "+strings.Join(s, ", ")))
		if h.Recording >= 0 {
			p, _ := ix.recording(h.Recording)
			at := ""
			if h.Call >= 0 {
				at = fmt.Sprintf(" %d", h.Call)
			}
			fmt.Println("    recorded: codetrace show -t " + inShell(p) + at)
		}
	}
	if len(r.Maybe) > 0 {
		var l []string
		for _, t := range r.Maybe {
			l = append(l, ix.Tests[t].ID)
		}
		fmt.Println("  nobody can tell for:", oneLine(listed(l)))
	}
	if ix.Unlisted && r.State == reached {
		fmt.Println("  files with tests have changed, so there may be more")
	}
	if i := slices.IndexFunc(r.Hits, func(h Hit) bool { return h.Test >= 0 }); i >= 0 && r.Hits[i].Recording < 0 {
		run, pkg := ix.runs(r.Hits[i].Test)
		s := "codetrace record -run " + inShell(run)
		if pkg != "" {
			s += " -pkg " + inShell(pkg)
		}
		s += ix.optionsFor(ix.Tests[r.Hits[i].Test].ID) + fromHere(ix.Dir)
		fmt.Println("to see what it does there:", s)
	}
}
