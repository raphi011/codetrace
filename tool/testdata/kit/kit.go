// Package kit has what every adapter has to get right. codetrace adapter test compares a recording with the comments.
package kit

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// record: -run ^TestKit$ -redact ^(token|breakToken)$

func all() {
	early(1)
	branch(2)
	taken(3)
	skipped(1)
	lines(false, []int{1, 2})
	loop()
	nested()
	down(3)
	closures()
	caught()
	swallowed()
	cleanup(true)
	tasks()
	values(order{"A-1", []int{1, 2}}, nil)
	objects()
	guarded()
	origins([]int{6, 8})
	for i := range 1500 {
		tiny(i)
	}
}

// scenario: early return
func early(n int) string {
	if n > 0 {
		return "early" // want: yes
	}
	return "late" // want: no
}

// scenario: branches
func branch(n int) string { // want: calls=1; n=2; returns="two"
	switch {
	case n == 1:
		return "one" // want: no
	case n == 2:
		return "two" // want: yes
	}
	return "more" // want: no
}

func taken(n int) int { // want: calls=1; returns=2
	if n == 1 {
		return 1 // want: no
	} else if tail() == 1 { // want: yes; makes=tail
		return 2 // want: yes
	} else if m := tail(); m == 2 { // want: no
		return 3 // want: no
	}
	return 4 // want: no
}
func skipped(n int) int { // want: calls=1; returns=4
	if n == 1 {
		tail() // want: yes
	} else if tail() == 1 { // want: no
		tail() // want: no
	}
	return 4 // want: yes
}

type flag bool

func lines(no flag, a []int) bool { // want: calls=1; returns=true
	x := no &&
		a[0] == tail() // want: no
	y := bool(x) || a[0] == 2 ||
		a[1] == 2 // want: yes
	if !y &&
		tail() == 1 { // want: no
		return false // want: no
	}
	return y // want: yes
}

// scenario: loop rounds
func loop() (sum int) { // want: returns=1
	for i := 0; i < 9; i++ { // want: rounds=4
		if i == 0 { // want: each
			continue
		}
		if i == 3 {
			break // want: yes
		}
		if sum == 0 {
			sum += i // want: yes
		}
	}
	for i := 0; i < len(
		"abc"); i++ { // want: each
		sum += 0
	}
	return sum // want: yes
}

// scenario: nested loops
func nested() (n int) {
	for i := range 3 { // want: rounds=3
		for range i { // want: rounds=3
			n++ // want: n=3
		}
	}
	return n
}

// scenario: recursion
func down(n int) int { // want: calls=4; returns=0; returns=3
	if n == 0 {
		return 0 // want: yes
	}
	return down(n-1) + 1 // want: yes; makes=down
}

// scenario: closures
func closures() int { // want: calls=1; returns=5
	base := 1                // want: base=1
	add := func(x int) int { // want: calls=2; under=closures; x=2; returns=3
		return x + base // want: yes
	}
	return add(1) + add(2) // want: makes=closures.func1
}

// scenario: thrown
func thrown() int { // want: throws
	broken()      // want: left
	return tail() // want: no
}
func broken() { // want: throws; under=thrown
	if tail() == 1 {
		panic("broken") // want: left
	}
	tail() // want: no
}
func tail() int { return 1 }

// scenario: caught
func caught() (how string) { // want: returns="caught"
	defer func() {
		if recover() != nil {
			how = "caught" // want: yes
		}
	}()
	thrown()
	return "not" // want: no
}

// scenario: swallowed by a library
func swallowed() string {
	s := fmt.Sprint(loud{}) // want: yes
	s += "."                // want: yes
	return s                // want: yes
}

type loud struct{}

func (loud) String() string { // want: throws; under=swallowed
	panic("loud") // want: left
}

// scenario: cleanup
func cleanup(fail bool) (n int) {
	defer func() { // want: calls=1
		recover()
		n++ // want: yes
	}()
	if fail {
		thrown() // want: yes
	}
	return n // want: no
}

// scenario: tasks
func tasks() {
	var wg sync.WaitGroup
	wg.Add(2)
	for i := range 2 {
		go func() { // want: task; calls=2; under=tasks
			defer wg.Done()
			part(i) // want: yes
		}()
	}
	wg.Wait() // want: yes
}
func part(n int) int { return n * 2 } // want: calls=2; under=tasks.func1; returns=2

