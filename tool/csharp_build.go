package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Building and running a test with the .NET SDK, for csharp.go.

// dotnet is a test project, its builds beside the project's own, and the test to run in it.
type dotnet struct {
	dir, tmp, out string // out has the builds
	root          string // what the builds have links to
	project, tfm  string
	name          string // what -run says
	exe, sdk      string
	options, raw  string
	limit         time.Duration
	quiet         bool // what the test prints may have what is to be redacted
	props         map[string]string
	pick          []csharpTest
	uses          []string                     // assemblies that the one with the test uses
	asked         map[string]map[string]string // what MSBuild said of a build
	unlock        func()
	held          *os.File // what is locked, nil where a program can't be given it
}
type csharpTest struct{ class, method string }

func newDotnet(r Request) (_ *dotnet, err error) {
	b := &dotnet{dir: r.Dir, tmp: r.Work, name: r.Run, limit: r.limit(), quiet: r.Redact != "", unlock: func() {}, asked: map[string]map[string]string{}}
	defer func() {
		if err != nil {
			b.unlock()
		}
	}()
	if b.exe, err = exec.LookPath("dotnet"); err != nil {
		h := os.Getenv("DOTNET_ROOT")
		if h == "" || !exists(h, "dotnet", "dotnet.exe") {
			return nil, errors.New("there is no dotnet in PATH. Recording C# needs the .NET SDK, version 8 or later")
		}
		b.exe = filepath.Join(h, "dotnet")
	}
	pkg, tfm, _ := strings.Cut(r.Pkg, "@")
	if b.project, err = testProject(r.Dir, pkg, r.Run); err != nil {
		return nil, err
	}
	b.root = r.Dir
	if top, err := gitOut(r.Dir, "rev-parse", "--show-toplevel"); err == nil && inside(strings.TrimSpace(top), r.Dir) {
		b.root = filepath.Clean(strings.TrimSpace(top))
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(b.root)))[:16]
	b.out = filepath.Join(b.tmp, "build") // of a copy that is gone afterwards
	if !passing(b.dir) {
		if b.out, err = cached("dotnet", key); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(b.out, 0o700); err != nil {
		return nil, err
	}
	if b.out, err = filepath.EvalSymlinks(b.out); err != nil { // MSBuild compares paths
		return nil, err
	}
	if !passing(b.dir) {
		if err := b.hold(); err != nil {
			return nil, err
		}
	}
	p, err := b.ask("", "NETCoreSdkVersion", "MSBuildToolsPath", "TargetFramework", "TargetFrameworks")
	if err != nil {
		return nil, err
	}
	if v, _ := strconv.Atoi(strings.Split(p["NETCoreSdkVersion"], ".")[0]); v < 8 {
		return nil, fmt.Errorf("recording C# needs the .NET SDK 8 or later, this project uses %s", cmp.Or(p["NETCoreSdkVersion"], "an older one"))
	}
	b.sdk = filepath.Clean(p["MSBuildToolsPath"])
	if b.tfm, err = b.framework(cmp.Or(p["TargetFrameworks"], p["TargetFramework"]), tfm); err != nil {
		return nil, err
	}
	return b, nil
}

// buildsKept is how many projects have builds in the cache, and buildsUnused how long one stays there that nobody records.
const buildsKept, buildsUnused = 20, 30 * 24 * time.Hour

var buildName = regexp.MustCompile(`^[0-9a-f]{16}$`) // see newDotnet

// hold keeps other recordings of the same project waiting until this one is done, as they share the
// builds. Then it removes those of projects that weren't recorded for long.
func (b *dotnet) hold() (err error) {
	t := time.AfterFunc(2*time.Second, func() {
		fmt.Fprintln(os.Stderr, "waiting for another recording of this project to end")
	})
	b.held, b.unlock, err = lockFor(filepath.Join(b.out, "in-use"))
	t.Stop()
	if err != nil {
		return err
	}
	now := time.Now()
	if err := errors.Join(os.MkdirAll(b.out, 0o700), os.Chtimes(b.out, now, now)); err != nil {
		return err
	}
	type old struct {
		dir string
		at  time.Time
	}
	var all []old
	l, _ := os.ReadDir(filepath.Dir(b.out))
	for _, e := range l {
		if i, err := e.Info(); err == nil && e.IsDir() && buildName.MatchString(e.Name()) && e.Name() != filepath.Base(b.out) {
			all = append(all, old{filepath.Join(filepath.Dir(b.out), e.Name()), i.ModTime()})
		}
	}
	slices.SortFunc(all, func(x, y old) int { return y.at.Compare(x.at) })
	for i, o := range all {
		if i >= buildsKept-1 && now.Sub(o.at) > 24*time.Hour || now.Sub(o.at) > buildsUnused { // a day: it may be in use
			wipe(o.dir)
		}
	}
	return nil
}

