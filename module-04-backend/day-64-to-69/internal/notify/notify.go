// Package notify sends customer and staff notifications. Handlers never
// send directly: they put a message in the outbox, and a background job
// delivers it with retries, so a slow mail server never slows a request
// and a failed send is retried instead of lost.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Message is one notification.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Notifier delivers a message.
type Notifier interface {
	Send(ctx context.Context, m Message) error
}

// LogNotifier writes messages to the log. It is the development default
// and what tests use.
type LogNotifier struct {
	Log *slog.Logger
}

// Send logs the message. The body is left out because it may contain
// personal details.
func (n LogNotifier) Send(ctx context.Context, m Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n.Log.Info("notification", "to", MaskEmail(m.To), "subject", m.Subject, "body_bytes", len(m.Body))
	return nil
}

// MaskEmail keeps the first letter and the domain: a***@example.com.
func MaskEmail(addr string) string {
	local, domain, ok := strings.Cut(addr, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + "***@" + domain
}

// ErrHeaderInjection is returned when a header value contains a line
// break, which would let the value add its own headers or recipients.
var ErrHeaderInjection = errors.New("notify: header value contains a line break")

// SMTPNotifier sends mail through an SMTP server with PLAIN auth.
type SMTPNotifier struct {
	Addr     string // host:port
	From     string
	Username string
	Password string
	Timeout  time.Duration
	// send is smtp.SendMail; tests replace it.
	send func(addr string, a smtp.Auth, from string, to []string, msg []byte) error
}

// NewSMTPNotifier builds a notifier for host:port.
func NewSMTPNotifier(addr, from, username, password string) *SMTPNotifier {
	return &SMTPNotifier{Addr: addr, From: from, Username: username, Password: password, Timeout: 10 * time.Second, send: smtp.SendMail}
}

// Send formats an RFC 5322 message and hands it to the server. net/smtp
// has no context support, so the send runs in a goroutine and Send stops
// waiting when ctx ends or the timeout passes.
func (n *SMTPNotifier) Send(ctx context.Context, m Message) error {
	for _, v := range []string{n.From, m.To, m.Subject} {
		if strings.ContainsAny(v, "\r\n") {
			return ErrHeaderInjection
		}
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		n.From, m.To, m.Subject, strings.ReplaceAll(m.Body, "\n", "\r\n"))
	var a smtp.Auth
	if n.Username != "" {
		host, _, err := net.SplitHostPort(n.Addr)
		if err != nil {
			return err
		}
		a = smtp.PlainAuth("", n.Username, n.Password, host)
	}
	ctx, cancel := context.WithTimeout(ctx, n.Timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- n.send(n.Addr, a, n.From, []string{m.To}, []byte(msg)) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
