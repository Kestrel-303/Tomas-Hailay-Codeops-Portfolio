// Package realtime pushes order status changes to connected clients over
// WebSockets.
package realtime

import (
	"sync"
	"sync/atomic"
	"time"
)

// Event is one status change for one order.
type Event struct {
	OrderID string    `json:"order_id"`
	Status  string    `json:"status"`
	At      time.Time `json:"at"`
}

// Hub fans events out to subscribers of each order. It lives in one
// process: with several API instances behind a load balancer, events
// would need a shared broker (Redis pub/sub, NATS) instead.
type Hub struct {
	mu      sync.Mutex
	subs    map[string]map[chan Event]struct{}
	buffer  int
	closed  bool
	dropped atomic.Int64
}

// NewHub builds a hub whose subscriber channels hold buffer events.
func NewHub(buffer int) *Hub {
	return &Hub{subs: make(map[string]map[chan Event]struct{}), buffer: buffer}
}

// Subscribe returns a channel of events for orderID and a function that
// unsubscribes. After Close the channel is closed.
func (h *Hub) Subscribe(orderID string) (<-chan Event, func()) {
	ch := make(chan Event, h.buffer)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	if h.subs[orderID] == nil {
		h.subs[orderID] = make(map[chan Event]struct{})
	}
	h.subs[orderID][ch] = struct{}{}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, ok := h.subs[orderID][ch]; ok {
				delete(h.subs[orderID], ch)
				if len(h.subs[orderID]) == 0 {
					delete(h.subs, orderID)
				}
				close(ch)
			}
		})
	}
}

// Publish sends e to every subscriber of its order without blocking. A
// subscriber whose buffer is full misses the event (counted in Dropped)
// rather than stalling the order update that published it.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[e.OrderID] {
		select {
		case ch <- e:
		default:
			h.dropped.Add(1)
		}
	}
}

// Subscribers counts open subscriptions for an order.
func (h *Hub) Subscribers(orderID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[orderID])
}

// Dropped counts events lost to full buffers.
func (h *Hub) Dropped() int64 { return h.dropped.Load() }

// Close ends every subscription. Connected handlers see their channel
// close and send a normal close frame. Used during shutdown.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for id, set := range h.subs {
		for ch := range set {
			close(ch)
		}
		delete(h.subs, id)
	}
}
