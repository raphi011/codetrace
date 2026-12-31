package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const pathUsage = `codetrace path: some stories in an order that introduces the project to someone new

  codetrace path propose [-o path.json]   which tests to tell, and in which order. Needs codetrace index
  codetrace path record path.json         record the stops that need it into the index, and add their stories
  codetrace path refit path.json [STOP]   where the calls of a story are in a new recording. A proposal, for you to read
  codetrace path check path.json          what is missing or out of date, and what the path leaves out. Runs nothing
  codetrace path view path.json           write the pages and open the first one

The file has names of tests and your words, no source and no values, so it can be in the repository. codetrace guide path says how to
make one. Add -h to any of them for its options.
`

func pathCommand(args []string) {
	what := ""
	if len(args) > 0 {
		what, args = args[0], args[1:]
	}
	switch what {
	case "propose":
		pathPropose(args)
	case "record":
		pathRecord(args)
	case "refit":
		pathRefit(args)
	case "check":
		pathCheck(args)
	case "view":
		pathView(args)
	case "", "help", "-h", "--help":
		fmt.Print(pathUsage)
	default:
		fmt.Fprint(os.Stderr, pathUsage)
		os.Exit(2)
	}
}

func pathPropose(args []string) {
	n, out := 0, ""
	dir, rest, _ := flags("path propose", "which tests to tell someone new, in which order. A proposal: change it as you like", args, func(fl *flag.FlagSet) {
		fl.IntVar(&n, "n", 7, "how many stops at most")
		fl.StringVar(&out, "o", "", "write it to this new file, for you to go on with")
	})
	if out != "" {
		must(mayWrite(out, nil, "-o"))
	}
	if len(rest) > 0 || n < 1 || n > maxStops {
		die("path propose takes no other argument, and -n is 1 to %d", maxStops)
	}
	ix, err := openIndex(dir)
	must(err)
	if ix.Tool == "" {
		die("which tests reach what isn't known for %s, so nothing can be proposed. Choose the tests yourself: codetrace guide path has the format", ix.Lang.Name)
	}
	ps, left := ix.propose(n)
	if len(ps) == 0 {
		die("the index has no test that passed and is up to date (%s). Run codetrace index first", cmp.Or(strings.Join(left, ", "), "it has none at all"))
	}
	fmt.Printf("A path through %s, from what its tests run:\n\n", oneLine(ix.Module))
	seen := map[int]bool{}
	for i, p := range ps {
		fmt.Printf("%2d. %s\n    %s\n", i+1, oneLine(ix.Tests[p.test].ID), oneLine(p.says()))
		for f := range p.fns {
			seen[f] = true
		}
	}
	fmt.Printf("\nHow they were chosen:\n%s\n", pathSays)
	if left != nil {
		fmt.Printf("Tests left out: %s\n", strings.Join(left, ", "))
	}
	if ix.Unlisted {
		fmt.Println("Files with tests have changed, so there may be tests that the index doesn't know: codetrace index")
	}
	fmt.Println()
	own := ix.own()
	fns := map[string][]int{}
	for i, f := range ix.Fns {
		if own(i) == i {
			fns[f.Pkg] = append(fns[f.Pkg], i)
		}
	}
	by, none := ix.testsOf(own), true
	for _, k := range slices.Sorted(maps.Keys(fns)) {
		if !slices.ContainsFunc(fns[k], func(f int) bool { return seen[f] }) {
			fmt.Println(oneLine(fmt.Sprintf("Not reached: %s, %s: %s", k, count(len(fns[k]), "function", "functions"), ix.leftOut(fns[k], by[k]))))
			none = false
		}
	}
	if none {
		fmt.Println("It reaches something in every package.")
	}
	if out == "" {
		fmt.Println("Which test means the most only you can tell. -o path.json writes this as a file to go on with.")
		return
	}
	file := absolute(out)
	home, err := realDir(filepath.Dir(file))
	must(err)
	at, err := filepath.Rel(home, ix.Dir)
	must(err)
	if at == "." {
		at = ""
	}
	p := ix.asPath(ps, filepath.ToSlash(at), cmp.Or(fileName(strings.TrimSuffix(filepath.Base(file), ".json")), "path")+"-stories")
	p.file = filepath.Join(home, filepath.Base(file))
	_, err = p.module()
	must(err)
	b, err := indented(p)
	must(err)
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // it can be someone's work
	must(err)
	_, err = f.Write(b)
	must(errors.Join(err, f.Close()))
	fmt.Printf("wrote %s. Change what you like, then: codetrace path record %s\n", out, inShell(out))
}

