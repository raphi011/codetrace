package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var ferryFiles = map[string]string{
	"go.mod":    "module ferry\n\ngo 1.25\n",
	"deck/a.go": "package deck\n\nimport \"errors\"\n\nvar ErrFull = errors.New(\"full\")\n\ntype Deck struct{ Free int }\n\nfunc (d *Deck) Hold(n int) error {\n\tif n > d.Free {\n\t\treturn ErrFull\n\t}\n\td.Free -= n\n\treturn nil\n}\n\nfunc (d *Deck) Back(n int) { d.Free += n }\n",
	"fare/a.go": "package fare\n\nfunc Quote(n int) int { return n * rate(n) }\n\nfunc rate(n int) int { return 450 }\n\nfunc Refund(paid int) int { return half(paid) }\n\nfunc half(n int) int { return n / 2 }\n",
	"office/a.go": `package office

import (
	"ferry/deck"
	"ferry/fare"
)

type Office struct {
	Deck  *deck.Deck
	Limit int
}

func (o *Office) Book(n int) (int, error) {
	if err := o.Deck.Hold(n); err != nil {
		return 0, err
	}
	price := fare.Quote(n)
	if price > o.Limit {
		o.Deck.Back(n)
		return 0, errDeclined
	}
	return price, nil
}

func (o *Office) Cancel(n, paid int) int {
	o.Deck.Back(n)
	return fare.Refund(paid)
}
`,
	"office/b.go": "package office\n\nimport \"errors\"\n\nvar errDeclined = errors.New(\"declined\")\n",
	"office/a_test.go": `package office

import (
	"testing"

	"ferry/deck"
)

func office() *Office { return &Office{&deck.Deck{Free: 9}, 9000} }

func TestBooks(t *testing.T) {
	if n, err := office().Book(4); n != 1800 || err != nil {
		t.Fatal(n, err)
	}
}

func TestCancels(t *testing.T) {
	o := office()
	n, _ := o.Book(4)
	if o.Cancel(4, n) != 900 {
		t.Fatal()
	}
}

func TestBooksTwice(t *testing.T) { o := office(); o.Book(1); o.Book(2) }

func TestRefusesWhenFull(t *testing.T) { office().Book(10) }

func TestDeclinedCard(t *testing.T) { o := office(); o.Limit = 1; o.Book(2) }

func TestBroken(t *testing.T) { t.Fatal("as it should") }
`,
	"fare/a_test.go":   "package fare\n\nimport \"testing\"\n\nfunc TestQuote(t *testing.T) { Quote(1) }\n",
	"board/a.go":       "package board\n\nfunc Line() string { return \"x\" }\n",
	"signal/a.go":      "package signal\n\nfunc Horn() {}\n",
	"signal/a_test.go": "package signal\n\nimport \"testing\"\n\nfunc TestHorn(t *testing.T) { Horn() }\n",
}

func TestSoundsBad(t *testing.T) {
	for name, want := range map[string]bool{"TestRefusesWhenFull": true, "TestHTTPError": true, "TestNotifies": false, "TestBooksACar": false, "test_cart.py::TestLimits::test_not_found": true,
		"TestNorth": false, "TestInvalidDate": true, "tests/errors/test_cart.py::test_adds": false, "TestNoRoom": true, "TestOutline": false} {
		if soundsBad(name) != want {
			t.Error(name)
		}
	}
}

// The main flow comes first, then what adds the most, then failures, and nothing that adds nothing.
func TestPathPropose(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, ferryFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	ix, _ := indexed(t, dir, nil)
	names := func(n int) (l []string) {
		ps, _ := ix.propose(n)
		for _, p := range ps {
			l = append(l, fmt.Sprintf("%s, %s %d %d", ix.Tests[p.test].Name, p.part, p.newFns, p.newCode))
		}
		return
	}
	for n, want := range map[int]string{
		7: "TestBooks, main flow 4 6|TestCancels, adds the most 4 4|TestHorn, adds the most 1 1|TestRefusesWhenFull, failure 0 2|TestDeclinedCard, failure 0 1",
		3: "TestBooks, main flow 4 6|TestCancels, adds the most 4 4|TestRefusesWhenFull, failure 0 2",
		1: "TestBooks, main flow 4 6",
	} {
		// how many pieces a line has is up to the compiler, so only their order counts
		if got := strings.Join(names(n), "|"); regexp.MustCompile(` \d+(\||$)`).ReplaceAllString(got, "$1") != regexp.MustCompile(` \d+(\||$)`).ReplaceAllString(want, "$1") {
			t.Errorf("%d: %s", n, got)
		}
	}
	file := filepath.Join(dir, "docs", "path.json")
	must(os.Mkdir(filepath.Dir(file), 0o700))
	has(t, printed(t, func() { pathPropose([]string{"-dir", dir, "-o", file}) }), "1. ./office TestBooks\n    main flow: runs 4 functions of 3 packages\n", "How they were chosen:\n1. The main flow", "Tests left out: 1 failed\n", "Not reached: ferry/board, 1 function: no test runs it\n")
	p, err := loadPath(file)
	if err != nil || len(p.Stops) != 5 || p.Dir != ".." || p.Stops[0].Run != "^TestBooks$" || p.Stops[0].Pkg != "./office" || p.Stops[0].Notes != "path-stories/TestBooks.json" {
		t.Errorf("%+v %v", p, err)
	}
	// What isn't up to date is no reason for anything.
	put1(dir, "office/a.go", strings.Replace(ferryFiles["office/a.go"], "price > o.Limit", "price >= o.Limit", 1))
	ix = must1(openIndex(dir))
	if s := strings.Join(names(7), "|"); strings.Contains(s, "TestBooks") || !strings.Contains(s, "TestHorn") {
		t.Error("after a change:", s)
	}
}

