package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// Language is all that the core and the page have to know about one. ADAPTERS.md describes the part
// that a program can leave in language.json. The rest widens what a review may do, so only what is built in has it.
type Language struct {
	Lang
	Detect     []string `json:"detect"`     // names of its build files, such as go.mod or *.csproj
	Made       []Made   `json:"made"`       // directories that a build makes
	Apart      []string `json:"apart"`      // directories whose source isn't the module's
	Generated  string   `json:"generated"`  // regexp that only finds something in files that a program wrote
	MadeFiles  []string `json:"madeFiles"`  // regexps of the paths of such files, if nothing in them says it
	BuildFiles []string `json:"buildFiles"` // regexps of paths, from the start of a name to the end
	BuildTexts []string `json:"buildTexts"` // regexps that find something in a build file, whatever its name
	TestFiles  []string `json:"testFiles"`

	plainEnv, toldEnv []string                             // names of variables that a proof gets, and those that the review tells of
	flows             bool                                 // its adapter tells where values come from, see flow.go
	setEnv            map[string]string                    // those that it needs when they aren't set
	env               func(k, v string) (string, bool)     // what of a variable is passed on
	settings          func(dir string) map[string]string   // what else decides how it builds
	elsewhere         func(name string, b []byte) []string // paths outside of its directory that a build file names
}

// Made is a directory's name, and the build files that it is next to or, with In, that are in it. Without any the name is enough.
type Made struct {
	Name   string   `json:"name"` // * is any
	Beside []string `json:"beside,omitempty"`
	In     []string `json:"in,omitempty"`
}

func (m Made) is(dir string) bool {
	ok, _ := path.Match(m.Name, filepath.Base(dir))
	return ok && (m.Beside == nil || exists(filepath.Dir(dir), m.Beside...)) && (m.In == nil || exists(dir, m.In...))
}

// known are the languages that are built in.
var known = sync.OnceValue(func() (ls []Language) {
	for _, a := range adapters {
		l, err := a.language()
		must(err)
		ls = append(ls, l)
	}
	return
})

// all puts together what every known language says, and what is said of those that nobody has an adapter for yet.
func all(more string, of func(Language) []string) string {
	s := []string{more}
	for _, l := range known() {
		s = append(s, of(l)...)
	}
	return strings.Join(slices.DeleteFunc(s, func(x string) bool { return x == "" }), "|")
}

func inPath(names string) string { return "(^|/)(" + names + ")$" }

// Build files decide which code runs, so a proof can't bring its own.
var buildFile = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile("(?i)" + inPath(all("package(-lock)?\\.json|yarn\\.lock|pnpm-[^/]*\\.yaml|\\.npmrc|\\.yarnrc[^/]*|\\.pnp\\.[^/]*|bun\\.lockb?|deno\\.(jsonc?|lock)|[jt]sconfig[^/]*\\.json|\\.(babel|swc|mocha)rc[^/]*|node_modules/.*|[^/]*\\.config\\.[cm]?[jt]s|"+
		"cargo\\.(toml|lock)|build\\.rs|\\.cargo/.*|rust-toolchain(\\.toml)?|pyproject\\.toml|setup\\.(py|cfg)|(conftest|sitecustomize|usercustomize|noxfile)\\.py|"+
		"\\.?pytest\\.(ini|toml)|tox\\.(ini|toml)|[^/]*\\.(pth|pyc|egg-link)|pyvenv\\.cfg|\\.python-version|\\.coveragerc|pipfile(\\.lock)?|(poetry|uv|pdm)\\.lock|requirements[^/]*\\.txt|"+
		"gemfile(\\.lock)?|\\.rspec|[^/]*\\.gemspec|composer\\.(json|lock)|[^/]*\\.(csproj|sln|cabal)|makefile|cmakelists\\.txt|build(\\.bazel)?|workspace|\\.git/.*|\\.git",
		func(l Language) []string { return l.BuildFiles })))
})

// A build can take such a file by any name: MSBuild's projects, which begin with <Project. A document type can hide that.
var buildText = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(all(`(?s)\A\s*(?:(?:<\?.*?\?>|<!--.*?-->)\s*)*(?:<|<!DOCTYPE\b.*<)(?:[\pL_][\pL\pN_.-]*:)?Project\b`, func(l Language) []string { return l.BuildTexts }))
})

// builds tells whether a file decides which code runs, by its name or by what is in it.
func builds(c Change, names, texts *regexp.Regexp) bool {
	return names != nil && names.MatchString(c.File) || texts != nil && texts.MatchString(plainText(c.Data))
}

