// Package jobs runs background work: a fixed pool of workers reading a
// buffered queue, and tickers for periodic sweeps.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Job is one unit of background work.
type Job struct {
	Name string
	Run  func(ctx context.Context) error
}

// Errors from Submit.
var (
	ErrQueueFull = errors.New("jobs: queue is full")
	ErrClosed    = errors.New("jobs: pool is shut down")
)

// Stats counts what the pool has done.
type Stats struct {
	Processed int64 `json:"processed"`
	Failed    int64 `json:"failed"`
	Panicked  int64 `json:"panicked"`
	Queued    int   `json:"queued"`
}

// Pool runs jobs on a fixed number of goroutines. The queue is bounded,
// so a burst of work is refused (ErrQueueFull) instead of piling up in
// memory until the process dies.
type Pool struct {
	queue     chan Job
	log       *slog.Logger
	wg        sync.WaitGroup
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.RWMutex
	closed    bool
	processed atomic.Int64
	failed    atomic.Int64
	panicked  atomic.Int64
}

// NewPool starts workers goroutines with a queue of size queueSize.
func NewPool(workers, queueSize int, log *slog.Logger) *Pool {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pool{queue: make(chan Job, queueSize), log: log, ctx: ctx, cancel: cancel}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

// Submit queues a job without blocking.
func (p *Pool) Submit(j Job) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return ErrClosed
	}
	select {
	case p.queue <- j:
		return nil
	default:
		return ErrQueueFull
	}
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for j := range p.queue {
		p.run(j)
	}
}

func (p *Pool) run(j Job) {
	defer func() {
		if v := recover(); v != nil {
			p.panicked.Add(1)
			p.log.Error("job panicked", "job", j.Name, "panic", fmt.Sprint(v))
		}
	}()
	if err := j.Run(p.ctx); err != nil {
		p.failed.Add(1)
		p.log.Warn("job failed", "job", j.Name, "err", err.Error())
		return
	}
	p.processed.Add(1)
}

// Shutdown stops accepting jobs and waits for the queue to drain. If ctx
// ends first, running jobs are cancelled and Shutdown returns ctx's error.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.queue)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
		p.cancel()
		return nil
	case <-ctx.Done():
		p.cancel()
		<-done
		return ctx.Err()
	}
}

// Stats returns current counters.
func (p *Pool) Stats() Stats {
	return Stats{Processed: p.processed.Load(), Failed: p.failed.Load(), Panicked: p.panicked.Load(), Queued: len(p.queue)}
}

// Every runs fn every interval until stop is called. stop waits for a run
// in progress to finish, so after it returns fn is not running.
func Every(interval time.Duration, fn func(ctx context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				fn(ctx)
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}
