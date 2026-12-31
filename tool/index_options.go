package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The options that a recording was made with. A test that is recorded again is recorded with those of before, so that no recording has
// less redacted than the one that it replaces, unless the user says so.

// before is the recording of a test that a new one would replace, or -1.
func (ix *Index) before(test string) int {
	if test == "" {
		return -1
	}
	return slices.IndexFunc(ix.Recordings, func(r Recording) bool { return r.Test == test })
}

// again takes over the options of the recording that a new one replaces, as far as k.said doesn't have them. It says what that changes.
func (ix *Index) again(k *take) (say []string, err error) {
	if k.redact != "" {
		k.hides = []string{k.redact}
	}
	i := ix.before(ix.testOf(k.run, k.pkg))
	if i < 0 {
		return nil, nil
	}
	r := ix.Recordings[i]
	if !k.said["skip"] && !r.Unsaid {
		k.skip = r.Skip
	}
	plain := k.said["redact"] && k.redact == "" // the user wants the values
	switch {
	case plain && (r.Redact != nil || r.Hidden):
		return []string{"the recording before had values redacted, and this one has them, as -redact '' says"}, nil
	case plain:
		return nil, nil
	case r.Unsaid && r.Hidden && k.redact == "":
		return nil, fmt.Errorf("the recording of %s that this would replace has redacted values, and it isn't known which names -redact had. Give them again, or -redact '' for none", oneLine(r.Test))
	case r.Unsaid && r.Hidden:
		return []string{"it isn't known what was redacted in the recording before. In this one it is what " + k.redact + " matches"}, nil
	}
	l := slices.Clone(r.Redact)
	if k.redact != "" && k.redact != strings.Join(l, "|") && !slices.Contains(l, k.redact) {
		l = append(l, k.redact)
	}
	if s := strings.Join(l, "|"); s != k.redact {
		say = append(say, "with -redact "+inShell(s)+", as the recording before had that. -redact '' records the values, too")
		k.redact = s
	}
	k.hides = l
	return say, nil
}

// lessHidden tells whether a recording could show values that the one that it replaces doesn't.
func (r Recording) lessHidden(old Recording) bool {
	if old.Unsaid && old.Hidden {
		return !r.Hidden && r.Redact == nil
	}
	return slices.ContainsFunc(old.Redact, func(s string) bool { return !slices.Contains(r.Redact, s) })
}

// optionsFor are those that record a test as its recording was, for a command that the user is shown.
func (ix *Index) optionsFor(test string) string {
	skip, redact, i := ix.Options.Skip, "", ix.before(test)
	if i >= 0 {
		r := ix.Recordings[i]
		if redact = strings.Join(r.Redact, "|"); !r.Unsaid {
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
	return r.Skip == s.Skip && (s.Redact == "" || slices.Contains(r.Redact, s.Redact) || strings.Join(r.Redact, "|") == s.Redact)
}

// takeIn records a test and keeps the recording in the index.
func (ix *Index) takeIn(k take) (i int, t *Trace, err error) {
	say, err := ix.again(&k)
	if err != nil {
		return -1, nil, err
	}
	for _, s := range say {
		fmt.Println(oneLine(s))
	}
	if t, err = k.trace(); err != nil {
		return -1, nil, err
	}
	t.fromCache()
	i, err = ix.keepRecording(t, ix.testOf(k.run, k.pkg), true)
	return i, t, err
}

var errLessHidden = errors.New("the index has a recording of this test with redacted values, and this one doesn't have the same redacted. Record the test with codetrace index record, which redacts them again")