// whole runs f, which changes a build. If codetrace is stopped meanwhile, the next recording starts that build anew.
func (b *dotnet) whole(kind string, f func() error) error {
	mark := filepath.Join(b.out, kind+".unfinished")
	if exists(b.out, kind+".unfinished") {
		if err := wipe(filepath.Join(b.out, kind)); err != nil {
			return err
		}
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		return err
	}
	if err := f(); errors.As(err, new(overdue)) {
		return err
	} else if err != nil {
		os.Remove(mark)
		return err
	}
	return os.Remove(mark)
}

// ask gives properties of the test project. It builds nothing.
func (b *dotnet) ask(kind string, names ...string) (map[string]string, error) {
	args := []string{"msbuild", b.project, "-nologo", "-getProperty:" + strings.Join(names, ",")}
	if kind != "" {
		args = append(args, "-p:TargetFramework="+b.tfm, "-p:CustomBeforeMicrosoftCommonTargets="+escaped(b.file(kind, "targets")))
	}
	out, err := b.do(b.command(kind, args...), 0)
	if err != nil {
		return nil, fmt.Errorf("%w\nRecording C# needs the .NET SDK 8 or later", err)
	}
	var x struct{ Properties map[string]string }
	if i := strings.IndexByte(out, '{'); i < 0 || json.NewDecoder(strings.NewReader(out[i:])).Decode(&x) != nil {
		return nil, fmt.Errorf("dotnet msbuild said something else than expected:\n%s", ends(out))
	}
	return x.Properties, nil
}

func (b *dotnet) command(kind string, args ...string) *exec.Cmd {
	c := exec.Command(b.exe, args...)
	c.Dir = filepath.Dir(b.project)
	// The SDK leaves empty folders where TMPDIR says
	c.Env = append(os.Environ(), "TMPDIR="+b.tmp, "DOTNET_GENERATE_ASPNET_CERTIFICATE=false", "DOTNET_ADD_GLOBAL_TOOLS_TO_PATH=false", "DOTNET_CLI_UI_LANGUAGE=en", "VSLANG=1033", "DOTNET_NOLOGO=1", "MSBUILDDISABLENODEREUSE=1", "DOTNET_CLI_USE_MSBUILD_SERVER=0", "MSBUILDTERMINALLOGGER=off")
	if kind != "" {
		c.Env = append(c.Env, "CustomAfterDirectoryBuildProps="+b.file(kind, "props"))
	}
	return c
}

// do runs a command and gives what it printed. Without a limit it is a build.
func (b *dotnet) do(c *exec.Cmd, limit time.Duration) (string, error) {
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	var end func()
	if limit > 0 {
		end = b.endHosts
	}
	err := runLimited(c, cmp.Or(limit, max(b.limit, defaultLimit)), end)
	if err != nil && !errors.As(err, new(overdue)) {
		err = fmt.Errorf("dotnet %s failed: %w\n%s", c.Args[1], err, ends(out.String()))
	}
	return out.String(), err
}

func (b *dotnet) file(kind, ext string) string { return filepath.Join(b.out, kind+"."+ext) }

var modern = regexp.MustCompile(`^net(\d+)\.\d+(-.*)?$`)

// framework picks the target to test: the newest that a runtime is installed for.
func (b *dotnet) framework(have, want string) (string, error) {
	all := strings.FieldsFunc(have, func(r rune) bool { return strings.ContainsRune("; \r\n\t", r) })
	if want != "" {
		if !slices.Contains(all, want) {
			return "", fmt.Errorf("%s doesn't target %s, only %s", filepath.Base(b.project), want, strings.Join(all, ", "))
		}
		return want, nil
	}
	out, err := b.do(b.command("", "--list-runtimes"), 0)
	if err != nil {
		return "", err
	}
	best, top := "", -1
	for _, t := range all {
		m := modern.FindStringSubmatch(t)
		if m == nil || !strings.Contains(out, "Microsoft.NETCore.App "+m[1]+".") {
			continue
		}
		v, _ := strconv.Atoi(m[1])
		if v *= 2; m[2] == "" {
			v++ // net9.0 rather than net9.0-windows
		}
		if v > top {
			best, top = t, v
		}
	}
	if best == "" {
		return "", fmt.Errorf("%s targets %s, and no runtime for that is installed. codetrace records on .NET 5 and later", filepath.Base(b.project), strings.Join(all, ", "))
	}
	return best, nil
}

var testKit = regexp.MustCompile(`(?i)Microsoft\.NET\.Test\.Sdk|"xunit|"nunit|"mstest|MSTest\.Sdk|<IsTestProject>\s*true`)
var testsName = regexp.MustCompile(`(?i)tests?\.csproj$`)

