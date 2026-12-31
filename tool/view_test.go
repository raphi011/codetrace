package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The page that is embedded was built from the source next to it.
func TestDist(t *testing.T) {
	files := []string{"index.html", "package.json", "pnpm-lock.yaml", "svelte.config.js", "vite.config.ts"}
	src := os.DirFS("viewer")
	must(fs.WalkDir(src, "src", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	}))
	slices.Sort(files) // as in vite.config.ts
	h := sha256.New()
	for _, p := range files {
		b, err := fs.ReadFile(src, p)
		must(err)
		fmt.Fprintf(h, "%s\n%s", p, b)
	}
	if !strings.Contains(viewer, fmt.Sprintf(`<meta name="source" content="%x">`, h.Sum(nil))) {
		t.Error("viewer/dist is older than viewer/src: run go generate, or pnpm build in viewer")
	}
}

// The licences beside the page are those of what is in it: the build collects them, and names their hash.
func TestNotices(t *testing.T) {
	b, err := os.ReadFile("viewer/dist/THIRD-PARTY-NOTICES.txt")
	must(err)
	if !strings.Contains(viewer, fmt.Sprintf(`<meta name="notices" content="%x">`, sha256.Sum256(b))) {
		t.Error("THIRD-PARTY-NOTICES.txt isn't from the build of the page: run pnpm build in viewer")
	}
	// The page brings them along.
	_, in, _ := strings.Cut(viewer, `id="notices">`)
	in, _, _ = strings.Cut(in, "<")
	z, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(in)))
	if err != nil {
		t.Fatal("the page has no licences:", err)
	}
	if s, err := io.ReadAll(z); err != nil || string(s) != string(b) {
		t.Error("the page has other licences:", err)
	}
	has(t, string(b), "\nsvelte ", "\nbits-ui ", "\nvirtua ", "\n@lucide/svelte ", "\ntailwindcss ", "\nIBM Plex ", "SIL OPEN FONT LICENSE Version 1.1")
}

var bundle struct {
	sync.Once
	dir, err string
}

// The tests make repositories: with the user's own git settings, each commit could ask for a key to sign with.
func TestMain(m *testing.M) {
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	var lost []string
	taken = func(tr *Trace) {
		if s := loses(tr); s != "" {
			lost = append(lost, s)
		}
	}
	code := m.Run()
	if lost != nil {
		fmt.Println("a recording says something else once it was saved:\n" + strings.Join(few(lost), "\n"))
		code = 1
	}
	if ownDir != "" {
		os.RemoveAll(ownDir)
	}
	if ownDir != "" {
		os.RemoveAll(ownDir)
	}
	os.Exit(code)
}

// page is what the viewer shows of a trace, as text. It runs the viewer's own logic, without a browser.
func page(t *testing.T, tr *Trace, args ...string) string {
	t.Helper()
	return pageOf(t, tr, nil, args...)
}

// pageOf does the same with a review too, and with what this machine has of the files.
func pageOf(t *testing.T, data any, edit *Editing, args ...string) string {
	t.Helper()
	if d := dataOf(data, edit); d != nil {
		data = d
	}
	b, err := json.Marshal(data)
	must(err)
	f := filepath.Join(t.TempDir(), "page.json")
	must(os.WriteFile(f, b, 0o600))
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	if !exists("viewer/node_modules/vite/bin", "vite.js") {
		t.Skip("run pnpm install in viewer to test the page")
	}
	bundle.Do(func() {
		if bundle.dir, err = shared("page", func(dir string) error {
			cmd := exec.Command(node, "node_modules/vite/bin/vite.js", "build", "--config", "test/vite.config.ts", "--outDir", dir)
			cmd.Dir = "viewer"
			if b, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%v\n%s", err, b)
			}
			return nil
		}); err != nil {
			bundle.err = err.Error()
		}
	})
	if bundle.err != "" {
		t.Fatal(bundle.err)
	}
	cmd := exec.Command(node, append([]string{filepath.Join(bundle.dir, "page.mjs"), f}, args...)...)
	var warnings strings.Builder
	cmd.Stderr = &warnings
	b, err = cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s%s", err, b, warnings.String())
	}
	return string(b)
}

// dataIn is the JSON that a page has packed.
func dataIn(t *testing.T, page string) string {
	t.Helper()
	_, s, _ := strings.Cut(page, `id="trace">`)
	s, _, _ = strings.Cut(s, "<")
	z, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(s)))
	if err != nil {
		t.Fatal("the page holds no recording: ", err)
	}
	b, err := io.ReadAll(z)
	must(err)
	return string(b)
}

