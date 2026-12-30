package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pythonProject copies an example, and skips the test where there is no Python for it. The tests with
// pytest take the environment in CODETRACE_PYTEST, or else a python3 that has it.
func pythonProject(t *testing.T, name string, pytest bool) string {
	t.Helper()
	if testing.Short() {
		t.Skip("it runs Python")
	}
	for _, v := range []string{"UV_PROJECT_ENVIRONMENT", "VIRTUAL_ENV", "CONDA_PREFIX"} {
		t.Setenv(v, "")
	}
	if env := os.Getenv("CODETRACE_PYTEST"); pytest && env != "" {
		t.Setenv("VIRTUAL_ENV", env)
	}
	dir := filepath.Join(t.TempDir(), name)
	must(os.CopyFS(dir, os.DirFS(filepath.Join("testdata", name))))
	exe, err := interpreter(dir)
	if err != nil {
		t.Skip("no Python: ", err)
	}
	if b, err := exec.Command(exe, "-c", "import sys; sys.exit(sys.version_info < (3, 12) and sys.version)").CombinedOutput(); err != nil {
		t.Skip("it needs Python 3.12 or later, this is ", string(b))
	}
	if pytest && exec.Command(exe, "-c", "import pytest").Run() != nil {
		t.Skip("no pytest for ", exe, ". Name an environment that has it in CODETRACE_PYTEST")
	}
	return dir
}

// checkPython wants a recording that agrees with the plain run, with these calls in it.
func checkPython(t *testing.T, tr *Trace, want map[string]string) {
	t.Helper()
	if c := tr.Check; c.Tool != "Python's trace module" || len(c.Mismatches) > 0 || c.Open > 0 || c.Blocks == 0 {
		t.Errorf("check: %+v", c)
	}
	for name, w := range want {
		in, out, vals, calls := tr.shows(name)
		if s := fmt.Sprintf("%d in %q out %q vals %q", len(calls), in, out, vals); !strings.Contains(s, w) {
			t.Errorf("%s: no %s in\n%s", name, w, s)
		}
	}
}

// What a recorder of Python can get wrong: generators, tasks, threads, exceptions, scopes, patterns, limits.
func TestPython(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	for test, want := range map[string]map[string]string{
		"FlowTest.test_lazy": {"flow.Lazy.hidden": `out ["7"]`},
		"test_generators": {
			"flow.count":   "59 yield=1",
			"flow.both":    `out ["\"bye\""]`,
			"flow.broken":  "ValueError: broken",
			"flow.managed": `out ["\"a\""]`,
		},
		"test_exceptions": {
			"flow.Fails.value": "AttributeError: no value",
			"flow.again":       `out ["\"KeyError\""]`,
			"flow.chained":     "RuntimeError: chained",
		},
		"test_names": {
			"flow.add":         `"1, 2, {tuple: [3]}, 4, map{\"d\": 5}"`,
			"flow.nested.down": `3 in ["2" "1" "0"]`,
			"flow.loops":       "top=[3]",
			"flow.pick":        `out ["map{\"z\": 1}" "5" "[2]" "\"text\"" "None"]`,
		},
		"test_many":               {"flow.small": "1000 in"},
		"test_deep":               {"flow.deep": "RecursionError", "flow.small": `out ["1"]`},
		"test_threads":            {"flow.Counter.add": `3 in`},
		"test_tasks":              {"flow.fetch": "CancelledError", "flow.gathered": `\"caught\", \"C\"`, "flow.ticks": "yield=1"},
		"test_flow.AsyncTest":     {"flow.fetch": `out ["\"X\""]`},
		"test_flow.py::AsyncTest": {"flow.fetch": `out ["\"X\""]`},
	} {
		t.Run(test, func(t *testing.T) { checkPython(t, recorded(t, "-dir", dir, "-run", test), want) })
	}
}

// lineOf is where a file has this line.
func (t *Trace) lineOf(file, text string) int {
	for i, l := range strings.Split(t.Files[file], "\n") {
		if strings.TrimSpace(l) == text {
			return i + 1
		}
	}
	return 0
}