func TestPathFile(t *testing.T) {
	stop := `{"run":"^TestA$","title":"a","teaches":"b","why":"c"%s}`
	for s, want := range map[string]string{
		`{"title":"x"}`:                                                             "isn't a path",
		`{"path":2,"title":"x","stops":[]}`:                                         "version 2",
		`{"path":1,"title":"x","stops":[]}`:                                         "0 stops",
		`{"path":1,"stops":[{"title":"x"}]}`:                                        "no run",
		`{"path":1,"stops":[` + stop + `,` + stop + `]}`:                            "same test",
		`{"path":1,"stops":[` + fmt.Sprintf(stop, `,"proven":true`) + `]}`:          "unknown field",
		`{"path":1,"stops":[` + fmt.Sprintf(stop, `,"notes":"../../x.json"`) + `]}`: "below the folder",
	} {
		if _, err := readPath([]byte(strings.ReplaceAll(s, "%s", ""))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", s, err)
		}
	}
	p, err := readPath([]byte(`{"path":1,"title":"a\u202eb","stops":[{"run":"^TestA$","why":"` + strings.Repeat("x", 301) + `"}]}`))
	if err != nil || strings.Contains(p.Title, "\u202e") {
		t.Fatal(p, err)
	}
	if s := strings.Join(p.wants(), "|"); s != "stop 1: why has 301 characters, the limit is 300|stop 1 lacks title, teaches" {
		t.Error(s)
	}
	dir := t.TempDir()
	put1(dir, "in/path.json", `{"path":1,"title":"x","dir":"..","stops":[{"run":"^TestA$"}]}`)
	if p, err = loadPath(filepath.Join(dir, "in", "path.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.module(); err == nil {
		t.Error("it leads out of its folder, which is no repository")
	}
}

const ferryPath = `{"path":1,"title":"The office","about":"Two bookings.","dir":"..","stops":[
{"run":"^TestBooks$","pkg":"./office","notes":"s/books.json","title":"One booking","teaches":"The order.","why":"It goes well."},
{"run":"^TestCancels$","pkg":"./office","notes":"s/cancels.json","title":"A cancellation","teaches":"The refund.","before":"Stop 1.","why":"The other half."}]}`

// A path is taken as far as recordings show it: what is missing, wrong or out of date is said, and none of it is guessed.
func TestPath(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, ferryFiles)
	put1(dir, ".git/HEAD", "ref: refs/heads/main\n")
	put1(dir, "docs/path.json", ferryPath)
	file := filepath.Join(dir, "docs", "path.json")
	books := func(price string) string {
		return `{"story":[{"title":"The price","text":"It costs {price}.","show":[{"call":0,"from":17,"to":18}],"evidence":[{"as":"price","call":0,"line":17,"name":"price","value":"` + price + `"}]}]}`
	}
	put1(dir, "docs/s/books.json", books("1800"))
	report := func() *PathReport {
		t.Helper()
		r, err := must1(loadPath(file)).report()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	states := func(r *PathReport) (s string) {
		for _, x := range r.Stops {
			s += x.State + " "
		}
		return strings.TrimSpace(s)
	}
	expect := func(when, want string, say ...string) *PathReport {
		t.Helper()
		r := report()
		if s := states(r); s != want {
			t.Errorf("%s: %s, want %s", when, s, want)
		}
		has(t, jsonText(r), say...)
		return r
	}
	expect("without an index", stopNone+" "+stopNone, "There is no index of this project here", "unknown whether a test runs it")

	if s := printed(t, func() { report().print() }); strings.Count(s, "NOTHING") != 1 || !strings.Contains(s, "NOTHING yet, as no stop has a story that holds: ") {
		t.Error("what no story reaches isn't said once:", s)
	}
	has(t, printed(t, func() { pathRecord([]string{file}) }), "1 notes and steps added from s/books.json", "has no story yet", "then write the story to s/cancels.json")
	r := expect("the second has no story", stopReady+" "+stopUntold, "1 stop has no story to read here", "Of 8 tests it isn't known what they run now")
	if x := r.Stops[0]; x.Fns != 4 || x.New != 4 || strings.Join(x.NewPkgs, " ") != "ferry/deck ferry/fare ferry/office" || len(x.Say) != 1 || !strings.Contains(x.Say[0], "files or variables that its test read") {
		t.Errorf("%+v", x)
	}
	if r.print() {
		t.Error("all is well, although a story is missing")
	}

	// A story that was put into the recording by annotate is saved before a new recording takes its place.
	cancels := `{"story":[{"title":"Half","text":"Half comes back.","show":[{"call":6,"from":7,"to":7}]}]}`
	ix := r.ix
	rec := must1(ix.recording(r.Stops[1].recording))
	put1(dir, "n.json", cancels)
	annotate([]string{"-t", rec, filepath.Join(dir, "n.json")})
	indexCommand([]string{"-dir", dir})
	has(t, printed(t, func() { pathRecord([]string{"-all", file}) }), "its story is now in s/cancels.json, too")
	r = expect("both told", stopReady+" "+stopReady)
	if !r.print() || len(r.Faults) > 0 {
		t.Error("it isn't good:", jsonText(r))
	}
	parts := map[string]string{}
	for _, p := range r.Parts {
		parts[p.Pkg] = fmt.Sprint(p.Told, p.Ran, p.Fns, " ", p.Why)
	}
	for k, want := range map[string]string{"ferry/office": "1 1 2 ", "ferry/fare": "1 3 4 ", "ferry/deck": "0 2 2 ", "ferry/board": "0 0 1 no test runs it", "ferry/signal": "0 0 1 tests run 1 of them, most ./signal TestHorn"} {
		if parts[k] != want {
			t.Errorf("%s: %q, want %q", k, parts[k], want)
		}
	}

	// The page, and that of a stop.
	out := t.TempDir()
	pathView([]string{"-no-open", "-o", out, file})
	first := string(must1(os.ReadFile(filepath.Join(out, "index.html"))))
	stop := string(must1(os.ReadFile(filepath.Join(out, "stop-2.html"))))
	if !strings.Contains(first, `"href":"stop-1.html"`) || !strings.Contains(first, "<title>The office") || !strings.Contains(stop, `"at":1,"home":"index.html"`) || !strings.Contains(dataIn(t, stop), "Half comes back") {
		t.Error("the pages aren't those of the path")
	}
	_, data, _ := strings.Cut(first, `id="path">`)
	data, _, _ = strings.Cut(data, "</script>")
	has(t, pageOf(t, json.RawMessage(data), nil, "path"), `One booking [ready] -> stop-1.html, 4 calls of 4 functions
A cancellation [ready] -> stop-2.html, `, `, 4 of them for the first time
ferry/board: no test runs it
ferry/deck: 2 ran, none shown
ferry/fare: 1 shown, 3 more ran
ferry/office: 1 shown, 1 more ran
`, `read 0 of 2, next One booking
read 1 of 2, next A cancellation
read 2 of 2, next none
read 1 of 2, next One booking
read 2 of 2, next none
`)

	// In serve the list has it first, and each story knows its way back.
	s, _, get := shelfOf(t)
	s.here, s.places = dir, []string{dir}
	l := s.list()
	if len(l.Cards) != 1 || l.Cards[0].Kind != "path" || l.Cards[0].Steps != 2 || l.Cards[0].Bad != "" {
		t.Fatalf("%+v", l.Cards)
	}
	id := l.Cards[0].ID
	code, page := get(id + "/")
	href := regexp.MustCompile(`"href":"\.\./([0-9a-f]+/)\?path=` + id + `"`).FindStringSubmatch(page)
	if code != 200 || href == nil {
		t.Fatal(code, "no way to a story")
	}
	if code, page = get(href[1] + "?path=" + id); code != 200 || !strings.Contains(page, `"at":0,"home":"../`+id+`/"`) || !strings.Contains(page, `id="chat">{`) {
		t.Error(code, "the story has no way back, or no chat")
	}
	if _, page = get(href[1]); !strings.Contains(page, `id="path">null`) {
		t.Error("a recording that was opened on its own is in a path")
	}
	// The project is one entry of the start page. From its map there is a way to the path and to each function, and from there one back.
	if len(l.Projects) != 1 || l.Cards[0].In != l.Projects[0].ID {
		t.Fatalf("the path isn't at its project: %+v", l)
	}
	at := mapPrefix + l.Projects[0].ID + "/"
	if _, page := get(id + "/"); !strings.Contains(page, `"map":"../`+at+`"`) {
		t.Error("the path has no way to the map")
	}
	if code, page := get(at); code != 200 || !strings.Contains(page, `"project":"`+l.Projects[0].ID+`"`) {
		t.Error("the map:", code)
	}
	if code, page := get("behaviour/" + l.Projects[0].ID + "/?fn=" + url.QueryEscape("fare/a.go|Quote")); code != 200 || !strings.Contains(page, `"map":"../../`+at+`"`) {
		t.Error("the function has no way to the map:", code)
	}
	a := must1(openIndex(dir)).atlas("")
	a.addPaths(pathsOf(dir), nil)
	if len(a.Pages) != 1 || a.Pages[0].Title != "The office" || a.Pages[0].Say != "2 stops" || a.Pages[0].Href != "" || a.Pages[0].Do != "codetrace path view "+file || !slices.ContainsFunc(a.Fns, func(f atlasFn) bool { return f.Key == "fare/a.go|Quote" }) {
		t.Errorf("%+v", a.Pages)
	}
	has(t, printed(t, a.print), "  The office (2 stops): codetrace path view ")
	// So does what a branch of it changes. One that says that it's of another project stays in the list.
	walk, js := changesFileOf(t)
	put1(dir, "docs/other.json", string(js))
	c := openChanges(walk)
	c.Root, c.Date = dir, "2026-01-02 03:04"
	put1(dir, "docs/changes.json", string(must1(c.pack())))
	in := map[string]card{}
	for _, c := range s.list().Cards {
		in[c.Name] = c
	}
	own, other := in["docs/changes.json"], in["docs/other.json"]
	if own.Kind != "changes" || own.In != l.Projects[0].ID || other.Kind != "changes" || other.In != "" {
		t.Errorf("%+v\n%+v", own, other)
	}
	if code, page := get(own.ID + "/"); code != 200 || !strings.Contains(page, `"map":{"href":"../`+at+`"`) {
		t.Error("the changes have no way to the map:", code)
	}
	if _, page := get(other.ID + "/"); strings.Contains(page, `"map":{`) {
		t.Error("the changes of another project lead to this map")
	}
	a = must1(openIndex(dir)).atlas("")
	a.addChanges(changesOf(dir), nil)
	if len(a.Pages) != 1 || a.Pages[0].Kind != "changes" || !strings.HasPrefix(a.Pages[0].Say, "1 changed function, 1 seen to behave differently. 2026-01-02 03:04. It wasn't made here") || !strings.Contains(a.Pages[0].About, "Before: main, aaaaaaaaaa") {
		t.Errorf("%+v", a.Pages)
	}
	must(os.Remove(filepath.Join(dir, "docs/changes.json")))
	must(os.Remove(filepath.Join(dir, "docs/other.json")))
	if code, page = get(id + "/?" + url.Values{"path": {id}}.Encode()); code != 404 || !strings.Contains(page, "isn't in it any more") {
		t.Error(code)
	}

	// What changes: another story, code that ran, code that didn't, the test, a type.
	put1(dir, "docs/s/books.json", strings.Replace(books("1800"), "It costs", "The price is", 1))
	if r := expect("another story", stopReady+" "+stopReady, "the recording has another story than s/books.json"); r.print() {
		t.Error("nobody has to do anything")
	}
	put1(dir, "docs/s/books.json", books("1800"))
	for _, x := range []struct{ file, was, is, want, say string }{
		{"fare/a.go", "return n / 2", "return n / 3", stopReady + " " + stopStale, "fare.half has changed"},
		{"office/a_test.go", "office().Book(4); n", "office().Book(4 ); n", stopReady + " " + stopReady, ""},
		{"office/a_test.go", "n != 1800", "n < 1800", stopStale + " " + stopReady, "the test itself has changed"},
		{"office/a_test.go", "9000} }", "9001} }", stopStale + " " + stopStale, "a helper of the tests"},
		{"deck/a.go", "Deck) Back(", "Deck) Return(", stopStale + " " + stopStale, "Deck.Back is gone"},
		{"office/a_test.go", "TestCancels", "TestCancel", stopReady + " " + stopLost, "exactly one test"},
	} {
		put1(dir, x.file, strings.Replace(ferryFiles[x.file], x.was, x.is, 1))
		expect(x.is, x.want, x.say)
		put1(dir, x.file, ferryFiles[x.file])
	}

	// The recording itself isn't believed, either.
	r = report()
	rec = must1(r.ix.recording(r.Stops[0].recording))
	b := string(must1(os.ReadFile(rec)))
	put1(filepath.Dir(rec), filepath.Base(rec), strings.Replace(b, `"value":"1800"`, `"value":"1900"`, 1))
	if x := expect("a story that was changed by hand", stopWrong+" "+stopReady, "price was 1800, not 1900"); x.Stops[0].told() {
		t.Error("it can be read")
	}
}
