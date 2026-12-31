package main

import (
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
	"time"
)

const reviewVersion = 3 // of the review file

// Review is a list of findings, each with the recordings that prove it.
type Review struct {
	Review   int        `json:"review"`
	Title    string     `json:"title"`
	Path     string     `json:"path,omitempty"` // of the file, for the page
	Root     string     `json:"root"`
	Findings []*Finding `json:"findings"`

	Attempts map[string]int `json:"attempts,omitempty"` // how often a proof of each was recorded, also of dropped ones
}

// Finding is what the reviewer claims, and the runs that it is checked against. All of Claims is
// the reviewer's words. Only what Proof says was measured.
type Finding struct {
	Claims
	Proof   Proof    `json:"proof"`
	Changed []string `json:"changed,omitempty"` // for the page: recorded files that changed since
}

// Claims is the part an agent writes.
type Claims struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Title    string   `json:"title"`
	Claim    string   `json:"claim"`
	Evidence []Ev     `json:"evidence,omitempty"`
	Actual   *Ev      `json:"actual"`
	Expected Expected `json:"expected"`
	Fixed    *Ev      `json:"fixed,omitempty"`  // what actual became with the fix
	Same     []Pair   `json:"same,omitempty"`   // what the fix left as it was
	Impact   string   `json:"impact,omitempty"` // shown as opinion
	Hide     []string `json:"hide,omitempty"`
	Ignore   []string `json:"ignore,omitempty"` // fields and arguments that may differ between runs of the same call
	Story    []Step   `json:"story"`
}

// Expected is what should have happened, and who says so. Without a source it is the reviewer.
type Expected struct {
	Value     text    `json:"value,omitempty"`
	Direction string  `json:"direction,omitempty"` // fewer or more, for calls and rounds
	Source    *Source `json:"source,omitempty"`
}
type Source struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Quote string `json:"quote"`
}
type Pair struct {
	Before Ev `json:"before"`
	After  Ev `json:"after"`
}

// Proof is what codetrace recorded and found out itself.
type Proof struct {
	Proven    bool     `json:"proven"`
	Reason    string   `json:"reason,omitempty"` // why it isn't
	Command   string   `json:"command"`
	Adapter   string   `json:"adapter"` // what recorded it: another program could have made it up
	Options   Options  `json:"options"`
	Runs      int      `json:"runs"`
	Held      int      `json:"held"`              // in how many of them all the evidence was the same
	Core      int      `json:"core"`              // in how many what was measured was the same
	Missed    []string `json:"missed,omitempty"`  // what wasn't the same in the others, and why
	Matched   []string `json:"matched,omitempty"` // calls that were taken for the same although something differed
	Lost      []string `json:"lost,omitempty"`    // calls that weren't there when it was run again
	Attempt   int      `json:"attempt"`           // how often this finding was run, until these runs
	Where     string   `json:"where,omitempty"`   // the call that was measured
	What      string   `json:"what,omitempty"`
	Got       string   `json:"got,omitempty"`
	Want      string   `json:"want,omitempty"`
	Now       string   `json:"now,omitempty"`       // with the fix
	Judgement bool     `json:"judgement,omitempty"` // only the reviewer says what was expected
	Said      *Said    `json:"said,omitempty"`      // or this line does
	Same      []string `json:"same,omitempty"`
	Tests     Tests    `json:"tests"`
	Changes   []Change `json:"changes"`

	Top    string            `json:"top"`           // what was copied
	Git    *Git              `json:"git,omitempty"` // of the module
	Status []string          `json:"status,omitempty"`
	Files  map[string]string `json:"files,omitempty"` // from top, with their hashes
	Env    map[string]string `json:"env,omitempty"`
	Notes  []string          `json:"notes,omitempty"` // what a reader should know about the runs
	Why    string            `json:"why,omitempty"`   // for the page: what the failed test said

	Before []*Trace `json:"before"` // the first is shown, the others only count
	After  []*Trace `json:"after,omitempty"`
	Packed []byte   `json:"packed,omitempty"` // in a file both are in here

	Says string `json:"says,omitempty"` // for the page: in how many runs it held
	Here bool   `json:"here,omitempty"` // for the page: this machine ran it. No file is believed that
}

