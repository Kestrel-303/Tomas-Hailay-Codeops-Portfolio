package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims are what an access token says about its holder.
type Claims struct {
	Role         string `json:"role"`
	RestaurantID string `json:"rid,omitempty"`
	jwt.RegisteredClaims
}

// ErrInvalidToken covers every reason a token is refused. Callers get one
// error so a response never explains which check failed.
var ErrInvalidToken = errors.New("auth: invalid or expired token")

// Issuer signs and verifies short-lived HS256 access tokens.
type Issuer struct {
	secret   []byte
	issuer   string
	audience string
	ttl      time.Duration
	now      func() time.Time
}

// NewIssuer needs a secret of at least 32 bytes.
func NewIssuer(secret []byte, ttl time.Duration, now func() time.Time) (*Issuer, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("auth: signing secret must be at least 32 bytes, got %d", len(secret))
	}
	if now == nil {
		now = time.Now
	}
	return &Issuer{secret: secret, issuer: "addis-eats", audience: "addis-eats-api", ttl: ttl, now: now}, nil
}

// TTL is how long an access token lives.
func (i *Issuer) TTL() time.Duration { return i.ttl }

// Issue signs a token for the given user.
func (i *Issuer) Issue(userID, role, restaurantID string) (string, error) {
	now := i.now()
	claims := Claims{
		Role:         role,
		RestaurantID: restaurantID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    i.issuer,
			Audience:  jwt.ClaimStrings{i.audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(i.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(i.secret)
}

// Verify checks signature, algorithm, issuer, audience and expiry. Only
// HS256 is accepted, which blocks "alg: none" and algorithm swaps.
func (i *Issuer) Verify(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return i.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(i.issuer),
		jwt.WithAudience(i.audience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(i.now),
	)
	if err != nil || claims.Subject == "" {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
