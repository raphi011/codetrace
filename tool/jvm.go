package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed jvm/agent.jar
var agentJar []byte

//go:embed jvm/init.gradle
var gradleInit []byte

// jvm records Java and Kotlin with an agent that changes classes while they load.
// The source of the agent is in jvm/src.
type jvm struct{}

var jvmLanguage = Language{
	Lang: Lang{ID: "jvm", Name: "Java and Kotlin", PkgSep: ".", Task: "thread or coroutine", Panicked: "threw an exception", Nothing: []string{"null"}, Syntax: map[string]Syntax{
		"java": {
			Keywords: strings.Fields("abstract assert boolean break byte case catch char class const continue default do double else enum extends final finally float for goto if implements import instanceof int interface long native new non-sealed package permits private protected public record return sealed short static strictfp super switch synchronized this throw throws transient try var void volatile while yield"),
			Line:     []string{"//"},
			Block:    [][2]string{{"/*", "*/"}},
			Strings:  []Quote{{Open: "\"\"\"", Close: "\"\"\"", Escape: true, Lines: true}, {Open: "\"", Close: "\"", Escape: true}, {Open: "'", Close: "'", Escape: true, Char: true}},
		},
		"kt": {
			Keywords: strings.Fields("abstract actual annotation as break by catch class companion const constructor continue crossinline data do else enum expect external final finally for fun if import in infix init inline inner interface internal is lateinit noinline object open operator out override package private protected public reified return sealed super suspend tailrec this throw try typealias val value var vararg when where while"),
			Line:     []string{"//"},
			Block:    [][2]string{{"/*", "*/"}},
			Nested:   true,
			Strings: []Quote{
				{Open: "\"\"\"", Close: "\"\"\"", Lines: true, Holes: [][2]string{{"${", "}"}, {"$", ""}}},
				{Open: "\"", Close: "\"", Escape: true, Holes: [][2]string{{"${", "}"}, {"$", ""}}},
				{Open: "'", Close: "'", Escape: true, Char: true},
			},
		},
	}},
	Detect:    append([]string{"pom.xml"}, gradleFiles...),
	Made:      []Made{{Name: "target", Beside: jvmFiles}, {Name: "build", Beside: jvmFiles}, {Name: "out", Beside: jvmFiles}, {Name: ".gradle", Beside: gradleFiles}, {Name: ".kotlin", Beside: gradleFiles}},
	Apart:     []string{"buildSrc"},
	Generated: `(?m)^\s*@(?:javax\.annotation\.(?:processing\.)?|jakarta\.annotation\.)?Generated\b|^// (?:Code g|G)enerated .*(?:DO NOT EDIT|by )`,
	BuildFiles: []string{"pom\\.xml", "[^/]*\\.gradle(\\.kts|\\.dcl)?", "gradle\\.properties", "gradle/.*", "gradlew(\\.bat)?", "mvnw(\\.cmd)?", "\\.mvn/.*", "\\.gradle/.*", "(buildsrc|build-logic)/.*",
		"[^/]*\\.versions\\.toml", "local\\.properties", "lombok\\.config", "junit-platform\\.properties", "meta-inf/services/.*"},
	TestFiles: []string{"src/[^/]*[tT]est[^/]*/.*", "(Test[A-Z0-9][^/]*|[^/]*(Test|Tests|TestCase|IT|Spec))\\.(java|kt|kts)", "junit-platform\\.properties"},

	toldEnv: []string{"JAVA_HOME|JDK_HOME|JAVA_TOOL_OPTIONS|JDK_JAVA_OPTIONS|_JAVA_OPTIONS|MAVEN_\\w+|M2_HOME|GRADLE_\\w+|KOTLIN_HOME"},
}

var gradleFiles = []string{"build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"}
var jvmFiles = append([]string{"pom.xml"}, gradleFiles...)

func (jvm) name() string                { return jvmLanguage.ID }
func (jvm) language() (Language, error) { return jvmLanguage, nil }

// jvmSession is one recording. The files in Request.Work are the agent, its options, and what both runs wrote.
type jvmSession struct {
	*project
	r     Request
	files map[string]string
	index string   // the files with their packages
	jars  []string // of JaCoCo, if it is there
}

func (s *jvmSession) at(name string) string { return filepath.Join(s.r.Work, name) }

