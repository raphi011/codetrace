package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The conformance kit records a small project of an adapter's language and compares the recording with
// what the comments in its source say. ADAPTERS.md describes the comments.

// scenarios are what every adapter has to get right, and what the comments of each have to ask for at least.
var scenarios = []struct {
	name  string
	needs []string
	ifOne string // the adapter can leave it out unless it says that it does this
}{
	{"early return", []string{"yes", "no"}, ""},
	{"branches", []string{"yes", "no"}, ""},
	{"loop rounds", []string{"rounds", "each"}, ""},
	{"nested loops", []string{"rounds"}, ""},
	{"loop in an expression", []string{"rounds", "each"}, ""},
	{"recursion", []string{"calls", "makes"}, ""},
	{"closures", []string{"calls", "under", "makes"}, ""},
	{"thrown", []string{"throws", "left", "no"}, ""},
	{"caught", []string{"yes"}, ""},
	{"swallowed by a library", []string{"throws", "yes"}, ""},
	{"cleanup", []string{"yes", "no"}, ""},
	{"tasks", []string{"task"}, ""},
	{"async", []string{"waits", "yes", "under"}, ""},
	{"values", []string{"value", "returns"}, ""},
	{"redaction", []string{"secret", "returns"}, ""},
	{"names to redact", []string{"value"}, ""},
	{"call limits", []string{"calls", "recorded"}, ""},
	{"process exit", []string{"calls", "recorded", "no"}, ""},
	{"timeout", []string{"late", "calls", "no"}, ""},
	{"failed test", []string{"test"}, ""},
	{"objects", []string{"same", "other", "between"}, "objects"},
	{"origins", []string{"comes"}, "flow"},
	{"speed", []string{"fast", "calls", "recorded"}, ""},
}

// want is one thing that a comment asks for.
type want struct {
	scenario, file string
	line           int
	kind, name     string // the name is a variable's, for the kind value
	is             string
}

// kitRun is a recording that some scenarios share.
type kitRun struct {
	opts  string
	wants []want
	gives []string // which of what an adapter can leave out
	speed string   // how long it took, if a comment asks for that
}

// outcome is how a scenario went.
type outcome struct {
	name    string
	without string // why the language doesn't have it
	wrong   []string
}

func adapterCommand(args []string) {
	if len(args) == 0 || args[0] != "test" {
		die("adapter has one command: codetrace adapter test [-lang X] DIR")
	}
	fl := flag.NewFlagSet("adapter test", flag.ExitOnError)
	lang := fl.String("lang", "", "the adapter, if the build file doesn't tell")
	raw := fl.String("raw", "", "keep what the adapter leaves, a directory for each record: line, in this new directory")
	fl.Parse(args[1:])
	if fl.NArg() != 1 {
		die("name the directory of a project whose comments say what a recording has to show, such as testdata/kit")
	}
	out, notes, err := conform(*lang, fl.Arg(0), *raw)
	must(err)
	bad := 0
	for _, o := range out {
		switch {
		case o.wrong != nil:
			bad++
			fmt.Printf("FAIL  %s\n", o.name)
			for _, w := range o.wrong {
				fmt.Printf("      %s\n", oneLine(w))
			}
		case o.without != "":
			fmt.Printf("none  %s: %s\n", o.name, oneLine(o.without))
		default:
			fmt.Printf("ok    %s\n", o.name)
		}
	}
	for _, n := range notes {
		fmt.Println("note: " + oneLine(n))
	}
	if bad > 0 {
		die("%d of %d scenarios failed", bad, len(out))
	}
}

