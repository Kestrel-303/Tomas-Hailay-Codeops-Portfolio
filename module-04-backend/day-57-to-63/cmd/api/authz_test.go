package main

import (
	"strings"
	"testing"
)

// TestPermissionMatrix checks every cell of the role permission matrix
// against the running handler: 11 endpoints x 7 actors.
//
// The order used in the {order} rows is placed by almaz from Kategna, so
// "restaurant" owns it and "restaurant2" (Yod) does not. Rows that change
// state get a fresh order for every cell.
func TestPermissionMatrix(t *testing.T) {
	s := newTestServer(t, nil)
	actors := []string{"anonymous", "customer", "customer2", "restaurant", "restaurant2", "courier", "admin"}
	tokens := map[string]string{
		"anonymous":   "",
		"customer":    s.token(almaz),
		"customer2":   s.token(bereket),
		"restaurant":  s.token(kategna),
		"restaurant2": s.token(yod),
		"courier":     s.token(rider),
		"admin":       s.token(ops),
	}
	kitfo := s.dishID("Kitfo")

	placed := func() string { return s.placeOrder(tokens["customer"], "Sambusa", 1) }
	ready := func() string {
		id := placed()
		for _, st := range []string{"accepted", "preparing", "ready"} {
			s.setStatus(tokens["restaurant"], id, st)
		}
		return id
	}
	shared := placed()
	same := func() string { return shared }
	none := func() string { return "" }

	rows := []struct {
		name   string
		method string
		path   string
		body   string
		order  func() string
		want   []int // in actors order
	}{
		{"read profile", "GET", "/v1/me", "", none,
			[]int{401, 200, 200, 200, 200, 200, 200}},
		{"list dishes", "GET", "/v1/dishes", "", none,
			[]int{200, 200, 200, 200, 200, 200, 200}},
		{"read dish", "GET", "/v1/dishes/" + kitfo, "", none,
			[]int{200, 200, 200, 200, 200, 200, 200}},
		// Admins must name restaurant_id, so the same body is a 422 for them.
		{"create dish", "POST", "/v1/dishes", `{"name":"Firfir","category":"mains","price_santim":15000}`, none,
			[]int{401, 403, 403, 201, 201, 403, 422}},
		{"update own restaurant's dish", "PATCH", "/v1/dishes/" + kitfo, `{"price_santim":43000}`, none,
			[]int{401, 403, 403, 200, 403, 403, 200}},
		{"place order", "POST", "/v1/orders", `{"items":[{"dish_id":"` + s.dishID("Ayib") + `","quantity":1}],"delivery_address":"Piassa, Addis Ababa","payment_method":"cash"}`, none,
			[]int{401, 201, 201, 403, 403, 403, 403}},
		{"list orders (scoped)", "GET", "/v1/orders", "", none,
			[]int{401, 200, 200, 200, 200, 200, 200}},
		{"read order", "GET", "/v1/orders/{order}", "", same,
			[]int{401, 200, 404, 200, 404, 404, 200}},
		{"accept order", "PATCH", "/v1/orders/{order}", `{"status":"accepted"}`, placed,
			[]int{401, 403, 404, 200, 404, 404, 200}},
		{"cancel placed order", "PATCH", "/v1/orders/{order}", `{"status":"cancelled"}`, placed,
			[]int{401, 200, 404, 200, 404, 404, 200}},
		{"pick up ready order", "PATCH", "/v1/orders/{order}", `{"status":"picked_up"}`, ready,
			[]int{401, 403, 404, 403, 404, 200, 200}},
	}

	cells := 0
	for _, row := range rows {
		for i, actor := range actors {
			path := strings.Replace(row.path, "{order}", row.order(), 1)
			res := s.call(row.method, path, tokens[actor], row.body)
			if res.Code != row.want[i] {
				t.Errorf("%s as %s: got %d want %d (%s)", row.name, actor, res.Code, row.want[i], res.Raw)
			}
			cells++
		}
	}
	if cells != 77 {
		t.Fatalf("matrix has %d cells, want 77", cells)
	}
}

// TestOrderListsAreScoped checks what each role sees in GET /v1/orders.
func TestOrderListsAreScoped(t *testing.T) {
	s := newTestServer(t, nil)
	a, b := s.token(almaz), s.token(bereket)
	kat, y, courier := s.token(kategna), s.token(yod), s.token(rider)

	o1 := s.placeOrder(a, "Kitfo", 1)      // Kategna, stays placed
	o2 := s.placeOrder(b, "Derek Tibs", 1) // Yod, goes to ready
	for _, st := range []string{"accepted", "preparing", "ready"} {
		s.setStatus(y, o2, st)
	}

	ids := func(token string) string {
		res := s.call("GET", "/v1/orders", token, "")
		var list []struct {
			ID string `json:"id"`
		}
		res.decode(t, &list)
		var out []string
		for _, o := range list {
			out = append(out, o.ID)
		}
		return strings.Join(out, ",")
	}
	cases := map[string]struct{ token, want string }{
		"customer A":     {a, o1},
		"customer B":     {b, o2},
		"kategna":        {kat, o1},
		"yod":            {y, o2},
		"courier (open)": {courier, o2},
	}
	for name, c := range cases {
		if got := ids(c.token); got != c.want {
			t.Errorf("%s sees %q, want %q", name, got, c.want)
		}
	}

	// Once another courier would claim it, it leaves the open pool; here
	// the same courier claims it and keeps seeing it.
	s.setStatus(courier, o2, "picked_up")
	if got := ids(courier); got != o2 {
		t.Fatalf("claiming courier lost the order: %q", got)
	}
}