func (jvm) begin(r Request) (session, error) {
	files, index, err := packaged(r)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .java or .kt files in %s", r.Dir)
	}
	b, err := findBuild(r)
	if err != nil {
		return nil, err
	}
	b.full = qualified(b.run.class, files)
	s := &jvmSession{b, r, files, index, nil}
	if s.jars, err = jacoco(); err != nil {
		fmt.Fprintf(os.Stderr, "note: the recording won't be checked against JaCoCo: %v\n", err)
	}
	return s, errors.Join(os.WriteFile(s.at("agent.jar"), agentJar, 0o600), os.Mkdir(s.at("raw"), 0o700),
		os.WriteFile(s.at("options"), []byte(fmt.Sprintf("dir=%s\nout=%s\nredact=%s\ncalls=%d\nobjects=%d\n%s", r.Dir, s.at("raw"), r.Redact, r.Calls, r.Objects, index)), 0o600))
}

func (s *jvmSession) test(record bool) (x said, err error) {
	agent := "-Dcodetrace=off"
	if record {
		s.raw, agent = s.at("raw"), "-javaagent:"+s.at("agent.jar")+"="+s.at("options")
	} else if s.jars != nil {
		agent = "-javaagent:" + s.jars[0] + "=destfile=" + s.at("jacoco.exec") + ",classdumpdir=" + s.at("classes") + ",includes=" + strings.Join(patterns(s.index), ":")
	}
	x, err = s.project.test(agent)
	if record && errors.As(err, new(overdue)) {
		if logs, _ := filepath.Glob(s.at("raw/*.program")); logs == nil {
			return x, fmt.Errorf("the test reached no code of this module in time: %s. If it is the build that hangs, look at its daemon: gradle --stop ends it", err)
		}
	}
	return x, err
}

func (s *jvmSession) finish(check bool) (*Program, *Coverage, error) {
	p := &Program{Starts: true, Whole: true, Objects: true, Module: filepath.Base(s.r.Dir), Command: s.shown(), Files: s.files, Refs: map[string][][4]int{}}
	left, err := join(p, s.at("raw"), filepath.Join(s.r.Out, "events"))
	if err != nil || !check || s.jars == nil {
		return p, nil, err
	}
	c, err := s.report()
	if err != nil {
		fmt.Fprintf(os.Stderr, "note: the recording isn't checked against JaCoCo: %v\n", err)
		return p, nil, nil
	}
	c.Blocks = slices.DeleteFunc(c.Blocks, func(b Block) bool {
		w := left[place{b.File, b.Line}]
		return w == leftOut || w == cutShort && b.Hits == 0
	})
	return p, c, nil
}

var packageLine = regexp.MustCompile("(?m)^\\s*package\\s+([\\w.\x60]+)")

// packaged reads the module's own files, and lists them with their packages for the agent.
func packaged(r Request) (map[string]string, string, error) {
	files, index := map[string]string{}, []string{}
	for _, f := range r.Files {
		b, err := os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, "", err
		}
		pkg := ""
		if m := packageLine.FindStringSubmatch(string(b)); m != nil {
			pkg = strings.ReplaceAll(m[1], "\x60", "")
		}
		files[f] = string(b)
		index = append(index, f+"\t"+pkg)
	}
	return files, strings.Join(index, "\n") + "\n", nil
}

