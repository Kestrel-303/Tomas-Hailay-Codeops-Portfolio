package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Errors an Authorizer returns to refuse a connection before upgrade.
var (
	ErrUnauthorized = errors.New("realtime: not signed in")
	ErrNotFound     = errors.New("realtime: order not found")
)

// Authorizer decides, from the plain HTTP request, whether the caller may
// watch orderID, and returns the order's current status. It runs before
// the upgrade: once a connection is a WebSocket there is no status code
// left to refuse it with.
type Authorizer func(r *http.Request, orderID string) (Event, error)

// Options configures the stream handler.
type Options struct {
	// OriginPatterns are the browser origins allowed to connect, e.g.
	// "localhost:3000". Same-host requests are always allowed. An empty
	// list means only same-host browsers.
	OriginPatterns []string
	PingInterval   time.Duration
	WriteTimeout   time.Duration
}

// Handler streams status events for the order in the {id} path value.
func Handler(h *Hub, authorize Authorizer, opt Options) http.Handler {
	if opt.PingInterval <= 0 {
		opt.PingInterval = 25 * time.Second
	}
	if opt.WriteTimeout <= 0 {
		opt.WriteTimeout = 5 * time.Second
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orderID := r.PathValue("id")
		// Subscribe before reading the current status so no event can slip
		// between the snapshot and the subscription.
		events, unsubscribe := h.Subscribe(orderID)
		defer unsubscribe()

		current, err := authorize(r, orderID)
		switch {
		case errors.Is(err, ErrUnauthorized):
			refuse(w, http.StatusUnauthorized, "unauthorized", "sign in to watch this order")
			return
		case errors.Is(err, ErrNotFound):
			refuse(w, http.StatusNotFound, "not_found", "order not found")
			return
		case err != nil:
			refuse(w, http.StatusInternalServerError, "internal", "could not open the stream")
			return
		}

		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: opt.OriginPatterns})
		if err != nil {
			return // Accept already answered (403 for a bad origin, 426 for a non-upgrade)
		}
		defer c.CloseNow()

		// The stream is one-way. CloseRead handles control frames and
		// cancels ctx when the client goes away.
		ctx := c.CloseRead(r.Context())
		if err := write(ctx, c, opt.WriteTimeout, current); err != nil {
			return
		}
		ping := time.NewTicker(opt.PingInterval)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					c.Close(websocket.StatusGoingAway, "server shutting down")
					return
				}
				if err := write(ctx, c, opt.WriteTimeout, ev); err != nil {
					return
				}
				if ev.Status == "delivered" || ev.Status == "cancelled" {
					c.Close(websocket.StatusNormalClosure, "order finished")
					return
				}
			case <-ping.C:
				pctx, cancel := context.WithTimeout(ctx, opt.WriteTimeout)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					return
				}
			}
		}
	})
}

func write(ctx context.Context, c *websocket.Conn, timeout time.Duration, ev Event) error {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return wsjson.Write(wctx, c, ev)
}

func refuse(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": map[string]string{"code": code, "message": msg}})
}