// Options are those of review run, to do it again.
type Options struct {
	Run    string `json:"run"`
	Pkg    string `json:"pkg,omitempty"`
	Lang   string `json:"lang,omitempty"`
	Skip   string `json:"skip,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Redact string `json:"redact,omitempty"`
	Copy   string `json:"copy,omitempty"`
	With   string `json:"with,omitempty"`
	Env    string `json:"env,omitempty"`
	Times  int    `json:"times"`

	Timeout time.Duration `json:"timeout,omitempty"`
}

// Tests has what the test itself said in each run: passed, failed, or nothing if that isn't known.
type Tests struct {
	Before []string `json:"before"`
	After  []string `json:"after,omitempty"`
}

// Said is the whole line that a source quotes.
type Said struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Text      string `json:"text"`
	Committed bool   `json:"committed"` // or the reviewer may have written it
}

// Change is a file that isn't in the repository like this: added for the proof, or part of the fix.
type Change struct {
	File  string     `json:"file"`
	Fix   bool       `json:"fix,omitempty"`
	New   bool       `json:"new,omitempty"`
	Notes []string   `json:"notes,omitempty"` // what it does besides testing
	Lines []DiffLine `json:"lines"`
	Data  []byte     `json:"data,omitempty"` // all of it, to run it again
}
type DiffLine struct {
	Op string `json:"op"` // +, -, or empty
	N  int    `json:"n"`  // in the new file, for - in the old one
	T  string `json:"t"`
}

func isReview(b []byte) bool {
	var r struct{ Review int }
	return json.Unmarshal(b, &r) == nil && r.Review > 0
}

func openReview(path string) *Review {
	b, err := os.ReadFile(path)
	if err != nil {
		die("%v. Start one first: codetrace review start", err)
	}
	r := &Review{}
	if err := json.Unmarshal(b, r); err != nil {
		die("%s can't be read: %v", path, err)
	}
	if r.Review != reviewVersion {
		die("%s isn't a review from this version", path)
	}
	return r
}

func (r *Review) save(path string) {
	out := *r
	out.Findings = make([]*Finding, len(r.Findings))
	for i, f := range r.Findings {
		c := *f
		c.Proof = f.Proof.pack()
		if c.Proof.Here = false; f.Proof.Here {
			if err := keepRan(c.mark(r.Review, r.Root)); err != nil {
				fmt.Fprintln(os.Stderr, "codetrace: can't note that this was run here, so it will look like somebody else's:", err)
			}
		}
		out.Findings[i] = &c
	}
	b, err := json.Marshal(out)
	must(err)
	must(os.WriteFile(path+".tmp", b, 0o600))
	must(os.Rename(path+".tmp", path))
}

// update changes the review as it is on the disk now: another proof may have ended meanwhile.
func update(path string, change func(*Review)) {
	unlock, err := lock(path)
	must(err)
	defer unlock()
	r := openReview(path)
	change(r)
	r.save(path)
}

func (r *Review) find(id string) *Finding {
	for _, f := range r.Findings {
		if f.ID == id {
			return f
		}
	}
	return nil
}

// trace is one run of a finding: ID, or ID/after for the one with the fix.
func (r *Review) trace(id string) *Trace {
	id, run, _ := strings.Cut(id, "/")
	f := r.find(id)
	if f == nil {
		die("there is no finding %q, codetrace review lists them", id)
	}
	ts := f.Proof.Before
	switch {
	case run == "after":
		ts = f.Proof.After
	case run != "" && run != "before":
		die("a finding has the runs before and after, not %q", run)
	}
	switch {
	case len(ts) == 0 && run == "after":
		die("%s was never run with a fix: codetrace review run %s -fix DIR", id, id)
	case len(ts) == 0 || ts[0] == nil:
		die("%s was never run: codetrace review run %s", id, id)
	case ts[0].Version != version:
		die("%s was recorded by another version. Run its proof again: codetrace review run %s", id, id)
	}
	return ts[0]
}

// in is the run that evidence or a step names.
func (t *Trace) in(run string) (*Trace, error) {
	switch {
	case run == "":
		return t, nil
	case run != "after":
		return nil, fmt.Errorf("in is after, or left out, not %q", run)
	case t.after == nil:
		return nil, errors.New("there is no run with a fix")
	}
	return t.after, nil
}

const reviewUsage = `codetrace review: findings that were run

  codetrace review start [-dir MODULE] [-title TEXT]
  codetrace review run ID -run TestName -add DIR [-pkg ./api] [-fix DIR]
                               run the proof in a copy of the code and record it
  codetrace review add FILE    check a finding and add it ("-" reads stdin)
  codetrace review             list the findings
  codetrace review verify [-yes] [ID...]
                               run the proofs again, with the code as it is now
  codetrace review drop ID...  remove findings
  codetrace review view        open the review as a page
  codetrace serve -t FILE      the same with a chat: ask an agent about it

-add has the test that shows the problem, -fix the changed files, both with
the paths they would have in the module. All runs are in copies of the repository.
The list and the page say which findings this machine ran. All others are only what the
file says. verify checks them by running the tests in the file, so read those first: it
tells what it would run and asks, or takes -yes where nobody can answer.
Look at a run with codetrace outline -t 'review.json#ID', or '...#ID/after'.
All take -t FILE (default review.json). How to write a finding: codetrace guide review
`

func review(args []string) {
	cmd := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet("review "+cmd, flag.ExitOnError)
	path := fl.String("t", "review.json", "review file")
	var dir, title, add, fix, out string
	var o Options
	var quiet, yes bool
	switch cmd {
	case "start":
		fl.StringVar(&dir, "dir", ".", "module to review")
		fl.StringVar(&title, "title", "Review", "title of the page")
	case "run":
		fl.StringVar(&o.Run, "run", "", "test that shows the finding, as in codetrace record")
		fl.StringVar(&o.Pkg, "pkg", "", "package or project with the test")
		fl.StringVar(&o.Lang, "lang", "", "language, as in codetrace record")
		fl.StringVar(&o.Skip, "skip", "", "regexp of files to leave out")
		fl.StringVar(&o.Focus, "focus", "", "regexp of the call the page is about")
		fl.DurationVar(&o.Timeout, "timeout", defaultLimit, "stop a run of the test after this long, as in codetrace record")
		fl.StringVar(&o.Redact, "redact", "", "regexp of the names of fields, variables and functions whose values or results to redact. Literals in the source stay readable")
		fl.StringVar(&add, "add", "", "directory with files to add for the proof, such as its test")
		fl.StringVar(&fix, "fix", "", "directory with the files the fix changes or adds: the test runs again with them")
		fl.IntVar(&o.Times, "times", 3, "how often to run it, to see whether the outcome is stable")
		fl.StringVar(&o.Copy, "copy", "", "directory to copy (default: the git repository without ignored files, or the module if there is no git)")
		fl.StringVar(&o.With, "with", "", "ignored files or directories of the module to copy as well, separated by commas, such as generated code")
		fl.StringVar(&o.Env, "env", "", "environment variables to pass on, separated by commas. Those that programs and builds need always are")
		fl.StringVar(&title, "title", "", "not here: the finding has the title")
	case "view":
		fl.StringVar(&out, "o", "", "page to write (default: next to the review)")
		fl.BoolVar(&quiet, "no-open", false, "only write the page")
	case "verify":
		fl.BoolVar(&yes, "yes", false, "run the tests of a review that this machine didn't run, without asking")
	case "add", "drop", "list":
	default:
		fmt.Fprint(os.Stderr, reviewUsage)
		os.Exit(2)
	}
	fl.Usage = func() { fmt.Fprint(fl.Output(), reviewUsage, "\nOptions of ", cmd, ":\n"); fl.PrintDefaults() }
	var rest []string
	for {
		must(fl.Parse(args))
		if fl.NArg() == 0 {
			break
		}
		rest = append(rest, fl.Arg(0))
		args = fl.Args()[1:]
	}
	switch cmd {
	case "start":
		root, err := filepath.EvalSymlinks(absolute(dir))
		must(err)
		unlock, err := lock(*path)
		must(err)
		defer unlock()
		if strings.ContainsFunc(title, sly) {
			die("-title has characters that can't be shown")
		}
		if exists(".", *path) {
			die("%s is there already. Name another one with -t, or go on with it", *path)
		}
		(&Review{Review: reviewVersion, Title: title, Root: root, Findings: []*Finding{}}).save(*path)
		fmt.Printf("%s: a review of %s\n", *path, root)
	case "run":
		if len(rest) != 1 || !slug.MatchString(rest[0]) {
			die("which finding? codetrace review run ID, with a short ID such as free-shipping")
		}
		if title != "" {
			die("-title: the title is part of the finding, codetrace review add takes it")
		}
		if o.Run == "" {
			die("-run is required")
		}
		must(o.safe())
		r := openReview(*path)
		var changes []Change
		for _, d := range []struct {
			dir string
			fix bool
		}{{add, false}, {fix, true}} {
			if d.dir != "" {
				more, err := gather(d.dir, d.fix)
				must(err)
				changes = append(changes, more...)
			}
		}
		if o.Copy != "" {
			o.Copy = absolute(o.Copy)
		}
		p := prove(r.Root, *path, rest[0], o, changes)
		update(*path, func(r *Review) { r.take(*path, rest[0], p, true) })
	case "verify":
		r, bad := openReview(*path), 0
		if len(rest) == 0 {
			for _, f := range r.Findings {
				rest = append(rest, f.ID)
			}
		}
		var foreign []*Finding
		for _, id := range rest {
			f := r.find(id)
			if f == nil {
				die("there is no finding %q", id)
			}
			if !f.Proof.Here && f.Proof.Options.Run != "" {
				foreign = append(foreign, f)
			}
		}
		if foreign != nil {
			must(r.asks(*path, foreign, yes))
		}
		for _, id := range rest {
			f := r.find(id)
			if f.Proof.Options.Run == "" {
				fmt.Printf("%s was never run\n", id)
				bad++
				continue
			}
			must(r.fits(f))
			p := prove(r.Root, *path, id, f.Proof.Options, f.Proof.Changes)
			update(*path, func(r *Review) {
				r.take(*path, id, p, false)
				if !r.find(id).Proof.Proven {
					bad++
				}
			})
		}
		if bad > 0 {
			die("%d of %d findings aren't proven", bad, len(rest))
		}
		fmt.Printf("%s run again, and all hold\n", count(len(rest), "proof was", "proofs were"))
	case "add":
		if len(rest) != 1 {
			die("which file? codetrace review add finding.json. The format is in codetrace guide review")
		}
		in := readClaims(rest[0])
		update(*path, func(r *Review) { r.add(in) })
	case "drop":
		update(*path, func(r *Review) {
			for _, id := range rest {
				if r.find(id) == nil {
					die("there is no finding %q", id)
				}
				r.Findings = slices.DeleteFunc(r.Findings, func(f *Finding) bool { return f.ID == id })
			}
		})
	case "view":
		openReview(*path).view(*path, out, quiet)
	case "list":
		openReview(*path).list()
	}
}

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ---- running a proof

// prove records the test in copies of the code, a fresh one each time, and again with the fix.
func prove(root, path, id string, o Options, changes []Change) Proof {
	must(o.safe())
	at, err := filepath.EvalSymlinks(filepath.Dir(absolute(path)))
	must(err)
	at = filepath.Join(at, filepath.Base(path))
	own := []string{at, at + ".tmp", strings.TrimSuffix(at, ".json") + ".html"} // codetrace's, not the code's
	s, err := takeSnapshot(root, o.Copy, o.With, own...)
	must(err)
	defer wipe(s.base)
	must(s.outside())
	changes = slices.Clone(changes)
	must(s.fit(changes))
	p := Proof{Here: true, Options: o, Runs: o.Times, Changes: append([]Change{}, changes...), Top: s.top, Files: s.files, Notes: s.notes,
		Git: commit(root, own...), Status: status(s.top, own)}
	if s.left != nil {
		p.Notes = append(p.Notes, "links that lead out of what is copied, or nowhere, are missing: "+strings.Join(few(s.left), ", ")+". -with NAME copies what one leads to")
	}
	tmp, err := scratch()
	must(err)
	defer wipe(tmp)
	tmp, err = filepath.EvalSymlinks(tmp)
	must(err)
	work, temp := filepath.Join(tmp, "copy"), filepath.Join(tmp, "tmp")
	env, unset, undo := confine(temp, o.Env)
	defer undo()
	p.Env = env
	hint = "This was a run in a copy of " + s.top + ". It has no .git and no files that git ignores: -with NAME copies those that a build needs. What is outside of it is missing too: -copy PARENT copies more."
	if len(unset) > 0 {
		hint += fmt.Sprintf("\n%d environment variables weren't passed on, -env NAME does it.", len(unset))
	}
	defer func() { hint = "" }()

	k := take{dir: filepath.Join(work, s.rel), root: root, lang: o.Lang, pkg: o.Pkg, run: o.Run, title: id, skip: o.Skip, focus: o.Focus, redact: o.Redact, timeout: o.Timeout, git: p.Git, home: s.root}
	record := func(changes []Change) (ts []*Trace, said []string) {
		stderr := os.Stderr
		defer func() { os.Stderr = stderr }()
		for i := range o.Times {
			must(s.fresh(work, changes))
			must(wipe(temp))
			must(os.Mkdir(temp, 0o700))
			if p.Adapter == "" {
				p.Adapter = recorder(o.Lang, k.dir)
				for name, v := range buildSettings(o.Lang, k.dir, work) {
					p.Env[name] = v
				}
			}
			k.changes = changes
			t := capture(k)
			t.fromCache()
			if x := s.touched(work, changes); x != nil {
				die("the run changed files of the code, so what ran after that wasn't the code any more: %s. A test must write elsewhere", strings.Join(few(x), ", "))
			}
			for name, src := range t.Files {
				b, err := os.ReadFile(filepath.Join(k.dir, filepath.FromSlash(name)))
				if err != nil || string([]rune(string(b))) != src {
					die("the recording has another %s than the code. The %s adapter is wrong", name, p.Adapter)
				}
			}
			if i > 0 { // it only counts, and nobody reads it
				t.Objects = nil
			}
			ts, said = append(ts, t), append(said, t.Test)
			if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); i == 0 && err == nil {
				os.Stderr = null // the test says the same again
				defer null.Close()
			}
		}
		return
	}
	n := slices.IndexFunc(changes, func(c Change) bool { return c.Fix })
	if n < 0 {
		n = len(changes)
	}
	p.Before, p.Tests.Before = record(changes[:n])
	p.Command = p.Before[0].Command
	for _, name := range unset {
		if name == "_" { // the shell's own
			continue
		}
		for _, src := range p.Before[0].Files {
			if strings.Contains(src, strconv.Quote(name)) {
				p.Notes = append(p.Notes, name+" is in the code and set here, but wasn't passed on. -env "+name+" does it")
				break
			}
		}
	}
	if n < len(changes) {
		p.After, p.Tests.After = record(changes)
	}
	if x := s.touched(s.top, nil); x != nil || !slices.Equal(p.Status, status(s.top, own)) {
		p.Notes = append(p.Notes, strings.TrimSpace("the repository changed during the runs. If nobody worked in it, the test found a way out of its copy "+strings.Join(few(x), ", ")))
	}
	return p
}

// status is what git has to say about files that aren't committed.
func status(top string, but []string) []string {
	args := []string{"status", "--porcelain", "--untracked-files=all", "--", "."}
	for _, b := range but {
		if rel, err := filepath.Rel(top, b); err == nil && filepath.IsLocal(rel) {
			args = append(args, ":(exclude,literal)"+filepath.ToSlash(rel))
		}
	}
	s, err := gitOut(top, args...)
	if s = strings.TrimRight(s, "\n"); err != nil || s == "" {
		return nil
	}
	ls := strings.Split(s, "\n")
	if len(ls) > 200 {
		ls = append(ls[:200:200], fmt.Sprintf("… %d more", len(ls)-200))
	}
	return ls
}

// recorder says which program records.
func recorder(lang, dir string) string {
	a, err := pick(lang, dir)
	must(err)
	if e, ok := a.(external); ok {
		return fmt.Sprintf("%s (%s, %s)", filepath.Base(e.path), e.path, hashFile(e.path))
	}
	return a.name() + ", built in"
}

// buildSettings is what decides how the language builds in dir.
func buildSettings(lang, dir, top string) map[string]string {
	a, err := pick(lang, dir)
	must(err)
	i := slices.IndexFunc(known(), func(l Language) bool { return l.ID == a.name() })
	if i < 0 || known()[i].settings == nil {
		return nil
	}
	m := known()[i].settings(dir)
	for k, v := range m {
		if v == "" {
			delete(m, k)
		} else if v != "off" && filepath.IsAbs(v) && inside(top, v) {
			m[k], _ = filepath.Rel(top, v)
		}
	}
	return m
}

// fits tells whether the fix of a finding still belongs to the code as it is now.
func (r *Review) fits(f *Finding) error {
	for _, c := range f.Proof.Changes {
		p := filepath.Join(r.Root, filepath.FromSlash(c.File))
		name, _ := filepath.Rel(f.Proof.Top, p)
		if c.Fix && !c.New && hashInside(r.Root, c.File) != f.Proof.Files[filepath.ToSlash(name)] {
			return fmt.Errorf("%s: %s has changed since the fix was made, which would undo that. Make the fix again: codetrace review run %s -fix DIR", f.ID, c.File, f.ID)
		}
	}
	return nil
}

// take puts new runs into a finding and says what they show.
func (r *Review) take(path, id string, p Proof, attempt bool) {
	if r.Attempts == nil {
		r.Attempts = map[string]int{}
	}
	if attempt {
		r.Attempts[id]++
	}
	p.Attempt = r.Attempts[id]
	f := r.find(id)
	if f == nil {
		f = &Finding{Claims: Claims{ID: id, Story: []Step{}}}
		r.Findings = append(r.Findings, f)
	}
	runs := p
	if lost := f.follow(&f.Proof, &p, !attempt); lost != nil && !attempt {
		p = f.Proof // the only runs that have the calls the claims name
		p.Lost = lost
	} else {
		p.Lost = lost
	}
	f.Proof = p
	say := func(run string, ts []*Trace, said []string) {
		if len(ts) == 0 {
			return
		}
		t := ts[0]
		fmt.Print(oneLine(fmt.Sprintf("%s: %d calls, %s. The test %s.", run, t.Check.Enters, t.Check.brief(), told(said))))
		at := ""
		if p.Lost == nil || attempt { // else the review has other runs
			at = path + "#" + id + strings.TrimPrefix("/"+run, "/before")
			fmt.Printf(" See it with: codetrace outline -t '%s'", at)
		}
		fmt.Println()
		t.Check.differ(at, false)
	}
	say("before", runs.Before, runs.Tests.Before)
	if s := runs.why(); s != "" {
		fmt.Print(row("It failed with: %s", s))
	}
	say("after", runs.After, runs.Tests.After)
	for _, n := range p.open() {
		fmt.Print(row("note: %s", n))
	}
	if p.Attempt > 1 {
		fmt.Printf("note: this finding was run %d times\n", p.Attempt)
	}
	err := f.check(r.Root)
	if err != nil {
		fmt.Print(row("%s isn't proven: %v", id, err))
	} else {
		fmt.Printf("%s is proven, %s\n", id, f.Proof.held())
		for _, m := range f.Proof.Missed {
			fmt.Print("  ", row("%s", m))
		}
	}
	if p.Lost != nil && !attempt {
		fmt.Printf("The review keeps the runs from before. To write the finding anew, record it: codetrace review run %s\n", id)
	}
	// A failure that the fix ends, or that a claim is about, was meant to happen.
	if n, m := runs.Tests.Before, runs.Tests.After; err != nil && len(n) > 0 && n[0] == "failed" && !(len(m) > 0 && m[0] == "passed") {
		fmt.Println("If the test shouldn't fail there, the copy may be why: it has no .git, no ignored files and few environment variables")
	}
}

// told sums up what a test said in all runs.
func told(said []string) string {
	n := map[string]int{}
	for _, s := range said {
		n[s]++
	}
	switch {
	case n[""] > 0 || len(said) == 0:
		return "passed or failed, the adapter doesn't tell"
	case n["failed"] == 0:
		return "passed"
	case n["passed"] == 0:
		return "failed"
	}
	return fmt.Sprintf("failed in %d of %d runs", n["failed"], len(said))
}

// why is what the test said when it failed as the code is, which may have nothing to do with the finding.
func (p *Proof) why() string {
	for _, t := range p.Before {
		if t != nil && t.Why != "" {
			return cut(t.Why, 300)
		}
	}
	return ""
}

// open is what a reader should know about how a proof was made, and what its recordings lack.
func (p *Proof) open() []string {
	out := slices.Clone(p.Notes)
	for _, t := range slices.Concat(p.Before, p.After) {
		if t == nil {
			continue
		}
		for _, n := range t.Check.Notes {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	for _, c := range p.Changes {
		for _, n := range c.Notes {
			out = append(out, c.File+" "+n)
		}
	}
	out = append(out, p.Matched...)
	if !strings.HasSuffix(p.Adapter, ", built in") {
		out = append(out, "recorded by "+p.Adapter+", which codetrace can't vouch for")
	}
	return out
}

// ---- showing it

func (r *Review) order() []*Finding {
	fs := slices.Clone(r.Findings)
	rank := func(f *Finding) int {
		if !f.Proof.Proven {
			return 9
		}
		return slices.Index([]string{"high", "medium", "low"}, f.Severity)
	}
	slices.SortStableFunc(fs, func(a, b *Finding) int { return rank(a) - rank(b) })
	return fs
}

// recheck checks every finding against its runs again: the file may have been edited since.
func (r *Review) recheck() {
	for _, f := range r.Findings {
		f.check(r.Root)
	}
}

// moved names the files that changed since the runs: those that were recorded, and any others.
func (r *Review) moved(f *Finding) (code, other []string) {
	p, recorded := &f.Proof, map[string]bool{}
	for _, t := range slices.Concat(p.Before, p.After) {
		if t != nil {
			for name := range t.Files {
				rel, _ := filepath.Rel(p.Top, filepath.Join(r.Root, filepath.FromSlash(name)))
				recorded[filepath.ToSlash(rel)] = true
			}
		}
	}
	top, err := os.OpenRoot(p.Top)
	if err != nil {
		return slices.Sorted(maps.Keys(recorded)), nil
	}
	defer top.Close()
	left := int64(copyLimit) // no copy had more
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		if hashBelow(top, name, &left) == p.Files[name] {
			continue
		}
		if name = oneLine(name); recorded[name] {
			code = append(code, name)
		} else {
			other = append(other, name)
		}
	}
	return
}

// facts are the lines about a proven finding, each with who says it. Only codetrace starts a line.
func (f *Finding) facts() string {
	p, b := &f.Proof, &strings.Builder{}
	say := func(s string, a ...any) { b.WriteString("  " + row(s, a...)) }
	measured, now := "measured", ""
	if !p.Here {
		say("NOT CHECKED HERE: this machine didn't run it, so all of this is only what the file says")
		measured = "measured, says the file"
	}
	if p.Now != "" {
		now = ", with the fix " + p.Now
	}
	say("%s: in %s %s %s, expected %s%s; %s", measured, p.Where, p.What, p.Got, p.Want, now, p.held())
	if s := p.Said; s != nil {
		say("expected by %s:%d: %s", s.File, s.Line, s.Text)
		if !s.Committed {
			say("  this line isn't committed")
		}
	} else {
		say("expected by: only the reviewer's judgement")
	}
	now = ""
	if p.After != nil {
		now = ", with the fix it " + told(p.Tests.After)
	}
	say("the test %s%s", told(p.Tests.Before), now)
	if s := p.why(); s != "" {
		say("it failed with: %s", s)
	}
	for _, m := range p.Missed {
		say("%s", m)
	}
	for _, s := range p.Same {
		say("the fix left this as it was: %s", s)
	}
	for _, n := range p.open() {
		say("note: %s", n)
	}
	if p.Attempt > 1 {
		say("note: run %d times until it was like this", p.Attempt)
	}
	say("the reviewer's words: %s. %s", strings.TrimSuffix(f.Title, "."), fill(Note{Text: f.Claim, Evidence: f.known()}))
	return b.String()
}

func (r *Review) list() {
	r.recheck()
	runs := 0
	for _, n := range r.Attempts {
		runs += n
	}
	fmt.Print(row("%s: %s about %s, %s run", r.Title, count(len(r.Findings), "finding", "findings"), r.Root, count(runs, "proof was", "proofs were")))
	foreign := 0
	for _, f := range r.order() {
		p := &f.Proof
		if !p.Here && p.Before != nil {
			foreign++
		}
		if !p.Proven {
			fmt.Print("\n", row("%s  NOT PROVEN: %s", f.ID, p.Reason))
		} else {
			fmt.Print("\n", row("%s  %s, severity %s", f.ID, f.Kind, f.Severity), f.facts())
		}
		if p.Command != "" {
			fmt.Print("  ", row("%s", p.Command))
		}
		if p.Git != nil {
			fmt.Print("  ", row("at commit %s", p.Git))
		}
		code, other := r.moved(f)
		if code != nil {
			fmt.Print("  ", row("the code has changed since, codetrace review verify %s runs its tests again: %s", f.ID, strings.Join(few(code), ", ")))
		} else if other != nil {
			fmt.Print("  ", row("other files have changed since: %s", strings.Join(few(other), ", ")))
		}
	}
	if foreign > 0 {
		fmt.Printf("\n%s run on this machine, so the file could have made it up. codetrace review verify checks it. It runs the tests in the file: read them first.\n", count(foreign, "finding wasn't", "findings weren't"))
	}
}

func (r *Review) view(path, out string, quiet bool) {
	if out == "" {
		out = strings.TrimSuffix(path, ".json") + ".html"
	}
	v := r.page(path)
	if v.Findings == nil {
		die("the review has no findings yet")
	}
	var all []*Trace
	for _, f := range v.Findings {
		all = slices.Concat(all, f.Proof.Before, f.Proof.After)
	}
	writePage(r.Title, v, editing(here(), all...), out, quiet)
}

// page is what the viewer gets: the findings in order, with one run of each kind and no more than it shows.
func (r *Review) page(path string) *Review {
	r.recheck()
	v := *r
	v.Path, v.Findings = path, nil
	for _, f := range r.order() {
		c := *f
		c.Changed, _ = r.moved(f)
		c.Proof.Files, c.Proof.Notes, c.Proof.Matched, c.Proof.Why, c.Proof.Says = nil, f.Proof.open(), nil, f.Proof.why(), f.Proof.held()
		c.Proof.Changes = slices.Clone(c.Proof.Changes)
		for i := range c.Proof.Changes {
			c.Proof.Changes[i].Data = nil
		}
		if c.Proof.Proven {
			c.Evidence = c.known()
			c.Proof.Before = c.Proof.Before[:1] // the page shows one run of each
			c.Proof.After = c.Proof.After[:min(1, len(c.Proof.After))]
		} else {
			c.Proof.Before, c.Proof.After = nil, nil
		}
		v.Findings = append(v.Findings, &c)
	}
	return &v
}