// plainText is a file as a program reads it that knows UTF-16 and UTF-32, without the byte order mark.
func plainText(b []byte) string {
	at := func(k int) byte { // 0 only where it is
		if k < len(b) {
			return b[k]
		}
		return 1
	}
	wide, little := 1, false
	switch {
	case at(0) == 0xff && at(1) == 0xfe, at(0) != 0 && at(1) == 0:
		if wide, little = 2, true; at(2) == 0 && at(3) == 0 {
			wide = 4
		}
	case at(0) == 0 && at(1) == 0:
		wide = 4
	case at(0) == 0xfe && at(1) == 0xff, at(0) == 0:
		wide = 2
	}
	s := string(b)
	if wide > 1 {
		var rs []rune
		for ; len(b) >= wide; b = b[wide:] {
			r := rune(0)
			for k := range wide {
				if little {
					r |= rune(b[k]) << (8 * k)
				} else {
					r = r<<8 | rune(b[k])
				}
			}
			rs = append(rs, r)
		}
		s = string(rs)
	}
	return strings.TrimPrefix(s, "\xef\xbb\xbf")
}

// Tests say what is right, so a fix can't change them.
var testFile = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(inPath(all("testdata/.*|tests?/.*|__(tests|snapshots|mocks|fixtures)__/.*|conftest\\.py|\\.?pytest\\.(ini|toml)|[^/]*_(test|spec)\\.[^/]+|test_[^/]+\\.py|[^/]*(Test|Tests|IT|Spec)\\.(scala|groovy|cs)|[^/]*\\.(test|spec)\\.[^/]+",
		func(l Language) []string { return l.TestFiles })))
})

// tests tells whether a file is a test or its data.
func (l Lang) tests(file string) bool {
	return testFile().MatchString(file) || l.Tests != nil && regexp.MustCompile(inPath(strings.Join(l.Tests, "|"))).MatchString(file)
}

// allows tells whether a proof in this language may bring the changes. What is built in was asked before, in snapshot.fit.
func (l Language) allows(changes []Change) error {
	for _, c := range changes {
		var paths, texts *regexp.Regexp
		names, why := l.BuildFiles, "decides which code is built, so a proof can't add it"
		if c.Fix {
			names, why = l.TestFiles, "is a test or its data. A fix changes the code, the test must be the same with and without it"
		} else if l.BuildTexts != nil {
			texts = regexp.MustCompile(strings.Join(l.BuildTexts, "|"))
		}
		if names != nil {
			paths = regexp.MustCompile("(?i)" + inPath(strings.Join(names, "|")))
		}
		if builds(c, paths, texts) {
			return fmt.Errorf("%s %s", c.File, why)
		}
	}
	return nil
}

func (l Language) check() error {
	if l.ID == "" || l.Name == "" || l.PkgSep == "" || l.Task == "" || l.Panicked == "" {
		return fmt.Errorf("it needs id, name, pkgSep, task and panicked")
	}
	for _, s := range slices.Concat(l.BuildFiles, l.BuildTexts, l.TestFiles, l.MadeFiles, []string{l.Generated}) {
		if _, err := regexp.Compile(s); err != nil {
			return err
		}
	}
	return l.Lang.check()
}

// exists tells whether dir has a file with one of these names, in which * stands for anything.
func exists(dir string, names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool {
		found := []string{filepath.Join(dir, n)}
		if strings.Contains(n, "*") {
			es, _ := os.ReadDir(dir)
			found = nil
			for _, e := range es {
				if ok, _ := path.Match(n, e.Name()); ok {
					found = append(found, filepath.Join(dir, e.Name()))
				}
			}
		}
		return slices.ContainsFunc(found, func(p string) bool {
			s, err := os.Stat(p)
			return err == nil && !s.IsDir()
		})
	})
}

// sources lists the module's own files in the language, but not those that skip matches.
func (l Language) sources(dir string, skip *regexp.Regexp) (files []string, err error) {
	files, _, err = l.split(dir, skip)
	return
}

