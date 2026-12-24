package main

import (
	"net/http"
	"sort"
	"strings"

	"addiseats/day57to63/internal/auth"
)

// route is one row of the routes table.
type route struct {
	method string
	path   string
	h      handlerFunc
	// action is the permission the caller needs. Empty means public.
	action auth.Action
	// strict puts the route behind the tighter per-IP auth limiter.
	strict bool
}

// routes is the single routes table. If an endpoint is not here, it does
// not exist.
func (a *app) routes() []route {
	return []route{
		{method: "GET", path: "/v1/health", h: a.health},
		{method: "GET", path: "/v1/docs/openapi.yaml", h: a.openAPI},

		{method: "POST", path: "/v1/auth/register", h: a.register, strict: true},
		{method: "POST", path: "/v1/auth/login", h: a.login, strict: true},
		{method: "POST", path: "/v1/auth/refresh", h: a.refreshTokens, strict: true},
		{method: "POST", path: "/v1/auth/logout", h: a.logout, strict: true},
		{method: "GET", path: "/v1/me", h: a.me, action: auth.ActProfileRead},

		{method: "GET", path: "/v1/dishes", h: a.listDishes},
		{method: "GET", path: "/v1/dishes/{id}", h: a.getDish},
		{method: "POST", path: "/v1/dishes", h: a.createDish, action: auth.ActDishCreate},
		{method: "PATCH", path: "/v1/dishes/{id}", h: a.updateDish, action: auth.ActDishUpdate},

		{method: "POST", path: "/v1/orders", h: a.createOrder, action: auth.ActOrderCreate},
		{method: "GET", path: "/v1/orders", h: a.listOrders, action: auth.ActOrderRead},
		{method: "GET", path: "/v1/orders/{id}", h: a.getOrder, action: auth.ActOrderRead},
		{method: "PATCH", path: "/v1/orders/{id}", h: a.updateOrderStatus, action: auth.ActOrderUpdate},
	}
}

// handler builds the whole HTTP stack.
//
// Global middleware, outermost first:
//
//  1. recoverer        panics become a 500 in the normal error shape
//  2. requestID        every response carries X-Request-ID
//  3. accessLog        one JSON line per request, after the answer is known
//  4. securityHeaders  nosniff, frame deny, CSP, no-store (+HSTS in production)
//  5. cors             allowlisted origins only
//  6. rateLimit        per-IP token bucket for every route
//  7. limitBody        MAX_BODY_BYTES cap on every body
//
// Per route, in this order: the strict auth limiter (strict routes), then
// authenticate and authorize (routes with an action), then the handler.
func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	methods := map[string][]string{}
	for _, rt := range a.routes() {
		var mws []middleware
		if rt.strict {
			mws = append(mws, a.rateLimit(a.authLimiter))
		}
		if rt.action != "" {
			mws = append(mws, a.authenticate, a.authorize(rt.action))
		}
		mux.Handle(rt.method+" "+rt.path, chain(a.handle(rt.h), mws...))
		methods[rt.path] = append(methods[rt.path], rt.method)
	}
	// A method-less pattern catches the wrong methods for a known path, so
	// 405 comes back as JSON with an Allow header instead of plain text.
	for path, ms := range methods {
		sort.Strings(ms)
		allow := strings.Join(ms, ", ")
		mux.Handle(path, a.handle(func(w http.ResponseWriter, _ *http.Request) error {
			w.Header().Set("Allow", allow)
			return errMethodNotAllowed()
		}))
	}
	mux.Handle("/", a.handle(func(http.ResponseWriter, *http.Request) error {
		return errNotFound("route")
	}))

	return chain(mux,
		a.recoverer,
		a.requestID,
		a.accessLog,
		a.securityHeaders,
		a.cors,
		a.rateLimit(a.limiter),
		a.limitBody,
	)
}
