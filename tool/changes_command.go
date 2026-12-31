package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The command, the file and the text of what a branch changes.

const changesUsage = `codetrace changes: what a branch changes in behaviour, beside its diff

  codetrace changes [-base REF] [-head REF]   find it out, write changes.json and tell it
  codetrace changes show [-lines]             tell it again, also with the changed lines
  codetrace changes view                      open it as a page
  codetrace changes annotate FILE             check an agent's words and add them ("-" reads stdin)
  codetrace changes clean [-dir DIR | -all]   remove what is kept in the user's cache to be faster next time

The base is where the head left the main branch, and the head is the working tree, or HEAD
if all is committed. Tests that ran changed lines run before and after, in copies: the
repository stays as it is. Look at a run with codetrace outline -t 'changes.json#1',
or '...#1/after', where 1 is the number of the test.
All take -t FILE (default changes.json). More: codetrace guide changes
`

const testsAtMost = 50

func changesCommand(args []string) {
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet(strings.TrimSpace("changes "+cmd), flag.ExitOnError)
	path := fl.String("t", "changes.json", "file of the changes")
	var dir, lang, base, head, out string
	var o ChangeOptions
	var yes, quiet, lines, all bool
	switch cmd {
	case "":
		fl.StringVar(&dir, "dir", ".", "module to look at")
		fl.StringVar(&lang, "lang", "", "language, as in codetrace record")
		fl.StringVar(&base, "base", "", "branch or commit to compare with, from where the head left it (default: the main branch)")
		fl.StringVar(&head, "head", "", "branch or commit to look at (default: the working tree, or HEAD if all is committed)")
		fl.StringVar(&o.Run, "run", "", "record this test, as in codetrace record, and don't choose any")
		fl.StringVar(&o.Pkg, "pkg", "", "package or project of that test")
		fl.IntVar(&o.Tests, "n", 5, "how many tests to record at most")
		fl.IntVar(&o.Times, "times", 3, "how often to record each on each side. What isn't the same each time is no difference")
		fl.StringVar(&o.Skip, "skip", "", "regexp of files to leave out")
		fl.BoolVar(&o.Short, "short", false, "look for tests as go test -short runs them")
		fl.StringVar(&o.Redact, "redact", "", "regexp of the names of fields, variables and functions whose values or results to redact. Literals in the source stay readable. What the file had redacted before, or recordings in the index have, stays so, unless this is given as ''")
		fl.StringVar(&o.With, "with", "", "ignored files or directories of the module to copy as well, separated by commas, such as generated code. Both sides get them as they are now")
		fl.StringVar(&o.Env, "env", "", "environment variables to pass on, separated by commas. Those that programs and builds need always are")
		fl.DurationVar(&o.Timeout, "timeout", defaultLimit, "stop a run of a test after this long")
		fl.BoolVar(&yes, "yes", false, "run the tests of code that isn't yours without asking")
	case "show":
		fl.BoolVar(&lines, "lines", false, "also the changed lines, each with whether a test ran it")
	case "view":
		fl.StringVar(&out, "o", "", "page to write (default: next to the file)")
		fl.BoolVar(&quiet, "no-open", false, "only write the page")
	case "annotate":
	case "clean":
		fl.StringVar(&dir, "dir", ".", "module of which to remove it")
		fl.BoolVar(&all, "all", false, "of all modules")
	default:
		fmt.Fprint(os.Stderr, changesUsage)
		os.Exit(2)
	}
	fl.Usage = func() {
		fmt.Fprint(fl.Output(), changesUsage, "\nOptions of ", fl.Name(), ":\n")
		fl.PrintDefaults()
	}
	var rest []string
	for {
		must(fl.Parse(args))
		if fl.NArg() == 0 {
			break
		}
		rest = append(rest, fl.Arg(0))
		args = fl.Args()[1:]
	}
	if (cmd == "annotate") != (len(rest) == 1) {
		if cmd == "annotate" {
			die("which file? codetrace changes annotate words.json. The format is in codetrace guide changes")
		}
		die("%s takes no %s. codetrace changes -h lists what there is", fl.Name(), rest[0])
	}
	switch cmd {
	case "":
		makeChanges(*path, dir, lang, base, head, o, yes, chosen(fl)["redact"])
	case "show":
		openChanges(*path).print(*path, lines)
	case "view":
		c := openChanges(*path)
		if out == "" {
			out = strings.TrimSuffix(*path, ".json") + ".html"
		}
		must(mayWrite(out, ourPage, "-o"))
		writePage(c.Title, c.page(*path), editing(here(), c.traces()...), out, quiet)
	case "clean":
		root := ""
		if !all {
			var err error
			root, err = realDir(dir)
			must(err)
		}
		home, err := changesHome(root)
		must(err)
		must(cleanChanges(home, all))
	case "annotate":
		unlock, err := lock(*path)
		must(err)
		c := openChanges(*path)
		added, bad := c.annotate(rest[0])
		here := c.Here
		b, err := c.pack()
		must(err)
		must(replaceFile(*path, string(b)))
		if here {
			note(keepRan(changesMark(b)))
		}
		unlock()
		fmt.Printf("%d added, %d rejected\n", added, bad)
		if bad > 0 {
			os.Exit(1)
		}
	}
}

