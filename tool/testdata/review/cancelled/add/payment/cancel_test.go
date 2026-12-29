package payment

import (
	"context"
	"testing"
)

func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g := &FlakyGateway{Failures: 9}
	if ref, err := Charge(ctx, g, "ord-1", 100); err == nil {
		t.Fatal(ref)
	}
}
