package orders

import (
	"context"
	"testing"

	"shop/notify"
	"shop/payment"
	"shop/stock"
)

func TestStockComesBack(t *testing.T) {
	s := &Service{Stock: stock.NewStore(map[string]int{"lamp": 5, "desk": 1}), Gateway: &payment.FlakyGateway{}, Notifier: &notify.Notifier{}}
	_, err := s.Place(context.Background(), "Ada", "", []Item{{"lamp", 2}, {"desk", 9}})
	if err == nil {
		t.Fatal("nine desks were sold, there is one")
	}
	if err := s.Stock.Reserve("lamp", 5); err != nil {
		t.Errorf("no order was placed, but the lamps are gone: %v", err)
	}
}
