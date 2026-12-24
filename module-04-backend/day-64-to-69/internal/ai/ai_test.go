package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStubRules(t *testing.T) {
	cases := map[string][2]string{
		"I was charged twice on Telebirr":           {"payment", "high"},
		"The kitfo was raw and I felt sick":         {"food_quality", "high"},
		"The rider was rude at the gate":            {"courier_conduct", "medium"},
		"I got shiro instead of tibs":               {"wrong_item", "medium"},
		"Waited over an hour, it never arrived":     {"late_delivery", "medium"},
		"The injera was cold":                       {"food_quality", "low"},
		"Please add more vegetarian options to app": {"other", "low"},
	}
	for text, want := range cases {
		r, err := Stub{}.Classify(context.Background(), text)
		if err != nil {
			t.Fatal(err)
		}
		if r.Category != want[0] || r.Priority != want[1] || r.Source != "stub" {
			t.Errorf("%q: got %s/%s", text, r.Category, r.Priority)
		}
		if err := Validate(r); err != nil {
			t.Errorf("%q: stub result invalid: %v", text, err)
		}
	}
	if _, err := (Stub{}).Classify(context.Background(), "   "); !errors.Is(err, ErrEmptyInput) {
		t.Fatalf("want ErrEmptyInput, got %v", err)
	}
}

func TestSummarize(t *testing.T) {
	if got := summarize("Food was late.  Also cold!"); got != "Food was late." {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("a", 300)
	if got := summarize(long); len([]rune(got)) != 120 || !strings.HasSuffix(got, "...") {
		t.Fatalf("got %d chars", len(got))
	}
}

func TestParseAnswerIsStrict(t *testing.T) {
	good := `{"category":"payment","priority":"high","summary":"Customer was charged twice."}`
	if r, err := parseAnswer(good); err != nil || r.Source != "model" {
		t.Fatalf("good: %+v %v", r, err)
	}
	bad := []string{
		`{"category":"refund_now","priority":"high","summary":"x"}`,
		`{"category":"payment","priority":"urgent","summary":"x"}`,
		`{"category":"payment","priority":"high","summary":""}`,
		`{"category":"payment","priority":"high","summary":"x","admin":true}`,
		`{"category":"payment","priority":"high","summary":"x"} and more`,
		`Sure! Here is the JSON you asked for.`,
		`{"category":"payment","priority":"high","summary":"line\nbreak"}`,
	}
	for _, b := range bad {
		if _, err := parseAnswer(b); !errors.Is(err, ErrBadAnswer) {
			t.Errorf("accepted %s", b)
		}
	}
}

// fakeModel serves canned chat-completions answers.
func fakeModel(t *testing.T, content string, status int, delay time.Duration, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		if req.MaxTokens != 100 || req.Messages[0].Role != "system" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("request not capped/authenticated: %+v", req)
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"total_tokens": 150},
		})
	}))
}

func newHTTP(url string, budget *Budget) *HTTPClassifier {
	return &HTTPClassifier{Endpoint: url, APIKey: "test-key", Model: "small", Timeout: 200 * time.Millisecond, MaxInputChars: 2000, MaxOutputTokens: 100, Budget: budget}
}

func TestHTTPClassifier(t *testing.T) {
	var calls atomic.Int32
	srv := fakeModel(t, `{"category":"late_delivery","priority":"medium","summary":"Order arrived an hour late."}`, 200, 0, &calls)
	defer srv.Close()
	budget := NewBudget(10000, nil)
	r, err := newHTTP(srv.URL, budget).Classify(context.Background(), "My order came an hour late")
	if err != nil || r.Category != "late_delivery" || r.Source != "model" {
		t.Fatalf("got %+v %v", r, err)
	}
	if budget.Used() != 150 {
		t.Fatalf("budget should settle to real usage, used %d", budget.Used())
	}
}

func TestHTTPClassifierFailures(t *testing.T) {
	var calls atomic.Int32
	cases := map[string]*httptest.Server{
		"server error": fakeModel(t, `{}`, 500, 0, &calls),
		"bad answer":   fakeModel(t, `{"category":"anything"}`, 200, 0, &calls),
		"timeout":      fakeModel(t, `{"category":"other","priority":"low","summary":"x"}`, 200, time.Second, &calls),
	}
	for name, srv := range cases {
		if _, err := newHTTP(srv.URL, nil).Classify(context.Background(), "late food"); err == nil {
			t.Errorf("%s: no error", name)
		}
		srv.Close()
	}
}

func TestBudgetBlocksAndRollsOver(t *testing.T) {
	var calls atomic.Int32
	srv := fakeModel(t, `{"category":"other","priority":"low","summary":"ok"}`, 200, 0, &calls)
	defer srv.Close()
	day := time.Date(2026, 6, 1, 23, 0, 0, 0, time.UTC)
	budget := NewBudget(300, func() time.Time { return day })
	c := newHTTP(srv.URL, budget)
	if _, err := c.Classify(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Classify(context.Background(), "second"); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("want budget error, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("budget check must happen before the call; calls=%d", calls.Load())
	}
	day = day.Add(2 * time.Hour)
	if _, err := c.Classify(context.Background(), "next day"); err != nil {
		t.Fatalf("budget did not roll over: %v", err)
	}
}

func TestFallback(t *testing.T) {
	var calls atomic.Int32
	srv := fakeModel(t, `{}`, 503, 0, &calls)
	defer srv.Close()
	var reported error
	f := Fallback{Primary: newHTTP(srv.URL, nil), Secondary: Stub{}, OnError: func(err error) { reported = err }}
	r, err := f.Classify(context.Background(), "I was charged twice")
	if err != nil || r.Source != "stub" || r.Category != "payment" {
		t.Fatalf("got %+v %v", r, err)
	}
	if reported == nil {
		t.Fatal("primary error not reported")
	}
	if _, err := f.Classify(context.Background(), ""); !errors.Is(err, ErrEmptyInput) {
		t.Fatalf("empty input should not fall back: %v", err)
	}
}