// testProject finds the project that has the test.
func testProject(dir, pkg, run string) (string, error) {
	if pkg != "" {
		p := filepath.Join(dir, filepath.FromSlash(pkg))
		if strings.HasSuffix(p, ".csproj") && exists(filepath.Dir(p), filepath.Base(p)) {
			return p, nil
		}
		if l := csprojs(p); len(l) == 1 {
			return l[0], nil
		}
	}
	var all, found, second []string
	texts := map[string][]string{} // by directory of a project
	if err := walkProjects(dir, func(p, _ string) error {
		if strings.HasSuffix(p, ".csproj") {
			all = append(all, p)
		}
		if strings.HasSuffix(p, ".cs") {
			for d := filepath.Dir(p); inside(dir, d); d = filepath.Dir(d) {
				if len(csprojs(d)) > 0 {
					texts[d] = append(texts[d], p)
					break
				}
			}
		}
		return nil
	}); err != nil {
		return "", err
	}
	if pkg != "" {
		for _, p := range all {
			if strings.TrimSuffix(filepath.Base(p), ".csproj") == pkg {
				return p, nil
			}
		}
		return "", fmt.Errorf("-pkg %s is no project in %s. It takes the name of a test project or its path, and @net8.0 behind it picks a target", pkg, dir)
	}
	parts := strings.FieldsFunc(strings.TrimRight(run, "()"), func(r rune) bool { return r == '.' || r == '+' })
	if len(parts) == 0 {
		return "", errors.New("-run names no test")
	}
	declared := func(n string) *regexp.Regexp {
		return regexp.MustCompile(`\b(?:class|record|struct)\s+` + regexp.QuoteMeta(n) + `\b`)
	}
	last := parts[len(parts)-1]
	class, method := declared(last), regexp.MustCompile(`[\s.]`+regexp.QuoteMeta(last)+`\s*[(<]`)
	var of *regexp.Regexp
	if len(parts) > 1 {
		of = declared(parts[len(parts)-2])
	}
	for _, p := range all {
		has, near := false, false
		for _, f := range texts[filepath.Dir(p)] {
			s, err := os.ReadFile(f)
			if err != nil {
				return "", err
			}
			has = has || class.Match(s) || method.Match(s) && (of == nil || of.Match(s))
			near = near || of != nil && of.Match(s) // the method may be in a base class
		}
		if has {
			found = append(found, p)
		} else if near {
			second = append(second, p)
		}
	}
	if found == nil {
		found = second
	}
	if tests := slices.DeleteFunc(slices.Clone(found), func(p string) bool {
		s, _ := os.ReadFile(p)
		return !testKit.Match(s) && !testsName.MatchString(p)
	}); len(tests) > 0 { // what they need may be in Directory.Build.props
		found = tests
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no project in %s has a test like %s. -run takes TestClass, TestClass.Method or Method, and -pkg names the test project", dir, run)
	case 1:
		return found[0], nil
	}
	var names []string
	for _, p := range found {
		if r, err := filepath.Rel(dir, p); err == nil {
			names = append(names, filepath.ToSlash(r))
		}
	}
	return "", fmt.Errorf("several projects may have %s. Name one with -pkg: %s", run, strings.Join(names, ", "))
}

func csprojs(dir string) []string {
	return slices.DeleteFunc(projectsIn(dir), func(p string) bool { return !strings.HasSuffix(p, ".csproj") })
}

