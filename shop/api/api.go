// Package api exposes the shop over HTTP.
package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"shop/orders"
	"shop/stock"
)

type createRequest struct {
	Customer string        `json:"customer"`
	Coupon   string        `json:"coupon"`
	Items    []orders.Item `json:"items"`
}

// NewServer wires the routes.
func NewServer(svc *orders.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", createOrder(svc))
	return mux
}

func createOrder(svc *orders.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req createRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		order, err := svc.Place(r.Context(), req.Customer, req.Coupon, req.Items)
		if err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(order)
	}
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, stock.ErrOutOfStock) {
		status = http.StatusConflict
	}
	http.Error(w, err.Error(), status)
}
