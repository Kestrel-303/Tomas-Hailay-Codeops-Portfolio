package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"addiseats/day57to63/internal/user"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func TestHasher(t *testing.T) {
	h, err := NewHasher(bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := h.Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Check(hash, "correct horse battery") || h.Check(hash, "wrong") || h.Check(nil, "anything") {
		t.Fatal("password checks wrong")
	}
	if _, err := h.Hash(strings.Repeat("a", 73)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("want ErrPasswordTooLong, got %v", err)
	}
}

func TestIssuerRoundTrip(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	iss, err := NewIssuer(secret, 15*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	tok, err := iss.Issue("usr_1", "restaurant", "rst_a")
	if err != nil {
		t.Fatal(err)
	}
	c, err := iss.Verify(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "usr_1" || c.Role != "restaurant" || c.RestaurantID != "rst_a" {
		t.Fatalf("got %+v", c)
	}
}

func TestIssuerRejects(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	iss, _ := NewIssuer(secret, time.Minute, clock)
	good, _ := iss.Issue("usr_1", "customer", "")

	other, _ := NewIssuer([]byte("ffffffffffffffffffffffffffffffff"), time.Minute, clock)
	forged, _ := other.Issue("usr_1", "admin", "")

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "usr_1", "role": "admin", "exp": now.Add(time.Hour).Unix(), "iss": "addis-eats", "aud": "addis-eats-api"}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "usr_1", "iss": "addis-eats", "aud": "addis-eats-api"}).SignedString(secret)

	later, _ := NewIssuer(secret, time.Minute, func() time.Time { return now.Add(2 * time.Minute) })

	for name, tok := range map[string]string{"forged": forged, "alg none": none, "no exp": noExp, "garbage": "a.b.c", "tampered": good[:len(good)-2] + "xx"} {
		if _, err := iss.Verify(tok); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("%s: want ErrInvalidToken, got %v", name, err)
		}
	}
	if _, err := later.Verify(good); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired token accepted: %v", err)
	}
	if _, err := NewIssuer([]byte("short"), time.Minute, nil); err == nil {
		t.Fatal("short secret accepted")
	}
}

func TestRefreshRotationAndReuse(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	s := NewRefreshStore(time.Hour, func() time.Time { return now })
	t1, _ := s.Start("usr_1")
	t2, uid, err := s.Rotate(t1)
	if err != nil || uid != "usr_1" || t2 == t1 {
		t.Fatalf("rotate: %v %s", err, uid)
	}
	// t1 comes back: theft. The whole family dies, including t2.
	if _, _, err := s.Rotate(t1); !errors.Is(err, ErrRefreshInvalid) {
		t.Fatalf("reuse accepted: %v", err)
	}
	if _, _, err := s.Rotate(t2); !errors.Is(err, ErrRefreshInvalid) {
		t.Fatalf("family not revoked: %v", err)
	}
}

func TestRefreshExpiryRevokeSweep(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	s := NewRefreshStore(time.Hour, func() time.Time { return now })
	a, _ := s.Start("usr_1")
	b, _ := s.Start("usr_2")
	s.Revoke(a)
	s.Revoke("unknown")
	if _, _, err := s.Rotate(a); !errors.Is(err, ErrRefreshInvalid) {
		t.Fatal("revoked token accepted")
	}
	now = now.Add(2 * time.Hour)
	if _, _, err := s.Rotate(b); !errors.Is(err, ErrRefreshInvalid) {
		t.Fatal("expired token accepted")
	}
	if n := s.Sweep(); n != 1 {
		t.Fatalf("sweep removed %d", n)
	}
}

func TestMatrix(t *testing.T) {
	want := map[Action]map[user.Role]bool{
		ActDishCreate:  {user.Restaurant: true, user.Admin: true},
		ActDishUpdate:  {user.Restaurant: true, user.Admin: true},
		ActOrderCreate: {user.Customer: true},
		ActOrderRead:   {user.Customer: true, user.Restaurant: true, user.Courier: true, user.Admin: true},
		ActOrderUpdate: {user.Customer: true, user.Restaurant: true, user.Courier: true, user.Admin: true},
		ActProfileRead: {user.Customer: true, user.Restaurant: true, user.Courier: true, user.Admin: true},
	}
	for action, roles := range want {
		for _, r := range user.Roles {
			if got := Can(r, action); got != roles[r] {
				t.Fatalf("Can(%s, %s) = %v", r, action, got)
			}
		}
	}
	if Can(user.Admin, "dish:delete") {
		t.Fatal("unknown action allowed")
	}
}
