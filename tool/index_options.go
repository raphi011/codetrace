package main

import (
	"bytes"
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

// takeIn records a test and keeps the recording in the index.
func (ix *Index) takeIn(k take) (i int, t *Trace, err error) {
	say, err := ix.again(&k)
	if err != nil {
		return -1, nil, err
	}
	for _, s := range say {
		if s = oneLine(s); !slices.Contains(ix.told, s) { // once is enough for several tests
			fmt.Println(s)
			ix.told = append(ix.told, s)
		}
	}
	if t, err = k.trace(); err != nil {
		return -1, nil, err
	}
	t.fromCache()
	i, err = ix.keepRecording(t, ix.testOf(k.run, k.pkg), true)
	return i, t, err
}

var errLessHidden = errors.New("the index has a recording of this test with redacted values, and this one doesn't have the same redacted. Record the test with codetrace index record, which redacts them again")