// patterns are the packages of the index in the form JaCoCo takes.
func patterns(index string) (out []string) {
	for _, l := range strings.Split(strings.TrimSpace(index), "\n") {
		file, pkg, _ := strings.Cut(l, "\t")
		x := pkg + ".*"
		if pkg == "" { // no package: by the name of the file
			n := file[strings.LastIndexByte(file, '/')+1:]
			x = n[:strings.LastIndexByte(n, '.')] + "*"
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return
}

// ---- running the test

// target is what -run says: a class, a method, or both.
type target struct{ class, method string }

var classThen = regexp.MustCompile(`^((?:[a-z_]\w*\.)*[A-Z]\w*(?:[.$][A-Z]\w*)*)(?:[.#](.+))?$`)

func parseRun(s string) target {
	s = strings.ReplaceAll(s, "\x60", "")
	m := classThen.FindStringSubmatch(s)
	if m == nil {
		return target{method: s}
	}
	// A nested class is Outer$Inner to both build tools.
	at := strings.IndexFunc(m[1], func(r rune) bool { return r >= 'A' && r <= 'Z' })
	return target{m[1][:at] + strings.ReplaceAll(m[1][at:], ".", "$"), m[2]}
}

// project is a Gradle or Maven build, and the test to run in it.
type project struct {
	dir, tmp, pkg string
	run           target
	gradle        bool
	cmd           []string
	root          string // where to run it
	full          string // the class with its package, when -run leaves it out: Kotest needs it
	limit         time.Duration
	raw           string // where JVMs that record write
	quiet         bool   // what the test prints may have what is to be redacted
}

func findBuild(r Request) (*project, error) {
	b := &project{dir: r.Dir, tmp: r.Work, limit: r.limit(), pkg: r.Pkg, run: parseRun(r.Run), root: r.Dir, quiet: r.Redact != ""}
	up := func(names ...string) string {
		for d := r.Dir; ; d = filepath.Dir(d) {
			if exists(d, names...) {
				return d
			}
			if d == filepath.Dir(d) {
				return ""
			}
		}
	}
	tool, wrapper := "mvn", "mvnw"
	if exists(r.Dir, gradleFiles...) || !exists(r.Dir, "pom.xml") && up(gradleFiles...) != "" {
		b.gradle, tool, wrapper = true, "gradle", "gradlew"
	} else if b.root = up("pom.xml"); b.root == "" {
		return nil, fmt.Errorf("no Gradle or Maven build in %s or above it", r.Dir)
	}
	if runtime.GOOS == "windows" {
		wrapper += map[bool]string{true: ".bat", false: ".cmd"}[b.gradle]
	}
	if d := up(wrapper); d != "" {
		b.cmd = []string{filepath.Join(d, wrapper)}
		if runtime.GOOS != "windows" {
			b.cmd = []string{"sh", b.cmd[0]} // it may not be executable
		}
		return b, nil
	}
	p, err := exec.LookPath(tool)
	if err != nil {
		return nil, fmt.Errorf("the project has no %s, and there is no %s in PATH", wrapper, tool)
	}
	b.cmd = []string{p}
	return b, nil
}

// qualified is a test class with its package, if only one file is called like it.
func qualified(class string, files map[string]string) (full string) {
	if class == "" || strings.Contains(class, ".") {
		return ""
	}
	outer, _, _ := strings.Cut(class, "$")
	for p, s := range files {
		if n := path.Base(p); n != outer+".kt" && n != outer+".java" {
			continue
		}
		m := packageLine.FindStringSubmatch(s)
		if m == nil || full != "" {
			return ""
		}
		full = strings.ReplaceAll(m[1], "\x60", "") + "." + class
	}
	return full
}

// shown is the command a person would type.
func (b *project) shown() string {
	q := func(s string) string {
		if strings.ContainsAny(s, " $*#") {
			return "'" + s + "'"
		}
		return s
	}
	if b.gradle {
		task := "test"
		if b.pkg != "" {
			task = ":" + strings.ReplaceAll(strings.Trim(b.pkg, ":/"), "/", ":") + ":test"
			if s, err := os.ReadFile(filepath.Join(b.tmp, "seen.tasks")); err == nil && !bytes.Contains(s, []byte("\n")) {
				task = string(s) // it may be called otherwise
			}
		}
		return "gradle " + task + " --tests " + q(b.filter("."))
	}
	s := "mvn test -Dtest=" + q(b.filter("#"))
	if b.pkg != "" {
		s += " -pl " + b.pkg + " -am"
	}
	return s
}

func (b *project) filter(sep string) string {
	c := b.run.class
	if c == "" {
		c = "*"
	}
	if b.run.method == "" {
		return c
	}
	return c + sep + b.run.method
}

// filters are the ways to read -run as a pattern of the build tool. A dot may be part of a
// name in backticks, or come after a nested class that has such a name.
func (b *project) filters(sep string) []string {
	out := []string{b.filter(sep)}
	if b.full != "" && b.run.method == "" {
		out = append(out, b.full)
	}
	if m := b.run.method; m != "" && b.run.class != "" {
		for i, c := range m {
			if c == '.' && i+1 < len(m) {
				out = append(out, b.run.class+"$"+m[:i]+sep+m[i+1:])
			}
		}
		out = append(out, b.run.class+"$"+m)
	}
	return out
}

// quit is said of a JVM that something in the test ended, which isn't the end of the build.
var quit = regexp.MustCompile(`The forked VM terminated without|Process 'Gradle Test Executor \d+' finished with non-zero exit value`)

var surefireFailed = regexp.MustCompile(`(?m)^(?:\[ERROR\] )?(\S*[^\s:])\s.*Time elapsed.*<<< (?:FAILURE|ERROR)!`)
var gradleFailed = regexp.MustCompile("(?m)^FAILURE (.+)$")

func matches(re *regexp.Regexp, s string) (out []string) {
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		if m[1] != "Tests" {
			out = append(out, m[1])
		}
	}
	return
}

var surefire = regexp.MustCompile(`Tests run: (\d+), Failures: (\d+), Errors: (\d+)`)

// test runs the test with an option for its JVM, and returns what the build said of one that failed.
func (b *project) test(jvmArg string) (x said, err error) {
	x.Test = "passed"
	var args, env []string
	seen := filepath.Join(b.tmp, "seen")
	os.Remove(seen)
	if b.gradle {
		init, options := filepath.Join(b.tmp, "init.gradle"), filepath.Join(b.tmp, "gradle.json")
		if err := os.WriteFile(init, gradleInit, 0o600); err != nil {
			return x, err
		}
		out := filepath.Join(b.tmp, "build") // of a copy that is gone afterwards
		if !passing(b.dir) {
			if out, err = cached("build", fmt.Sprintf("%x", sha256.Sum256([]byte(b.dir)))[:16]); err != nil {
				return x, err
			}
		}
		defer clearReports(out)
		if err := writeJSON(b.tmp, "gradle.json", map[string]any{"arg": jvmArg, "dir": b.dir, "pkg": b.pkg, "filters": b.filters("."), "build": out, "seen": seen}); err != nil {
			return x, err
		}
		args = []string{":codetrace", "-I", init, "-Dcodetrace.options=" + options, "--project-cache-dir", filepath.Join(out, ".gradle"),
			"-Pkotlin.project.persistent.dir=" + filepath.Join(out, ".kotlin"), "--no-configuration-cache", "--console=plain", "--continue"}
	} else {
		// Not argLine: a project that sets its own would win. The variable reaches every JVM, and
		// the agent keeps quiet in those that run nothing of the project.
		env = append(env, "JAVA_TOOL_OPTIONS="+strings.TrimSpace(os.Getenv("JAVA_TOOL_OPTIONS")+" "+quoteArg(jvmArg)))
		args = []string{"-B", "-ntp", "test", "-Dtest=" + strings.Join(b.filters("#"), ","), "-DfailIfNoTests=false", "-Dsurefire.failIfNoSpecifiedTests=false",
			"-Dmaven.test.failure.ignore=true", "-Djacoco.skip=true", "-DskipTests=false", "-DtrimStackTrace=false"}
		if b.pkg != "" {
			args = append(args, "-pl", b.pkg, "-am")
		}
		if b.quiet { // no reports with what the test printed
			args = append(args, "-DdisableXmlReport=true", "-Dsurefire.useFile=false")
		}
	}
	left.Lock()
	left.daemon = b.gradle // its daemon ends the test a moment after us
	left.Unlock()
	c := exec.Command(b.cmd[0], append(b.cmd[1:], args...)...)
	c.Dir, c.Env = b.root, append(os.Environ(), env...)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := runLimited(c, b.limit, b.endJVMs); err != nil {
		if errors.As(err, new(overdue)) {
			return x, err
		}
		if quit.MatchString(out.String()) {
			return said{Test: "failed", Output: out.String()}, nil
		}
		s := ends(out.String())
		if b.quiet && (exists(b.tmp, "seen") || strings.Contains(s, "T E S T S")) {
			s = heldBack
		}
		return x, fmt.Errorf("%s failed: %w\n%s%s", b.cmd[len(b.cmd)-1], err, s, b.sibling(out.String()))
	}
	ran, failed := 0, false
	names, tests := surefireFailed, out.String()
	if b.gradle {
		s, _ := os.ReadFile(seen) // it is missing if no test ran
		names, tests = gradleFailed, string(s)
		ran, failed = bytes.Count(s, []byte("\n")), bytes.Contains(s, []byte("FAILURE "))
	} else {
		for _, m := range surefire.FindAllStringSubmatch(out.String(), -1) {
			if m[1] != "0" {
				ran++
			}
			failed = failed || m[2] != "0" || m[3] != "0"
		}
	}
	if ran == 0 {
		return x, fmt.Errorf("no test matches %s. -run takes TestClass, TestClass.method or method, and -pkg names the module", b.filter("."))
	}
	if failed {
		s := out.String()
		if _, t, ok := strings.Cut(s, " T E S T S"); ok { // Maven has much to say before
			s = t
		}
		return said{Test: "failed", Output: s, Failed: matches(names, tests)}, nil
	}
	return x, nil
}

// endJVMs asks those that record to end, so that they write down what they have. With Gradle they aren't ours to stop otherwise.
func (b *project) endJVMs() {
	if b.raw == "" {
		return
	}
	names, _ := filepath.Glob(filepath.Join(b.raw, "*.pid"))
	var pids []int
	for _, n := range names {
		_, s, _ := strings.Cut(strings.TrimSuffix(filepath.Base(n), ".pid"), "-")
		if pid, err := strconv.Atoi(s); err == nil && pid > 1 && !exists(b.raw, strings.TrimSuffix(filepath.Base(n), ".pid")+".program") {
			pids = append(pids, pid)
			end(pid)
		}
	}
	for i := 0; i < 50 && slices.ContainsFunc(pids, alive); i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// passing tells whether dir is in a copy that is gone when codetrace ends.
func passing(dir string) bool {
	left.Lock()
	defer left.Unlock()
	return slices.ContainsFunc(left.dirs, func(d string) bool {
		d, err := filepath.EvalSymlinks(d)
		return err == nil && strings.HasPrefix(dir, d+string(filepath.Separator))
	})
}

// quoteArg is an option as a JVM reads it from a variable.
func quoteArg(s string) string {
	if !strings.ContainsAny(s, " \t'\"") {
		return s
	}
	if strings.Contains(s, "\"") {
		return "'" + s + "'"
	}
	return "\"" + s + "\""
}

// clearReports removes what Gradle wrote about the tests, with all they printed.
func clearReports(dir string) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && (d.Name() == "reports" || d.Name() == "test-results") {
			os.RemoveAll(p)
			return fs.SkipDir
		}
		return nil
	})
}

