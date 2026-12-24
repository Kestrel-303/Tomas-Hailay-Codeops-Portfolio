// Command api is the Days 57–63 Addis Eats API: versioned REST routes,
// validation, JWT auth with refresh rotation, RBAC with ownership checks
// and the security middleware.
//
//	go run ./cmd/api
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/time/rate"

	"addiseats/day57to63/internal/auth"
	"addiseats/day57to63/internal/menu"
	"addiseats/day57to63/internal/order"
	"addiseats/day57to63/internal/user"
)

// app holds every dependency the handlers share. It is built once in
// newApp and never changed afterwards.
type app struct {
	cfg         config
	log         *slog.Logger
	users       user.Store
	menu        menu.Store
	orders      order.Store
	hasher      *auth.Hasher
	tokens      *auth.Issuer
	refresh     *auth.RefreshStore
	limiter     *ipLimiter
	authLimiter *ipLimiter
	now         func() time.Time
	started     time.Time
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout, nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run wires the app, serves until ctx is cancelled, then shuts down. If
// ready is not nil it receives the listening address.
func run(ctx context.Context, getenv func(string) string, out io.Writer, ready chan<- string) error {
	cfg, warnings, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(out, cfg.LogLevel)
	for _, w := range warnings {
		logger.Warn(w)
	}
	a, err := newApp(cfg, logger)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           a.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	sweepCtx, stopSweep := context.WithCancel(ctx)
	defer stopSweep()
	go a.sweepLoop(sweepCtx, time.Minute)

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String(), "env", cfg.Env)
	if ready != nil {
		ready <- ln.Addr().String()
	}

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("stopped")
	return nil
}

func newApp(cfg config, logger *slog.Logger) (*app, error) {
	hasher, err := auth.NewHasher(cfg.BcryptCost)
	if err != nil {
		return nil, err
	}
	now := func() time.Time { return time.Now().UTC() }
	issuer, err := auth.NewIssuer(cfg.JWTSecret, cfg.AccessTTL, now)
	if err != nil {
		return nil, err
	}
	a := &app{
		cfg:         cfg,
		log:         logger,
		users:       user.NewMemory(),
		menu:        menu.NewMemory(),
		orders:      order.NewMemory(),
		hasher:      hasher,
		tokens:      issuer,
		refresh:     auth.NewRefreshStore(cfg.RefreshTTL, now),
		limiter:     newIPLimiter(rate.Limit(cfg.RateRPS), cfg.RateBurst),
		authLimiter: newIPLimiter(rate.Every(time.Minute/time.Duration(cfg.AuthPerMinute)), cfg.AuthPerMinute),
		now:         now,
		started:     now(),
	}
	if cfg.SeedDemo {
		if err := a.seedDemo(); err != nil {
			return nil, err
		}
		logger.Warn("demo data loaded", "accounts", len(demoAccounts))
	}
	return a, nil
}

// sweepLoop clears idle rate-limit buckets and expired refresh tokens.
func (a *app) sweepLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := a.now()
			n := a.limiter.sweep(now, 10*time.Minute) + a.authLimiter.sweep(now, 10*time.Minute)
			m := a.refresh.Sweep()
			a.log.Debug("sweep", "limiter_entries", n, "refresh_tokens", m)
		}
	}
}