// conform records what the comments ask for, and tells how each scenario went. With raw it keeps the recordings there.
func conform(lang, dir, raw string) (out []outcome, notes []string, err error) {
	a, err := pick(lang, dir)
	if err != nil {
		return nil, nil, err
	}
	l, err := a.language()
	if err != nil {
		return nil, nil, err
	}
	runs, without, err := kitComments(l, dir)
	if err != nil {
		return nil, nil, err
	}
	gives := map[string]bool{}
	wrong, asked := map[string][]string{}, map[string]map[string]bool{}
	for i, r := range runs {
		at := raw
		if raw != "" {
			at = filepath.Join(raw, strconv.Itoa(i+1))
		}
		bad, checked, err := r.check(a.name(), dir, at)
		for _, g := range r.gives {
			gives[g] = true
		}
		all := bad[want{}]
		if r.speed != "" {
			notes = append(notes, "record: "+r.opts+": "+r.speed)
		}
		if err != nil { // the others can still be right
			all = "record: " + r.opts + ": " + err.Error()
		} else if !checked {
			notes = append(notes, "record: "+r.opts+": the adapter gave no coverage, so only the comments checked it")
		}
		for _, w := range r.wants {
			if asked[w.scenario] == nil {
				asked[w.scenario] = map[string]bool{}
			}
			asked[w.scenario][w.kind] = true
			if s := bad[w]; s != "" {
				wrong[w.scenario] = append(wrong[w.scenario], fmt.Sprintf("%s:%d: %s", w.file, w.line, s))
			}
		}
		for _, w := range r.wants {
			if all != "" && wrong[w.scenario] == nil {
				wrong[w.scenario] = []string{all}
			}
		}
	}
	for _, s := range scenarios {
		o := outcome{s.name, without[s.name], wrong[s.name]}
		if s.ifOne != "" && asked[s.name] == nil && o.without == "" {
			if gives[s.ifOne] {
				notes = append(notes, "the adapter gives "+s.ifOne+", but no comment has the scenario "+s.name)
			}
			continue
		}
		for _, n := range s.needs {
			if o.without == "" && !asked[s.name][n] {
				o.wrong = append(o.wrong, "no comment asks for "+n+". Without this in the language, say so: without: "+s.name+": why")
			}
		}
		out = append(out, o)
	}
	return out, notes, nil
}

var kitWord = regexp.MustCompile(`\b(record|scenario|want|without): `)
var kitValue = regexp.MustCompile(`^([\p{L}_$][^\s=]*)=(.+)$`)

// kitComments reads what the comments of a project ask for. A scenario goes on until the next one in its file.
func kitComments(l Language, dir string) (runs []*kitRun, without map[string]string, err error) {
	files, err := l.sources(dir, nil)
	if err != nil {
		return nil, nil, err
	}
	without = map[string]string{}
	known := func(n string) error {
		if !slices.ContainsFunc(scenarios, func(s struct {
			name  string
			needs []string
			ifOne string
		}) bool {
			return s.name == n
		}) {
			return fmt.Errorf("there is no scenario %q", n)
		}
		return nil
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, nil, err
		}
		var run *kitRun
		scenario := ""
		for i, s := range strings.Split(string(b), "\n") {
			at := -1
			for _, c := range l.Syntax[strings.TrimPrefix(filepath.Ext(f), ".")].Line {
				if k := strings.Index(s, c+" "); k >= 0 && (at < 0 || k < at) && kitWord.MatchString(s[k:]) {
					at = k
				}
			}
			if at < 0 {
				continue
			}
			s = strings.TrimRight(s[at:], " \r")
			ms := kitWord.FindAllStringSubmatchIndex(s, -1)
			for k, m := range ms {
				end := len(s)
				if k+1 < len(ms) {
					end = ms[k+1][0]
				}
				text := strings.TrimSpace(s[m[1]:end])
				fail := func(err error) error { return fmt.Errorf("%s:%d: %w", f, i+1, err) }
				switch s[m[2]:m[3]] {
				case "record":
					j := slices.IndexFunc(runs, func(r *kitRun) bool { return r.opts == text })
					if j < 0 {
						j, runs = len(runs), append(runs, &kitRun{opts: text})
					}
					run = runs[j]
				case "scenario":
					if err := known(text); err != nil {
						return nil, nil, fail(err)
					}
					scenario = text
				case "without":
					names, why, _ := strings.Cut(text, ": ")
					for _, n := range strings.Split(names, ", ") {
						if err := known(n); err != nil || why == "" {
							return nil, nil, fail(fmt.Errorf("without: NAME, NAME: why (%v)", err))
						}
						without[n] = why
					}
				case "want":
					if run == nil || scenario == "" {
						return nil, nil, fail(fmt.Errorf("a want needs a record: and a scenario: before it"))
					}
					for _, x := range strings.Split(text, "; ") {
						w := want{scenario: scenario, file: f, line: i + 1, kind: x}
						if v := kitValue.FindStringSubmatch(x); v != nil {
							w.kind, w.is = v[1], v[2]
						}
						if !slices.Contains([]string{"yes", "no", "unknown", "each", "left", "task", "waits", "late", "throws", "rounds", "calls", "recorded", "under", "makes", "returns", "secret", "test", "fast", "same", "other", "sets", "between", "comes"}, w.kind) {
							if w.is == "" {
								return nil, nil, fail(fmt.Errorf("want: %s isn't known", x))
							}
							w.kind, w.name = "value", w.kind
						}
						run.wants = append(run.wants, w)
					}
				}
			}
		}
	}
	if runs == nil {
		return nil, nil, fmt.Errorf("no comment in %s has a record: line, so there is nothing to test", dir)
	}
	return runs, without, nil
}