var missing = regexp.MustCompile("Could not (?:resolve dependencies|find artifact)")

// sibling says how to build a module of Maven's with those it needs, when they aren't installed.
func (b *project) sibling(out string) string {
	if b.gradle || b.pkg != "" || !missing.MatchString(out) {
		return ""
	}
	root := ""
	for d := filepath.Dir(b.root); ; d = filepath.Dir(d) {
		if s, err := os.ReadFile(filepath.Join(d, "pom.xml")); err == nil && bytes.Contains(s, []byte("<module>")) {
			root = d
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	rel, err := filepath.Rel(root, b.root)
	if root == "" || err != nil {
		return ""
	}
	return fmt.Sprintf("\nIf it needs another module that isn't installed: -dir %s -pkg %s builds both.", root, filepath.ToSlash(rel))
}

// cached is a directory in the user's cache. A second recording builds only what changed.
func cached(parts ...string) (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	d = filepath.Join(append([]string{d, "codetrace"}, parts...)...)
	return d, os.MkdirAll(d, 0o700)
}

// ---- JaCoCo, the independent witness

const jacocoVersion = "0.8.16"

var jacocoFiles = [][2]string{
	{"org.jacoco.agent/" + jacocoVersion + "/org.jacoco.agent-" + jacocoVersion + "-runtime.jar", "37ae2f374ad77e85c59c6e5b46565226c3ac3cb460ac19de0bcb844ac2f43e33"},
	{"org.jacoco.cli/" + jacocoVersion + "/org.jacoco.cli-" + jacocoVersion + "-nodeps.jar", "1f2a806225623fbd9f53d1ee0e42a6975323de0adebe01c12fc464ed147d756a"},
}

// jacoco returns JaCoCo's agent and command line tool. They are fetched once, from Maven Central
// or the mirror in CODETRACE_MAVEN, and kept in the user's cache.
func jacoco() ([]string, error) {
	dir, err := cached("jacoco-" + jacocoVersion)
	if err != nil {
		return nil, err
	}
	from := os.Getenv("CODETRACE_MAVEN")
	if from == "" {
		from = "https://repo1.maven.org/maven2"
	}
	var out []string
	for _, f := range jacocoFiles {
		p := filepath.Join(dir, filepath.Base(f[0]))
		out = append(out, p)
		if b, err := os.ReadFile(p); err == nil && fmt.Sprintf("%x", sha256.Sum256(b)) == f[1] {
			continue
		}
		url := strings.TrimSuffix(from, "/") + "/org/jacoco/" + f[0]
		fmt.Fprintln(os.Stderr, "fetching", url)
		b, err := fetch(url)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != f[1] {
			return nil, fmt.Errorf("%s isn't the file that was expected", url)
		}
		tmp := fmt.Sprintf("%s.%d", p, os.Getpid()) // another recording may be reading it
		if err := errors.Join(os.WriteFile(tmp, b, 0o600), os.Rename(tmp, p)); err != nil {
			os.Remove(tmp)
			return nil, err
		}
	}
	return out, nil
}

func fetch(url string) ([]byte, error) {
	h := http.Client{Timeout: time.Minute}
	res, err := h.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<24))
}

