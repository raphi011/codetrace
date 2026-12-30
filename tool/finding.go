package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func readClaims(path string) Claims {
	b, err := []byte(nil), error(nil)
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	must(err)
	var in Claims
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		die("%s: %v. The format is in codetrace guide review", path, err)
	}
	return in
}

// add checks a finding against its runs. One that doesn't hold isn't taken.
func (r *Review) add(in Claims) {
	f := r.find(in.ID)
	if f == nil {
		die("rejected %q: it was never run. A finding needs a recording first: codetrace review run ID", in.ID)
	}
	n := &Finding{Claims: in, Proof: f.Proof}
	n.Proof.Lost = nil
	if err := n.check(r.Root); err != nil {
		die("rejected %s: %s", in.ID, oneLine(err.Error()))
	}
	*f = *n
	is := "is proven"
	if !f.Proof.Here {
		is = "fits the recording in the file"
	}
	fmt.Printf("%s %s\n%s", f.ID, is, f.facts())
	for i := range f.Story {
		for _, w := range f.Proof.Before[0].with(f.Proof.After).blank(f.Story[i]) {
			fmt.Printf("  warning: story[%d], %q: %s\n", i, f.Story[i].Title, w)
		}
	}
	r.recheck()
	for _, o := range r.Findings {
		if o != f && !o.Proof.Proven && o.Title != "" {
			fmt.Print(row("%s isn't proven: %s", o.ID, o.Proof.Reason))
		}
	}
}

// What a run can't tell, and the words that would claim it.
var overclaims = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`(?i)\b(always|never|every time|guarantee[sd]?|impossible|prove[sn]?)\b`), "a run shows one case. Say what happened in it, and what that means in general in impact"},
	{regexp.MustCompile(`(?i)\b(faster|slower|speed|latency|milliseconds?|performance|seconds|\d+ ?(?:ms|s|secs?|second))\b`), "a recording doesn't measure time. Count calls or rounds"},
}

var plainName = regexp.MustCompile(`[\pL\pN_$-]+`)

var opposite = map[string]string{"panicked": "returned", "returned": "panicked", "ran": "not_run", "not_run": "ran"}

// reserved names belong to what codetrace measured.
var reserved = []string{"actual", "expected", "fixed"}

func counts(e *Ev) bool { return e.Check == "calls" || e.Check == "rounds" }

// result tells whether evidence is about what a call led to, not about what it was given.
func result(name string) bool {
	return regexp.MustCompile(`^(return|threw)([.\[]|$)|^after `).MatchString(name)
}

// check tells whether the runs show what the finding claims, and fills in what they show.
func (f *Finding) check(root string) (err error) {
	p := &f.Proof
	p.Proven, p.Reason, p.Held, p.Core, p.Where, p.What, p.Got, p.Want, p.Now, p.Judgement, p.Said, p.Same, p.Missed, p.Matched = false, "", 0, 0, "", "", "", "", "", false, nil, nil, nil, nil
	defer func() {
		if x := recover(); x != nil {
			err = errors.New("its recording is damaged, run it again")
		}
		if err != nil {
			p.Proven, p.Reason = false, err.Error()
		}
	}()
	if len(p.Before) == 0 {
		return fmt.Errorf("it was never run: codetrace review run %s", f.ID)
	}
	for _, t := range slices.Concat(p.Before, p.After) {
		if t.Version != version {
			return errors.New("another version recorded it, run it again")
		}
	}
	if f.Title == "" && f.Claim == "" && f.Actual == nil {
		return errors.New("nothing is claimed yet. Write what the runs show, and codetrace review add it")
	}
	if p.Lost != nil {
		return fmt.Errorf("it was run again, and that can't be compared. %s", strings.Join(few(p.Lost), "; "))
	}
	if f.Ignore != nil {
		p.Matched = []string{"the reviewer lets this differ when the same call is looked for in another run: " + strings.Join(f.Ignore, ", ")}
	}
	b := p.Before[0]
	var a *Trace
	if len(p.After) > 0 {
		a = p.After[0]
	}
	b.after = a
	defer func() { b.after = nil }()
	if err := f.words(a != nil); err != nil {
		return err
	}
	for i, said := range p.Tests.After {
		if said == "failed" {
			if i < len(p.After) && p.After[i].Why != "" {
				return fmt.Errorf("the test fails with the fix, in run %d: %s", i+1, cut(p.After[i].Why, 300))
			}
			return fmt.Errorf("the test fails with the fix, in run %d", i+1)
		}
	}
	if err := f.happened(b); err != nil {
		return fmt.Errorf("actual: %w", err)
	}
	if a != nil {
		if err := f.repaired(b, a); err != nil {
			return fmt.Errorf("fixed: %w", err)
		}
	}
	if err := f.wanted(root, b, a); err != nil {
		return fmt.Errorf("expected: %w", err)
	}
	if err := f.kept(b, a); err != nil {
		return err
	}
	if err := f.texts(b, a); err != nil {
		return err
	}
	f.repeats()
	p.Proven = true
	return nil
}

