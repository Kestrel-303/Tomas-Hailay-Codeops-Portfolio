package main

import (
	"net/http"

	"addiseats/day57to63/docs"
)

func (a *app) health(w http.ResponseWriter, _ *http.Request) error {
	return a.ok(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"uptime_seconds": int64(a.now().Sub(a.started).Seconds()),
	}, nil)
}

// openAPI serves the embedded spec. The test suite checks it lists exactly
// the routes in the routes table.
func (a *app) openAPI(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, err := w.Write(docs.OpenAPI)
	return err
}
