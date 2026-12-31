package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The programs of these tests take all their numbers from the constants S0 to S61. While they are recorded each of them is
// 1, so no value tells one from another. Then they run again with a bit of its own for each, and as they only copy and |
// what they have, each result says which of the constants are in it. codetrace has to name those, or say that it doesn't know.

// A test can also have calls* functions, which call several functions of the package on what they share, as tests do, and note
// what each returned. The constants from S50 on are for the tests alone, so what has them comes from outside.
var truthCalls = regexp.MustCompile(`(?m)^func (calls\w*)\(note func\(string, int\)\) \{`)

var truthFn = regexp.MustCompile(`(?m)^func ([A-Z]\w*)\(\) (?:int|\(r int\)) \{`)

// truthModule writes the packages, each with a test that notes what its functions return and what probe(ID, value) got.
func truthModule(t *testing.T, pkgs map[string]map[string]string) (dir string, truth map[string]int) {
	t.Helper()
	dir = t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(dir, p)
		must(os.MkdirAll(filepath.Dir(p), 0o700))
		must(os.WriteFile(p, []byte(s), 0o600))
	}
	put("go.mod", "module truth\n\ngo 1.25\n")
	numbers := func(shift bool) {
		for p := range pkgs {
			var b strings.Builder
			fmt.Fprintf(&b, "package %s\n\nconst (\n", p)
			for i := range 62 {
				n := 1
				if shift {
					n <<= i
				}
				fmt.Fprintf(&b, "\tS%d = %d\n", i, n)
			}
			put(p+"/numbers.go", b.String()+")\n\nvar noted = make(chan [2]int, 1<<17)\n\nfunc probe(id, v int) int {\n\tnoted <- [2]int{id, v}\n\treturn v\n}\n"+
				"\nfunc probeS(id int, s []int) {\n\tv := 0\n\tfor _, x := range s {\n\t\tv |= x\n\t}\n\tnoted <- [2]int{id, v}\n}\n"+
				"\nfunc probeA(id int, a [2]int) { noted <- [2]int{id, a[0] | a[1]} }\n")
		}
	}
	for p, files := range pkgs {
		var b strings.Builder
		fmt.Fprintf(&b, "package %s\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestAll(t *testing.T) {\n\tout, nth := \"\", map[int]int{}\n"+
			"\tadd := func(name string, v int) { out += fmt.Sprintf(\"%s.%%s %%d\\n\", name, v) }\n"+
			"\ttimes := map[string]int{}\n\tnote := func(name string, v int) {\n\t\tadd(fmt.Sprintf(\"%%s/%%d\", name, times[name]), v)\n\t\ttimes[name]++\n\t}\n\t_ = note\n", p, p)
		for name, s := range files {
			put(p+"/"+name, s)
			for _, m := range truthFn.FindAllStringSubmatch(s, -1) {
				fmt.Fprintf(&b, "\tadd(%q, %s())\n", m[1], m[1])
			}
			for _, m := range truthCalls.FindAllStringSubmatch(s, -1) {
				fmt.Fprintf(&b, "\t%s(note)\n", m[1])
			}
		}
		put(p+"/all_test.go", b.String()+"\tclose(noted)\n\tfor x := range noted {\n\t\tout += fmt.Sprintf(\""+p+".probe%d/%d %d\\n\", x[0], nth[x[0]], x[1])\n\t\tnth[x[0]]++\n\t}\n\tif d := os.Getenv(\"TRUTH\"); d != \"\" {\n\t\tos.WriteFile(d+\"/"+p+"\", []byte(out), 0o600)\n\t}\n}\n")
	}
	numbers(true)
	at := t.TempDir()
	c := exec.Command("go", "test", "-count=1", "./...")
	c.Dir, c.Env = dir, append(os.Environ(), "TRUTH="+at)
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	truth = map[string]int{}
	for p := range pkgs {
		b, err := os.ReadFile(filepath.Join(at, p))
		must(err)
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			k, v, _ := strings.Cut(l, " ")
			truth[k], err = strconv.Atoi(v)
			must(err)
		}
	}
	numbers(false)
	return dir, truth
}

