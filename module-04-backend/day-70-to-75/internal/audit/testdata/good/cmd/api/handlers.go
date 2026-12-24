package main

import "net/http"

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	a.log.Info("health checked", "request_id", "x", "client_ip", "y")
	a.ok(w, "up")
}

func (a *app) getItem(w http.ResponseWriter, r *http.Request) {
	item, err := a.itemFor(r.PathValue("id"))
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.ok(w, item)
}

type recorder struct{ http.ResponseWriter }

func (rec *recorder) WriteHeader(code int) { rec.ResponseWriter.WriteHeader(code) }
