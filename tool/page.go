package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// What the viewer gets: the recording, and what codetrace makes of it, which the page only shows.
// That is worked out whenever a page is written and is in no file, so a file can't bring its own.

type pageData struct {
	Values []string   `json:"values"`
	Codes  []pageCode `json:"codes"`
	Runs   []pageRun  `json:"runs"`
	Review *Review    `json:"review,omitempty"`
	Of     [][2]int   `json:"of,omitempty"` // the runs before and after of each finding or test, or -1

	Changes *Changes `json:"changes,omitempty"`
}
type pageCode struct {
	code
	Loops  []pageLoop         `json:"loops"`          // one for a line
	Names  []string           `json:"names"`          // of the functions, as notes have them
	Shuts  []bool             `json:"shuts"`          // whether their last line only closes them
	Asks   map[string][][]int `json:"asks"`           // for each line the segments that tell whether it ran, and -2 less one without which it didn't, if it can run without theirs
	Levels map[string][]int   `json:"levels"`         // how deep each line is indented
	Disk   map[string]string  `json:"disk,omitempty"` // files that are changed or gone, if this machine has the others
}
type pageLoop struct {
	Loop
	Shuts bool `json:"shuts,omitempty"` // its last line only closes it
}
type pageRun struct {
	wireTrace
	Same   []int       `json:"same"`  // calls that took the path of an earlier one
	Hides  []int       `json:"hides"` // functions that the notes hide
	Said   verdict     `json:"said"`
	Origin *pageOrigin `json:"origin"`
}

// verdict is what an independent tool says of the recording, and what it can't say.
type verdict struct {
	Is    string   `json:"is"` // good, part, none, vary (differs, for a likely reason) or bad
	Short string   `json:"short"`
	Name  string   `json:"name"`
	Tip   string   `json:"tip"`
	List  []string `json:"list"`
	More  []string `json:"more"`
}

func dataOf(data any, edit *Editing) *pageData {
	d, p := &pageData{Values: []string{}, Codes: []pageCode{}, Runs: []pageRun{}}, &pool{}
	add := func(t *Trace) int {
		w := p.share(t)
		w.Flow = nil // the page only gets what follows from it
		for i := range w.Nodes {
			w.Nodes[i].Stops = nil
			for _, q := range slices.Sorted(maps.Keys(t.Nodes[i].left)) {
				for _, x := range t.Nodes[i].left[q] {
					w.Nodes[i].Stops = append(w.Nodes[i].Stops, stop{x.q, x.line, x.to})
				}
			}
		}
		x := pageRun{wireTrace: w, Same: []int{}, Hides: []int{}, Said: t.Check.said(), Origin: t.pageOrigin(p)}
		kids, _ := t.callTree()
		first := map[int]bool{}
		for i, path := range t.paths(kids) {
			if first[path] {
				x.Same = append(x.Same, i)
			}
			first[path] = true
		}
		for i, f := range t.Fns {
			if t.hides(t.fname(f)) {
				x.Hides = append(x.Hides, i)
			}
		}
		if len(p.Codes) > len(d.Codes) {
			d.Codes = append(d.Codes, t.pageCode(edit))
		}
		d.Runs = append(d.Runs, x)
		return len(d.Runs) - 1
	}
	switch x := data.(type) {
	case *Trace:
		add(x)
	case *Review:
		r := *x
		r.Findings = slices.Clone(x.Findings)
		for i, f := range r.Findings {
			c, of := *f, [2]int{-1, -1}
			for k, ts := range [][]*Trace{f.Proof.Before, f.Proof.After} {
				if len(ts) > 0 {
					t := *ts[0]
					t.Title, t.Notes.Summary, t.Notes.List, t.Notes.Story = f.Title, nil, nil, f.Story
					if len(f.Hide) > 0 {
						t.Notes.Hide = f.Hide
					}
					of[k] = add(&t)
				}
			}
			c.Proof.Before, c.Proof.After = nil, nil
			r.Findings[i], d.Of = &c, append(d.Of, of)
		}
		d.Review = &r
	case *Changes:
		for i, test := range x.Tests {
			of := [2]int{-1, -1}
			for side, t := range []*Trace{x.before[i], x.after[i]} {
				if t != nil {
					u := *t
					u.Title = test.ID
					of[side] = add(&u)
				}
			}
			d.Of = append(d.Of, of)
		}
		d.Changes = x
	default:
		return nil
	}
	d.Values = p.Values
	return d
}

