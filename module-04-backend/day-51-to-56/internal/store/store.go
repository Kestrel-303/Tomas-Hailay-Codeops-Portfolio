// Package store defines where the API keeps dishes and orders. Handlers
// depend on the Store interface, so the in-memory version used here can
// later be swapped for a database without touching them.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/order"
)

// ErrNotFound is returned when an ID does not exist.
var ErrNotFound = errors.New("store: not found")

// Store is everything the first API needs from persistence.
type Store interface {
	ListDishes() []menu.Dish
	GetDish(id string) (menu.Dish, error)
	CreateOrder(o order.Order) (order.Order, error)
	GetOrder(id string) (order.Order, error)
}

// Memory is a Store backed by maps and guarded by a RWMutex, safe for the
// concurrent requests net/http sends it.
type Memory struct {
	mu     sync.RWMutex
	dishes map[string]menu.Dish
	orders map[string]order.Order
}

// NewMemory returns a store loaded with the given dishes.
func NewMemory(dishes []menu.Dish) *Memory {
	m := &Memory{dishes: make(map[string]menu.Dish), orders: make(map[string]order.Order)}
	for _, d := range dishes {
		m.dishes[d.ID] = d
	}
	return m
}

// ListDishes returns all dishes sorted by ID so responses are stable.
func (m *Memory) ListDishes() []menu.Dish {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]menu.Dish, 0, len(m.dishes))
	for _, d := range m.dishes {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GetDish returns one dish or ErrNotFound.
func (m *Memory) GetDish(id string) (menu.Dish, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.dishes[id]
	if !ok {
		return menu.Dish{}, ErrNotFound
	}
	return d, nil
}

// CreateOrder gives the order a fresh random ID and saves it.
func (m *Memory) CreateOrder(o order.Order) (order.Order, error) {
	id, err := NewID("ord")
	if err != nil {
		return order.Order{}, err
	}
	o.ID = id
	m.mu.Lock()
	m.orders[o.ID] = o
	m.mu.Unlock()
	return o, nil
}

// GetOrder returns one order or ErrNotFound.
func (m *Memory) GetOrder(id string) (order.Order, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	o, ok := m.orders[id]
	if !ok {
		return order.Order{}, ErrNotFound
	}
	return o, nil
}

// NewID returns prefix_ plus 24 hex characters from crypto/rand. Counting
// IDs (1, 2, 3) would let anyone guess other people's orders.
func NewID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}
