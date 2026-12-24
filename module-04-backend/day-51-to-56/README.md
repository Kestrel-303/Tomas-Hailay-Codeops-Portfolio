# Days 51–56: Go fundamentals and the first Addis Eats API

This week goes from "what does a backend do" to a running JSON API with five
routes, a response envelope and a store behind an interface.

```bash
go run ./cmd/addis-eats          # listens on :8080, PORT overrides
go test ./...                    # unit, handler and example tests
go test -race ./...              # needs cgo (a C compiler) on the machine
```

## Layout

| Path | Day | What it shows |
|---|---|---|
| `internal/money` | 52 | `Santim` integer money, parsing "185.50", receipt formatting |
| `internal/basics` | 52–53 | slices, maps, sorting, errors, goroutines with `sync.WaitGroup` and `sync.Mutex` |
| `internal/foundations` | 54 | the `http.Handler` interface, middleware as wrappers, strict JSON decoding |
| `internal/menu`, `internal/order` | 55 | domain types with JSON tags, server-side pricing |
| `internal/store` | 56 | `Store` interface, a mutex-guarded in-memory store, random IDs |
| `internal/web` | 55–56 | handlers, the five routes and the `{ok, data, error}` envelope |
| `cmd/addis-eats` | 55 | `main` with timeouts and graceful shutdown on Ctrl+C |

## Day 51: backend fundamentals

A backend takes a request, decides who is asking and whether they may,
does the work against stored data, and answers in a format the client can
rely on. For Addis Eats that means customers browse a menu and place
orders, restaurants prepare them and couriers deliver them. Every later day
adds one of those concerns, but the request → handler → store → response
path stays the same.

The HTTP basics we keep coming back to:

- **Methods carry intent.** GET reads and is safe to repeat, POST creates,
  PATCH changes part of something, DELETE removes.
- **Status codes are part of the contract.** 200 OK, 201 Created (with a
  `Location` header), 400 for a request we cannot use, 404 for a missing
  resource, 405 for a wrong method, 500 when the fault is ours.
- **JSON is the body format.** Field names are snake_case on the wire.

## Day 52: toolchain and language setup

```bash
go mod init addiseats/day51to56   # creates go.mod
go fmt ./...   # or gofmt -l . to list unformatted files
go vet ./...   # catches bugs the compiler allows
go build ./... # compiles every package
go test ./...  # runs *_test.go, including Example functions
```

`internal/money` is the first real decision: **money is never a float.**
`0.1 + 0.2` is not `0.3` in floating point, and a receipt that is off by a
santim is a bug. Prices are `Santim` (int64), and `money.Parse("185.50")`
refuses negatives and a third decimal place.

## Day 53: language practice

`internal/basics` uses restaurant problems to practise the language:

- `WithVAT` adds 15% VAT in integer basis points, rounding half up.
- `SplitBill` splits a total so the shares always add back up; leftover
  santim go to the first people.
- `TopSellers` sorts map entries with a tie-breaker so output is stable.
- `CountOrders` fans out one goroutine per batch and merges into a shared
  map under a mutex. The race detector (`-race`) proves the locking.

## Day 54: framework foundations

Go's standard library is the framework. `internal/foundations` shows the
three pieces everything later builds on:

1. **`http.Handler` is an interface** with one method, `ServeHTTP`. Any type
   with it can serve requests, and `http.HandlerFunc` turns a plain function
   into one.
2. **Middleware is a function from handler to handler.** `Chain(h, a, b)`
   runs `a`, then `b`, then `h`. `Logger` and `Recover` are the first two.
3. **Decoding JSON strictly.** `DecodeJSON` rejects unknown fields, wrong
   types, empty bodies and trailing data, and turns the decoder's errors
   into messages a client can act on.

## Day 55: the first API

| Method | Path | Answer |
|---|---|---|
| GET | `/health` | `200 {"ok":true,"data":{"status":"up"}}` |
| GET | `/menu` | all dishes; `?category=drinks` filters |
| GET | `/menu/{id}` | one dish, or 404 |
| POST | `/orders` | 201 with `Location: /orders/{id}`, or 400 |
| GET | `/orders/{id}` | one order, or 404 |

Go 1.22 patterns put the method and the wildcard in the route itself
(`"GET /menu/{id}"`, read with `r.PathValue("id")`), and the mux answers a
wrong method with 405 on its own.

The client sends only dish IDs and quantities:

```bash
curl -s -X POST localhost:8080/orders \
  -d '{"items":[{"dish_id":"dsh_kitfo","quantity":2}]}'
```

`order.Build` looks every dish up, refuses unknown or unavailable dishes and
quantities outside 1–20, and computes the total from menu prices. A client
can never choose its own price.

## Day 56: envelope and store interface

**Envelope.** Every body has the same outer shape, so a client checks `ok`
first:

```json
{"ok": true,  "data": {"id": "ord_5f0c...", "total_santim": 82100}}
{"ok": false, "error": {"code": "not_found", "message": "no order with that id"}}
```

**Store interface.** Handlers depend on `store.Store`, not on maps. The
in-memory version uses a `sync.RWMutex` because net/http serves each request
on its own goroutine, and `TestOrdersConcurrently` creates 50 orders at once
to prove it. Order IDs are `ord_` plus 24 hex characters from
`crypto/rand`; counting IDs would let anyone guess other people's orders.

## What this week leaves for later

There's no versioning, no authentication and no validation beyond the order
rules yet. Days 57–63 add those, on top of the same handler, store and
envelope shape.
