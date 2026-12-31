package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The options that a recording was made with. A test that is recorded again is recorded with those of before, so that no recording has
// less redacted than those that are there, unless the user says so.

// before is the recording of a test that a new one would replace, or -1.
func (ix *Index) before(test string) int {
	if test == "" {
		return -1
	}
	return slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == test })
}

// redactions gives what recordings of the index have redacted, that of one first, and how many have redacted something that nobody knows.
// Recordings that are in its folder and that a damaged index lost count, too.
func (ix *Index) redactions(first int) (l []string, lost int) {
	ix.look.Do(ix.astray)
	all := slices.Concat(ix.Recordings, ix.stray)
	if first >= 0 {
		all = append([]Recording{ix.Recordings[first]}, all...)
	}
	for i, r := range all {
		if r.Unsaid && r.Hidden && (first < 0 || i > 0) {
			lost++
		}
		for _, s := range r.Redact {
			if !covers(l, s) {
				l = append(l, s)
			}
		}
	}
	return l, lost
}

// astray looks for recordings that the index doesn't have.
func (ix *Index) astray() {
	home, err := indexHome(ix.Dir)
	if err != nil {
		return
	}
	known := map[string]bool{}
	for _, r := range ix.Recordings {
		known[r.File] = true
	}
	files, _ := filepath.Glob(filepath.Join(home, "recordings", "*.json"))
	if !ownHome(home) {
		return
	}
	for _, f := range files {
		r := Recording{File: "recordings/" + filepath.Base(f)}
		if known[r.File] || !hasRecording(home, r) {
			continue
		}
		var t struct{ Made *MadeWith }
		if b, err := os.ReadFile(f); err != nil || json.Unmarshal(b, &t) != nil || t.Made == nil {
			r.Unsaid, r.Hidden = true, err != nil || bytes.Contains(b, []byte(redacted))
		} else {
			r.Redact = t.Made.Redact
		}
		ix.stray = append(ix.stray, r)
	}
}

// covers tells whether what one -redact hides is hidden by others. That can be several of them put together.
func covers(l []string, s string) bool {
	return s == "" || slices.ContainsFunc(l, func(x string) bool {
		rest, ok := strings.CutPrefix(s, x+"|")
		return x == s || ok && x != "" && covers(l, rest)
	})
}

// again takes over the options of the recording that a new one replaces, as far as k.said doesn't have them, and what any recording of the
// index has redacted: the same value can be in another test, or in this one by another name. It says what that changes.
func (ix *Index) again(k *take) (say []string, err error) {
	if k.redact != "" {
		k.hides = []string{k.redact}
	}
	i := ix.before(ix.testOf(k.run, k.pkg))
	if i >= 0 && !k.said["skip"] && !ix.Recordings[i].Unsaid {
		k.skip = ix.Recordings[i].Skip
	}
	l, lost := ix.redactions(i)
	switch {
	case k.said["redact"] && k.redact == "": // the user wants the values
		if l != nil || lost > 0 {
			say = append(say, "recordings in the index have values redacted, and this one has them, as -redact '' says")
		}
		return say, nil
	case i >= 0 && ix.Recordings[i].Unsaid && ix.Recordings[i].Hidden && k.redact == "":
		return nil, fmt.Errorf("the recording of %s that this would replace has redacted values, and it isn't known which names -redact had. Give them again, or -redact '' for none", oneLine(ix.Recordings[i].Test))
	case lost > 0 && l == nil && k.redact == "":
		return nil, fmt.Errorf("%s in the index redacted values, and it isn't known which names -redact had. Give them again, or -redact '' for none", count(lost, "recording has", "recordings have"))
	}
	if !covers(l, k.redact) {
		l = append(l, k.redact)
	}
	if s := strings.Join(l, "|"); s != k.redact && !covers([]string{k.redact}, s) {
		say = append(say, "with -redact "+inShell(s)+", as recordings in the index had that. -redact '' records the values, too")
		k.redact, k.hides = s, l
	}
	if lost > 0 {
		say = append(say, "it isn't known what was redacted in "+count(lost, "older recording", "older recordings")+" of the index. In this one it is what "+k.redact+" matches")
	}
	return say, nil
}