// split also lists those that a recording with this skip leaves out: skipped or generated.
func (l Language) split(dir string, skip *regexp.Regexp) (files, left []string, err error) {
	var generated, made *regexp.Regexp
	if l.MadeFiles != nil {
		made = regexp.MustCompile("(?i)" + inPath(strings.Join(l.MadeFiles, "|")))
	}
	if l.Generated != "" {
		generated = regexp.MustCompile(l.Generated)
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n := d.Name()
		if d.IsDir() {
			if p != dir && (n[0] == '.' || n == "node_modules" || slices.Contains(l.Apart, n) || slices.ContainsFunc(l.Made, func(m Made) bool { return m.is(p) })) {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if _, ok := l.Syntax[strings.TrimPrefix(filepath.Ext(n), ".")]; !ok || strings.ContainsAny(p, "\n\t") || strings.Contains(rel, "\\") {
			return nil
		}
		out := skip != nil && skip.MatchString(rel) || made != nil && made.MatchString(rel)
		if i, err := os.Stat(p); err != nil || !i.Mode().IsRegular() {
			return nil // a link that leads nowhere
		}
		if generated != nil && !out {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out = generated.Match(b)
		}
		if out {
			left = append(left, rel)
		} else {
			files = append(files, rel)
		}
		return nil
	})
	return files, left, err
}

// portable writes a regexp so that it means the same in Java, .NET, Python and JavaScript as it does here, where
// case doesn't matter, \w and \b are about ASCII, and $ is the very end. The runtime that hides values has only its
// own engine, and must not find less than was asked for. Those go back when they fail, so what can take them forever is refused.
func portable(s string) (string, error) {
	re, err := syntax.Parse("(?i)"+s, syntax.Perl)
	if err != nil {
		return "", fmt.Errorf("-redact: %w", err)
	}
	re = unanchored(re)
	const word, any = "[0-9A-Za-z_]", "[\\s\\S]"
	var b strings.Builder
	sign := func(r rune) {
		if r < 0x80 && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		} else if fmt.Fprintf(&b, "\\u%04x", r); r > 0xffff && err == nil {
			err = fmt.Errorf("-redact %s: signs above U+FFFF aren't the same in every language, and \\p{…} has some", s)
		}
	}
	class := func(rs []rune) {
		if len(rs) == 2 && rs[0] == 0 && rs[1] == unicode.MaxRune {
			b.WriteString(any)
			return
		}
		b.WriteByte('[')
		if rs[len(rs)-1] == unicode.MaxRune { // all but a few
			b.WriteByte('^')
			out := []rune{}
			for i, next := 0, rune(0); i < len(rs); i += 2 {
				if rs[i] > next {
					out = append(out, next, rs[i]-1)
				}
				next = rs[i+1] + 1
			}
			rs = out
		}
		for i := 0; i < len(rs); i += 2 {
			if sign(rs[i]); rs[i+1] > rs[i] {
				b.WriteByte('-')
				sign(rs[i+1])
			}
		}
		b.WriteByte(']')
	}
	fixed := map[syntax.Op]string{
		syntax.OpNoMatch: "(?!)", syntax.OpEmptyMatch: "(?:)", syntax.OpAnyChar: any, syntax.OpAnyCharNotNL: "[^\\n]",
		syntax.OpBeginText: "(?<!" + any + ")", syntax.OpEndText: "(?!" + any + ")", syntax.OpBeginLine: "(?<![^\\n])", syntax.OpEndLine: "(?![^\\n])",
		syntax.OpWordBoundary:   "(?:(?<=" + word + ")(?!" + word + ")|(?<!" + word + ")(?=" + word + "))",
		syntax.OpNoWordBoundary: "(?:(?<=" + word + ")(?=" + word + ")|(?<!" + word + ")(?!" + word + "))",
	}
	var put func(re *syntax.Regexp, repeated bool)
	put = func(re *syntax.Regexp, repeated bool) {
		if t, ok := fixed[re.Op]; ok {
			b.WriteString(t)
			return
		}
		most, more := 0, ""
		switch re.Op {
		case syntax.OpLiteral:
			for _, r := range re.Rune {
				same := []rune{r}
				for x := unicode.SimpleFold(r); x != r && re.Flags&syntax.FoldCase != 0; x = unicode.SimpleFold(x) {
					same = append(same, x)
				}
				if len(same) == 1 {
					sign(r)
					continue
				}
				b.WriteByte('[')
				for _, x := range same {
					sign(x)
				}
				b.WriteByte(']')
			}
			return
		case syntax.OpCharClass:
			class(re.Rune)
			return
		case syntax.OpStar:
			most, more = -1, "*"
		case syntax.OpPlus:
			most, more = -1, "+"
		case syntax.OpQuest:
			most, more = 1, "?"
		case syntax.OpRepeat:
			if most, more = re.Max, fmt.Sprintf("{%d,%d}", re.Min, re.Max); re.Max < 0 {
				more = fmt.Sprintf("{%d,}", re.Min)
			}
		}
		if choice := re.Op == syntax.OpAlternate || more != "" && (re.Op != syntax.OpRepeat || re.Min != re.Max); choice && repeated && err == nil {
			err = fmt.Errorf("-redact %s: a repeat or an | within a repeat can take forever on some names, such as (a+)+. Write it without", s)
		}
		b.WriteString("(?:")
		for i, x := range re.Sub {
			if i > 0 && re.Op == syntax.OpAlternate {
				b.WriteByte('|')
			}
			put(x, repeated || most < 0 || most > 1)
		}
		b.WriteString(")" + more)
	}
	if put(re, false); err == nil && slow(re) {
		err = fmt.Errorf("-redact %s: two repeats that can match the same characters, with nothing between them that parts them, can take very long on some names, such as \\w*\\w*-key or a.*b.*c. Write it with one", s)
	}
	return b.String(), err
}

