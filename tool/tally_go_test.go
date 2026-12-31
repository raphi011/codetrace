package main

import "testing"

// Work that Go's recorder can't follow from where it was given to who runs it. Each number that isn't true has to be refused.
func TestTallyGoDoubts(t *testing.T) {
	if apart(t) {
		return
	}
	dir := tree(t, map[string]string{
		"go.mod":      "module shop\n\ngo 1.25\n\nrequire example.com/loop v0.0.0\n\nreplace example.com/loop => ./loop\n",
		"loop/go.mod": "module example.com/loop\n\ngo 1.25\n",
		"loop/loop.go": `package loop

// Loop runs what it gets, one after the other.
type Loop struct{ jobs chan func() }

func New() *Loop            { return &Loop{make(chan func(), 10)} }
func (l *Loop) Post(f func()) { l.jobs <- f }
func (l *Loop) Close()        { close(l.jobs) }
func (l *Loop) Run() {
	for f := range l.jobs {
		f()
	}
}
`,
		"shop.go": `package shop

import (
	"time"

	"example.com/loop"
)

type Link interface{ TestConnection(func()) }
type Clock interface{ AfterFunc(time.Duration, func()) }
type Cleaner interface{ Cleanup(func()) }

type Store struct {
	jobs chan func()
	link Link
}

func (s *Store) Mark()  {}
func (s *Store) Plain() {}

func Open(c Cleaner) *Store {
	s := &Store{jobs: make(chan func(), 10)}
	c.Cleanup(func() { s.Mark() })
	return s
}

func (s *Store) Later(c Clock) { c.AfterFunc(time.Second, func() { s.Mark() }) }

func (s *Store) Give()      { s.jobs <- s.Mark }
func (s *Store) GiveInner() { s.jobs <- func() { s.Mark() } }
func (s *Store) Work() {
	for f := range s.jobs {
		f()
	}
}

func (s *Store) Check()                 { s.link.TestConnection(s.Mark) }
func (s *Store) Post(l *loop.Loop)      { l.Post(s.Mark) }
func (s *Store) PostInner(l *loop.Loop) { l.Post(func() { s.Mark() }) }

func (s *Store) Deep(done chan bool) {
	for i := range 1003 {
		s.help(i, done)
	}
}
func (s *Store) help(i int, done chan bool) {
	if i > 1000 {
		s.timer(done)
	}
}
func (s *Store) timer(done chan bool) {
	time.AfterFunc(20*time.Millisecond, func() { s.Mark(); done <- true })
}
`,
		"shop_test.go": `package shop

import (
	"testing"
	"time"

	"example.com/loop"
)

type fakeClock struct{ fs []func() }

func (f *fakeClock) AfterFunc(_ time.Duration, g func()) { f.fs = append(f.fs, g) }
func (f *fakeClock) Advance() {
	for _, g := range f.fs {
		g()
	}
}

type fakeLink struct{ done chan bool }

func (f *fakeLink) TestConnection(g func()) { go f.run(g); <-f.done }
func (f *fakeLink) run(g func())            { g(); f.done <- true }

func TestCleanup(t *testing.T) { Open(t).Plain() }

func TestClock(t *testing.T) {
	s, c := &Store{}, &fakeClock{}
	s.Later(c)
	c.Advance()
}

func TestQueue(t *testing.T) {
	s := &Store{jobs: make(chan func(), 10)}
	s.Give()
	s.GiveInner()
	close(s.jobs)
	s.Work()
}

func TestLink(t *testing.T) {
	s := &Store{link: &fakeLink{make(chan bool)}}
	s.Check()
}

func TestLoop(t *testing.T) {
	s, l, done := &Store{}, loop.New(), make(chan bool)
	go func() { l.Run(); done <- true }()
	s.Post(l)
	l.Close()
	<-done
}

func TestLoopHere(t *testing.T) {
	s, l := &Store{}, loop.New()
	s.PostInner(l)
	l.Close()
	l.Run()
}

func TestDeep(t *testing.T) {
	s, done := &Store{}, make(chan bool, 3)
	s.Deep(done)
	s.timer(done)
	for range 3 {
		<-done
	}
}

func TestPlain(t *testing.T) {
	s := &Store{}
	s.Plain()
	s.Mark()
	s.Plain()
	done := make(chan bool)
	go func() { s.Mark(); done <- true }()
	<-done
	s.Plain()
}
`})
	for _, x := range []struct {
		test  string
		truth map[string]string
	}{
		{"TestCleanup", map[string]string{"shop.Open": "1?", "shop.Store.Plain": "0?", "shop.Open.func1": "1"}},
		{"TestClock", map[string]string{"shop.Store.Later": "1?", "shop.Store.Later.func1": "1"}},
		{"TestQueue", map[string]string{"shop.Store.Give": "1?", "shop.Store.GiveInner": "1?", "shop.Store.GiveInner.func1": "1", "shop.Store.Work": "2"}},
		{"TestLink", map[string]string{"shop.Store.Check": "1?"}},
		{"TestLoop", map[string]string{"shop.Store.Post": "1?"}},
		{"TestLoopHere", map[string]string{"shop.Store.PostInner": "1?", "shop.Store.PostInner.func1": "1"}},
		{"TestPlain", map[string]string{"shop.Store.Plain": "0"}},
	} {
		everyNumber(t, recorded(t, "-dir", dir, "-run", x.test+"$"), "shop.Store.Mark", x.truth)
	}
	// The calls that started two of the timers are only counted.
	tr := recorded(t, "-dir", dir, "-run", "TestDeep$")
	for name, n := range map[string]string{"shop.Store.Deep": "2", "shop.Store.help": "0"} {
		for _, k := range []text{"0", "1", "2", "3"} {
			if err := tr.prove(&Ev{Call: call(t, tr, name), Check: "calls", Fn: "shop.Store.Mark", Value: k}); err == nil && string(k) != n {
				t.Errorf("%s: %s passes, and it made %s", name, k, n)
			}
		}
	}
}
