package more

import (
	"fmt"
	"iter"
	"runtime"
	"unsafe"
)

func one(n int) int { return n }
func boom() int     { panic("boom") }
func rec()          { recover() }

type loud struct{}

func (loud) String() string { panic("loud") }

// record: -run ^TestMore$
// scenario: caught
func down(n int) int { // want: calls=4
	if n == 0 {
		panic("deep") // want: left
	}
	one(n)
	n = down(n-1) + 1 // want: left
	return n          // want: no
}
func early(n int) (s int) { // want: calls=1; returns=1
	defer rec()
	defer func() { boom() }()
	if n > 0 {
		s = 1
		return s // want: yes
	}
	one(1)   // want: no
	return 5 // want: no
}
func earlyLoud(n int) (s int) { // want: throws
	defer func() { boom() }()
	if n > 0 {
		return one(7) // want: yes
	}
	one(1)   // want: no
	return 5 // want: no
}
func earlyLoop(n int) (s int) { // want: throws
	for range 1 { // here Go runs what is deferred at the closing brace, and says so
		defer func() { boom() }()
	}
	if n > 0 {
		return one(8) // want: yes
	}
	one(1)   // want: no
	return 5 // want: no
}
func twice() (s int) { // want: throws
	defer func() { boom() }()
	defer rec()
	one(1)   // want: yes
	boom()   // want: left
	one(2)   // want: no
	return 5 // want: no
}
func own(yield func(int) bool) {
	for i := range 3 {
		if !yield(i) {
			return
		}
	}
}
func overOwn() (n int) {
	defer rec()
	for v := range own {
		n = v // want: yes
		if v == 1 {
			boom()
			n = 9 // want: no
		}
	}
	return 7 // want: no
}
func args() (n int) {
	defer rec()
	n = fail(
		one(1), // want: yes
		one(2), // want: yes
	)
	n = 9  // want: no
	return // want: no
}
func fail(a, b int) int { panic(a + b) }
func mixed(a []int) (n int) {
	defer rec()
	n = len(fmt.Sprint(loud{})) + // want: yes
		one(1) + // want: yes
		a[7] + // want: yes
		one(2)
	n = 9 // want: no
	return
}
func oneline(a []int) (n int) { defer rec(); one(1); n = a[4]; n = one(3); return } // want: calls=1
func looped(a []int) (n int) {
	for i := range 3 {
		defer rec()
		n = i // want: yes
		if i == 2 {
			n = a[i] // want: yes
			n = 7    // want: no
		}
	}
	return 9 // want: no
}
func labeled(a []int) (n int) {
again:
	defer rec()
	if n++; n < 2 {
		goto again
	}
	n = a[n] // want: yes
	return 9 // want: no
}
func exitInDefer() (n int) {
	done := make(chan int)
	go func() {
		defer close(done)
		defer func() { runtime.Goexit() }()
		one(1) // want: yes
		boom() // want: yes
		one(2) // want: no
	}()
	<-done
	return // want: yes
}
func multiHead(n int) (s int) {
	for _, x := range []int{
		one(1), // want: yes
		n,      // want: yes
	} {
		s += x // want: yes
	}
	return // want: yes
}

func all() {
	func() { defer rec(); down(3) }()
	early(1)
	func() { defer rec(); earlyLoud(1) }()
	func() { defer rec(); earlyLoop(1) }()
	func() { defer rec(); twice() }()
	overOwn()
	args()
	mixed(nil)
	oneline(nil)
	looped(nil)
	labeled(nil)
	exitInDefer()
	multiHead(2)
	overWalk()
	pulled()
	torn(half())
	func() { defer rec(); tornBoom(half()) }()
	whole()
}

// scenario: values
// A string as another goroutine can leave it halfway: a length, and no text yet.
func half() string              { return *(*string)(unsafe.Pointer(&[2]uintptr{0, 5})) } // want: calls=2; returns=‹unreadable›
func torn(s string) (n int)     { return len(s) }                                        // want: calls=1; s=‹unreadable›; returns=5
func tornBoom(s string) (n int) { boom(); return 1 }                                     // want: calls=1; s=‹unreadable›; throws
func whole() int                { return one(3) }                                        // want: calls=1; under=all; returns=3

// scenario: recursion
func walk(k int) iter.Seq[int] { // want: calls=5
	return func(yield func(int) bool) {
		if k == 0 {
			return
		}
		for v := range walk(k - 1) { // want: rounds=1,0,0,0,0
			got(k, v)      // want: makes=got
			if !yield(v) { // want: yes
				return
			}
		}
		yield(k)
	}
}
func got(k, v int) {} // want: calls=1; k=2; v=1
func overWalk() (n int) {
	for v := range walk(2) { // want: rounds=2
		n += v // want: n=1; n=3; each
	}
	return n
}
func pulled() (n int) { // want: returns=1
	next, stop := iter.Pull(walk(1))
	defer stop()
	for {
		v, ok := next()
		if !ok {
			break // want: yes
		}
		n += v
	}
	return n // want: yes
}
