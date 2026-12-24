package main

import "net/http"

type route struct {
	method, path string
	h            http.HandlerFunc
}

func (a *app) routes() []route {
	return []route{{method: "GET", path: "/v1/items/{id}", h: a.getItem}}
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	return chain(mux, a.recoverer)
}
