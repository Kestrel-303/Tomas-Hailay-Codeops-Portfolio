package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/store"
)

type reply struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *errorBody      `json:"error"`
}

func newTestServer() http.Handler {
	fixed := func() time.Time { return time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC) }
	return New(store.NewMemory(menu.Seed()), fixed).Routes()
}

func do(t *testing.T, h http.Handler, method, path, body string) (*httptest.ResponseRecorder, reply) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var r reply
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("bad json: %v: %s", err, rec.Body)
		}
	}
	return rec, r
}

func TestHealth(t *testing.T) {
	rec, r := do(t, newTestServer(), "GET", "/health", "")
	if rec.Code != 200 || !r.OK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestMenu(t *testing.T) {
	h := newTestServer()
	_, r := do(t, h, "GET", "/menu?category=drinks", "")
	var dishes []menu.Dish
	if err := json.Unmarshal(r.Data, &dishes); err != nil {
		t.Fatal(err)
	}
	if len(dishes) != 2 {
		t.Fatalf("want 2 drinks, got %d", len(dishes))
	}
	if rec, _ := do(t, h, "GET", "/menu/dsh_kitfo", ""); rec.Code != 200 {
		t.Fatalf("got %d", rec.Code)
	}
	rec, r := do(t, h, "GET", "/menu/dsh_missing", "")
	if rec.Code != 404 || r.OK || r.Error.Code != "not_found" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestOrderRoundTrip(t *testing.T) {
	h := newTestServer()
	rec, r := do(t, h, "POST", "/orders", `{"items":[{"dish_id":"dsh_kitfo","quantity":2}]}`)
	if rec.Code != 201 {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	var created struct {
		ID    string `json:"id"`
		Total int64  `json:"total_santim"`
	}
	if err := json.Unmarshal(r.Data, &created); err != nil {
		t.Fatal(err)
	}
	if created.Total != 82100 {
		t.Fatalf("want 82100 santim, got %d", created.Total)
	}
	if loc := rec.Header().Get("Location"); loc != "/orders/"+created.ID {
		t.Fatalf("bad Location %q", loc)
	}
	if rec, _ := do(t, h, "GET", "/orders/"+created.ID, ""); rec.Code != 200 {
		t.Fatalf("got %d", rec.Code)
	}
	if rec, _ := do(t, h, "GET", "/orders/ord_missing", ""); rec.Code != 404 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestOrderRejectsBadInput(t *testing.T) {
	h := newTestServer()
	for _, body := range []string{`not json`, `{"items":[]}`, `{"items":[{"dish_id":"dsh_tej","quantity":1}]}`} {
		rec, r := do(t, h, "POST", "/orders", body)
		if rec.Code != 400 || r.OK {
			t.Fatalf("%s: got %d", body, rec.Code)
		}
	}
}

func TestWrongMethodIs405(t *testing.T) {
	rec, _ := do(t, newTestServer(), "DELETE", "/menu", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d", rec.Code)
	}
}