// indented is JSON for people, who see <, > and & as they are.
func indented(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(v)
	return b.Bytes(), err
}

// pathFile parses the options of a command that takes a path file.
func pathFile(name, does string, args []string, more func(*flag.FlagSet)) *Path {
	p, rest := pathArgs(name, does, args, more)
	if len(rest) > 0 {
		die("%s needs one path file, and no other argument", name)
	}
	return p
}

// pathArgs also gives what stands after the file.
func pathArgs(name, does string, args []string, more func(*flag.FlagSet)) (*Path, []string) {
	fl := flag.NewFlagSet(name, flag.ExitOnError)
	fl.Usage = func() { fmt.Fprintf(fl.Output(), "codetrace %s FILE: %s\n", name, does); fl.PrintDefaults() }
	if more != nil {
		more(fl)
	}
	var files []string
	for {
		must(fl.Parse(args))
		if fl.NArg() == 0 {
			break
		}
		files, args = append(files, fl.Arg(0)), fl.Args()[1:]
	}
	if files == nil {
		die("%s needs one path file. codetrace path propose -o path.json makes one", name)
	}
	p, err := loadPath(files[0])
	must(err)
	return p, files[1:]
}

// notesFile is what annotate takes, made from what a recording has.
func (n Notes) notesFile() ([]byte, error) {
	type fn struct {
		Fn   string `json:"fn"`
		Text string `json:"text"`
	}
	out := struct {
		Summary   *Note    `json:"summary,omitempty"`
		Functions []fn     `json:"functions,omitempty"`
		Notes     []Note   `json:"notes,omitempty"`
		Hide      []string `json:"hide,omitempty"`
		Story     []Step   `json:"story,omitempty"`
	}{Summary: n.Summary, Notes: slices.Clone(n.List), Hide: n.Hide, Story: n.Story}
	for _, k := range slices.Sorted(maps.Keys(n.Functions)) {
		out.Functions = append(out.Functions, fn{k, n.Functions[k]})
	}
	for i := range out.Notes {
		out.Notes[i].ID = ""
	}
	return indented(out)
}

const cantLast = "If a value is another one in each run, as a time or a random ID is, it can't last: leave it out, or name what stays the same"

func pathRecord(args []string) {
	if recordPath(args) > 0 {
		cleanup()
		os.Exit(1)
	}
}

// looked takes down that the author read a story that can be about other calls, and found it right.
func (p *Path) looked(ix *Index, n int) error {
	s := p.Stops[n-1]
	x := p.stop(ix, s)
	if x.recording < 0 || x.other || !x.told() || ix.facts(x.recording).look == nil {
		return fmt.Errorf("%s: there is nothing to look at. codetrace path check %s says how it is", x.Test, inShell(p.file))
	} else if x.behind {
		return fmt.Errorf("%s: %s has another story than the recording, so record the path: codetrace path record %s", x.Test, oneLine(s.Notes), inShell(p.file))
	}
	t, err := ix.trace(x.recording)
	if err != nil {
		return err
	}
	at, err := ix.recording(x.recording)
	if err != nil {
		return err
	}
	t.Look = nil
	t.save(at)
	ix.forgetEarlier(ix.Recordings[x.recording].Test)
	fmt.Printf("%2d. %s\n    its story counts as written for the recording of %s now\n", n, x.Test, t.Date)
	return nil
}

