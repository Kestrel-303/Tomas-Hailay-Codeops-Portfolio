package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultPerPage = 20
	maxPerPage     = 50
)

// decodeJSON reads one JSON object into dst. Unknown fields are refused:
// that is the mass-assignment guard, so a client cannot slip "role":
// "admin" or "total_santim" into a body and have it bound.
func decodeJSON(r *http.Request, dst any) error {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "application/json" {
		return errUnsupportedMedia()
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var syn *json.SyntaxError
		var typ *json.UnmarshalTypeError
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			return err
		case errors.As(err, &syn):
			return errBadRequest("bad_json", fmt.Sprintf("malformed JSON at byte %d", syn.Offset))
		case errors.As(err, &typ):
			return errValidation(map[string]string{typ.Field: "has the wrong type"})
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
			return errBadRequest("unknown_field", fmt.Sprintf("field %q is not accepted here", field))
		case errors.Is(err, io.EOF):
			return errBadRequest("bad_json", "request body is empty")
		case errors.Is(err, io.ErrUnexpectedEOF):
			return errBadRequest("bad_json", "request body ends too early")
		default:
			return errBadRequest("bad_json", "request body is not valid JSON")
		}
	}
	if dec.More() {
		return errBadRequest("bad_json", "request body must contain a single JSON object")
	}
	return nil
}

// validator collects every field problem so the client fixes them all in
// one round trip instead of one per request.
type validator struct{ fields map[string]string }

func (v *validator) check(ok bool, field, msg string) {
	if ok {
		return
	}
	if v.fields == nil {
		v.fields = make(map[string]string)
	}
	if _, exists := v.fields[field]; !exists {
		v.fields[field] = msg
	}
}

func (v *validator) err() error {
	if len(v.fields) == 0 {
		return nil
	}
	return errValidation(v.fields)
}

type pageMeta struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
}

func newPageMeta(page, per, total int) pageMeta {
	pages := (total + per - 1) / per
	return pageMeta{Page: page, PerPage: per, Total: total, TotalPages: pages}
}

// parsePage reads ?page= and ?per_page=. per_page above the cap is clamped
// to 50 rather than refused, and meta.per_page tells the client.
func parsePage(r *http.Request, v *validator) (page, per int) {
	q := r.URL.Query()
	page, per = 1, defaultPerPage
	if raw := q.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		v.check(err == nil && n >= 1 && n <= 100000, "page", "must be a whole number from 1")
		if err == nil && n >= 1 {
			page = n
		}
	}
	if raw := q.Get("per_page"); raw != "" {
		n, err := strconv.Atoi(raw)
		v.check(err == nil && n >= 1, "per_page", "must be a whole number from 1")
		if err == nil && n >= 1 {
			per = n
		}
	}
	if per > maxPerPage {
		per = maxPerPage
	}
	return page, per
}