// cleanChanges removes what was measured for one project, or for all. home is the folder of that. What isn't ours stays, and so does what
// is in use: a run without its files would see things that aren't so.
func cleanChanges(home string, all bool) error {
	ours, others := []string{home}, []string(nil)
	if all {
		if _, err := os.Lstat(home); err == nil && !realFolder(home) {
			return fmt.Errorf("%s is no folder, or a link to one, so nothing was removed", home)
		}
		ours, others = changesKept(home)
	} else if _, err := os.Lstat(home); err != nil {
		ours = nil
	} else if !realFolder(filepath.Dir(home)) || !marked(home) {
		return fmt.Errorf("%s isn't a folder that codetrace changes made, so nothing was removed", home)
	}
	if ours == nil && others == nil {
		fmt.Println("nothing is kept")
	}
	var no error
	for _, p := range ours {
		switch err := unkeep(p, func() bool { return true }); {
		case errors.Is(err, fs.ErrNotExist): // another one was faster
		case errors.Is(err, errInUse):
			no = errors.Join(no, fmt.Errorf("%s stays, as another codetrace uses it now", oneLine(p)))
		case err != nil:
			no = errors.Join(no, err)
		default:
			fmt.Print(row("removed %s", p))
		}
	}
	for _, p := range others {
		fmt.Print(row("%s stays, as codetrace changes didn't make it", p))
	}
	if all && realFolder(home) {
		os.Remove(home) // only if it's empty
	}
	return no
}

func note(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "codetrace: can't note that this was made here, so it will look like somebody else's:", err)
	}
}