// recordPath returns how many stops it couldn't do.
func recordPath(args []string) (bad int) {
	all, anew, looked, lang := false, 0, 0, ""
	var k take
	p := pathFile("path record", "records the stops that aren't recorded here or whose code has changed into the index, and adds their stories", args, func(fl *flag.FlagSet) {
		fl.BoolVar(&all, "all", false, "record all of them again. While the code hasn't changed, a recording stays if its story doesn't hold on the new one")
		fl.IntVar(&anew, "new", 0, "record the stop with this number again, and take the new recording whatever becomes of its story. codetrace path refit then helps to write that anew")
		fl.IntVar(&looked, "looked", 0, "record nothing, and take down that you read the story of the stop with this number and it is about the right calls. For one that path check says LOOK of")
		fl.StringVar(&lang, "lang", "", "language: "+builtin()+", or NAME for the program codetrace-lang-NAME (default: by the build file)")
		fl.DurationVar(&k.timeout, "timeout", defaultLimit, "stop a test after this long, as for record")
	})
	if anew < 0 || anew > len(p.Stops) {
		die("-new is the number of a stop, 1 to %d", len(p.Stops))
	} else if looked < 0 || looked > len(p.Stops) || looked > 0 && (all || anew > 0) {
		die("-looked is the number of a stop, 1 to %d, and goes without -all and -new", len(p.Stops))
	}
	dir, err := p.module()
	must(err)
	ix, a, unlock := changing(dir, lang, false)
	defer unlock()
	must(ix.compare(a))
	fail := func(f string, a ...any) {
		bad++
		fmt.Printf("    "+f+"\n", a...)
	}
	if looked > 0 {
		if err := p.looked(ix, looked); err != nil {
			fmt.Printf("%2d. %v\n", looked, err)
			return 1
		}
		return 0
	}
	for i, s := range p.Stops {
		x := p.stop(ix, s)
		fmt.Printf("%2d. %s\n", i+1, x.Test)
		if x.State == stopLost {
			fail("%s", strings.Join(x.Say, ". "))
			continue
		}
		b, _, err := p.story(s)
		if err != nil {
			fail("%s", oneLine(err.Error()))
			continue
		}
		var was *Trace
		var told []Step // the story that the recording had
		if x.recording >= 0 {
			if was, _ = ix.trace(x.recording); was != nil {
				told = slices.Clone(was.Notes.Story)
			}
		}
		var look *Look
		if was != nil {
			look = was.Look
		}
		if b == nil && was != nil && len(was.Notes.Story) > 0 { // it has only the recording, which a new one replaces
			if s.Notes == "" {
				if all || anew == i+1 || ix.Recordings[x.recording].Age.Old || x.other {
					fail(`its story is only in the recording. Give the stop a file for it, as in "notes": "stories/%d.json", or it's lost with a new recording`, i+1)
					continue
				}
			} else {
				b, err = was.Notes.notesFile()
				must(err)
				to := filepath.Join(filepath.Dir(p.file), filepath.FromSlash(s.Notes))
				must(os.MkdirAll(filepath.Dir(to), 0o755))
				must(os.WriteFile(to, b, 0o644))
				fmt.Printf("    its story is now in %s, too. That has values of the recording: look at them before you commit it\n", s.Notes)
			}
		}
		kept, fresh, hides := false, false, false
		if all || anew == i+1 || was == nil || x.other || ix.Recordings[x.recording].Age.Old {
			k.story, k.all, k.anew = b, true, anew == i+1
			k.force = fmt.Sprintf("codetrace path record -new %d %s", i+1, inShell(p.file))
			k.said = map[string]bool{"skip": true} // the stop has it, or wants none
			k.dir, k.pkg, k.run, k.skip, k.redact, k.title = dir, s.Pkg, s.Run, s.Skip, s.Redact, x.Title
			if was != nil && b != nil && !x.other && was.refuses(b) == "" { // so it was written for that one, and not for the one that comes now
				had := jsonText(was.Notes)
				was.takeNotes(s.Notes, b, func(string, ...any) {})
				if jsonText(was.Notes) != had {
					if writtenAnew(told, was.Notes.Story) {
						was.Look = nil
					}
					at, err := ix.recording(x.recording)
					must(err)
					was.save(at)
				}
			}
			var old *Recording
			if x.recording >= 0 {
				r := ix.Recordings[x.recording]
				old = &r
			}
			fmt.Print("    ")
			n, stays, err := ix.record(k)
			if err != nil {
				fail("%s", oneLine(err.Error()))
				continue
			}
			x.recording, kept, fresh = n, stays, !stays
			hides = old != nil && !kept && ix.Recordings[n].hidesMore(*old)
			if !ix.Recordings[x.recording].fits(s) {
				fail("so it still has other options than the stop: -skip or -redact")
			}
		} else if says := ix.Recordings[x.recording].Age.Says; says != nil {
			fmt.Printf("    is recorded, and nothing is known to have changed since. But %s\n", oneLine(strings.Join(says, ", and ")))
		} else {
			fmt.Println("    is recorded, and nothing has changed since")
		}
		if a := ix.facts(x.recording).against; a != nil {
			if !kept {
				fmt.Printf("    But %s\n", oneLine(a.says()))
			}
			if a.doubts() {
				bad++
			}
		}
		at, err := ix.recording(x.recording)
		must(err)
		if b == nil {
			fmt.Printf("    has no story yet. Read it with codetrace outline -t %s\n", inShell(at))
			if s.Notes != "" {
				fmt.Printf("    then write the story to %s and run this again\n", s.Notes)
			}
			continue
		}
		t, err := ix.trace(x.recording)
		must(err)
		value, had := false, jsonText(t.Notes)
		n, no, hide := t.takeNotes(s.Notes, b, func(f string, a ...any) {
			fmt.Printf(f+"\n", a...)
			for _, x := range a {
				if err, ok := x.(error); ok {
					value = value || errors.As(err, &otherValue{})
				}
			}
		})
		t.Title = x.Title // the author may have found a better one
		t.save(at)
		t.toCache(hide)
		test := ix.Recordings[x.recording].Test
		old, _ := ix.earlier(test)
		switch {
		case no > 0:
			fmt.Printf("    %s added from %s\n", count(n, "note", "notes and steps"), s.Notes)
			fail("%d rejected", no)
			if value && !hides {
				fmt.Printf("    %s\n", cantLast)
			}
			switch {
			case hides:
				fmt.Printf("    That is because redact or skip of the stop hides more now: values are redacted, and calls can be missing and have other numbers. path refit can't help here, as the recording of before showed them and is gone. Read the new one: codetrace outline -t %s\n", inShell(at))
			case old != nil:
				if old.parallel() || t.parallel() {
					fmt.Printf("    %s\n", numbersDiffer)
				}
				fmt.Printf("    The recording that the story was written for is set aside, so codetrace path refit %s %d can propose the new numbers\n", inShell(p.file), i+1)
			case t.parallel():
				fmt.Printf("    %s, so a story about one can be right and not hold on another\n", numbersDiffer)
			}
		case kept: // it has them already
		case jsonText(t.Notes) == had && n > 0:
			fmt.Printf("    has the story of %s\n", s.Notes)
		default:
			fmt.Printf("    %s added from %s\n", count(n, "note", "notes and steps"), s.Notes)
		}
		if no > 0 || len(t.Notes.Story) == 0 {
			continue
		}
		before, why := old, []string(nil)
		if before == nil && hides {
			before = was
		}
		switch {
		case len(told) > 0 && writtenAnew(told, t.Notes.Story) || old != nil && (writtenAnew(old.Notes.Story, t.Notes.Story) || old.refuses(b) != ""):
			look = nil // somebody wrote it anew, and for this one
		case look != nil && old == nil && fresh: // what it said can be about the recording that is gone
			look = &Look{Date: look.Date, Why: "that recording is gone, so nobody can compare them"}
		case before != nil && len(before.Notes.Story) > 0:
			d := before.otherCalls(t, b)
			if why = d.asks(); why == nil && d.other != nil {
				fmt.Printf("    %s other times or random IDs than before, and nothing else differs\n", count(len(d.other), "call of the story has", "calls of the story have"))
			}
			if look = nil; why != nil {
				look = &Look{Date: before.Date, Why: firstThree(why)}
				if hides { // the reason can have what is redacted now
					look.Why = "that recording showed what redact or skip hides now, so nobody can compare all of it"
				}
			}
		}
		if look == nil {
			ix.forgetEarlier(test)
		}
		if jsonText(look) != jsonText(t.Look) {
			t.Look = look
			t.save(at)
		}
		if look != nil {
			bad++
			fmt.Printf("    LOOK: %s\n    %s\n", oneLine(look.says()), p.lookAt(s))
			if old != nil {
				fmt.Printf("    The recording that it was written for is set aside: codetrace path refit %s %d compares both\n", inShell(p.file), i+1)
			}
		}
	}
	fmt.Printf("codetrace path check %s says what else is missing\n", inShell(p.file))
	return bad
}