// prepare makes the place for a build: the directories of the projects, with links to all that is in
// them, so that a test finds the files it looks for from where its assembly is. Only bin and obj are new.
func (b *dotnet) prepare(kind string) error {
	at := filepath.Join(b.out, kind)
	real := map[string]bool{b.root: true}
	if err := walkProjects(b.root, func(p, _ string) error {
		if x := filepath.Ext(p); x == ".csproj" || x == ".fsproj" || x == ".vbproj" {
			for d := filepath.Dir(p); !real[d] && inside(b.root, d); d = filepath.Dir(d) {
				real[d] = true
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, d := range slices.Sorted(maps.Keys(real)) {
		rel, err := filepath.Rel(b.root, d)
		if err != nil {
			return err
		}
		to := filepath.Join(at, rel)
		if i, err := os.Lstat(to); err == nil && !i.IsDir() {
			os.Remove(to)
		}
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		own := len(projectsIn(d)) > 0
		want := map[string]bool{}
		l, err := os.ReadDir(d)
		if err != nil {
			return err
		}
		for _, e := range l {
			p, n := filepath.Join(d, e.Name()), e.Name()
			if real[p] || n == ".git" || own && (n == "bin" || n == "obj") {
				continue
			}
			want[n] = true
			if s, err := os.Readlink(filepath.Join(to, n)); err == nil && s == p {
				continue
			}
			os.Remove(filepath.Join(to, n))
			if err := os.Symlink(p, filepath.Join(to, n)); err != nil && runtime.GOOS != "windows" { // it needs a right there
				return err
			}
		}
		if l, err = os.ReadDir(to); err != nil {
			return err
		}
		for _, e := range l {
			if e.Type()&fs.ModeSymlink != 0 && !want[e.Name()] {
				os.Remove(filepath.Join(to, e.Name()))
			}
		}
	}
	if hasGit(b.root) { // a sign of where the repository starts, and nothing to work with
		if err := os.MkdirAll(filepath.Join(at, ".git"), 0o700); err != nil {
			return err
		}
	}
	x := strings.NewReplacer("ROOT", xmlText(filepath.ToSlash(b.root)), "AT", xmlText(at), "TMP", xmlText(b.tmp), "OPTIONS", xmlText(b.options))
	targets := csharpTargets
	if kind == "woven" {
		targets += csharpWoven
	}
	return errors.Join(os.WriteFile(b.file(kind, "props"), []byte(x.Replace(csharpProps)), 0o600), os.WriteFile(b.file(kind, "targets"), []byte(x.Replace(targets)+"</Project>\n"), 0o600))
}

func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "%27", "%", "%25", "$", "%24", "@", "%40", ";", "%3B").Replace(s)
}

const csharpProps = `<Project>
  <PropertyGroup>
    <CodetraceRel>$([MSBuild]::MakeRelative('ROOT/', '$(MSBuildProjectDirectory)/'))</CodetraceRel>
    <CodetraceRel Condition="$(CodetraceRel.StartsWith('..'))">.outside/$(MSBuildProjectName)/</CodetraceRel>
    <CodetraceOld>$([MSBuild]::ValueOrDefault('$(BaseIntermediateOutputPath)', 'obj'))/**;$([MSBuild]::ValueOrDefault('$(BaseOutputPath)', 'bin'))/**</CodetraceOld>
    <CodetraceOld Condition="'$(ArtifactsPath)' != ''">$(CodetraceOld);$(ArtifactsPath)/**</CodetraceOld>
    <CodetraceOld Condition="'$(ArtifactsPath)' == '' and '$(UseArtifactsOutput)' == 'true'">$(CodetraceOld);$(_DirectoryBuildPropsBasePath)/artifacts/**</CodetraceOld>
    <BaseIntermediateOutputPath>AT/$(CodetraceRel)obj/</BaseIntermediateOutputPath>
    <MSBuildProjectExtensionsPath>$(BaseIntermediateOutputPath)</MSBuildProjectExtensionsPath>
    <BaseOutputPath>AT/$(CodetraceRel)bin/</BaseOutputPath>
    <UseArtifactsOutput>false</UseArtifactsOutput>
    <ArtifactsPath></ArtifactsPath>
  </PropertyGroup>
</Project>
`

// A project may name directories of its own after all. Then they are changed here, or the build stops.
const csharpTargets = `<Project>
  <PropertyGroup>
    <DefaultItemExcludes>$(DefaultItemExcludes);$(CodetraceOld)</DefaultItemExcludes>
    <CodetraceSub>$(Configuration)/$(TargetFramework)/</CodetraceSub>
    <OutputPath Condition="!$([System.IO.Path]::GetFullPath($([System.IO.Path]::Combine('$(MSBuildProjectDirectory)', '$(OutputPath)'))).StartsWith('AT'))">AT/$(CodetraceRel)bin/$(CodetraceSub)</OutputPath>
    <OutDir Condition="'$(OutDir)' != '' And !$([System.IO.Path]::GetFullPath($([System.IO.Path]::Combine('$(MSBuildProjectDirectory)', '$(OutDir)'))).StartsWith('AT'))">$(OutputPath)</OutDir>
    <IntermediateOutputPath Condition="!$([System.IO.Path]::GetFullPath($([System.IO.Path]::Combine('$(MSBuildProjectDirectory)', '$(IntermediateOutputPath)'))).StartsWith('AT'))">AT/$(CodetraceRel)obj/$(CodetraceSub)</IntermediateOutputPath>
  </PropertyGroup>
  <Target Name="CodetraceCheck" BeforeTargets="PrepareForBuild" Condition="'$(OutDir)' != ''">
    <Error Condition="!$([System.IO.Path]::GetFullPath($([System.IO.Path]::Combine('$(MSBuildProjectDirectory)', '$(OutDir)'))).StartsWith('AT')) Or !$([System.IO.Path]::GetFullPath($([System.IO.Path]::Combine('$(MSBuildProjectDirectory)', '$(IntermediateOutputPath)'))).StartsWith('AT'))"
      Text="codetrace: $(MSBuildProjectName) insists on building into $(OutDir) and $(IntermediateOutputPath), which would change your own build" />
  </Target>
`

const csharpWoven = `  <ItemGroup Condition="'$(MSBuildProjectExtension)' == '.csproj'">
    <Reference Include="codetrace.rt"><HintPath>TMP/codetrace.rt.dll</HintPath><Private>true</Private></Reference>
    <CustomAdditionalCompileInputs Include="OPTIONS" />
  </ItemGroup>
`

// build builds the test project with all it needs, as it is or with the recorder's calls.
func (b *dotnet) build(woven bool) error {
	kind := "plain"
	if woven {
		kind = "woven"
	}
	args := []string{"build", b.project, "-f", b.tfm, "-nologo", "-v:q", "-clp:NoSummary", "-nodeReuse:false", "-p:UseSharedCompilation=false", "-p:CustomBeforeMicrosoftCommonTargets=" + escaped(b.file(kind, "targets")),
		"-p:RunAnalyzers=false", "-p:TreatWarningsAsErrors=false", "-p:NuGetAudit=false", "-p:GeneratePackageOnBuild=false", "-p:EmitCompilerGeneratedFiles=false",
		"-p:DebugType=portable", "-p:DebugSymbols=true", "-p:ContinuousIntegrationBuild=false", "-p:DeterministicSourcePaths=false"}
	if woven {
		roslyn, weave := filepath.Join(b.sdk, "Roslyn", "bincore"), filepath.Join(b.tmp, "codetrace.weave.dll")
		name, s := "csc", "#!/bin/sh\nexec "+shQuoted(b.exe)+" exec "+shQuoted(weave)+" csc "+shQuoted(roslyn)+" "+shQuoted(b.options)+" \"$@\"\n"
		if runtime.GOOS == "windows" {
			name, s = "csc.cmd", "@\""+b.exe+"\" exec \""+weave+"\" csc \""+roslyn+"\" \""+b.options+"\" %*\r\n"
		}
		if err := os.WriteFile(filepath.Join(b.tmp, name), []byte(s), 0o700); err != nil {
			return err
		}
		args = append(args, "-p:CscToolPath="+escaped(b.tmp), "-p:CscToolExe="+name)
	}
	if !woven {
		fmt.Fprintf(os.Stderr, "building %s. What it needs and isn't on this machine yet, dotnet fetches from the project's package sources\n", filepath.Base(b.project))
	}
	return b.whole(kind, func() error {
		if err := b.prepare(kind); err != nil {
			return err
		}
		c := b.command(kind, args...)
		if b.held != nil { // if codetrace is killed, the build goes on, and nobody else may write there until it ends
			c.ExtraFiles = append(c.ExtraFiles, b.held)
		}
		_, err := b.do(c, 0)
		return err
	})
}

func shQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// escaped is a value for -p, in which some characters mean something to MSBuild.
func escaped(s string) string {
	return strings.NewReplacer("%", "%25", ";", "%3B", ",", "%2C", "$", "%24", "@", "%40").Replace(s)
}

// target is the assembly with the test in one of the builds.
func (b *dotnet) target(kind string) (string, error) {
	p := b.asked[kind]
	if p == nil {
		var err error
		if p, err = b.ask(kind, "TargetPath", "IsTestingPlatformApplication", "UseMicrosoftTestingPlatformRunner", "RunSettingsFilePath"); err != nil {
			return "", err
		}
		b.asked[kind] = p
	}
	b.props = p
	if !inside(filepath.Join(b.out, kind), p["TargetPath"]) {
		return "", fmt.Errorf("%s builds into %s, a directory of its own choice, which codetrace leaves alone", filepath.Base(b.project), p["TargetPath"])
	}
	return p["TargetPath"], nil
}

func (b *dotnet) weave(args ...string) (string, error) {
	return b.do(b.command("", append([]string{"exec", filepath.Join(b.tmp, "codetrace.weave.dll")}, args...)...), 0)
}

// choose finds the tests that -run means in the assembly.
func (b *dotnet) choose(dll string) error {
	out, err := b.weave("tests", filepath.Join(b.sdk, "Roslyn", "bincore"), dll, b.name)
	if err != nil {
		return err
	}
	b.pick, b.uses = nil, nil
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if c, m, _ := strings.Cut(strings.TrimRight(l, "\r"), "\t"); c == "ref" {
			b.uses = append(b.uses, m)
		} else if c != "" {
			b.pick = append(b.pick, csharpTest{c, m})
		}
	}
	if len(b.pick) == 0 {
		return fmt.Errorf("%s has no test like %s. -run takes TestClass, TestClass.Method or Method, and -pkg names the test project", filepath.Base(b.project), b.name)
	}
	return nil
}

func (b *dotnet) using(prefix string) bool {
	return slices.ContainsFunc(b.uses, func(s string) bool { return strings.HasPrefix(s, prefix) })
}

var filterMeans = strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)", "&", "\\&", "|", "\\|", "=", "\\=", "!", "\\!", "~", "\\~")