// judged compares what codetrace says with the truth. wrong has a line for each answer that names a constant that isn't in
// the value, or lacks one without saying that something is unknown. unknown has the reasons, by what they are about.
func judged(tr *Trace, truth map[string]int) (good int, unknown map[string]string, wrong []string) {
	o := tr.origins()
	unknown = map[string]string{}
	nth := map[string]int{}
	for i, n := range tr.Nodes {
		name := o.name(i)
		s := valueSpot{'o', i, 0, 0, ""}
		if strings.HasPrefix(lastName(name), "probe") {
			k := strings.TrimRight(name, "AS") + n.In[0]
			name = fmt.Sprint(k, "/", nth[k])
			nth[k]++
			s = valueSpot{'i', i, 1, 0, ""}
		} else if n.Up >= 0 && !n.Past || len(n.Out) != 1 {
			continue
		} else if _, ok := truth[name]; !ok {
			nth[name]++
			name = fmt.Sprint(name, "/", nth[name]-1)
		}
		v, ok := truth[name]
		if !ok {
			continue
		}
		var want, got, other []string
		for k := range 62 {
			if v>>k&1 == 1 {
				want = append(want, fmt.Sprint("S", k))
			}
		}
		// What a whole list was made with can have been changed before it was used, which the answer says at that step.
		why, seen, sure, outside := "", map[int]bool{}, []string{}, false
		var walk func(i int, whole bool)
		walk = func(i int, whole bool) {
			if seen[i] {
				return
			}
			seen[i] = true
			x := o.steps[i]
			if whole = whole || x.Whole; !whole && x.From == nil && strings.HasPrefix(x.Name, "S") {
				sure = append(sure, strings.Split(x.Name, " | ")...)
			}
			outside = outside || x.Kind == "outside"
			for _, k := range x.From {
				walk(k, whole)
			}
			switch {
			case x.From != nil:
			case x.Kind == "unknown":
				why = x.Why
			case strings.HasPrefix(x.Name, "S"):
				got = append(got, strings.Split(x.Name, " | ")...)
			default:
				other = append(other, x.Kind+" "+x.Name+x.Value)
			}
		}
		walk(o.ask(s), strings.Contains(name, ".probeA") || o.typeOf(s).array())
		if outside {
			want = slices.DeleteFunc(want, func(s string) bool { return len(s) > 2 && s >= "S50" })
			got = slices.DeleteFunc(got, func(s string) bool { return len(s) > 2 && s >= "S50" })
		}
		slices.Sort(want)
		slices.Sort(got)
		got = slices.Compact(got)
		more := slices.ContainsFunc(sure, func(g string) bool { return !slices.Contains(want, g) })
		lacks := slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(got, w) })
		switch {
		case more || why == "" && lacks:
			wrong = append(wrong, fmt.Sprintf("%s comes from %v, but codetrace says %v %v %s", name, want, got, other, why))
		case why != "":
			unknown[name] = why
		default:
			good++
		}
	}
	return
}

func TestOriginTruth(t *testing.T) {
	if apart(t) {
		return
	}
	t.Setenv("GOMAXPROCS", "1") // or a sync.Pool can be empty right after a Put, on a busy machine
	var b strings.Builder
	dirs, _ := filepath.Glob("testdata/truth/[a-z]*[a-z]")
	right, all := 0, 0
	for _, d := range dirs { // each by itself: what isn't recorded in one makes others unknown
		p := filepath.Base(d)
		files := map[string]string{}
		found, _ := filepath.Glob(filepath.Join(d, "*.go"))
		if found == nil {
			continue
		}
		for _, f := range found {
			s, err := os.ReadFile(f)
			must(err)
			files[filepath.Base(f)] = string(s)
		}
		dir, truth := truthModule(t, map[string]map[string]string{p: files})
		good, unknown, wrong := judged(recorded(t, "-dir", dir, "-run", "^TestAll$"), truth)
		for _, s := range wrong {
			t.Error(s)
		}
		for _, k := range slices.Sorted(maps.Keys(unknown)) {
			fmt.Fprintf(&b, "%s: %s\n", k, placed.ReplaceAllString(unknown[k], "@"))
		}
		right, all = right+good, all+len(truth)
	}
	t.Logf("%d right of %d", right, all)
	golden(t, "testdata/truth/unknown.txt", b.String())
}
