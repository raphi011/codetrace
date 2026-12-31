package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// failures records the project of an adapter as codetrace adapter test does.
func failures(t *testing.T, lang, dir string) (bad []string) {
	t.Helper()
	out, notes, err := conform(lang, dir, "")
	must(err)
	t.Log(notes)
	for _, o := range out {
		if o.wrong != nil {
			bad = append(bad, o.name)
			t.Logf("%s: %s", o.name, strings.Join(o.wrong, "\n"))
		}
	}
	return bad
}

func TestKit(t *testing.T) {
	if apart(t) {
		return
	}
	toy(t)
	for lang, dir := range map[string]string{"go": "testdata/kit", "toy": "testdata/toy/project"} {
		if bad := failures(t, lang, dir); bad != nil {
			t.Errorf("%s: %v", lang, bad)
		}
	}
}

// What only Go can get wrong. Comments have the truth here as well, but there is no scenario for all of it.
func TestKitGo(t *testing.T) {
	if apart(t) {
		return
	}
	out, _, err := conform("go", "testdata/kitgo", "")
	must(err)
	for _, o := range out {
		for _, s := range o.wrong {
			if !strings.HasPrefix(s, "no comment asks for ") {
				t.Errorf("%s: %s", o.name, s)
			}
		}
	}
}

// One record: that breaks doesn't keep the others from being judged, and what the adapter left can be kept.
func TestKitGoesOn(t *testing.T) {
	if apart(t) {
		return
	}
	d := t.TempDir()
	must(os.CopyFS(d, os.DirFS("testdata/kit")))
	b, err := os.ReadFile(filepath.Join(d, "kit.go"))
	must(err)
	must(os.WriteFile(filepath.Join(d, "kit.go"), []byte(strings.Replace(string(b), "-run ^TestKitExit$", "-run ^NoSuchTest$", 1)), 0o600))
	raw := filepath.Join(t.TempDir(), "raw")
	out, notes, err := conform("go", d, raw)
	must(err)
	for _, o := range out {
		if o.name == "process exit" {
			if len(o.wrong) == 0 || !strings.Contains(o.wrong[0], "record: -run ^NoSuchTest$") {
				t.Errorf("%v", o.wrong)
			}
		} else if o.wrong != nil {
			t.Errorf("%s: %v", o.name, o.wrong)
		}
	}
	if logs, _ := filepath.Glob(filepath.Join(raw, "*", "out", "events", "*")); len(logs) == 0 {
		t.Errorf("nothing was kept: %v", notes)
	}
}

func TestKitJVM(t *testing.T) {
	for name, tool := range map[string]string{"jvm-java": "mvn", "jvm-kotlin": "gradle"} {
		t.Run(name, func(t *testing.T) {
			if apartJVM(t, tool) {
				return
			}
			if bad := failures(t, "jvm", jvmProject(t, name, tool)); bad != nil {
				t.Error(bad)
			}
		})
	}
}

// tape is what an adapter left, to be played again with a mistake in it.
type tape struct {
	runs    [2]said
	program []byte
	logs    map[string]string
}

// broken plays recordings of an adapter. It makes one if there is none.
type broken struct {
	adapter
	tapes   map[string]*tape
	mistake func(*kitLog)
}
type play struct {
	*tape
	r       Request
	mistake func(*kitLog)
}

func (b broken) begin(r Request) (session, error) {
	k := r.Run
	if b.tapes[k] == nil {
		s, err := b.adapter.begin(r)
		if err != nil {
			return nil, err
		}
		x, events := &tape{logs: map[string]string{}}, filepath.Join(r.Out, "events")
		must(os.Mkdir(events, 0o700))
		for i := range x.runs {
			if x.runs[i], err = s.test(i == 1); err != nil {
				return nil, err
			}
		}
		p, _, err := s.finish(true)
		if err != nil {
			return nil, err
		}
		x.program, err = json.Marshal(p)
		must(err)
		logs, err := os.ReadDir(events)
		must(err)
		for _, f := range logs {
			s, err := os.ReadFile(filepath.Join(events, f.Name()))
			must(err)
			x.logs[f.Name()] = string(s)
		}
		must(os.RemoveAll(events))
		b.tapes[k] = x
	}
	return play{b.tapes[k], r, b.mistake}, nil
}

// It has no coverage: each mistake would differ from that, and the comments have to find it without.
func (p play) finish(bool) (*Program, *Coverage, error) {
	l := &kitLog{Program: &Program{}}
	err := json.Unmarshal(p.program, l.Program)
	if err == nil && p.mistake != nil {
		p.mistake(l)
	}
	return l.Program, nil, err
}