// words checks what needs no recording.
func (f *Finding) words(fix bool) error {
	if f.Kind != "bug" && f.Kind != "improvement" {
		return fmt.Errorf("kind must be bug or improvement, not %q", f.Kind)
	}
	if !slices.Contains([]string{"high", "medium", "low"}, f.Severity) {
		return fmt.Errorf("severity must be high, medium or low, not %q", f.Severity)
	}
	f.Title, f.Claim, f.Impact = strings.TrimSpace(f.Title), strings.TrimSpace(f.Claim), strings.TrimSpace(f.Impact)
	for _, x := range []struct {
		name, text string
		min, max   int
	}{{"title", f.Title, 1, 80}, {"claim", f.Claim, 1, 320}, {"impact", f.Impact, 0, 400}} {
		if l := len([]rune(x.text)); l < x.min || l > x.max {
			return fmt.Errorf("the %s has %d characters, it must have %d to %d", x.name, l, x.min, x.max)
		}
	}
	for _, x := range [][2]string{{"id", f.ID}, {"title", f.Title}, {"claim", f.Claim}, {"impact", f.Impact}} {
		if i := strings.IndexFunc(x[1], sly); i >= 0 {
			c := []rune(x[1][i:])[0]
			return fmt.Errorf("the %s has the character %s, which could make it look like something else. Write it as one line of plain text", x[0], spelled(c))
		}
	}
	for i, s := range f.Story {
		texts := s.Text + s.Why
		for _, x := range s.texts() {
			texts += *x
		}
		if strings.ContainsFunc(s.Title, sly) || strings.ContainsFunc(texts, slyInText) {
			return fmt.Errorf("story[%d] has characters that can't be seen, write plain text", i)
		}
	}
	if hole.MatchString(f.Title) {
		return errors.New("the title can't have {…}, only the claim can")
	}
	for _, o := range overclaims {
		if w := o.re.FindString(f.Title + "\n" + hole.ReplaceAllString(f.Claim, "")); w != "" {
			return fmt.Errorf("%q in the title or the claim: %s", w, o.why)
		}
	}
	switch {
	case f.Kind == "improvement" && !fix:
		return fmt.Errorf("an improvement must have been run: codetrace review run %s -fix DIR", f.ID)
	case f.Actual == nil:
		return errors.New("actual is missing: the evidence for what happened")
	case fix && f.Fixed == nil:
		return errors.New("fixed is missing: what actual became in the run with the fix")
	case !fix && f.Fixed != nil:
		return fmt.Errorf("fixed: there is no run with a fix: codetrace review run %s -fix DIR", f.ID)
	case !fix && f.Same != nil:
		return errors.New("same needs a run with a fix")
	case f.Actual.In != "":
		return errors.New("actual is about the run before the fix, leave out its in")
	}
	for _, name := range f.Ignore {
		if plainName.FindString(name) != name || name == "" {
			return fmt.Errorf("ignore: %q isn't the name of a field or an argument", name)
		}
		for _, r := range f.refs() {
			if r.core && slices.Contains(plainName.FindAllString(strings.TrimPrefix(r.e.Name, "after "), -1), name) {
				return fmt.Errorf("ignore: %s is part of what %s measures, %s", name, r.what, r.e.Name)
			}
		}
	}
	seen := map[string]bool{}
	for i, e := range f.Evidence {
		name := e.As
		if name == "" {
			name = e.Name
		}
		if slices.Contains(reserved, name) {
			return fmt.Errorf("evidence %d: {%s} is what codetrace measured, choose another name", i+1, name)
		}
		if name != "" && seen[name] {
			return fmt.Errorf("evidence %d: {%s} is there twice, tell them apart with as", i+1, name)
		}
		seen[name] = true
	}
	return nil
}

