package main

import (
	"bufio"
	"bytes"
	"cmp"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed csharp/codetrace.rt.dll
var csharpRt []byte

//go:embed csharp/codetrace.weave.dll
var csharpWeave []byte

// csharp records C# by adding calls to the source while it is compiled. codetrace.weave stands in
// for the compiler and hands the changed files to the real one. The test runs from a build of its
// own, next to links to the project, so the project's bin and obj stay as they are.
type csharp struct{}

var csharpLanguage = Language{Lang: Lang{ID: "csharp", Name: "C#", PkgSep: ".", Task: "thread or task", Panicked: "threw an exception", Nothing: []string{"null"}, Syntax: map[string]Syntax{
	"cs": {
		Keywords: strings.Fields("abstract as async await base bool break byte case catch char checked class const continue decimal default delegate do double dynamic else enum event explicit extern false finally fixed float for foreach goto if implicit in init int interface internal is lock long nameof namespace new nint not nuint null object operator out override params partial private protected public readonly record ref required return sbyte scoped sealed short sizeof stackalloc static string struct switch this throw true try typeof uint ulong unchecked unsafe ushort using var virtual void volatile when where while with yield"),
		Line:     []string{"//", "#region", "#endregion"},
		Block:    [][2]string{{"/*", "*/"}},
		Strings: []Quote{
			{Open: "$$\"\"\"", Close: "\"\"\"", Lines: true, Holes: [][2]string{{"{{", "}}"}}},
			{Open: "$\"\"\"", Close: "\"\"\"", Lines: true, Holes: [][2]string{{"{", "}"}}},
			{Open: "\"\"\"", Close: "\"\"\"", Lines: true},
			{Open: "$@\"", Close: "\"", Lines: true, Holes: [][2]string{{"{", "}"}}},
			{Open: "@$\"", Close: "\"", Lines: true, Holes: [][2]string{{"{", "}"}}},
			{Open: "@\"", Close: "\"", Lines: true},
			{Open: "$\"", Close: "\"", Escape: true, Holes: [][2]string{{"{", "}"}}},
			{Open: "\"", Close: "\"", Escape: true},
			{Open: "'", Close: "'", Escape: true, Char: true},
		},
	},
}},
	Detect:    []string{"*.csproj", "*.sln", "*.slnx", "global.json", "Directory.Build.props"},
	Made:      []Made{{Name: "bin", Beside: []string{"*.*proj"}}, {Name: "obj", Beside: []string{"*.*proj"}}, {Name: "artifacts", Beside: []string{"Directory.Build.props"}}},
	Generated: `(?i)\A\x{FEFF}?\s*(?://|/\*).*<auto-?generated`,
	MadeFiles: []string{`[^/]*\.g(\.i)?\.cs`},
	BuildFiles: []string{ // MSBuild, NuGet, the compiler and the test runners read these on their own
		"[^/]*\\.(cs|fs|vb|sh|n|native|sql)?proj|[^/]*\\.(slnx?|slnf|props|targets|tasks|overridetasks|projitems|user|rsp|editorconfig|globalconfig|ruleset|runsettings|testsettings|snk|pubxml|nuspec)",
		"global\\.json|nuget\\.config|packages\\.config|packages(\\.[^/]*)?\\.lock\\.json|project\\.assets\\.json|dotnet\\.config|\\.config/.*|dotnet-tools\\.json",
		"([^/]*\\.)?(xunit\\.runner|testconfig|launchsettings|runtimeconfig(\\.template)?)\\.json",
	},
	TestFiles: []string{"[^/]*(Tests?|Specs?)/.*|[^/]*[._-](tests?|specs?)/.*", "[^/]*(Test|Tests|Spec)\\.cs"},

	toldEnv: []string{"DOTNET_\\w+|NUGET_\\w+|MSBUILD\\w*|CODETRACE_NUGET"},
	settings: func(dir string) map[string]string {
		c := exec.Command("dotnet", "--version")
		c.Dir = dir
		b, _ := c.Output()
		return map[string]string{"dotnet": strings.TrimSpace(string(b))}
	},
}

func (csharp) name() string                { return csharpLanguage.ID }
func (csharp) language() (Language, error) { return csharpLanguage, nil }

// csharpSession is one recording. The files in Request.Work are the assemblies, their options, and what both runs wrote.
type csharpSession struct {
	*dotnet
	r       Request
	opts    string
	tool    string // Coverlet, if it is there
	cov     []csharpHit
	skipped []string
	failed  bool
}

func (csharp) begin(r Request) (session, error) {
	s := &csharpSession{r: r}
	raw := filepath.Join(r.Work, "raw")
	s.opts = fmt.Sprintf("dir=%s\nout=%s\nredact=%s\ncalls=%d\nobjects=%d\n", r.Dir, raw, r.Redact, r.Calls, r.Objects)
	for _, f := range r.Files {
		b, err := os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(b) {
			s.skipped = append(s.skipped, f+", which isn't in UTF-8")
			continue
		}
		s.opts += "file=" + f + "\n"
	}
	if len(r.Files) == len(s.skipped) {
		return nil, fmt.Errorf("no .cs files in %s", r.Dir)
	}
	if err := errors.Join(os.Mkdir(raw, 0o700), os.WriteFile(filepath.Join(r.Work, "options"), []byte(s.opts), 0o600), os.WriteFile(filepath.Join(r.Work, "codetrace.rt.dll"), csharpRt, 0o600),
		os.WriteFile(filepath.Join(r.Work, "codetrace.weave.dll"), csharpWeave, 0o600), os.WriteFile(filepath.Join(r.Work, "codetrace.weave.runtimeconfig.json"), []byte(weaveConfig), 0o600)); err != nil {
		return nil, err
	}
	var err error
	if s.dotnet, err = newDotnet(r); err != nil {
		return nil, err
	}
	s.options, s.raw = filepath.Join(r.Work, "options"), raw
	if s.tool, err = coverlet(r.Work); err != nil {
		fmt.Fprintf(os.Stderr, "note: the recording won't be checked against Coverlet: %v\n", err)
	}
	return s, nil
}

func (s *csharpSession) test(record bool) (x said, err error) {
	defer func() {
		if err != nil && !errors.As(err, new(overdue)) {
			s.unlock()
		}
		s.failed = s.failed || x.Test == "failed"
	}()
	if record {
		for _, t := range s.pick {
			s.opts += "test=" + t.class + "\t" + t.method + "\n"
		}
		if err := os.WriteFile(s.options, []byte(s.opts), 0o600); err != nil {
			return x, err
		}
	}
	if err := s.build(record); err != nil {
		return x, err
	}
	if !record && s.tool != "" {
		s.cov, x, err = s.covered(s.tool)
		return x, err
	} else if !record {
		return s.run("plain", nil)
	}
	x, err = s.run("woven", nil, "CODETRACE_CSHARP="+s.options)
	if errors.As(err, new(overdue)) {
		if logs, _ := filepath.Glob(filepath.Join(s.raw, "*.events")); logs == nil {
			return x, fmt.Errorf("the test reached no code of this module in time: %s", err)
		}
	}
	return x, err
}

func (s *csharpSession) finish(check bool) (*Program, *Coverage, error) {
	defer s.unlock()
	j := &csharpLog{p: &Program{Starts: true, Whole: true, Objects: true, Module: filepath.Base(s.r.Dir), Command: s.shown(), Files: map[string]string{}, Refs: map[string][][4]int{}}, fns: map[int]int{}, segs: map[int]int{}, points: map[csharpPoint]int{}}
	for _, f := range s.r.Files {
		j.p.Files[f] = ""
	}
	if err := errors.Join(j.program(s.raw, s.skipped), j.join(s.raw, filepath.Join(s.r.Out, "events"))); err != nil {
		return nil, nil, err
	}
	if j.broken && s.failed && check { // Coverlet lost its counts, too
		check = false
		j.note("The process of the test broke off, so the recording isn't checked against Coverlet.")
	}
	if !check || s.cov == nil {
		return j.p, nil, nil
	}
	return j.p, j.coverage(s.cov, s.r.Dir), nil
}

const weaveConfig = `{"runtimeOptions": {"tfm": "net8.0", "rollForward": "LatestMajor", "framework": {"name": "Microsoft.NETCore.App", "version": "8.0.0"}}}`

// walkProjects calls f for the files below dir, but not for those that builds make.
func walkProjects(dir string, f func(p, rel string) error) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := d.Name()
		if d.IsDir() {
			if p != dir && (n[0] == '.' || n == "node_modules" || n == "artifacts" && exists(filepath.Dir(p), "Directory.Build.props") || (n == "bin" || n == "obj") && len(projectsIn(filepath.Dir(p))) > 0) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		return f(p, filepath.ToSlash(rel))
	})
}

