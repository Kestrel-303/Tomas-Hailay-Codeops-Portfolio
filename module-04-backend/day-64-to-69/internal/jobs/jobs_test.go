package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestPoolRunsEveryJob(t *testing.T) {
	p := NewPool(4, 100, quiet)
	var n atomic.Int32
	for i := 0; i < 100; i++ {
		if err := p.Submit(Job{Name: "count", Run: func(context.Context) error { n.Add(1); return nil }}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 100 || p.Stats().Processed != 100 {
		t.Fatalf("ran %d, stats %+v", n.Load(), p.Stats())
	}
	if err := p.Submit(Job{Name: "late", Run: func(context.Context) error { return nil }}); !errors.Is(err, ErrClosed) {
		t.Fatalf("want ErrClosed, got %v", err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal("second shutdown should be a no-op")
	}
}

func TestPoolQueueFull(t *testing.T) {
	p := NewPool(1, 1, quiet)
	release := make(chan struct{})
	started := make(chan struct{})
	block := Job{Name: "block", Run: func(context.Context) error { close(started); <-release; return nil }}
	if err := p.Submit(block); err != nil {
		t.Fatal(err)
	}
	<-started // the worker holds the first job; the queue is empty again
	if err := p.Submit(Job{Name: "fills", Run: func(context.Context) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := p.Submit(Job{Name: "overflow", Run: func(context.Context) error { return nil }}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("want ErrQueueFull, got %v", err)
	}
	close(release)
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPoolCountsFailuresAndPanics(t *testing.T) {
	p := NewPool(2, 10, quiet)
	p.Submit(Job{Name: "fails", Run: func(context.Context) error { return errors.New("smtp down") }})
	p.Submit(Job{Name: "panics", Run: func(context.Context) error { panic("nil map") }})
	p.Submit(Job{Name: "works", Run: func(context.Context) error { return nil }})
	p.Shutdown(context.Background())
	s := p.Stats()
	if s.Failed != 1 || s.Panicked != 1 || s.Processed != 1 {
		t.Fatalf("stats %+v", s)
	}
}

func TestShutdownDeadlineCancelsRunningJobs(t *testing.T) {
	p := NewPool(1, 1, quiet)
	cancelled := make(chan struct{})
	started := make(chan struct{})
	p.Submit(Job{Name: "slow", Run: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}})
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("running job was not cancelled")
	}
}

func TestEvery(t *testing.T) {
	var n atomic.Int32
	stop := Every(5*time.Millisecond, func(context.Context) { n.Add(1) })
	deadline := time.Now().Add(2 * time.Second)
	for n.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	stop()
	after := n.Load()
	if after < 3 {
		t.Fatalf("ticked %d times", after)
	}
	time.Sleep(20 * time.Millisecond)
	if n.Load() != after {
		t.Fatal("ticker kept running after stop")
	}
}