// solid proves a piece of evidence that the finding rests on.
func (t *Trace) solid(e *Ev) error {
	if err := t.prove(e); err != nil {
		return err
	}
	if !whole(string(e.Value)) {
		return fmt.Errorf("%s was recorded cut or redacted, which proves nothing. Use a field of it, or another value", e.Name)
	}
	if e.many {
		return fmt.Errorf("%s had several values at line %d. Name the round, or use a result", e.Name, e.Line)
	}
	return nil
}

// happened checks actual: what the repository's own code did.
func (f *Finding) happened(b *Trace) error {
	p, e := &f.Proof, f.Actual
	if err := b.solid(e); err != nil {
		return err
	}
	n := b.Nodes[e.Call]
	fn := b.Fns[n.Fn]
	if err := p.own(fn.File, b); err != nil {
		return err
	}
	byTest := n.Up < 0
	if !byTest {
		file := b.Fns[b.Nodes[n.Up].Fn].File
		byTest = p.added(file) || b.Lang.tests(file)
	}
	if v, ok := within(fn.Params, n.In, e.Name); byTest && e.Check == "" && !result(e.Name) && ok && equal(v, string(e.Value), false) {
		return fmt.Errorf("%s is what the test passed itself. Show what the code made of it", e.Name)
	}
	p.Where = fmt.Sprintf("%s(%s)", b.name(e.Call), b.args(e.Call, 40))
	p.What, p.Got = b.measure(*e), b.outcome(*e)
	return nil
}

// own tells whether a file is code of the repository, and not of the proof.
func (p *Proof) own(file string, t *Trace) error {
	switch {
	case p.added(file):
		return fmt.Errorf("%s was added for the proof. Show what the repository's own code did", file)
	case t.Lang.tests(file):
		return fmt.Errorf("%s is a test. Show what the code did", file)
	}
	if _, ok := p.Files[p.name(t.Root, file)]; !ok && !slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Fix && c.File == file }) {
		return fmt.Errorf("%s isn't among the files that were copied, a run made it. If it is in the repository, copy it with -with", file)
	}
	return nil
}

// name is that of a module's file from the directory that was copied.
func (p *Proof) name(root, file string) string {
	rel, err := filepath.Rel(p.Top, root)
	if err != nil {
		return file
	}
	return path.Join(filepath.ToSlash(rel), file)
}

// repaired checks fixed: the same call, measured the same way.
func (f *Finding) repaired(b, a *Trace) error {
	f.Fixed.In = "after"
	if err := b.solid(f.Fixed); err != nil {
		return err
	}
	x, y := *f.Actual, *f.Fixed
	if o := opposite[x.Check]; o != "" && y.Check != o || o == "" && (y.Check != x.Check || y.Name != x.Name || y.Fn != x.Fn || y.Round != x.Round) {
		return fmt.Errorf("it must measure what actual does: %s", b.measure(x))
	}
	if err := b.sameSpot(x, y, f.matching(true)); err != nil {
		return err
	}
	f.Proof.Now = a.outcome(y)
	return nil
}

// matching is how the same call is looked for in another run.
type matching struct {
	loose  bool      // a fix may add fields to an argument
	ignore []string  // names that the reviewer lets differ
	but    *[]string // gets what differed although the call was taken for the same
}

func (f *Finding) matching(loose bool) matching {
	return matching{loose, f.Ignore, &f.Proof.Matched}
}

