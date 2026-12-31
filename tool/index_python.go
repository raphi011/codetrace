package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// What each test of a Python project reaches: pytest or unittest lists the tests, and each runs in a process of its own under the
// standard library's trace, as in a recording. python/codetrace_run/index.py does the part that needs Python.

const pythonGroup = "python" // all tests are in one: they share nothing that is built

// pythonStep writes the files that a step needs and gives its command.
func pythonStep(exe, work, step string, job map[string]any) (*exec.Cmd, error) {
	source, err := fs.Sub(pythonSource, "python")
	if err == nil && !exists(filepath.Join(work, "run"), "run.py") {
		err = os.CopyFS(filepath.Join(work, "run"), source)
	}
	job["index"], job["work"] = step, work
	if err == nil {
		err = writeJSON(work, step+".json", job)
	}
	c := exec.Command(exe, "-B", filepath.Join(work, "run", "run.py"), filepath.Join(work, step+".json"))
	c.Dir = job["dir"].(string)
	return c, err
}

func (python) survey(ix *Index) (*survey, error) {
	exe, err := interpreter(ix.home())
	if err != nil {
		return nil, err
	}
	files := []string{}
	for f := range ix.text {
		files = append(files, f)
	}
	slices.Sort(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no .py files in %s", ix.Dir)
	}
	work, err := scratch()
	if err != nil {
		return nil, err
	}
	defer wipe(work)
	before := map[string][]IndexFn{}
	for _, f := range ix.Fns {
		before[f.File] = append(before[f.File], f)
	}
	var said struct {
		Python   string
		Packages []string
		Files    map[string]struct {
			Fns         []IndexFn
			Shared, Why string
			Tests       []string
		}
	}
	ask := func(read []string) error {
		c, err := pythonStep(exe, work, "describe", map[string]any{"dir": ix.Dir, "read": read})
		if err != nil {
			return err
		}
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		if err := runLimited(c, 5*time.Minute, nil); err != nil {
			return fmt.Errorf("%s: %w\n%s", exe, err, ends(out.String()))
		}
		return readJSON(work, "described.json", &said)
	}
	same := func(f string) bool {
		was := ix.Files[f]
		return was.Shared != "" && was.Hash == hash([]byte(ix.text[f]))
	}
	if err := ask(slices.DeleteFunc(slices.Clone(files), same)); err != nil {
		return nil, err
	}
	if ix.Options.Tools != "" && ix.Options.Tools != said.Python { // it can split the code otherwise
		if err := ask(files); err != nil {
			return nil, err
		}
	}
	ix.Options.Tools = said.Python
	s := &survey{Tool: "Python's trace module", Module: filepath.Base(ix.Dir), Files: map[string]IndexFile{}, Groups: map[string]surveyGroup{}}
	all, listing := []string{}, []string{}
	for _, f := range files {
		x := ix.Files[f]
		fns := before[f]
		if n, ok := said.Files[f]; ok {
			x, fns = IndexFile{Hash: hash([]byte(ix.text[f])), Shared: n.Shared, Why: oneLine(n.Why), Tests: n.Tests}, n.Fns
			for i := range fns {
				fns[i].File = f
			}
		}
		s.Files[f] = x
		s.Fns = append(s.Fns, fns...)
		all = append(all, f+" "+x.Hash)
		listing = append(listing, f+" "+x.Shared+" "+strings.Join(x.Tests, " "))
	}
	var shared setup
	set := func(name, text string) { shared = append(shared, [2]string{name, text}) }
	set("the Python that runs", exe)
	set("the version of Python", said.Python)
	for _, p := range said.Packages {
		set("the installed packages", p)
	}
	for _, n := range append(slices.Clone(pyFiles), ".python-version", ".pytest.ini", "pytest.toml", ".pytest.toml") {
		for d := ix.Dir; ; d = filepath.Dir(d) { // pytest looks above, too
			set(n, d+"/"+n+" "+hashFile(filepath.Join(d, n)))
			if d == ix.repository() || d == filepath.Dir(d) {
				break
			}
		}
	}
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "PYTHON") || strings.HasPrefix(v, "PYTEST") {
			name, _, _ := strings.Cut(v, "=")
			set(name, v)
		}
	}
	left, err := ix.leftBy(ix.Options.Skip) // nobody looks at which test runs what there
	if err != nil {
		return nil, err
	}
	for _, f := range left {
		set("a file that is generated or that -skip leaves out", f+" "+hashFile(filepath.Join(ix.Dir, filepath.FromSlash(f))))
	}
	h := hash([]byte(strings.Join(shared.texts(), "\n")))
	s.Groups[pythonGroup] = surveyGroup{Shared: h, Both: [2]string{h, h}, Set: ix.setup(shared), All: hash([]byte(h + strings.Join(all, "\n"))), Listing: hash([]byte(h + strings.Join(listing, "\n")))}
	s.Gaps = ix.Gaps // the listing said it, and a survey can't know it
	return s, nil
}

type pythonProgram struct {
	ix   *Index
	o    measuring
	exe  string
	at   map[string][]int // functions by file, in their order there
	conv *exec.Cmd        // turns lines into pieces
	in   io.WriteCloser
	out  *bufio.Reader
	done chan error
	told bytes.Buffer
}

func (python) program(ix *Index, group string, o measuring) (program, error) {
	exe, err := interpreter(ix.home())
	if err != nil {
		return nil, err
	}
	p := &pythonProgram{ix: ix, o: o, exe: exe, at: map[string][]int{}, done: make(chan error, 1)}
	for i, f := range ix.Fns {
		p.at[f.File] = append(p.at[f.File], i)
	}
	if p.conv, err = pythonStep(exe, o.work, "convert", map[string]any{"dir": ix.Dir}); err != nil {
		return nil, err
	}
	p.conv.Stderr = &p.told
	if p.in, err = p.conv.StdinPipe(); err != nil {
		return nil, err
	}
	r, w := io.Pipe()
	p.conv.Stdout, p.out = w, bufio.NewReader(r)
	go func() {
		err := runChild(p.conv)
		w.CloseWithError(errors.Join(err, io.EOF))
		p.done <- err
	}()
	return p, nil
}

