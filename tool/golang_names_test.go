package main

import (
	"slices"
	"testing"
)

// Code can give a name of Go itself another meaning, for all of a package or only in a function, and it can have the names that the
// recorder would put in. It is recorded all the same.
func TestGoNames(t *testing.T) {
	if apart(t) {
		return
	}
	dir := madeProject(t, map[string]string{
		"go.mod": "module names\n\ngo 1.25\n",
		"names.go": `package names

type box struct{ n int }

func Local(b *box) (int, error) {
	const word, any = "a", "b"
	done, err := made(), error(none{})
	true, false, nil, len, cap, append, panic, recover, string, bool, make, new, print := 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13
	b.n = true + false + nil + len + cap + append + panic + recover + string + bool + make + new + print
	zz_, zzf := 5, "f"
	defer func() { zz_++ }()
	for i := range 2 {
		if zzf += word + any; i == 1 {
			b.n++
		}
	}
	go func() { done <- b.n + zz_ }()
	go send(done, zz_)
	return <-done + <-done, err
}

type none struct{}

func (none) Error() string { return "none" }

func made() chan int { return make(chan int) }

func send(c chan int, n int) { c <- n }
`,
		"all/all.go": `package all

import "sync"

type (
	any    struct{}
	error  int
	string int
	bool   int
	zzo1   int
)

const (
	true  = 1
	false = "no"
)

var nil, len, panic, recover = 1, 2, 3, 4

func zz_(x any) (zzf error) { zzf = 3; return zzf }

func Whole(a any, s string) (error, bool) {
	defer func() { len++ }()
	var wait sync.WaitGroup
	wait.Go(func() {})
	done := make(chan struct{})
	go func() { close(done) }()
	<-done
	wait.Wait()
	n := zz_(a)
	return n + error(true), bool(nil + len + panic + recover)
}
`,
		"names_test.go": `package names

import (
	"testing"

	"names/all"
)

func TestNames(t *testing.T) {
	b := &box{}
	if n, err := Local(b); n != 102 || err == nil || b.n != 92 {
		t.Error(n, err, b)
	}
	if n, m := all.Whole(struct{}{}, 2); n != 4 || m != 10 {
		t.Error(n, m)
	}
}
`,
	})
	tr := recorded(t, "-dir", dir, "-run", "TestNames")
	if tr.Check.Blocks == 0 || len(tr.Check.Mismatches)+len(tr.Check.Notes) > 0 {
		t.Errorf("%+v", tr.Check)
	}
	var got []string
	for i, n := range tr.Nodes {
		if !tr.Fns[n.Fn].Lit {
			got = append(got, tr.name(i)+" "+listed(n.Out))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"all.Whole 4, 10", "all.zz_ 3", "names.Local 102, names.none{}", "names.made chan int", "names.send "}) {
		t.Errorf("%q", got)
	}
}