// twin finds the same call in another run: of the same function, with the same arguments, after as
// many calls like it. What the receiver holds, and names to ignore, can differ, such as a number that
// a database gives out. Then there must be as many such calls in both runs, by the same callers.
func (t *Trace) twin(i int, o *Trace, how matching) (int, error) {
	if i < 0 || i >= len(t.Nodes) {
		return 0, fmt.Errorf("there is no call %d", i)
	}
	n := t.Nodes[i]
	fn, name := t.Fns[n.Fn], t.name(i)
	// off is the first difference of call i to one of the same function.
	off := func(r *Trace, j int, all bool) *gap {
		m, shared := r.Nodes[j], 0
		ps := r.Fns[m.Fn].Params
		for k, p := range fn.Params {
			l := slices.Index(ps, p)
			if p == "" || p == "_" {
				l = k
			}
			if l < 0 || k >= len(n.In) || l >= len(m.In) {
				continue
			}
			shared++
			if n.In[k] == m.In[l] || !all && (k == 0 && fn.Recv || slices.Contains(how.ignore, p)) {
				continue
			}
			var skip []string
			if !all {
				skip = how.ignore
			}
			if g := differ(norm(n.In[k]), norm(m.In[l]), how.loose, skip); g != nil {
				return g.inside(p, p)
			}
		}
		if !(how.loose && shared > 0) && len(n.In) != len(m.In) {
			return &gap{"the call", "", count(len(n.In), "argument", "arguments"), count(len(m.In), "argument", "arguments")}
		}
		return nil
	}
	caller := func(r *Trace, j int) string {
		if up := r.Nodes[j].Up; up >= 0 {
			return r.name(up)
		}
		return ""
	}
	like := func(r *Trace, all bool) (js []int) {
		for j := range r.Nodes {
			if r.name(j) == name && off(r, j, all) == nil {
				js = append(js, j)
			}
		}
		return
	}
	mine, theirs := like(t, false), like(o, false)
	k := slices.Index(mine, i)
	aligned := len(mine) == len(theirs)
	if aligned && !(how.loose && len(mine) == 1) {
		for x, j := range mine {
			aligned = aligned && caller(t, j) == caller(o, theirs[x])
		}
	}
	if aligned {
		// The same calls in another order are told apart by what the receiver holds.
		has, all := map[string]int{}, func(r *Trace, j int) string { return strings.Join(r.Nodes[j].In, "\x00") }
		for x := range mine {
			has[all(t, mine[x])]++
			has[all(o, theirs[x])]--
		}
		for _, d := range has {
			aligned = aligned && d == 0
		}
		aligned = !aligned || all(t, i) == all(o, theirs[k])
	}
	found := -1
	if aligned {
		found = theirs[k]
	} else if nth, same := slices.Index(like(t, true), i), like(o, true); nth < len(same) {
		found = same[nth]
	}
	if found >= 0 {
		say := func(s string) {
			if how.but != nil && !slices.Contains(*how.but, s) {
				*how.but = append(*how.but, s)
			}
		}
		if g := off(o, found, true); g != nil {
			say(fmt.Sprintf("%s was taken for the same call in another run, although %s", name, g))
		}
		if strings.Contains(strings.Join(n.In, " "), redacted) {
			say("some calls got redacted values, so nobody can tell whether those were the same in every run")
		}
		return found, nil
	}
	// Nothing matches, so the nearest call tells why: the one at the same place among those of the function.
	nth, near, of := 0, -1, 0
	for j := range i {
		if t.name(j) == name {
			nth++
		}
	}
	for j := range o.Nodes {
		if o.name(j) == name {
			if of <= nth {
				near = j
			}
			of++
		}
	}
	if near < 0 {
		return 0, fmt.Errorf("%s isn't called in the other run", name)
	}
	if g := off(o, near, false); g != nil && len(theirs) == 0 {
		hint := ""
		if g.name != "" {
			hint = fmt.Sprintf(", or let it differ with \"ignore\": [%q]", g.name)
		}
		return 0, fmt.Errorf("%s isn't called with the same arguments in the other run: %s. Make the test give it the same each time%s", name, g, hint)
	}
	if len(mine) != len(theirs) {
		return 0, fmt.Errorf("%s(%s) is called %s with these arguments, in the other run %s, so nothing tells which one it is", name, t.args(i, 60), calledTimes(len(mine)), calledTimes(len(theirs)))
	}
	return 0, fmt.Errorf("%s(%s) is called by others in the other run, so nothing tells which one it is", name, t.args(i, 60))
}

func calledTimes(n int) string { return count(n, "time", "times") }

// sameSpot tells whether y in the run with the fix is about the same call and line as x before it.
func (t *Trace) sameSpot(x, y Ev, how matching) error {
	want, err := t.twin(x.Call, t.after, how)
	if err != nil {
		return err
	}
	if want != y.Call {
		return fmt.Errorf("it must be about the same call: %d (%s) in the run with the fix, not %d (%s)", want, t.after.name(want), y.Call, t.after.name(y.Call))
	}
	if x.Line == 0 && y.Line == 0 || x.Check == "panicked" || x.Check == "returned" {
		return nil
	}
	exact, near := moveLine(t.Files[t.Fns[t.Nodes[x.Call].Fn].File], t.after.Files[t.after.Fns[t.after.Nodes[y.Call].Fn].File], x.Line)
	switch ran := x.Check == "ran" || x.Check == "not_run"; {
	case exact > 0 && exact != y.Line:
		return fmt.Errorf("line %d is line %d with the fix, not %d", x.Line, exact, y.Line)
	case exact == 0 && ran:
		return fmt.Errorf("the fix changed line %d itself, so whether it ran can't be compared. Use another line or a result", x.Line)
	case exact == 0 && !slices.Contains(near, y.Line):
		return fmt.Errorf("line %d isn't what the fix made of line %d", y.Line, x.Line)
	}
	return nil
}