func (p *pythonProgram) close() {
	p.in.Close()
	<-p.done
}

// step runs a step, and reads what it counted.
func (p *pythonProgram) step(name, run string) (m measured, out string, err error) {
	for _, n := range []string{"hits.json", "reads.json", "starts.json", "count.said"} {
		if err := os.RemoveAll(filepath.Join(p.o.work, n)); err != nil {
			return m, "", err
		}
	}
	files := make([]string, 0, len(p.ix.text))
	for f := range p.ix.text {
		if p.ix.Files[f].Why == "" {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	c, err := pythonStep(p.exe, p.o.work, name, map[string]any{"mode": "count", "dir": p.ix.Dir, "home": p.ix.home(), "files": files, "pkg": "", "run": run, "redact": "", "calls": 0,
		"out": p.o.work, "pytest_too": usesPytest(p.ix.Dir), "top_dir": p.ix.repository()})
	if err != nil {
		return m, "", err
	}
	var b bytes.Buffer
	c.Stdout, c.Stderr = &b, &b
	from := time.Now()
	err = runLimited(c, p.o.timeout, nil)
	m.took, out = time.Since(from), strings.TrimSpace(b.String())
	if readJSON(p.o.work, "reads.json", &m.reads) != nil || !exists(p.o.work, "hits.json") {
		return m, out, err
	}
	var began []started
	if no := readJSON(p.o.work, "starts.json", &began); no != nil {
		return m, out, no
	}
	for _, s := range began {
		if name, known := p.ix.knownProgram(s.Path); !known || !runsNothing[name] {
			m.starts = append(m.starts, Start{What: s.Name})
		}
	}
	m.starts = oneEach(m.starts)
	if _, no := fmt.Fprintln(p.in, filepath.Join(p.o.work, "hits.json")); no != nil {
		return m, out, no
	}
	line, no := p.out.ReadBytes('\n')
	var x struct{ Ran, Maybe, Touch [][]any }
	if no == nil {
		no = json.Unmarshal(line, &x)
	}
	if no != nil {
		return m, out, fmt.Errorf("what ran can't be read: %w\n%s", no, ends(p.told.String()))
	}
	parts := func(l [][]any) (out []part) {
		var at [][2]int
		for _, x := range l {
			fn := p.at[x[0].(string)][int(x[1].(float64))]
			for _, k := range x[2:] {
				at = append(at, [2]int{fn, int(k.(float64))})
			}
		}
		return partsOf(p.ix, at)
	}
	m.told, m.ran, m.maybe = true, parts(x.Ran), parts(x.Maybe)
	for _, x := range x.Touch {
		m.touch = append(m.touch, p.at[x[0].(string)][int(x[1].(float64))])
	}
	return m, out, err
}

func (p *pythonProgram) start() (measured, []IndexTest, error) {
	m, out, err := p.step("list", "")
	if err != nil {
		return m, nil, fmt.Errorf("the tests can't be listed: %w\n%s", err, ends(out))
	}
	var said struct {
		Tests []struct {
			File, Name string
			Line       int
		}
		Gaps  []Gap
		Lacks string
	}
	if err := readJSON(p.o.work, "tests.json", &said); err != nil {
		return m, nil, err
	}
	if said.Lacks != "" {
		return m, nil, fmt.Errorf("%w: %s", errLacking, said.Lacks)
	}
	for _, x := range m.maybe { // the tests are counted from after this on, so it takes nothing from them
		m.touch = append(m.touch, x[0])
	}
	m.maybe, m.gaps = nil, said.Gaps
	for i := range m.gaps {
		g := &m.gaps[i]
		calmAll(oneLine, &g.What, &g.Why)
		g.Why = cut(g.Why, 300)
	}
	var tests []IndexTest
	for _, t := range said.Tests {
		id := t.File + "::" + t.Name
		tests = append(tests, IndexTest{ID: id, Name: id, File: t.File, Line: t.Line, Group: pythonGroup})
	}
	return m, tests, nil
}

func (p *pythonProgram) run(t IndexTest) (measured, error) {
	m, out, err := p.step("count", t.Name)
	var how struct {
		Ran             int
		Failed, Ended   bool
		Message         string
		Skipped         string
		Dropped         bool
		Main, Framework string
	}
	no := readJSON(p.o.work, "count.said", &how)
	switch {
	case errors.As(err, new(overdue)):
		m.told, m.result, m.why = false, "failed", "it was stopped after "+brisk(p.o.timeout)+", the time limit"
	case no != nil:
		m.told, m.why = false, "it didn't run: "+cut(ends(out), 1000)
	case !how.Ended:
		m.told, m.result, m.why = false, "failed", "it left no coverage, as it ended its process itself"
	case how.Failed:
		m.result, m.why = "failed", cut(how.Message, 1000)
	case how.Ran == 0 && how.Skipped != "":
		m.result, m.why = "skipped", cut(how.Skipped, 300)
	case err != nil:
		m.told, m.why = false, cut(ends(out), 1000)
	default:
		m.result = "passed"
	}
	if m.told && (how.Dropped || how.Main != "") {
		m.told, m.why = false, "Python's trace module didn't see all of it"
	}
	if !m.told {
		m.ran, m.maybe, m.touch = nil, nil, nil
	}
	return m, nil
}