// report lets JaCoCo tell which lines ran.
func (s *jvmSession) report() (*Coverage, error) {
	java := "java"
	if h := os.Getenv("JAVA_HOME"); h != "" {
		java = filepath.Join(h, "bin", "java")
	}
	out := s.at("jacoco.xml")
	c := exec.Command(java, "-jar", s.jars[1], "report", s.at("jacoco.exec"), "--classfiles", s.at("classes"), "--xml", out)
	var b bytes.Buffer
	c.Stdout, c.Stderr = &b, &b
	if err := runChild(c); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, ends(b.String()))
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var x struct {
		Packages []struct {
			Name  string `xml:"name,attr"`
			Files []struct {
				Name  string `xml:"name,attr"`
				Lines []struct {
					N    int `xml:"nr,attr"`
					Hits int `xml:"ci,attr"`
				} `xml:"line"`
			} `xml:"sourcefile"`
		} `xml:"package"`
	}
	if err := xml.Unmarshal(raw, &x); err != nil {
		return nil, err
	}
	paths := map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(s.index), "\n") {
		file, pkg, _ := strings.Cut(l, "\t")
		k := pkg + "/" + file[strings.LastIndexByte(file, '/')+1:]
		paths[k] = append(paths[k], file)
	}
	cov := &Coverage{Tool: "JaCoCo", Blocks: []Block{}}
	for _, p := range x.Packages {
		for _, f := range p.Files {
			at := paths[strings.ReplaceAll(p.Name, "/", ".")+"/"+f.Name]
			if len(at) != 1 {
				continue // two modules have it: JaCoCo doesn't say which
			}
			for _, l := range f.Lines {
				cov.Blocks = append(cov.Blocks, Block{File: at[0], Line: l.N, Hits: min(l.Hits, 1)})
			}
		}
	}
	return cov, nil
}

