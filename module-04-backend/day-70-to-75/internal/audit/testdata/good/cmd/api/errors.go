package main

import "net/http"

func (a *app) writeError(w http.ResponseWriter, err error) { w.WriteHeader(500) }
func (a *app) ok(w http.ResponseWriter, v any)             { w.WriteHeader(200) }
