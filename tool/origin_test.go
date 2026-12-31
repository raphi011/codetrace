package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var placed = regexp.MustCompile(`[\w./-]+\.go:\d+|line \d+`)

// way writes where a value came from on one line: total+2 is what total got two lines below its function's first, and in()
// a parameter. Several sources are in brackets.
func (o *origins) way(i int, seen map[int]bool) string {
	x := o.steps[i]
	s := x.Name
	switch x.Kind {
	case "var":
		s += fmt.Sprintf("+%d", x.Line-o.Fns[o.Nodes[x.Call].Fn].Line)
		if x.Round > 0 {
			s += fmt.Sprintf("/%d", x.Round)
		}
	case "in":
		s = "in(" + s + ")"
	case "out":
		s = "out(" + o.name(x.Call) + ")"
	case "source":
		return "'" + x.Value + "'"
	case "zero", "made":
		return x.Kind
	case "outside":
		if strings.HasPrefix(x.Why, "the test") || strings.HasPrefix(x.Why, "code that") || strings.HasPrefix(x.Why, "it was in") {
			return strings.TrimSpace("outside " + s)
		}
		return "outside " + s + ": " + x.Why
	case "unknown":
		return "unknown: " + placed.ReplaceAllString(x.Why, "@")
	}
	if seen[i] {
		return s
	}
	seen[i] = true
	l := []string{}
	for _, k := range x.From {
		l = append(l, o.way(k, seen))
	}
	for _, k := range x.Maybe {
		l = append(l, "same value: "+o.steps[k].Name)
	}
	if len(l) == 1 {
		return s + " <- " + l[0]
	}
	return s + " <- (" + strings.Join(l, ", ") + ")"
}

// results writes where the results of the calls from outside came from, one on each line.
func (o *origins) results() string {
	var b strings.Builder
	for i, n := range o.Nodes {
		if n.Up < 0 {
			for j := range n.Out {
				x := o.steps[o.ask(valueSpot{'o', i, j, 0, ""})]
				l := []string{}
				for _, k := range x.From {
					l = append(l, o.way(k, map[int]bool{}))
				}
				for _, k := range x.Maybe {
					l = append(l, "same value: "+o.steps[k].Name)
				}
				fmt.Fprintf(&b, "%s: %s\n", strings.TrimPrefix(o.name(i), "origins."), strings.Join(l, ", "))
			}
		}
	}
	return b.String()
}

// agree fails where a step that the source proves has another value than the one it was copied from.
func (o *origins) agree(t *testing.T) {
	t.Helper()
	for i, n := range o.Nodes {
		for j := range n.In {
			o.ask(valueSpot{'i', i, j, 0, ""})
		}
		for j := range n.Out {
			o.ask(valueSpot{'o', i, j, 0, ""})
		}
		for j, v := range n.Vals {
			for k := range v.N {
				o.ask(valueSpot{'v', i, j, k, ""})
				for _, p := range leaves(tidy(v.V[k]), "", 9) {
					o.ask(valueSpot{'v', i, j, k, p})
				}
			}
		}
	}
	for _, x := range o.steps {
		if strings.Contains(x.Why, "had another value") || strings.Contains(x.Why, "that is another value") {
			t.Errorf("%s:%d %s", x.File, x.Line, x.Why)
		}
	}
}

// stops is what the command says when it gives up. It runs in a process of its own, as that ends it.
func stops(t *testing.T, args ...string) string {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestOriginStops$")
	c.Env = append(os.Environ(), "CODETRACE_ORIGIN="+strings.Join(args, "\n"))
	out, err := c.CombinedOutput()
	if err == nil {
		t.Errorf("%q gives an answer", args)
	}
	return string(out)
}

func TestOriginStops(t *testing.T) {
	if a := os.Getenv("CODETRACE_ORIGIN"); a != "" {
		originCommand(strings.Split(a, "\n"))
	}
}

