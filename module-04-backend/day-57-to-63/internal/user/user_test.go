package user

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCreateAndFind(t *testing.T) {
	s := NewMemory()
	u, err := s.Create(User{Email: " Almaz@Example.TEST ", Name: "Almaz", Role: Customer, PasswordHash: []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "almaz@example.test" || !strings.HasPrefix(u.ID, "usr_") {
		t.Fatalf("got %+v", u)
	}
	if _, err := s.ByEmail("ALMAZ@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByID(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(User{Email: "almaz@example.test", Role: Customer}); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("want ErrEmailTaken, got %v", err)
	}
	if _, err := s.ByID("usr_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestRoleValidation(t *testing.T) {
	if _, err := NewMemory().Create(User{Email: "x@y.test", Role: "superuser"}); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("want ErrInvalidRole, got %v", err)
	}
}

func TestPasswordHashNeverSerialised(t *testing.T) {
	b, _ := json.Marshal(User{Email: "x@y.test", PasswordHash: []byte("secret-hash")})
	if strings.Contains(string(b), "secret-hash") {
		t.Fatalf("hash leaked: %s", b)
	}
}
