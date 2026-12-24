package main

import (
	"io"
	"log/slog"
	"strings"
)

// sensitiveKeys are attribute names whose values never reach the log,
// whatever group they sit in.
var sensitiveKeys = map[string]bool{
	"password":      true,
	"token":         true,
	"access_token":  true,
	"refresh_token": true,
	"authorization": true,
	"cookie":        true,
	"secret":        true,
	"jwt_secret":    true,
}

const redacted = "[REDACTED]"

// newLogger returns a JSON logger that redacts sensitive attributes.
// Keys are snake_case throughout so log queries stay predictable.
func newLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if sensitiveKeys[strings.ToLower(a.Key)] {
				return slog.String(a.Key, redacted)
			}
			return a
		},
	}))
}