// unanchored leaves out what a search does anyway: .* at the start and at the end.
func unanchored(re *syntax.Regexp) *syntax.Regexp {
	rest := func(x *syntax.Regexp) bool {
		return x.Op == syntax.OpStar && (x.Sub[0].Op == syntax.OpAnyChar || x.Sub[0].Op == syntax.OpAnyCharNotNL)
	}
	switch re.Op {
	case syntax.OpAlternate, syntax.OpCapture:
		for i := range re.Sub {
			re.Sub[i] = unanchored(re.Sub[i])
		}
	case syntax.OpConcat:
		for len(re.Sub) > 1 && rest(re.Sub[0]) {
			re.Sub = re.Sub[1:]
		}
		for len(re.Sub) > 1 && rest(re.Sub[len(re.Sub)-1]) {
			re.Sub = re.Sub[:len(re.Sub)-1]
		}
		if len(re.Sub) == 1 {
			return unanchored(re.Sub[0])
		}
	}
	return re
}

// chunk is a part of a regexp, in order: what it can match, whether it has to match something, and how it repeats.
type chunk struct {
	has       []rune // ranges
	must      bool
	many, opt bool // any number of times, or once at most
}

// slow tells whether two repeats can share out the same text in many ways.
func slow(re *syntax.Regexp) bool {
	for _, x := range re.Sub {
		if slow(x) {
			return true
		}
	}
	if re.Op != syntax.OpConcat {
		return false
	}
	ps := pieces(re)
	for i, p := range ps {
		for _, q := range ps[i+1:] {
			if (p.many && q.many || p.opt && q.opt) && overlap(p.has, q.has) {
				return true
			}
			if q.must && !overlap(p.has, q.has) {
				break
			}
		}
	}
	return false
}

func pieces(re *syntax.Regexp) (ps []chunk) {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			p := chunk{has: []rune{r, r}, must: true}
			for x := unicode.SimpleFold(r); x != r && re.Flags&syntax.FoldCase != 0; x = unicode.SimpleFold(x) {
				p.has = append(p.has, x, x)
			}
			ps = append(ps, p)
		}
	case syntax.OpCharClass:
		ps = []chunk{{has: re.Rune, must: true}}
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		ps = []chunk{{has: []rune{0, unicode.MaxRune}, must: true}}
	case syntax.OpConcat, syntax.OpCapture:
		for _, x := range re.Sub {
			ps = append(ps, pieces(x)...)
		}
	case syntax.OpAlternate, syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		all := chunk{must: re.Op == syntax.OpAlternate || re.Op == syntax.OpPlus || re.Op == syntax.OpRepeat && re.Min > 0, opt: re.Op == syntax.OpQuest}
		all.many = re.Op == syntax.OpStar || re.Op == syntax.OpPlus || re.Op == syntax.OpRepeat && re.Min != re.Max
		for _, x := range re.Sub {
			has := false
			for _, p := range pieces(x) {
				all.has, all.many, all.opt, has = append(all.has, p.has...), all.many || p.many, all.opt || p.opt, has || p.must
			}
			all.must = all.must && has
		}
		ps = []chunk{all}
	}
	return
}

func overlap(a, b []rune) bool {
	for i := 0; i < len(a); i += 2 {
		for j := 0; j < len(b); j += 2 {
			if a[i] <= b[j+1] && b[j] <= a[i+1] {
				return true
			}
		}
	}
	return false
}