func makeChanges(path, dir, lang, base, head string, o ChangeOptions, yes, said bool) {
	root, err := realDir(dir)
	must(err)
	seconds(o.Timeout)
	must(Options{Run: o.Run, Pkg: o.Pkg, Lang: lang, With: o.With, Times: o.Times, Timeout: o.Timeout}.safe())
	if o.Tests < 1 || o.Tests > testsAtMost {
		die("-n must be 1 to %d, not %d", testsAtMost, o.Tests)
	}
	if o.Pkg != "" && o.Run == "" {
		die("-pkg is for the test that -run names")
	}
	for _, s := range []string{o.Skip, "(?i)" + o.Redact} {
		_, err := regexp.Compile(s)
		must(err)
	}
	at, err := filepath.EvalSymlinks(filepath.Dir(absolute(path)))
	must(err)
	at = filepath.Join(at, filepath.Base(path))
	must(mayWrite(at, ourChanges, "-t"))
	if !said || o.Redact != "" {
		for _, s := range o.keepHidden(root, at) {
			fmt.Println(oneLine(s))
		}
	}
	own := []string{at} // what codetrace made is no part of the head, but what somebody else did is
	if page := strings.TrimSuffix(at, ".json") + ".html"; mayWrite(page, ourPage, "-o") == nil {
		own = append(own, page)
	}
	b, h, warn, err := bothEnds(root, base, head, own)
	must(err)
	a, err := pick(lang, root)
	must(err)
	if o.Short && a.name() != "go" {
		die("-short is for Go")
	}
	fmt.Print(row("base: %s", b), row("head: %s", h))
	for _, s := range warn {
		fmt.Print(row("WARNING: %s", s))
	}
	ends := [2]*oneEnd{{Side: b}, {Side: h}}
	for _, e := range ends {
		if e.Tree {
			e.s, err = treeSnapshot(root, o.With, own...)
		} else {
			e.s, e.subs, err = commitSnapshot(root, e.Commit, o.With)
		}
		must(err)
		defer wipe(e.s.base)
	}
	must(asksForeign(root, ends, a, yes))
	if h.Tree {
		more, err := sameForm(ends[0].s, ends[1].s)
		must(err)
		warn = append(warn, more...)
	}
	name := h.Name
	if g := commit(root); name == "HEAD" && g != nil && g.Branch != "" {
		name = g.Branch
	}
	c := &Changes{Changes: changesVersion, Title: "What " + name + " changes", Root: root, Date: now(), Base: b, Head: h, Options: o, Adapter: recorder(lang, root), Here: true, Warn: warn,
		How: []string{}, Fns: []ChangedFn{}, Outside: []ChangedPart{}, Further: []ChangedFn{}, Files: []ChangedFile{}, Tests: []ChangedTest{}, News: []TestNews{}, Notes: []string{}}
	was := [2]string{strings.Join(status(ends[1].s.top, own), "\n"), headOf(root)}
	must(compareEnds(c, ends, a, func(f string, a ...any) { fmt.Fprint(errout, calm(fmt.Sprintf(f, a...))) }))
	if is := [2]string{strings.Join(status(ends[1].s.top, own), "\n"), headOf(root)}; is != was {
		c.Notes = append(c.Notes, "The repository changed meanwhile. If nobody worked in it, a test found a way out of its copy.")
	}
	js, err := c.pack()
	must(err)
	unlock, err := lock(path)
	must(err)
	defer unlock()
	must(mayWrite(at, ourChanges, "-t")) // a test, or somebody else, can have made one since
	must(replaceFile(path, string(js)))
	note(keepRan(changesMark(js)))
	fmt.Println()
	c.print(path, false)
}

// keepHidden takes over what was redacted before, in the file that a new one replaces and in the recordings of the index: a test that is
// recorded again shows no more than it did, unless the user says so. It says what that changes.
func (o *ChangeOptions) keepHidden(root, path string) (say []string) {
	var l []string
	add := func(more ...string) {
		for _, s := range more {
			if s != "" && !slices.Contains(l, s) {
				l = append(l, s)
			}
		}
	}
	var old struct {
		Root    string
		Options ChangeOptions
	}
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &old) == nil && old.Root == root {
		if add(old.Options.Hides...); l == nil {
			add(old.Options.Redact)
		}
	}
	lost := 0
	if ix, err := loadIndex(root); err == nil {
		for _, r := range ix.Recordings {
			if add(r.Redact...); r.Unsaid && r.Hidden {
				lost++
			}
		}
	}
	add(o.Redact)
	if s := strings.Join(l, "|"); s != o.Redact {
		o.Redact, o.Hides = s, l
		say = append(say, "with -redact "+inShell(s)+", as this file or recordings in the index had that. -redact '' records the values, too")
	}
	if lost > 0 {
		say = append(say, fmt.Sprintf("%s in the index had values redacted, and it isn't known which names -redact had. Give them again if they matter here", count(lost, "older recording", "older recordings")))
	}
	return say
}

func headOf(root string) string {
	s, _ := gitOut(root, "rev-parse", "HEAD")
	b, _ := gitOut(root, "symbolic-ref", "--quiet", "HEAD")
	return s + b
}

