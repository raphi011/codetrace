// Package stock tracks how many units are left.
package stock

import (
	"errors"
	"sync"
)

var ErrOutOfStock = errors.New("out of stock")

type Store struct {
	mu    sync.Mutex
	units map[string]int
}

func NewStore(units map[string]int) *Store {
	return &Store{units: units}
}

// Reserve takes qty units or fails without changing anything.
func (s *Store) Reserve(sku string, qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	left := s.units[sku]
	if left < qty {
		return ErrOutOfStock
	}
	s.units[sku] = left - qty
	return nil
}

func (s *Store) Release(sku string, qty int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.units[sku] += qty
}
