package order

import (
	"errors"
	"testing"
	"time"

	"addiseats/day57to63/internal/user"
)

var (
	customer   = Viewer{ID: "usr_c", Role: user.Customer}
	restaurant = Viewer{ID: "usr_r", Role: user.Restaurant, RestaurantID: "rst_a"}
	courier    = Viewer{ID: "usr_k", Role: user.Courier}
	courier2   = Viewer{ID: "usr_k2", Role: user.Courier}
	admin      = Viewer{ID: "usr_a", Role: user.Admin}
)

func TestHappyPath(t *testing.T) {
	o := Order{Status: Placed, CustomerID: "usr_c", RestaurantID: "rst_a"}
	steps := []struct {
		to Status
		v  Viewer
	}{
		{Accepted, restaurant}, {Preparing, restaurant}, {Ready, restaurant},
		{PickedUp, courier}, {Delivered, courier},
	}
	for _, s := range steps {
		if err := Advance(&o, s.to, s.v, time.Now()); err != nil {
			t.Fatalf("%s by %s: %v", s.to, s.v.Role, err)
		}
	}
	if o.CourierID != "usr_k" {
		t.Fatalf("courier not recorded: %+v", o)
	}
}

func TestTransitionRules(t *testing.T) {
	cases := []struct {
		from, to Status
		v        Viewer
		want     error
	}{
		{Placed, Cancelled, customer, nil},
		{Accepted, Cancelled, customer, ErrForbidden},
		{Placed, Accepted, customer, ErrForbidden},
		{Placed, Ready, restaurant, ErrInvalidTransition},
		{Ready, PickedUp, restaurant, ErrForbidden},
		{Delivered, Cancelled, admin, ErrInvalidTransition},
		{Cancelled, Placed, admin, ErrInvalidTransition},
		{Ready, PickedUp, admin, nil},
	}
	for _, c := range cases {
		o := Order{Status: c.from}
		if err := Advance(&o, c.to, c.v, time.Now()); !errors.Is(err, c.want) {
			t.Fatalf("%s→%s by %s: got %v want %v", c.from, c.to, c.v.Role, err, c.want)
		}
	}
}

func TestOnlyClaimingCourierDelivers(t *testing.T) {
	o := Order{Status: PickedUp, CourierID: "usr_k"}
	if err := Advance(&o, Delivered, courier2, time.Now()); !errors.Is(err, ErrForbidden) {
		t.Fatalf("got %v", err)
	}
}

func TestCanSee(t *testing.T) {
	mine := Order{CustomerID: "usr_c", RestaurantID: "rst_a", Status: Placed}
	ready := Order{CustomerID: "usr_x", RestaurantID: "rst_b", Status: Ready}
	claimed := Order{CustomerID: "usr_x", RestaurantID: "rst_b", Status: PickedUp, CourierID: "usr_k2"}
	cases := []struct {
		o    Order
		v    Viewer
		want bool
	}{
		{mine, customer, true},
		{ready, customer, false},
		{mine, restaurant, true},
		{ready, restaurant, false},
		{mine, courier, false},
		{ready, courier, true},
		{claimed, courier, false},
		{claimed, courier2, true},
		{claimed, admin, true},
		{mine, Viewer{Role: user.Restaurant}, false},
	}
	for i, c := range cases {
		if got := CanSee(c.o, c.v); got != c.want {
			t.Fatalf("case %d: got %v", i, got)
		}
	}
}

func TestStoreListScopesAndPages(t *testing.T) {
	m := NewMemory()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		cust := "usr_c"
		if i%2 == 1 {
			cust = "usr_other"
		}
		if _, err := m.Create(Order{CustomerID: cust, Status: Placed, CreatedAt: base.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	visible := func(o Order) bool { return CanSee(o, customer) }
	items, total := m.List(visible, "", 1, 2)
	if total != 3 || len(items) != 2 || !items[0].CreatedAt.After(items[1].CreatedAt) {
		t.Fatalf("got total=%d items=%+v", total, items)
	}
	if _, total := m.List(visible, Delivered, 1, 10); total != 0 {
		t.Fatalf("status filter ignored")
	}
}

func TestStoreUpdate(t *testing.T) {
	m := NewMemory()
	o, _ := m.Create(Order{Status: Placed, Items: []Item{{DishID: "d"}}})
	bad := errors.New("nope")
	if _, err := m.Update(o.ID, func(o *Order) error { o.Items[0].DishID = "changed"; return bad }); !errors.Is(err, bad) {
		t.Fatal(err)
	}
	got, _ := m.Get(o.ID)
	if got.Items[0].DishID != "d" {
		t.Fatalf("failed update leaked into store: %+v", got)
	}
	if _, err := m.Get("ord_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