// asksForeign fails unless the user wants to run code that somebody else may have written: what isn't checked out, be it the head or the
// base, and commits by others.
func asksForeign(root string, ends [2]*oneEnd, a adapter, yes bool) error {
	b, h := ends[0], ends[1]
	at, err := commitOf(root, "HEAD")
	if err != nil {
		return err
	}
	who := strangers(root, b.Commit, h.Commit)
	apart := !contains(root, at, b.Commit)
	if apart { // the base has commits, too, that nobody checked out here
		for _, w := range strangers(root, h.Commit, b.Commit) {
			if !slices.Contains(who, w) {
				who = append(who, w)
			}
		}
	}
	if h.Commit == at && !apart && who == nil {
		return nil
	}
	l := []string{"changes of " + root, "with " + a.name()}
	e, ok := a.(external)
	if ok {
		l = append(l, e.path+" "+hashFile(e.path))
	}
	for side, x := range ends {
		l = append(l, sideNames[side]+" "+x.Commit)
		for _, f := range slices.Sorted(maps.Keys(x.s.files)) {
			l = append(l, fmt.Sprintf("%q %s %v", f, x.s.files[f], x.s.runs(f)))
		}
		for _, f := range slices.Sorted(maps.Keys(x.s.links)) {
			l = append(l, fmt.Sprintf("%q to %q", f, x.s.links[f]))
		}
	}
	mark := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(l, "\n"))))
	if ranHere(mark) {
		return nil
	}
	fmt.Print("\nThis runs the tests of both sides. They are programs and can do all that you can: nothing keeps them in the copy. Read the changes first.\n\n")
	fmt.Print(row("  code      %s, in copies", root), row("  base      %s%s", b.Side, map[bool]string{true: ". It isn't in what is checked out"}[apart]), row("  head      %s", h.Side))
	if who != nil {
		fmt.Print(row("  commits   also by %s, as they say", listed(who)))
	} else {
		fmt.Print("  commits   by you, as they say, but not checked out\n")
	}
	if ok {
		fmt.Print(row("  PROGRAM   %s, which isn't part of codetrace", e.path))
	}
	fmt.Print("\n", row("To read them: git diff %s %s", b.Commit[:12], h.Commit[:12]))
	if apart {
		fmt.Print(row("The base has code that this shows as taken away, and its tests run, too: git log -p %s..%s", h.Commit[:12], b.Commit[:12]))
	}
	if !yes {
		no := errors.New("nothing was run. Once the changes were read, answer yes here, or give -yes where nobody can answer")
		if i, err := os.Stdin.Stat(); err != nil || i.Mode()&os.ModeCharDevice == 0 {
			return no
		}
		fmt.Print("Run them? [y/N] ")
		var s string
		fmt.Scanln(&s)
		if s = strings.ToLower(s); s != "y" && s != "yes" {
			return no
		}
	}
	return keepRan(mark)
}

// ---- the file

func changesMark(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("changes\n"), b...)))
}

func (c *Changes) pack() ([]byte, error) {
	out := *c
	rs := runs{}
	out.Tests = slices.Clone(c.Tests)
	for i := range out.Tests {
		t := &out.Tests[i]
		if t.Has = [2]bool{c.before[i] != nil, c.after[i] != nil}; t.Has[0] {
			rs.Before = append(rs.Before, c.before[i])
		}
		if t.Has[1] {
			rs.After = append(rs.After, c.after[i])
		}
	}
	out.Here, out.Path, out.Packed = false, "", Proof{Before: rs.Before, After: rs.After}.pack().Packed
	return json.Marshal(&out)
}

func isChanges(b []byte) bool {
	var c struct{ Changes int }
	return json.Unmarshal(b, &c) == nil && c.Changes > 0
}

func startsChanges(b []byte) bool { return bytes.HasPrefix(b, []byte(`{"changes":`)) }

// changesOf finds the files with what a project's branches change, the newest first.
func changesOf(dir string, places ...string) (out []changesFile) {
	for _, file := range madeFor(dir, startsChanges, places...) {
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxRecording+1))
		f.Close()
		x := changesFile{file: file}
		if err != nil || len(b) > maxRecording || x.fill(&jsonReader{Reader: bufio.NewReader(bytes.NewReader(b)), ctx: context.Background()}) != nil {
			continue
		}
		if root, err := realDir(x.root); err == nil && root == dir {
			x.here = ranHere(changesMark(b))
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out, func(x, y changesFile) int { return strings.Compare(y.Date, x.Date) })
	return out
}

// changesFile is what others say of such a file without its recordings.
type changesFile struct {
	card
	file string
	here bool // this machine made it
}

var errOtherChanges = errors.New("isn't a changes file from this version. Make it again: codetrace changes")

