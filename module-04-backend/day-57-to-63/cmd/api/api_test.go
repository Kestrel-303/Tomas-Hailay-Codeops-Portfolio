package main

import (
	"bufio"
	"bytes"
	"regexp"
	"sort"
	"strings"
	"testing"

	"addiseats/day57to63/docs"
	"addiseats/day57to63/internal/user"
)

func TestRegisterLoginMe(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("POST", "/v1/auth/register", "", `{"email":"Hana@Example.test","name":"Hana","password":"long-enough-pass"}`)
	if res.Code != 201 || res.Header.Get("Location") != "/v1/me" {
		t.Fatalf("register: %d %s", res.Code, res.Raw)
	}
	if strings.Contains(res.Raw, "password") {
		t.Fatalf("password field leaked: %s", res.Raw)
	}
	login := s.call("POST", "/v1/auth/login", "", `{"email":"hana@example.test","password":"long-enough-pass"}`)
	var pair tokenPair
	login.decode(t, &pair)
	if pair.TokenType != "Bearer" || pair.ExpiresIn != 900 || pair.User.Role != "customer" {
		t.Fatalf("bad pair: %+v", pair)
	}
	me := s.call("GET", "/v1/me", pair.AccessToken, "")
	if me.Code != 200 || !strings.Contains(me.Raw, `"email":"hana@example.test"`) {
		t.Fatalf("me: %d %s", me.Code, me.Raw)
	}
}

func TestRegisterValidationListsEveryField(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("POST", "/v1/auth/register", "", `{"email":"not-an-email","name":"","password":"short"}`)
	if res.Code != 422 || res.Err.Code != "validation_failed" {
		t.Fatalf("got %d %s", res.Code, res.Raw)
	}
	for _, f := range []string{"email", "name", "password"} {
		if res.Err.Fields[f] == "" {
			t.Errorf("missing field error for %s: %v", f, res.Err.Fields)
		}
	}
	if res.Err.RequestID == "" || res.Err.RequestID != res.Header.Get("X-Request-ID") {
		t.Fatalf("request id missing or mismatched: %+v", res.Err)
	}
}

