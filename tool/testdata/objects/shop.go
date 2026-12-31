// Package objects has what makes a history of an object wrong if a recorder isn't careful.
package objects

import (
	"runtime"
	"sync"

	"example.com/objects/ledger"
)

type Address struct{ City string }

type Customer struct {
	Name string
	Home Address
}

type Order struct {
	ID       string
	Status   string
	Total    int
	Token    string
	Customer *Customer
	Ship     Address
	Items    []*Item
	Notes    []string
	Tags     map[string]string
}

type Item struct {
	Name string
	N    int
}

// ---- from new to paid

func NewOrder(id string) *Order {
	return &Order{ID: id, Status: "new", Customer: &Customer{Name: "Ada"}, Tags: map[string]string{}}
}

func (o *Order) Add(name string, n int) {
	o.Items = append(o.Items, &Item{name, n})
	o.Total += price(name) * n
}

func price(string) int { return 5 }

func (o *Order) Pay() {
	check(o)
	o.Status = "paid"
}

func check(o *Order) bool { return o.Total > 0 }

func life() *Order {
	o := NewOrder("o-1")
	o.Add("tea", 2)
	o.Pay()
	return o
}

// ---- equal, but not the same

func twins() {
	a, b := NewOrder("same"), NewOrder("same")
	look(a, b)
	b.Status = "paid"
	look(a, b)
}

func look(a, b *Order) {}

// ---- copies

func copies() {
	a := &Order{ID: "copied", Status: "new"}
	b := *a
	b.Status = "copy" // not a's
	check(&b)
	byValue(*a)
	check(a)
}

func byValue(o Order) {
	o.Status = "changed in the copy"
	check(&o)
}

// ---- a variable that others have a pointer to

func variable() {
	o := Order{ID: "var", Status: "new"}
	fill(&o)
	o.Status = "done"
	check(&o)
}

func fill(o *Order) { o.Total = 7 }

// ---- aliases, and what is nested

func aliases() {
	o := NewOrder("alias")
	same := o
	same.Status = "by alias"
	check(o)
	c := o.Customer
	c.Name = "Grace"
	c.Home.City = "Paris"
	check(o) // the order is as it was, its customer isn't
	o.Ship.City = "Rome"
	o.Customer = &Customer{Name: "Grace", Home: Address{"Paris"}} // equal to the one before
	check(o)
}

// ---- maps and slices

type Stock struct{ of map[string]int }

func maps() {
	s := &Stock{map[string]int{"tea": 1}}
	count(s.of)
	s.of["tea"] = 2
	s.of["jam"] = 1
	count(s.of)
	delete(s.of, "tea")
	count(s.of)
	list := []Order{{ID: "in a list", Status: "new"}}
	first := &list[0]
	check(first)
	list = append(list, Order{ID: "more"}) // copies the first
	check(&list[0])
	list[0].Status = "moved"
	check(first)
	check(&list[0])
}

func count(m map[string]int) int { return len(m) }

// ---- the same address again

func reuse() {
	for range 200 {
		short(&Item{"gone soon", 1})
		runtime.GC()
	}
}

func short(i *Item) { i.N++ }

// ---- others

func hidden() {
	o := NewOrder("ledger")
	e := &ledger.Entry{State: "open"}
	book(o, e)
	ledger.Close(e, func(s string) { o.Status = s })
	book(o, e)
	o.Notes = append(o.Notes, "a")
	reset(&o.Status)
	book(o, e)
}

func book(o *Order, e *ledger.Entry) {}
func reset(s *string)                { *s = "reset" }

func together() {
	o := NewOrder("shared")
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				mu.Lock()
				o.Total++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	check(o)
}

// ---- lines that don't prove what they set

type node struct {
	next *node
	val  int
}

func links() {
	a, b := &node{val: 1}, &node{val: 2}
	a.next = a
	a.next.next = b // a.next is another one now
	a.next.val = 5
	p := a
	p.val, p = 7, b // it was a's
	p.val = swap(&p, a)
	seeNodes(a, b)
}

func swap(p **node, to *node) int { *p = to; return 9 }
func seeNodes(a, b *node)         {}

func turns() {
	a := &node{val: 1, next: &node{val: 2, next: &node{val: 3}}}
	b := a.next
	seeNodes(a, b)
	var prev *node
	for c := a; c != nil; {
		prev, c, c.next = c, c.next, prev // c is another one after it, or none
	}
	seeNodes(a, b)
}

// ---- cut and redacted

func cut() {
	o := NewOrder("cut")
	o.Token = "one"
	for range 60 {
		o.Notes = append(o.Notes, "n")
	}
	check(o)
	o.Notes[55] = "changed behind the cut"
	o.Token = "two"
	check(o)
}

// ---- a line that runs in many rounds

func rounds() {
	o := &Order{Status: "new"}
	for i := range 3 {
		for j := range 2 {
			o.Total += 10*i + j + 1
		}
	}
	check(o)
}

// ---- a value that nobody saw change

func stale() {
	o := &Order{Status: "new", Total: 1}
	check(o)
	ledger.Fill(&o.Total, 50)
	o.Total += 1 // it was 50
	check(o)
}

// ---- keys that look alike, and those that change

func keys() {
	p, q := &Item{"same", 1}, &Item{"same", 1}
	byItem := map[*Item]int{p: 1, q: 2}
	any := map[any]int{int64(1): 1, 1: 2, "x": 3}
	seeKeys(byItem, any)
	seeKeys(byItem, any)
	p.N = 7 // the map is as it was
	byItem[q] = 3
	any["x"] = 4
	seeKeys(byItem, any)
}

func seeKeys(m map[*Item]int, n map[any]int) {}

// ---- a variable that a function shares

func shared() {
	o := Order{Status: "new"}
	pay := func() { o.Status = "paid in a closure" }
	pay()
	byValue(o)
}

// ---- what looks like another

type signal chan int

type Plug struct {
	Done  signal
	Wire  chan int
	Do    func()
	Count *int
	Name  string
}

func alikes() {
	p := &Plug{Name: "a", Count: new(int)}
	seePlug(p)
	fit(p)
	seePlug(p)
	fit(p) // all are others now, and look the same
	seePlug(p)
}

func fit(p *Plug) {
	ledger.Do(func() { p.Done, p.Wire, p.Do, p.Count = make(signal), make(chan int), func() {}, new(int) })
}
func seePlug(p *Plug) {}
