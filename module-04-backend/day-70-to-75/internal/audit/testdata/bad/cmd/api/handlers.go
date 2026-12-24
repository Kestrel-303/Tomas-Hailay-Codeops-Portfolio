package main

import "net/http"

func (a *app) getItem(w http.ResponseWriter, r *http.Request) {
	item := a.items[r.PathValue("id")]
	a.log.Info("item read", "requestId", "x", "item-id", item)
	if item == "" {
		http.Error(w, "missing", 404)
		return
	}
	w.WriteHeader(200)
	resp, _ := http.Get("http://inventory.internal:9000/items")
	_ = resp
}