// readChanges reads a file that anybody can have written.
func readChanges(b []byte) (*Changes, error) {
	c := &Changes{}
	left := budgetFor(len(b), false)
	if _, err := left.weigh(bytes.NewReader(b), c); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.Changes != changesVersion {
		return nil, errOtherChanges
	}
	c.Here = ranHere(changesMark(b))
	limit := budgetFor(len(b), true)
	if c.Here {
		limit = nil
	}
	p := Proof{Packed: c.Packed}
	if err := p.unpack(limit, reviewVersion); err != nil {
		return nil, fmt.Errorf("the recordings: %w", err)
	}
	c.Packed, c.Path = nil, ""
	for i := range c.Tests {
		var x [2]*Trace
		for side, l := range []*[]*Trace{&p.Before, &p.After} {
			if !c.Tests[i].Has[side] {
				continue
			}
			if len(*l) == 0 || (*l)[0].Version != version {
				return nil, fmt.Errorf("the recording of test %d is missing or from another version", i+1)
			}
			x[side], *l = (*l)[0], (*l)[1:]
		}
		c.before, c.after = append(c.before, x[0]), append(c.after, x[1])
	}
	calmDeep(reflect.ValueOf(c).Elem())
	if err := c.fits(); err != nil {
		return nil, err
	}
	c.recheck()
	return c, nil
}

func openChanges(path string) *Changes {
	b, err := os.ReadFile(path)
	if err != nil {
		die("%v. Make it first: codetrace changes", err)
	}
	c, err := readChanges(b)
	if errors.Is(err, errOtherChanges) {
		die("%s %v", path, err)
	} else if err != nil {
		die("%s can't be read: %v", path, err)
	}
	return c
}