// check records and tells what is wrong with it, by what was wanted, and whether an independent tool checked it, if one could.
// What is wrong with all of it is under an empty want.
func (r *kitRun) check(lang, dir, raw string) (map[want]string, bool, error) {
	k := take{lang: lang, dir: dir, raw: raw}
	fl := flag.NewFlagSet("record:", flag.ContinueOnError)
	fl.StringVar(&k.run, "run", "", "")
	fl.StringVar(&k.pkg, "pkg", "", "")
	fl.StringVar(&k.redact, "redact", "", "")
	fl.DurationVar(&k.timeout, "timeout", 5*time.Minute, "")
	if err := fl.Parse(strings.Fields(r.opts)); err != nil {
		return nil, false, err
	}
	bad := map[want]string{}
	k.seen = func(q Request) { // the raw recording, before it is deleted
		for _, w := range r.wants {
			if w.kind != "secret" {
				continue
			}
			for _, d := range []string{q.Out, q.Work} {
				must(filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
					if err != nil || !e.Type().IsRegular() {
						return err
					}
					b, err := os.ReadFile(p)
					if i := bytes.Index(b, []byte(w.secret())); i >= 0 {
						rel, _ := filepath.Rel(filepath.Dir(q.Out), p)
						bad[w] = fmt.Sprintf("the raw recording has the secret, in %s: …%s…", filepath.ToSlash(rel), b[max(0, i-60):min(len(b), i+40)])
					}
					return err
				}))
			}
		}
	}
	var spent took
	k.timed = func(t took) { spent = t }
	t, err := k.trace()
	if err != nil {
		return nil, false, err
	}
	for _, w := range r.wants {
		if w.kind == "fast" {
			if r.speed = fmt.Sprintf("it took %s, and may take %.1fs", spent, spent.limit().Seconds()); spent.slow() { // the machine may have been busy
				k.raw = ""
				if _, err := k.trace(); err != nil {
					return nil, false, err
				}
				if r.speed += fmt.Sprintf(", then %s, and may take %.1fs", spent, spent.limit().Seconds()); spent.slow() {
					bad[w] = "recording is too slow: " + r.speed
				}
			}
			continue
		}
		if s := t.lacks(w); s != "" && bad[w] == "" {
			bad[w] = s
		}
	}
	if t.Objects != nil {
		r.gives = append(r.gives, "objects")
	}
	if t.Flow != nil {
		r.gives = append(r.gives, "flow")
	}
	if t.odd != nil {
		bad[want{}] = "the recording contradicts itself: " + strings.Join(few(t.odd), "; ")
	} else if m := t.Check.Mismatches; len(m) > 0 {
		bad[want{}] = "the recording differs from " + t.Check.Tool + ": " + strings.Join(few(m), "; ")
	}
	return bad, t.Check.checked() || slices.ContainsFunc(r.wants, func(w want) bool { return w.kind == "late" }), nil
}

// secret is written with a + in it, so that the source itself doesn't have it.
func (w want) secret() string { return strings.Replace(w.is, "+", "", 1) }