func projectsIn(dir string) (out []string) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		if x := filepath.Ext(e.Name()); !e.IsDir() && (x == ".csproj" || x == ".fsproj" || x == ".vbproj") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return
}

// ---- what the compiler and the recorder wrote

type csharpItem struct {
	K, Kind, Name, Pkg, File, Of, Sig, URL string
	ID, Line, Body, End                    int
	Recv, Lit                              bool
	Params, Results                        []string
	Segs                                   []struct {
		ID    int
		A, B  [2]int
		Under *int
	}
	Loops  [][4]int
	Points [][3]int // line, column, and the column in characters as the compiler counts
	At     [3]int
	Lines  []int
}
type csharpEvent struct {
	jvmEvent
	Line int `json:"line,omitempty"` // where in the caller, or in the call itself for x, p and s
	Col  int `json:"col,omitempty"`
	Last int `json:"last,omitempty"`
	Up   int `json:"up,omitempty"`   // the caller
	Root int `json:"root,omitempty"` // the call from outside of the test that it is part of, 0 for that one itself
	Cell int `json:"cell,omitempty"` // where the count of an o is
}
type csharpOut struct {
	jvmEvent
	Col  int `json:"col,omitempty"`
	Last int `json:"last,omitempty"`
}

type csharpLog struct {
	p         *Program
	fns, segs map[int]int
	points    map[csharpPoint]int // the column in bytes, by the one in characters
	broken    bool                // a process ended in the middle
}

