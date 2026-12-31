package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// sum changes with any file below dir.
func sum(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	must(filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		fmt.Fprintf(h, "%s %x\n", p, sha256.Sum256(b))
		return err
	}))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// reviewed is a copy of what proved made, once for all tests that need it.
func reviewed(t *testing.T) (string, *Review) {
	t.Helper()
	d, err := shared("review", func(dir string) error { proved(t, dir); return nil })
	must(err)
	dir := t.TempDir()
	must(os.CopyFS(dir, os.DirFS(d)))
	t.Setenv("CODETRACE_CACHE", filepath.Join(dir, "functions.json"))
	f := filepath.Join(dir, "review.json")
	return f, openReview(f)
}

// proved proves the two findings of testdata/review about the shop, and keeps in dir that they ran here.
func proved(t *testing.T, dir string) (string, *Review) {
	t.Helper()
	t.Setenv("CODETRACE_CACHE", filepath.Join(dir, "functions.json"))
	f := filepath.Join(dir, "review.json")
	review([]string{"start", "-t", f, "-dir", "../shop", "-title", "Shop"})
	for _, x := range [][]string{{"stock-leak", "leak", "TestStockComesBack", "./orders"}, {"cancelled", "cancelled", "TestCancelled", "./payment"}} {
		d := "testdata/review/" + x[1]
		review([]string{"run", x[0], "-t", f, "-run", x[2], "-pkg", x[3], "-add", d + "/add", "-fix", d + "/fix", "-times", "2"})
		if p := openReview(f).find(x[0]).Proof; p.Proven {
			t.Errorf("%s is proven before anything was claimed", x[0])
		}
		review([]string{"add", "-t", f, d + ".json"})
	}
	return f, openReview(f)
}

// Findings are proven by runs in a copy, and the page gets one run of each kind.
func TestReview(t *testing.T) {
	if apart(t) {
		return
	}
	before := sum(t, "../shop")
	f, r := proved(t, t.TempDir())
	if sum(t, "../shop") != before {
		t.Error("the reviewed code was changed")
	}
	p := r.find("stock-leak").Proof
	if !p.Proven || p.Held != 2 || p.Got != "3" || p.Want != "5" || p.Now != "5" || len(p.Same) != 1 {
		t.Errorf("stock-leak: %+v", p)
	}
	if p := r.find("cancelled").Proof; !p.Proven || p.Got != "3 times" || p.Now != "1 time" {
		t.Errorf("cancelled: %s, %s", p.Got, p.Now)
	}
	var fix []string
	for _, l := range p.Changes[1].Lines {
		if l.Op != "" {
			fix = append(fix, l.Op+strings.TrimSpace(l.T))
		}
	}
	if want := []string{"-for _, it := range items {", "+for i, it := range items {", "+s.release(items[:i])"}; !slices.Equal(fix, want) || !p.Changes[0].New || p.Changes[0].Fix || !p.added("orders/leak_test.go") || p.added("orders/orders.go") {
		t.Errorf("changes: %v", fix)
	}
	if a := r.trace("stock-leak/after"); a.name(6) != "orders.Service.release" || a.Root != r.Root || a.Git == nil || a.Git.Commit != p.Git.Commit {
		t.Errorf("the run with the fix: %s in %s", a.name(6), a.Root)
	}
	fs := r.order()
	if code, _ := r.moved(fs[0]); fs[0].ID != "stock-leak" || code != nil { // other files may change while this runs
		t.Errorf("first %s, changed since %v", fs[0].ID, code)
	}
	if told(p.Tests.Before) != "failed" || told(p.Tests.After) != "passed" || p.Adapter != "go, built in" || !p.Judgement || p.Git == nil || len(p.Files) < 6 || p.Env["GOVERSION"] == "" {
		t.Errorf("tests %+v, by %s, git %v, %d files, env %v", p.Tests, p.Adapter, p.Git, len(p.Files), p.Env)
	}
	review([]string{"view", "-t", f, "-no-open"})
	b, err := os.ReadFile(strings.TrimSuffix(f, ".json") + ".html")
	must(err)
	if n := strings.Count(dataIn(t, string(b)), `"command":"go test -run TestStockComesBack`); n != 3 { // the proof's, before and after
		t.Errorf("%d commands, so the page has another number of runs", n)
	}
	chatAbout(t, r.page(f))
	// A new run is checked against the old claim.
	review([]string{"run", "stock-leak", "-t", f, "-run", "TestStockComesBack", "-pkg", "./orders", "-add", "testdata/review/leak/add", "-times", "1"})
	if p := openReview(f).find("stock-leak").Proof; p.Proven || !strings.Contains(p.Reason, "no run with a fix") || p.Attempt != 2 {
		t.Errorf("without the fix: %v, %s", p.Proven, p.Reason)
	}
	review([]string{"verify", "cancelled", "-t", f})
	if p := openReview(f).find("cancelled").Proof; !p.Proven || p.Attempt != 1 {
		t.Errorf("verified: %v, %s, attempt %d", p.Proven, p.Reason, p.Attempt)
	}
	review([]string{"drop", "stock-leak", "-t", f})
	if r := openReview(f); len(r.Findings) != 1 || r.Attempts["stock-leak"] != 2 {
		t.Errorf("%d findings after one was dropped", len(r.Findings))
	}
}