func TestRegisterRejectsRoleField(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("POST", "/v1/auth/register", "", `{"email":"sneaky@example.test","name":"S","password":"long-enough-pass","role":"admin"}`)
	if res.Code != 400 || res.Err.Code != "unknown_field" {
		t.Fatalf("got %d %s", res.Code, res.Raw)
	}
	if _, err := s.app.users.ByEmail("sneaky@example.test"); err == nil {
		t.Fatal("account was created anyway")
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("POST", "/v1/auth/register", "", `{"email":"ALMAZ@addiseats.test","name":"A","password":"long-enough-pass"}`)
	if res.Code != 409 || res.Err.Code != "email_taken" {
		t.Fatalf("got %d %s", res.Code, res.Raw)
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	s := newTestServer(t, nil)
	wrong := s.call("POST", "/v1/auth/login", "", `{"email":"almaz@addiseats.test","password":"nope-nope-nope"}`)
	unknown := s.call("POST", "/v1/auth/login", "", `{"email":"ghost@addiseats.test","password":"nope-nope-nope"}`)
	if wrong.Code != 401 || unknown.Code != 401 || wrong.Err.Message != unknown.Err.Message {
		t.Fatalf("answers differ: %s / %s", wrong.Raw, unknown.Raw)
	}
	if res := s.call("POST", "/v1/auth/login", "", `{}`); res.Code != 422 {
		t.Fatalf("empty login: %d", res.Code)
	}
}

func TestRefreshRotationOverHTTP(t *testing.T) {
	s := newTestServer(t, nil)
	first := s.login(almaz)
	res := s.call("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+first.RefreshToken+`"}`)
	if res.Code != 200 {
		t.Fatalf("refresh: %d %s", res.Code, res.Raw)
	}
	var second tokenPair
	res.decode(t, &second)
	if second.RefreshToken == first.RefreshToken || second.AccessToken == "" {
		t.Fatal("token not rotated")
	}
	// Replaying the first token revokes the family, so the second dies too.
	if res := s.call("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+first.RefreshToken+`"}`); res.Code != 401 {
		t.Fatalf("reuse: %d", res.Code)
	}
	if res := s.call("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+second.RefreshToken+`"}`); res.Code != 401 {
		t.Fatalf("family survived reuse: %d", res.Code)
	}
	if res := s.call("POST", "/v1/auth/refresh", "", `{}`); res.Code != 422 {
		t.Fatalf("missing token: %d", res.Code)
	}
}

func TestLogoutRevokes(t *testing.T) {
	s := newTestServer(t, nil)
	p := s.login(almaz)
	if res := s.call("POST", "/v1/auth/logout", "", `{"refresh_token":"`+p.RefreshToken+`"}`); res.Code != 204 {
		t.Fatalf("logout: %d", res.Code)
	}
	if res := s.call("POST", "/v1/auth/refresh", "", `{"refresh_token":"`+p.RefreshToken+`"}`); res.Code != 401 {
		t.Fatalf("refresh after logout: %d", res.Code)
	}
	if res := s.call("POST", "/v1/auth/logout", "", `{"refresh_token":"never-existed"}`); res.Code != 204 {
		t.Fatalf("unknown token logout: %d", res.Code)
	}
}

func TestDishListFiltersAndPageCap(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("GET", "/v1/dishes?category=drinks&available=true", "", "")
	var dishes []struct {
		Name string `json:"name"`
	}
	res.decode(t, &dishes)
	if len(dishes) != 1 || dishes[0].Name != "Buna" {
		t.Fatalf("got %+v", dishes)
	}
	res = s.call("GET", "/v1/dishes?per_page=500&page=1", "", "")
	if !strings.Contains(string(res.Meta), `"per_page":50`) {
		t.Fatalf("per_page not capped: %s", res.Meta)
	}
	res = s.call("GET", "/v1/dishes?per_page=2&page=2", "", "")
	if !strings.Contains(string(res.Meta), `"page":2,"per_page":2,"total":7,"total_pages":4`) {
		t.Fatalf("meta: %s", res.Meta)
	}
	res = s.call("GET", "/v1/dishes?category=pizza&available=maybe&page=0", "", "")
	if res.Code != 422 || len(res.Err.Fields) != 3 {
		t.Fatalf("got %d %s", res.Code, res.Raw)
	}
}

func TestDishCreateAndUpdate(t *testing.T) {
	s := newTestServer(t, nil)
	kat := s.token(kategna)
	res := s.call("POST", "/v1/dishes", kat, `{"name":"Firfir","category":"mains","price_santim":15000,"available":false}`)
	if res.Code != 201 || !strings.Contains(res.Raw, `"restaurant_id":"rst_kategna"`) || !strings.Contains(res.Raw, `"available":false`) {
		t.Fatalf("create: %d %s", res.Code, res.Raw)
	}
	if res := s.call("POST", "/v1/dishes", kat, `{"name":"X","category":"mains","price_santim":15000,"restaurant_id":"rst_yod"}`); res.Code != 422 {
		t.Fatalf("restaurant chose restaurant_id: %d", res.Code)
	}
	if res := s.call("POST", "/v1/dishes", s.token(ops), `{"name":"Fasting Platter","category":"mains","price_santim":25000,"restaurant_id":"rst_yod"}`); res.Code != 201 {
		t.Fatalf("admin create: %d %s", res.Code, res.Raw)
	}
	res = s.call("POST", "/v1/dishes", kat, `{"name":"","category":"soup","price_santim":5}`)
	if res.Code != 422 || len(res.Err.Fields) != 3 {
		t.Fatalf("validation: %d %s", res.Code, res.Raw)
	}
	kitfo := s.dishID("Kitfo")
	res = s.call("PATCH", "/v1/dishes/"+kitfo, kat, `{"available":false}`)
	if res.Code != 200 || !strings.Contains(res.Raw, `"available":false`) || !strings.Contains(res.Raw, `"price_santim":42000`) {
		t.Fatalf("patch: %d %s", res.Code, res.Raw)
	}
	if res := s.call("PATCH", "/v1/dishes/"+kitfo, kat, `{}`); res.Code != 422 {
		t.Fatalf("empty patch: %d", res.Code)
	}
	if res := s.call("PATCH", "/v1/dishes/"+kitfo, kat, `{"restaurant_id":"rst_yod"}`); res.Code != 400 {
		t.Fatalf("restaurant_id patch: %d", res.Code)
	}
	if res := s.call("PATCH", "/v1/dishes/dsh_missing", kat, `{"available":true}`); res.Code != 404 {
		t.Fatalf("missing dish: %d", res.Code)
	}
}

func TestOrderLifecycleAndPricing(t *testing.T) {
	s := newTestServer(t, nil)
	cust, kat, courier := s.token(almaz), s.token(kategna), s.token(rider)
	body := `{"items":[{"dish_id":"` + s.dishID("Kitfo") + `","quantity":2},{"dish_id":"` + s.dishID("Sambusa") + `","quantity":1}],"delivery_address":"Kazanchis, Addis Ababa","payment_method":"telebirr","note":"gate code 12"}`
	res := s.call("POST", "/v1/orders", cust, body)
	if res.Code != 201 {
		t.Fatalf("create: %d %s", res.Code, res.Raw)
	}
	var o struct {
		ID       string `json:"id"`
		Subtotal int64  `json:"subtotal_santim"`
		Fee      int64  `json:"delivery_fee_santim"`
		Total    int64  `json:"total_santim"`
		Status   string `json:"status"`
	}
	res.decode(t, &o)
	if o.Subtotal != 93000 || o.Fee != 3500 || o.Total != 96500 || o.Status != "placed" {
		t.Fatalf("pricing: %+v", o)
	}
	if res.Header.Get("Location") != "/v1/orders/"+o.ID || !regexp.MustCompile(`^ord_[0-9a-f]{24}$`).MatchString(o.ID) {
		t.Fatalf("id/location: %s %s", o.ID, res.Header.Get("Location"))
	}
	for _, st := range []string{"accepted", "preparing", "ready"} {
		s.setStatus(kat, o.ID, st)
	}
	s.setStatus(courier, o.ID, "picked_up")
	s.setStatus(courier, o.ID, "delivered")
	res = s.call("GET", "/v1/orders/"+o.ID, cust, "")
	if !strings.Contains(res.Raw, `"status":"delivered"`) {
		t.Fatalf("final: %s", res.Raw)
	}
	if res := s.call("PATCH", "/v1/orders/"+o.ID, s.token(ops), `{"status":"cancelled"}`); res.Code != 409 || res.Err.Code != "invalid_transition" {
		t.Fatalf("cancel delivered: %d %s", res.Code, res.Raw)
	}
	if res := s.call("PATCH", "/v1/orders/"+o.ID, cust, `{"status":"eaten"}`); res.Code != 422 {
		t.Fatalf("unknown status: %d", res.Code)
	}
}

func TestOrderValidation(t *testing.T) {
	s := newTestServer(t, nil)
	cust := s.token(almaz)
	kitfo, tibs, tej := s.dishID("Kitfo"), s.dishID("Derek Tibs"), s.dishID("Tej")
	cases := map[string]struct {
		body  string
		field string
	}{
		"mixed restaurants": {`{"items":[{"dish_id":"` + kitfo + `","quantity":1},{"dish_id":"` + tibs + `","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"cash"}`, "items[1].dish_id"},
		"unavailable":       {`{"items":[{"dish_id":"` + tej + `","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"cash"}`, "items[0].dish_id"},
		"duplicate":         {`{"items":[{"dish_id":"` + kitfo + `","quantity":1},{"dish_id":"` + kitfo + `","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"cash"}`, "items[1].dish_id"},
		"quantity":          {`{"items":[{"dish_id":"` + kitfo + `","quantity":50}],"delivery_address":"Bole, Addis","payment_method":"cash"}`, "items[0].quantity"},
		"unknown dish":      {`{"items":[{"dish_id":"dsh_nope","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"cash"}`, "items[0].dish_id"},
		"payment":           {`{"items":[{"dish_id":"` + kitfo + `","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"bitcoin"}`, "payment_method"},
		"no items":          {`{"items":[],"delivery_address":"x","payment_method":"cash"}`, "items"},
	}
	for name, c := range cases {
		res := s.call("POST", "/v1/orders", cust, c.body)
		if res.Code != 422 || res.Err.Fields[c.field] == "" {
			t.Errorf("%s: got %d %s", name, res.Code, res.Raw)
		}
	}
	res := s.call("POST", "/v1/orders", cust, `{"items":[{"dish_id":"`+kitfo+`","quantity":1}],"delivery_address":"Bole, Addis","payment_method":"cash","total_santim":1}`)
	if res.Code != 400 || res.Err.Code != "unknown_field" {
		t.Fatalf("client-set total accepted: %d %s", res.Code, res.Raw)
	}
}

func TestOnlyClaimingCourierDelivers(t *testing.T) {
	s := newTestServer(t, nil)
	hash, _ := s.app.hasher.Hash(demoPassword)
	if _, err := s.app.users.Create(user.User{Email: "second@addiseats.test", Name: "Second Rider", Role: user.Courier, PasswordHash: hash}); err != nil {
		t.Fatal(err)
	}
	kat, first, second := s.token(kategna), s.token(rider), s.token("second@addiseats.test")
	id := s.placeOrder(s.token(almaz), "Kitfo", 1)
	for _, st := range []string{"accepted", "preparing", "ready"} {
		s.setStatus(kat, id, st)
	}
	s.setStatus(first, id, "picked_up")
	if res := s.call("PATCH", "/v1/orders/"+id, second, `{"status":"delivered"}`); res.Code != 404 {
		t.Fatalf("other courier: %d %s", res.Code, res.Raw)
	}
}

func TestJSONErrorsForUnknownRouteAndMethod(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("GET", "/v1/nowhere", "", "")
	if res.Code != 404 || res.Err == nil || res.Err.Code != "not_found" {
		t.Fatalf("404: %d %s", res.Code, res.Raw)
	}
	res = s.call("DELETE", "/v1/dishes", "", "")
	if res.Code != 405 || res.Header.Get("Allow") != "GET, POST" || res.Err.Code != "method_not_allowed" {
		t.Fatalf("405: %d %v %s", res.Code, res.Header.Get("Allow"), res.Raw)
	}
}

func TestBodyMustBeJSON(t *testing.T) {
	s := newTestServer(t, nil)
	res := s.call("POST", "/v1/auth/login", "", `{"email":"a"}`, "Content-Type: text/plain")
	if res.Code != 415 {
		t.Fatalf("got %d", res.Code)
	}
	for body, code := range map[string]string{`{"email":`: "bad_json", `{"email":"a"} {}`: "bad_json", `[1,2`: "bad_json"} {
		if res := s.call("POST", "/v1/auth/login", "", body); res.Code != 400 || res.Err.Code != code {
			t.Errorf("%q: %d %s", body, res.Code, res.Raw)
		}
	}
	if res := s.call("POST", "/v1/auth/login", "", `{"email":5}`); res.Code != 422 || res.Err.Fields["email"] == "" {
		t.Fatalf("wrong type: %d %s", res.Code, res.Raw)
	}
}

// TestOpenAPIMatchesRoutes fails if the spec and the routes table drift.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	s := newTestServer(t, nil)
	var fromTable []string
	for _, rt := range s.app.routes() {
		fromTable = append(fromTable, rt.method+" "+rt.path)
	}
	var fromSpec []string
	path := ""
	inPaths := false
	sc := bufio.NewScanner(bytes.NewReader(docs.OpenAPI))
	pathLine := regexp.MustCompile(`^  (/\S+):\s*$`)
	methodLine := regexp.MustCompile(`^    (get|post|patch|put|delete):\s*$`)
	for sc.Scan() {
		line := sc.Text()
		if line == "paths:" {
			inPaths = true
			continue
		}
		if !inPaths {
			continue
		}
		if m := pathLine.FindStringSubmatch(line); m != nil {
			path = m[1]
		} else if m := methodLine.FindStringSubmatch(line); m != nil {
			fromSpec = append(fromSpec, strings.ToUpper(m[1])+" "+path)
		}
	}
	sort.Strings(fromTable)
	sort.Strings(fromSpec)
	if strings.Join(fromTable, "\n") != strings.Join(fromSpec, "\n") {
		t.Fatalf("routes table and openapi.yaml differ\ntable:\n%s\nspec:\n%s", strings.Join(fromTable, "\n"), strings.Join(fromSpec, "\n"))
	}
	res := s.call("GET", "/v1/docs/openapi.yaml", "", "")
	if res.Code != 200 || !strings.HasPrefix(res.Raw, "openapi: 3.0.3") {
		t.Fatalf("docs route: %d", res.Code)
	}
}