// filter is the expression that VSTest takes, and NUnit's and MSTest's own runners.
func (b *dotnet) filter() string {
	var s []string
	for _, t := range b.pick {
		n := filterMeans.Replace(t.class)
		if t.method == "" {
			s = append(s, "FullyQualifiedName~"+n+".", "FullyQualifiedName~"+n+"\\(")
			continue
		}
		s = append(s, "FullyQualifiedName="+n+"."+t.method, "FullyQualifiedName~"+n+"."+t.method+"\\(")
		if b.using("nunit") { // the arguments of a fixture come between
			s = append(s, "(FullyQualifiedName~"+n+"\\(&Name="+t.method+")", "(FullyQualifiedName~"+n+"\\(&Name~"+t.method+"\\()")
		}
	}
	return strings.Join(s, "|")
}

var nunitAdapter = regexp.MustCompile("(?i)\"NUnit3TestAdapter/(\\d+)\\.(\\d+)")

// where is the choice of tests in NUnit's own language. Its adapter reads VSTest's wrong in some
// versions if a name has a bracket. Those before 3.17 may not know this one.
func (b *dotnet) where(dll string) string {
	deps, _ := os.ReadFile(strings.TrimSuffix(dll, ".dll") + ".deps.json")
	m := nunitAdapter.FindSubmatch(deps)
	if m == nil {
		return ""
	}
	major, _ := strconv.Atoi(string(m[1]))
	minor, _ := strconv.Atoi(string(m[2]))
	if major < 3 || major == 3 && minor < 17 {
		return ""
	}
	var s []string
	for _, t := range b.pick {
		w := "class == '" + t.class + "'"
		if t.method != "" {
			w = "(" + w + " and method == '" + t.method + "')"
		}
		s = append(s, w)
	}
	return strings.Join(s, " or ")
}