// lessHidden tells whether a recording could show values that the one that it replaces doesn't.
func (r Recording) lessHidden(old Recording) bool {
	if old.Unsaid && old.Hidden {
		return !r.Hidden && r.Redact == nil
	}
	return slices.ContainsFunc(old.Redact, func(s string) bool { return !covers(r.Redact, s) })
}

// ownWords are the reasons that codetrace gives itself. In all others is what a test printed.
var ownWords = regexp.MustCompile(`^(?:it was stopped after [\w. ]+, the time limit|the program doesn't have this test|its program can't be built or can't run now|it left no coverage, as it ended its process itself|Python's trace module didn't see all of it)$`)

// held is a reason without what a test printed, which can have values.
func held(why string) string {
	for _, own := range []string{"it left no coverage, as the program ended too early: ", "it didn't run: ", "it can't be loaded: "} {
		if rest, ok := strings.CutPrefix(why, own); ok {
			return own + held(rest)
		}
	}
	if why == "" || ownWords.MatchString(why) {
		return why
	}
	return heldBack
}

// heldGroup does that for why the tests of a group can't run. What a compiler says is about the source.
func heldGroup(why string) string {
	if own, more, _ := strings.Cut(why, "\n"); more != "" && !strings.HasPrefix(why, "it can't be built") {
		return own + "\n" + heldBack
	}
	return why
}

// quiet tells whether something is redacted in this index. Then what tests print is held back.
func (ix *Index) quiet() bool {
	l, lost := ix.redactions(-1)
	return l != nil || lost > 0
}

// hush holds back what tests printed before.
func (ix *Index) hush() {
	for i := range ix.Tests {
		t := &ix.Tests[i]
		t.Why, t.Said = held(t.Why), held(t.Said)
	}
	for _, g := range ix.Groups {
		g.Why = heldGroup(g.Why)
	}
	for i := range ix.Gaps {
		if g := &ix.Gaps[i]; strings.HasPrefix(g.Why, "it can't be loaded: ") {
			g.Why = held(g.Why)
		}
	}
}

// optionsFor are those that record a test as its recording was, for a command that the user is shown.
func (ix *Index) optionsFor(test string) string {
	skip, i := ix.Options.Skip, ix.before(test)
	l, lost := ix.redactions(i)
	redact := strings.Join(l, "|")
	if redact == "" && lost > 0 {
		redact = "NAMES"
	}
	if i >= 0 {
		if r := ix.Recordings[i]; !r.Unsaid {
			skip = r.Skip
		} else if r.Hidden {
			redact = "NAMES"
		}
	}
	s := ""
	if skip != "" {
		s += " -skip " + inShell(skip)
	}
	if redact != "" {
		s += " -redact " + inShell(redact)
	}
	return s
}

// fits tells whether a recording was made with the options of a stop. One with more redacted is fine.
func (r Recording) fits(s Stop) bool {
	if r.Unsaid {
		return s.Skip == "" && s.Redact == ""
	}
	return r.Skip == s.Skip && covers(r.Redact, s.Redact)
}

