package order

import (
	"encoding/json"
	"errors"
	"testing"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/money"
)

func lookup(id string) (menu.Dish, bool) {
	for _, d := range menu.Seed() {
		if d.ID == id {
			return d, true
		}
	}
	return menu.Dish{}, false
}

func request(t *testing.T, body string) Request {
	t.Helper()
	var r Request
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBuildPricesFromMenu(t *testing.T) {
	lines, total, err := Build(request(t, `{"items":[{"dish_id":"dsh_tibs","quantity":2},{"dish_id":"dsh_buna","quantity":1}]}`), lookup)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || total != money.Birr(685, 0) {
		t.Fatalf("lines=%d total=%v", len(lines), total)
	}
}

func TestBuildErrors(t *testing.T) {
	cases := map[string]error{
		`{"items":[]}`: ErrEmpty,
		`{"items":[{"dish_id":"dsh_none","quantity":1}]}`:  ErrUnknownDish,
		`{"items":[{"dish_id":"dsh_tej","quantity":1}]}`:   ErrUnavailable,
		`{"items":[{"dish_id":"dsh_tibs","quantity":0}]}`:  ErrQuantity,
		`{"items":[{"dish_id":"dsh_tibs","quantity":21}]}`: ErrQuantity,
	}
	for body, want := range cases {
		if _, _, err := Build(request(t, body), lookup); !errors.Is(err, want) {
			t.Fatalf("%s: got %v, want %v", body, err, want)
		}
	}
}