// Calls that were given and gave the same are one line in the list of a function's calls. Others never look the same.
func TestCalled(t *testing.T) {
	has(t, pageOf(t, json.RawMessage("[]"), nil, "calls"), `
== same
1,3: id = 01a2c5c9…9617 → true | id = 01a2c5c9-5130-74c9-8dab-bf79b4579617 → true
2: id = 01a2c5c9…9617 → false | id = 01a2c5c9-5130-74c9-8dab-bf79b4579617 → false
== ends alike
1: id = 01a2c5c9-5130-74c9-8dab-bf79b4579617
2: id = 01a2c5c9…0000 | id = 01a2c5c9-5130-74c9-8dab-bf79b4570000
3: id = 01a2c5c9…00009617 | id = 01a2c5c9-5130-74c9-8dab-bf7900009617
4: id = 01a2c5c9-5131-74c9-8dab-bf79b4579617
== cut alike
1: id = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx1"
2: id = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx2"
== tidied alike
1: a.X{N: 1} | id = {N: 1}
2: a.Y{N: 1} | id = {N: 1}
== failed
1,3: id = 1 → failed: "no"
2: id = 1
== of a.A: 0,2. Called 2 times in this trace.
== of a.B: 1. Called 6 times in this trace, 5 only counted.
== named a.Shop.Pay.func1, Shop.Pay.func1, Pay.func1
== named a.pay.func2, pay.func2, pay.func2
== named a.Shop.Pay, Shop.Pay, Pay
== colours id[t-mut] = []01a2c5c9…9617[]
`[1:])
}

// Every click has its address, back and forward lead through them, and an address that says nothing
// about this trace is the first page.
func TestPlaces(t *testing.T) {
	if apart(t) {
		return
	}
	tr := recorded(t, "-dir", "../shop", "-run", "TestCreateOrder", "-pkg", "./api")
	tr.Notes.Story = []Step{{Title: "A", Text: "a", Show: []Show{{Call: 4, From: tr.Fns[tr.Nodes[4].Fn].Line, To: tr.Fns[tr.Nodes[4].Fn].Line}}}, {Title: "B", Text: "b", Show: []Show{{Call: 7, From: tr.Fns[tr.Nodes[7].Fn].Line, To: tr.Fns[tr.Nodes[7].Fn].Line}}}}
	tr.Files["stock/stock.go"] += "\n"
	tr.Files["zz/gone.go"] = "package zz\n"
	m, _ := desk("darwin", "nvim", "zed")
	e := editing(m, tr)
	b, err := json.Marshal(e)
	must(err)
	has(t, pageOf(t, tr, e, "places", string(b)), `
start: #at=story.1 of 1, story 4 0
step: #at=story.2 of 2, story 7 0
read: #at=read.2.27 of 3, read 2 0
to story: #at=story.2 of 3, story 7 0
scrolled up: #at=story.2 of 3, story 4 0
scrolled down: #at=story.2 of 3, story 7 0
forward: #at=read.2.27 of 3, read 2 0
panel: #at=read.2.27&panel=file.5.3 of 4, read 2 1
definition: #at=read.2.27&panel=file.5.3_def.0 of 5, read 2 2
closed: #at=read.2.27 of 5, read 2 0
forward twice: #at=read.2.27&panel=file.5.3_def.0 of 5, read 2 2
back: #at=read.2.27 of 5, read 2 0
value: #at=read.2.27&panel=value.1.0.0 of 4, read 2 1
function: #at=read.2.27&panel=file.0.20 of 4, read 2 1
back from it: #at=read.2.27 of 4, read 2 0
five steps: #at=read.7 of 4, read 7 0
a later one: #at=read.8 of 5, read 8 0
back over both: #at=read.2.27 of 5, read 2 0
what has no address: #at=read.2.27 of 5, read 2 1
#at=read.3.ret&panel=hiding&t: #at=read.3.ret&panel=hiding of 4, read 3 1
#at=read.3&panel=calls&t: #at=read.3&panel=calls of 5, read 3 1
#at=read.3&t=other: #at=story.1 of 6, story 4 0
#at=read.999999&t: #at=story.1 of 7, story 4 0
#at=story.77&t: #at=story.1 of 8, story 4 0
#at=calls.4&panel=def.99999_file.0.999999_value.0.0.99_file.0.2&t: #at=calls.4&panel=file.0.2 of 9, calls 4 1
#%E0%A4: #at=story.1 of 10, story 4 0
#__proto__=1&at=constructor.1&t: #at=story.1 of 11, story 4 0
sidebar: values
values again: collapsed
code of the call: code 26
code again: collapsed
code of another call: code 16
collapsed: collapsed
what was opened: code 16 3
calls: calls calls
calls of another: calls calls
picked in the tree: calls calls
hidden: hiding hiding
values: values
one value: values name
closed: collapsed
in the story: code 16 3
`[1:], `
link vscode://file/r%20x/a%20b/%C3%A9%25%3F%23.go:2:2
windows vscode://file/C%3A/r/a.go:1:1
command x +2:1 '/r x/it'\''s $(x).go'
func (s *Store) Reserve(sku string, qty int) error { is at 17
files api/api.go same, notify/notify.go same, orders/orders.go same, payment/payment.go same, pricing/pricing.go same, stock/stock.go changed, zz/gone.go gone. First zed, last nvim
`[1:])
}
