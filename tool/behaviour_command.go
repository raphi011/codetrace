package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// behaviourCommand prints what one function did in the recordings of the index, or in one recording with -t.
func behaviourCommand(args []string) {
	file, out := "", ""
	page, quiet, all := false, false, false
	k := telling{others: 3, show: true, told: map[string]bool{}}
	dir, names, _ := flags("behaviour FUNCTION", "what a function was given and what came of it, in all recordings of the index. The function is named as in Service.Create, or by its place, as in orders/orders.go:40", args, func(fl *flag.FlagSet) {
		fl.StringVar(&file, "t", "", "look only at this recording, without the index")
		fl.IntVar(&k.ways, "n", 10, "how many ways through the function to print")
		fl.BoolVar(&all, "all", false, "print all ways and all values")
		fl.BoolVar(&k.full, "full", false, "print long values whole")
		fl.BoolVar(&page, "view", false, "write it as a page, and open that")
		fl.StringVar(&out, "o", "", "with -view: page to write (default: in the folder of the index)")
		fl.BoolVar(&quiet, "no-open", false, "with -view: only write the page")
	})
	if len(names) != 1 {
		die("behaviour needs one function, such as codetrace behaviour Service.Create")
	}
	if all {
		k.ways, k.others = math.MaxInt, math.MaxInt
	}
	if k.ways < 0 {
		die("-n is a number of ways")
	}
	if file != "" {
		if page || out != "" {
			die("-view is for the index. codetrace view shows one recording")
		}
		t, _, _ := open("behaviour", []string{"-t", file}, nil)
		ix := lone(t)
		fns, err := ix.find(names[0])
		if err != nil {
			die("%s", strings.Replace(err.Error(), "the index has no function", "this recording has no call of a function", 1))
		}
		for i, fn := range fns {
			if i > 0 {
				fmt.Println()
			}
			ix.behaviour(fn, true, func(int) (*Trace, error) { return t, nil }, func(int) string { return file }).print(k)
		}
		return
	}
	ix, err := openIndex(dir)
	must(err)
	fns, err := ix.find(names[0])
	must(err)
	if page {
		if len(fns) > 1 {
			die("%s are %d functions. Name one of them by its place: %s", names[0], len(fns), ix.placesOf(fns))
		}
		ix.writeBehaviour(fns[0], out, quiet)
		return
	}
	for i, fn := range fns {
		if i > 0 {
			fmt.Println()
		}
		ix.observe(fn).print(k)
	}
}

func (ix *Index) placesOf(fns []int) string {
	var l []string
	for _, fn := range fns {
		l = append(l, fmt.Sprintf("%s:%d", ix.Fns[fn].File, ix.Fns[fn].Line))
	}
	return oneLine(listed(l))
}

// observe is what is known of a function from the recordings of the index.
func (ix *Index) observe(fn int) *Behaviour {
	return ix.behaviour(fn, false, ix.trace, func(i int) string { p, _ := ix.recording(i); return p })
}

// writeBehaviour writes the page of a function, and beside it those of its recordings, so that a call can be looked up.
func (ix *Index) writeBehaviour(fn int, out string, quiet bool) {
	home, err := indexHome(ix.Dir)
	must(err)
	if out != "" {
		must(mayWrite(out, ourPage, "-o"))
	}
	dir, err := ownFolder(home, "behaviour")
	must(err)
	b := ix.observe(fn)
	write := func(file, page string) error { return os.WriteFile(file, []byte(page), 0o600) }
	if out == "" {
		write = putPage
		out = filepath.Join(dir, fileName(b.Name)+"-"+sumOf([]byte(b.Key))[:8]+".html")
	}
	to, err := filepath.Abs(out)
	must(err)
	own := map[string]bool{}
	for i := range b.Recordings {
		r := &b.Recordings[i]
		t, _, _ := open("behaviour", []string{"-t", r.File}, nil)
		name := "recording-" + strings.TrimSuffix(filepath.Base(r.File), ".json") + ".html"
		p, err := pageFrom(viewer, t.Title, t, editing(here(), t))
		must(err)
		must(putPage(filepath.Join(dir, name), p))
		rel, err := filepath.Rel(filepath.Dir(to), filepath.Join(dir, name))
		must(err)
		own[name] = true
		r.Href = webPath(rel)
	}
	old, _ := filepath.Glob(filepath.Join(dir, "recording-*.html"))
	for _, p := range old { // of recordings that are gone
		if j := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "recording-"), ".html") + ".json"; !own[filepath.Base(p)] && !exists(filepath.Join(home, "recordings"), j) {
			if ownPage(p) {
				os.Remove(p)
			}
		}
	}
	p, err := behaviourPage(map[string]any{"fn": b, "lang": ix.Lang, "project": filepath.Base(ix.Dir)}, b.Name)
	must(err)
	must(write(to, p))
	fmt.Println("wrote", to)
	if !quiet && browse(to) != nil {
		fmt.Println("open it in your browser")
	}
}
