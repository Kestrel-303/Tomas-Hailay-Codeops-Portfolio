// Package menu stores dishes and answers filtered, paginated queries.
package menu

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Dish is a menu item. Prices are whole santim.
type Dish struct {
	ID           string    `json:"id"`
	RestaurantID string    `json:"restaurant_id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Category     string    `json:"category"`
	PriceSantim  int64     `json:"price_santim"`
	Available    bool      `json:"available"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Categories is the closed list of menu sections.
var Categories = []string{"starters", "mains", "sides", "drinks", "desserts"}

// ValidCategory reports whether c is a known section.
func ValidCategory(c string) bool {
	for _, x := range Categories {
		if c == x {
			return true
		}
	}
	return false
}

// Filter narrows a list. Zero values mean "no filter". Page starts at 1.
type Filter struct {
	Category     string
	RestaurantID string
	Available    *bool
	Query        string
	Page         int
	PerPage      int
}

// ErrNotFound is returned for an unknown dish ID.
var ErrNotFound = errors.New("menu: dish not found")

// Store is what the API needs from dish storage.
type Store interface {
	List(f Filter) (items []Dish, total int)
	Get(id string) (Dish, error)
	Create(d Dish) (Dish, error)
	// Update runs fn on a copy of the dish while holding the write lock
	// and saves the result, so read-modify-write cannot interleave.
	Update(id string, fn func(*Dish) error) (Dish, error)
}

// Memory is an in-memory Store.
type Memory struct {
	mu     sync.RWMutex
	dishes map[string]Dish
	now    func() time.Time
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{dishes: make(map[string]Dish), now: func() time.Time { return time.Now().UTC() }}
}

// List returns one page of matching dishes, sorted by name then ID, plus
// the total number of matches.
func (m *Memory) List(f Filter) ([]Dish, int) {
	m.mu.RLock()
	matches := make([]Dish, 0, len(m.dishes))
	q := strings.ToLower(strings.TrimSpace(f.Query))
	for _, d := range m.dishes {
		if f.Category != "" && d.Category != f.Category {
			continue
		}
		if f.RestaurantID != "" && d.RestaurantID != f.RestaurantID {
			continue
		}
		if f.Available != nil && d.Available != *f.Available {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(d.Name+" "+d.Description), q) {
			continue
		}
		matches = append(matches, d)
	}
	m.mu.RUnlock()

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Name != matches[j].Name {
			return matches[i].Name < matches[j].Name
		}
		return matches[i].ID < matches[j].ID
	})
	total := len(matches)
	page, per := f.Page, f.PerPage
	if page < 1 {
		page = 1
	}
	if per < 1 {
		per = total
	}
	start := (page - 1) * per
	if start >= total {
		return []Dish{}, total
	}
	end := start + per
	if end > total {
		end = total
	}
	return matches[start:end], total
}

// Get returns one dish.
func (m *Memory) Get(id string) (Dish, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.dishes[id]
	if !ok {
		return Dish{}, ErrNotFound
	}
	return d, nil
}

// Create saves a dish with a fresh ID.
func (m *Memory) Create(d Dish) (Dish, error) {
	id, err := newID("dsh")
	if err != nil {
		return Dish{}, err
	}
	d.ID = id
	d.UpdatedAt = m.now()
	m.mu.Lock()
	m.dishes[d.ID] = d
	m.mu.Unlock()
	return d, nil
}

// Update applies fn under the lock. The ID and restaurant cannot change.
func (m *Memory) Update(id string, fn func(*Dish) error) (Dish, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dishes[id]
	if !ok {
		return Dish{}, ErrNotFound
	}
	working := d
	if err := fn(&working); err != nil {
		return Dish{}, err
	}
	working.ID, working.RestaurantID = d.ID, d.RestaurantID
	working.UpdatedAt = m.now()
	m.dishes[id] = working
	return working, nil
}

func newID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}
