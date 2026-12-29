// Package orders holds the order workflow.
package orders

import (
	"context"
	"errors"
	"fmt"

	"shop/notify"
	"shop/payment"
	"shop/pricing"
	"shop/stock"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusPaid    Status = "paid"
)

type Item struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

type Order struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Items    []Item `json:"items"`
	Total    int    `json:"total"` // cents
	Status   Status `json:"status"`
}

type Service struct {
	Stock    *stock.Store
	Gateway  payment.Gateway
	Notifier *notify.Notifier
	nextID   int
}

// Place validates, prices, reserves, charges and confirms an order.
func (s *Service) Place(ctx context.Context, customer, coupon string, items []Item) (*Order, error) {
	if err := validate(customer, items); err != nil {
		return nil, fmt.Errorf("validate: %w", err)
	}

	order := &Order{ID: s.newID(), Customer: customer, Items: items, Status: StatusPending}

	for i, it := range items {
		if err := s.Stock.Reserve(it.SKU, it.Qty); err != nil {
			s.release(items[:i])
			return nil, fmt.Errorf("reserve %s: %w", it.SKU, err)
		}
	}

	lines := toLines(items)
	order.Total = pricing.Quote(lines, coupon)

	ref, err := payment.Charge(ctx, s.Gateway, order.ID, order.Total)
	if err != nil {
		s.release(items)
		return nil, fmt.Errorf("charge: %w", err)
	}
	markPaid(order)

	s.Notifier.OrderPlaced(order.ID, ref)
	return order, nil
}

func validate(customer string, items []Item) error {
	if customer == "" {
		return errors.New("customer is required")
	}
	if len(items) == 0 {
		return errors.New("order is empty")
	}
	for _, it := range items {
		if it.Qty <= 0 {
			return fmt.Errorf("bad quantity for %s", it.SKU)
		}
	}
	return nil
}

func (s *Service) newID() string {
	s.nextID++
	return fmt.Sprintf("ord-%04d", s.nextID)
}

func toLines(items []Item) []pricing.Line {
	out := make([]pricing.Line, 0, len(items))
	for _, it := range items {
		out = append(out, pricing.Line{SKU: it.SKU, Qty: it.Qty})
	}
	return out
}

func markPaid(o *Order) {
	o.Status = StatusPaid
}

func (s *Service) release(items []Item) {
	for _, it := range items {
		s.Stock.Release(it.SKU, it.Qty)
	}
}
