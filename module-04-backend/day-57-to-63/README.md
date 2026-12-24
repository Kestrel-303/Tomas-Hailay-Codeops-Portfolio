# Days 57–63: REST design, validation, auth, authorisation and security

The Day 56 API grows into a versioned `/v1` service with validation, one
error door, a middleware chain, structured logs, an OpenAPI document, JWT
authentication with refresh rotation, role and ownership checks, and the
security layer.

```bash
go run ./cmd/api                      # :8080, demo data loaded in development
go test ./...                         # API, middleware, matrix, auth and store tests
go test -race ./...                   # needs cgo (a C compiler)
bash scripts/security-audit.sh        # 9 live checks against a fresh server
```

Demo accounts (development only; the server refuses `SEED_DEMO_DATA=true`
in production) all use the password `DemoPass!2026`:

| Email | Role | Restaurant |
|---|---|---|
| almaz@addiseats.test | customer | |
| bereket@addiseats.test | customer | |
| kitchen@kategna.test | restaurant | rst_kategna |
| kitchen@yod.test | restaurant | rst_yod |
| rider@addiseats.test | courier | |
| ops@addiseats.test | admin | |

## Layout

```
cmd/api/
  main.go            composition root, server timeouts, graceful shutdown
  config.go          every environment variable, checked at start-up
  routes.go          the single routes table and the middleware order
  middleware.go      recover, request ID, access log, headers, CORS, rate limit, body cap, auth
  errors.go          the single error door and the envelope writers
  request.go         strict JSON decoding, the validator, pagination
  logging.go         slog JSON logger with redaction
  handlers_*.go      health, auth, dishes, orders
  seed.go            demo accounts and dishes
internal/menu        dishes, filters, pagination, atomic Update
internal/order       orders, the status transition table, CanSee
internal/user        accounts and roles
internal/auth        bcrypt, JWT access tokens, refresh rotation, permission matrix
docs/openapi.yaml    served at GET /v1/docs/openapi.yaml
scripts/security-audit.sh
```

## Day 57: REST API design

| Method | Path | Who | Notes |
|---|---|---|---|
| GET | `/v1/health` | anyone | |
| GET | `/v1/docs/openapi.yaml` | anyone | the spec below |
| POST | `/v1/auth/register` | anyone | creates a **customer** |
| POST | `/v1/auth/login` | anyone | access + refresh token |
| POST | `/v1/auth/refresh` | anyone with a refresh token | rotates it |
| POST | `/v1/auth/logout` | anyone with a refresh token | revokes its family, always 204 |
| GET | `/v1/me` | any signed-in role | |
| GET | `/v1/dishes` | anyone | `category`, `restaurant_id`, `available`, `q`, `page`, `per_page` |
| GET | `/v1/dishes/{id}` | anyone | |
| POST | `/v1/dishes` | restaurant, admin | 201 + `Location` |
| PATCH | `/v1/dishes/{id}` | the dish's restaurant, admin | partial update |
| POST | `/v1/orders` | customer | priced on the server, 201 + `Location` |
| GET | `/v1/orders` | any signed-in role | scoped, `status`, `page`, `per_page` |
| GET | `/v1/orders/{id}` | whoever can see it | otherwise 404 |
| PATCH | `/v1/orders/{id}` | per the transition table | `{"status": "..."}` |

Design choices:

- **Versioned paths** (`/v1`) so a breaking change can ship as `/v2` next
  to the old one.
- **Plural nouns, HTTP verbs.** `PATCH /v1/orders/{id}` changes status;
  there is no `/acceptOrder`.
- **Pagination** returns `meta: {page, per_page, total, total_pages}`.
  `per_page` defaults to 20 and is clamped to 50.
- **Order status** follows one table in `internal/order`:

  | From | To | Who |
  |---|---|---|
  | placed | accepted | restaurant, admin |
  | placed | cancelled | customer, restaurant, admin |
  | accepted | preparing / cancelled | restaurant, admin |
  | preparing | ready / cancelled | restaurant, admin |
  | ready | picked_up | courier (claims it), admin |
  | picked_up | delivered | the claiming courier, admin |

  A move that is not in the table is a **409**. One that is in the table
  but not for your role is a **403**.

## Day 58: validation and the single error door

Handlers have the signature `func(w, r) error`. They never write an error
response themselves: they return an error, and `errors.go` decides the
status and body. That file is the only place that calls `WriteHeader`.

```json
{"ok": false, "error": {
  "code": "validation_failed",
  "message": "some fields are invalid",
  "fields": {"email": "must be a valid email address", "password": "must be at least 10 characters"},
  "request_id": "req_9c1f0e2a7b3d4c5e"}}
```

- The `validator` collects **every** bad field before answering, so a
  client fixes them all at once. The answer is **422** with `fields`.
- Malformed JSON is 400 `bad_json`. An unknown field is 400
  `unknown_field`. The wrong Content-Type is 415. A body over the cap is
  413.
- Domain errors map in one switch: `menu.ErrNotFound` and
  `order.ErrNotFound` give 404, `ErrInvalidTransition` gives 409, and
  `user.ErrEmailTaken` gives 409. Anything unknown becomes a 500 with a
  generic message, and the real error goes only to the log.

## Day 59: the middleware chain

`routes.go` documents the order, outermost first:

1. `recoverer`: a panic becomes a JSON 500 and a log line.
2. `requestID`: reuses a safe incoming `X-Request-ID` or makes one.
3. `accessLog`: one line after the response, so it knows the status.
4. `securityHeaders`
5. `cors`
6. `rateLimit` (global, per IP)
7. `limitBody`