func (j *csharpLog) note(s string) {
	if !slices.Contains(j.p.Notes, s) {
		j.p.Notes = append(j.p.Notes, s)
	}
}

// program reads what the compiler knew of the code, project by project. The same file can be in several.
func (j *csharpLog) program(raw string, skipped []string) error {
	paths, err := filepath.Glob(filepath.Join(raw, "*.program"))
	if err != nil {
		return err
	}
	p, known, refs := j.p, map[string]int{}, map[string]map[[2]int]bool{}
	for _, f := range paths {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		defs := map[int]int{}
		for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			var x csharpItem
			if err := json.Unmarshal(l, &x); err != nil {
				return fmt.Errorf("%s: %w", filepath.Base(f), err)
			}
			switch x.K {
			case "fn":
				key := fmt.Sprint(x.File, x.Line, x.Name, x.Loops == nil)
				for _, s := range x.Segs {
					key += fmt.Sprint(s.A, s.B)
				}
				for _, q := range x.Points {
					j.points[csharpPoint{x.File, q[0], q[2]}] = q[1]
				}
				i, ok := known[key]
				if !ok {
					i = len(p.Fns)
					known[key] = i
					p.Fns = append(p.Fns, Fn{Name: x.Name, Pkg: x.Pkg, File: x.File, Line: x.Line, Body: x.Body, End: x.End, Params: x.Params, Results: x.Results, Seg: len(p.Segs), Recv: x.Recv, Lit: x.Lit, Of: x.Of})
					at := map[int]int{}
					for k, s := range x.Segs {
						at[s.ID] = len(p.Segs) + k
					}
					for _, s := range x.Segs {
						g := Seg{Fn: i, A: s.A, B: s.B}
						if s.Under != nil {
							u := at[*s.Under]
							g.Under = &u
						}
						p.Segs = append(p.Segs, g)
					}
				}
				j.fns[x.ID] = i
				for k, s := range x.Segs {
					j.segs[s.ID] = p.Fns[i].Seg + k
				}
				if !ok {
					for _, l := range x.Loops {
						p.Loops = append(p.Loops, Loop{Fn: i, Line: l[0], Body: l[1], End: l[2], Seg: j.segs[l[3]]})
					}
				}
			case "def":
				defs[x.ID] = len(p.Defs)
				p.Defs = append(p.Defs, Def{Kind: x.Kind, Name: x.Name, Sig: x.Sig, File: x.File, Line: x.Line, URL: x.URL})
			case "ref":
				at := [2]int{x.At[0], x.At[1]}
				if refs[x.File] == nil {
					refs[x.File] = map[[2]int]bool{}
				}
				if !refs[x.File][at] {
					refs[x.File][at] = true
					p.Refs[x.File] = append(p.Refs[x.File], [4]int{x.At[0], x.At[1], x.At[2], defs[x.ID]})
				}
			case "skipped":
				if !slices.Contains(skipped, x.Name) {
					skipped = append(skipped, x.Name)
				}
			}
		}
	}
	for _, s := range few(skipped) {
		j.note("This isn't recorded: " + s + ".")
	}
	return nil
}