// lacks tells what is wrong with a recording.
func (t *Trace) lacks(w want) string {
	name := w.kind
	if w.name != "" {
		name = w.name
	}
	got := func(v any) string {
		if fmt.Sprint(v) == w.is {
			return ""
		}
		return fmt.Sprintf("want %s=%s, but it is %v", name, w.is, v)
	}
	one := func(all []string) string { // of the calls
		if w.is == "" && len(all) > 0 || slices.Contains(all, w.is) {
			return ""
		}
		return fmt.Sprintf("want %s, but the recording has %s", strings.TrimSuffix(name+"="+w.is, "="), strings.Join(append(few(slices.Compact(all)), "nothing else"), ", "))
	}
	switch w.kind { // of the whole recording
	case "test":
		return got(t.Test)
	case "late":
		if !slices.ContainsFunc(t.Check.Notes, func(n string) bool { return strings.Contains(n, "the time limit") }) || t.Test != "failed" {
			return "the recording doesn't say that the test was stopped"
		}
		return ""
	case "secret":
		x := *t
		x.Files = nil
		if b, err := json.Marshal(x); err != nil || bytes.Contains(b, []byte(w.secret())) {
			return fmt.Sprintf("the trace has the secret %v", err)
		}
		return ""
	case "rounds": // of each call, as a sum can hide that a round went to the wrong one
		var had []string
		for _, l := range t.Loops {
			if t.Fns[l.Fn].File == w.file && l.Line == w.line {
				for i, c := range t.Nodes {
					if c.Fn == l.Fn {
						had = append(had, strconv.Itoa(len(t.rounds(i, l, c.From, c.To+1))))
					}
				}
			}
		}
		if had == nil {
			return "the recording knows no loop that starts here"
		}
		if one := slices.Compact(slices.Clone(had)); len(one) == 1 {
			had = one
		}
		return got(strings.Join(had, ","))
	case "comes":
		name, want, _ := strings.Cut(w.is, ": ")
		if t.Flow == nil {
			return "the adapter gives no flow, so nothing tells where a value came from"
		}
		var all []string
		if err := tried(func() {
			o := t.origins()
			for i, n := range t.Nodes {
				if t.Fns[n.Fn].File == w.file {
					for _, s := range t.spots(i, name, w.line) {
						all = append(all, strings.Join(o.ends(o.ask(s)), ", "))
					}
				}
			}
		}); err != nil {
			return fmt.Sprintf("%s (%v)", originFailed, err)
		}
		if slices.Contains(all, want) {
			return ""
		}
		return fmt.Sprintf("want %s to come from %s, but it comes from %s", name, want, strings.Join(append(few(slices.Compact(all)), "nothing else"), "; "))
	case "value":
		var all []string
		for _, n := range t.Nodes {
			f := t.Fns[n.Fn]
			if f.File != w.file {
				continue
			}
			for _, v := range n.Vals {
				if k := slices.Index(v.N, w.name); k >= 0 && v.Line == w.line {
					all = append(all, tidy(v.V[k]))
				}
			}
			if k := slices.Index(f.Params, w.name); k >= 0 && k < len(n.In) && f.Line == w.line {
				all = append(all, tidy(n.In[k]))
			}
		}
		return one(all)
	}
	if slices.Contains([]string{"same", "other", "sets", "between"}, w.kind) {
		return t.lacksObject(w)
	}
	fn := t.fnAt(w)
	if fn < 0 {
		return "no function that the recording knows has this line"
	}
	if slices.Contains([]string{"yes", "no", "unknown", "each"}, w.kind) && !t.lines(w.file).code[w.line-1] {
		return "the line has no code of its own, so nothing tells whether it ran"
	}
	var all []string
	how := map[string]int{} // whether the line ran, by call
	refused := ""           // why nobody can ask for a round of it
	calls, recorded := 0, 0
	for _, r := range t.Rest {
		if r.Fn == fn {
			calls += r.N
		}
	}
	for i, n := range t.Nodes {
		for _, r := range n.Rest {
			if r.Fn == fn {
				calls += r.N
			}
		}
		if n.Fn != fn {
			continue
		}
		calls++
		recorded++
		switch w.kind {
		case "yes", "no", "unknown":
			how[t.status(i, w.line, n.From, n.To+1)]++
		case "each":
			for _, l := range t.Loops {
				if l.Fn != fn || w.line < l.Line || w.line > l.End {
					continue
				}
				hits := append(t.rounds(i, l, n.From, n.To+1), n.To+1)
				for k := range hits[1:] {
					how[t.status(i, w.line, hits[k], hits[k+1])]++
				}
			}
			if l := t.loopOf(i, w.line); l >= 0 { // a reader asks for a round of that one
				for k := range t.rounds(i, t.Loops[l], n.From, n.To+1) {
					if err := t.prove(&Ev{Call: i, Line: w.line, Round: k + 1, Check: "ran"}); err != nil {
						refused = cmp.Or(refused, err.Error())
					}
				}
			}
		case "makes":
			for _, m := range t.Nodes {
				if m.Up == i && m.Line == w.line {
					all = append(all, t.Fns[m.Fn].Name)
				}
			}
			for _, r := range n.Rest {
				if r.Line == w.line {
					all = append(all, t.Fns[r.Fn].Name)
				}
			}
		case "under":
			if n.Up < 0 {
				all = append(all, "a call from outside")
			} else if up := t.Fns[t.Nodes[n.Up].Fn].Name; up != w.is {
				all = append(all, up)
			}
		case "task":
			if n.Go {
				all = append(all, "")
			}
		case "left":
			if n.Panic == w.line {
				all = append(all, "")
			}
		case "waits":
			if slices.ContainsFunc(n.Waits, func(x [3]int) bool { return x[2] == w.line }) {
				all = append(all, "")
			}
		case "throws":
			if n.Panic > 0 {
				all = append(all, tidy(n.Threw))
			}
		case "returns":
			if n.Panic == 0 && !n.Open {
				all = append(all, tidy(strings.Join(n.Out, ", ")))
			}
		}
	}
	switch w.kind {
	case "calls":
		return got(calls)
	case "recorded":
		return got(recorded)
	case "yes", "no", "unknown", "each":
		if recorded == 0 {
			return "its function " + t.fname(t.Fns[fn]) + " was never called"
		}
		of := count(recorded, "call", "calls")
		ok := map[string]bool{"yes": how["yes"] > 0, "no": how["no"] == recorded, "unknown": how["unknown"] > 0 && how["yes"] == 0, "each": how["yes"] > 0 && len(how) == 1}[w.kind]
		if w.kind == "each" {
			of = count(how["yes"]+how["no"]+how["unknown"]+how["lit"], "round", "rounds")
		}
		if !ok {
			more := ""
			if how["unknown"] > 0 {
				more = fmt.Sprintf(", and may have in %d more", how["unknown"])
			}
			return fmt.Sprintf("want: %s, but the recording says that it ran in %d of %s%s", w.kind, how["yes"], of, more)
		}
		if refused != "" {
			return "want: each, but asked for a round: " + refused
		}
		return ""
	case "under":
		if recorded == 0 || len(all) > 0 {
			return fmt.Sprintf("want %d calls under %s, but these are elsewhere: %s", recorded, w.is, strings.Join(few(all), ", "))
		}
		return ""
	}
	return one(all)
}