// wanted checks expected, and that actual is something else.
func (f *Finding) wanted(root string, b, a *Trace) error {
	p, want, e := &f.Proof, &f.Expected, f.Actual
	want.Value = text(strings.TrimSpace(string(want.Value)))
	if !counts(e) && want.Direction != "" {
		return errors.New("direction is only for calls and rounds")
	}
	switch o := opposite[e.Check]; {
	case o != "":
		if want.Value != "" {
			return fmt.Errorf("leave out the value, the opposite of %s is meant", e.Check)
		}
		if want.Source == nil && e.Check != "panicked" {
			return fmt.Errorf("source is missing. That %s is wrong needs a line of the repository that says so", p.What+" "+p.Got)
		}
		p.Want = b.outcome(Ev{Check: o, Call: e.Call, Line: e.Line})
		if o == "panicked" {
			p.Want = b.Lang.Panicked
		}
	case counts(e):
		better := func(v text) bool {
			x, ok := new(big.Int).SetString(string(v), 10)
			y, ok2 := new(big.Int).SetString(string(e.Value), 10)
			return ok && ok2 && x.Cmp(y) == map[string]int{"fewer": -1, "more": 1}[want.Direction]
		}
		if want.Direction != "fewer" && want.Direction != "more" {
			return errors.New("direction is missing: fewer or more, so that a reader knows which is better")
		}
		p.Want = want.Direction
		if want.Value != "" {
			if !better(want.Value) {
				return fmt.Errorf("%s isn't %s than %s", want.Value, want.Direction, p.Got)
			}
			p.Want = units(*e, string(want.Value))
		}
		if a != nil && !better(f.Fixed.Value) {
			return fmt.Errorf("with the fix it was %s, before %s, so not %s", p.Now, p.Got, want.Direction)
		}
		if a != nil && want.Value != "" && want.Value != f.Fixed.Value {
			return fmt.Errorf("with the fix %s %s, not the expected %s", p.What, p.Now, want.Value)
		}
	default:
		if want.Value == "" && f.Kind == "improvement" {
			want.Value = f.Fixed.Value
		}
		if want.Value == "" {
			return errors.New("value is missing: what should have been recorded instead")
		}
		if !whole(string(want.Value)) {
			return errors.New("the value is cut or redacted, nothing can be compared with it")
		}
		if equal(string(want.Value), string(e.Value), false) {
			return fmt.Errorf("%s %s, which is what you expected: nothing is wrong here", p.What, p.Got)
		}
		if a != nil && !equal(string(want.Value), string(f.Fixed.Value), false) {
			return fmt.Errorf("with the fix %s %s, not the expected %s", p.What, p.Now, want.Value)
		}
		p.Want = units(*e, norm(string(want.Value)))
	}
	if want.Source == nil {
		p.Judgement = true
		return nil
	}
	said, err := want.Source.check(root, p, b)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	p.Said = said
	return nil
}

// kept checks same: results that the fix left as they were.
func (f *Finding) kept(b, a *Trace) error {
	if f.Kind == "improvement" && len(f.Same) == 0 {
		return errors.New("same is missing: at least one result that the improvement left as it was")
	}
	for i := range f.Same {
		s := &f.Same[i]
		s.Before.In, s.After.In = "", "after"
		for _, e := range []*Ev{&s.Before, &s.After} {
			if e.Check != "" && e.Check != "value" || !result(e.Name) {
				return fmt.Errorf("same[%d]: it must be a result, such as return, return.0 or threw, or a value afterwards, such as after s.units", i)
			}
			if err := b.solid(e); err != nil {
				return fmt.Errorf("same[%d]: %w", i, err)
			}
		}
		x, y := s.Before, s.After
		if err := f.Proof.own(b.Fns[b.Nodes[x.Call].Fn].File, b); err != nil {
			return fmt.Errorf("same[%d]: %w", i, err)
		}
		say := func(t *Trace, e Ev) string { return t.name(e.Call) + ": " + t.measure(e) + " " + t.outcome(e) }
		if x.Name != y.Name || !equal(string(x.Value), string(y.Value), false) {
			return fmt.Errorf("same[%d]: before %s, after %s", i, say(b, x), say(a, y))
		}
		if err := b.sameSpot(x, y, f.matching(true)); err != nil {
			return fmt.Errorf("same[%d]: %w", i, err)
		}
		f.Proof.Same = append(f.Proof.Same, say(b, x))
	}
	return nil
}

