package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/smtp"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLogNotifierMasksAddressAndSkipsBody(t *testing.T) {
	var buf bytes.Buffer
	n := LogNotifier{Log: slog.New(slog.NewJSONHandler(&buf, nil))}
	if err := n.Send(context.Background(), Message{To: "almaz@addiseats.test", Subject: "Order ready", Body: "secret address"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `"to":"a***@addiseats.test"`) || strings.Contains(out, "secret address") {
		t.Fatalf("log: %s", out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := n.Send(ctx, Message{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func TestSMTPNotifierFormatsMessage(t *testing.T) {
	var gotTo []string
	var gotMsg string
	n := NewSMTPNotifier("mail.example.test:587", "orders@addiseats.test", "user", "pass")
	n.send = func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
		gotTo, gotMsg = to, string(msg)
		return nil
	}
	if err := n.Send(context.Background(), Message{To: "almaz@addiseats.test", Subject: "Ready", Body: "line one\nline two"}); err != nil {
		t.Fatal(err)
	}
	if len(gotTo) != 1 || gotTo[0] != "almaz@addiseats.test" {
		t.Fatalf("to: %v", gotTo)
	}
	for _, want := range []string{"Subject: Ready\r\n", "line one\r\nline two", "Content-Type: text/plain; charset=UTF-8"} {
		if !strings.Contains(gotMsg, want) {
			t.Fatalf("message missing %q:\n%s", want, gotMsg)
		}
	}
}

func TestSMTPNotifierBlocksHeaderInjection(t *testing.T) {
	n := NewSMTPNotifier("mail.example.test:587", "orders@addiseats.test", "", "")
	n.send = func(string, smtp.Auth, string, []string, []byte) error { t.Fatal("should not send"); return nil }
	for _, m := range []Message{
		{To: "a@x.test\r\nBcc: everyone@x.test", Subject: "hi"},
		{To: "a@x.test", Subject: "hi\nBcc: everyone@x.test"},
	} {
		if err := n.Send(context.Background(), m); !errors.Is(err, ErrHeaderInjection) {
			t.Fatalf("want ErrHeaderInjection, got %v", err)
		}
	}
}

func TestSMTPNotifierTimeout(t *testing.T) {
	n := NewSMTPNotifier("mail.example.test:25", "orders@addiseats.test", "", "")
	n.Timeout = 20 * time.Millisecond
	release := make(chan struct{})
	defer close(release)
	n.send = func(string, smtp.Auth, string, []string, []byte) error { <-release; return nil }
	if err := n.Send(context.Background(), Message{To: "a@x.test", Subject: "s"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
}

// flaky fails the first n sends to each address.
type flaky struct {
	mu    sync.Mutex
	fails map[string]int
	sent  []string
}

func (f *flaky) Send(_ context.Context, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails[m.To] > 0 {
		f.fails[m.To]--
		return errors.New("smtp: 451 try again later")
	}
	f.sent = append(f.sent, m.To)
	return nil
}

func TestOutboxRetriesWithBackoffThenDeadLetters(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	n := &flaky{fails: map[string]int{"retry@x.test": 1, "broken@x.test": 99}}
	o := NewOutbox(n, 3, time.Minute, clock)
	o.Enqueue(Message{To: "ok@x.test"})
	o.Enqueue(Message{To: "retry@x.test"})
	o.Enqueue(Message{To: "broken@x.test"})

	if r := o.Flush(context.Background()); r != (FlushResult{Sent: 1, Retried: 2}) {
		t.Fatalf("first flush: %+v", r)
	}
	// Nothing is due yet: backoff is one minute after the first failure.
	if r := o.Flush(context.Background()); r != (FlushResult{}) {
		t.Fatalf("flush before backoff: %+v", r)
	}
	now = now.Add(time.Minute)
	if r := o.Flush(context.Background()); r != (FlushResult{Sent: 1, Retried: 1}) {
		t.Fatalf("second flush: %+v", r)
	}
	now = now.Add(90 * time.Second) // second backoff is 2 minutes
	if r := o.Flush(context.Background()); r != (FlushResult{}) {
		t.Fatalf("doubled backoff ignored: %+v", r)
	}
	now = now.Add(time.Minute)
	if r := o.Flush(context.Background()); r != (FlushResult{Dead: 1}) {
		t.Fatalf("third flush: %+v", r)
	}
	c := o.Counts()
	if c[StatusSent] != 2 || c[StatusDead] != 1 || c[StatusPending] != 0 {
		t.Fatalf("counts %v", c)
	}
	dead := o.Dead()
	if len(dead) != 1 || dead[0].Attempts != 3 || !strings.Contains(dead[0].LastError, "451") {
		t.Fatalf("dead %+v", dead)
	}
	now = now.Add(2 * time.Hour)
	o.Flush(context.Background())
	if c := o.Counts(); c[StatusSent] != 0 || c[StatusDead] != 1 {
		t.Fatalf("prune: %v", c)
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{"almaz@x.test": "a***@x.test", "nope": "***", "@x.test": "***"} {
		if got := MaskEmail(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
}
