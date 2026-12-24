package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"addiseats/day64to69/internal/realtime"
)

// syncBuffer lets the server goroutines and the test share a log buffer.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDemoEndToEnd(t *testing.T) {
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, slog.New(slog.NewJSONHandler(logs, nil)), "0", t.TempDir(), ready) }()
	addr := strings.Replace(<-ready, "[::]", "127.0.0.1", 1)
	base := "http://" + addr

	// Upload a real PNG.
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("image", "kitfo.png")
	fw.Write(img.Bytes())
	mw.Close()
	resp, err := http.Post(base+"/dishes/dsh_kitfo/image", mw.FormDataContentType(), &form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("upload: %d", resp.StatusCode)
	}

	// Watch the order, then change its status.
	dctx, dcancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr+"/orders/ord_demo1/stream", &websocket.DialOptions{HTTPHeader: http.Header{"X-Demo-Customer": {"almaz"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	var ev realtime.Event
	if err := wsjson.Read(dctx, c, &ev); err != nil || ev.Status != "placed" {
		t.Fatalf("initial: %+v %v", ev, err)
	}
	resp, err = http.Post(base+"/orders/ord_demo1/status", "application/json", strings.NewReader(`{"status":"accepted"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := wsjson.Read(dctx, c, &ev); err != nil || ev.Status != "accepted" {
		t.Fatalf("pushed: %+v %v", ev, err)
	}

	resp, err = http.Post(base+"/complaints", "application/json", strings.NewReader(`{"text":"I was charged twice"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("complaint: %d", resp.StatusCode)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	last := -1
	for _, step := range []string{`"step":"http"`, `"step":"hub"`, `"step":"tickers"`, `"step":"pool"`, `"step":"outbox"`} {
		i := strings.Index(out, step)
		if i < 0 || i < last {
			t.Fatalf("shutdown step %s missing or out of order:\n%s", step, out)
		}
		last = i
	}
	if !strings.Contains(out, `"subject":"Your order is accepted"`) {
		t.Fatalf("status notification was not delivered by shutdown:\n%s", out)
	}
}