// ---- what the agent wrote

type jvmItem struct {
	K, Key, Kind, Name, Pkg, File, Of, Sig, URL string
	ID, Line, Body, End                         int
	Recv, Lit                                   bool
	Params, Results                             []string
	Segs                                        []struct {
		ID, Block int
		A, B      [2]int
		Under     *int
	}
	Loops [][4]int
	At    [3]int
	Lines []int
}
type jvmEvent struct {
	Q   int    `json:"q"`
	G   int    `json:"g"`
	ID  int    `json:"id"`
	Tok int    `json:"tok,omitempty"`
	K   string `json:"k"`
	Via string `json:"via,omitempty"`
	In  []word `json:"in,omitempty"`
	Out []word `json:"out,omitempty"`
	N   []word `json:"n,omitempty"`
	CS  []word `json:"cs,omitempty"`

	Of    int  `json:"of,omitempty"`
	By    *int `json:"by,omitempty"`
	Count int  `json:"count,omitempty"`
	To    int  `json:"to,omitempty"`
	Last  int  `json:"last,omitempty"`
	Lag   int  `json:"lag,omitempty"`
	Own   bool `json:"own,omitempty"`
	Back  bool `json:"back,omitempty"`
}

// place is a line of a file.
type place struct {
	file string
	line int
}

