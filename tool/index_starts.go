package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The programs that tests start. Nobody sees what they do, so all that can be said is whose functions they could run.

// Start is such a program.
type Start struct {
	What string   `json:"what"`           // itself is a copy of the test program
	Pkgs []string `json:"pkgs,omitempty"` // it can only run functions of these packages, and starts nothing in turn. With none it can run all
}

// itself is how a Start names a copy of the test program.
const itself = "itself"

// started is one as it was seen when it began.
type started struct {
	Path string // whole, or empty if nobody knows where it is
	Name string // as the test gave it
	Dir  string // that it began in
	Args []string
	Env  []string // of what it was given, the variables that decide what go builds
}

// oneEach puts together those with one name.
func oneEach(l []Start) (out []Start) {
	for _, s := range l {
		i := slices.IndexFunc(out, func(o Start) bool { return o.What == s.What })
		switch {
		case i < 0:
			out = append(out, Start{s.What, slices.Clone(s.Pkgs)})
		case s.Pkgs == nil || out[i].Pkgs == nil:
			out[i].Pkgs = nil
		default:
			out[i].Pkgs = slices.Compact(slices.Sorted(slices.Values(slices.Concat(out[i].Pkgs, s.Pkgs))))
		}
	}
	slices.SortFunc(out, func(a, b Start) int { return strings.Compare(a.What, b.What) })
	return out
}

func (s Start) same(o Start) bool {
	return s.What == o.What && (s.Pkgs == nil) == (o.Pkgs == nil) && slices.Equal(s.Pkgs, o.Pkgs)
}

func whats(l []Start) string {
	var names []string
	for _, s := range l {
		names = append(names, s.What)
	}
	return oneLine(listed(names))
}

// runsNothing are programs that tests often start and that don't run code of the project.
var runsNothing = map[string]bool{}

func init() {
	for _, n := range strings.Fields("arp cat cc chmod chown clang cp date df diff du echo false file gcc git grep gzip head hostname id ifconfig ip kill ldconfig ln ls lsof mkdir mv openssl printf ps pwd rm sed sleep sort ssh-keygen stat stty sysctl tail tar test touch tr true tty uname uniq unzip wc which whoami zip") {
		runsNothing[n] = true
	}
}

