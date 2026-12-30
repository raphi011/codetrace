package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const oneFn = `"files":{"a":"x"},"fns":[{"name":"f","file":"a","line":1,"body":1,"end":1}],"segs":[{"a":[1,1],"b":[1,2]}]`

func many(s string, n int) string { return strings.TrimSuffix(strings.Repeat(s+",", n), ",") }

func packedReview(runs string) []byte {
	b := &bytes.Buffer{}
	z := gzip.NewWriter(b)
	z.Write([]byte(runs))
	must(z.Close())
	j, err := json.Marshal(&Review{Review: reviewVersion, Root: "/", Findings: []*Finding{{Claims: Claims{ID: "one"}, Proof: Proof{Packed: b.Bytes()}}}})
	must(err)
	return j
}

// A small file can't make codetrace take all of the memory, whatever it has many of. It's told
// before anything is made of it.
func TestSmallFileMuchMemory(t *testing.T) {
	if apart(t) {
		return
	}
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json")) // nothing was run here
	const n = 3e6
	long := `"\` + `u0001` + strings.Repeat("a", 1<<20) + `"`
	run := func(nodes string) string {
		return `"codes":[{` + oneFn + `}],"Before":[{"version":4,"code":0,"nodes":[` + nodes + `]}]}`
	}
	within := func(list string) string { return `{"codes":[{"` + list + `":[` + many("{}", 8e6) + `]}]}` }
	files := map[string][]byte{
		"runs":        packedReview(`{"Before":[` + many("{}", n) + `]}`),
		"value":       packedReview(`{"values":[` + long + `],` + run(`{"up":-1,"in":[`+many("0", 4e5)+`]}`)),
		"trace value": []byte(`{"version":4,` + oneFn + `,"nodes":[{"up":-1,"in":[` + many("0", 4e5) + `]}],"values":[` + long + `]}`),
		"calls":       packedReview("{" + run(many("{}", n))),
		"any case":    packedReview("{" + strings.Replace(run(many("{}", n)), "nodes", "NoDes", 1)),
		"escaped":     packedReview("{" + strings.Replace(run(many("{}", n)), "nodes", "nod\\"+"u0065s", 1)),
		"vals":        packedReview("{" + run(`{"up":-1,"vals":[`+many("{}", n)+`]}`)),
		"fns":         packedReview(within("fns")),
		"segs":        packedReview(within("segs")),
		"defs":        packedReview(within("defs")),
		"loops":       packedReview(within("loops")),
		"refs":        packedReview(`{"codes":[{"refs":{"a":[` + many("[]", 8e6) + `]}}]}`),
		"lines":       packedReview(`{"codes":[{"files":{"a":"` + strings.Repeat("\\n", 8e6) + `"}}]}`),
		"notes":       packedReview(`{"Before":[{"version":4,"notes":{"list":[` + many("{}", n) + `]}}]}`),
		"shows":       packedReview(`{"Before":[{"version":4,"notes":{"story":[{"show":[` + many("{}", 8e6) + `]}]}}]}`),
		"nested":      packedReview(`{"x":` + strings.Repeat("[", 5e6)),
		"steps":       []byte(`{"review":3,"root":"/","findings":[{"story":[` + many("{}", n) + `]}]}`),
		"findings":    []byte(`{"review":3,"root":"/","findings":[` + many("{}", n) + `]}`),
		"left early": []byte(`{"version":4,"files":{"a":"x"},"fns":[{"name":"f","file":"a","line":1,"body":1,"end":1}],"segs":[` + many(`{"a":[1,1],"b":[1,2]}`, 20000) +
			`],"nodes":[{"up":-1,"stops":[` + many("[1,1,0]", 20000) + `]}]}`),
	}
	var a, b runtime.MemStats
	for what, f := range files {
		runtime.ReadMemStats(&a)
		_, err := editionOf(f)
		runtime.ReadMemStats(&b)
		if err == nil || !strings.Contains(err.Error(), "than a recording of this size") && what != "nested" {
			t.Errorf("%s: %v", what, err)
		}
		if mb := (b.TotalAlloc - a.TotalAlloc) >> 20; mb > uint64(200+len(f)>>18) {
			t.Errorf("%s: %d MB for a file of %d KB", what, mb, len(f)>>10)
		}
	}
	if _, err := editionOf(packedReview("{" + strings.Replace(run(""), `"Before":[`, `"Before":[`+many("{}", 101)+",", 1))); err == nil || !strings.Contains(err.Error(), "at most 100") {
		t.Error("101 runs:", err)
	}

	// Many changes can name one large file.
	root := tree(t, map[string]string{"big.go": strings.Repeat("a\n", 1e6)})
	j := fmt.Sprintf(`{"review":3,"root":%q,"findings":[{"id":"a","proof":{"changes":[%s]}}]}`, root, many(`{"file":"big.go","fix":true,"data":"eA=="}`, 1000))
	if _, err := editionOf([]byte(j)); err == nil || !strings.Contains(err.Error(), "than a recording of this size") {
		t.Error("changes:", err)
	}
}

