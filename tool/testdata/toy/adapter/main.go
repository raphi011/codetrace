// An adapter for a language that doesn't exist. It "runs" main of ../project by playing
// back what a runtime would log, and so holds each part of the contract that Go doesn't use.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type m = map[string]any

func main() {
	var r request
	if err := json.NewDecoder(os.Stdin).Decode(&r); err != nil {
		fail(err)
	}
	switch r.Step {
	case "describe":
		describe(r)
	case "plain", "record": // each is a run of the test. What the runs leave for finish goes into r.Work
		if r.Run != "main" {
			fail(fmt.Errorf("there is no test %s", r.Run))
		}
		if r.Step == "record" {
			record(r)
		}
		save(r.Out, "said.json", m{"test": "passed"})
	case "finish":
		program(r)
		if r.Check {
			coverage(r)
		}
	}
}

type request struct {
	Step, Dir, Run, Out, Work string
	Files                     []string
	Check                     bool
}

func describe(r request) {
	text := m{"open": "\"", "close": "\"", "escape": true, "holes": [][2]string{{"${", "}"}, {"$", ""}}}
	save(r.Out, "language.json", m{"id": "toy", "name": "Toy", "pkgSep": ".", "task": "fiber", "panicked": "threw", "nothing": []string{"nix"}, "syntax": m{
		"toy": m{"keywords": []string{"fn", "let", "for", "in", "try", "catch", "async", "await", "return", "throw"}, "line": []string{"#"},
			"strings": []m{text, {"open": "\"\"\"", "close": "\"\"\"", "lines": true}}},
		"tab": m{"keywords": []string{"async", "def", "return", "end"}, "line": []string{"--"}},
	}, "buildFiles": []string{"toy\\.build"}, "testFiles": []string{"app/.*_test\\.toy"}})
}

func program(r request) {
	files := map[string]string{}
	for _, f := range r.Files {
		b, err := os.ReadFile(filepath.Join(r.Dir, f))
		if err != nil {
			fail(err)
		}
		files[f] = string(b)
	}
	fn := func(name, pkg, file string, line, end, seg int, params ...string) m {
		return m{"name": name, "pkg": pkg, "file": file, "line": line, "body": line, "end": end, "seg": seg, "params": params, "results": []string{""}}
	}
	seg := func(fn int, a, b [2]int) m { return m{"fn": fn, "a": a, "b": b} }
	// Where values come from. All numbers are of type 0, and the list in main of type 1. The classes of their places start at 1.
	lit := func(s string, line, col int) m {
		return m{"k": "lit", "n": s, "at": [4]int{line, col, line, col + len(s)}}
	}
	read := func(v, line, col, n int) m { return m{"k": "var", "v": v, "at": [4]int{line, col, line, col + n}} }
	list := m{"k": "make", "t": 1, "at": [4]int{5, 14, 5, 20}, "ks": []string{"0", "1"}, "x": []m{lit("1", 5, 15), lit("2", 5, 18)}}
	flow := m{
		"types": []m{{"cell": 1}, {"k": "list", "cell": 2, "el": 0, "in": 3}},
		"vars":  []m{{"n": "n", "fn": 0}, {"n": "n", "fn": 1, "p": 1}, {"n": "raw", "fn": 1}, {"n": "n", "fn": 3, "p": 1}},
		"sites": []m{
			{"fn": 0, "seg": 0, "at": [4]int{5, 9, 5, 20}, "line": 5, "name": "n", "v": 0, "decl": true, "loop": 1,
				"from": m{"k": "elem", "at": [4]int{5, 14, 5, 20}, "x": []m{list, {"k": "round", "at": [4]int{5, 9, 5, 10}}}}},
			{"fn": 1, "seg": 5, "at": [4]int{16, 5, 16, 28}, "line": 16, "name": "raw", "v": 2, "decl": true, "from": m{"k": "call", "v": 1, "at": [4]int{16, 21, 16, 28}}},
		},
		"calls": []m{
			{"fn": 0, "seg": 1, "at": [4]int{6, 9, 6, 17}, "in": [2]int{6, 6}, "to": 1, "whose": "fetch", "x": []m{read(0, 6, 15, 1)}},
			{"fn": 1, "seg": 5, "at": [4]int{16, 21, 16, 28}, "in": [2]int{16, 16}, "to": 3, "whose": "read",
				"x": []m{read(1, 16, 26, 1), {"k": "none", "n": "the token isn't in the source", "at": [4]int{16, 21, 16, 28}}}},
		},
		"rets": []m{
			{"fn": 1, "seg": 5, "at": [4]int{17, 5, 17, 19}, "x": []m{{"k": "op", "at": [4]int{17, 12, 17, 19}, "x": []m{read(2, 17, 12, 3), lit("1", 17, 18)}}}},
			{"fn": 3, "seg": 7, "at": [4]int{2, 2, 2, 15}, "x": []m{{"k": "op", "at": [4]int{2, 9, 2, 15}, "x": []m{read(3, 2, 9, 1), lit("10", 2, 13)}}}},
		},
		"fns": []m{{"out": []int{0}}, {"args": 1, "pos": []int{0}, "in": []int{0}, "out": []int{0}}, {"args": 1, "pos": []int{0}, "in": []int{0}, "out": []int{0}},
			{"args": 2, "pos": []int{0, 1}, "in": []int{0, 0}, "out": []int{0}}},
	}
	save(r.Out, "program.json", m{
		"flow":   flow,
		"format": 2, "module": "toy", "command": "toy test main", "files": files,
		"fns": []m{fn("main", "toy.app", "app/main.toy", 2, 13, 0), fn("fetch", "toy.app", "app/main.toy", 15, 18, 5, "n"),
			fn("fail", "toy.app", "app/main.toy", 20, 23, 6, "why"), fn("read", "toy.lib", "lib/read.tab", 1, 3, 7, "n", "token")},
		"segs": []m{seg(0, [2]int{2, 12}, [2]int{13, 1}), seg(0, [2]int{6, 1}, [2]int{7, 1}), seg(0, [2]int{9, 1}, [2]int{10, 1}), seg(0, [2]int{10, 1}, [2]int{12, 1}),
			seg(0, [2]int{12, 1}, [2]int{13, 1}), seg(1, [2]int{15, 20}, [2]int{18, 1}), seg(2, [2]int{20, 15}, [2]int{23, 1}), seg(3, [2]int{1, 1}, [2]int{4, 1})},
		"loops": []m{{"fn": 0, "line": 5, "body": 5, "end": 7, "seg": 1}},
		"defs":  []m{{"kind": "func", "sig": "async def read(n, token)", "file": "lib/read.tab", "line": 1}, {"kind": "var", "sig": "let text", "file": "app/main.toy", "line": 3}},
		"refs":  m{"app/main.toy": [][4]int{{16, 21, 4, 0}, {11, 31, 4, 1}}},
	})
}