// known tells whether a program is what its name says: it is still there, and it isn't one of the repository or of a temporary folder,
// where the project can have put anything.
func (ix *Index) knownProgram(path string) (name string, ok bool) {
	if path == "" {
		return "", false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	for _, d := range []string{ix.repository(), ix.Dir, ix.home(), os.TempDir(), "/tmp", "/var/tmp", "/dev/shm"} {
		if r, err := filepath.EvalSymlinks(d); err == nil && r != filepath.Dir(r) && (inside(r, real) || inside(r, path)) || inside(d, path) {
			return "", false
		}
	}
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe"), true
}

// ---- Go

//go:embed syscall.go.txt
var goStarts []byte

// goTimers is added to Go's package time. A timer with a function has no goroutine until its time comes, so nothing else shows it.
const goTimers = "package time\n\nimport \"sync/atomic\"\n\nvar CodetraceTimers atomic.Bool\n"

var goStarting = regexp.MustCompile(`(?m)^func (ForkExec|StartProcess|Exec)\(argv0 string, argv \[\]string, (\w+) [^\n]*\{$`)

// goOverlay writes what stands in for files of Go in the test programs, and gives the option for it. That can only be one, so files that
// the user replaces are in it, too.
func goOverlay(goroot, goflags, dir, work string) (string, error) {
	files := map[string]string{}
	if user := userOverlay(goflags); user != "" {
		more, err := overlaid(user, dir)
		if err != nil {
			return "", err
		}
		files = more
	}
	std := func(name string) string {
		return filepath.Join(append([]string{goroot, "src"}, strings.Split(name, "/")...)...)
	}
	put := func(name string, b []byte) error {
		to := filepath.Join(work, "go-"+strings.ReplaceAll(name, "/", "-"))
		if files[std(name)] != "" {
			return fmt.Errorf("the overlay of the user replaces %s", name)
		}
		files[std(name)] = to
		return os.WriteFile(to, b, 0o600)
	}
	name, want := "syscall/exec_unix.go", 3
	if runtime.GOOS == "windows" {
		name, want = "syscall/exec_windows.go", 2
	}
	b, err := os.ReadFile(std(name))
	if err != nil {
		return "", err
	}
	n := 0
	b = goStarting.ReplaceAllFunc(b, func(l []byte) []byte {
		n++
		m := goStarting.FindSubmatch(l)
		v := string(m[2])
		with := `"", ` + v
		if string(m[1]) != "Exec" {
			with = "codetraceDir(" + v + "), codetraceEnv(" + v + ")"
		}
		return fmt.Appendf(slices.Clone(l), " codetraceStarted(argv0, argv, %s);", with) // on its line, so that the others keep their numbers
	})
	if n != want {
		return "", errors.New("Go starts programs in another way than codetrace knows")
	}
	timers, err := os.ReadFile(std("time/sleep.go"))
	if err != nil {
		return "", err
	}
	const timer = "\nfunc AfterFunc(d Duration, f func()) *Timer {"
	if bytes.Count(timers, []byte(timer)) != 1 {
		return "", errors.New("Go sets timers in another way than codetrace knows")
	}
	timers = bytes.Replace(timers, []byte(timer), []byte(timer+" CodetraceTimers.Store(true);"), 1)
	if err := errors.Join(put("internal/testlog/log.go", goLog), put(name, b), put("time/sleep.go", timers), put("time/zcodetrace.go", []byte(goTimers)), put("syscall/zcodetrace.go", goStarts), writeJSON(work, "overlay.json", map[string]any{"Replace": files})); err != nil {
		return "", err
	}
	return "-overlay=" + filepath.Join(work, "overlay.json"), nil
}

var overlayFlag = regexp.MustCompile(`(?:^|\s)['"]?--?overlay=([^\s'"]+)`)

func userOverlay(goflags string) string {
	if m := overlayFlag.FindStringSubmatch(goflags); m != nil {
		return m[1]
	}
	return ""
}

// overlaid reads an overlay. Its paths are from the folder that go runs in.
func overlaid(file, dir string) (map[string]string, error) {
	var x struct{ Replace map[string]string }
	whole := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	b, err := os.ReadFile(whole(file))
	if err == nil {
		err = json.Unmarshal(b, &x)
	}
	out := map[string]string{}
	for k, v := range x.Replace {
		out[whole(k)] = whole(v)
	}
	return out, err
}

// goStarted reads what syscall.go.txt wrote.
func goStarted(text string) (out []started) {
	l := strings.Split(text, "\x00")
	for len(l) > 1 {
		n, err := strconv.Atoi(l[0])
		if err != nil || n < 4 || n >= len(l) {
			break
		}
		at, dir, name := l[1], l[2], l[3]
		s := started{Name: name, Args: l[5 : n+1], Dir: at, Env: strings.Split(strings.TrimSuffix(l[4], "\n"), "\n")}
		if dir != "" {
			if s.Dir = dir; !filepath.IsAbs(dir) {
				s.Dir = filepath.Join(at, dir)
			}
		}
		if s.Path = filepath.Clean(name); !filepath.IsAbs(name) {
			s.Path = filepath.Join(s.Dir, name)
		}
		out, l = append(out, s), l[n+1:]
	}
	return out
}

// starts says whose functions the programs can run that a test started.
func (p *goProgram) starts(l []started) (out []Start) {
	own, err := filepath.EvalSymlinks(p.exe)
	if err != nil {
		own = p.exe
	}
	built := map[string][]string{} // programs that go build made, and what is in them
	for _, s := range l {
		name, known := p.ix.knownProgram(s.Path)
		if s.Path == p.exe || s.Path == own || s.Path == "/proc/self/exe" {
			out = append(out, Start{itself, p.ix.survey.Links("", p.group)})
		} else if pkgs := built[s.Path]; pkgs != nil {
			out = append(out, Start{filepath.Base(s.Name), pkgs})
		} else if known && name == "go" {
			g := goRun(s)
			var pkgs []string
			if g.pkgs != nil && sameBuilds(s.Env, p.env) {
				pkgs = p.linked(s.Dir, g.pkgs)
			}
			if g.to != "" {
				delete(built, g.to)
				if pkgs != nil {
					built[g.to] = pkgs
				}
			}
			if g.runs {
				out = append(out, Start{g.say, pkgs})
			}
		} else if !known || !runsNothing[name] {
			out = append(out, Start{filepath.Base(s.Name), nil})
		}
	}
	return oneEach(out)
}

// goBuilds are the variables that decide what go puts into a program, as in syscall.go.txt.
var goBuilds = []string{"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOWORK", "GOEXPERIMENT"}

// sameBuilds tells whether go builds the same with both. The packages of a program are only known for the build that the index is of. If
// one has a variable twice, both have to be right, as it isn't for all systems the same which of them counts.
func sameBuilds(a, b []string) bool {
	of := func(env []string, k string) (out []string) {
		for _, s := range env {
			if v, ok := strings.CutPrefix(s, k+"="); ok {
				out = append(out, v)
			}
		}
		if out == nil {
			return []string{""} // the same for go as an empty one
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return !slices.ContainsFunc(goBuilds, func(k string) bool { return !slices.Equal(of(a, k), of(b, k)) })
}

// linked puts the packages of several together. go takes the files of one package as well.
func (p *goProgram) linked(dir string, names []string) (out []string) {
	for _, n := range names {
		l := p.ix.survey.Links(dir, n)
		if l == nil {
			return nil
		}
		out = append(out, l...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// goStarters finds packages whose code could start a program or load code, as nobody can say what that then runs.
type goStarters struct {
	all      map[string]*goPackage
	replaced map[string]string // files, by the overlay of the user
	mu       sync.Mutex
	seen     map[string]bool
}

// goStartsText is what does so without an import that tells.
var goStartsText = regexp.MustCompile(`\bStartProcess\b|(?m:^//go:(?:linkname|cgo_))`)

// start is true if in doubt. Packages of Go itself only do it for those that import them, so they are looked at there.
func (g *goStarters) start(pkg string) bool {
	p := g.all[pkg]
	if p == nil {
		return true
	} else if p.Standard {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if is, ok := g.seen[pkg]; ok {
		return is
	}
	is := p.Error != nil || slices.ContainsFunc(p.Imports, g.with) || len(slices.Concat(p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.FFiles, p.SFiles, p.SwigFiles, p.SwigCXXFiles, p.SysoFiles)) > 0
	for _, n := range p.GoFiles {
		if is {
			break
		}
		if !filepath.IsAbs(n) {
			n = filepath.Join(p.Dir, n)
		}
		is = g.text(n)
	}
	g.seen[pkg] = is
	return is
}

// with tells whether what imports a package can start programs with it.
func (g *goStarters) with(pkg string) bool {
	starts := func(p string) bool { return p == "os/exec" || p == "plugin" }
	if pkg == "C" || pkg == "syscall" || starts(pkg) || strings.HasPrefix(pkg, "golang.org/x/sys/") {
		return true
	}
	p := g.all[pkg]
	return p != nil && p.Standard && slices.ContainsFunc(p.Deps, starts) // such as net/http/cgi
}

func (g *goStarters) text(file string) bool {
	if to, ok := g.replaced[file]; ok {
		file = to
	}
	b, err := os.ReadFile(file)
	return err != nil || goStartsText.Match(b)
}

// file is start for one that go run gets by its name. What it imports of Go can be missing in all.
func (g *goStarters) file(name string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
	return err != nil || g.text(name) || slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool {
		p, err := strconv.Unquote(i.Path.Value)
		return err != nil || g.with(p) || g.all[p] == nil
	})
}

// goRan is what a go command does with the project.
type goRan struct {
	runs bool     // it runs code of it
	say  string   //
	pkgs []string // packages or files: only what is in their program can run. With none it can be all
	to   string   // the program that it writes
}

var goReads = map[string]bool{"build": true, "clean": true, "doc": true, "env": true, "fmt": true, "get": true, "help": true, "install": true, "list": true, "mod": true, "version": true, "vet": true, "work": true}

// goPlain are options that change nothing of what a program is made of, and whether a value follows.
var goPlain = map[string]bool{"a": false, "n": false, "cover": false, "v": false, "work": false, "x": false, "buildvcs": false, "linkshared": false, "modcacherw": false, "trimpath": false, "json": false,
	"o": true, "p": true, "covermode": true, "coverpkg": true, "asmflags": true, "buildmode": true, "gcflags": true, "gccgoflags": true, "installsuffix": true, "ldflags": true, "pgo": true, "pkgdir": true}

// goTags are options without a value that also set a tag, by which other files can be in a program.
var goTags = map[string]bool{"race": true, "msan": true, "asan": true}

func goRun(s started) (g goRan) {
	if len(s.Args) < 2 {
		return
	}
	what, args := s.Args[1], s.Args[2:]
	if g.say = "go " + what; what != "build" && what != "run" {
		g.runs = !goReads[what]
		return
	}
	g.runs = what == "run"
	to, odd := "", false
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		name, value, has := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(args[0], "-"), "-"), "=")
		args = args[1:]
		if name == "toolexec" { // it can be a program of the project, and it runs now
			g.runs = true
		}
		more, plain := goPlain[name]
		if odd = odd || !plain; !plain && !goTags[name] {
			more = !has && len(args) > 0 && !strings.HasPrefix(args[0], "-") // nobody knows, and it doesn't matter
		}
		if more && !has && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		if name == "o" {
			to = value
		}
	}
	if what == "run" { // the rest is for the program
		n := 0
		for n < len(args) && strings.HasSuffix(args[n], ".go") {
			n++
		}
		args = args[:min(max(n, 1), len(args))]
	}
	if len(args) == 0 {
		args = []string{"."}
	}
	if g.say += " " + strings.Join(args, " "); !odd {
		g.pkgs = args
	}
	if what == "build" && len(args) == 1 {
		if to == "" {
			if to = strings.TrimSuffix(filepath.Base(args[0]), ".go"); to == "." {
				to = filepath.Base(s.Dir)
			}
			if runtime.GOOS == "windows" {
				to += ".exe"
			}
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(s.Dir, to)
		}
		if i, err := os.Stat(to); err == nil && i.IsDir() || strings.HasSuffix(to, string(filepath.Separator)) {
			return // the name in there depends on more
		}
		g.to = filepath.Clean(to)
	}
	return
}
