package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"addiseats/day57to63/internal/auth"
)

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	s := newTestServer(t, nil)
	for _, path := range []string{"/v1/health", "/v1/nowhere", "/v1/me"} {
		res := s.call("GET", path, "", "")
		for k, want := range map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"X-Frame-Options":         "DENY",
			"Referrer-Policy":         "no-referrer",
			"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
			"Cache-Control":           "no-store",
		} {
			if got := res.Header.Get(k); got != want {
				t.Errorf("%s %s = %q", path, k, got)
			}
		}
		if res.Header.Get("Strict-Transport-Security") != "" {
			t.Errorf("HSTS should be production-only")
		}
	}
}

func TestCORSAllowlist(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("GET", "/v1/health", "", "", "Origin: http://localhost:3000")
	if res.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("allowed origin not echoed: %v", res.Header)
	}
	res = s.call("GET", "/v1/health", "", "", "Origin: https://evil.example")
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("evil origin echoed")
	}
	res = s.call("OPTIONS", "/v1/orders", "", "", "Origin: http://localhost:3000", "Access-Control-Request-Method: POST")
	if res.Code != 204 || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %d %v", res.Code, res.Header)
	}
	res = s.call("OPTIONS", "/v1/orders", "", "", "Origin: https://evil.example", "Access-Control-Request-Method: POST")
	if res.Code != 403 {
		t.Fatalf("evil preflight: %d", res.Code)
	}
}

func TestGlobalRateLimit(t *testing.T) {
	s := newTestServer(t, map[string]string{"RATE_LIMIT_RPS": "1", "RATE_LIMIT_BURST": "3"})
	codes := []int{}
	for i := 0; i < 5; i++ {
		codes = append(codes, s.call("GET", "/v1/health", "", "").Code)
	}
	if codes[2] != 200 || codes[3] != 429 {
		t.Fatalf("codes %v", codes)
	}
	res := s.call("GET", "/v1/health", "", "")
	if res.Err.Code != "rate_limited" || res.Header.Get("Retry-After") == "" {
		t.Fatalf("429 body: %s %v", res.Raw, res.Header)
	}
}

func TestAuthRoutesHaveStricterLimit(t *testing.T) {
	s := newTestServer(t, map[string]string{"AUTH_RATE_LIMIT_PER_MIN": "3"})
	var last result
	for i := 0; i < 4; i++ {
		last = s.call("POST", "/v1/auth/login", "", `{"email":"almaz@addiseats.test","password":"wrong-wrong-wrong"}`)
	}
	if last.Code != 429 {
		t.Fatalf("4th login: %d", last.Code)
	}
	if res := s.call("GET", "/v1/dishes", "", ""); res.Code != 200 {
		t.Fatalf("non-auth route throttled: %d", res.Code)
	}
}

func TestBodyLimit(t *testing.T) {
	s := newTestServer(t, map[string]string{"MAX_BODY_BYTES": "1024"})
	big := `{"email":"` + strings.Repeat("a", 2000) + `@x.test","password":"x"}`
	res := s.call("POST", "/v1/auth/login", "", big)
	if res.Code != 413 || res.Err.Code != "body_too_large" {
		t.Fatalf("declared length: %d %s", res.Code, res.Raw)
	}
	// Same body without Content-Length: MaxBytesReader stops the read.
	req := httptest.NewRequest("POST", "/v1/auth/login", io.NopCloser(strings.NewReader(big)))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	if rec.Code != 413 {
		t.Fatalf("streamed body: %d %s", rec.Code, rec.Body)
	}
}

func TestRequestIDEchoedOrGenerated(t *testing.T) {
	s := newTestServer(t, nil)
	if got := s.call("GET", "/v1/health", "", "", "X-Request-ID: trace-1234abcd").Header.Get("X-Request-ID"); got != "trace-1234abcd" {
		t.Fatalf("not echoed: %q", got)
	}
	got := s.call("GET", "/v1/health", "", "", "X-Request-ID: bad id with spaces").Header.Get("X-Request-ID")
	if !strings.HasPrefix(got, "req_") {
		t.Fatalf("unsafe id kept: %q", got)
	}
}