// texts checks the texts and the story.
func (f *Finding) texts(b, a *Trace) error {
	for i := range f.Evidence {
		if err := b.solid(&f.Evidence[i]); err != nil {
			return fmt.Errorf("evidence %d: %w", i+1, err)
		}
	}
	src, evs := "", f.known()
	for _, e := range evs {
		if o, _ := b.in(e.In); e.Call < len(o.Nodes) {
			src += strings.Join(o.source(o.Fns[o.Nodes[e.Call].Fn]), "\n") + "\n"
		}
	}
	if err := grounded(f.Title, "", evs, src); err != nil {
		return fmt.Errorf("title: %w", err)
	}
	if err := grounded(f.Claim, f.Impact, evs, src); err != nil {
		return fmt.Errorf("claim: %w", err)
	}
	for _, h := range f.Hide {
		one := &Trace{Notes: Notes{Hide: []string{h}}}
		if !slices.ContainsFunc(b.Nodes, func(n Node) bool { return one.hides(b.fname(b.Fns[n.Fn])) }) {
			return fmt.Errorf("hide, %s: no such function was called, use the names from outline, or pkg.*", h)
		}
	}
	if len(f.Story) == 0 {
		return errors.New("the story is missing")
	}
	bad, fixed, errs := false, a == nil, []error(nil)
	for i := range f.Story {
		s := &f.Story[i]
		if err := b.checkStep(s); err != nil {
			errs = append(errs, fmt.Errorf("story[%d], %q: %w", i, s.Title, err))
		}
		for _, w := range s.Show {
			bad, fixed = bad || w.In == "" && w.Call == f.Actual.Call, fixed || w.In != ""
		}
	}
	if errs != nil {
		return errors.Join(errs...)
	}
	if !bad {
		return fmt.Errorf("no step of the story shows call %d, where it went wrong", f.Actual.Call)
	}
	if !fixed {
		return errors.New("no step of the story shows the run with the fix: use \"in\": \"after\"")
	}
	return nil
}

func (p *Proof) added(file string) bool {
	return slices.ContainsFunc(p.Changes, func(c Change) bool { return c.File == file && !c.Fix })
}

// known is all the evidence that the claim can name. What was measured comes first.
func (f *Finding) known() []Ev {
	var evs []Ev
	name := func(as string, e Ev) {
		if e.Value != "" {
			e.As = as
			evs = append(evs, e)
		}
	}
	name("actual", *f.Actual)
	name("expected", Ev{Call: f.Actual.Call, Line: f.Actual.Line, Name: f.Actual.Name, Value: f.Expected.Value})
	if f.Fixed != nil {
		name("fixed", *f.Fixed)
	}
	return append(evs, f.Evidence...)
}

// ref is a place where a finding names a call.
type ref struct {
	what string // for people
	in   string
	call *int
	e    *Ev  // what was recorded there, or nothing if the code is only shown
	core bool // the finding is about it
}

// refs are all calls that the finding rests on or shows.
func (c *Claims) refs() (out []ref) {
	ev := func(what string, e *Ev, core bool) {
		if e != nil {
			out = append(out, ref{what, e.In, &e.Call, e, core})
		}
	}
	name := func(what string, i int, e *Ev) string {
		if e.As != "" {
			return fmt.Sprintf("%s %d, {%s}", what, i+1, e.As)
		}
		return strings.TrimSuffix(fmt.Sprintf("%s %d, %s", what, i+1, e.Name), ", ")
	}
	ev("actual", c.Actual, true)
	ev("fixed", c.Fixed, true)
	for i := range c.Same {
		ev(fmt.Sprintf("same[%d]", i), &c.Same[i].Before, true)
		ev(fmt.Sprintf("same[%d]", i), &c.Same[i].After, true)
	}
	for i := range c.Evidence {
		ev(name("evidence", i, &c.Evidence[i]), &c.Evidence[i], false)
	}
	for i := range c.Story {
		s, step := &c.Story[i], fmt.Sprintf("story[%d]", i)
		for j := range s.Evidence {
			ev(name(step+", evidence", j, &s.Evidence[j]), &s.Evidence[j], false)
		}
		for j := range s.Show {
			out = append(out, ref{step + ", show", s.Show[j].In, &s.Show[j].Call, nil, false})
		}
	}
	return
}