func golden(t *testing.T, file, got string) {
	t.Helper()
	if os.Getenv("CODETRACE_GOLDEN") != "" {
		must(os.WriteFile(file, []byte(got), 0o644))
	}
	b, err := os.ReadFile(file)
	must(err)
	want, g := strings.Split(string(b), "\n"), strings.Split(got, "\n")
	for i := range max(len(want), len(g)) {
		a, b := "", ""
		if i < len(want) {
			a = want[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			t.Errorf("%s:%d\n got %s\nwant %s", file, i+1, b, a)
		}
	}
}

func TestOrigins(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/origins", "-run", "^Test$")
	o := tr.origins()
	golden(t, "testdata/origins/equal.txt", o.results())
	o.agree(t)
}

func TestOriginsMore(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/origins", "-run", "^TestMore$")
	o := tr.origins()
	golden(t, "testdata/origins/more.txt", o.results())
	o.agree(t)
	left, count := []string{}, []string{}
	for i, n := range tr.Nodes {
		if up := n.Up; up >= 0 && o.name(up) == "origins.Heads" {
			left = append(left, o.way(o.steps[o.ask(valueSpot{'o', i, 0, 0, ""})].From[0], map[int]bool{}))
		} else if up >= 0 && o.name(up) == "origins.HeadCount" {
			count = append(count, o.way(o.steps[o.ask(valueSpot{'i', i, 0, 0, ""})].From[0], map[int]bool{}))
		}
	}
	if s := strings.Join(left, "; "); s != "in(a) <- outside; "+
		"p.N+4/1 <- (in(a) <- outside, in(b) <- outside); "+
		"p.N+4/2 <- (p.N+4/1 <- (in(a) <- outside, in(b) <- outside), in(b)); "+
		"p.N+4/3 <- (p.N+4/2 <- (p.N+4/1 <- (in(a) <- outside, in(b) <- outside), in(b)), in(b))" {
		t.Error("each round reads what the one before left: ", s)
	}
	if s := strings.Join(count, "; "); s != strings.TrimSuffix(strings.Repeat("unknown: the head of a loop called it with what each round changes; ", 3), "; ") {
		t.Error("what changes between the rounds: ", s)
	}
}

func TestOriginCommand(t *testing.T) {
	if apart(t) {
		return
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "t.json")
	record([]string{"-dir", "testdata/origins", "-run", "^TestMore$", "-redact", "(?i)password", "-o", f})
	tr, _, _ := open("test", []string{"-t", f}, nil)
	id := func(name string) string { return fmt.Sprint(call(t, tr, "origins."+name)) }
	ask := func(args ...string) string {
		return printed(t, func() { originCommand(append(args, "-t", f)) })
	}

	has(t, ask(id("Again"), "return"), "return", "returned by #", "    by a + b\n", "<- (2) x = 35  [#", "from outside: the test")

	// A name can have had several values, and each has its own way.
	jump := id("Jump")
	has(t, ask(jump, "x"), "x had 3 values in call "+jump, "(1) x = 12")
	has(t, ask(jump, "x", "-line", fmt.Sprint(tr.Fns[tr.Nodes[call(t, tr, "origins.Jump")].Fn].Line+1)), "(1) x = 3  ", "from outside: the test")
	has(t, ask(id("Bumpy"), "last", "-round", "2"), "(1) last = 2  ")

	// What is hidden stays so, and with it where it came from. The other parts don't.
	up := id("SignUp")
	for _, name := range []string{"a", "a.Password", "return.Password", "return"} {
		if s := ask(up, name); strings.Contains(s, "made-up-word") || !strings.Contains(s, "is hidden, so where") {
			t.Error(name, s)
		}
	}
	has(t, ask(up, "return.Name"), `name = "Ada"  [given to #`)
	has(t, page(t, tr, "origins"), "a part of the value is hidden")

	has(t, stops(t, up, "nothing", "-t", f), "has no recorded value named nothing")
	has(t, stops(t, "9999", "a", "-t", f), "no call 9999")
	has(t, stops(t, up, "-t", f), "which value?")

	// Recordings without it still open, and say why there is nothing.
	tr.Flow = nil
	b, err := json.Marshal(tr)
	must(err)
	must(os.WriteFile(f, b, 0o600))
	has(t, stops(t, up, "a", "-t", f), "from an older codetrace")
	has(t, page(t, tr, "origins"), "from an older codetrace")
	tr.Lang.ID, tr.Lang.Name = "toy", "Toy"
	has(t, page(t, tr, "origins"), "isn't available for Toy yet")
}

// The page has the same steps as the terminal, and a link to a line in a loop shows its round.
func TestOriginPage(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/origins", "-run", "^Test$")
	s := page(t, tr, "origins")
	has(t, s, `== origins.Fib `, "a = 2 (set in origins.Fib, line ", ", round 3)\n", " by a+b\n", "round 2 of origins.Fib:", " goes to 2\n", "round 4 of origins.Grid:", " goes to 4\n")
	if strings.Contains(s, "the address of") {
		t.Errorf("an address leads to another round:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		var a, b int
		if _, err := fmt.Sscanf(regexp.MustCompile(`^round (\d+) of \S+ goes to `).ReplaceAllString(l, "$1 "), "%d %d", &a, &b); err == nil && a != b && b > 0 { // the only round has no heading
			t.Error(l)
		}
	}
}

// If the facts are wrong, what was recorded says so.
func TestOriginDisagrees(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/origins", "-run", "^TestMore$")
	n := 0
	for i := range tr.Flow.Sites {
		if x := tr.Flow.Sites[i].From; x != nil && x.K == exLit {
			x.N, n = "4711", n+1
		}
	}
	bad := 0
	o := tr.origins()
	for i, c := range tr.Nodes {
		for j, v := range c.Vals {
			for k := range v.N {
				x := o.steps[o.ask(valueSpot{'v', i, j, k, ""})]
				if len(x.From) == 1 && o.steps[x.From[0]].Value == "4711" {
					t.Error(x)
				}
				if len(x.From) == 1 && strings.Contains(o.steps[x.From[0]].Why, "that is another value") {
					bad++
				}
			}
		}
	}
	if n == 0 || bad == 0 {
		t.Error(n, bad)
	}
}

// A file can be made up. What passes the check can be asked, whatever it says.
func TestOriginDamaged(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "testdata/origins", "-run", "^TestMore$")
	b, err := json.Marshal(tr.Flow)
	must(err)
	numbers := regexp.MustCompile(`-?\b\d+\b`)
	at := numbers.FindAllIndex(b, -1)
	r := rand.New(rand.NewPCG(1, 2))
	asked := 0
	for range 100 {
		k := at[r.IntN(len(at))]
		s := string(b[:k[0]]) + fmt.Sprint(r.IntN(60)-2) + string(b[k[1]:])
		x := *tr
		x.Flow = &Flow{}
		if json.Unmarshal([]byte(s), x.Flow) != nil || x.Flow.check(x.code()) != nil {
			continue
		}
		asked++
		o := x.origins()
		for i, n := range x.Nodes {
			for j := range n.In {
				o.ask(valueSpot{'i', i, j, 0, ""})
			}
			for j := range n.Out {
				o.ask(valueSpot{'o', i, j, 0, ""})
			}
			for j, v := range n.Vals {
				for m := range v.N {
					o.ask(valueSpot{'v', i, j, m, ""})
				}
			}
		}
	}
	if asked < 15 {
		t.Error("only", asked)
	}
}

// Each object has a number of its own in what a recorder writes. Neither copies nor equal values are looked for with it.
func TestOriginObjects(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod": "module example.com/orders\n\ngo 1.25\n",
		"orders.go": `package orders

type Order struct {
	ID    string
	Lines []*Line
}

type Line struct{ Qty int }

func Copy() *Order {
	line := &Line{2}
	first := &Order{"o-1", []*Line{line}}
	second := first
	return second
}

func Caught(o *Order) (got *Order) {
	defer func() { recover() }()
	set(&got, o)
	panic("no")
}

func set(to **Order, o *Order) { *to = o }

func Both() bool {
	got := Copy()
	other := Caught(Copy())
	return got == other
}
`,
		"orders_test.go": `package orders

import "testing"

func TestBoth(t *testing.T) {
	if Both() {
		t.Error("one order")
	}
}
`,
	})
	tr := recorded(t, "-dir", dir, "-run", "TestBoth")
	if tr.Objects == nil || len(tr.Objects.List) == 0 {
		t.Fatal("no objects have numbers")
	}
	o := tr.origins()
	got := map[string]string{}
	for i, n := range tr.Nodes {
		if len(n.Out) > 0 {
			got[tr.name(i)] = o.way(o.ask(valueSpot{'o', i, 0, 0, ""}), map[int]bool{})
		}
	}
	for name, want := range map[string]string{
		"orders.Copy":   `out(orders.Copy) <- second+3 <- first+2 <- ('"o-1"', line+1 <- '2')`,
		"orders.Caught": "out(orders.Caught) <- (unknown: a deferred function caught a failure, and nothing tells what set the result, same value: got)",
	} {
		if got[name] != want {
			t.Errorf("%s: %s", name, got[name])
		}
	}
	for _, x := range o.steps {
		if strings.Contains(x.Value, "#") {
			t.Errorf("%+v", x)
		}
	}
}