// takeIn records a test and keeps the recording in the index. kept tells that it is the one of before instead, see keeps.
func (ix *Index) takeIn(k take) (i int, t *Trace, kept bool, err error) {
	say, err := ix.again(&k)
	if err != nil {
		return -1, nil, false, err
	}
	for _, s := range say {
		if s = oneLine(s); !slices.Contains(ix.told, s) { // once is enough for several tests
			fmt.Println(s)
			ix.told = append(ix.told, s)
		}
	}
	test := ix.testOf(k.run, k.pkg)
	was, guarded := ix.keeps(k, test)
	if guarded && !k.all && ix.settled(was, k) {
		fmt.Printf("%s isn't recorded again: its recording has a story, and nothing has changed since. To do it all the same: %s\n", oneLine(test), ix.forced(k, test))
		t, err = ix.trace(was)
		return was, t, true, err
	}
	hides := was >= 0 && k.asRecording().hidesMore(ix.Recordings[was])
	told := hides && len(ix.facts(was).steps) > 0
	if t, err = k.trace(); err != nil {
		if hides {
			err = fmt.Errorf("%w. The recording of before is still here, and shows what is to be hidden now. codetrace index remove deletes it, with all others", err)
		}
		return -1, nil, false, err
	}
	t.fromCache()
	if guarded {
		old, err := ix.trace(was)
		if err != nil {
			return -1, nil, false, err
		}
		own := k.story == nil
		if own {
			if k.story, err = old.Notes.notesFile(); err != nil {
				return -1, nil, false, err
			}
		}
		if a := old.against(t, k.story); a != nil {
			ix.stays(was, k, test, a)
			if old.refuses(k.story) != "" { // that was written anew, and this is about the one that stays
				notes, err := old.Notes.notesFile()
				if err != nil {
					return -1, nil, false, err
				}
				a = old.against(t, notes)
			}
			if a != nil && ix.Recordings[was].hidesMore(k.asRecording()) { // the reason can have what is redacted there
				a.Why = "it doesn't show the same"
			}
			p, err := ix.recording(was)
			if err != nil {
				return -1, nil, false, err
			}
			old.Against = a
			old.save(p)
			return was, old, true, nil
		}
		if own {
			t.Notes, t.Look = old.Notes, old.Look
			if l := old.otherCalls(t, k.story).hidden; l != nil {
				fmt.Printf("The new recording has the story of the one before. Whether for the same calls isn't known: %s\n", oneLine(firstThree(l)))
			}
		}
	}
	i, err = ix.keepRecording(t, test, true)
	if err == nil && told && k.force == "" { // a path says it itself
		fmt.Println("The story of the recording of before went with it, as that showed what -redact or -skip hides now")
	}
	return i, t, false, err
}

// stays says why a new recording isn't taken, the reason first.
func (ix *Index) stays(was int, k take, test string, a *Against) {
	in := ""
	if k.force != "" { // below its stop
		in = "    "
	}
	r := ix.Recordings[was]
	why := oneLine(a.Why)
	if a.Broken {
		why = "the story doesn't hold on the new recording: " + why
	} else if why != "" {
		why = "the story and the new recording: " + why
	}
	if a.Failed {
		first := "the test failed now, and it passed in the recording that is here"
		if why != "" {
			first += "\n" + in + why
		}
		why = first
	}
	fmt.Println(why)
	fmt.Printf("%sSo the new recording of %s isn't taken, and that of %s stays with its story: nothing is known to have changed since\n", in, oneLine(test), r.Date)
	if r.Age.Says != nil {
		fmt.Printf("%sOf that one, %s\n", in, oneLine(strings.Join(r.Age.Says, ", and ")))
	}
	if a.Parallel && !a.Failed {
		fmt.Printf("%s%s\n", in, numbersDiffer)
	}
	fmt.Printf("%sTo take the new one: %s\n", in, ix.forced(k, test))
}

// Against is a later run that a recording with a story was kept against. It stays until a new recording is taken.
type Against struct {
	Date     string `json:"date"`
	Why      string `json:"why,omitempty"`      // what isn't as the story has it
	Failed   bool   `json:"failed,omitempty"`   // the test did, and it passed before
	Broken   bool   `json:"broken,omitempty"`   // what the story says doesn't hold there. Else its calls are others, and it doesn't say so
	Parallel bool   `json:"parallel,omitempty"` // calls ran at the same time, so it can be that they only have other numbers
}

// doubts tells whether that says more than that the calls can have other numbers.
func (a *Against) doubts() bool { return a != nil && (a.Failed || a.Broken && !a.Parallel) }

func (a *Against) says() string {
	s := fmt.Sprintf("a later run, of %s, doesn't bear out the story", a.Date)
	if a.Failed {
		s = fmt.Sprintf("the test failed when it ran again on %s, and it passed in this recording", a.Date)
	}
	if a.Why != "" && a.Failed {
		s += ". The story doesn't fit that run either: " + a.Why
	} else if a.Why != "" {
		s += ": " + a.Why
	}
	if a.Parallel && !a.Failed {
		s += ". It can be that its calls only have other numbers there, as some ran at the same time"
	}
	return s + ". With -new, codetrace path record takes a new recording"
}