// What agreed with the count of lines and calls, and was wrong.
func TestPythonAgain(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	const file = "traps/again.py"
	run := func(test string, args ...string) *Trace {
		tr := recorded(t, append([]string{"-dir", dir, "-run", test}, args...)...)
		checkPython(t, tr, nil)
		return tr
	}
	call := func(tr *Trace, name string, k int) int {
		t.Helper()
		_, _, _, calls := tr.shows("again." + name)
		if k >= len(calls) {
			t.Fatalf("%d calls of %s", len(calls), name)
		}
		return calls[k]
	}
	rounds := func(tr *Trace, name string, k, line int) int {
		i := call(tr, name, k)
		for _, l := range tr.Loops {
			if l.Fn == tr.Nodes[i].Fn && l.Line == line {
				return len(tr.rounds(i, l, 0, 1<<60))
			}
		}
		return -1
	}
	is := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, not %v", what, got, want)
		}
	}

	tr := run("test_throws")
	ok, still, add := tr.lineOf(file, `got.append("ok")`), tr.lineOf(file, `got.append("still ok")`), tr.lineOf(file, "out.append(n)")
	for name, lines := range map[string][]int{"retries": {ok, still}, "parsed": {add}} {
		i, loop := call(tr, name, 0), 0
		for k, l := range tr.Loops {
			if l.Fn == tr.Nodes[i].Fn {
				loop = k
			}
		}
		qs := append(tr.rounds(i, tr.Loops[loop], 0, 1<<60), 1<<60)
		for _, line := range lines {
			for r, want := range []string{"no", "no", "yes"} {
				is(fmt.Sprintf("%s: line %d in round %d", name, line, r+1), tr.status(i, line, qs[r], qs[r+1]), want)
			}
		}
	}

	tr = run("test_yields")
	_, _, vals, calls := tr.shows("again.letters")
	is("the calls of letters", len(calls), 2)
	for k, want := range []string{"a", "b", "c", "a", "b", "c"} {
		if k >= len(vals) || !strings.HasSuffix(vals[k], fmt.Sprintf(" yield=%q", want)) {
			t.Fatalf("yields %v", vals)
		}
	}
	is("the waits of numbers", len(tr.Nodes[call(tr, "numbers", 0)].Waits), 2)

	tr = run("test_passed")
	is("rounds in passed", rounds(tr, "passed", 0, tr.lineOf(file, "squares = (x * x for x in xs)")), 3)
	here := tr.lineOf(file, "return total + down(n - 1, (n * 10 + i for i in range(n)))")
	is("rounds in down", []int{rounds(tr, "down", 0, here), rounds(tr, "down", 1, here), rounds(tr, "down", 2, here)}, "[2 1 0]")
	is("rounds in an expression that was returned", rounds(tr, "halves", 0, tr.lineOf(file, "return (x / 2 for x in xs)")), 2)

	tr = run("test_chunks")
	i, line := call(tr, "chunks", 0), tr.lineOf(file, "while chunk := read():")
	for _, x := range []struct {
		name, value string
		round       int
		right       bool
	}{{"chunk", "one", 1, true}, {"chunk", "two", 2, true}, {"chunk", "two", 1, false}, {"chunk", "", 2, false}, {"chunk at the end", "", 2, true}} {
		err := tr.prove(&Ev{Call: i, Line: line, Name: x.name, Value: text(fmt.Sprintf("%q", x.value)), Round: x.round})
		if (err == nil) != x.right {
			t.Errorf("%s was %q in round %d: %v", x.name, x.value, x.round, err)
		}
	}
	checkPython(t, tr, map[string]string{"again.never": "chunk=[]"})

	tr = run("test_places")
	at := func(what, name string, k int, text string, want string) { // whether a line of a call ran
		t.Helper()
		i, line := call(tr, name, k), 0
		for f := tr.Fns[tr.Nodes[i].Fn]; line < f.End; line++ {
			if line >= f.Line && strings.TrimSpace(strings.Split(tr.Files[file], "\n")[line-1]) == text {
				break
			}
		}
		is(what, tr.status(i, line, 0, 1<<60), want)
	}
	at("the arm of a class", "classes", 0, "a = 1", "yes")
	at("the other arm", "classes", 0, "a = 2", "no")
	at("a loop in a class", "classes", 0, "b = i", "yes")
	at("a loop in a class without rounds", "classes", 1, "b = i", "no")
	at("after a throw in a class", "classes", 0, "d = 1", "no")
	at("after such a class", "classes", 0, "return Kept().size()", "yes")
	at("before a throw out of a class", "broken", 0, `got.append("before")`, "yes")
	at("after a throw out of a class", "broken", 0, `got.append("after")`, "no")
	at("the entry that threw", "torn", 0, `"b": d["no"],`, "yes")
	at("the entry after it", "torn", 0, `"c": step(0),`, "no")
	at("the argument of a call that threw", "summed", 0, "a", "yes")
	at("the call after it", "summed", 0, "0", "no")
	at("the element of a list", "ordered", 0, "10 // k", "yes")
	at("its condition", "ordered", 0, "if k", "yes")
	at("the other list", "ordered", 0, "None", "no")
	at("what a list that threw is made of", "spread", 0, "k", "yes")
	at("the rest of a part that threw", "unread", 0, "k, 1", "no")
	at("the condition of what threw", "chosen", 0, "k, 0", "yes")
	at("what wasn't chosen", "chosen", 0, "k", "no")
	at("what was chosen before a throw", "again_chosen", 0, "k", "yes")
	at("what couldn't be taken apart", "paired", 0, "xs", "yes")
	at("what a loop over what can't be taken apart goes over", "unpacked", 0, "xs", "yes")
	at("the argument of what threw out of the call", "tall", 0, "xs[0]", "yes")
	is("where that is shown", tr.Nodes[call(tr, "tall", 0)].Panic, tr.lineOf(file, "return len(xs) + int("))
	at("a loop without rounds on a line with what it makes", "beside", 0, "10 // x for x in xs", "yes")
	at("a condition beside what it left out", "beside", 0, "1 if xs else 2, 0", "yes")
	at("what comes before a loop that threw", "divided", 0, "for x in xs", "yes")
	for _, x := range []struct{ fn, line, name, want string }{ // the values of a variable in each round of this statement
		{"popped", "while sum(x for x in q.pop(0)):", "x", "[[1] [5]]"},
		{"biggest", "while any((hit := x) > n for x in xs):", "hit", "[[1] [1 2]]"},
		{"biggest", "while any((hit := x) > n for x in xs):", "hit at the end", "[[] [1 2]]"},
		{"kept", "for r in rows:", "r", "[[1] [2]]"},
		{"kept", "for r in rows:", "c", "[[0] [0]]"},
		{"handed", "n = yield from xs", "yield", "[[1] [2 None]]"},
	} {
		i, line := call(tr, x.fn, 0), tr.lineOf(file, x.line)
		k := slices.IndexFunc(tr.Loops, func(l Loop) bool {
			return l.Fn == tr.Nodes[i].Fn && l.Line == line && (l.End > line || x.fn == "handed")
		})
		qs := append(tr.rounds(i, tr.Loops[k], 0, 1<<60), 1<<60)
		got := make([][]string, len(qs)-1)
		for r := range got {
			for _, v := range tr.Nodes[i].Vals {
				if j := slices.Index(v.N, x.name); j >= 0 && v.Q > qs[r] && v.Q < qs[r+1] {
					got[r] = append(got[r], v.V[j])
				}
			}
		}
		is(x.name+" in "+x.fn, got, x.want)
	}

	for _, test := range []string{"test_untouched", "test_forks"} {
		if tr = run(test); tr.Test != "passed" {
			t.Errorf("%s %s: %s", test, tr.Test, tr.Why)
		}
	}

	tr = run("test_kinds")
	_, _, vals, _ = tr.shows("again.kinds")
	for i, l := range vals {
		_, vals[i], _ = strings.Cut(l, " ")
	}
	is("values", strings.Join(vals, " | "), `a={tuple: [1, 2]} | b=[1, 2] | c={set: [1, 2]} | d={PurePosixPath: "a"} | e="a" | f="x\ud800y" | g=types.SimpleNamespace{n: 1} | `+
		`h={Decimal: 1.10} | i={deque: [1]} | j={Name: "a"} | k={OrderedDict: map{"a": 1}} | l={bytearray: b"a"} | m={Stack: [1]} | n={Named: map{"a": 1}} | m.limit=3 | n.owner="ann" | `+
		`m=[{Stack: [1], limit: 3}, {Named: map{"a": 1}, owner: "ann"}] | o=types.SimpleNamespace{SimpleNamespace: {tuple: [1, 2]}} | p=again.Pair{Pair: {tuple: [1, 2]}}`)
	if i := call(tr, "kinds", 0); tr.prove(&Ev{Call: i, Name: "return", Value: "[1, 2]"}) == nil || tr.prove(&Ev{Call: i, Name: "return.tuple[1]", Value: "2"}) != nil {
		t.Error("a tuple passes as a list, or can't be taken apart")
	}

	tr = run("test_deep") // near the limit for recursion some events are missing
	_, _, _, calls = tr.shows("flow.deep")
	for _, i := range calls {
		if tr.Nodes[i].Panic == 0 {
			t.Errorf("call %d of deep returned", i)
		}
	}

	run("test_row")
	run("test_reloads")
	if tr = run("test_program"); !strings.Contains(strings.Join(tr.Check.Notes, " "), file+" was started as a program") {
		t.Errorf("notes %q", tr.Check.Notes)
	}
	tr = recorded(t, "-dir", dir, "-run", "test_hangs", "-timeout", "8s")
	if _, _, _, calls := tr.shows("again.step"); len(calls) != 1 || tr.Check.Open == 0 {
		t.Errorf("%d calls before the time was over, %+v", len(calls), tr.Check)
	}
	tr = recorded(t, "-dir", dir, "-run", "test_exits")
	if i := call(tr, "step", 0); tr.Test != "failed" || !strings.Contains(tr.Why, "os._exit") || tr.status(tr.Nodes[i].Up, tr.lineOf("test_again.py", "again.step(1)"), 0, 1<<60) == "yes" {
		t.Errorf("a test that ends its process %s: %s", tr.Test, tr.Why)
	}
	if tr = recorded(t, "-dir", dir, "-run", "test_stopped"); tr.Test != "failed" || tr.Why != "KeyboardInterrupt" {
		t.Errorf("a test that ends the run %s: %s", tr.Test, tr.Why)
	}
	checkPython(t, run("test_tried"), map[string]string{"again.checked": "1000 in"})
	checkPython(t, run("test_together"), map[string]string{"again.shown": "1000 in"})
}

