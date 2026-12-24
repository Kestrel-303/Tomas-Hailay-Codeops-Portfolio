package menu

import (
	"errors"
	"sync"
	"testing"
)

func seeded(t *testing.T) *Memory {
	t.Helper()
	m := NewMemory()
	for _, d := range []Dish{
		{RestaurantID: "rst_a", Name: "Tibs", Category: "mains", PriceSantim: 32000, Available: true},
		{RestaurantID: "rst_a", Name: "Buna", Category: "drinks", PriceSantim: 4500, Available: true},
		{RestaurantID: "rst_b", Name: "Kitfo", Description: "minced beef", Category: "mains", PriceSantim: 41050, Available: false},
	} {
		if _, err := m.Create(d); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestListFilters(t *testing.T) {
	m := seeded(t)
	yes := true
	cases := []struct {
		name string
		f    Filter
		want int
	}{
		{"all", Filter{}, 3},
		{"category", Filter{Category: "mains"}, 2},
		{"restaurant", Filter{RestaurantID: "rst_a"}, 2},
		{"available", Filter{Available: &yes}, 2},
		{"query in description", Filter{Query: "BEEF"}, 1},
	}
	for _, c := range cases {
		if _, total := m.List(c.f); total != c.want {
			t.Fatalf("%s: got %d want %d", c.name, total, c.want)
		}
	}
}

func TestListPagination(t *testing.T) {
	m := seeded(t)
	items, total := m.List(Filter{Page: 2, PerPage: 2})
	if total != 3 || len(items) != 1 || items[0].Name != "Tibs" {
		t.Fatalf("got %d %+v", total, items)
	}
	items, _ = m.List(Filter{Page: 9, PerPage: 2})
	if len(items) != 0 || items == nil {
		t.Fatalf("past the end should be an empty, non-nil slice: %#v", items)
	}
}

func TestUpdateKeepsIdentity(t *testing.T) {
	m := seeded(t)
	items, _ := m.List(Filter{Query: "tibs"})
	id := items[0].ID
	d, err := m.Update(id, func(d *Dish) error {
		d.PriceSantim = 35000
		d.RestaurantID = "rst_b"
		d.ID = "dsh_hijack"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != id || d.RestaurantID != "rst_a" || d.PriceSantim != 35000 {
		t.Fatalf("got %+v", d)
	}
	stop := errors.New("stop")
	if _, err := m.Update(id, func(*Dish) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("want fn error, got %v", err)
	}
	if _, err := m.Update("dsh_missing", func(*Dish) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestConcurrentUpdatesDoNotLoseWrites(t *testing.T) {
	m := NewMemory()
	d, _ := m.Create(Dish{Name: "Shiro", PriceSantim: 0})
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = m.Update(d.ID, func(d *Dish) error { d.PriceSantim++; return nil })
		}()
	}
	wg.Wait()
	got, _ := m.Get(d.ID)
	if got.PriceSantim != 100 {
		t.Fatalf("lost updates: %d", got.PriceSantim)
	}
}
