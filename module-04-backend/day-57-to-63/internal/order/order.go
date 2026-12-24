// Package order holds the order model, the status machine and the rules
// for who may see which orders.
package order

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
	"time"

	"addiseats/day57to63/internal/user"
)

// Status is where an order is in its life.
type Status string

const (
	Placed    Status = "placed"
	Accepted  Status = "accepted"
	Preparing Status = "preparing"
	Ready     Status = "ready"
	PickedUp  Status = "picked_up"
	Delivered Status = "delivered"
	Cancelled Status = "cancelled"
)

// Item is one line of an order. Prices are copied from the menu when the
// order is placed.
type Item struct {
	DishID          string `json:"dish_id"`
	Name            string `json:"name"`
	Quantity        int    `json:"quantity"`
	UnitPriceSantim int64  `json:"unit_price_santim"`
	LineTotalSantim int64  `json:"line_total_santim"`
}

// Order is a customer's order from one restaurant.
type Order struct {
	ID                string    `json:"id"`
	CustomerID        string    `json:"customer_id"`
	RestaurantID      string    `json:"restaurant_id"`
	CourierID         string    `json:"courier_id,omitempty"`
	Status            Status    `json:"status"`
	Items             []Item    `json:"items"`
	SubtotalSantim    int64     `json:"subtotal_santim"`
	DeliveryFeeSantim int64     `json:"delivery_fee_santim"`
	TotalSantim       int64     `json:"total_santim"`
	PaymentMethod     string    `json:"payment_method"`
	DeliveryAddress   string    `json:"delivery_address"`
	Note              string    `json:"note,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// Viewer is the caller as far as order rules care.
type Viewer struct {
	ID           string
	Role         user.Role
	RestaurantID string
}

// Errors from the status machine and store.
var (
	ErrNotFound          = errors.New("order: not found")
	ErrInvalidTransition = errors.New("order: that status change is not possible from the current status")
	ErrForbidden         = errors.New("order: you may not make that status change")
)

// transitions lists every legal move and the roles that may make it.
// Anything missing from this table is impossible.
var transitions = map[Status]map[Status][]user.Role{
	Placed: {
		Accepted:  {user.Restaurant, user.Admin},
		Cancelled: {user.Customer, user.Restaurant, user.Admin},
	},
	Accepted: {
		Preparing: {user.Restaurant, user.Admin},
		Cancelled: {user.Restaurant, user.Admin},
	},
	Preparing: {
		Ready:     {user.Restaurant, user.Admin},
		Cancelled: {user.Restaurant, user.Admin},
	},
	Ready:    {PickedUp: {user.Courier, user.Admin}},
	PickedUp: {Delivered: {user.Courier, user.Admin}},
}

// ValidStatus reports whether s is a known status.
func ValidStatus(s Status) bool {
	switch s {
	case Placed, Accepted, Preparing, Ready, PickedUp, Delivered, Cancelled:
		return true
	}
	return false
}

// CanSee is the ownership rule. Customers see their own orders,
// restaurants see orders placed with them, couriers see ready orders no
// one has claimed plus the ones they claimed, admins see everything.
func CanSee(o Order, v Viewer) bool {
	switch v.Role {
	case user.Admin:
		return true
	case user.Customer:
		return o.CustomerID == v.ID
	case user.Restaurant:
		return v.RestaurantID != "" && o.RestaurantID == v.RestaurantID
	case user.Courier:
		return o.CourierID == v.ID || (o.Status == Ready && o.CourierID == "")
	}
	return false
}

// Advance moves o to the next status if the table allows it for v's role.
// Couriers claim an order by picking it up and only they can deliver it.
func Advance(o *Order, to Status, v Viewer, now time.Time) error {
	roles, ok := transitions[o.Status][to]
	if !ok {
		return ErrInvalidTransition
	}
	allowed := false
	for _, r := range roles {
		if r == v.Role {
			allowed = true
		}
	}
	if !allowed {
		return ErrForbidden
	}
	if to == Delivered && v.Role == user.Courier && o.CourierID != v.ID {
		return ErrForbidden
	}
	if to == PickedUp && v.Role == user.Courier {
		o.CourierID = v.ID
	}
	o.Status = to
	o.UpdatedAt = now
	return nil
}

// Store is what the API needs from order storage.
type Store interface {
	Create(o Order) (Order, error)
	Get(id string) (Order, error)
	List(visible func(Order) bool, status Status, page, perPage int) ([]Order, int)
	Update(id string, fn func(*Order) error) (Order, error)
}

// Memory is an in-memory Store.
type Memory struct {
	mu     sync.RWMutex
	orders map[string]Order
}

// NewMemory returns an empty store.
func NewMemory() *Memory { return &Memory{orders: make(map[string]Order)} }

// Create saves an order with a fresh unguessable ID.
func (m *Memory) Create(o Order) (Order, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return Order{}, err
	}
	o.ID = "ord_" + hex.EncodeToString(b)
	m.mu.Lock()
	m.orders[o.ID] = o
	m.mu.Unlock()
	return o, nil
}

// Get returns one order.
func (m *Memory) Get(id string) (Order, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	o, ok := m.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return o, nil
}

// List returns one page of visible orders, newest first.
func (m *Memory) List(visible func(Order) bool, status Status, page, perPage int) ([]Order, int) {
	m.mu.RLock()
	out := make([]Order, 0)
	for _, o := range m.orders {
		if status != "" && o.Status != status {
			continue
		}
		if visible(o) {
			out = append(out, o)
		}
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	total := len(out)
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = total
	}
	start := (page - 1) * perPage
	if start >= total {
		return []Order{}, total
	}
	end := start + perPage
	if end > total {
		end = total
	}
	return out[start:end], total
}

// Update applies fn to a copy under the write lock and saves it if fn
// succeeds.
func (m *Memory) Update(id string, fn func(*Order) error) (Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	working := o
	working.Items = append([]Item(nil), o.Items...)
	if err := fn(&working); err != nil {
		return Order{}, err
	}
	working.ID = o.ID
	m.orders[id] = working
	return working, nil
}
