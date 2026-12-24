// Package web is the first Addis Eats API: five routes on the standard
// library ServeMux, JSON in and out, and a store behind an interface.
package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/order"
	"addiseats/day51to56/internal/store"
)

// Server holds the dependencies the handlers share.
type Server struct {
	store store.Store
	now   func() time.Time
}

// New builds a Server. now is injectable so tests get fixed timestamps.
func New(s store.Store, now func() time.Time) *Server {
	if now == nil {
		now = time.Now
	}
	return &Server{store: s, now: now}
}

// Routes returns the handler with every route registered. Go 1.22 lets the
// pattern carry the method and a {id} wildcard.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /menu", s.listMenu)
	mux.HandleFunc("GET /menu/{id}", s.getDish)
	mux.HandleFunc("POST /orders", s.createOrder)
	mux.HandleFunc("GET /orders/{id}", s.getOrder)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	ok(w, http.StatusOK, map[string]string{"status": "up"})
}

func (s *Server) listMenu(w http.ResponseWriter, r *http.Request) {
	dishes := s.store.ListDishes()
	if cat := r.URL.Query().Get("category"); cat != "" {
		filtered := dishes[:0:0]
		for _, d := range dishes {
			if d.Category == cat {
				filtered = append(filtered, d)
			}
		}
		dishes = filtered
	}
	ok(w, http.StatusOK, dishes)
}

func (s *Server) getDish(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.GetDish(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "not_found", "no dish with that id")
		return
	}
	ok(w, http.StatusOK, d)
}

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req order.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", "body must be a JSON object with an items list")
		return
	}
	lines, total, err := order.Build(req, func(id string) (menu.Dish, bool) {
		d, err := s.store.GetDish(id)
		return d, err == nil
	})
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_order", err.Error())
		return
	}
	o, err := s.store.CreateOrder(order.Order{Status: "placed", Lines: lines, Total: total, CreatedAt: s.now().UTC()})
	if err != nil {
		fail(w, http.StatusInternalServerError, "internal", "could not save the order")
		return
	}
	w.Header().Set("Location", "/orders/"+o.ID)
	ok(w, http.StatusCreated, o)
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	o, err := s.store.GetOrder(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, "not_found", "no order with that id")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "internal", "could not load the order")
		return
	}
	ok(w, http.StatusOK, o)
}
