package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"addiseats/day57to63/internal/menu"
	"addiseats/day57to63/internal/order"
	"addiseats/day57to63/internal/user"
)

// This file is the single error door. Handlers return errors; only the
// functions here turn them into status codes and bodies, so every error
// in the API has the same shape:
//
//	{"ok": false, "error": {"code": "...", "message": "...", "fields": {...}, "request_id": "..."}}
//
// Successful responses are written here too, so no other file calls
// WriteHeader.

type envelope struct {
	OK    bool       `json:"ok"`
	Data  any        `json:"data,omitempty"`
	Meta  any        `json:"meta,omitempty"`
	Error *errorBody `json:"error,omitempty"`
}

type errorBody struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
}

// apiError is an error that already knows its HTTP answer.
type apiError struct {
	Status     int
	Code       string
	Message    string
	Fields     map[string]string
	RetryAfter int
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

func errBadRequest(code, msg string) error {
	return &apiError{Status: http.StatusBadRequest, Code: code, Message: msg}
}

func errUnauthorized(msg string) error {
	return &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: msg}
}

func errForbidden(msg string) error {
	return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: msg}
}

func errNotFound(what string) error {
	return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: what + " not found"}
}

func errValidation(fields map[string]string) error {
	return &apiError{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "some fields are invalid", Fields: fields}
}

func errTooMany(retryAfter int) error {
	return &apiError{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests, slow down", RetryAfter: retryAfter}
}

func errMethodNotAllowed() error {
	return &apiError{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "method not allowed on this path"}
}

func errUnsupportedMedia() error {
	return &apiError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "send Content-Type: application/json"}
}

// handlerFunc is a handler that can fail. The app wraps it with handle.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (a *app) handle(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			a.writeError(w, r, err)
		}
	})
}

// toAPIError maps domain errors to answers. Unknown errors become a 500
// whose message reveals nothing.
func toAPIError(err error) *apiError {
	var ae *apiError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &ae):
		return ae
	case errors.As(err, &tooBig):
		return &apiError{Status: http.StatusRequestEntityTooLarge, Code: "body_too_large", Message: "request body is larger than " + strconv.FormatInt(tooBig.Limit, 10) + " bytes"}
	case errors.Is(err, menu.ErrNotFound):
		return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "dish not found"}
	case errors.Is(err, order.ErrNotFound):
		return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "order not found"}
	case errors.Is(err, order.ErrInvalidTransition):
		return &apiError{Status: http.StatusConflict, Code: "invalid_transition", Message: order.ErrInvalidTransition.Error()}
	case errors.Is(err, order.ErrForbidden):
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: order.ErrForbidden.Error()}
	case errors.Is(err, user.ErrEmailTaken):
		return &apiError{Status: http.StatusConflict, Code: "email_taken", Message: "that email is already registered"}
	}
	return &apiError{Status: http.StatusInternalServerError, Code: "internal", Message: "something went wrong on our side"}
}

func (a *app) writeError(w http.ResponseWriter, r *http.Request, err error) {
	ae := toAPIError(err)
	reqID := requestIDFrom(r.Context())
	if ae.Status >= 500 {
		a.log.Error("request failed", "request_id", reqID, "path", r.URL.Path, "err", err.Error())
	}
	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(ae.RetryAfter))
	}
	a.writeJSON(w, ae.Status, envelope{Error: &errorBody{Code: ae.Code, Message: ae.Message, Fields: ae.Fields, RequestID: reqID}})
}

func (a *app) writeJSON(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		a.log.Warn("write response", "err", err.Error())
	}
}

// ok writes a success envelope.
func (a *app) ok(w http.ResponseWriter, status int, data, meta any) error {
	a.writeJSON(w, status, envelope{OK: true, Data: data, Meta: meta})
	return nil
}

// created writes 201 with a Location header.
func (a *app) created(w http.ResponseWriter, location string, data any) error {
	w.Header().Set("Location", location)
	return a.ok(w, http.StatusCreated, data, nil)
}

// noContent writes 204.
func (a *app) noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// preflightOK answers an allowed CORS preflight.
func (a *app) preflightOK(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}