func pathCheck(args []string) {
	p := pathFile("path check", "what is missing or out of date, and what the path leaves out. It runs no test, and fails if something has to be done", args, nil)
	r, err := p.report()
	must(err)
	if !r.print() {
		os.Exit(1)
	}
}

// together puts stops that lack the same into one line.
func together(faults []string) (out []string) {
	at := map[string]int{}
	for _, f := range faults {
		n, what, ok := strings.Cut(strings.TrimPrefix(f, "stop "), " lacks ")
		if !ok || !strings.HasPrefix(f, "stop ") {
			out = append(out, f)
		} else if i, was := at[what]; was {
			stops := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(out[i], " lacks "+what), " lack "+what), "stops "), "stop ")
			out[i] = "stops " + stops + ", " + n + " lack " + what
		} else {
			at[what] = len(out)
			out = append(out, f)
		}
	}
	return out
}

// untouched is how many functions there are, if no story reaches one of them.
func (r *PathReport) untouched() (fns int) {
	for _, x := range r.Parts {
		if x.Told+x.Ran > 0 {
			return 0
		}
		fns += x.Fns
	}
	return fns
}

// print says it on the terminal, and whether all is well.
func (r *PathReport) print() bool {
	good := len(r.Faults) == 0
	fmt.Printf("%s: %s through %s\n", oneLine(r.Title), count(len(r.Stops), "stop", "stops"), oneLine(r.Project))
	fmt.Println("What a title and the words of a stop say is the author's. This is what the recordings and the index say:")
	words := map[string]string{stopReady: "the story holds", stopStale: "OUT OF DATE", stopDoubt: "A LATER RUN DOESN'T BEAR IT OUT", stopLook: "LOOK: IT CAN BE ABOUT OTHER CALLS", stopUntold: "NO STORY", stopWrong: "THE STORY DOESN'T HOLD", stopNone: "NOT RECORDED", stopLost: "NO SUCH TEST"}
	for i, s := range r.Stops {
		good = good && s.good()
		fmt.Printf("%2d. %s\n    %s: %s", i+1, oneLine(s.Title), s.Test, words[s.State])
		if s.told() {
			fmt.Printf(", %s. %s ran, %d for the first time", count(len(s.Steps), "step", "steps"), count(s.Fns, "function", "functions"), s.New)
			if s.NewPkgs != nil && len(s.NewPkgs) > 0 {
				fmt.Printf(", first in %s", oneLine(strings.Join(s.NewPkgs, ", ")))
			}
		}
		fmt.Println()
		for _, x := range s.Say {
			fmt.Printf("    %s\n", x)
		}
	}
	fmt.Println("What the stories reach:")
	parts := r.Parts
	if fns := r.untouched(); fns > 0 {
		fmt.Printf("  NOTHING yet, as no stop has a story that holds: %s in %s\n", count(fns, "function", "functions"), count(len(parts), "package", "packages"))
		parts = nil
	}
	for _, x := range parts {
		s := fmt.Sprintf("%s: %d of %s shown in a story, %d more ran", x.Pkg, x.Told, count(x.Fns, "function", "functions"), x.Ran)
		if x.Told+x.Ran == 0 {
			s = fmt.Sprintf("%s: NOTHING of its %s. %s", x.Pkg, count(x.Fns, "function", "functions"), x.Why)
		}
		fmt.Println(" ", oneLine(s))
	}
	for _, x := range slices.Concat(r.Notes, together(r.Faults)) {
		fmt.Println(oneLine(x))
	}
	if slices.ContainsFunc(r.Stops, func(s StopReport) bool {
		return !s.good() && s.State != stopLost && s.State != stopDoubt && s.State != stopLook
	}) {
		first := ""
		if !slices.ContainsFunc(r.Stops, func(s StopReport) bool {
			return !s.good() && s.State != stopLost && s.State != stopDoubt && s.State != stopLook && !s.untold
		}) {
			first = "write the stories, then "
		}
		fmt.Println("to go on:", first+r.Do)
	}
	return good
}