// scenario: origins
func origins(given []int) int {
	same, three := 7, 3                           // 7 is what others are, too, which proves nothing
	kept := three + 4                             // want: comes=kept: 3, 4
	got := less(kept+1, same)                     // want: comes=got: 3, 4, 1, 7
	last, all := kept, strings.Count("abab", "a") // want: comes=last: 3, 4; comes=all: outside
	if got > 100 {
		last = 11
	}
	for range 2 {
		same = last // want: comes=same: 3, 4; comes=same: 12
		last = 12   // want: comes=last: 12
	}
	return same + all + given[0]
}
func less(from, by int) int { // want: comes=from: 3, 4, 1; comes=by: 7
	return from - by
}

// without: async, loop in an expression: Go has no functions that suspend, and a loop is a statement

type order struct {
	ID   string
	Rows []int
}

// scenario: values
func values(o order, none *order) map[string]int { // want: o={ID: "A-1", Rows: [1, 2]}; none=nil; returns=map{"rows": 2}
	rows := len(o.Rows) // want: rows=2
	text := "a \"b\"\n" // want: text="a \"b\"\n"
	ok := text != o.ID  // want: ok=true
	if ok && none == nil {
		return map[string]int{"rows": rows}
	}
	return nil
}

// scenario: objects
type parcel struct{ State string }

func objects() {
	a, b := &parcel{"new"}, &parcel{"new"}
	alias(a, a)
	apart(a, b)
	a.State = "sent"            // want: sets=State="sent"
	fmt.Sscan("lost", &a.State) // a library sets it
	apart(a, b)
}
func alias(p, q *parcel) {} // want: same=p,q
func apart(p, q *parcel) {} // want: other=p,q; between=State="lost"

// scenario: redaction
func token() string { // want: returns=‹redacted›
	return strings.ToUpper("kit") + "-SECRET" // want: secret=KIT-+SECRET
}
func breakToken() { // want: throws
	inner()
}
func inner()   { panic(strings.ToUpper("kit") + "-SECRET") }
func through() { breakToken() } // want: throws
func guarded() (n int) {
	defer func() {
		if r := recover(); r != nil { // want: r=‹redacted›
			n = 1 // want: yes
		}
	}()
	t := token() // want: t=‹redacted›
	if len(t) > 0 {
		through()
	}
	return 0
}

// scenario: call limits
func tiny(n int) int { return n + 1 } // want: calls=1500; recorded=1000

// record: -run ^TestKitSlow$ -timeout 3s

// scenario: timeout
func slow() { // want: late; calls=1
	stuck() // want: yes
	part(1) // want: no
}
func stuck() {
	part(1) // want: yes
	time.Sleep(time.Minute)
	part(2) // want: unknown
}

// record: -run ^TestKitExit$

// scenario: process exit
func exits() {
	for i := range 1500 {
		counts(i)
	}
	leave()
	counts(0) // want: no
}
func counts(n int) int { return n } // want: calls=1500; recorded=1000
func leave()           { os.Exit(3) }
func deep(n int) int { // want: calls=1501; recorded=1000
	if n > 0 {
		return deep(n - 1)
	}
	return 0
}

// record: -run ^TestKitNames$ -redact \Wtoken|\bpin\b|^key$|\dcode

// scenario: names to redact
func names() int {
	m := map[string]int{"étoken": 1, "épin": 2, "KEY": 3, "3code": 4, "key\n": 5, "٣code": 6} // want: m=map{"3code": ‹redacted›, "KEY": ‹redacted›, "key\n": 5, "épin": ‹redacted›, "étoken": ‹redacted›, "٣code": 6}
	return len(m)
}

// record: -run ^TestKitFails$

// scenario: failed test
func failing() int { return 1 } // want: test=failed; returns=1

// record: -run ^TestKitSpeed$

// scenario: speed
func busy() (sum int) { // want: fast; returns=4754000
	for n := range 2000 {
		sum += row(n)
	}
	return sum
}
func row(n int) (sum int) { // want: calls=2000; recorded=1000
	rounds := 2
	if n >= 1000 {
		rounds = 98
	}
	for i := range rounds {
		sum += step(i)
	}
	return sum
}
func step(n int) int { return n } // want: calls=100000; recorded=1000
