package store

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/order"
)

// The compiler checks that Memory satisfies Store.
var _ Store = (*Memory)(nil)

func TestDishes(t *testing.T) {
	s := NewMemory(menu.Seed())
	if got := len(s.ListDishes()); got != 6 {
		t.Fatalf("want 6 dishes, got %d", got)
	}
	if _, err := s.GetDish("dsh_kitfo"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDish("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestOrdersConcurrently(t *testing.T) {
	s := NewMemory(nil)
	var wg sync.WaitGroup
	ids := make(chan string, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := s.CreateOrder(order.Order{Status: "placed"})
			if err != nil {
				t.Error(err)
				return
			}
			ids <- o.ID
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
		if _, err := s.GetOrder(id); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 50 {
		t.Fatalf("want 50 orders, got %d", len(seen))
	}
}

func TestNewID(t *testing.T) {
	id, err := NewID("ord")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, "ord_") || len(id) != 28 {
		t.Fatalf("bad id %q", id)
	}
}
