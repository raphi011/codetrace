package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const shelfGo = `package shelf

import (
	"errors"
	"sync"
)

type (
	Yes  bool
	Item struct {
		n    int
		next *Item
	}
	Shelf struct {
		mu   sync.Mutex
		tags map[int]int
		kind int
		what any
	}
)

var ErrFull = errors.New("full")

func (i *Item) more() Yes { return i.n < 3 }

func (i *Item) spoil(n int) bool {
	i.n = n
	return true
}

func (i *Item) swap() bool {
	i.next = &Item{n: 70}
	return true
}

func Named(i *Item) (r int) {
	for i.n = 0; i.more(); i.n++ {
		r++
	}
	if i.n = 1; i.more() {
		r += 10
	}
	switch i.n = 2; i.more() {
	case true:
		r += 100
	}
	for n := 0; Yes(func() bool { n++; return n < 5 }()); n++ {
		r += 1000
	}
	return
}

func Any[T ~bool](i *Item, ask func(int) T) (r int) {
	for i.n = 0; ask(i.n); i.n++ {
		r++
	}
	if i.n = 1; ask(i.n) {
		r += 10
	}
	switch i.n = 2; ask(i.n) {
	case true:
		r += 100
	}
	for n := 0; T(func() bool { n++; return n < 5 }()); n++ {
		r += 1000
	}
	return
}

func Order(i *Item) int {
	if i.n = 3; i.spoil(98) {
	}
	for i.n = 5; i.spoil(99); i.n++ {
		break
	}
	x := give(i.n) + give(1)
	i.n = 6; x += give(i.n)
	return x
}

func give(n int) int { return n }

func Same(i *Item) int {
	for i.n = 0; i.n < 9; i.n++ { i.n += 2; if i.n == 5 { break } }
	return i.n
}

func SameVar() int {
	n := 0
	for n = 0; n < 9; n++ { n += 2; if n == 5 { break } }
	return n
}

func Later(i *Item) int {
	for i.n = 0; i.n < 9; i.n++ { if i.n == 3 { i.n += 2 }
		i.n = i.n * 2
	}
	return i.n
}

func try(n int) error {
	if n > 1 {
		return ErrFull
	}
	return nil
}

func Errs() (r int) {
	if err := try(1); errors.Is(err, ErrFull) {
		r++
	} else if err == nil {
		r += 10
	}
	if err := try(2); err == nil {
		r++
	} else if errors.Is(err, ErrFull) {
		r += 100
	}
	var err error
	for err = try(3); errors.Is(err, ErrFull); err = try(0) {
		r += 1000
	}
	return
}

func Swapped(i *Item) int {
	if i.next = (&Item{n: 60}); i.swap() {
		return i.next.n
	}
	return 0
}

var (
	shelf = &Shelf{kind: 1, what: 2, tags: map[int]int{}}
	both  = []*Shelf{shelf, shelf}
)

func If(k int) {
	if s := shelf; s.mu.TryLock() {
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	}
}

func Else(k int) {
	if s := shelf; k < 0 {
	} else if s.mu.TryLock() {
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	} else if k < 0 {
	}
}

func Switch(k int) {
	switch s := shelf; s.mu.TryLock() {
	case true:
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	case false:
	}
}

func Case(k int) {
	switch s := shelf; {
	case s.mu.TryLock():
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	default:
	}
}

func For(k int) {
	var s *Shelf
	for s = shelf; s.mu.TryLock(); s = shelf {
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
		if k++; k%2 == 0 {
			break
		}
	}
	for ; !s.mu.TryLock(); s = shelf {
	}
	s.tags[k%50]++
	s.mu.Unlock()
}

func After(k int) {
	var s *Shelf
	if s = shelf; s == nil {
		return
	}
	s.mu.Lock()
	s.tags[k%50]++
	delete(s.tags, k%7)
	s.mu.Unlock()
}

func Kind(k int) {
	switch s := shelf; s.kind {
	case 1:
		s.mu.Lock()
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	}
	switch s := shelf; s.what.(type) {
	case int:
		s.mu.Lock()
		s.tags[k%50]++
		delete(s.tags, k%7)
		s.mu.Unlock()
	}
}

func Step(k int) {
	var s *Shelf
	for j := 0; j < 2; j, s = j+1, both[j] {
		if s != nil {
			s.mu.Lock()
			s.tags[k%50]++
			delete(s.tags, k%7)
			s.mu.Unlock()
		}
	}
}

type Reel struct{ at int }

func (r *Reel) next() bool {
	r.at += 10
	return r.at < 40
}

func Rounds() (sum int) {
	var r *Reel
	for r = (&Reel{}); r.next(); r = (&Reel{r.at + 1}) {
		sum = sum*100 + r.at
	}
	return
}

func cutOff(l []int) bool {
	l[0] = 7
	return true
}

func Slices(l []int) (sum int) {
	for l = l[1:]; cutOff(l) && len(l) > 1; l = l[1:] {
		sum += l[0]
	}
	return
}

func Many(i *Item) int {
	for i.n = give(0); i.more(); {
		i.n++
	}
	if i.n = give(-9); i.more() && i.more() && i.more() && i.more() && i.more() && i.more() {
		i.n++
	}
	return i.n
}

func Nil(i *Item) int {
	switch i.next = nil; i.n {
	}
	switch err := try(1); {
	case err == nil:
	}
	switch err := try(2); {
	case err == nil:
	}
	for i.next = (&Item{n: 5}); i.next != nil; i.next = i.next.next {
	}
	return i.n
}
`