// join writes the logs of all processes as the core reads them.
func (j *csharpLog) join(raw, out string) error {
	logs, err := filepath.Glob(filepath.Join(raw, "*.events"))
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		return errors.New("nothing was recorded: the test reached no code of this module")
	}
	for _, l := range logs {
		base := strings.TrimSuffix(l, ".events")
		if end, err := os.ReadFile(base + ".end"); err != nil {
			j.broken = true
			j.note("A process of the test ended abruptly, so the end of what it did is missing.")
		} else if string(end) == "short" {
			j.note("The test handled so much that later values were cut to a few words.")
		}
		if err := j.log(base, filepath.Join(out, filepath.Base(base)+".ndjson")); err != nil {
			return err
		}
	}
	if faults, err := os.ReadFile(filepath.Join(raw, "faults")); err == nil {
		s, _, _ := strings.Cut(string(faults), "\n")
		j.note("The recorder had a problem of its own, so something may be missing: " + s)
	}
	return nil
}

// cells are the counts that the recorder keeps in a file.
func cells(path string) (map[int]int, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[int]int{}, nil
	}
	m := map[int]int{}
	for i := 0; i+4 <= len(b); i += 4 {
		if n := int(binary.NativeEndian.Uint32(b[i:])); n > 0 {
			m[i/4] = n
		}
	}
	return m, err
}

