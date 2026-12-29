package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The contract between the core and the languages. ADAPTERS.md describes it.

const format = 1

// adapter runs one test of a language and leaves a recording in Request.Out.
type adapter interface {
	name() string
	detect(dir string) bool // whether dir has a build file of the language
	record(Request) error
}

var adapters = []adapter{golang{}, jvm{}}

type Request struct {
	Format int    `json:"format"`
	Dir    string `json:"dir"`
	Pkg    string `json:"pkg"`
	Run    string `json:"run"`
	Skip   string `json:"skip"`
	Redact string `json:"redact"`
	Out    string `json:"out"`

	Timeout int `json:"timeout"` // seconds, for each run of the test
}

func (r Request) limit() time.Duration {
	if r.Timeout <= 0 {
		return defaultLimit
	}
	return time.Duration(r.Timeout) * time.Second
}

// Program is what the code is.
type Program struct {
	Format  int                 `json:"format"`
	Module  string              `json:"module"`
	Command string              `json:"command"`
	Lang    Lang                `json:"lang"`
	Files   map[string]string   `json:"files"`
	Refs    map[string][][4]int `json:"refs"`
	Defs    []Def               `json:"defs"`
	Fns     []Fn                `json:"fns"`
	Segs    []Seg               `json:"segs"`
	Loops   []Loop              `json:"loops"`
	Notes   []string            `json:"notes,omitempty"`  // what else a reader should know, in sentences
	Silent  []int               `json:"silent,omitempty"` // segments that ran in calls that were left out
}
type Lang struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	PkgSep   string            `json:"pkgSep"`   // the short name of a package follows the last one
	Task     string            `json:"task"`     // what runs in parallel: goroutine, thread
	Panicked string            `json:"panicked"` // how a call failed: panicked, threw an exception
	Syntax   map[string]Syntax `json:"syntax"`   // by file extension
}
type Syntax struct {
	Keywords []string    `json:"keywords"`
	Line     []string    `json:"line,omitempty"`   // starts of a comment to the end of the line
	Block    [][2]string `json:"block,omitempty"`  // start and end of other comments
	Nested   bool        `json:"nested,omitempty"` // block comments nest
	Strings  []Quote     `json:"strings,omitempty"`
	Regex    bool        `json:"regex,omitempty"` // has literals such as /a+/
}
type Quote struct {
	Open   string      `json:"open"`
	Close  string      `json:"close"`
	Escape bool        `json:"escape,omitempty"` // a backslash escapes
	Lines  bool        `json:"lines,omitempty"`  // may span lines
	Char   bool        `json:"char,omitempty"`   // holds one character, so Rust's 'a isn't one
	Holes  [][2]string `json:"holes,omitempty"`  // code inside, as in "${", "}". Without an end it is one name
}

// Coverage is an independent count of what ran.
type Coverage struct {
	Tool   string  `json:"tool"`
	Counts bool    `json:"counts"` // false: hits only tells whether it ran
	Blocks []Block `json:"blocks"`
}
type Block struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col,omitempty"` // 0: the whole line
	Hits int    `json:"hits"`
}
type event struct {
	Q, G, ID, Tok int
	K, Via        string
	In, Out, N    []string
	CS            []string
	Of, By, Count int // of an o. By is -1 for the recorded call itself
	Threw         bool
}

// word is a value in events.ndjson: as it is, or the id of an earlier t event that has it.
type word struct {
	s  string
	id int
}

func (t *word) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &t.s)
	}
	return json.Unmarshal(b, &t.id)
}
func (t word) MarshalJSON() ([]byte, error) {
	if t.id > 0 {
		return strconv.AppendInt(nil, int64(t.id), 10), nil
	}
	return json.Marshal(t.s)
}

// texts are those of the t events, by id.
type texts map[int]string

func (m texts) of(a []word) ([]string, error) {
	if a == nil {
		return nil, nil
	}
	s := make([]string, len(a))
	for i, t := range a {
		s[i] = t.s
		if t.id != 0 {
			v, ok := m[t.id]
			if !ok {
				return nil, fmt.Errorf("there is no text %d before it", t.id)
			}
			s[i] = v
		}
	}
	return s, nil
}

func exists(dir string, names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool {
		s, err := os.Stat(filepath.Join(dir, n))
		return err == nil && !s.IsDir()
	})
}

