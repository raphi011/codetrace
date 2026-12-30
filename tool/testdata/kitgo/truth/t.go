package truth

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

func one(n int) int { return n }

type loud struct{}

func (loud) String() string { panic("loud") }

func boom() int { panic("boom") }

// record: -run ^TestA$
// scenario: caught
func ownIndex(a []int) (s string) {
	defer func() { recover() }()
	x := a[7]            // want: yes
	y := one(x)          // want: no
	return fmt.Sprint(y) // want: no
}

func ownNil(m map[string]int) (s string) {
	defer func() {
		if r := recover(); r != nil {
			s = "r" // want: yes
		}
	}()
	one(1)      // want: yes
	m["a"] = 1  // want: yes
	one(2)      // want: no
	return "no" // want: no
}

func libPanic() (s string) {
	defer func() { recover() }()
	one(1)                      // want: yes
	s = strings.Repeat("x", -1) // want: yes
	one(2)                      // want: no
	return s                    // want: no
}

func namedRec() { recover() }

func byNamed() (n int) {
	defer namedRec()
	n = 1           // want: yes
	n = 1 / (n - 1) // want: yes
	n = 3           // want: no
	return n        // want: no
}

func callsBoom() (n int) {
	defer namedRec()
	n = 1    // want: yes
	boom()   // want: yes
	n = 3    // want: no
	return n // want: no
}

// scenario: swallowed by a library
func multi() string {
	return strings.Join([]string{ // want: yes
		fmt.Sprint(loud{}), // want: yes
		fmt.Sprint(one(3)), // want: yes
		"x",                // want: yes
	}, ",")
}

func multi2() (n int) {
	n = len(fmt.Sprint(loud{})) + // want: yes
		one(1) + // want: yes
		one(2) // want: yes
	return
}

func lastPlain() {
	one(0)
	fmt.Sprint(loud{}) // want: yes
}

func thenAssign() (n int) {
	s := fmt.Sprint(loud{}) // want: yes
	n = len(s)              // want: yes
	n++                     // want: yes
	return                  // want: yes
}

func swallowThenPlain() (n int) {
	fmt.Sprint(loud{}) // want: yes
	n = 4              // want: yes
	var a [3]int       // want: yes
	a[0] = n           // want: yes
	return a[0]        // want: yes
}

func swallowInDefer() (n int) {
	defer func() {
		fmt.Sprint(loud{}) // want: yes
	}()
	n = 1    // want: yes
	n = 2    // want: yes
	return n // want: yes
}

func safely(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r) // want: yes
		}
	}()
	f()
	return nil
}

func callbacks() (n int) {
	err := safely(func() { // want: yes
		boom()
		n = 9 // want: no
	})
	n = 1 // want: yes
	if err != nil {
		n = 2 // want: yes
	}
	return n // want: yes
}

func sorted() (n int) {
	defer func() {
		recover()
		n++ // want: yes
	}()
	a := []int{3, 1, 2}
	sort.Slice(a, func(i, j int) bool { // want: yes
		if a[i] == 1 {
			boom()
			n = 50 // want: no
		}
		return a[i] < a[j]
	})
	n = 5    // want: no
	return n // want: no
}

func rangeFunc() (n int) {
	defer namedRec()
	for v := range slices.Values([]int{1, 2, 3}) { // want: rounds=2
		n = v // want: yes
		if v == 2 {
			boom()
			n = 40 // want: no
		}
		n += 1 // want: yes
	}
	n = 7    // want: no
	return n // want: no
}

func rounds() (n int) {
	for i := 0; i < 3; i++ { // want: rounds=3
		func() {
			defer namedRec()
			n = one(i) // want: yes
			boom()     // want: yes
			n = 60     // want: no
		}()
		n = i // want: yes
	}
	return n // want: yes
}

// panics in a deferred function, after a normal return
func deferPanics() (n int) {
	defer namedRec()
	defer func() {
		one(1) // want: yes
		boom() // want: yes
		one(2) // want: no
	}()
	n = 1    // want: yes
	return n // want: yes
}

// repanic
func repanic() (err error) {
	defer func() { err = errors.New("x"); recover() }()
	defer func() {
		r := recover() // want: yes
		one(5)         // want: yes
		panic(r)       // want: yes
	}()
	one(1) // want: yes
	boom() // want: yes
	one(2) // want: no
	return // want: no
}

func argPanics() (n int) {
	defer namedRec()
	n = one(1) + one( // want: yes
		boom(), // want: yes
	)
	n = 3    // want: no
	return n // want: no
}

func goexit() (n int) {
	done := make(chan int)
	go func() { // want: task
		defer close(done) // want: yes
		one(1)            // want: yes
		helper()          // want: yes
		n = 3             // want: no
	}()
	<-done   // want: yes
	return n // want: yes
}
func helper() {
	one(2)           // want: yes
	runtime.Goexit() // want: yes
	one(3)           // want: no
}

func typeAssert(x any) (n int) {
	defer namedRec()
	n = 1       // want: yes
	n = x.(int) // want: yes
	n = one(4)  // want: no
	return n    // want: no
}

func closedChan() (n int) {
	defer namedRec()
	c := make(chan int)
	close(c) // want: yes
	close(c) // want: yes
	n = 3    // want: no
	return n // want: no
}

// Go makes the calls of a statement in order, but looks at a[n] and n when it likes.
func partly(a []int, n int) (sum int) {
	defer namedRec()
	sum = one(1) + // want: yes
		a[n]*
			n - // want: unknown
		one(2) // want: yes
	return sum // want: no
}

func allA() {
	partly(nil, 3)
	ownIndex(nil)
	ownNil(nil)
	libPanic()
	byNamed()
	callsBoom()
	multi()
	multi2()
	lastPlain()
	thenAssign()
	swallowThenPlain()
	swallowInDefer()
	callbacks()
	sorted()
	rangeFunc()
	rounds()
	deferPanics()
	repanic()
	argPanics()
	goexit()
	typeAssert("s")
	closedChan()
}

// record: -run ^TestFatal$
// scenario: failed test
func fatal(t *testing.T) {
	t.Helper()
	one(1)       // want: yes
	t.Fatal("x") // want: yes
	one(2)       // want: no
}
func callsFatal(t *testing.T) { // want: test=failed
	defer one(7)
	fatal(t) // want: yes
	one(3)   // want: no
}

// record: -run ^TestExit$
// scenario: cleanup
func exits() {
	one(1)     // want: yes
	os.Exit(3) // want: unknown
	one(2)     // want: unknown
}
func callsExits() {
	one(1)  // want: yes
	exits() // want: yes
	one(3)  // want: no
}

// record: -run ^TestSlow$ -timeout 3s
// scenario: timeout
func sleeps() {
	one(1)                  // want: yes
	time.Sleep(time.Minute) // want: unknown
	one(2)                  // want: unknown
}
func callsSleeps() { // want: late
	one(1)   // want: yes
	sleeps() // want: yes
	one(3)   // want: no
}

// record: -run ^TestUncaught$
// scenario: thrown
func uncaught() {
	one(1) // want: yes
	var p *loudp
	one(p.x) // want: yes
	one(2)   // want: no
}

type loudp struct{ x int }

func callsUncaught() {
	uncaught() // want: yes
	one(3)     // want: no
}