// fnAt is the function that a comment is about: the one that starts in its line, for what is asked of a call, or the innermost around it.
func (t *Trace) fnAt(w want) int {
	starts := slices.Contains([]string{"calls", "recorded", "under", "task", "throws", "returns"}, w.kind)
	best := -1
	for i, f := range t.Fns {
		if f.File != w.file || w.line < f.Line || w.line > f.End {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		b := t.Fns[best]
		if own, was := f.Line == w.line, b.Line == w.line; own != was {
			if own == starts {
				best = i
			}
		} else if f.Line > b.Line || f.Line == b.Line && f.End <= b.End {
			best = i
		}
	}
	return best
}

// lacksObject tells what is wrong with what is known of objects.
func (t *Trace) lacksObject(w want) string {
	if t.Objects == nil {
		return "the recording doesn't tell objects apart: program.json has no objects"
	}
	in := func(call int) bool { f := t.Fns[t.Nodes[call].Fn]; return f.File == w.file && f.Line == w.line }
	var all []string
	switch w.kind {
	case "same", "other": // two parameters
		a, b, _ := strings.Cut(w.is, ",")
		for i := range t.Nodes {
			if !in(i) {
				continue
			}
			x, y := t.objectOf(i, "in", a), t.objectOf(i, "in", b)
			if x == "" || y == "" {
				return fmt.Sprintf("%s or %s has no object", a, b)
			}
			if (x == y) != (w.kind == "same") {
				return fmt.Sprintf("want %s=%s, but they are%s and%s", w.kind, w.is, strings.TrimPrefix(x, "    //"), strings.TrimPrefix(y, "    //"))
			}
			all = append(all, "")
		}
		if all == nil {
			return "no call of a function that starts here is recorded"
		}
		return ""
	}
	for _, o := range t.Objects.List {
		for _, e := range o.Entries {
			switch s := e.Field + "=" + tidy(e.New); {
			case w.kind == "sets" && e.Kind == "set" && e.Line == w.line && t.Fns[t.Nodes[e.Call].Fn].File == w.file, // by this line
				w.kind == "between" && e.Kind == "changed" && in(e.Call): // seen in a call of this function, and nobody knows what did it
				all = append(all, s)
			}
		}
	}
	if slices.Contains(all, w.is) {
		return ""
	}
	return fmt.Sprintf("want %s=%s, but the recording has %s", w.kind, w.is, strings.Join(append(few(slices.Compact(all)), "nothing else"), ", "))
}
