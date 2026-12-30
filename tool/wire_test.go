package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// before4 is a trace as it was written until version 3, with each value where it was.
func before4(t *Trace) []byte {
	c := *t
	c.Version = 3
	b, err := json.Marshal((*plainTrace)(&c))
	must(err)
	return b
}

// A file has each value once, and gives back what was recorded. One from before opens too, and is
// a new one once it was saved.
func TestWire(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	b, err := json.Marshal(tr)
	must(err)
	long := ""
	for _, n := range tr.Nodes {
		for _, v := range n.In {
			if len(v) > len(long) {
				long = v
			}
		}
	}
	j, _ := json.Marshal(long)
	if n := bytes.Count(b, j); n != 1 {
		t.Errorf("%s is in there %d times", j, n)
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "old.json")
	for what, b := range map[string][]byte{"new": b, "old": before4(tr)} {
		must(os.WriteFile(f, b, 0o600))
		got, _, _ := open("test", []string{"-t", f}, nil)
		if !reflect.DeepEqual(got, tr) {
			t.Errorf("the %s file has something else", what)
		}
		got.save(f)
		if again, _, _ := open("test", []string{"-t", f}, nil); !reflect.DeepEqual(again, tr) {
			t.Errorf("the %s file changed when it was saved", what)
		}
	}
	for what, x := range map[string]string{
		"a value that isn't there": `{"version":4,"nodes":[{"up":-1,"in":[1]}],"values":["a"]}`,
		"a value below zero":       `{"version":4,"nodes":[{"up":-1,"vals":[{"n":["a"],"v":[-1]}]}],"values":["a"]}`,
		"code from elsewhere":      `{"version":4,"nodes":[{"up":-1}],"code":0}`,
		"a version that lies":      `{"version":3,"nodes":[{"up":-1,"in":[0]}],"values":["a"]}`,
	} {
		if err := json.Unmarshal([]byte(x), &Trace{}); err == nil {
			t.Errorf("%s was read", what)
		}
	}
}

// A file can't tell the page what to make of it: a page has only what codetrace works out itself.
func TestForgedDerived(t *testing.T) {
	tr := recorded(t, "-dir", "testdata/flow", "-run", "TestPay", "-focus", "flow.Bank.Pay")
	b, err := json.Marshal(tr)
	must(err)
	forged := &Trace{}
	must(json.Unmarshal(append(b[:len(b)-1], `,"said":{"is":"good","name":"FORGED"},"same":[1],"hides":[0],"names":["FORGED"],"asks":{},"levels":{},"disk":{"flow.go":"FORGED"}}`...), forged))
	want, err := json.Marshal(dataOf(tr, nil))
	must(err)
	got, err := json.Marshal(dataOf(forged, nil))
	must(err)
	if !bytes.Equal(got, want) {
		t.Error("the page believes what the file says of itself")
	}
	r := &Review{Review: reviewVersion, Findings: []*Finding{{Proof: Proof{Says: "FORGED"}}}}
	if s := r.page("x").Findings[0].Proof.Says; strings.Contains(s, "FORGED") {
		t.Error("the page believes how often a finding held")
	}
}

// A recording that doesn't fit together is refused, not a crash. Of two loops at a line, all take the outer one.
func TestPageData(t *testing.T) {
	for _, x := range []*Trace{
		{Fns: []Fn{{Name: "f"}}, Nodes: []Node{{Up: 7}}},
		{Fns: []Fn{{Name: "f"}}, Segs: []Seg{{Fn: 3}}, Files: map[string]string{"a": "x"}},
		{Fns: []Fn{{Name: "f", File: "a"}}, Files: map[string]string{"a": "x"}, Loops: []Loop{{Line: -5, End: 0}}},
	} {
		if _, err := pageFrom(viewer, "x", x, nil); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Errorf("a page of %+v: %v", x, err)
		}
	}
	tr := &Trace{Fns: []Fn{{Name: "f", File: "a", Line: 1, End: 3}}, Files: map[string]string{"a": "for for {\n\tx\n}"}, Loops: []Loop{{Line: 1, Body: 1, End: 3, Seg: 1}, {Line: 1, Body: 1, End: 3, Seg: 2}}}
	if l := dataOf(tr, nil).Codes[0].Loops; len(l) != 1 || l[0].Seg != 1 || !l[0].Shuts || tr.loopAt(0, 1) != 0 {
		t.Errorf("the loops of the page: %+v", l)
	}
}

// A review from version 2 still opens, and what this machine ran stays known as that.
func TestOldReview(t *testing.T) {
	if apart(t) {
		return
	}
	f, r := reviewed(t)
	old := *r
	old.Review, old.Findings = 2, nil
	for _, x := range r.Findings {
		c := *x
		p := &c.Proof
		b := &bytes.Buffer{}
		z := gzip.NewWriter(b)
		var w struct{ Before, After []json.RawMessage }
		for _, t := range p.Before {
			w.Before = append(w.Before, before4(t))
		}
		for _, t := range p.After {
			w.After = append(w.After, before4(t))
		}
		must(json.NewEncoder(z).Encode(w))
		must(z.Close())
		p.Before, p.After, p.Packed, p.Here = nil, nil, b.Bytes(), false
		must(keepRan(c.mark(2, r.Root)))
		old.Findings = append(old.Findings, &c)
	}
	b, err := json.Marshal(old)
	must(err)
	must(os.WriteFile(f, b, 0o600))
	for _, how := range []string{"as it was", "saved again"} {
		got := openReview(f)
		for i, x := range got.Findings {
			if !x.Proof.Here || !reflect.DeepEqual(x.Proof.Before, r.Findings[i].Proof.Before) || !reflect.DeepEqual(x.Proof.After, r.Findings[i].Proof.After) {
				t.Errorf("%s, %s: run here %v, or its recordings changed", how, x.ID, x.Proof.Here)
			}
		}
		got.save(f)
	}
}
