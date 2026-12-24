// Package user stores Addis Eats accounts and their roles.
package user

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// Role decides what an account may do. The set is closed: anything else
// is rejected when an account is created.
type Role string

const (
	Customer   Role = "customer"
	Restaurant Role = "restaurant"
	Courier    Role = "courier"
	Admin      Role = "admin"
)

// Roles lists every role, in the order tables and tests use.
var Roles = []Role{Customer, Restaurant, Courier, Admin}

// Valid reports whether r is one of the four roles.
func (r Role) Valid() bool {
	for _, x := range Roles {
		if r == x {
			return true
		}
	}
	return false
}

// User is an account. PasswordHash is never serialised.
type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	Role         Role      `json:"role"`
	RestaurantID string    `json:"restaurant_id,omitempty"`
	PasswordHash []byte    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// Errors returned by the store.
var (
	ErrNotFound    = errors.New("user: not found")
	ErrEmailTaken  = errors.New("user: email already registered")
	ErrInvalidRole = errors.New("user: invalid role")
)

// Store is what the API needs from account storage.
type Store interface {
	Create(u User) (User, error)
	ByEmail(email string) (User, error)
	ByID(id string) (User, error)
}

// Memory is an in-memory Store. Emails are compared lower-cased.
type Memory struct {
	mu      sync.RWMutex
	byID    map[string]User
	byEmail map[string]string
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{byID: make(map[string]User), byEmail: make(map[string]string)}
}

// NormalizeEmail trims and lower-cases an address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Create saves a new account with a fresh ID.
func (m *Memory) Create(u User) (User, error) {
	if !u.Role.Valid() {
		return User{}, ErrInvalidRole
	}
	u.Email = NormalizeEmail(u.Email)
	id, err := newID("usr")
	if err != nil {
		return User{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.byEmail[u.Email]; taken {
		return User{}, ErrEmailTaken
	}
	u.ID = id
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	m.byID[u.ID] = u
	m.byEmail[u.Email] = u.ID
	return u, nil
}

// ByEmail finds an account by email.
func (m *Memory) ByEmail(email string) (User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byEmail[NormalizeEmail(email)]
	if !ok {
		return User{}, ErrNotFound
	}
	return m.byID[id], nil
}

// ByID finds an account by ID.
func (m *Memory) ByID(id string) (User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func newID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}