// against is what speaks against taking a new recording for one with these notes, or nil.
func (t *Trace) against(now *Trace, notes []byte) *Against {
	a := &Against{Date: now.Date, Failed: t.Test == "passed" && now.Test == "failed", Parallel: t.parallel() || now.parallel()}
	if a.Why = now.refuses(notes); a.Why != "" {
		a.Broken = true
	} else if t.refuses(notes) == "" { // else they were written anew, and not for this one
		if d := t.otherCalls(now, notes); d.other != nil { // what is redacted would speak against each new one
			a.Why = "it holds by its numbers, but not for the same calls: " + firstThree(d.other)
		}
	}
	if a.Why == "" && !a.Failed {
		return nil
	}
	return a
}

func firstThree(l []string) string {
	if len(l) > 3 {
		l = append(slices.Clone(l[:3]), fmt.Sprintf("and %d more", len(l)-3))
	}
	return strings.Join(l, "; ")
}

// parallel tells whether it has calls of more than one goroutine, thread or task.
func (t *Trace) parallel() bool {
	return slices.ContainsFunc(t.Nodes, func(n Node) bool { return n.Go || n.Bg || n.G != t.Nodes[0].G })
}

// Look is why a story that holds on its recording can be about other calls than its author meant. It stays until they say that it's right.
type Look struct {
	Date string `json:"date"` // of the recording that it was written for
	Why  string `json:"why"`
}

func (l *Look) says() string {
	return fmt.Sprintf("the story was written for a recording of %s. It holds on this one by its numbers, but nobody knows whether for the same calls: %s", l.Date, l.Why)
}

// callsApart is what otherCalls found.
type callsApart struct {
	other  []string // what isn't the same
	hidden []string // what nobody can compare
	ids    bool     // all that isn't the same are times and random IDs, and no other call can be meant
}

// asks tells whether somebody has to look.
func (d callsApart) asks() []string {
	if d.ids {
		return d.hidden
	}
	return slices.Concat(d.other, d.hidden)
}

// otherCalls compares the calls that notes name with those of the same numbers in another recording: the function, what called it, what it
// got and gave, and whether the lines that the notes name ran. Of another call that got the same, what ran with it tells.
func (t *Trace) otherCalls(now *Trace, notes []byte) (out callsApart) {
	in := &notesDraft{}
	if json.Unmarshal(notes, in) != nil {
		return
	}
	lines := map[int][]int{}
	ps := in.passages()
	for _, p := range ps {
		for _, l := range p.lines {
			for i := *l.lines[0]; i <= *l.lines[min(1, len(l.lines)-1)]; i++ { // from and to come first
				lines[l.call] = append(lines[l.call], i)
			}
		}
	}
	callers := func(t *Trace, i int) string {
		var l []string
		for ; t.Nodes[i].Up >= 0; i = t.Nodes[i].Up {
			l = append(l, t.name(t.Nodes[i].Up))
		}
		if v := t.Nodes[i].Via; v != "" {
			l = append(l, v)
		}
		return cmp.Or(strings.Join(l, ", by "), "nobody that is recorded")
	}
	m := newMatcher(t, now)
	m.sameNumbers(ps)
	levels := m.judge()
	out.ids = true
	seen := map[int]bool{}
	for _, p := range ps {
		for _, c := range p.calls {
			n := *c
			if seen[n] || n < 0 || n >= len(t.Nodes) || n >= len(now.Nodes) {
				continue
			}
			seen[n] = true
			x, y := t.Nodes[n], now.Nodes[n]
			if a, b := t.name(n), now.name(n); a != b || t.Fns[x.Fn].File != now.Fns[y.Fn].File {
				out.other, out.ids = append(out.other, fmt.Sprintf("call %d was %s, is %s", n, a, b)), false
				continue
			}
			no := callDiffers(t, now, n, n)
			if a, b := callers(t, n), callers(now, n); a != b {
				no = append(no, fmt.Sprintf("it was called by %s, is called by %s", a, b))
			}
			f, g := t.Fns[x.Fn], now.Fns[y.Fn]
			if f.Line == g.Line && slices.Equal(t.source(f), now.source(g)) {
				slices.Sort(lines[n])
				for _, l := range slices.Compact(lines[n]) {
					if l < f.Line || l > f.End {
						continue
					}
					p, q := t.status(n, l, x.From, x.To+1), now.status(n, l, y.From, y.To+1)
					if ran := map[string]string{"yes": "ran", "no": "didn't run"}; p != q && ran[p] != "" && ran[q] != "" {
						no = append(no, fmt.Sprintf("line %d %s, now it %s", l, ran[p], ran[q]))
						break
					}
				}
			}
			if i := m.twin(n, n); no == nil && i >= 0 {
				if s := m.ranApart(n, n, i); s != "" {
					no = append(no, fmt.Sprintf("call %d got the same, and %s", i, s))
					out.ids = false
				}
			}
			if s := m.hidden(n, n); s != "" && len(m.may[n]) > 1 {
				out.hidden = append(out.hidden, fmt.Sprintf("call %d, %s: %s", n, t.name(n), s))
			}
			if no != nil {
				out.other = append(out.other, fmt.Sprintf("call %d, %s: %s", n, t.name(n), strings.Join(no, ", ")))
				out.ids = out.ids && levels[n] != nil && levels[n].level >= levelIDs
			}
		}
	}
	return out
}

