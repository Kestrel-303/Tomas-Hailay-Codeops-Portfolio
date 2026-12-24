package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestHubFanOutAndUnsubscribe(t *testing.T) {
	h := NewHub(4)
	a, stopA := h.Subscribe("ord_1")
	b, stopB := h.Subscribe("ord_1")
	other, stopO := h.Subscribe("ord_2")
	defer stopO()
	h.Publish(Event{OrderID: "ord_1", Status: "accepted"})
	if (<-a).Status != "accepted" || (<-b).Status != "accepted" {
		t.Fatal("fan-out failed")
	}
	select {
	case e := <-other:
		t.Fatalf("wrong order got %+v", e)
	default:
	}
	stopA()
	stopA() // safe twice
	if _, ok := <-a; ok {
		t.Fatal("channel not closed after unsubscribe")
	}
	if h.Subscribers("ord_1") != 1 {
		t.Fatalf("subscribers %d", h.Subscribers("ord_1"))
	}
	stopB()
	if h.Subscribers("ord_1") != 0 {
		t.Fatal("empty order not cleaned up")
	}
}

func TestHubDropsForSlowSubscriber(t *testing.T) {
	h := NewHub(1)
	_, stop := h.Subscribe("ord_1")
	defer stop()
	h.Publish(Event{OrderID: "ord_1", Status: "accepted"})
	h.Publish(Event{OrderID: "ord_1", Status: "preparing"})
	if h.Dropped() != 1 {
		t.Fatalf("dropped %d", h.Dropped())
	}
}

func TestHubClose(t *testing.T) {
	h := NewHub(1)
	ch, _ := h.Subscribe("ord_1")
	h.Close()
	h.Close()
	if _, ok := <-ch; ok {
		t.Fatal("not closed")
	}
	late, _ := h.Subscribe("ord_1")
	if _, ok := <-late; ok {
		t.Fatal("subscribe after close should get a closed channel")
	}
}

// testAuthorizer accepts "Bearer good" for ord_1 only.
func testAuthorizer(r *http.Request, id string) (Event, error) {
	if r.Header.Get("Authorization") != "Bearer good" {
		return Event{}, ErrUnauthorized
	}
	if id != "ord_1" {
		return Event{}, ErrNotFound
	}
	return Event{OrderID: id, Status: "placed"}, nil
}

func newStreamServer(h *Hub) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("GET /orders/{id}/stream", Handler(h, testAuthorizer, Options{OriginPatterns: []string{"localhost:3000"}, PingInterval: 50 * time.Millisecond}))
	return httptest.NewServer(mux)
}

func dial(t *testing.T, srv *httptest.Server, path string, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path, &websocket.DialOptions{HTTPHeader: header})
}

func TestStreamSendsCurrentThenEventsThenCloses(t *testing.T) {
	h := NewHub(8)
	srv := newStreamServer(h)
	defer srv.Close()
	c, _, err := dial(t, srv, "/orders/ord_1/stream", http.Header{"Authorization": {"Bearer good"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var ev Event
	if err := wsjson.Read(ctx, c, &ev); err != nil || ev.Status != "placed" {
		t.Fatalf("first: %+v %v", ev, err)
	}
	for _, st := range []string{"accepted", "delivered"} {
		h.Publish(Event{OrderID: "ord_1", Status: st})
		if err := wsjson.Read(ctx, c, &ev); err != nil || ev.Status != st {
			t.Fatalf("%s: %+v %v", st, ev, err)
		}
	}
	_, _, err = c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("want normal closure after delivered, got %v", err)
	}
}

func TestStreamRefusesBeforeUpgrade(t *testing.T) {
	h := NewHub(1)
	srv := newStreamServer(h)
	defer srv.Close()
	cases := []struct {
		name   string
		path   string
		header http.Header
		want   int
	}{
		{"no token", "/orders/ord_1/stream", nil, 401},
		{"someone else's order", "/orders/ord_2/stream", http.Header{"Authorization": {"Bearer good"}}, 404},
		{"bad origin", "/orders/ord_1/stream", http.Header{"Authorization": {"Bearer good"}, "Origin": {"https://evil.example"}}, 403},
	}
	for _, c := range cases {
		_, resp, err := dial(t, srv, c.path, c.header)
		if err == nil || resp == nil || resp.StatusCode != c.want {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Errorf("%s: got %d (%v), want %d", c.name, code, err, c.want)
		}
	}
	// A plain GET without the upgrade headers gets 426 from Accept.
	req, _ := http.NewRequest("GET", srv.URL+"/orders/ord_1/stream", nil)
	req.Header.Set("Authorization", "Bearer good")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("plain GET: %d", resp.StatusCode)
	}
	if h.Subscribers("ord_1") != 0 {
		t.Fatal("refused connections left subscriptions behind")
	}
}

func TestStreamClosesOnHubShutdown(t *testing.T) {
	h := NewHub(1)
	srv := newStreamServer(h)
	defer srv.Close()
	c, _, err := dial(t, srv, "/orders/ord_1/stream", http.Header{"Authorization": {"Bearer good"}, "Origin": {"http://localhost:3000"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var ev Event
	if err := wsjson.Read(ctx, c, &ev); err != nil {
		t.Fatal(err)
	}
	h.Close()
	_, _, err = c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("want going away, got %v", err)
	}
}
