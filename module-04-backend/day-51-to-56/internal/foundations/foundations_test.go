package foundations

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChainOrder(t *testing.T) {
	var trail []string
	mark := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				trail = append(trail, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { trail = append(trail, "handler") }), mark("a"), mark("b"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if got := strings.Join(trail, ","); got != "a,b,handler" {
		t.Fatalf("got %s", got)
	}
}

func TestLoggerAndRecover(t *testing.T) {
	var buf bytes.Buffer
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("kitchen on fire") })
	h := Chain(boom, Logger(log.New(&buf, "", 0)), Recover)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/orders", nil))
	if rec.Code != 500 {
		t.Fatalf("got %d", rec.Code)
	}
	if !strings.HasPrefix(buf.String(), "GET /orders 500") {
		t.Fatalf("log line: %q", buf.String())
	}
}

func TestDecodeJSON(t *testing.T) {
	type item struct {
		DishID   string `json:"dish_id"`
		Quantity int    `json:"quantity"`
	}
	cases := map[string]string{
		`{"dish_id":"x","quantity":1}`:     "",
		`{"dish_id":"x","quantitiy":1}`:    `unknown field "quantitiy"`,
		`{"dish_id":"x","quantity":"one"}`: `field "quantity" has the wrong type`,
		`{"dish_id":`:                      "unexpected EOF",
		``:                                 "body is empty",
		`{"dish_id":"x"} {"dish_id":"y"}`:  "body must hold a single JSON object",
		`{"dish_id":"x","quantity":1,}`:    "malformed JSON at byte 29",
	}
	for body, want := range cases {
		var it item
		err := DecodeJSON(strings.NewReader(body), &it)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Fatalf("%q: got %q want %q", body, got, want)
		}
	}
}

func ExampleChain() {
	hello := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "selam") })
	rec := httptest.NewRecorder()
	Chain(hello, Recover).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	fmt.Println(rec.Code, rec.Body.String())
	// Output: 200 selam
}