func record(r request) {
	f, err := os.Create(filepath.Join(r.Out, "events", "1.ndjson")) // a file for each process
	if err != nil {
		fail(err)
	}
	q, out := 0, json.NewEncoder(f)
	log := func(g int, k string, id int, more m) {
		q++
		e := m{"q": q, "g": g, "k": k, "id": id}
		for k, v := range more {
			e[k] = v
		}
		if err := out.Encode(e); err != nil {
			fail(err)
		}
	}
	const thrown = `"two\n    lines {not code}"`
	log(1, "e", 0, nil)
	log(1, "v", 3, m{"n": []string{"text"}, "in": []string{thrown}})
	for n := 1; n <= 2; n++ { // both tasks wait at once, and end on another thread
		in := fmt.Sprint(n)
		log(1, "b", 1, nil)
		log(1, "v", 5, m{"n": []string{"n"}, "in": []string{in}})
		log(1, "e", 1, m{"in": []string{in}, "cs": []string{"app/main.toy:6"}})
		log(1, "e", 3, m{"in": []string{in, `toy.Token{user: "ada", secret: "s,}3"}`}, "cs": []string{"app/main.toy:16", "app/main.toy:6"}})
		log(1, "s", 3, m{"tok": 10 + n})
		log(1, "s", 1, m{"tok": 20 + n, "cs": []string{"app/main.toy:16"}})
	}
	for n := 2; n >= 1; n-- {
		raw := fmt.Sprint(n * 10)
		log(2, "r", 3, m{"tok": 10 + n})
		log(2, "x", 3, m{"out": []string{raw}, "in": []string{fmt.Sprint(n)}})
		log(2, "r", 1, m{"tok": 20 + n})
		log(2, "v", 16, m{"n": []string{"raw"}, "in": []string{raw}})
		log(2, "x", 1, m{"out": []string{fmt.Sprint(n*10 + 1)}})
	}
	log(1, "b", 2, nil)
	log(1, "e", 2, m{"in": []string{thrown}, "cs": []string{"app/main.toy:9"}})
	log(1, "p", 2, m{"cs": []string{"app/main.toy:21"}, "out": []string{"error(" + thrown + ")"}})
	log(1, "j", 9, nil) // it left line 9, and goes on in the handler
	log(1, "b", 3, nil)
	log(1, "b", 4, nil)
	log(1, "x", 0, nil)
	if err := f.Close(); err != nil {
		fail(err)
	}
}

func coverage(r request) {
	var blocks []m
	for _, l := range []int{3, 5, 6, 9, 11, 16, 17, 21} {
		blocks = append(blocks, m{"file": "app/main.toy", "line": l, "hits": 1})
	}
	save(r.Out, "coverage.json", m{"tool": "toycov", "blocks": append(blocks, m{"file": "app/main.toy", "line": 22, "hits": 0}, m{"file": "lib/read.tab", "line": 2, "hits": 1})})
}

func save(dir, name string, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, name), b, 0o600)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