// pathPage is what a page of a path knows: the first one all of it, that of a stop where it is.
type pathPage struct {
	*PathReport
	At   int    `json:"at"`   // the stop, or -1
	Home string `json:"home"` // the first page
	Map  string `json:"map"`  // of the project, or empty
}

// first is the page with all stops. In serve it has an id, and the list of recordings to go to.
func (r *PathReport) first(id, toMap string) (string, error) {
	page, ok := put(viewer, "path", pathPage{r, -1, "", toMap})
	if ok && id != "" {
		page, ok = put(page, "shelf", map[string]any{"id": id})
	}
	if !ok {
		return "", errors.New("the built-in viewer is damaged")
	}
	return pageFrom(page, r.Title, nil, nil)
}

// around puts the way to the other stops into the page of one.
func (r *PathReport) around(page string, at int, home string) (string, error) {
	c := *r
	c.Parts, c.Notes, c.Faults = nil, nil, nil
	page, ok := put(page, "path", pathPage{&c, at, home, ""})
	if !ok {
		return "", errors.New("the built-in viewer is damaged")
	}
	return page, nil
}

func pathView(args []string) {
	out, quiet := "", false
	p := pathFile("path view", "write the page of the path and one for each story, and open the first", args, func(fl *flag.FlagSet) {
		fl.StringVar(&out, "o", "", "folder to write them to. They hold source and values, so they don't belong in the repository (default: beside the index, in your cache)")
		fl.BoolVar(&quiet, "no-open", false, "only write the pages")
	})
	r, err := p.report()
	must(err)
	if out != "" {
		for i := range r.Stops {
			if r.Stops[i].told() { // else nothing is written there
				must(mayWrite(filepath.Join(out, fmt.Sprintf("stop-%d.html", i+1)), ourPage, "-o"))
			}
		}
		must(mayWrite(filepath.Join(out, "index.html"), ourPage, "-o"))
	}
	if out == "" {
		out, err = indexHome(r.dir)
		must(err)
		out, err = ownFolder(out, "pages", cmp.Or(fileName(strings.TrimSuffix(filepath.Base(p.file), ".json")), "path"))
		must(err)
	}
	must(os.MkdirAll(out, 0o700))
	for i := range r.Stops {
		if s := &r.Stops[i]; s.told() {
			s.Href = fmt.Sprintf("stop-%d.html", i+1)
		}
	}
	for i, s := range r.Stops {
		file := filepath.Join(out, fmt.Sprintf("stop-%d.html", i+1))
		if !s.told() { // of an earlier time
			if ownPage(file) {
				must(os.Remove(file))
			}
			continue
		}
		t, err := r.ix.trace(s.recording)
		must(err)
		page, err := pageFrom(viewer, s.Title, t, editing(here(), t))
		must(err)
		page, err = r.around(page, i, "index.html")
		must(err)
		must(putPage(file, page))
	}
	page, err := r.first("", "")
	must(err)
	file := filepath.Join(out, "index.html")
	must(putPage(file, page))
	fmt.Println("wrote", absolute(file))
	if n := len(slices.DeleteFunc(slices.Clone(r.Stops), StopReport.told)); n > 0 {
		fmt.Printf("%s no story to read. codetrace path check says why\n", count(n, "stop has", "stops have"))
	}
	if !quiet && browse(absolute(file)) != nil {
		fmt.Println("open it in your browser")
	}
}