// A name hides the parameter, the variable, and what a function gives or raises.
func TestPythonRedact(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-traps", false)
	tr := recorded(t, "-dir", dir, "-run", "test_exceptions", "-redact", "lookup|^k$|x")
	const hidden = `error("KeyError: ` + redacted + `")`
	checkPython(t, tr, map[string]string{
		"flow.lookup":    fmt.Sprintf("in %q out %q", []string{"map{}, " + redacted, "map{}, " + redacted}, []string{hidden, hidden}),
		"flow.swallowed": "x=" + redacted,
	})
}

func TestKitPython(t *testing.T) {
	if apart(t) {
		return
	}
	if bad := failures(t, "python", pythonProject(t, "python-kit", false)); bad != nil {
		t.Error(bad)
	}
}

func TestPythonShop(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-shop", false)
	tr := recorded(t, "-dir", dir, "-pkg", "tests", "-run", "CheckoutTest.test_pays", "-focus", "Checkout.place")
	checkPython(t, tr, map[string]string{"stock.Stock.reserve": "self.taken=3", "orders.Checkout.place": `\"total\": 189.0`})
	if _, _, _, c := tr.shows("orders.Checkout.place"); len(c) != 1 || len(tr.Nodes[c[0]].Vals) == 0 {
		t.Errorf("calls %v", c)
	}
	raw := filepath.Join(t.TempDir(), "raw")
	tr = recorded(t, "-dir", dir, "-run", "test_fails", "-skip", `stock\.py$`, "-raw", raw)
	var how struct{ Names []string }
	if err := readJSON(raw, "work/record.said", &how); err != nil || len(how.Names) != 1 || !strings.HasSuffix(how.Names[0], "test_fails") {
		t.Errorf("the tests that failed: %q, %v", how.Names, err)
	}
	if checkPython(t, tr, nil); tr.Test != "failed" {
		t.Errorf("the test %s", tr.Test)
	}
	if _, _, _, c := tr.shows("stock.Stock.__init__"); c != nil {
		t.Error("a file that was left out is there")
	}
}