func (p play) test(record bool) (said, error) {
	l := &kitLog{said: p.runs[map[bool]int{true: 1}[record]], Program: &Program{}}
	if must(json.Unmarshal(p.program, l.Program)); !record {
		if p.mistake != nil {
			p.mistake(l)
		}
		return l.said, nil
	}
	for name, s := range p.logs {
		l.es = nil
		for _, x := range strings.Split(strings.TrimSpace(s), "\n") {
			e := map[string]any{}
			must(json.Unmarshal([]byte(x), &e))
			l.es = append(l.es, e)
		}
		if p.mistake != nil {
			p.mistake(l)
		}
		var b strings.Builder
		for _, e := range l.es {
			x, _ := json.Marshal(e)
			fmt.Fprintf(&b, "%s\n", x)
		}
		must(os.WriteFile(filepath.Join(p.r.Out, "events", name), []byte(b.String()), 0o600))
	}
	return l.said, nil
}

// kitLog is a recording to be broken.
type kitLog struct {
	*Program
	said said
	es   []map[string]any
}

func num(e map[string]any, k string) int { n, _ := e[k].(float64); return int(n) }

// find is the first event of a kind for which ok holds, or -1.
func (l *kitLog) find(k string, ok func(e map[string]any) bool) int {
	return slices.IndexFunc(l.es, func(e map[string]any) bool { return e["k"] == k && ok(e) })
}

// of is about a function.
func (l *kitLog) of(fn string) func(map[string]any) bool {
	return func(e map[string]any) bool { return l.Fns[num(e, "id")].Name == fn }
}

// at is about the segment that starts at the line with a text, or right before it.
func (l *kitLog) at(text string) func(map[string]any) bool {
	s := l.seg(text)
	return func(e map[string]any) bool { return num(e, "id") == s }
}

func (l *kitLog) line(text string) int {
	return 1 + slices.IndexFunc(strings.Split(l.Files["kit.go"], "\n"), func(s string) bool { return strings.Contains(s, text) })
}

func (l *kitLog) seg(text string) int {
	n, best := l.line(text), -1
	for i, s := range l.Segs {
		if s.A[0] <= n && s.B[0] >= n && (best < 0 || !before(s.A, l.Segs[best].A)) && l.Fns[s.Fn].Seg != i {
			best = i
		}
	}
	return best
}

func (l *kitLog) drop(i, n int) {
	if i >= 0 {
		l.es = slices.Delete(l.es, i, i+n)
	}
}

// loop is about the rounds of the loop at a line.
func (l *kitLog) loop(text string) func(map[string]any) bool {
	n := l.line(text)
	i := slices.IndexFunc(l.Loops, func(x Loop) bool { return x.Line == n })
	return func(e map[string]any) bool { return num(e, "id") == l.Loops[i].Seg }
}

// call drops the first call of a function that makes none itself.
func (l *kitLog) call(fn string) {
	if i := l.find("e", l.of(fn)); i >= 0 {
		l.drop(i, 1+slices.IndexFunc(l.es[i:], func(e map[string]any) bool { return e["k"] == "x" && l.of(fn)(e) }))
	}
}

