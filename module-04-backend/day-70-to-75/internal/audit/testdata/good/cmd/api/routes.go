package main

import "net/http"

type route struct {
	method, path string
	h            http.HandlerFunc
	action       string
}

func (a *app) routes() []route {
	return []route{
		{method: "GET", path: "/v1/health", h: a.health},
		{method: "GET", path: "/v1/items/{id}", h: a.getItem, action: "item:read"},
	}
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	return chain(mux, a.recoverer, a.requestID, a.limitBody)
}