const numbersDiffer = "A test with goroutines, threads or tasks that run at the same time numbers its calls differently in each recording"

// keeps finds the recording of a test with a story that mustn't be lost. The code has to be as it was then, as far as anybody knows: else
// the story can be about what isn't so any more. One that shows what is to be hidden now never stays.
func (ix *Index) keeps(k take, test string) (int, bool) {
	i := ix.before(test)
	if i < 0 || k.anew || ix.Recordings[i].Age.Old || k.asRecording().hidesMore(ix.Recordings[i]) {
		return i, false
	}
	f := ix.facts(i)
	return i, f.err == nil && f.fault == "" && len(f.steps) > 0
}

// settled tells whether a recording is known to be what a new one would be made for.
func (ix *Index) settled(i int, k take) bool {
	r := ix.Recordings[i]
	return r.Age.Says == nil && ix.facts(i).against == nil && !r.Unsaid && r.Skip == k.skip && !r.hidesMore(k.asRecording())
}

func (k take) asRecording() Recording { return Recording{Skip: k.skip, Redact: k.hides} }

// hidesMore tells whether a recording leaves out or redacts something that another one can show.
func (r Recording) hidesMore(old Recording) bool {
	return r.Unsaid && r.Hidden || r.Skip != "" && r.Skip != old.Skip || slices.ContainsFunc(r.Redact, func(s string) bool { return !covers(old.Redact, s) })
}

// forced is the command that takes a new recording whatever becomes of the story.
func (ix *Index) forced(k take, test string) string {
	if k.force != "" {
		return k.force
	}
	s := "codetrace index record -new -dir " + inShell(ix.Dir) + " -run " + inShell(k.run)
	if k.pkg != "" {
		s += " -pkg " + inShell(k.pkg)
	}
	return s + ix.optionsFor(test)
}

// refuses says what of some notes doesn't hold on a recording, or nothing.
func (t *Trace) refuses(notes []byte) string {
	c := *t
	c.Notes = Notes{Functions: map[string]string{}}
	var no []string
	c.takeNotes("the notes", notes, func(f string, a ...any) {
		if s, ok := strings.CutPrefix(fmt.Sprintf(f, a...), "rejected "); ok {
			no = append(no, s)
		}
	})
	return firstThree(no)
}

var errLessHidden = errors.New("the index has a recording of this test with redacted values, and this one doesn't have the same redacted. Record the test with codetrace index record, which redacts them again")