const (
	leftOut  = 1 // code that isn't recorded: what compilers add, initializers of fields
	cutShort = 2 // JaCoCo counts a piece of code when it ends, so it misses the lines before a throw
)

// join gives the logs of all JVMs the same functions and segments. It returns the lines that JaCoCo can't be asked about.
func join(p *Program, raw, out string) (map[place]int, error) {
	logs, err := filepath.Glob(filepath.Join(raw, "*.events")) // the names begin with the time when a JVM started
	if err != nil {
		return nil, err
	}
	if len(logs) == 0 {
		return nil, errors.New("nothing was recorded: the test reached no code of this module")
	}
	j := &joined{p: p, known: map[string]int{}, block: map[int]int{}, left: map[place]int{}}
	for _, l := range logs {
		if err := j.log(l, filepath.Join(out, strings.TrimSuffix(filepath.Base(l), ".events")+".ndjson")); err != nil {
			return nil, err
		}
	}
	if j.short {
		p.Notes = append(p.Notes, "The test handled so much that later values were cut to a few words.")
	}
	return j.left, nil
}

type joined struct {
	p     *Program
	known map[string]int // functions by class, name and types
	block map[int]int    // of a segment: the piece of code it starts in
	left  map[place]int
	short bool // values were cut to save space
}

func (j *joined) log(path, to string) error {
	fns, segs, silent, err := j.program(strings.TrimSuffix(path, ".events") + ".program")
	if err != nil {
		return err
	}
	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()
	if i, err := r.Stat(); err != nil || i.Size() >= logLimit {
		return errors.Join(err, j.p.tooMuch(r, fns))
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	c := cuts{joined: j, open: map[int][]*piece{}, parked: map[int]*piece{}, early: map[int]bool{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<28)
	q := 0
	for sc.Scan() {
		var e jvmEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return err
		}
		q = e.Q
		switch e.K {
		case "b":
			e.ID = segs[e.ID]
		case "e", "x", "p", "s", "r", "d", "o":
			if e.ID = fns[e.ID]; e.By != nil {
				*e.By = fns[*e.By]
			}
		}
		c.see(e)
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	for _, s := range c.open { // the process ended in these
		for _, x := range s {
			c.cut(x)
		}
	}
	for _, s := range silent {
		q++
		if err := enc.Encode(jvmEvent{Q: q, K: "h", ID: segs[s]}); err != nil {
			return err
		}
	}
	return errors.Join(sc.Err(), w.Flush())
}

// program reads what one JVM knew of the code. It returns the indexes of its functions and segments in p, and which
// of its segments ran in calls that aren't recorded.
func (j *joined) program(path string) (fns, segs map[int]int, silent []int, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("a JVM ended before the recorder could finish: %w", err)
	}
	p := j.p
	fns, segs = map[int]int{}, map[int]int{}
	defs := map[int]int{}
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var x jvmItem
		if err := json.Unmarshal(l, &x); err != nil {
			return nil, nil, nil, err
		}
		switch x.K {
		case "fn":
			if i, ok := j.known[x.Key]; ok {
				fns[x.ID] = i
				for k, s := range x.Segs { // they follow each other, in the same order in every JVM
					segs[s.ID] = p.Fns[i].Seg + k
				}
				continue
			}
			i := len(p.Fns)
			j.known[x.Key], fns[x.ID] = i, i
			p.Fns = append(p.Fns, Fn{Name: x.Name, Pkg: x.Pkg, File: x.File, Line: x.Line, Body: x.Body, End: x.End, Params: x.Params, Results: x.Results,
				Seg: len(p.Segs), Recv: x.Recv, Lit: x.Lit, Of: x.Of})
			for _, s := range x.Segs {
				segs[s.ID], j.block[len(p.Segs)] = len(p.Segs), s.Block
				p.Segs = append(p.Segs, Seg{Fn: i, A: s.A, B: s.B})
			}
			for k, s := range x.Segs {
				if s.Under != nil {
					u := segs[*s.Under]
					p.Segs[p.Fns[i].Seg+k].Under = &u
				}
			}
			for _, l := range x.Loops {
				p.Loops = append(p.Loops, Loop{Fn: i, Line: l[0], Body: l[1], End: l[2], Seg: segs[l[3]]})
			}
		case "def":
			defs[x.ID] = len(p.Defs)
			p.Defs = append(p.Defs, Def{Kind: x.Kind, Name: x.Name, Sig: x.Sig, File: x.File, Line: x.Line, URL: x.URL})
		case "ref":
			at := [4]int{x.At[0], x.At[1], x.At[2], defs[x.ID]}
			if !slices.ContainsFunc(p.Refs[x.File], func(r [4]int) bool { return r[0] == at[0] && r[1] == at[1] }) {
				p.Refs[x.File] = append(p.Refs[x.File], at)
			}
		case "left":
			for _, n := range x.Lines {
				j.left[place{x.File, n}] = leftOut
			}
		case "silent":
			silent = append(silent, x.Lines...)
		case "short":
			j.short = true
		case "unclear":
			j.p.Notes = append(j.p.Notes, fmt.Sprintf("The rounds of the loop at %s:%d aren't recorded: the compiled code doesn't tell them from those of the loop around it.", x.File, x.Line))
		case "skipped":
			if n := "This isn't recorded: " + x.Name + "."; !slices.Contains(j.p.Notes, n) {
				j.p.Notes = append(j.p.Notes, n)
			}
		}
	}
	return fns, segs, silent, nil
}