// how gives the arguments of dotnet that run the test in an assembly.
func (b *dotnet) how(dll string) []string {
	v3 := b.using("xunit.v3")
	adapters, _ := filepath.Glob(filepath.Join(filepath.Dir(dll), "*.[tT]est[aA]dapter.dll"))
	platform := b.props["IsTestingPlatformApplication"] == "true"
	if v3 { // it has a runner of its own as well
		platform = b.props["UseMicrosoftTestingPlatformRunner"] == "true"
	}
	if !platform && (!v3 || adapters != nil) {
		args := []string{"exec", filepath.Join(b.sdk, "vstest.console.dll"), dll, "--TestCaseFilter:" + b.filter(), "--logger:console;verbosity=normal"}
		if s := b.props["RunSettingsFilePath"]; s != "" {
			args = append(args, "--Settings:"+s)
		}
		if where := b.where(dll); where != "" {
			args = append(slices.DeleteFunc(args, func(a string) bool { return strings.HasPrefix(a, "--TestCaseFilter:") }), "--", "NUnit.Where="+where)
		}
		return args
	}
	args := []string{"exec", dll}
	if where := b.where(dll); where != "" && b.props["RunSettingsFilePath"] == "" {
		p := filepath.Join(b.tmp, "nunit.runsettings")
		must(os.WriteFile(p, []byte("<RunSettings><NUnit><Where>"+html.EscapeString(where)+"</Where></NUnit></RunSettings>"), 0o600))
		return append(args, "--settings", p, "--no-progress", "--no-ansi")
	}
	if !v3 {
		return append(args, "--filter", b.filter(), "--no-progress", "--no-ansi")
	}
	class, method := "-class", "-method"
	if platform {
		class, method = "--filter-class", "--filter-method"
		args = append(args, "--no-progress", "--no-ansi")
	}
	for _, t := range b.pick {
		if t.method == "" {
			args = append(args, class, t.class)
		} else {
			args = append(args, method, t.class+"."+t.method)
		}
	}
	return args
}

var testTotal = regexp.MustCompile(`(?im)\b(?:total tests|total): *(\d+)\b`)
var testFailed = regexp.MustCompile(`(?im)\b(?:failed|errors): *([1-9]\d*)\b`)
var testSkipped = regexp.MustCompile(`(?im)\bskipped: *(\d+)\b`)

// run runs the test. With wrap another program starts it.
func (b *dotnet) run(kind string, wrap func(dll string, args []string) []string, env ...string) (x said, err error) {
	dll, err := b.target(kind)
	if err != nil {
		return x, err
	}
	if b.pick == nil {
		if err := b.choose(dll); err != nil {
			return x, err
		}
	}
	args := b.how(dll)
	own := args[1] == dll // the test is the program itself
	if wrap != nil {
		args = wrap(dll, args)
	}
	c := b.command("", args...)
	c.Dir = filepath.Dir(dll)
	c.Env = slices.DeleteFunc(c.Env, func(s string) bool { return s == "TMPDIR="+b.tmp }) // the test sees the one it always does
	c.Env = append(append(c.Env, "VSTEST_TESTHOST_SHUTDOWN_TIMEOUT=60000", "TESTINGPLATFORM_TELEMETRY_OPTOUT=1"), env...)
	out, err := b.do(c, b.limit)
	if errors.As(err, new(overdue)) {
		return x, err
	}
	totals := testTotal.FindAllStringSubmatch(out, -1)
	total := 0
	for _, m := range totals {
		n, _ := strconv.Atoi(m[1])
		total += n
	}
	text := out
	if _, s, ok := strings.Cut(out, "Starting test execution, please wait..."); ok {
		text = s
	}
	text = strings.TrimSpace(strings.ReplaceAll(ends(text), filepath.Join(b.out, kind), b.root))
	x = said{Test: "passed", Output: text, Failed: failedTests(out)}
	shown := text
	if b.quiet {
		shown = heldBack
	}
	switch skipped := testSkipped.FindStringSubmatch(out); {
	case total == 0 && (strings.Contains(out, "Test host process crashed") || own && len(totals) == 0 && !strings.Contains(out, "You must install or update .NET")):
		x.Test, x.Message = "failed", "The test ended its process, by a crash or by itself."
	case total == 0:
		return x, fmt.Errorf("no test ran for %s:\n%s", b.name, shown)
	case skipped != nil && skipped[1] == strconv.Itoa(total):
		return x, fmt.Errorf("%s is skipped:\n%s", b.name, shown)
	case testFailed.MatchString(out) || err != nil && wrap == nil:
		x.Test = "failed"
		for _, r := range testWhy {
			if m := r.FindStringSubmatch(text); m != nil {
				x.Message = strings.TrimSpace(m[1])
				break
			}
		}
	}
	return x, nil
}