// ---- in serve

// showPath answers with the page of a path, or with that of a recording that was opened from one, if it is about either.
func (s *server) showPath(w http.ResponseWriter, what string, q url.Values) bool {
	id, at := what, -1
	if q.Has("path") {
		id, at = q.Get("path"), 0
	}
	c := s.find(id)
	if c == nil {
		return false
	}
	p, err := c.asPath()
	if p == nil && err == nil {
		return false
	}
	fail := func(err error) bool {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", pagesCSP)
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, s.listPage("The path can't be opened: "+err.Error()+"."))
		return true
	}
	if err != nil {
		return fail(err)
	}
	r, err := p.report()
	if err != nil {
		return fail(err)
	}
	for i := range r.Stops {
		x := &r.Stops[i]
		if !x.told() {
			continue
		}
		file, err := r.ix.recording(x.recording)
		if err != nil {
			return fail(err)
		}
		b := s.book(file, filepath.Dir(file))
		x.Href = "../" + b.id + "/?path=" + id
		if at >= 0 && b.id == what {
			at = i + 1
		}
	}
	page := ""
	if at < 0 {
		toMap, all := "", s.projects()
		if i := slices.IndexFunc(all, func(x indexedProject) bool { return x.Dir == r.dir }); i >= 0 {
			toMap, r.Project = "../"+mapPrefix+all[i].ID+"/", all[i].Name // as the start page and the map call it
		}
		page, err = r.first(id, toMap)
	} else if at == 0 { // it was recorded again since, or left the path
		return fail(errors.New("this story isn't in it any more. Open the path again"))
	} else {
		b := s.find(what)
		if page, err = b.page(); err == nil {
			s.keep(b)
			page, err = r.around(page, at-1, "../"+id+"/")
		}
	}
	if err != nil {
		return fail(err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", pagesCSP)
	io.WriteString(w, page)
	return true
}

var pagesCSP = servedCSP + "; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// asPath reads the file if it's a path. If it is something else there is neither a path nor an error.
func (c *chat) asPath() (*Path, error) {
	f, err := c.open()
	if err != nil {
		return nil, nil // show says why
	}
	defer f.Close()
	b := make([]byte, 200)
	n, _ := io.ReadFull(f, b)
	if !isPath(b[:n]) {
		return nil, nil
	}
	return loadPath(c.path)
}

// pathCard is what the list says of a file that begins like a path, or nothing if it is something else after all.
func pathCard(b []byte) *card {
	p, err := readPath(b)
	if err != nil {
		if !bytes.Contains(b, []byte(`"stops"`)) {
			return nil
		}
		return &card{Kind: "path", Bad: err.Error()}
	}
	return &card{Kind: "path", Title: p.Title, Steps: len(p.Stops)}
}
