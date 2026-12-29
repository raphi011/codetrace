package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"shop/notify"
	"shop/orders"
	"shop/payment"
	"shop/stock"
)

func TestCreateOrder(t *testing.T) {
	srv := NewServer(&orders.Service{
		Stock:    stock.NewStore(map[string]int{"beans-1kg": 20, "filter": 100}),
		Gateway:  &payment.FlakyGateway{Failures: 1},
		Notifier: &notify.Notifier{},
	})
	body := `{"customer":"Ada","coupon":"WELCOME10","items":[{"sku":"beans-1kg","qty":2},{"sku":"filter","qty":10}]}`
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, httptest.NewRequest("POST", "/orders", strings.NewReader(body)))
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
}
