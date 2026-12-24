package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"addiseats/day57to63/internal/menu"
)

const testSecret = "test-secret-test-secret-test-secret!"

// testEnv returns a getenv with fast, permissive defaults that a test can
// override.
func testEnv(over map[string]string) func(string) string {
	env := map[string]string{
		"JWT_SECRET":              testSecret,
		"BCRYPT_COST":             "4",
		"SEED_DEMO_DATA":          "true",
		"RATE_LIMIT_RPS":          "1000",
		"RATE_LIMIT_BURST":        "1000",
		"AUTH_RATE_LIMIT_PER_MIN": "1000",
		"LOG_LEVEL":               "info",
		"CORS_ALLOWED_ORIGINS":    "http://localhost:3000",
	}
	for k, v := range over {
		env[k] = v
	}
	return func(k string) string { return env[k] }
}

type testServer struct {
	t    *testing.T
	app  *app
	h    http.Handler
	logs *bytes.Buffer
}

func newTestServer(t *testing.T, over map[string]string) *testServer {
	t.Helper()
	cfg, _, err := loadConfig(testEnv(over))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	a, err := newApp(cfg, newLogger(logs, cfg.LogLevel))
	if err != nil {
		t.Fatal(err)
	}
	return &testServer{t: t, app: a, h: a.handler(), logs: logs}
}

type result struct {
	Code   int
	Header http.Header
	Raw    string
	OK     bool
	Data   json.RawMessage
	Meta   json.RawMessage
	Err    *errorBody
}

func (r result) decode(t *testing.T, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.Data, dst); err != nil {
		t.Fatalf("decode data: %v: %s", err, r.Raw)
	}
}

// call sends one request. headers are "Key: value" strings.
func (s *testServer) call(method, path, token, body string, headers ...string) result {
	s.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, h := range headers {
		k, v, _ := strings.Cut(h, ":")
		req.Header.Set(strings.TrimSpace(k), strings.TrimSpace(v))
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	res := result{Code: rec.Code, Header: rec.Header(), Raw: rec.Body.String()}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		var env struct {
			OK    bool            `json:"ok"`
			Data  json.RawMessage `json:"data"`
			Meta  json.RawMessage `json:"meta"`
			Error *errorBody      `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			s.t.Fatalf("%s %s: response is not an envelope: %s", method, path, rec.Body)
		}
		res.OK, res.Data, res.Meta, res.Err = env.OK, env.Data, env.Meta, env.Error
	}
	return res
}

func (s *testServer) login(email string) tokenPair {
	s.t.Helper()
	res := s.call("POST", "/v1/auth/login", "", `{"email":"`+email+`","password":"`+demoPassword+`"}`)
	if res.Code != 200 {
		s.t.Fatalf("login %s: %d %s", email, res.Code, res.Raw)
	}
	var p tokenPair
	res.decode(s.t, &p)
	return p
}

func (s *testServer) token(email string) string { return s.login(email).AccessToken }

func (s *testServer) dishID(name string) string {
	s.t.Helper()
	items, _ := s.app.menu.List(menu.Filter{Query: name})
	for _, d := range items {
		if d.Name == name {
			return d.ID
		}
	}
	s.t.Fatalf("no dish %q", name)
	return ""
}

func (s *testServer) placeOrder(token, dishName string, qty int) string {
	s.t.Helper()
	body := `{"items":[{"dish_id":"` + s.dishID(dishName) + `","quantity":` + itoa(qty) + `}],"delivery_address":"Bole Road, Addis Ababa","payment_method":"telebirr"}`
	res := s.call("POST", "/v1/orders", token, body)
	if res.Code != 201 {
		s.t.Fatalf("place order: %d %s", res.Code, res.Raw)
	}
	var o struct {
		ID string `json:"id"`
	}
	res.decode(s.t, &o)
	return o.ID
}

func (s *testServer) setStatus(token, id, status string) {
	s.t.Helper()
	if res := s.call("PATCH", "/v1/orders/"+id, token, `{"status":"`+status+`"}`); res.Code != 200 {
		s.t.Fatalf("set %s: %d %s", status, res.Code, res.Raw)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

const (
	almaz   = "almaz@addiseats.test"
	bereket = "bereket@addiseats.test"
	kategna = "kitchen@kategna.test"
	yod     = "kitchen@yod.test"
	rider   = "rider@addiseats.test"
	ops     = "ops@addiseats.test"
)