// repeats looks for all of it in every run, whose calls may have other numbers. It counts the runs
// that have all of it, and those that have what was measured, and tells what the others lack.
func (f *Finding) repeats() {
	type miss struct{ what, runs, why string }
	p, all := &f.Proof, []*miss(nil)
	p.Held, p.Core, p.Missed = 0, 0, nil
	refs, how := f.refs(), f.matching(false)
	for i := range p.Before {
		held, core := true, true
		type at struct {
			call int
			in   string
		}
		type there struct {
			call int
			err  error
		}
		known := map[at]there{}
		for _, r := range refs {
			ts := p.Before
			if r.in != "" {
				ts = p.After
			}
			err := errors.New("it was recorded in fewer runs")
			if i < len(ts) {
				c := at{*r.call, r.in}
				j, ok := known[c]
				if !ok {
					j.call, j.err = ts[0].twin(c.call, ts[i], how)
					known[c] = j
				}
				if err = j.err; err == nil && r.e != nil {
					o := *r.e
					o.In, o.Call = "", j.call
					if err = ts[i].prove(&o); err == nil && o.Check == "panicked" && !equal(ts[0].Nodes[c.call].Threw, ts[i].Nodes[j.call].Threw, false) {
						err = fmt.Errorf("it %s there: %s", ts[i].Lang.Panicked, cut(norm(ts[i].Nodes[j.call].Threw), 200))
					}
				}
			}
			if err == nil {
				continue
			}
			held, core = false, core && !r.core
			k := slices.IndexFunc(all, func(m *miss) bool { return m.what == r.what })
			if k < 0 {
				k, all = len(all), append(all, &miss{what: r.what, why: err.Error()})
			}
			if n := strconv.Itoa(i + 1); all[k].runs == "" {
				all[k].runs = n
			} else if !strings.HasSuffix(", "+all[k].runs, ", "+n) {
				all[k].runs += ", " + n
			}
		}
		if held {
			p.Held++
		}
		if core {
			p.Core++
		}
	}
	// Often one call is the reason for many of them.
	for len(all) > 0 {
		one := all[0]
		var whats []string
		all = slices.DeleteFunc(all, func(m *miss) bool {
			same := m.why == one.why && m.runs == one.runs
			if same {
				whats = append(whats, m.what)
			}
			return same
		})
		p.Missed = append(p.Missed, fmt.Sprintf("not found again in run %s: %s. %s", one.runs, strings.Join(few(whats), "; "), one.why))
	}
}

func (p Proof) held() string {
	if p.Runs == 1 {
		return "run once"
	}
	s := fmt.Sprintf("held in %d of %d runs", p.Held, p.Runs)
	if p.Core > p.Held {
		s += fmt.Sprintf(", and what was measured in %d", p.Core)
	}
	return s
}

// follow gives the finding the call numbers of new runs, and tells which calls aren't there any more.
// With keep it changes nothing unless all are found.
func (f *Finding) follow(old, now *Proof, keep bool) (lost []string) {
	defer func() { recover() }() // the old runs may be damaged, the new ones are checked anyway
	refs := f.refs()
	to := make([]int, len(refs))
	for i, r := range refs {
		x, y := old.Before, now.Before
		if r.in != "" {
			x, y = old.After, now.After
		}
		if to[i] = *r.call; len(x) == 0 || len(y) == 0 {
			continue
		}
		j, err := x[0].twin(*r.call, y[0], matching{true, f.Ignore, nil})
		if err != nil {
			j = -1
			name := fmt.Sprintf("call %d", *r.call)
			if *r.call < 0 {
				name, err = "its call", errors.New("it was lost in an earlier run")
			}
			lost = append(lost, fmt.Sprintf("%s: %s can't be found again. %v", r.what, name, err))
		}
		to[i] = j
	}
	if lost == nil || !keep {
		for i, r := range refs {
			*r.call = to[i]
		}
	}
	return
}