// calmDeep calms every text in a value that can be reached from outside of the package: source can have tabs, and nothing here has lines.
func calmDeep(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(calmed(v.String(), func(r rune) bool { return sly(r) && r != '\t' }))
	case reflect.Pointer:
		if !v.IsNil() {
			calmDeep(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				calmDeep(v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		for i := range v.Len() {
			calmDeep(v.Index(i))
		}
	}
}

// fits checks the numbers of tests and calls, which could name what isn't there.
func (c *Changes) fits() error {
	bad := errors.New("it names calls that its recordings don't have")
	ok := func(d *Diff) bool {
		if d.Test < 0 || d.Test >= len(c.Tests) {
			return false
		}
		for side, t := range []*Trace{c.before[d.Test], c.after[d.Test]} {
			if d.Call[side] < -1 || d.Call[side] >= 0 && (t == nil || d.Call[side] >= len(t.Nodes)) {
				return false
			}
		}
		return true
	}
	for i := range c.Tests {
		if to := c.Tests[i].To; to != nil {
			a, b := c.before[i], c.after[i]
			if a == nil || b == nil || len(to) != len(a.Nodes) || slices.ContainsFunc(to, func(j int) bool { return j < -1 || j >= len(b.Nodes) }) {
				return bad
			}
		}
		for k := range c.Tests[i].Diffs {
			if !ok(&c.Tests[i].Diffs[k]) {
				return bad
			}
		}
	}
	for _, fs := range [][]ChangedFn{c.Fns, c.Further, c.Renamed} {
		for i := range fs {
			if fs[i].First != nil && !ok(fs[i].First) {
				return bad
			}
			for k := range fs[i].Diffs {
				if !ok(&fs[i].Diffs[k]) {
					return bad
				}
			}
		}
	}
	return nil
}

func (c *Changes) traces() (ts []*Trace) {
	for i := range c.Tests {
		for _, t := range []*Trace{c.before[i], c.after[i]} {
			if t != nil {
				ts = append(ts, t)
			}
		}
	}
	return
}

// run is the recording that -t names: 1 or 1/before, and 1/after.
func (c *Changes) run(id string) (*Trace, error) {
	n, side, _ := strings.Cut(id, "/")
	i, err := strconv.Atoi(n)
	if err != nil || i < 1 || i > len(c.Tests) || side != "" && side != "before" && side != "after" {
		return nil, fmt.Errorf("there is no run %q. Name a test by its number, from 1 to %d, and /after for the run after the change", id, len(c.Tests))
	}
	k, l := 0, c.before
	if side == "after" {
		k, l = 1, c.after
	}
	if l[i-1] == nil {
		return nil, fmt.Errorf("test %d has no recording %s: %s", i, []string{"before", "after"}[k], c.Tests[i-1].Missing[k])
	}
	return l[i-1], nil
}

// page is what the viewer gets.
func (c *Changes) page(path string) *Changes {
	v := *c
	v.Path = path
	full := func(w *Word) *Word {
		if w == nil {
			return nil
		}
		x := *w
		x.Text = fill(w.Note)
		return &x
	}
	v.Summary, v.Fns, v.Further = full(c.Summary), slices.Clone(c.Fns), slices.Clone(c.Further)
	for _, fs := range [][]ChangedFn{v.Fns, v.Further} {
		for i := range fs {
			fs[i].Note = full(fs[i].Note)
		}
	}
	return &v
}

// ---- words

// checkWord checks what somebody says against the recordings of a test. Evidence is of the run before, or with "in": "after" of the one after.
func (c *Changes) checkWord(w *Word, src string, most int) error {
	w.Text = strings.TrimSpace(w.Text)
	if n := len([]rune(w.Text)); n < 1 || n > most {
		return fmt.Errorf("the text has %d characters, it must have 1 to %d", n, most)
	}
	if w.Test < 1 || w.Test > len(c.Tests) {
		return fmt.Errorf("test must be the number of a recorded test, from 1 to %d", len(c.Tests))
	}
	if len(w.Evidence) == 0 {
		return errors.New("it needs evidence")
	}
	for _, o := range overclaims {
		if m := o.re.FindString(w.Text); m != "" {
			return fmt.Errorf("%q: %s", m, o.why)
		}
	}
	a, b := c.before[w.Test-1], c.after[w.Test-1]
	t := cmp.Or(a, b)
	if t == nil {
		return fmt.Errorf("test %d has no recordings", w.Test)
	}
	if b != nil {
		t = t.with([]*Trace{b})
	}
	for i := range w.Evidence {
		e := &w.Evidence[i]
		if a == nil && e.In != "after" {
			return fmt.Errorf("evidence %d: there is no recording before the change, so it needs \"in\": \"after\"", i+1)
		}
		if err := t.prove(e); err != nil {
			return fmt.Errorf("evidence %d: %s", i+1, strings.Replace(err.Error(), "with the fix", "after the change", 1))
		}
		r, err := t.in(e.In)
		if err != nil {
			return err
		}
		src += "\n" + strings.Join(r.source(r.Fns[r.Nodes[e.Call].Fn]), "\n")
	}
	return grounded(w.Text, "", w.Evidence, src)
}

func (f *ChangedFn) source() string {
	l := []string{}
	for _, x := range f.Lines {
		l = append(l, x.T)
	}
	return strings.Join(l, "\n")
}

const wordsAtMost, summaryAtMost = 500, 800

// recheck drops words that the recordings don't show, as the file can have been edited.
func (c *Changes) recheck() {
	drop := func(what string, w **Word, src string, most int) {
		if *w == nil {
			return
		}
		err := func() (err error) {
			defer func() {
				if recover() != nil {
					err = errors.New("the recording is damaged")
				}
			}()
			return c.checkWord(*w, src, most)
		}()
		if err != nil {
			c.Notes = append(c.Notes, oneLine(fmt.Sprintf("What somebody wrote about %s is left out, as the recordings don't show it: %v", what, err)))
			*w = nil
		}
	}
	drop("the change", &c.Summary, "", summaryAtMost)
	for _, fs := range [][]ChangedFn{c.Fns, c.Further} {
		for i := range fs {
			drop(fs[i].Name, &fs[i].Note, fs[i].source(), wordsAtMost)
		}
	}
}

func (c *Changes) annotate(path string) (added, bad int) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	must(err)
	type word struct {
		Fn       string `json:"fn"`
		File     string `json:"file"`
		Test     int    `json:"test"`
		Text     string `json:"text"`
		Evidence []Ev   `json:"evidence"`
	}
	var in struct {
		Summary   *word  `json:"summary"`
		Functions []word `json:"functions"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		die("%s: %v. The format is in codetrace guide changes", path, err)
	}
	put := func(what string, x word, src string, most int, to **Word) {
		w := &Word{Test: max(1, x.Test), Note: Note{Kind: "fact", Text: x.Text, Evidence: x.Evidence}}
		if err := c.checkWord(w, src, most); err != nil {
			bad++
			fmt.Print(row("rejected %s: %v", what, err))
			return
		}
		*to = w
		added++
	}
	if in.Summary != nil {
		put("summary", *in.Summary, "", summaryAtMost, &c.Summary)
	}
	for _, x := range in.Functions {
		var found []*ChangedFn
		for _, fs := range [][]ChangedFn{c.Fns, c.Further} {
			for i := range fs {
				if fs[i].Name == x.Fn && (x.File == "" || x.File == fs[i].File) {
					found = append(found, &fs[i])
				}
			}
		}
		if len(found) != 1 {
			bad++
			why := "no such function is listed, use the names from codetrace changes show"
			if len(found) > 1 {
				why = "there are several with this name. Give \"file\", too"
			}
			fmt.Print(row("rejected functions, %s: %s", x.Fn, why))
			continue
		}
		put("functions, "+x.Fn, x, found[0].source(), wordsAtMost, &found[0].Note)
	}
	return
}

// ---- as text

func (d Diff) String() string {
	at := ""
	switch {
	case d.Call[0] >= 0 && d.Call[1] >= 0:
		at = fmt.Sprintf("  [test %d, #%d before and #%d after]", d.Test+1, d.Call[0], d.Call[1])
	case d.Call[1] >= 0:
		at = fmt.Sprintf("  [test %d, #%d after]", d.Test+1, d.Call[1])
	case d.Call[0] >= 0:
		at = fmt.Sprintf("  [test %d, #%d before]", d.Test+1, d.Call[0])
	}
	if d.More > 0 {
		at += fmt.Sprintf(" and in %s", count(d.More, "more call", "more calls"))
	}
	if d.State == varies {
		return fmt.Sprintf("varies between runs of the same code: %s%s", d.label(), at)
	}
	if d.State == parted {
		return fmt.Sprintf("inside it %s was %s, and is %s now%s", d.What, d.A, d.B, at)
	}
	return fmt.Sprintf("%s: %s -> %s%s", allListed(append([]string{d.label()}, d.Too...)), d.A, d.B, at)
}

var signs = map[string]string{"recorded": "ran", "tested": "ran*", "start": "start", notRun: "NOT", unknown: "?"}

func (c *Changes) print(path string, lines bool) {
	say := func(f string, a ...any) { fmt.Print(row(f, a...)) }
	say("%s: %s", c.Title, c.Root)
	if !c.Here {
		say("NOT MADE HERE: this machine didn't make it, so all of this is only what the file says")
	}
	say("  base: %s", c.Base)
	say("  head: %s", c.Head)
	if c.Summary != nil {
		say("  somebody's words: %s", fill(c.Summary.Note))
	}
	for _, s := range c.Warn {
		say("  WARNING: %s", s)
	}
	say("  %s", c.Count)
	for _, h := range c.How {
		say("  %s", h)
	}
	head := func(s string, n int) {
		if n > 0 {
			fmt.Printf("\n%s\n", s)
		}
	}
	head("RECORDED TESTS, before and after", len(c.Tests))
	for i, t := range c.Tests {
		say("  %d  %s: %s", i+1, t.ID, t.Why)
		if t.Was != "" {
			say("     it was %s", t.Was)
		}
		for side, name := range []string{"before", "after"} {
			switch {
			case t.Missing[side] != "":
				say("     %s: no recording: %s", name, inOneLine(t.Missing[side]))
			case t.Failed[side] != "":
				say("     %s: %s, %s, %s: %s", name, t.Said[side], count(t.Calls[side], "call", "calls"), t.Checks[side], inOneLine(t.Failed[side]))
			default:
				say("     %s: %s, %s, %s", name, t.Said[side], count(t.Calls[side], "call", "calls"), t.Checks[side])
			}
		}
		if t.Changed != "" {
			say("     note: %s", t.Changed)
		}
		if t.Laid != nil {
			say("     note: it is new, so before the change it ran with these files of the head: %s", listed(t.Laid))
		}
		for _, d := range t.Diffs {
			say("     the test: %s", d)
		}
	}
	fn := func(f *ChangedFn, full bool) {
		more := map[string]string{isNew: ", new", isGone: ", gone"}[f.State]
		if f.Was != "" {
			more += ", was " + f.Was
		}
		if f.WasIn != "" {
			more += ", was in " + f.WasIn
		}
		say("  %s  %s:%d%s", f.Name, f.File, f.Line, more)
		if f.Note != nil {
			say("    somebody's words: %s", fill(f.Note.Note))
		}
		if f.How != "" {
			say("    taken for the same function: %s", f.How)
		}
		if f.Open != "" {
			say("    not matched: %s", f.Open)
		}
		if full {
			say("    %s", f.Says)
		}
		most := len(f.Diffs)
		if !full {
			most = min(most, 3)
		}
		for _, d := range f.Diffs[:most] {
			say("    - %s", d)
			for _, x := range d.So {
				say("      so %s: %s -> %s", x.What, x.A, x.B)
			}
		}
		if n := len(f.Diffs) - most + f.Others; n > 0 {
			say("    - and %d more", n)
		}
		if f.Diffs == nil && f.First != nil {
			side := 0
			if f.First.Call[1] >= 0 {
				side = 1
			}
			if t := [2]*Trace{c.before[f.First.Test], c.after[f.First.Test]}[side]; t != nil {
				i := f.First.Call[side]
				say("    such as #%d of test %d%s: %s(%s)%s", i, f.First.Test+1, []string{", before", ", after"}[side], t.name(i), t.args(i, 80), t.result(i, 80))
			}
		}
		if full {
			for _, m := range f.More {
				say("    note: %s", m)
			}
		}
		if lines && full {
			for _, l := range f.Lines {
				fmt.Printf("    %5s %1s %4d  %s\n", signs[l.Ran], l.Op, l.N, l.T)
			}
		}
	}
	head("CHANGED FUNCTIONS", len(c.Fns))
	for i := range c.Fns {
		fn(&c.Fns[i], true)
	}
	head("NOT CHANGED, BUT DIFFERENT", len(c.Further))
	for i := range c.Further {
		fn(&c.Further[i], false)
	}
	if c.Beyond > 0 {
		say("  and %d more", c.Beyond)
	}
	at := func(name string, ran string) {
		var l []string
		for _, f := range c.Fns {
			ns, whys := []string{}, []string{}
			for _, x := range f.Lines {
				if x.Ran == ran {
					if ns = append(ns, x.Op+strconv.Itoa(x.N)); x.Why != "" && !slices.Contains(whys, x.Why) {
						whys = append(whys, x.Why)
					}
				}
			}
			if len(ns) > 0 {
				l = append(l, fmt.Sprintf("  %s, %s: %s", f.Name, f.File, strings.Join(few(ns), " ")))
			}
			for _, w := range whys {
				l = append(l, "    "+w)
			}
		}
		head(name, len(l))
		for _, s := range l {
			say("%s", s)
		}
	}
	at("CHANGED LINES THAT NO TEST RAN", notRun)
	at("CHANGED LINES OF WHICH NOBODY KNOWS WHETHER A TEST RUNS THEM", unknown)
	head("CHANGED CODE OUTSIDE OF FUNCTIONS. Nothing counts whether it ran", len(c.Outside))
	for _, p := range c.Outside {
		more := ""
		if p.Used != nil {
			more = ", named in " + listed(p.Used)
		}
		say("  %s: %s%s", p.File, cmp.Or(listed(p.Names), "no name"), more)
		if lines {
			for _, l := range p.Lines {
				fmt.Printf("          %1s %4d  %s\n", l.Op, l.N, l.T)
			}
		}
	}
	head("ONLY MOVED OR RENAMED", len(c.Renamed))
	for i := range c.Renamed {
		fn(&c.Renamed[i], false)
	}
	head("TESTS THAT ARE NEW, GONE OR DON'T SAY THE SAME", len(c.News))
	for _, t := range c.News {
		say("  %s %s", t.ID, t.Says)
	}
	head("CHANGED FILES", len(c.Files))
	for _, f := range c.Files {
		more := ""
		if f.Was != "" {
			more += ", was " + f.Was
		}
		if f.Why != "" {
			more += ", " + f.Why
		}
		if f.Tests != nil {
			more += ", read by " + listed(f.Tests)
		}
		say("  %s: %s, %s%s", f.File, f.Is, map[string]string{"test": "tests or their data", "source": "code"}[f.Kind]+map[bool]string{true: "no code of the module"}[f.Kind == "other"], more)
	}
	head("NOTES", len(c.Notes))
	for _, n := range c.Notes {
		say("  %s", n)
	}
	fmt.Println()
	if lines {
		fmt.Println("Lines: ran is in a recorded test, ran* only in others, NOT in none, start only before or after the tests, ? is unknown.")
	}
	if len(c.Tests) > 0 {
		say("See a run with: codetrace outline -t '%s#1/after'", path)
	}
}