func TestPytest(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-pytest", true)
	for test, want := range map[string]map[string]string{
		"test_adds[bob-three]":          {"test_cart.test_adds": "1 in", "cart.Cart.total": `out ["6"]`, "conftest.cart": `in ["\"bob\""]`},
		"test_adds":                     {"test_cart.test_adds": "6 in"},
		"TestLimits":                    {"cart.Cart.add": "ValueError: 0 of tea", "test_cart.TestLimits.low": "2 in"},
		"test_fails":                    {"test_cart.test_fails": "AssertionError"},
		"test_pays":                     {"cart.checkout": `[1, \"paid\"]`},
		"test_odd[j::k]":                {"cart.Cart.add": "1 in"},
		"test_remembers":                {"test_cart.test_remembers": "1 in"},
		"tests/test_cart.py::test_cart": {"cart.Cart.add": "1 in"},
		"tests/test_cart.py::TestLimits::test_refuses": {"test_cart.TestLimits.test_refuses": "2 in"},
	} {
		t.Run(test, func(t *testing.T) { checkPython(t, recorded(t, "-dir", dir, "-run", test), want) })
	}
}

// pytest tells the text of an assert, so it gets no marks. What may not have run in it is unknown.
func TestPytestAssert(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", pythonProject(t, "python-pytest", true), "-run", "test_wide")
	checkPython(t, tr, map[string]string{"test_wide.test_wide": "1 in"})
	i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.Fns[n.Fn].Name == "test_wide" }) // fixtures run before
	for text, want := range map[string]string{"n": "yes", "or not n": "unknown", "for x in range(n)": "unknown", "assert not n, (": "yes", `"told"`: "yes", "n > 5": "yes"} {
		if got := tr.status(i, tr.lineOf("tests/test_wide.py", text), 0, 1<<60); got != want {
			t.Errorf("%s: %s, not %s", text, got, want)
		}
	}
}