// check finds the quote in the file as it was copied, near the line, and gives the whole line.
func (s *Source) check(root string, p *Proof, t *Trace) (*Said, error) {
	s.Quote = strings.TrimSpace(s.Quote)
	if len([]rune(s.Quote)) < 8 {
		return nil, errors.New("the quote needs 8 characters or more")
	}
	if !filepath.IsLocal(filepath.FromSlash(s.File)) {
		return nil, fmt.Errorf("%q isn't a path inside the module", s.File)
	}
	if p.added(s.File) {
		return nil, fmt.Errorf("%s was added for the proof, so it is your own word. Leave out the source", s.File)
	}
	h, ok := p.Files[p.name(root, s.File)]
	if !ok {
		return nil, fmt.Errorf("%s isn't among the files that were copied. It isn't there, git ignores it, or a link leads to it", s.File)
	}
	src, ok := t.Files[s.File]
	if !ok {
		b, err := readInside(root, s.File, sourceLimit)
		if err != nil {
			return nil, err
		}
		if hash(b) != h {
			return nil, fmt.Errorf("%s has changed since the runs, run it again", s.File)
		}
		src = string(b)
	}
	flat := func(x string) string { return strings.Join(strings.Fields(x), " ") }
	var at []string
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(flat(l), flat(s.Quote)) {
			if i+1 == s.Line {
				return &Said{s.File, s.Line, cut(strings.TrimSpace(l), 300), p.committed(root, s.File, l)}, nil
			}
			at = append(at, strconv.Itoa(i+1))
		}
	}
	if at != nil {
		return nil, fmt.Errorf("the quote isn't at line %d of %s, but at %s", s.Line, s.File, strings.Join(at, ", "))
	}
	return nil, fmt.Errorf("%s doesn't say %q on one line", s.File, s.Quote)
}

var commitID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// committed tells whether a line was in the commit that was checked out for the runs.
func (p *Proof) committed(root, file, line string) bool {
	if p.Git == nil || !commitID.MatchString(p.Git.Commit) { // the file may have been edited
		return false
	}
	s, err := gitOut(root, "cat-file", "blob", p.Git.Commit+":./"+file)
	return err == nil && slices.Contains(strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), strings.TrimSuffix(line, "\r"))
}

// measure names what a piece of evidence is about, and outcome what it was.
func (t *Trace) measure(e Ev) string {
	switch e.Check {
	case "rounds":
		return fmt.Sprintf("the loop at line %d ran", e.Line)
	case "calls":
		return "called " + e.Fn
	case "ran", "not_run":
		return fmt.Sprintf("line %d", e.Line)
	case "panicked", "returned":
		return "the call"
	}
	if e.Name == "return" {
		return "returned"
	}
	if m, ok := strings.CutPrefix(e.Name, "return."); ok {
		if r := t.Fns[t.Nodes[e.Call].Fn].Results; m == "0" || m == "1" || m == "2" {
			if i := int(m[0] - '0'); i < len(r) && r[i] != "" {
				return "result " + r[i] + " was"
			}
		}
		return "result " + m + " was"
	}
	if m, ok := strings.CutPrefix(e.Name, "after "); ok {
		return m + " afterwards was"
	}
	if e.Line > 0 {
		return fmt.Sprintf("%s at line %d was", e.Name, e.Line)
	}
	return e.Name + " was"
}
func (t *Trace) outcome(e Ev) string {
	switch e.Check {
	case "ran":
		return "ran"
	case "not_run":
		return "didn't run"
	case "returned":
		return "returned"
	case "panicked":
		if x := t.Nodes[e.Call].Threw; x != "" {
			return t.Lang.Panicked + ": " + cut(norm(x), 200)
		}
		return t.Lang.Panicked
	}
	return units(e, cut(norm(string(e.Value)), 200))
}

func units(e Ev, v string) string {
	one := map[string]string{"rounds": "round", "calls": "time"}[e.Check]
	switch {
	case one == "" && (v == "" || v != strings.TrimSpace(v)): // else nobody sees it
		return strconv.Quote(v)
	case one == "":
		return v
	case v == "1":
		return "1 " + one
	}
	return v + " " + one + "s"
}
