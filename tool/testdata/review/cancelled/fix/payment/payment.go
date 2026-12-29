// Package payment charges customers through a gateway.
package payment

import (
	"context"
	"errors"
	"fmt"
)

var ErrTemporary = errors.New("gateway temporarily unavailable")

const maxAttempts = 3

type Gateway interface {
	Pay(ctx context.Context, orderID string, cents int) (string, error)
}

// Charge retries temporary failures and returns the payment reference.
func Charge(ctx context.Context, g Gateway, orderID string, cents int) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		ref, err := g.Pay(ctx, orderID, cents)
		if err == nil {
			return ref, nil
		}
		if !errors.Is(err, ErrTemporary) {
			return "", err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		lastErr = err
	}
	return "", fmt.Errorf("gave up after %d attempts: %w", maxAttempts, lastErr)
}

// FlakyGateway fails the first Failures calls, then succeeds.
type FlakyGateway struct {
	Failures int
	calls    int
}

func (g *FlakyGateway) Pay(_ context.Context, orderID string, cents int) (string, error) {
	g.calls++
	if g.calls <= g.Failures {
		return "", ErrTemporary
	}
	return fmt.Sprintf("pay-%s-%d", orderID, cents), nil
}
