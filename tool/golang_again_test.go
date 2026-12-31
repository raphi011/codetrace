package main

import (
	"slices"
	"strings"
	"testing"
)

// The recorder reads what was assigned once more. That must not end the test, call anything or show another place.
func TestReadAgain(t *testing.T) {
	if apart(t) {
		return
	}
	dir := tree(t, map[string]string{"go.mod": "module again\n\ngo 1.25\n", "again.go": `package again

type Node struct {
	V    int
	Next *Node
	Me   *Node
	In   Inner
}

type Inner struct{ N int }

type Scan struct {
	Cur *Node
	Fix *Node
}

func Reverse(c *Node) (prev *Node) {
	for c != nil {
		prev, c, c.Next = c, c.Next, prev
	}
	return prev
}

func Self(n *Node) {
	n.Me = n
	n.Me.Me = nil
}

func (s *Scan) step() int { v := s.Cur.V; s.Cur = s.Cur.Next; return v }

func (s *Scan) Last() int {
	c := s.Cur
	s.Cur.V = s.step() + 1
	s.Fix.V = s.step2()
	return c.V
}

func (s *Scan) step2() int { return 7 }

func Closure() int {
	p := &Node{V: 1}
	old := p
	next := func() int { p = &Node{}; return 2 }
	p.V = next()
	return old.V
}

func Whole(b Node) int {
	b.In.N, b = 5, Node{}
	return b.In.N
}

func Star(p *Node) int {
	q := &p
	p.V, *q = 3, nil
	return 0
}

func Channel(s *Scan) {
	c, d := make(chan int), make(chan bool)
	n := s.Cur
	go func() { s.Cur = nil; c <- 1; d <- true }()
	n.V = <-c
	<-d
}

func Init(s *Scan) int {
	if s.Fix.V = 4; s.drop() {
		return 1
	}
	return 0
}

func (s *Scan) drop() bool { s.Fix = nil; return true }

func Plain(n *Node) {
	n.Next.V = 6
	n.Next.In.N++
	n.V, n.Next.V = n.Next.V, n.V
}
`, "again_test.go": `package again

import "testing"

func Test(t *testing.T) {
	r := Reverse(&Node{V: 1, Next: &Node{V: 2}})
	Self(&Node{})
	(&Scan{Cur: &Node{V: 3, Next: &Node{}}, Fix: &Node{}}).Last()
	Closure()
	if r.V != 2 || r.Next.V != 1 || Whole(Node{}) != 0 {
		t.Fatal(r)
	}
	Star(&Node{})
	Channel(&Scan{Cur: &Node{}})
	Init(&Scan{Fix: &Node{}})
	Plain(&Node{V: 8, Next: &Node{}})
}
`})
	tr := recorded(t, "-dir", dir, "-run", "^Test$")
	if tr.Test != "passed" {
		t.Error(tr.Test)
	}
	got := func(name string) (all []string) {
		for _, v := range tr.Nodes[call(t, tr, "again."+name)].Vals {
			for k, n := range v.N {
				all = append(all, n+"="+tidy(v.V[k]))
			}
		}
		return
	}
	for name, no := range map[string]string{"Reverse": "c.Next=", "Self": "n.Me.Me=", "Scan.Last": "s.Cur.V=", "Closure": "p.V=", "Whole": "b.In.N=", "Star": "p.V="} {
		if l := got(name); slices.ContainsFunc(l, func(s string) bool { return strings.HasPrefix(s, no) }) {
			t.Errorf("%s shows what may be another place: %v", name, l)
		}
	}
	if l := strings.Join(got("Plain"), " "); l != "n.Next.V=6 n.Next.In.N=1 n.V=6 n.Next.V=8" {
		t.Error(l)
	}
	if l := strings.Join(got("Channel"), " "); !strings.HasSuffix(l, "n.V=1") {
		t.Error(l)
	}
	if l := got("Init"); len(l) != 1 || l[0] != "s.Fix.V=4" { // before the condition takes it away
		t.Error(l)
	}
	if l := got("Scan.Last"); len(l) != 1 { // Fix is changed elsewhere
		t.Error(l)
	}
}
