package main

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"addiseats/day57to63/internal/auth"
	"addiseats/day57to63/internal/user"
)

type registerRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// register creates a customer account. Role is not a field: restaurant,
// courier and admin accounts are made by operators, never by sign-up.
func (a *app) register(w http.ResponseWriter, r *http.Request) error {
	var req registerRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	req.Email = user.NormalizeEmail(req.Email)
	req.Name = strings.TrimSpace(req.Name)

	var v validator
	v.check(validEmail(req.Email), "email", "must be a valid email address")
	v.check(req.Name != "" && utf8.RuneCountInString(req.Name) <= 80, "name", "is required, at most 80 characters")
	v.check(len(req.Password) >= auth.MinPasswordLen, "password", "must be at least 10 characters")
	v.check(len(req.Password) <= 72, "password", "must be at most 72 bytes")
	if err := v.err(); err != nil {
		return err
	}

	hash, err := a.hasher.Hash(req.Password)
	if err != nil {
		return err
	}
	u, err := a.users.Create(user.User{Email: req.Email, Name: req.Name, Role: user.Customer, PasswordHash: hash, CreatedAt: a.now()})
	if err != nil {
		return err
	}
	return a.created(w, "/v1/me", u)
}

func validEmail(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	return ok && len(s) <= 254 && local != "" && strings.Contains(domain, ".") &&
		!strings.ContainsAny(s, " \t\r\n<>") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenPair struct {
	AccessToken      string    `json:"access_token"`
	TokenType        string    `json:"token_type"`
	ExpiresIn        int       `json:"expires_in"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresIn int       `json:"refresh_expires_in"`
	User             user.User `json:"user"`
}

// login answers the same 401 for an unknown email and a wrong password,
// and takes the same time for both (see auth.Hasher.Check).
func (a *app) login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	var v validator
	v.check(req.Email != "", "email", "is required")
	v.check(req.Password != "", "password", "is required")
	if err := v.err(); err != nil {
		return err
	}

	u, err := a.users.ByEmail(req.Email)
	var hash []byte
	if err == nil {
		hash = u.PasswordHash
	} else if !errors.Is(err, user.ErrNotFound) {
		return err
	}
	if !a.hasher.Check(hash, req.Password) {
		a.log.Info("login failed", "request_id", requestIDFrom(r.Context()), "client_ip", clientIP(r))
		return errUnauthorized("invalid email or password")
	}
	refresh, err := a.refresh.Start(u.ID)
	if err != nil {
		return err
	}
	pair, err := a.pairFor(u, refresh)
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, pair, nil)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// refreshTokens rotates the refresh token. A reused token revokes its
// whole family (see auth.RefreshStore).
func (a *app) refreshTokens(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if req.RefreshToken == "" {
		return errValidation(map[string]string{"refresh_token": "is required"})
	}
	next, userID, err := a.refresh.Rotate(req.RefreshToken)
	if err != nil {
		return errUnauthorized("refresh token is not valid")
	}
	u, err := a.users.ByID(userID)
	if err != nil {
		a.refresh.Revoke(next)
		return errUnauthorized("refresh token is not valid")
	}
	pair, err := a.pairFor(u, next)
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, pair, nil)
}

// logout revokes the refresh token's family. It always answers 204 so it
// cannot be used to test whether a token exists.
func (a *app) logout(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if req.RefreshToken != "" {
		a.refresh.Revoke(req.RefreshToken)
	}
	return a.noContent(w)
}

func (a *app) me(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	u, err := a.users.ByID(p.ID)
	if err != nil {
		return errUnauthorized("account no longer exists")
	}
	return a.ok(w, http.StatusOK, u, nil)
}

func (a *app) pairFor(u user.User, refresh string) (tokenPair, error) {
	access, err := a.tokens.Issue(u.ID, string(u.Role), u.RestaurantID)
	if err != nil {
		return tokenPair{}, err
	}
	return tokenPair{
		AccessToken:      access,
		TokenType:        "Bearer",
		ExpiresIn:        int(a.tokens.TTL().Seconds()),
		RefreshToken:     refresh,
		RefreshExpiresIn: int(a.refresh.TTL().Seconds()),
		User:             u,
	}, nil
}