Then, per route: the stricter auth limiter on `/v1/auth/*`, followed by
`authenticate` and `authorize(action)` on protected routes. Recover sits
outside everything so it also catches panics in middleware. Rate limiting
sits before the body cap so a flood never reaches body parsing.

## Day 60: structured logging and OpenAPI

- `log/slog` with the JSON handler. Keys are snake_case (`request_id`,
  `duration_ms`, `client_ip`), and a test fails on any other spelling.
- **Redaction** happens in `ReplaceAttr`: `password`, `token`,
  `access_token`, `refresh_token`, `authorization`, `cookie` and `secret`
  are logged as `[REDACTED]` wherever they appear.
- The access log records the path but **not the query string**, which can
  carry tokens or search terms.
- `docs/openapi.yaml` is embedded in the binary and served at
  `/v1/docs/openapi.yaml`. `TestOpenAPIMatchesRoutes` compares the spec's
  paths and methods with the routes table, so the two cannot drift.

## Day 61: JWT authentication

- **Passwords** use bcrypt (cost 12; tests use 4). Anything over 72 bytes
  is refused, because bcrypt would silently ignore the rest.
- **Constant-time login.** An unknown email still runs a bcrypt compare
  against a dummy hash. Unknown email and wrong password return the same
  401 with the same message after the same delay, so the endpoint cannot
  be used to find out which emails are registered.
- **Access tokens** are HS256 JWTs from `github.com/golang-jwt/jwt/v5`,
  valid for 15 minutes. Verification pins the algorithm to HS256 (which
  blocks `alg: none` and algorithm swaps) and requires issuer, audience and
  expiry.
- **Refresh tokens** are 32 random bytes; only their SHA-256 is stored.
  Each refresh marks the old token used and returns a new one in the same
  family. **Reuse of a used token revokes the whole family**, because two
  holders means one is a thief. Logout revokes the family.
- `JWT_SECRET` must be at least 32 characters and is required in
  production. In development a random one is generated at start-up.

## Day 62: authorisation and protected routes

Two checks, in this order:

1. **Role (the permission matrix)** in `internal/auth/policy.go`, applied by
   the `authorize` middleware from the route's `action`:

   | Action | customer | restaurant | courier | admin |
   |---|:-:|:-:|:-:|:-:|
   | dish:create | | ✓ | | ✓ |
   | dish:update | | ✓ | | ✓ |
   | order:create | ✓ | | | |
   | order:read | ✓ | ✓ | ✓ | ✓ |
   | order:update | ✓ | ✓ | ✓ | ✓ |
   | profile:read | ✓ | ✓ | ✓ | ✓ |

2. **Ownership** in the handler. `orderFor` is the only way an order is
   loaded by path ID. It applies `order.CanSee`, and an order you cannot
   see is a **404**, identical to one that does not exist, so IDs cannot
   be probed:
   - Customers see their own orders.
   - Restaurants see orders placed with them.
   - Couriers see ready orders nobody has claimed, plus the ones they
     claimed.
   - Admins see everything.

   Dishes are public, so editing another restaurant's dish is a 403.

`TestPermissionMatrix` runs every cell (11 endpoints × 7 actors = 77
cells) against the real handler. `TestOrderListsAreScoped` checks what
each role gets from `GET /v1/orders`.

## Day 63: API security

| Control | Where |
|---|---|
| Per-IP token bucket (`golang.org/x/time/rate`), plus a stricter limiter on auth routes, 429 + `Retry-After` | `middleware.go` |
| Body cap via `MaxBytesReader` (and an early `Content-Length` check) → 413 | `limitBody` |
| Page cap of 50 | `request.go` |
| Mass-assignment guard: `DisallowUnknownFields` on every body; role is not a sign-up field | `decodeJSON` |
| nosniff, frame DENY, CSP `default-src 'none'`, no-referrer, `no-store`; HSTS in production | `securityHeaders` |
| CORS allowlist from `CORS_ALLOWED_ORIGINS`; `*` is refused at start-up | `cors`, `config.go` |
| Server timeouts and a 16 KB header cap | `main.go` |
| Client IP from the TCP peer, not `X-Forwarded-For` (no trusted proxy here) | `clientIP` |

`scripts/security-audit.sh` checks nine of these against a live server:

1. Security headers
2. CORS allowlist
3. Missing or forged token gives 401
4. Cross-user order gives 404
5. Customer creating a dish gives 403
6. Role mass assignment is refused
7. Oversized body gives 413
8. Page cap
9. Login rate limit

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | 8080 | listen port (0 = any free port) |
| `APP_ENV` | development | `development` or `production` |
| `JWT_SECRET` | random in development | at least 32 characters; required in production |
| `ACCESS_TOKEN_TTL` | 15m | access token lifetime |
| `REFRESH_TOKEN_TTL` | 168h | refresh token lifetime |
| `CORS_ALLOWED_ORIGINS` | http://localhost:3000 | comma-separated origins |
| `RATE_LIMIT_RPS` | 10 | per-IP requests per second |
| `RATE_LIMIT_BURST` | 20 | per-IP burst |
| `AUTH_RATE_LIMIT_PER_MIN` | 10 | per-IP calls per minute to `/v1/auth/*` |
| `MAX_BODY_BYTES` | 1048576 | request body cap |
| `BCRYPT_COST` | 12 | 4–14, at least 10 in production |
| `DELIVERY_FEE_SANTIM` | 3500 | flat delivery fee |
| `LOG_LEVEL` | info | debug, info, warn, error |
| `SEED_DEMO_DATA` | true (dev) / false (prod) | load demo accounts and dishes |