const shelfTest = `package shelf

import (
	"sync"
	"testing"
)

func TestShelf(t *testing.T) {
	for i, x := range [][2]int{
		{Named(&Item{}), 2113}, {Any(&Item{}, func(n int) Yes { return n < 3 }), 2113}, {Any(&Item{}, func(n int) bool { return n < 3 }), 2113},
		{Order(&Item{}), 106}, {Same(&Item{}), 5}, {SameVar(), 5}, {Later(&Item{}), 11}, {Errs(), 1110}, {Swapped(&Item{}), 70}, {Rounds(), 102132}, {Slices([]int{1, 2, 3, 4}), 14}, {Many(&Item{}), -8}, {Nil(&Item{}), 0},
	} {
		if x[0] != x[1] {
			t.Error(i, x)
		}
	}
}

func TestLocks(t *testing.T) {
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range 300 {
				If(k)
				Else(k)
				Switch(k)
				Case(k)
				For(k)
				After(k)
				Kind(k)
				Step(k)
			}
		}()
	}
	wg.Wait()
}
`

// A head can have a condition of any type, and one that changes what the head assigned.
func TestGoHeadsThatCall(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"shelf.go": shelfGo, "shelf_test.go": shelfTest})
	f := filepath.Join(t.TempDir(), "t.json")
	record([]string{"-dir", dir, "-run", "TestShelf", "-o", f})
	tr, _, _ := open("test", []string{"-t", f}, nil)
	if tr.Test != "passed" {
		t.Fatal(tr.Test, tr.Check)
	}
	pkg := ""
	for i := range tr.Nodes {
		if n := tr.name(i); strings.HasSuffix(n, ".Named") {
			pkg = strings.TrimSuffix(n, "Named")
		}
	}
	for fn, want := range map[string]string{
		"Named": "i.n=0 r=1 i.n=1 r=2 i.n=2 r=3 i.n=3 i.n=1 r=13 i.n=2 r=113 n=0 r=1113 n=2 r=2113 n=4",
		"Order": "i.n=3 i.n=5 x=100 i.n=6 x=106",
		// err comes after the condition, which could be what makes it safe to read, and where nothing changes it.
		"Errs":    `err=nil r=10 err="full" r=110 err="full" r=1110`,
		"Swapped": "",
		// What a loop starts with is seen by each round, after its condition, as it was before heads were taken apart.
		"Rounds": "r={at: 10} sum=10 r={at: 21} sum=1021 r={at: 32} sum=102132",
		"Slices": "l=[7, 3, 4] sum=7 l=[7, 4] sum=14",
		// Where nothing was logged before, only nil is.
		"Nil": "i.next=nil err=nil i.next={n: 5, next: nil}",
	} {
		var got []string
		for _, v := range tr.Nodes[call(t, tr, pkg+fn)].Vals {
			for k, n := range v.N {
				got = append(got, n+"="+tidy(v.V[k]))
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s:\n got %s\nwant %s", fn, s, want)
		}
	}
	id := func(fn string) string { return strconv.Itoa(call(t, tr, pkg+fn)) }
	// What was before a call stands before it.
	has(t, printed(t, func() { show([]string{id("Order"), "-t", f}) }), "if i.n = 3; i.spoil(98) {    // i.n = 3\n         => #", ".spoil(n=98) -> true\n",
		"for i.n = 5; i.spoil(99); i.n++ {    // i.n = 5\n         => #", "x := give(i.n) + give(1)\n         => #", ".give(n=1) -> 1\n         then x = 100\n",
		"i.n = 6; x += give(i.n)    // i.n = 6\n         => #", ".give(n=6) -> 6\n         then x = 106\n")
	has(t, page(t, tr), "if i.n = 3; i.spoil(98) { [i.n = 3]\n", "for i.n = 5; i.spoil(99); i.n++ { [i.n = 5]\n", "x := give(i.n) + give(1)\n", "after the call [x = 100]\n",
		"i.n = 6; x += give(i.n) [i.n = 6]\n", "after the call [x = 106]\n")
	has(t, printed(t, func() { show([]string{id("Rounds"), "-t", f}) }), "round 2 of 3: r = {at: 21}\n")
	has(t, printed(t, func() { show([]string{id("Many"), "-t", f}) }), "give(n=0) -> 0\n         then i.n = 0\n         => #", "give(n=-9) -> -9\n         then i.n = -9\n         => #")
	for _, n := range []string{"0", "-9"} { // before the calls that are left out
		_, s, _ := strings.Cut(page(t, tr), "for i.n = give(0); i.more(); {\n")
		if a, b := strings.Index(s, "after the call [i.n = "+n+"]"), strings.Index(s, "Item.more"); a < 0 || n == "0" && b < a {
			t.Error(n, s)
		}
	}
	has(t, page(t, tr, "said"), "i.spoil(98) {    <- then i.n = 3, then it called #", "+ give(1)    <- then x = 100\n", "x += give(i.n)    <- then i.n = 6, then it called #", ".give, then x = 106\n")
	// The step of a loop and its body can assign the same name on one line.
	for _, fn := range []string{"Same", "SameVar", "Later"} {
		if s := printed(t, func() { originCommand([]string{id(fn), "return", "-t", f}) }); !strings.Contains(s, "more than once") || strings.Contains(s, "in the source") {
			t.Error(s)
		}
	}
}

// What a head assigned isn't read before its condition took the lock for that.
func TestGoHeadsThatLock(t *testing.T) {
	if apart(t) {
		return
	}
	dir := smallModule(t, map[string]string{"shelf.go": shelfGo, "shelf_test.go": shelfTest})
	f := filepath.Join(t.TempDir(), "t.json")
	for range 3 {
		record([]string{"-dir", dir, "-run", "TestLocks", "-o", f})
		if tr, _, _ := open("test", []string{"-t", f}, nil); tr.Test != "passed" {
			t.Fatal(tr.Test, tr.Check)
		}
	}
}
