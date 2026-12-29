// Package notify tells other systems about new orders.
package notify

import (
	"fmt"
	"sync"
)

type Notifier struct {
	mu   sync.Mutex
	Sent []string
}

// OrderPlaced informs all channels at the same time and waits for them.
func (n *Notifier) OrderPlaced(orderID, paymentRef string) {
	var wg sync.WaitGroup
	for _, channel := range []string{"email", "webhook"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n.send(channel, orderID, paymentRef)
		}()
	}
	wg.Wait()
}

func (n *Notifier) send(channel, orderID, paymentRef string) {
	defer func() {
		if r := recover(); r != nil {
			n.record(fmt.Sprintf("%s failed: %v", channel, r))
		}
	}()
	msg := render(channel, orderID, paymentRef)
	n.record(msg)
}

func render(channel, orderID, paymentRef string) string {
	if channel == "webhook" {
		panic("webhook URL not configured")
	}
	return fmt.Sprintf("%s: order %s paid (%s)", channel, orderID, paymentRef)
}

func (n *Notifier) record(msg string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Sent = append(n.Sent, msg)
}