// The page walks through every finding and back, by keys and buttons, and says what is not the repository's.
func TestReviewPage(t *testing.T) {
	if apart(t) {
		return
	}
	_, r := reviewed(t)
	leak := r.find("stock-leak")
	if leak.Proof.Git == nil { // not in a checkout, so there is nothing to say about its state
		leak.Proof.Git = &Git{Commit: "0123456789abcdef"}
	}
	leak.Proof.Notes, leak.Proof.Git.Dirty, leak.Proof.Status = nil, true, []string{"M go.mod"}
	leak.Proof.Changes[0].Notes = []string{"has an init function"}
	leak.Proof.Tests.After = []string{"", ""}
	open := *leak
	open.Claims = Claims{ID: "guess", Title: "Orders race"}
	r.Findings = append([]*Finding{&open}, r.Findings...)
	s := pageOf(t, r.page("my.json"), nil)
	has(t, s, "closed true\nNOT PROVEN guess: kind must be bug or improvement",
		"# stock-leak: High severity bug. Held in ", "# cancelled: Low severity improvement. Held in 2 of 2 runs",
		"flag Uncommitted changes", "flag Test outcome unknown", "flag 1 note",
		"note orders/leak_test.go has an init function", "note The code had uncommitted changes, so the commit alone is not what ran: M go.mod.",
		"claim The order failed on the desks, but the two lamps reserved before it were gone: 3 of 5 were left.",
		"test failed, then ended, but whether it passed isn't known",
		"step stock-leak, story 3, before, orders.Service.Place\n  step stock-leak, story 4, after, orders.Service.Place\n",
		"orders/leak_test.go is added, then added\n  orders/orders.go is the repository's, then fix\n  orders/orders.go there: 47=47 48=48 49=49 50~50 51=51 52~52 53=52 54=53 55=54\n  scrolled to stock-leak, story 1, before, orders.Service.Place\n  scrolled to stock-leak, story 4, after, orders.Service.Place\n  back stock-leak, finding 1, before",
		"swapped stock-leak, read 1, after, orders.Service.Place -t 'my.json#stock-leak/after'\n  and back stock-leak, read 1, before, orders.Service.Place -t 'my.json#stock-leak'",
		"calls stock-leak, calls 1, after, orders.Service.Place\n  fixed orders.Service.Place\n  escape the overview, after stock-leak\n  again stock-leak, calls 1, after,",
		"] cancelled, finding 1", "[ stock-leak, finding 1, before, orders.Service.Place\n[ stock-leak",
		"panel 0 stock-leak, finding 1", "escape the overview, after stock-leak\nescape the overview, after stock-leak\nunknown the overview")
}

