package notify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Entry states.
const (
	StatusPending = "pending"
	StatusSent    = "sent"
	StatusDead    = "dead"
)

// Entry is one message waiting in, or finished with, the outbox.
type Entry struct {
	ID          string
	Message     Message
	Status      string
	Attempts    int
	NextAttempt time.Time
	LastError   string
	CreatedAt   time.Time
}

// Outbox holds messages until they are delivered. Writing the order
// change and the outbox entry together means a status change is never
// saved without its notification; delivery happens later in Flush.
//
// A failed send is retried after base, 2*base, 4*base ... until
// maxAttempts, then the entry is marked dead for someone to look at.
type Outbox struct {
	mu          sync.Mutex
	entries     []*Entry
	notifier    Notifier
	maxAttempts int
	base        time.Duration
	now         func() time.Time
}

// NewOutbox builds an outbox that delivers through n.
func NewOutbox(n Notifier, maxAttempts int, base time.Duration, now func() time.Time) *Outbox {
	if now == nil {
		now = time.Now
	}
	return &Outbox{notifier: n, maxAttempts: maxAttempts, base: base, now: now}
}

// Enqueue stores a message for delivery and returns its entry ID.
func (o *Outbox) Enqueue(m Message) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	e := &Entry{ID: "msg_" + hex.EncodeToString(b), Message: m, Status: StatusPending, NextAttempt: o.now(), CreatedAt: o.now()}
	o.mu.Lock()
	o.entries = append(o.entries, e)
	o.mu.Unlock()
	return e.ID
}

// FlushResult counts what one Flush did.
type FlushResult struct {
	Sent, Retried, Dead int
}

// Flush tries every pending entry that is due. Sends happen outside the
// lock so Enqueue never waits on the mail server.
func (o *Outbox) Flush(ctx context.Context) FlushResult {
	now := o.now()
	o.mu.Lock()
	var due []*Entry
	for _, e := range o.entries {
		if e.Status == StatusPending && !e.NextAttempt.After(now) {
			due = append(due, e)
		}
	}
	o.mu.Unlock()

	var res FlushResult
	for _, e := range due {
		if ctx.Err() != nil {
			break
		}
		err := o.notifier.Send(ctx, e.Message)
		o.mu.Lock()
		e.Attempts++
		switch {
		case err == nil:
			e.Status = StatusSent
			e.LastError = ""
			res.Sent++
		case e.Attempts >= o.maxAttempts:
			e.Status = StatusDead
			e.LastError = err.Error()
			res.Dead++
		default:
			e.LastError = err.Error()
			e.NextAttempt = o.now().Add(o.base << (e.Attempts - 1))
			res.Retried++
		}
		o.mu.Unlock()
	}
	o.prune(now)
	return res
}

// prune drops sent entries after an hour so memory stays bounded. Dead
// entries stay until someone deals with them.
func (o *Outbox) prune(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	kept := o.entries[:0]
	for _, e := range o.entries {
		if e.Status == StatusSent && now.Sub(e.CreatedAt) > time.Hour {
			continue
		}
		kept = append(kept, e)
	}
	o.entries = kept
}

// Counts returns how many entries are in each state.
func (o *Outbox) Counts() map[string]int {
	o.mu.Lock()
	defer o.mu.Unlock()
	c := map[string]int{StatusPending: 0, StatusSent: 0, StatusDead: 0}
	for _, e := range o.entries {
		c[e.Status]++
	}
	return c
}

// Dead returns copies of the dead entries.
func (o *Outbox) Dead() []Entry {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []Entry
	for _, e := range o.entries {
		if e.Status == StatusDead {
			out = append(out, *e)
		}
	}
	return out
}