// The weight of a file is what it takes: too little, and the limit is none. Too much, and real ones are refused.
func TestWeight(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	for range 13 {
		tr.Nodes = append(tr.Nodes, tr.Nodes...) // as many calls as a very large recording has
	}
	b, err := json.Marshal(tr)
	must(err)
	left := budgetFor(len(b), false)
	all := left.memory
	n, err := left.weigh(bytes.NewReader(append(b, " more"...)), Trace{})
	if err != nil || n != int64(len(b)) {
		t.Errorf("read %d of %d: %v", n, len(b), err)
	}
	if used := all - left.memory; used < int64(3*len(b)) || used > all/2 {
		t.Errorf("%d calls in %d MB weigh %d MB of %d", len(tr.Nodes), len(b)>>20, used>>20, all>>20)
	}
}

// A damaged file gets an error that says what is wrong with it. What is read without one can be shown.
func TestDamaged(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	tr.Notes.List = []Note{{Call: 1, Line: tr.Fns[tr.Nodes[1].Fn].Line, Kind: "fact", Text: "x"}}
	tr.Notes.Story = []Step{{Title: "a", Text: "b", Show: []Show{{Call: 1, From: tr.Fns[tr.Nodes[1].Fn].Line, To: tr.Fns[tr.Nodes[1].Fn].End}}}}
	b, err := json.Marshal(tr)
	must(err)
	f := filepath.Join(t.TempDir(), "t.json")
	cases := map[string]func(m map[string]any){
		"nodes[3]: there is no fns[9999]":           func(m map[string]any) { m["nodes"].([]any)[3].(map[string]any)["fn"] = 9999 },
		"it has no calls":                           func(m map[string]any) { m["nodes"] = nil },
		"must rise and be in":                       func(m map[string]any) { m["fns"].([]any)[tr.Nodes[0].Fn].(map[string]any)["end"] = 99999 },
		"a call has the value 99999, but there are": func(m map[string]any) { m["nodes"].([]any)[0].(map[string]any)["in"] = []any{99999} },
		"nodes: some calls were made by each other": func(m map[string]any) { m["nodes"].([]any)[1].(map[string]any)["up"] = 1 },
		"notes.story: there is no nodes[777]": func(m map[string]any) {
			m["notes"].(map[string]any)["story"].([]any)[0].(map[string]any)["show"].([]any)[0].(map[string]any)["call"] = 777
		},
		"nodes[0]: segs[-1] isn't one of": func(m map[string]any) { m["nodes"].([]any)[0].(map[string]any)["segs"] = []any{[]any{-1, 0}} },
	}
	for want, change := range cases {
		var m map[string]any
		must(json.Unmarshal(b, &m))
		change(m)
		j, err := json.Marshal(m)
		must(err)
		if _, err := editionOf(j); err == nil || !strings.Contains(err.Error(), "can't be read: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("want %s, got %v", want, err)
		}
		must(os.WriteFile(f, j, 0o600))
		if out := dies(t, "-t", f); !strings.Contains(out, "can't be read: ") || !strings.Contains(out, want) || strings.Contains(out, "goroutine") || strings.Contains(out, "Record it again") {
			t.Errorf("want %s, open says %s", want, out)
		}
	}
	must(os.WriteFile(f, []byte(`{"version":2,"nodes":[{"in":7}]}`), 0o600))
	if out := dies(t, "-t", f); !strings.Contains(out, "isn't a trace from this version. Record it again") {
		t.Error(out)
	}

	// Each number becomes another one, each list and object nothing.
	try := func(what string, j []byte) {
		defer func() {
			if x := recover(); x != nil {
				t.Errorf("%s: %v", what, x)
			}
		}()
		x := &Trace{}
		if json.Unmarshal(j, x) != nil || x.Version != version {
			return
		}
		must(os.WriteFile(f, j, 0o600))
		printed(t, func() {
			outline([]string{"-t", f, "-all"})
			ids := []string{"-t", f}
			for i := range x.Nodes {
				ids = append(ids, fmt.Sprint(i))
			}
			show(ids)
			listNotes([]string{"-t", f})
		})
		if _, err := pageFrom(viewer, "x", x, nil); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	spots := regexp.MustCompile(`[:\[,](-?\d+|\[[^\[\]{}"]*\]|\[|\{)`).FindAllSubmatchIndex(b, -1)
	step := max(1, len(spots)/1500)
	for i := 0; i < len(spots); i += step {
		at, to := spots[i][2], spots[i][3]
		if c := b[at]; to-at == 1 && (c == '[' || c == '{') {
			var skip json.RawMessage
			must(json.NewDecoder(bytes.NewReader(b[at:])).Decode(&skip))
			to = at + len(skip)
		}
		for _, x := range []string{"9999", "-7", "0", "null"} {
			try(fmt.Sprintf("%s instead of %s after %s", x, cut(string(b[at:to]), 30), b[max(0, at-60):at]), slicesOf(b[:at], []byte(x), b[to:]))
		}
	}
}

func slicesOf(bs ...[]byte) []byte { return bytes.Join(bs, nil) }

// dies is what view says when it gives up. It runs in a process of its own, as that ends it.
func dies(t *testing.T, args ...string) string {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestOpens$")
	c.Env = append(os.Environ(), "CODETRACE_OPENS="+strings.Join(args, "\n"))
	out, err := c.CombinedOutput()
	if err == nil {
		t.Errorf("%q opens", args)
	}
	return string(out)
}

func TestOpens(t *testing.T) {
	if a := os.Getenv("CODETRACE_OPENS"); a != "" {
		open("test", strings.Split(a, "\n"), nil)
	}
}

// A page whose viewer can't start isn't blank.
func TestPageThatFails(t *testing.T) {
	m := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(viewer)
	if m == nil {
		t.Fatal("nothing in the page listens to errors")
	}
	js := `const on = {}, el = () => ({ style: {}, kids: [], textContent: '', get childElementCount() { return this.kids.length; }, setAttribute() {}, append(...k) { this.kids.push(...k); } });
const app = el(), document = { getElementById: () => app, createElement: el }, addEventListener = (e, f) => { on[e] = f; };
` + m[1] + `
on.error({ error: new Error('no nodes') }); on.unhandledrejection({ reason: new Error('late') });
const text = (x) => x.textContent + x.kids.map(text).join('|'); console.log(text(app));`
	out, err := exec.Command("node", "-e", js).CombinedOutput()
	if s := string(out); err != nil || !strings.Contains(s, "can’t be shown") || !strings.Contains(s, "no nodes") || strings.Contains(s, "late") {
		t.Errorf("%v: %s", err, s)
	}
}