// testWhy finds what the first test that failed said, as VSTest, xUnit's own runner and .NET's tell it.
var testWhy = []*regexp.Regexp{
	regexp.MustCompile(`(?s)Error Message:\s*\n(.*?)\n\s*Stack Trace:`),
	regexp.MustCompile(`(?s) \[FAIL\]\r?\n(.*?)\n\s*Stack Trace:`),
	regexp.MustCompile(`(?sm)^failed [^\n]*\n(.*?)\n\s*at `),
}

var testNames = []*regexp.Regexp{
	regexp.MustCompile(`(?m)^ *[Ff]ailed (\S.*?)(?: [\[(][^\[\]()]*[\])])?\r?$`), // VSTest and .NET's own runner
	regexp.MustCompile(`(?m)^ *(\S.*?) \[FAIL\]\r?$`),                            // xUnit's
}

// failedTests are the names of the tests that failed, as far as the runner tells.
func failedTests(out string) (names []string) {
	for _, r := range testNames {
		for _, m := range r.FindAllStringSubmatch(out, -1) {
			if !strings.HasPrefix(m[1], "[xUnit.net") && !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
		}
		if names != nil {
			break
		}
	}
	return names
}

// endHosts asks the processes that record to end, so that they write down what they have.
func (b *dotnet) endHosts() {
	names, _ := filepath.Glob(filepath.Join(b.raw, "*.pid"))
	var pids []int
	for _, n := range names {
		n = strings.TrimSuffix(filepath.Base(n), ".pid")
		_, s, _ := strings.Cut(n, "-")
		if pid, err := strconv.Atoi(s); err == nil && pid > 1 && !exists(b.raw, n+".end") {
			pids = append(pids, pid)
			end(pid)
		}
	}
	for i := 0; i < 50 && slices.ContainsFunc(pids, alive); i++ {
		time.Sleep(200 * time.Millisecond)
	}
}

// shown is the command a person would type.
func (b *dotnet) shown() string {
	s, f := "dotnet test", b.name
	if p, err := filepath.Rel(b.dir, filepath.Dir(b.project)); err == nil && p != "." {
		s += " " + filepath.ToSlash(p)
	}
	if len(b.pick) == 1 {
		f = strings.TrimSuffix(b.pick[0].class+"."+b.pick[0].method, ".")
	}
	return s + " --filter FullyQualifiedName~" + f
}

// ---- Coverlet, the independent witness

const coverletVersion, coverletSum = "10.1.1", "8b24ba7e593aa85e155a016460af950cab5af3e434b6b6f979516923afad7f54"

// coverlet unpacks Coverlet's command line tool. It is fetched once, from nuget.org or the mirror
// in CODETRACE_NUGET, and kept in the user's cache.
func coverlet(tmp string) (string, error) {
	dir, err := cached("coverlet-" + coverletVersion)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "coverlet.console.nupkg")
	b, err := os.ReadFile(p)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != coverletSum {
		url := strings.TrimSuffix(cmp.Or(os.Getenv("CODETRACE_NUGET"), "https://api.nuget.org/v3-flatcontainer"), "/") + "/coverlet.console/" + coverletVersion + "/coverlet.console." + coverletVersion + ".nupkg"
		fmt.Fprintln(os.Stderr, "fetching", url)
		if b, err = fetch(url); err != nil {
			return "", err
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != coverletSum {
			return "", fmt.Errorf("%s isn't the file that was expected", url)
		}
		t := fmt.Sprintf("%s.%d", p, os.Getpid()) // another recording may be reading it
		if err := errors.Join(os.WriteFile(t, b, 0o600), os.Rename(t, p)); err != nil {
			os.Remove(t)
			return "", err
		}
	}
	to := filepath.Join(tmp, "coverlet")
	return to, unzip(b, "tools/net8.0/any/", to)
}

// unzip writes the files below a directory of a zip.
func unzip(b []byte, in, to string) error {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	for _, f := range z.File {
		n, ok := strings.CutPrefix(f.Name, in)
		if !ok || strings.HasSuffix(n, "/") || !filepath.IsLocal(n) {
			continue
		}
		s, err := fs.ReadFile(z, f.Name)
		if err != nil {
			return err
		}
		p := filepath.Join(to, filepath.FromSlash(n))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, s, 0o600)); err != nil {
			return err
		}
	}
	return nil
}