// pick finds the adapter by name, or by the closest build file in dir or above it.
func pick(lang, dir string) (adapter, error) {
	for _, a := range adapters {
		if a.name() == lang {
			return a, nil
		}
	}
	if lang != "" {
		n := "codetrace-lang-" + lang
		if strings.ContainsAny(lang, `/\`) {
			return nil, fmt.Errorf("-lang takes a name, not a path")
		}
		p, err := exec.LookPath(n)
		if err != nil {
			return nil, fmt.Errorf("-lang %s: it isn't built in, and there is no %s in PATH", lang, n)
		}
		return external{lang, p}, nil
	}
	for d := dir; ; d = filepath.Dir(d) {
		for _, a := range adapters {
			if a.detect(d) {
				return a, nil
			}
		}
		if d == filepath.Dir(d) {
			return nil, fmt.Errorf("no build file of a known language in %s or above it. Name the language with -lang", dir)
		}
	}
}

// external is a program that gets the request as JSON on stdin.
type external struct{ lang, path string }

func (e external) name() string     { return e.lang }
func (external) detect(string) bool { return false }
func (e external) record(r Request) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	c := exec.Command(e.path)
	c.Dir, c.Stdin, c.Stdout, c.Stderr = r.Dir, strings.NewReader(string(b)), os.Stderr, os.Stderr
	if err := runLimited(c, 2*r.limit()+time.Minute, nil); err != nil { // it runs the test twice
		return fmt.Errorf("%s: %w", filepath.Base(e.path), err)
	}
	return nil
}

func writeJSON(dir, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), b, 0o600)
}

func readJSON(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// load reads a recording and checks that it holds together, so that nothing after it has to.
func load(dir string) (*Program, []event, *Coverage, error) {
	p := &Program{}
	if err := readJSON(dir, "program.json", p); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil, fmt.Errorf("it ended well, but left no program.json")
	} else if err != nil {
		return nil, nil, nil, err
	}
	// What is empty may be missing. The page wants all of it.
	p.Refs, p.Lang.Syntax = orEmpty(p.Refs), orEmpty(p.Lang.Syntax)
	p.Defs, p.Loops = append([]Def{}, p.Defs...), append([]Loop{}, p.Loops...)
	for i := range p.Fns {
		p.Fns[i].Params, p.Fns[i].Results = append([]string{}, p.Fns[i].Params...), append([]string{}, p.Fns[i].Results...)
	}
	if err := p.check(); err != nil {
		return nil, nil, nil, fmt.Errorf("program.json: %w", err)
	}
	es, err := events(filepath.Join(dir, "events.ndjson"), p)
	if err != nil {
		return nil, nil, nil, err
	}
	c := &Coverage{}
	if err := readJSON(dir, "coverage.json", c); errors.Is(err, fs.ErrNotExist) {
		return p, es, nil, nil
	} else if err != nil {
		return nil, nil, nil, err
	}
	if c.Tool == "" {
		return nil, nil, nil, fmt.Errorf("coverage.json: it doesn't name its tool")
	}
	for i, b := range c.Blocks {
		if n := p.lines(b.File); n > 0 && (b.Line < 1 || b.Line > n || b.Col < 0 || b.Hits < 0) {
			return nil, nil, nil, fmt.Errorf("coverage.json: blocks[%d]: %s has no line %d column %d with %d hits", i, b.File, b.Line, b.Col, b.Hits)
		}
	}
	return p, es, c, nil
}

// outcome is what the test itself said: passed, failed, or nothing if the adapter doesn't tell. A failed one may say why.
func outcome(dir string) (test, why string) {
	var o struct{ Test, Message string }
	if readJSON(dir, "outcome.json", &o) != nil || o.Test != "passed" && o.Test != "failed" {
		return "", ""
	}
	if o.Test == "failed" {
		why = cut(o.Message, 1000)
	}
	return o.Test, why
}

func orEmpty[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

func (p *Program) lines(file string) int {
	s, ok := p.Files[file]
	if !ok {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func (p *Program) check() error {
	if p.Format != format {
		return fmt.Errorf("format %d, this codetrace reads %d", p.Format, format)
	}
	l := p.Lang
	if l.ID == "" || l.Name == "" || l.PkgSep == "" || l.Task == "" || l.Panicked == "" {
		return fmt.Errorf("lang needs id, name, pkgSep, task and panicked")
	}
	if err := l.check(); err != nil {
		return err
	}
	for f := range p.Files {
		if !filepath.IsLocal(f) || strings.Contains(f, "\\") {
			return fmt.Errorf("files: %q isn't a path inside the module with forward slashes", f)
		}
	}
	for i, f := range p.Fns {
		if _, ok := p.Files[f.File]; !ok {
			return fmt.Errorf("fns[%d] %s: %q isn't in files", i, f.Name, f.File)
		}
	}
	for i, s := range p.Silent {
		if s < 0 || s >= len(p.Segs) {
			return fmt.Errorf("silent[%d]: there is no segs[%d]", i, s)
		}
	}
	return code{p.Files, p.Refs, p.Defs, p.Fns, p.Segs, p.Loops}.check()
}

// events reads what happened. What depends on the order of events is build's to check.
func events(path string, p *Program) (es []event, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("nothing was recorded: does -run match a test, and does it reach code in this module?")
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<28)
	last, known := 0, texts{}
	for n := 1; sc.Scan(); n++ {
		var x struct {
			Q, G, ID, Tok  int
			K, Via         string
			In, Out, N, CS []word
			Of, Count      int
			By             *int
			Threw          bool
		}
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			return nil, fmt.Errorf("events.ndjson:%d: %w", n, err)
		}
		e := event{Q: x.Q, G: x.G, ID: x.ID, Tok: x.Tok, K: x.K, Via: x.Via, Of: x.Of, By: -1, Count: x.Count, Threw: x.Threw}
		if x.By != nil {
			e.By = *x.By
		}
		bad := func(s string, a ...any) error {
			return fmt.Errorf("events.ndjson:%d: event %d (%s): "+s, append([]any{n, e.Q, e.K}, a...)...)
		}
		if e.Q <= last {
			return nil, bad("q must rise, the one before was %d", last)
		}
		last = e.Q
		var errs [4]error
		e.In, errs[0] = known.of(x.In)
		e.Out, errs[1] = known.of(x.Out)
		e.N, errs[2] = known.of(x.N)
		e.CS, errs[3] = known.of(x.CS)
		if err := errors.Join(errs[:]...); err != nil {
			return nil, bad("%v", err)
		}
		if e.K == "t" {
			if e.ID <= 0 || len(e.In) != 1 {
				return nil, bad("it needs an id above 0 and one text")
			}
			known[e.ID] = e.In[0]
			continue
		}
		switch e.K {
		case "e", "x", "p", "s", "r", "d":
			if e.ID < 0 || e.ID >= len(p.Fns) {
				return nil, bad("there is no fns[%d]", e.ID)
			}
			if k := len(p.Fns[e.ID].Params); len(e.In) > k {
				return nil, bad("%d values for the %d params of %s", len(e.In), k, p.Fns[e.ID].Name)
			}
			if e.Tok <= 0 && (e.K == "s" || e.K == "r" || e.K == "d") {
				return nil, bad("it needs a tok above 0")
			}
			if e.K == "p" && len(e.Out) > 1 {
				return nil, bad("out is the one thing that was thrown")
			}
		case "b":
			if e.ID < 0 || e.ID >= len(p.Segs) {
				return nil, bad("there is no segs[%d]", e.ID)
			}
		case "o":
			if e.ID < 0 || e.ID >= len(p.Fns) || e.By < -1 || e.By >= len(p.Fns) {
				return nil, bad("there is no fns[%d] or fns[%d]", e.ID, e.By)
			}
			if e.Count < 1 || e.Of < 0 || e.Of >= e.Q {
				return nil, bad("it needs a count above 0, and the q of an earlier e in of, or none")
			}
		case "c": // its line is checked with the call it is in
		case "v":
			if len(e.N) != len(e.In) {
				return nil, bad("%d names for %d values", len(e.N), len(e.In))
			}
		case "g":
			if e.Tok <= 0 {
				return nil, bad("it needs a tok above 0")
			}
		default:
			return nil, bad("unknown kind")
		}
		es = append(es, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("events.ndjson: %w", err)
	}
	if len(es) == 0 {
		return nil, errors.New("nothing was recorded: does -run match a test, and does it reach code in this module?")
	}
	return es, nil
}

// site finds the innermost of the call sites that is inside f.
func site(cs []string, f Fn) int {
	for _, c := range cs {
		i := strings.LastIndexByte(c, ':')
		if i < 0 {
			continue
		}
		if l, _ := strconv.Atoi(c[i+1:]); c[:i] == f.File && l >= f.Line && l <= f.End {
			return l
		}
	}
	return 0
}
