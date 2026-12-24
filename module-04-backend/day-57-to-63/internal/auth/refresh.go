package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// ErrRefreshInvalid is returned for unknown, expired, revoked or reused
// refresh tokens.
var ErrRefreshInvalid = errors.New("auth: refresh token is not valid")

type refreshRecord struct {
	userID  string
	family  string
	expires time.Time
	used    bool
}

// RefreshStore keeps refresh tokens. Tokens are random strings; only
// their SHA-256 is stored, so a leaked store does not leak usable tokens.
//
// Every login starts a family. Each refresh marks the old token used and
// issues a new one in the same family. If a used token comes back, someone
// has a copy, so the whole family is revoked and both holders must log in
// again.
type RefreshStore struct {
	mu      sync.Mutex
	records map[string]*refreshRecord
	ttl     time.Duration
	now     func() time.Time
}

// NewRefreshStore builds a store whose tokens live for ttl.
func NewRefreshStore(ttl time.Duration, now func() time.Time) *RefreshStore {
	if now == nil {
		now = time.Now
	}
	return &RefreshStore{records: make(map[string]*refreshRecord), ttl: ttl, now: now}
}

// TTL is how long a refresh token lives.
func (s *RefreshStore) TTL() time.Duration { return s.ttl }

// Start issues the first token of a new family.
func (s *RefreshStore) Start(userID string) (string, error) {
	family, err := randomToken(16)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issueLocked(userID, family)
}

// Rotate swaps a valid token for a new one and returns the user ID.
func (s *RefreshStore) Rotate(token string) (newToken, userID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[digest(token)]
	if !ok || s.now().After(rec.expires) {
		return "", "", ErrRefreshInvalid
	}
	if rec.used {
		s.revokeFamilyLocked(rec.family)
		return "", "", ErrRefreshInvalid
	}
	rec.used = true
	newToken, err = s.issueLocked(rec.userID, rec.family)
	if err != nil {
		return "", "", err
	}
	return newToken, rec.userID, nil
}

// Revoke ends the family the token belongs to (logout). Unknown tokens
// are ignored so logout always succeeds.
func (s *RefreshStore) Revoke(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.records[digest(token)]; ok {
		s.revokeFamilyLocked(rec.family)
	}
}

// Sweep drops expired records and reports how many it removed.
func (s *RefreshStore) Sweep() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	now := s.now()
	for k, rec := range s.records {
		if now.After(rec.expires) {
			delete(s.records, k)
			n++
		}
	}
	return n
}

func (s *RefreshStore) issueLocked(userID, family string) (string, error) {
	tok, err := randomToken(32)
	if err != nil {
		return "", err
	}
	s.records[digest(tok)] = &refreshRecord{userID: userID, family: family, expires: s.now().Add(s.ttl)}
	return tok, nil
}

func (s *RefreshStore) revokeFamilyLocked(family string) {
	for k, rec := range s.records {
		if rec.family == family {
			delete(s.records, k)
		}
	}
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
