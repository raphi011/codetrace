package main

import (
	"maps"
	"slices"
	"testing"
)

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

// Lines that seem to name a function, and goroutines that seem to be for a job.
func TestTallyGoNames(t *testing.T) {
	if apart(t) {
		return
	}
	dir := tree(t, map[string]string{
		"go.mod":      "module shop\n\ngo 1.25\n\nrequire example.com/loop v0.0.0\n\nreplace example.com/loop => ./loop\n",
		"loop/go.mod": "module example.com/loop\n\ngo 1.25\n",
		"loop/loop.go": `package loop

type Job interface{ Run() }

// Loop runs what has a Run.
type Loop struct{ jobs chan Job }

func New() *Loop             { return &Loop{make(chan Job, 10)} }
func (l *Loop) Submit(j Job) { l.jobs <- j }
func (l *Loop) Run() {
	for j := range l.jobs {
		j.Run()
	}
}
`,
		"shop.go": `package shop

import (
	"time"

	"example.com/loop"
)

type Store struct {
	n    int
	jobs chan func()
	done chan bool
}

func New() *Store { return &Store{jobs: make(chan func(), 10), done: make(chan bool, 10)} }

func (s *Store) Mark()  { s.n++ }
func (s *Store) Plain() {}
func (s *Store) run() {
	s.Mark()
	s.done <- true
}
func (s *Store) Send() { s.jobs <- s.run }

func (s *Store) Shadowed() {
	for run := range s.jobs {
		run()
	}
}
func (s *Store) Told() {
	for f := range s.jobs {
		f() // such as s.run()
	}
}
func (s *Store) Beside() {
	for f := range s.jobs {
		if s.n > 100 { s.run() } else { f() }
	}
}

type mail struct{ s *Store }

func (m *mail) Run() { m.s.run() }

func (s *Store) Post(l *loop.Loop)  { l.Submit(&mail{s}) }
func (s *Store) Start(l *loop.Loop) { go l.Run() }

type hooks struct{ Mark func() }

func (h *hooks) Set(s *Store) { h.Mark = s.Mark }
func (h *hooks) Fire()        { h.Mark() }

func (s *Store) Own() {
	defer s.Plain()
	s.run()
	func() { s.Plain() }()
}

func (s *Store) Make() *time.Timer { return time.AfterFunc(time.Hour, s.run) }
func (s *Store) Arm(t *time.Timer) { t.Reset(time.Millisecond) }
`,
		"shop_test.go": `package shop

import (
	"os"
	"testing"

	"example.com/loop"
)

var early = make(chan func(), 10)

func TestMain(m *testing.M) {
	go func() {
		for run := range early {
			run()
		}
	}()
	os.Exit(m.Run())
}

func TestShadowed(t *testing.T) { s := New(); s.Send(); close(s.jobs); s.Shadowed() }
func TestTold(t *testing.T)     { s := New(); s.Send(); close(s.jobs); s.Told() }
func TestBeside(t *testing.T)   { s := New(); s.Send(); close(s.jobs); s.Beside() }
func TestPost(t *testing.T)     { s, l := New(), loop.New(); s.Post(l); s.Start(l); <-s.done }
func TestHooks(t *testing.T)    { s, h := New(), &hooks{}; h.Set(s); h.Fire() }
func TestTimer(t *testing.T)    { s := New(); s.Arm(s.Make()); <-s.done }
func TestGiven(t *testing.T)    { s := New(); s.Send(); f := <-s.jobs; go f(); <-s.done }
func TestVariable(t *testing.T) { s := New(); s.Send(); run := <-s.jobs; run() }
func TestComment(t *testing.T) {
	s := New()
	s.Send()
	f := <-s.jobs
	go func() { f() /* s.run() */ }()
	<-s.done
}
func drain(s *Store) {
	close(s.jobs)
	for run := range s.jobs {
		run()
	}
}
func TestDrain(t *testing.T) { s := New(); s.Send(); drain(s) }
func TestEarly(t *testing.T) { s := New(); early <- s.run; s.Plain(); <-s.done }

func TestOwn(t *testing.T) {
	s := New()
	s.Plain()
	s.Own()
	s.Plain()
	go func() {
		defer func() {
			s.Mark()
			s.done <- true
		}()
		s.Plain()
	}()
	f := func() {
		s.Mark()
		s.done <- true
	}
	go f()
	go s.run()
	for range 4 {
		<-s.done
	}
}
`})
	given := map[string]string{"shop.New": "0?", "shop.Store.Send": "0?", "shop.Store.run": "1"}
	by := func(name string) map[string]string { // a call of that did it
		m := maps.Clone(given)
		m[name] = "1"
		return m
	}
	for test, truth := range map[string]map[string]string{
		"TestShadowed": by("shop.Store.Shadowed"),
		"TestTold":     by("shop.Store.Told"),
		"TestBeside":   by("shop.Store.Beside"),
		"TestPost":     {"shop.New": "0?", "shop.Store.Post": "1?", "shop.Store.Start": "1?", "shop.mail.Run": "1", "shop.Store.run": "1"},
		"TestHooks":    {"shop.New": "0?", "shop.hooks.Set": "0?", "shop.hooks.Fire": "1"},
		"TestTimer":    {"shop.New": "0?", "shop.Store.Make": "1?", "shop.Store.Arm": "1?", "shop.Store.run": "1"},
		"TestGiven":    given,
		"TestVariable": given,
		"TestComment":  given,
		"TestDrain":    given,
		"TestEarly":    {"shop.New": "0?", "shop.Store.Plain": "0?", "shop.Store.run": "1"},
		"TestOwn":      {"shop.New": "0", "shop.Store.Plain": "0", "shop.Store.Own": "1", "shop.Store.Own.func1": "0", "shop.Store.run": "1"},
	} {
		tr := recorded(t, "-dir", dir, "-run", test+"$")
		everyNumber(t, tr, "shop.Store.Mark", truth)
		// Who gave the work away has no zero.
		for _, giver := range []string{"shop.Store.Send", "shop.Store.Post", "shop.hooks.Set", "shop.Store.Arm"} {
			if i := slices.IndexFunc(tr.Nodes, func(n Node) bool { return tr.fname(tr.Fns[n.Fn]) == giver }); i >= 0 {
				if tr.prove(&Ev{Call: i, Check: "calls", Fn: "shop.Store.Mark", Value: "0"}) == nil {
					t.Errorf("%s: 0 passes for %s", test, giver)
				}
			}
		}
	}
}
