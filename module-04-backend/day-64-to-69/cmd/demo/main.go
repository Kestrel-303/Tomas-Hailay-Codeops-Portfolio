// Command demo wires the Days 64–69 packages into one small server:
// image upload, status changes pushed over a WebSocket, notifications
// through the outbox and worker pool, and complaint classification.
//
//	go run ./cmd/demo
//
// Auth is out of scope here (Days 57–63 cover it); the stream checks an
// X-Demo-Customer header so the "authorise before upgrade" step is real.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"addiseats/day64to69/internal/ai"
	"addiseats/day64to69/internal/jobs"
	"addiseats/day64to69/internal/notify"
	"addiseats/day64to69/internal/realtime"
	"addiseats/day64to69/internal/storage"
)

type demoOrder struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Email    string `json:"email"`
	Status   string `json:"status"`
}

type server struct {
	log        *slog.Logger
	files      *storage.Local
	hub        *realtime.Hub
	outbox     *notify.Outbox
	pool       *jobs.Pool
	classifier ai.Classifier

	mu         sync.Mutex
	orders     map[string]*demoOrder
	dishImages map[string]string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, logger, envOr("PORT", "8081"), envOr("UPLOAD_DIR", "uploads"), nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func run(ctx context.Context, logger *slog.Logger, port, uploadDir string, ready chan<- string) error {
	files, err := storage.NewLocal(uploadDir)
	if err != nil {
		return err
	}
	s := &server{
		log:        logger,
		files:      files,
		hub:        realtime.NewHub(16),
		outbox:     notify.NewOutbox(notify.LogNotifier{Log: logger}, 5, 2*time.Second, nil),
		pool:       jobs.NewPool(4, 64, logger),
		classifier: ai.Stub{},
		orders: map[string]*demoOrder{
			"ord_demo1": {ID: "ord_demo1", Customer: "almaz", Email: "almaz@addiseats.test", Status: "placed"},
		},
		dishImages: map[string]string{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /dishes/{id}/image", s.uploadImage)
	mux.HandleFunc("GET /images/{key}", s.serveImage)
	mux.HandleFunc("POST /orders/{id}/status", s.setStatus)
	mux.Handle("GET /orders/{id}/stream", realtime.Handler(s.hub, s.authorizeStream, realtime.Options{OriginPatterns: []string{"localhost:3000"}}))
	mux.HandleFunc("POST /complaints", s.complaint)

	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	stopFlush := jobs.Every(time.Second, func(ctx context.Context) { s.outbox.Flush(ctx) })
	defer stopFlush()
	stopSweep := jobs.Every(10*time.Minute, func(context.Context) { s.sweep() })
	defer stopSweep()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	logger.Info("demo listening", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	// Shutdown order matters:
	//  1. stop taking HTTP requests and let in-flight ones finish
	//  2. close the hub so WebSocket clients get a "going away" close
	//  3. stop tickers so nothing new is scheduled
	//  4. drain the worker pool (it may still enqueue notifications)
	//  5. flush the outbox one last time
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	logger.Info("shutdown step", "step", "http")
	s.hub.Close()
	logger.Info("shutdown step", "step", "hub")
	stopFlush()
	stopSweep()
	logger.Info("shutdown step", "step", "tickers")
	if err := s.pool.Shutdown(shutdownCtx); err != nil {
		return err
	}
	logger.Info("shutdown step", "step", "pool")
	res := s.outbox.Flush(shutdownCtx)
	logger.Info("shutdown step", "step", "outbox", "sent", res.Sent)
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": map[string]string{"code": code, "message": msg}})
}

const maxImageBytes = 2 << 20

func (s *server) uploadImage(w http.ResponseWriter, r *http.Request) {
	f, _, cleanup, err := storage.FormFile(w, r, "image", maxImageBytes)
	defer cleanup()
	switch {
	case errors.Is(err, storage.ErrTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "too_large", "images are limited to 2 MB")
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "bad_upload", "send multipart/form-data with an image field")
		return
	}
	obj, err := storage.SaveImage(s.files, "dish", f, maxImageBytes)
	switch {
	case errors.Is(err, storage.ErrUnsupportedType):
		fail(w, http.StatusUnsupportedMediaType, "unsupported_type", "use JPEG, PNG or WebP")
		return
	case errors.Is(err, storage.ErrTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "too_large", "images are limited to 2 MB")
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, "internal", "could not store the image")
		return
	}
	s.mu.Lock()
	old := s.dishImages[r.PathValue("id")]
	s.dishImages[r.PathValue("id")] = obj.Key
	s.mu.Unlock()
	if old != "" {
		_ = s.files.Delete(old)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "data": map[string]string{"key": obj.Key, "url": "/images/" + obj.Key}})
}

func (s *server) serveImage(w http.ResponseWriter, r *http.Request) {
	f, obj, err := s.files.Open(r.PathValue("key"))
	if err != nil {
		fail(w, http.StatusNotFound, "not_found", "image not found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", obj.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, obj.Key, obj.ModTime, f)
}

// sweep deletes stored images no dish points to.
func (s *server) sweep() {
	s.mu.Lock()
	inUse := make(map[string]bool, len(s.dishImages))
	for _, k := range s.dishImages {
		inUse[k] = true
	}
	s.mu.Unlock()
	removed, err := s.files.SweepOrphans(func(k string) bool { return inUse[k] }, time.Hour, time.Now())
	if err != nil {
		s.log.Warn("orphan sweep", "err", err.Error())
		return
	}
	s.log.Info("orphan sweep", "removed", len(removed))
}

func (s *server) authorizeStream(r *http.Request, id string) (realtime.Event, error) {
	who := r.Header.Get("X-Demo-Customer")
	if who == "" {
		return realtime.Event{}, realtime.ErrUnauthorized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok || o.Customer != who {
		return realtime.Event{}, realtime.ErrNotFound
	}
	return realtime.Event{OrderID: id, Status: o.Status, At: time.Now().UTC()}, nil
}

func (s *server) setStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil || body.Status == "" {
		fail(w, http.StatusBadRequest, "bad_json", `send {"status": "..."}`)
		return
	}
	s.mu.Lock()
	o, ok := s.orders[r.PathValue("id")]
	if ok {
		o.Status = body.Status
	}
	var snapshot demoOrder
	if ok {
		snapshot = *o
	}
	s.mu.Unlock()
	if !ok {
		fail(w, http.StatusNotFound, "not_found", "order not found")
		return
	}
	s.hub.Publish(realtime.Event{OrderID: snapshot.ID, Status: snapshot.Status, At: time.Now().UTC()})
	// The notification goes through the pool so the request does not wait
	// for it; the job only enqueues, the outbox ticker delivers.
	err := s.pool.Submit(jobs.Job{Name: "notify-status", Run: func(context.Context) error {
		s.outbox.Enqueue(notify.Message{To: snapshot.Email, Subject: "Your order is " + snapshot.Status, Body: "Order " + snapshot.ID + " is now " + snapshot.Status + "."})
		return nil
	}})
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "busy", "try again shortly")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": snapshot})
}

func (s *server) complaint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", `send {"text": "..."}`)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	res, err := s.classifier.Classify(ctx, body.Text)
	if errors.Is(err, ai.ErrEmptyInput) {
		fail(w, http.StatusUnprocessableEntity, "validation_failed", "text is required")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "internal", "could not classify")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "data": res})
}