// pytest's cache works, and so do options that need it. The project's own isn't touched.
func TestPytestCache(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-pytest", true)
	must(os.WriteFile(filepath.Join(dir, "pytest.ini"), []byte("[pytest]\naddopts = --strict-config --ff\ncache_dir = .kept\n"), 0o600))
	checkPython(t, recorded(t, "-dir", dir, "-run", "test_remembers"), map[string]string{"test_cart.test_remembers": "1 in"})
	if _, err := os.Stat(filepath.Join(dir, ".kept")); err == nil {
		t.Error("the cache of the project was written")
	}
}

// An assert that pytest explains tells the values it compared.
func TestPytestRedact(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-pytest", true)
	tr := recorded(t, "-dir", dir, "-run", "test_secret", "-redact", "token")
	_, out, _, _ := tr.shows("test_cart.test_secret")
	if tr.Test != "failed" || strings.Contains(tr.Why+strings.Join(out, ""), "hush") {
		t.Errorf("%s, why %q, out %q", tr.Test, tr.Why, out)
	}
}

// Random programs: calls, arguments and results are compared with a plain run, and the core compares
// lines and rounds with Python's trace module. For the shapes of the second script, so are the lines and values of each round.
func TestPythonRandom(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-random", false)
	exe, _ := interpreter(dir)
	run := func(script string, args ...string) string {
		t.Helper()
		b, err := exec.Command(exe, append([]string{"-B", "-W", "ignore", filepath.Join(dir, script)}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return string(b)
	}
	for script, x := range map[string]struct{ class, seeds string }{
		"programs.py": {"All", "4 7 10 12 18 22 24 26 31 43 45 51 54 57 58 66 67 68 75 76 78 84 90 91 112 119"},
		"shapes.py":   {"Shapes", "1 2 3 4 5 7 8 10 11 12 16 24 35 39 48 54 57"},
	} {
		t.Run(x.class, func(t *testing.T) {
			code := filepath.Join(t.TempDir(), "code")
			must(os.Mkdir(code, 0o700))
			must(os.WriteFile(filepath.Join(code, "setup.py"), nil, 0o600))
			run(script, append([]string{"write", code}, strings.Fields(x.seeds)...)...)
			tr := recorded(t, "-dir", code, "-run", x.class, "-skip", `ticks\.py$`)
			if checkPython(t, tr, nil); tr.Check.Counted < 100 {
				t.Errorf("%d counts were checked", tr.Check.Counted)
			}
			trace := filepath.Join(t.TempDir(), "trace.json")
			tr.save(trace)
			has(t, run(script, "check", code, trace), " agree")
		})
	}
}

// asked compares what a trace says of every line, in the whole call and in each round, with the marks of the same program: whether
// it ran, and whether it didn't. It counts the facts, those that are unknown, and returns what is wrong.
func asked(tr *Trace, file, marks string) (facts, unknown int, wrong []string) {
	type call struct {
		fn, up int
		marks  [][2]int // 1 a line, 2 a round of the loop at a line
	}
	say := func(f string, a ...any) { wrong = append(wrong, fmt.Sprintf(f, a...)) }
	calls, by, has := []*call{nil}, map[int][]int{}, map[int]bool{}
	for _, l := range strings.Split(marks, "\n") {
		var k, c, x, up int
		fmt.Sscan(l, &k, &c, &x, &up)
		switch k {
		case 0:
			if c > 0 {
				calls, by[x] = append(calls, &call{fn: x, up: up}), append(by[x], c)
			}
		case 3:
			has[c] = true
		default:
			calls[c].marks = append(calls[c].marks, [2]int{k, x})
		}
	}
	got, of, from := map[int][]int{}, map[int]int{}, map[int]int{}
	for i, n := range tr.Nodes {
		if f := tr.Fns[n.Fn]; f.File == file {
			got[f.Line] = append(got[f.Line], i)
		}
	}
	for line, a := range by {
		b := got[line]
		slices.SortFunc(b, func(x, y int) int { return tr.Nodes[x].From - tr.Nodes[y].From })
		if len(a) > callLimit { // which of them are recorded depends on what made them
			continue
		}
		if len(a) != len(b) && len(b) < callLimit && len(tr.Rest) == 0 {
			say("the function at line %d ran %d times, recorded %d", line, len(a), len(b))
			continue
		}
		for j := range min(len(a), len(b)) {
			of[a[j]], from[b[j]] = b[j], a[j]
		}
	}
	src := strings.Split(tr.Files[file], "\n")
	for c, x := range calls {
		i, ok := of[c]
		if !ok {
			continue
		}
		n := tr.Nodes[i]
		f := tr.Fns[n.Fn]
		if up, ok := of[x.up]; ok && n.Up != up {
			say("call %d of %s is under %d, not %d", i, f.Name, n.Up, up)
		}
		ask := func(line, round int, marks [][2]int) {
			prove := func(what string) string {
				if err := tr.prove(&Ev{Call: i, Line: line, Round: round, Check: what}); err != nil {
					return err.Error()
				}
				return ""
			}
			ran, not, is := prove("ran"), prove("not_run"), slices.Contains(marks, [2]int{1, line})
			if strings.Contains(ran, "inner function") || strings.Contains(ran, "no code of its own") {
				return
			}
			facts++
			if (ran == "") != is || (not == "") == is {
				if strings.Contains(ran, "may have run or not") && strings.Contains(not, "may have run or not") {
					unknown++
					return
				}
				say("call %d of %s, line %d round %d ran: %v, not %q %q: %s", i, f.Name, line, round, is, ran, not, strings.TrimSpace(src[line-1]))
			}
		}
		for line := f.Body + 1; line <= f.End; line++ {
			if !has[line] {
				continue
			}
			ask(line, 0, x.marks)
			k := tr.loopOf(i, line)
			if k < 0 || line <= tr.Loops[k].Body {
				continue
			}
			var at []int
			for j, m := range x.marks {
				if m == [2]int{2, tr.Loops[k].Line} {
					at = append(at, j)
				}
			}
			if r := tr.rounds(i, tr.Loops[k], n.From, n.To+1); len(r) != len(at) {
				if at != nil || !strings.Contains(src[tr.Loops[k].Line-1], "yield from") {
					say("call %d of %s: the loop at line %d had %d rounds, recorded %d", i, f.Name, tr.Loops[k].Line, len(at), len(r))
				}
				continue
			}
			for r, j := range at {
				ask(line, r+1, x.marks[j:append(at, len(x.marks))[r+1]])
			}
		}
	}
	slices.Sort(wrong)
	return facts, unknown, slices.Compact(wrong)
}

// Every line of random programs with expressions over several lines is asked, in each round.
func TestPythonLines(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-random", false)
	exe, _ := interpreter(dir)
	for _, seed := range []string{"5", "9", "11", "15"} {
		t.Run(seed, func(t *testing.T) {
			code := t.TempDir()
			run := func(args ...string) string {
				t.Helper()
				b, err := exec.Command(exe, append([]string{"-B", "-W", "ignore", filepath.Join(dir, "lines.py")}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, b)
				}
				return string(b)
			}
			run("write", code, seed)
			marks := run("marks", code)
			must(os.RemoveAll(filepath.Join(code, "marked")))
			must(os.WriteFile(filepath.Join(code, "setup.py"), nil, 0o600))
			tr := recorded(t, "-dir", code, "-run", "Lines", "-skip", `sup\.py$`)
			checkPython(t, tr, nil)
			if facts, unknown, wrong := asked(tr, "lines.py", marks); facts < 1000 || unknown > 0 || wrong != nil {
				t.Errorf("%d facts, %d unknown, %d wrong:\n%s", facts, unknown, len(wrong), strings.Join(few(wrong), "\n"))
			}
		})
	}
}

// A fix is run in a copy, with the environment of the project itself.
func TestPythonReview(t *testing.T) {
	if apart(t) {
		return
	}
	dir := pythonProject(t, "python-shop", false)
	exe, _ := interpreter(dir)
	if b, err := exec.Command(exe, "-m", "venv", "--without-pip", filepath.Join(dir, ".venv")).CombinedOutput(); err != nil {
		t.Skipf("no venv: %s", b)
	}
	// As an editable install does it: the environment leads to the project, not to the copy.
	site, err := filepath.Glob(filepath.Join(dir, ".venv", "lib", "python*", "site-packages"))
	if err != nil || len(site) != 1 {
		t.Skip("another layout of environments")
	}
	must(os.WriteFile(filepath.Join(site[0], "shop.pth"), []byte(filepath.Join(dir, "src")+"\n"), 0o600))
	fix := t.TempDir()
	const file = "src/shop/orders.py"
	b, err := os.ReadFile(filepath.Join(dir, file))
	must(err)
	fixed := strings.Replace(string(b), "0.1 if", "0.2 if", 1)
	if fixed == string(b) {
		t.Fatal("the example changed")
	}
	must(os.MkdirAll(filepath.Join(fix, filepath.Dir(file)), 0o700))
	must(os.WriteFile(filepath.Join(fix, file), []byte(fixed), 0o600))
	f := filepath.Join(t.TempDir(), "review.json")
	review([]string{"start", "-t", f, "-dir", dir})
	review([]string{"run", "rate", "-t", f, "-run", "test_pays", "-fix", fix, "-times", "1"})
	x := openReview(f).find("rate")
	_, before, _, _ := x.Proof.Before[0].shows("orders.lambda1")
	_, after, _, _ := x.Proof.After[0].shows("orders.lambda1")
	if !slices.Equal(before, []string{"0.1"}) || !slices.Equal(after, []string{"0.2"}) {
		t.Errorf("before %v, after %v", before, after)
	}
}

func TestInterpreter(t *testing.T) {
	for _, v := range []string{"UV_PROJECT_ENVIRONMENT", "VIRTUAL_ENV", "CONDA_PREFIX"} {
		t.Setenv(v, "")
	}
	root := t.TempDir()
	env := func(p string) string {
		p = filepath.Join(root, p)
		must(os.MkdirAll(filepath.Join(p, "bin"), 0o700))
		must(os.WriteFile(filepath.Join(p, "pyvenv.cfg"), nil, 0o600))
		must(os.WriteFile(filepath.Join(p, "bin", "python"), nil, 0o700))
		return filepath.Join(p, "bin", "python")
	}
	if filepath.Separator == '\\' {
		t.Skip("environments look different on Windows")
	}
	must(os.MkdirAll(filepath.Join(root, "repo", ".git"), 0o700))
	must(os.MkdirAll(filepath.Join(root, "repo", "api"), 0o700))
	api := filepath.Join(root, "repo", "api")
	env(".venv") // outside of the repository: not the project's
	if p, err := interpreter(api); err == nil && strings.HasPrefix(p, root) {
		t.Errorf("took %s", p)
	}
	for _, p := range []string{"repo/venv", "repo/.venv", "repo/api/.venv"} { // the closest and usual one wins
		want := env(p)
		if got, _ := interpreter(api); got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
	// A file of the project's can name a Python, but no other program.
	t.Setenv("PATH", "")
	must(os.RemoveAll(filepath.Join(root, "repo")))
	must(os.MkdirAll(filepath.Join(root, "repo", "sub"), 0o700))
	must(os.WriteFile(filepath.Join(root, "repo", "setup.py"), nil, 0o600))
	must(os.WriteFile(filepath.Join(root, "repo", "tool.sh"), []byte("#!/bin/sh\n"), 0o700))
	pdm := filepath.Join(root, "repo", ".pdm-python")
	for p, ok := range map[string]bool{filepath.Join(root, "repo", "tool.sh"): false, filepath.Join(root, "repo", "bin", "python"): false, env("elsewhere"): true} {
		must(os.WriteFile(pdm, []byte(p+"\n"), 0o600))
		if got, _ := interpreter(filepath.Join(root, "repo", "sub")); (got == p) != ok || !ok && got != "" {
			t.Errorf("%s is named, took %q", p, got)
		}
	}
	must(os.Remove(pdm))
	if got, _ := interpreter(filepath.Join(root, "repo", "sub")); got != "" { // without a repository, the folder with the build file is the end
		t.Errorf("took %s", got)
	}
	// Conda's have no pyvenv.cfg.
	conda := filepath.Join(root, "repo", "env")
	must(os.MkdirAll(filepath.Join(conda, "conda-meta"), 0o700))
	must(os.WriteFile(filepath.Join(conda, "conda-meta", "history"), nil, 0o600))
	must(os.WriteFile(filepath.Join(conda, "lib.py"), nil, 0o600))
	if files, err := pythonLanguage.sources(filepath.Join(root, "repo"), nil); err != nil || !slices.Equal(files, []string{"setup.py"}) {
		t.Errorf("files %v, %v", files, err)
	}
	must(os.MkdirAll(api, 0o700))
	want := env("other")
	t.Setenv("VIRTUAL_ENV", filepath.Join(root, "other"))
	if got, _ := interpreter(api); got != want {
		t.Errorf("%s, not the active %s", got, want)
	}
}