func (t *Trace) pageCode(edit *Editing) pageCode {
	c := pageCode{code: code{t.Files, t.Refs, t.Defs, t.Fns, t.Segs, nil}, Loops: []pageLoop{}, Asks: map[string][][]int{}, Levels: map[string][]int{}}
	for name, src := range t.Files {
		l := t.lines(name)
		levels, level := make([]int, len(l.raw)), levels(l.raw)
		for i, s := range l.raw {
			levels[i] = level(s)
		}
		c.Asks[name], c.Levels[name] = l.asks, levels
		if edit != nil {
			if c.Disk == nil {
				c.Disk = map[string]string{}
			}
			if m := edit.Files[name]; m == "" {
				c.Disk[name] = "gone"
			} else if m != fileMark([]byte(src)) {
				c.Disk[name] = "changed"
			}
		}
	}
	for _, f := range t.Fns {
		raw := t.lines(f.File).raw
		c.Names, c.Shuts = append(c.Names, t.fname(f)), append(c.Shuts, f.End <= len(raw) && t.closes(f.File, raw[f.End-1]))
	}
	for k, l := range t.Loops {
		if raw := t.lines(t.Fns[l.Fn].File).raw; t.loopAt(l.Fn, l.Line) == k && l.End <= len(raw) {
			c.Loops = append(c.Loops, pageLoop{l, t.closes(t.Fns[l.Fn].File, raw[l.End-1])})
		}
	}
	return c
}

func (c Check) said() verdict {
	short := func(s []string) []string {
		if len(s) > 5 {
			return append(s[:5:5], "…")
		}
		return append([]string{}, s...)
	}
	names := func(s []string) string { return strings.Join(short(s), "; ") }
	v := verdict{Is: "good", List: []string{}, More: append([]string{}, c.gaps("It", names)...)}
	if !c.checked() {
		v.Is, v.Short, v.Name, v.Tip = "none", "Not checked", "Recording not checked", "No independent tool counted what ran, so nothing vouches for the recording."
		return v
	}
	if len(v.More) > 0 {
		v.Is = "part"
	}
	by, one, many, differs := strings.Replace(c.Tool, "'s ", "'s own ", 1), "block", "blocks", "agree with "+c.Tool+" on whether they ran"
	same := func(match string) string { return "ran or didn't run as " + c.Tool + " says. " + c.often() }
	if c.Counts {
		one, many, differs = "count", "counts", "match "+by+" counts"
		same = func(match string) string { return match + " " + by + " counts" }
	}
	if n := len(c.Mismatches); n > 0 {
		v.Is, v.List = "bad", short(c.Mismatches)
		v.Short = count(n, one+" differs", many+" differ")
		v.Name = fmt.Sprintf("%d of %d %s differ from %s", n, c.Blocks, many, c.Tool)
		why := []string{}
		for _, x := range c.Causes {
			why = append(why, fmt.Sprintf("%d %s", x.N, x.Why))
		}
		v.Tip = fmt.Sprintf("%d of %d code blocks don't %s", n, c.Blocks, differs)
		if len(why) > 0 {
			v.Tip += ": " + strings.Join(why, "; ")
		}
		v.Tip += "."
		if c.explained() {
			v.Is, v.Name = "vary", fmt.Sprintf("%d of %d %s vary between the two runs", n, c.Blocks, many)
			v.Tip = strings.Join(why, "; ") + ". That is a likely reason, not a proven one."
		}
		return v
	}
	done := "agrees with " + c.Tool
	switch {
	case c.Unchecked > 0:
		v.Short = "Partly checked"
		done += ", which knows only part of it"
	case c.Open > 0:
		v.Short = fmt.Sprintf("%d still open", c.Open)
		done += ", " + v.Short
	case c.Counts:
		v.Short, done = "Complete", "is complete"
	default:
		v.Short = "Checked"
	}
	v.Name, v.List = "Recording "+done, short(c.Outside)
	v.Tip = fmt.Sprintf("All %d code blocks %s.", c.Blocks, same("match"))
	if n := len(c.Outside); n > 0 {
		v.Name = "Recording of this call " + done
		v.Tip = fmt.Sprintf("Every code block this call reached %s. %d elsewhere don't:", same("matches"), n)
	}
	return v
}

// packed is what the page unpacks itself: a browser reads it faster than all of the JSON.
func packed(data any, edit *Editing) (s string, err error) {
	defer func() { // a file can name functions and lines that it doesn't have
		if x := recover(); x != nil {
			s, err = "", fmt.Errorf("the recording is damaged: %v", x)
		}
	}()
	d := dataOf(data, edit)
	if d == nil {
		return "null", nil
	}
	b := &bytes.Buffer{}
	e := base64.NewEncoder(base64.StdEncoding, b)
	z, err := gzip.NewWriterLevel(e, gzip.BestSpeed)
	if err != nil {
		return "", err
	}
	if err := json.NewEncoder(z).Encode(d); err != nil {
		return "", err
	}
	if err := errors.Join(z.Close(), e.Close()); err != nil {
		return "", err
	}
	return b.String(), nil
}