func TestRecovererReturnsJSON500(t *testing.T) {
	s := newTestServer(t, nil)
	h := s.app.recoverer(s.app.requestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"code":"internal"`) || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(s.logs.String(), `"panic":"boom"`) {
		t.Fatalf("panic not logged: %s", s.logs)
	}
}

func TestTokensRejected(t *testing.T) {
	s := newTestServer(t, nil)
	other, _ := auth.NewIssuer([]byte("another-secret-another-secret-123"), time.Minute, nil)
	forged, _ := other.Issue("usr_x", "admin", "")
	past := time.Now().Add(-time.Hour)
	expiredIss, _ := auth.NewIssuer([]byte(testSecret), time.Minute, func() time.Time { return past })
	expired, _ := expiredIss.Issue("usr_x", "admin", "")
	for name, tok := range map[string]string{"forged": forged, "expired": expired, "garbage": "abc"} {
		res := s.call("GET", "/v1/me", tok, "")
		if res.Code != 401 || res.Header.Get("WWW-Authenticate") == "" {
			t.Errorf("%s: %d", name, res.Code)
		}
	}
	if res := s.call("GET", "/v1/me", "", "", "Authorization: Basic dXNlcjpwYXNz"); res.Code != 401 {
		t.Fatalf("basic auth: %d", res.Code)
	}
}

func TestLogsAreJSONSnakeCaseAndRedacted(t *testing.T) {
	var buf bytes.Buffer
	l := newLogger(&buf, 0)
	l.Info("check", "password", "hunter2", "refresh_token", "abc", "Authorization", "Bearer x", "user_id", "usr_1")
	out := buf.String()
	for _, secret := range []string{"hunter2", `"abc"`, "Bearer x"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secret leaked: %s", out)
		}
	}
	if !strings.Contains(out, `"user_id":"usr_1"`) {
		t.Fatalf("normal attr lost: %s", out)
	}

	s := newTestServer(t, nil)
	s.call("POST", "/v1/auth/login", "", `{"email":"almaz@addiseats.test","password":"`+demoPassword+`"}`)
	s.call("GET", "/v1/dishes?q=secret-query", "", "")
	logs := s.logs.String()
	if strings.Contains(logs, demoPassword) || strings.Contains(logs, "secret-query") {
		t.Fatalf("password or query string reached the log: %s", logs)
	}
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		for k := range m {
			if k != strings.ToLower(k) || strings.Contains(k, "-") {
				t.Fatalf("key %q is not snake_case", k)
			}
		}
	}
}

func TestLimiterSweep(t *testing.T) {
	l := newIPLimiter(1, 1)
	now := time.Now()
	l.allow("10.0.0.1", now.Add(-time.Hour))
	l.allow("10.0.0.2", now)
	if n := l.sweep(now, 10*time.Minute); n != 1 {
		t.Fatalf("swept %d", n)
	}
}

func TestConfig(t *testing.T) {
	base := map[string]string{}
	if _, warn, err := loadConfig(func(k string) string { return base[k] }); err != nil || len(warn) != 1 {
		t.Fatalf("dev defaults: %v %v", err, warn)
	}
	bad := []map[string]string{
		{"APP_ENV": "production"},
		{"APP_ENV": "production", "JWT_SECRET": testSecret, "SEED_DEMO_DATA": "true"},
		{"APP_ENV": "production", "JWT_SECRET": testSecret, "BCRYPT_COST": "4"},
		{"JWT_SECRET": "short"},
		{"CORS_ALLOWED_ORIGINS": "*"},
		{"CORS_ALLOWED_ORIGINS": "localhost:3000"},
		{"PORT": "99999"},
		{"RATE_LIMIT_RPS": "0"},
		{"ACCESS_TOKEN_TTL": "2h", "REFRESH_TOKEN_TTL": "1h"},
		{"LOG_LEVEL": "loud"},
		{"MAX_BODY_BYTES": "10"},
	}
	for _, env := range bad {
		if _, _, err := loadConfig(func(k string) string { return env[k] }); err == nil {
			t.Errorf("accepted %v", env)
		}
	}
	prod := map[string]string{"APP_ENV": "production", "JWT_SECRET": testSecret}
	cfg, _, err := loadConfig(func(k string) string { return prod[k] })
	if err != nil || cfg.SeedDemo {
		t.Fatalf("production: %v seed=%v", err, cfg.SeedDemo)
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	var out bytes.Buffer
	go func() {
		done <- run(ctx, testEnv(map[string]string{"PORT": "0", "SEED_DEMO_DATA": "false"}), &out, ready)
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("run exited: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start")
	}
	resp, err := http.Get("http://" + strings.Replace(addr, "[::]", "127.0.0.1", 1) + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("health: %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown hung")
	}
}
