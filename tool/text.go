package main

import (
	"strconv"
	"strings"
	"unicode"
)

// A trace or a review can come from anybody. Characters that move the cursor, colour the terminal or
// turn text around could make it say what it doesn't, so they are shown as what they are.

func sly(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == 0x2028 || r == 0x2029
}
func slyInText(r rune) bool { return sly(r) && r != '\n' && r != '\t' && r != '\r' && r != '\f' }

func spelled(r rune) string { return strings.Trim(strconv.QuoteRuneToASCII(r), "'") }

func calmed(s string, bad func(rune) bool) string {
	if !strings.ContainsFunc(s, bad) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if bad(r) {
			b.WriteString(spelled(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// inOneLine puts what a program said over several lines into one.
func inOneLine(s string) string {
	l := []string{}
	for _, x := range strings.Split(s, "\n") {
		if x = strings.TrimSpace(x); x != "" {
			l = append(l, x)
		}
	}
	return oneLine(strings.Join(l, "; "))
}

// oneLine is a text that can't start a line of its own. calm is one that can, such as source.
func oneLine(s string) string { return calmed(s, sly) }
func calm(s string) string    { return calmed(s, slyInText) }

func calmAll(f func(string) string, ps ...*string) {
	for _, p := range ps {
		*p = f(*p)
	}
}
func calmList(f func(string) string, l []string) {
	for i := range l {
		l[i] = f(l[i])
	}
}

func (g *Git) calm() {
	if g != nil {
		calmAll(oneLine, &g.Commit, &g.Branch, &g.Subject)
	}
}

func (e *Ev) calm() {
	calmAll(oneLine, &e.As, &e.Name, &e.Fn, &e.Check, &e.In)
	e.Value = text(calm(string(e.Value)))
}

func (s *Step) calm() {
	s.Title = oneLine(s.Title)
	calmAll(calm, &s.Text, &s.Why)
	calmAll(calm, s.texts()...)
	for i := range s.Evidence {
		s.Evidence[i].calm()
	}
}

func (c code) calm() {
	for name, src := range c.Files {
		if x, y := oneLine(name), calm(src); x != name || y != src {
			delete(c.Files, name)
			c.Files[x] = y
		}
	}
	for name, rs := range c.Refs {
		if x := oneLine(name); x != name {
			delete(c.Refs, name)
			c.Refs[x] = rs
		}
	}
	for i := range c.Defs {
		calmAll(oneLine, &c.Defs[i].File, &c.Defs[i].Kind)
	}
	for i := range c.Fns {
		f := &c.Fns[i]
		calmAll(oneLine, &f.Name, &f.Pkg, &f.File, &f.Of)
		calmList(oneLine, f.Params)
		calmList(oneLine, f.Results)
	}
}

// calm leaves out the values and the code, which several can share: those are calmed once.
func (t *Trace) calm() {
	calmAll(oneLine, &t.Title, &t.Module, &t.Root, &t.Command, &t.Date, &t.Test, &t.Why, &t.Lang.ID, &t.Lang.Name, &t.Lang.PkgSep, &t.Lang.Panicked, &t.Lang.Task, &t.Check.Tool)
	for _, l := range [][]string{t.Check.Mismatches, t.Check.Outside, t.Check.In, t.Check.OpenIn, t.Check.Notes, t.Notes.Hide, t.Unknown, t.Lang.Nothing} {
		calmList(oneLine, l)
	}
	for i := range t.Check.Causes {
		t.Check.Causes[i].Why = oneLine(t.Check.Causes[i].Why)
	}
	t.Git.calm()
	t.Objects.calm()
	if t.Flow != nil {
		t.Flow.calm()
	}
	for i := range t.Nodes {
		n := &t.Nodes[i]
		n.Via, n.Threw = oneLine(n.Via), calm(n.Threw)
		for _, v := range n.Vals {
			calmList(oneLine, v.N)
		}
	}
	note := func(n *Note) {
		calmAll(oneLine, &n.ID, &n.Kind)
		n.Text = calm(n.Text)
		for i := range n.Evidence {
			n.Evidence[i].calm()
		}
	}
	if t.Notes.Summary != nil {
		note(t.Notes.Summary)
	}
	for i := range t.Notes.List {
		note(&t.Notes.List[i])
	}
	for k, v := range t.Notes.Functions {
		if x, y := oneLine(k), calm(v); x != k || y != v {
			delete(t.Notes.Functions, k)
			t.Notes.Functions[x] = y
		}
	}
	for i := range t.Notes.Story {
		t.Notes.Story[i].calm()
	}
}