// cuts follows the calls to find pieces of code that an exception cut short. JaCoCo has a
// counter at the end of a piece, so it reports the lines before the exception as not run.
type cuts struct {
	*joined
	open   map[int][]*piece
	parked map[int]*piece
	early  map[int]bool // the toks that resumed before their s
}
type piece struct {
	q    int // of its e
	fn   int
	segs []int
}

func (c *cuts) see(e jvmEvent) {
	if e.K == "e" {
		c.open[e.G] = append(c.open[e.G], &piece{e.Q, e.ID, []int{c.p.Fns[e.ID].Seg}})
		return
	}
	if e.K == "r" {
		x := c.parked[e.Tok]
		if delete(c.parked, e.Tok); x == nil { // the thread that it was on is still leaving it
			c.early[e.Tok] = true
			x = &piece{0, e.ID, []int{c.p.Fns[e.ID].Seg}}
			for _, s := range c.open {
				for _, o := range s {
					if o.fn == e.ID {
						x = o
					}
				}
			}
		}
		c.open[e.G] = append(c.open[e.G], x)
		return
	}
	s := c.open[e.G]
	if len(s) == 0 {
		return
	}
	at := len(s) - 1
	if e.K == "s" && e.Of > 0 {
		if at = slices.IndexFunc(s, func(x *piece) bool { return x.q == e.Of }); at < 0 {
			return
		}
	}
	top := s[at]
	switch e.K {
	case "b":
		top.segs = append(top.segs, e.ID)
	case "j":
		c.cut(top)
	case "p", "x", "s":
		if e.K == "p" {
			c.cut(top)
		}
		if e.K == "s" && !c.early[e.Tok] {
			c.parked[e.Tok] = top
		}
		c.open[e.G] = slices.Delete(s, at, at+1)
	}
}

// cut marks the lines of the piece of code that a call was in.
func (c *cuts) cut(x *piece) {
	last, more := c.block[x.segs[len(x.segs)-1]], true
	for i := len(x.segs) - 1; i >= 0 && more; i-- {
		more = c.block[x.segs[i]] == last // and the one before: a branch that leads to only one place isn't counted before that ends
		s := c.p.Segs[x.segs[i]]
		end := s.B[0]
		for _, o := range c.p.Segs[c.p.Fns[s.Fn].Seg:] { // up to where the next one starts
			if o.Fn != s.Fn {
				break
			}
			if before(s.A, o.A) && o.A[0] <= end {
				end = max(s.A[0], o.A[0]-1)
			}
		}
		for l := s.A[0]; l <= end; l++ {
			if k := (place{c.p.Fns[x.fn].File, l}); c.left[k] == 0 {
				c.left[k] = cutShort
			}
		}
	}
}