// lines calls f for each line of a log. The last one of a process that broke off may be cut.
func (j *csharpLog) lines(r io.ReadSeeker, f func(*csharpEvent) error) error {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return err
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<28)
	for sc.Scan() {
		var e csharpEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			if j.broken {
				return nil
			}
			return err
		}
		if err := f(&e); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (j *csharpLog) log(base, to string) error {
	r, err := os.Open(base + ".events")
	if err != nil {
		return err
	}
	defer r.Close()
	if i, err := r.Stat(); err != nil || i.Size() >= logLimit {
		return errors.Join(err, j.p.tooMuch(r, j.fns))
	}
	segs, err1 := cells(base + ".segs")
	loose, err2 := cells(base + ".loose")
	rest, err3 := cells(base + ".rest")
	// A constructor starts with the one of its base, before anyone sees its arguments. They come in an "a" later.
	late, long, over := map[int][]word{}, map[int]string{}, map[int]bool{}
	if err := errors.Join(err1, err2, err3, j.lines(r, func(e *csharpEvent) error {
		switch e.K {
		case "t":
			long[e.ID] = e.In[0].s
		case "over":
			over[e.ID] = true
		case "a":
			for i, w := range e.In {
				if w.id > 0 {
					e.In[i] = word{s: long[w.id]}
				}
			}
			late[e.Of] = e.In
		}
		return nil
	})); err != nil {
		return err
	}
	if len(over) > 0 {
		j.note("Code that ran apart from the test did very much, such as what makes the cases of other tests. Most of that isn't recorded.")
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	last := 0
	entered := map[int]int{}  // functions by the q of their call
	counted := map[int]bool{} // functions with calls that aren't recorded
	if err := j.lines(r, func(e *csharpEvent) error {
		if e.K == "a" || e.K == "over" {
			return nil
		}
		last = e.Q
		switch e.K {
		case "o":
			if e.Count = rest[e.Cell]; e.Count == 0 {
				return nil
			}
		}
		if over[e.Root] || e.K == "e" && over[e.Q] {
			switch e.K {
			case "e":
				loose[e.ID]++
			case "o":
				loose[e.ID] += e.Count
			case "b":
				segs[e.ID]++
			}
			return nil
		}
		if in, ok := late[e.Q]; ok && e.K == "e" {
			e.In = in
		}
		if e.K == "e" && len(e.In) == 0 { // it threw before anyone saw them
			for range j.p.Fns[j.fns[e.ID]].Params {
				e.In = append(e.In, word{s: "…"})
			}
		}
		in := -1 // the function that the line is in
		switch e.K {
		case "b":
			e.ID = j.segs[e.ID]
		case "e":
			e.ID, in = j.fns[e.ID], j.fns[e.Up]
			entered[e.Q] = e.ID
		case "x", "p", "s", "r", "d":
			e.ID = j.fns[e.ID]
			in = e.ID
		case "o":
			e.ID = j.fns[e.ID]
			counted[e.ID] = true
			if e.Of > 0 {
				in = entered[e.Of]
			}
			if e.By != nil {
				*e.By = j.fns[*e.By]
			}
		}
		if e.Line > 0 && in >= 0 {
			e.CS = []word{{s: j.p.Fns[in].File + ":" + strconv.Itoa(e.Line)}}
		}
		return enc.Encode(csharpOut{e.jvmEvent, e.Col, e.Last})
	}); err != nil {
		return err
	}
	put := func(e jvmEvent) {
		last++
		e.Q = last
		err = errors.Join(err, enc.Encode(e))
	}
	for _, i := range slices.Sorted(maps.Keys(loose)) {
		counted[j.fns[i]] = true
		put(jvmEvent{K: "o", ID: j.fns[i], Count: loose[i]})
	}
	for _, i := range slices.Sorted(maps.Keys(counted)) {
		put(jvmEvent{K: "h", ID: j.p.Fns[i].Seg})
	}
	for _, i := range slices.Sorted(maps.Keys(segs)) {
		put(jvmEvent{K: "h", ID: j.segs[i], Count: segs[i]})
	}
	return errors.Join(err, w.Flush())
}

// coverage is what Coverlet counted, at the places that a reader would call a statement.
func (j *csharpLog) coverage(cov []csharpHit, dir string) *Coverage {
	hits := map[csharpPoint]int{}
	for _, h := range cov {
		rel, err := filepath.Rel(dir, h.file)
		if err != nil {
			continue
		}
		at := csharpPoint{path.Clean(filepath.ToSlash(rel)), h.line, h.col}
		if col, ok := j.points[at]; ok {
			at.col = col
			hits[at] += h.hits
		}
	}
	c := &Coverage{Tool: "Coverlet", Blocks: []Block{}}
	for p, n := range hits {
		c.Blocks = append(c.Blocks, Block{File: p.file, Line: p.line, Cols: []int{p.col}, Hits: n, Counts: true})
	}
	slices.SortFunc(c.Blocks, func(a, b Block) int {
		return cmp.Or(strings.Compare(a.File, b.File), a.Line-b.Line, a.Cols[0]-b.Cols[0])
	})
	return c
}