// Each mistake that an adapter can make fails its scenario, and no other one.
func TestKitFindsMistakes(t *testing.T) {
	if apart(t) {
		return
	}
	toy(t)
	mistakes := map[string]func(*kitLog){
		"": nil,
		"early return": func(l *kitLog) { // the next segment is logged as well
			if i := l.find("b", l.at("return \"early\"")); i >= 0 {
				more := map[string]any{"q": l.es[i]["q"].(float64) + 0.5, "g": l.es[i]["g"], "k": "b", "id": l.seg("return \"late\"")}
				l.es = slices.Insert(l.es, i+1, more)
				for k, e := range l.es {
					if e["of"] == nil {
						e["was"] = e["q"]
					}
					e["q"] = k + 1
				}
				for _, e := range l.es { // what was counted names the event of its call
					if of := e["of"]; of != nil {
						e["of"] = slices.IndexFunc(l.es, func(x map[string]any) bool { return x["was"] == of }) + 1
					}
				}
			}
		},
		"branches":     func(l *kitLog) { l.drop(l.find("b", l.at("return \"two\"")), 1) },
		"loop rounds":  func(l *kitLog) { l.drop(l.find("b", l.loop("i < 9")), 1) },
		"nested loops": func(l *kitLog) { l.drop(l.find("b", l.loop("range i {")), 1) },
		"recursion": func(l *kitLog) {
			if i := l.find("x", l.of("down")); i >= 0 {
				for l.es[i]["k"] != "e" { // the innermost call
					l.drop(i, 1)
					i--
				}
				l.drop(i, 1)
			}
		},
		"closures": func(l *kitLog) { l.call("closures.func1") },
		"thrown": func(l *kitLog) {
			for _, e := range l.es {
				if e["k"] == "p" && l.of("broken")(e) {
					e["cs"] = []string{fmt.Sprintf("kit.go:%d", l.line("func broken()"))}
				}
			}
		},
		"caught": func(l *kitLog) { l.drop(l.find("b", l.at("how = \"caught\"")), 1) },
		"swallowed by a library": func(l *kitLog) {
			if i := l.find("p", l.of("loud.String")); i >= 0 {
				l.es[i]["k"] = "x"
			}
		},
		"cleanup": func(l *kitLog) { l.call("cleanup.func1") },
		"tasks": func(l *kitLog) {
			l.es = slices.DeleteFunc(l.es, func(e map[string]any) bool { return e["k"] == "g" })
			for _, e := range l.es {
				delete(e, "tok")
			}
		},
		"values": func(l *kitLog) {
			if i := l.find("v", func(e map[string]any) bool { return fmt.Sprint(e["n"]) == "[text]" }); i >= 0 {
				l.es[i]["in"] = []string{"\"ab\""}
			}
		},
		"objects": func(l *kitLog) { // the number of another one that is equal
			if i := l.find("e", l.of("apart")); i >= 0 {
				l.es[i]["in"].([]any)[1] = l.es[i]["in"].([]any)[0]
			}
		},
		"redaction": func(l *kitLog) { // the core hides it in the trace, but it was on the disk
			if i := l.find("x", l.of("token")); i >= 0 {
				l.es[i]["out"] = []string{"\"KIT-SECRET\""}
			}
		},
		"call limits": func(l *kitLog) {
			for _, e := range l.es {
				if e["k"] == "o" && l.of("tiny")(e) {
					e["count"] = num(e, "count") + 1
				}
			}
		},
		"names to redact": func(l *kitLog) {
			if i := l.find("v", func(e map[string]any) bool { return fmt.Sprint(e["n"]) == "[m]" }); i >= 0 {
				l.es[i]["in"] = []string{strings.Replace(fmt.Sprint(l.es[i]["in"].([]any)[0]), ": 6", ": ‹redacted›", 1)}
			}
		},
		"process exit": func(l *kitLog) {
			if l.find("e", l.of("exits")) >= 0 {
				l.es = slices.DeleteFunc(l.es, func(e map[string]any) bool { return e["k"] == "o" || e["k"] == "h" })
			}
		},
		"timeout": func(l *kitLog) { l.said.Late = false },
		"failed test": func(l *kitLog) {
			if !l.said.Late {
				l.said.Test = "passed"
			}
		},
		"origins": func(l *kitLog) { // the arguments of a call are the wrong way round
			for _, c := range l.Flow.Calls {
				if c.To >= 0 && l.Fns[c.To].Name == "less" {
					slices.Reverse(c.X)
				}
			}
		},
		"speed": func(l *kitLog) { // beyond what the test allows below
			if l.find("e", l.of("busy")) >= 0 {
				time.Sleep(1200 * time.Millisecond)
			}
		},
	}
	defer func(was []adapter) { adapters = was }(adapters)
	known()
	tapes := map[string]*tape{}
	for _, s := range scenarios {
		if mistakes[s.name] == nil && s.name != "async" && s.name != "loop in an expression" {
			t.Errorf("no mistake for %s", s.name)
		}
	}
	defer func(was time.Duration) { slack = was }(slack)
	usual := slack
	for name, m := range mistakes {
		if slack = usual; name == "speed" {
			slack = time.Second
		}
		adapters = []adapter{broken{golang{}, tapes, m}}
		if bad := failures(t, "go", "testdata/kit"); fmt.Sprint(bad) != "["+name+"]" {
			t.Errorf("a mistake in %q fails %v", name, bad)
		}
	}
	adapters = []adapter{broken{golang{}, tapes, func(l *kitLog) { // each call one line too low
		for _, e := range l.es {
			if cs, _ := e["cs"].([]any); e["k"] == "e" && len(cs) > 0 {
				f, n, _ := strings.Cut(cs[0].(string), ":")
				line, _ := strconv.Atoi(n)
				cs[0] = fmt.Sprintf("%s:%d", f, line+1)
			}
		}
	}}}
	if bad := failures(t, "go", "testdata/kit"); !slices.Contains(bad, "recursion") || !slices.Contains(bad, "closures") {
		t.Errorf("calls at the wrong line only fail %v", bad)
	}
	a, err := pick("toy", ".")
	must(err)
	adapters = []adapter{broken{a, map[string]*tape{}, func(l *kitLog) {
		for _, e := range l.es {
			if e["k"] == "s" {
				delete(e, "cs")
			}
		}
	}}}
	if bad := failures(t, "toy", "testdata/toy/project"); fmt.Sprint(bad) != "[async]" {
		t.Errorf("a mistake in async fails %v", bad)
	}
}
