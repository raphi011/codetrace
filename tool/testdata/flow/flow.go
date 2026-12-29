// Package flow has what broke or hid something in a recording once.
package flow

import (
	"math/big"

	"wrap"
)

type Kind int

func (k Kind) String() string { return [...]string{"none", "paid"}[k] }

type ID [16]byte

type Amount struct{ i *big.Int }

type job struct {
	amount Amount
	done   chan Kind
}

// Bank books on a goroutine that starts before any request.
type Bank struct {
	jobs  chan job
	ended chan bool
}

func Open() *Bank {
	b := &Bank{jobs: make(chan job), ended: make(chan bool)}
	go b.run()
	return b
}

func (b *Bank) Close() {
	close(b.jobs)
	<-b.ended
}

func (b *Bank) run() {
	defer func() { b.ended <- true }()
	for j := range b.jobs {
		j.done <- book(j.amount)
	}
}

func book(a Amount) Kind {
	if a.i.Sign() <= 0 {
		return 0
	}
	return 1
}

func (b *Bank) Pay(id ID, amount int64) Kind {
	note()
	receive(&wrap.Request[Amount]{Msg: &Amount{big.NewInt(amount)}})
	j := job{Amount{big.NewInt(amount)}, make(chan Kind)}
	b.jobs <- j
	return <-j.done
}

func note() {}

func receive(r *wrap.Request[Amount]) {}