// What the runs don't show is refused, with the reason.
func TestFalseFindings(t *testing.T) {
	if apart(t) {
		return
	}
	_, r := reviewed(t)
	b, err := json.Marshal(r.find("stock-leak").Claims)
	must(err)
	for want, change := range map[string]func(*Finding){
		`was 3, not 0`:               func(f *Finding) { f.Actual.Value = "0" },
		"nothing is wrong here":      func(f *Finding) { f.Expected.Value = "3" },
		"5, not the expected 4":      func(f *Finding) { f.Expected.Value = "4" },
		"expected: value is missing": func(f *Finding) { f.Expected.Value = "" },
		"one case":                   func(f *Finding) { f.Claim = "It always loses {actual} lamps." },
		"doesn't measure time":       func(f *Finding) { f.Title = "Orders get slower" },
		"title: the number 40000":    func(f *Finding) { f.Title = "40k lamps are lost" },
		"claim: the number 40 ":      func(f *Finding) { f.Claim = "40 lamps were lost." },
		"{gone} has no evidence":     func(f *Finding) { f.Claim = "{gone} lamps were lost." },
		"must be about the same call: 4": func(f *Finding) {
			f.Actual = &Ev{Call: 4, Name: `after s.units["lamp"]`, Value: "3"}
			f.Fixed = &Ev{Call: 8, Name: `after s.units["lamp"]`, Value: "0"}
		},
		"must measure what actual does":  func(f *Finding) { f.Fixed = &Ev{Call: 1, Name: "customer", Value: "Ada"} },
		"fixed is missing":               func(f *Finding) { f.Fixed = nil },
		"actual is missing":              func(f *Finding) { f.Actual = nil },
		"never panicked":                 func(f *Finding) { f.Actual = &Ev{Call: 1, Check: "panicked"} },
		"doesn't say":                    func(f *Finding) { f.Expected.Source = &Source{"stock/stock.go", 20, "gives everything back"} },
		"but at 20":                      func(f *Finding) { f.Expected.Source = &Source{"stock/stock.go", 3, "fails without changing anything"} },
		"your own word":                  func(f *Finding) { f.Expected.Source = &Source{"orders/leak_test.go", 1, "package orders"} },
		"isn't a path inside":            func(f *Finding) { f.Expected.Source = &Source{"../README.md", 1, "# codetrace"} },
		"same is missing":                func(f *Finding) { f.Kind, f.Same = "improvement", nil },
		"same[0]: before":                func(f *Finding) { f.Same = []Pair{{*f.Actual, *f.Fixed}} },
		"the story is missing":           func(f *Finding) { f.Story = nil },
		"where it went wrong":            func(f *Finding) { f.Story = f.Story[3:] },
		"shows the run with the fix":     func(f *Finding) { f.Story = f.Story[:3] },
		"is what the test passed itself": func(f *Finding) { f.Actual = &Ev{Call: 1, Name: "customer", Value: "Ada"} },
		"source is missing. That the call": func(f *Finding) {
			f.Actual, f.Fixed = &Ev{Call: 1, Check: "returned"}, nil
			f.Expected = Expected{}
			f.Proof.After, f.Same = nil, nil
		},
		"source is missing. That line 51": func(f *Finding) {
			f.Actual, f.Fixed = &Ev{Call: 1, Check: "ran", Line: 51}, nil
			f.Expected = Expected{}
			f.Proof.After, f.Same = nil, nil
		},
		"it must be a result": func(f *Finding) {
			f.Same = []Pair{{Ev{Call: 1, Name: "customer", Value: "Ada"}, Ev{Call: 1, Name: "customer", Value: "Ada"}}}
		},
		"same[0]: it must be about the sa": func(f *Finding) {
			f.Same = []Pair{{Ev{Call: 4, Name: "return", Value: "nil"}, Ev{Call: 8, Name: "return", Value: "nil"}}}
		},
		"{actual} is what codetrace":       func(f *Finding) { f.Evidence[0].As = "actual" },
		"{fixed} is what codetrace":        func(f *Finding) { f.Evidence[0].As, f.Evidence[0].Name = "", "fixed" },
		"{start} is there twice":           func(f *Finding) { f.Evidence = append(f.Evidence, f.Evidence[0]) },
		"direction is missing":             func(f *Finding) { calls(f, "5", "") },
		"so not more":                      func(f *Finding) { calls(f, "", "more") },
		"5 isn't fewer than 2 times":       func(f *Finding) { calls(f, "5", "fewer") },
		"direction is only for":            func(f *Finding) { f.Expected.Direction = "fewer" },
		"fails with the fix, in run 2":     func(f *Finding) { f.Proof.Tests.After = []string{"passed", "failed"} },
		"cut or redacted":                  func(f *Finding) { f.Expected.Value = "‹redacted›" },
		"was never run":                    func(f *Finding) { f.Proof.Before = nil },
		"is damaged":                       func(f *Finding) { f.Proof.Before = []*Trace{{Version: version, Nodes: []Node{{}, {Fn: 7}}}} },
		"isn't among the files":            func(f *Finding) { f.Expected.Source = &Source{"stock/none.go", 1, "package stock"} },
		"the title can't have":             func(f *Finding) { f.Title = "{actual} lamps" },
		"severity must be":                 func(f *Finding) { f.Severity = "huge" },
		"no such function was called":      func(f *Finding) { f.Hide = []string{"orders.nothing"} },
		"fixed: with the fix: call 1":      func(f *Finding) { f.Fixed.Value = "3" },
		"part of what actual measures":     func(f *Finding) { f.Ignore = []string{"units"} },
		"isn't the name of a field":        func(f *Finding) { f.Ignore = []string{".*"} },
		"in is after, or left out":         func(f *Finding) { f.Story[0].Show[0].In = "before" },
		"was added for the proof. Show wh": func(f *Finding) { f.Proof.Changes[0].File = "orders/orders.go" },
	} {
		f := &Finding{Proof: r.find("stock-leak").Proof}
		must(json.Unmarshal(b, &f.Claims))
		f.Proof.Changes = slices.Clone(f.Proof.Changes)
		change(f)
		if err := f.check(r.Root); err == nil || !strings.Contains(err.Error(), want) || f.Proof.Proven {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// A source in the repository is taken, with the whole line.
	f := r.find("stock-leak")
	f.Expected.Source = &Source{"stock/stock.go", 20, "fails without changing anything"}
	if err := f.check(r.Root); err != nil {
		t.Fatal(err)
	}
	if s := f.Proof.Said; s == nil || s.Text != "// Reserve takes qty units or fails without changing anything." || s.Committed != (f.Proof.Git != nil) || f.Proof.Judgement {
		t.Errorf("said %+v", s)
	}
	f.Proof.Git = &Git{Commit: "--output=x"}
	if err := f.check(r.Root); err != nil || f.Proof.Said.Committed {
		t.Errorf("an edited commit: %v, %+v", err, f.Proof.Said)
	}
	// An outcome that differs between runs is told, also one that only the story shows, and which it was.
	for call, want := range map[int]string{1: "held in 1 of 2 runs", 4: "held in 1 of 2 runs, and what was measured in 2"} {
		s := f.Proof.Before[1].Nodes[call].Post
		was := s[0]
		s[0] = strings.Replace(was, "\"lamp\": 3", "\"lamp\": 5", 1)
		if err := f.check(r.Root); err != nil || s[0] == was || f.Proof.Held != 1 || f.Proof.held() != want || len(f.Proof.Missed) != 1 || !strings.Contains(f.facts(), "not found again in run 2: ") || !strings.Contains(f.Proof.Missed[0], "was 5, not 3") {
			t.Errorf("unstable: %v, %s, %q", err, f.Proof.held(), f.Proof.Missed)
		}
		s[0] = was
	}
	// So is a call that only the story shows and that another run doesn't have.
	in := f.Proof.Before[1].Nodes[4].In
	was := in[1]
	in[1] = "\"desk\""
	if err := f.check(r.Root); err != nil || f.Proof.Held != 1 || f.Proof.Core != 2 || !strings.Contains(strings.Join(f.Proof.Missed, " "), "there desk") {
		t.Errorf("a call of the story: %v, %s, %q", err, f.Proof.held(), f.Proof.Missed)
	}
	// Such a call can differ if the reviewer says so, and a reader is told.
	f.Ignore = []string{f.Proof.Before[1].Fns[f.Proof.Before[1].Nodes[4].Fn].Params[1]}
	if err := f.check(r.Root); err != nil || !strings.Contains(f.facts(), "lets this differ") {
		t.Errorf("ignored: %v, %s", err, f.facts())
	}
	in[1], f.Ignore = was, nil
	// Run again, a call that isn't there any more is told, and verify keeps the runs that have it.
	now, story := f.Proof, f.Story[1].Show[len(f.Story[1].Show)-1].Call
	other := *now.Before[0]
	other.Nodes = other.Nodes[:2]
	now.Before = []*Trace{&other}
	lost := f.follow(&f.Proof, &now, true)
	if !strings.Contains(strings.Join(lost, "\n"), fmt.Sprintf("story[1], show: call %d can't be found again", story)) || f.Story[1].Show[len(f.Story[1].Show)-1].Call != story {
		t.Errorf("lost: %q", lost)
	}
	f.Proof.Lost = lost
	if err := f.check(r.Root); err == nil || !strings.Contains(err.Error(), "can't be found again") {
		t.Errorf("a lost call: %v", err)
	}
	f.Proof.Lost = nil
	must(f.check(r.Root))
	// The repository changed since.
	f.Proof.Files["shop/stock/stock.go"], f.Proof.Files["README.md"] = "x", "x"
	if code, other := r.moved(f); !slices.Equal(code, []string{"shop/stock/stock.go"}) || !slices.Contains(other, "README.md") {
		t.Errorf("moved: %v, %v", code, other)
	}
	f.Proof.Files["shop/orders/orders.go"] = "x"
	if err := r.fits(f); err == nil {
		t.Error("the fix would undo a change")
	}
}

// calls makes a finding one about how often stock.Store.Reserve was called: 2 times, also with the fix.
func calls(f *Finding, value, direction string) {
	f.Actual = &Ev{Call: 1, Check: "calls", Fn: "stock.Store.Reserve"}
	f.Fixed = &Ev{Call: 1, Check: "calls", Fn: "stock.Store.Reserve"}
	f.Expected = Expected{Value: text(value), Direction: direction}
}

// The same call is found by what it is, not by its number.
func TestTwin(t *testing.T) {
	mk := func(in ...string) *Trace {
		t := &Trace{Fns: []Fn{{Name: "f", Params: []string{"x"}}}}
		for _, v := range in {
			t.Nodes = append(t.Nodes, Node{Up: -1, In: []string{v}})
		}
		return t
	}
	exact := matching{}
	a, b := mk("1", "2", "1", "3"), mk("2", "1", "1")
	for i, want := range []int{1, 0, 2} {
		if got, err := a.twin(i, b, exact); err != nil || got != want {
			t.Errorf("call %d is %d there, %v", i, got, err)
		}
	}
	if _, err := a.twin(3, b, exact); err == nil || !strings.Contains(err.Error(), "same arguments in the other run: x was 3, there 1") {
		t.Error(err)
	}
	if _, err := mk("1").twin(0, mk("1", "1"), exact); err != nil {
		t.Error("the first of more calls isn't found", err)
	}
	if _, err := mk("1", "1").twin(1, mk("1"), exact); err == nil || !strings.Contains(err.Error(), "called 2 times with these arguments, in the other run 1 time") {
		t.Error(err)
	}
	a, b = mk("&a.S{n: 1}"), mk("&a.S{n: 1, more: 2}")
	if _, err := a.twin(0, b, matching{loose: true}); err != nil {
		t.Error("a field that a fix added counts")
	}
	if _, err := a.twin(0, b, exact); err == nil {
		t.Error("another value is the same without a fix")
	}
}

// What a receiver holds can differ, but never which call is meant.
func TestTwinReceiver(t *testing.T) {
	type c struct {
		up       int
		seq, arg string
	}
	mk := func(cs ...c) *Trace {
		t := &Trace{Fns: []Fn{{Name: "main"}, {Name: "other"}, {Name: "S.f", Recv: true, Params: []string{"s", "r"}}}, Nodes: []Node{{Up: -1}, {Fn: 1, Up: -1}}}
		for _, c := range cs {
			t.Nodes = append(t.Nodes, Node{Fn: 2, Up: c.up, In: []string{"&S{db: DB{seq: " + c.seq + "}}", "R{id: " + c.arg + ", n: 5}"}})
		}
		return t
	}
	a := mk(c{0, "12", "1"}, c{0, "13", "1"}, c{0, "14", "2"})
	for name, x := range map[string]struct {
		o      *Trace
		call   int
		ignore string
		want   int
		says   string
	}{
		"other numbers":          {mk(c{0, "31", "1"}, c{0, "32", "1"}, c{0, "33", "2"}), 3, "", 3, "s.db.seq was 13, there 32"},
		"numbers moved by one":   {mk(c{0, "13", "1"}, c{0, "14", "1"}, c{0, "15", "2"}), 3, "", 3, "s.db.seq was 13, there 14"},
		"another order":          {mk(c{0, "14", "2"}, c{0, "13", "1"}, c{0, "12", "1"}), 3, "", 3, ""},
		"one call more":          {mk(c{0, "31", "1"}, c{0, "32", "1"}, c{0, "32", "1"}, c{0, "33", "2"}), 3, "", -1, "called 2 times with these arguments, in the other run 3 times"},
		"another caller":         {mk(c{0, "31", "1"}, c{1, "32", "1"}, c{0, "33", "2"}), 3, "", -1, "by others"},
		"another argument":       {mk(c{0, "12", "1"}, c{0, "13", "1"}, c{0, "14", "3"}), 4, "", -1, "r.id was 2, there 3. Make the test give it the same each time, or let it differ with \"ignore\": [\"id\"]"},
		"an ignored argument":    {mk(c{0, "12", "4"}, c{0, "13", "5"}, c{0, "14", "6"}), 3, "id", 3, "r.id was 1, there 5"},
		"ignored, one call more": {mk(c{0, "12", "4"}, c{0, "13", "5"}, c{0, "14", "6"}, c{0, "15", "7"}), 3, "id", -1, "3 times with these arguments, in the other run 4 times"},
		"another name ignored":   {mk(c{0, "12", "1"}, c{0, "13", "1"}, c{0, "14", "3"}), 4, "n", -1, "r.id was 2, there 3"},
	} {
		var but []string
		how := matching{but: &but}
		if x.ignore != "" {
			how.ignore = []string{x.ignore}
		}
		got, err := a.twin(x.call, x.o, how)
		if err != nil {
			got, but = -1, []string{err.Error()}
		}
		if s := strings.Join(but, "; "); got != x.want || !strings.Contains(s, x.says) || (x.says == "") != (s == "") {
			t.Errorf("%s: call %d, %s", name, got, s)
		}
	}
}

// The first difference is told by its path, with both values.
func TestDiffer(t *testing.T) {
	for _, x := range []struct{ a, b, skip, want string }{
		{"T{a: 1, b: U{c: [1, 2]}}", "T{a: 1, b: U{c: [1, 3]}}", "", ".b.c[1] was 2, there 3"},
		{"map{\"k\": T{a: \"x\"}}", "map{\"k\": T{a: \"\"}}", "", "[\"k\"].a was \"x\", there \"\""},
		{"[1, 2]", "[1]", "", " was 2 elements, there 1 element"},
		{"T{a: 1}", "T{a: 1, b: 2}", "", ".b was missing, there 2"},
		{"map{\"k\": 1}", "map{}", "", "[\"k\"] was 1, there missing"},
		{"T{a: 1, b: 2}", "T{a: 3, b: 2}", "a", ""},
		{"T{a: 1}", "T{a: 1, b: 2}", "b", ""},
		{"T{a: 1, b: 2}", "T{a: 3, b: 4}", "a", ".b was 2, there 4"},
	} {
		got := ""
		if g := differ(norm(x.a), norm(x.b), false, []string{x.skip}); g != nil {
			got = g.String()
		}
		if got != x.want {
			t.Errorf("%s and %s: %q", x.a, x.b, got)
		}
	}
}

// Mismatches are told by what they have in common, and all of them on demand.
func TestDiffers(t *testing.T) {
	c := Check{Tool: "cov", Blocks: 20, Mismatches: strings.Fields("a b c d e f g"), Causes: []Cause{{"in one way", 6}, {"in another", 1}}}
	s := printed(t, func() { c.differ("x.json", false) })
	has(t, s, "6 in one way:\n    a\n    b\n    c\n    d\n    … 2 more\n  1 in another:\n    g\n", "Run it once more", "outline -mismatches -t 'x.json'")
	has(t, printed(t, func() { c.differ("", true) }), "    d\n    e\n    f\n  1 in another:\n    g\n")
	has(t, c.verdict(), "WARNING, 7 counts differ from cov: 6 in one way; 1 in another.")
	for want, causes := range map[string][]Cause{
		"vary": {{"in code that a separate goroutine" + byTiming, 5}, {onlyFirst, 2}},
		"bad":  {{onlyFirst, 6}, {"only in the second of the two runs", 1}},
	} {
		if c.Causes = causes; c.said().Is != want {
			t.Errorf("%v: %+v, not %s", causes, c.said(), want)
		}
	}
	if c.Causes = []Cause{{onlyFirst, 6}}; c.said().Is != "bad" {
		t.Error("a mismatch without a cause is explained")
	}
	c.Causes = nil
	has(t, printed(t, func() { c.differ("", false) }), "7 for a reason that this recording doesn't tell")
}

// Long values are cut unless they are asked for, and a marked line without code is told.
func TestShown(t *testing.T) {
	long := "\"" + strings.Repeat("x", 300) + "\""
	tr := &Trace{Files: map[string]string{"a.go": "func f(s string) {\n\tg(s)\n\n}\n"}, Fns: []Fn{{Name: "f", File: "a.go", Line: 1, End: 4, Params: []string{"s"}}}, Nodes: []Node{{Up: -1, In: []string{long}, To: 1}}}
	s := printed(t, func() { tr.print(0, 0, false) })
	has(t, s, "1 value was cut at 160 characters: show -full 0")
	if strings.Contains(s, long) {
		t.Error("a long value is whole")
	}
	has(t, printed(t, func() { tr.print(0, 0, true) }), long)
	got := strings.Join(tr.blank(Step{Show: []Show{{From: 1, To: 4, Mark: []int{2, 3, 4}}}}), "; ")
	has(t, got, "line 3 of call 0 is empty", "line 4 of call 0 is only }")
	if strings.Contains(got, "line 2") {
		t.Error(got)
	}
}

// printed is what f writes to stdout.
func printed(t *testing.T, f func()) string {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	must(err)
	defer out.Close()
	was := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = was }()
	f()
	b, err := os.ReadFile(out.Name())
	must(err)
	return string(b)
}

// An empty text is told as one, also in a sentence.
func TestFill(t *testing.T) {
	for text, want := range map[string]string{"It was {x} instead of {y}.": "It was \"\" instead of 5.", "It was \"{x}\".": "It was \"\".", "{x}": "\"\"", "{z} stays": "{z} stays"} {
		if got := fill(Note{Text: text, Evidence: []Ev{{Name: "x", Value: "\"\""}, {As: "y", Name: "q", Value: "5"}}}); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}

func TestEqual(t *testing.T) {
	for _, x := range []struct {
		a, b        string
		want, loose bool
	}{
		{"1.50", "1.5", true, true}, {"1e3", "1000", true, true}, {"1", "2", false, false}, {"\"a\"", "a", true, true},
		{"map{\"a\": 1, \"b\": 2}", "map{\"b\": 2.0, \"a\": 1}", true, true}, {"map{\"a\": 1}", "map{\"a\": 1, \"b\": 2}", false, false},
		{"p.T{a: 1}", "p.T{a: 1, b: 2}", false, true}, {"p.T{a: 1}", "p.T{b: 1}", false, false}, {"[1, 2]", "[2, 1]", false, false},
		{"[p.T{a: [1.0]}]", "[p.T{a: [1]}]", true, true}, {"{}", "{a: 1}", false, false}, {"[]", "[]", true, true}, {"", "x", false, false}, {"map", "m", false, false},
		{"{tuple: [1, 2]}", "[1, 2]", false, false}, {"{set: [1, 2]}", "{tuple: [1, 2]}", false, false}, {"{tuple: [1, 2]}", "{tuple: [1, 2]}", true, true},
	} {
		if equal(x.a, x.b, false) != x.want || equal(x.a, x.b, true) != x.loose || equal(x.b, x.a, false) != x.want {
			t.Errorf("%s and %s", x.a, x.b)
		}
	}
	if whole("[1, …]") || whole("{a: ‹redacted›}") || !whole("1") {
		t.Error("whole")
	}
}

func TestMoveLine(t *testing.T) {
	a, b := "1\n2\n3\n4\n5\n", "0\n1\n2\n3x\n3y\n4\n"
	for line, want := range map[int]string{1: "2 []", 2: "3 []", 3: "0 [4 5]", 4: "6 []", 5: "0 []"} {
		exact, near := moveLine(a, b, line)
		if got := fmt.Sprint(exact, " ", near); got != want {
			t.Errorf("line %d: %s, not %s", line, got, want)
		}
	}
}

func TestNumbers(t *testing.T) {
	for s, want := range map[string]string{"10k": "10000", "the 2nd of 3 at 1.5": "1.5 2 3", "beans-1kg": "1", "v2 utf8 x_3": "", "2M": "2000000", "a[10]": "10"} {
		if got := strings.Join(slices.Sorted(maps.Keys(numbers(s))), " "); got != want {
			t.Errorf("%s: %q, not %q", s, got, want)
		}
	}
	for s, bad := range map[string]bool{"The second round fails": false, "It takes seconds": true, "It took 3 s": true, "a second time": false} {
		if got := slices.ContainsFunc(overclaims, func(o struct {
			re  *regexp.Regexp
			why string
		}) bool {
			return o.re.MatchString(s)
		}); got != bad {
			t.Errorf("%s: refused is %v", s, got)
		}
	}
}

// A finding needs no Go: a throw that a test already shows, through an adapter.
func TestReviewExternal(t *testing.T) {
	toy(t)
	t.Setenv("CODETRACE_CACHE", filepath.Join(t.TempDir(), "functions.json"))
	f := filepath.Join(t.TempDir(), "review.json")
	review([]string{"start", "-t", f, "-dir", "testdata/toy/project"})
	if s := pageOf(t, openReview(f).page(f), nil); strings.TrimSpace(s) != "closed true" {
		t.Errorf("without findings the page says %s", s)
	}
	review([]string{"run", "fails", "-t", f, "-lang", "toy", "-run", "main", "-times", "1"})
	r := openReview(f)
	if s := pageOf(t, r.page(f), nil); !strings.HasPrefix(s, "closed true\nNOT PROVEN fails: ") {
		t.Errorf("before anything is claimed the page says %s", s)
	}
	review([]string{"view", "-t", f, "-no-open"})
	x := r.find("fails")
	x.Claims = Claims{ID: "fails", Kind: "bug", Severity: "low", Title: "It throws", Claim: "The call threw.", Actual: &Ev{Call: 5, Check: "panicked"},
		Story: []Step{{Title: "Throw", Text: "It throws.", Show: []Show{{Call: 5, From: 20, To: 22}}}}}
	if err := x.check(r.Root); err != nil || x.Proof.Want != "returned" || !strings.HasPrefix(x.Proof.Got, "threw") || x.Proof.held() != "run once" {
		t.Errorf("%v: %+v", err, x.Proof.Got)
	}
}

func TestDifference(t *testing.T) {
	show := func(ls []DiffLine) (s string) {
		for _, l := range ls {
			s += fmt.Sprintf("%s%d%s ", l.Op, l.N, l.T)
		}
		return strings.TrimSpace(s)
	}
	for _, x := range []struct{ a, b, want string }{
		{"a\nb\nc\n", "a\nx\nc\n", "1a -2b +2x 3c"},
		{"a\nb\n", "a\n", "1a -2b"},
		{"1\n2\n3\n4\n5\n6\n", "1\n2\n3\n4\n5\n6\n7\n", "44 55 66 +77"},
	} {
		if got := show(near(align(x.a, x.b, false))); got != x.want {
			t.Errorf("%q to %q: %s", x.a, x.b, got)
		}
	}
	if got := show(near(align("", "a\n", true))); got != "+1a" {
		t.Errorf("new: %s", got)
	}
}

// The skill is what installed copies and codetrace guide both show: its links and commands must be there.
func TestSkill(t *testing.T) {
	fs, err := skill.ReadDir("skill")
	must(err)
	all := ""
	for _, f := range fs {
		b, err := skill.ReadFile("skill/" + f.Name())
		must(err)
		all += string(b)
		for _, m := range regexp.MustCompile(`\]\(([^)]+)\)`).FindAllStringSubmatch(string(b), -1) {
			if _, err := skill.ReadFile("skill/" + m[1]); err != nil {
				t.Errorf("%s links to %s, which isn't there", f.Name(), m[1])
			}
		}
	}
	head, err := skill.ReadFile("skill/SKILL.md")
	must(err)
	m := regexp.MustCompile(`(?s)^---\nname: codetrace\ndescription: ([^\n]+)\n---\n`).FindStringSubmatch(string(head))
	if m == nil || len(m[1]) > 1024 || strings.Contains(m[1], ": ") {
		t.Error("SKILL.md needs a name and a description that YAML can read")
	}
	for _, c := range regexp.MustCompile(`codetrace (record|annotate|outline|show|view|review|guide|notes|path)\b`).FindAllString(usage+reviewUsage, -1) {
		if !strings.Contains(all, c) {
			t.Errorf("the skill never says %q", c)
		}
	}
}