type csharpPoint struct {
	file      string
	line, col int
}
type csharpHit struct {
	csharpPoint
	hits int
}

// covered runs the untouched test and counts how often each of its statements ran. Coverlet counts by
// line, so first every statement gets a line of its own, in the debug information only.
func (b *dotnet) covered(tool string) (cov []csharpHit, x said, err error) {
	dll, err := b.target("plain")
	if err != nil {
		return nil, x, err
	}
	if err := b.choose(dll); err != nil {
		return nil, x, err
	}
	kept := map[string][]byte{}
	dlls, _ := filepath.Glob(filepath.Join(filepath.Dir(dll), "*.dll"))
	dlls = slices.DeleteFunc(dlls, func(p string) bool {
		pdb := strings.TrimSuffix(p, ".dll") + ".pdb"
		a, err1 := os.ReadFile(p)
		s, err2 := os.ReadFile(pdb)
		if err1 != nil || err2 != nil {
			return true
		}
		kept[p], kept[pdb] = a, s
		return false
	})
	restore := func() (err error) {
		for f, s := range kept {
			err = errors.Join(err, os.WriteFile(f, s, 0o600))
		}
		return err
	}
	mark := filepath.Join(b.out, "plain.unfinished")
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		return nil, x, err
	}
	defer func() {
		// A run that was stopped leaves Coverlet's own copies, and only the program that it changed names them.
		for p := range kept {
			if s, _ := os.ReadFile(p); filepath.Ext(p) == ".dll" {
				name := strings.TrimSuffix(filepath.Base(p), ".dll")
				if m := regexp.MustCompile(regexp.QuoteMeta(name) + `_[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`).Find(bytes.ReplaceAll(s, []byte{0}, nil)); m != nil {
					for _, ext := range []string{"", ".dll", ".pdb"} {
						os.Remove(filepath.Join(os.TempDir(), string(m)+ext))
					}
				}
			}
		}
		if err = errors.Join(err, restore()); err == nil {
			err = os.Remove(mark)
		}
	}()
	out, err := b.weave(append([]string{"number", tool, b.options}, dlls...)...)
	if err != nil {
		return nil, x, err
	}
	where := map[string]map[int]csharpPoint{} // by module and file, then by the new line
	module, names := "", []string{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimRight(l, "\r"), "\t", 4)
		if len(f) == 3 && f[0] == "module" {
			module, names = f[2], append(names, f[1])
		} else if len(f) == 4 {
			k, _ := strconv.Atoi(f[0])
			line, _ := strconv.Atoi(f[1])
			col, _ := strconv.Atoi(f[2])
			in := module + "\t" + f[3]
			if where[in] == nil {
				where[in] = map[int]csharpPoint{}
			}
			where[in][k] = csharpPoint{f[3], line, col}
		}
	}
	report := filepath.Join(b.tmp, "coverage.json")
	x, err = b.run("plain", func(dll string, args []string) []string {
		var line []string
		for _, a := range args {
			line = append(line, inLine(a))
		}
		w := []string{"exec", "--roll-forward", "LatestMajor", filepath.Join(tool, "coverlet.console.dll"), dll, "--target", b.exe, "--targetargs", strings.Join(line, " "), "--format", "json", "--output", report, "--include-test-assembly"}
		for _, n := range names {
			w = append(w, "--include", "["+n+"]*")
		}
		return w
	})
	if err != nil {
		return nil, x, err
	}
	if x.Test == "failed" { // it may look at line numbers itself
		if err := restore(); err != nil {
			return nil, x, err
		}
		if x, err = b.run("plain", nil); err != nil {
			return nil, x, err
		}
	}
	var all map[string]map[string]map[string]map[string]struct{ Lines map[string]int }
	s, err := os.ReadFile(report)
	if err == nil {
		err = json.Unmarshal(s, &all)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "note: the recording isn't checked against Coverlet: %v\n", err)
		return nil, x, nil
	}
	cov = []csharpHit{}
	for m, fs := range all {
		for f, classes := range fs {
			for _, methods := range classes {
				for _, l := range methods {
					for k, n := range l.Lines {
						i, _ := strconv.Atoi(k)
						if p, ok := where[m+"\t"+f][i]; ok {
							cov = append(cov, csharpHit{p, n})
						}
					}
				}
			}
		}
	}
	return cov, x, nil
}

var slashes = regexp.MustCompile(`(\\*)("|$)`)

// inLine is an argument in a line of them, as .NET takes it apart on every system.
func inLine(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return "\"" + slashes.ReplaceAllStringFunc(s, func(m string) string {
		n := strings.TrimSuffix(m, "\"")
		if n == m {
			return n + n
		}
		return n + n + "\\\""
	}) + "\""
}
