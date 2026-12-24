# Module 4: Backend development with Go (Days 51–75)

Across the module, one project grows step by step: **Addis Eats**, a
food-ordering API for Addis Ababa.

- **Days 51–56:** five routes.
- **Days 57–63:** a secured, versioned REST service.
- **Days 64–69:** files, email, live updates and background work added.
- **Days 70–75:** audited, documented and frozen as the capstone. The
  capstone lives in its own repository.

| Folder | Days | What is in it |
|---|---|---|
| [`day-51-to-56`](day-51-to-56/) | 51–56 | Go toolchain and language basics, `net/http`, interfaces and `encoding/json`. The first API: `GET /health`, `GET /menu`, `GET /menu/{id}`, `POST /orders`, `GET /orders/{id}`, with a response envelope and a store interface. |
| [`day-57-to-63`](day-57-to-63/) | 57–63 | Versioned `/v1` routes, pagination and filtering, `PATCH /orders/{id}`, and 422 validation through one error door. A middleware chain, `log/slog` with redaction, and an OpenAPI document. JWT access tokens with refresh rotation, bcrypt, and constant-time login. Role and ownership checks (404 for other users' orders, a permission matrix test), rate limits, body and page caps, mass-assignment protection, security headers, a CORS allowlist, and a 9-check audit script. |
| [`day-64-to-69`](day-64-to-69/) | 64–69 | Multipart uploads with temp-and-rename storage and an orphan sweep. A notifier interface (SMTP and log) with an outbox. A WebSocket order stream (auth before upgrade, origin check, SSE comparison). A complaint classifier with timeout, token budget, response validation and offline tests. A worker pool, tickers and graceful shutdown. A Postman/Newman contract suite. |
| [`day-70-to-75`](day-70-to-75/) | 70–75 | An integration audit tool (endpoint, middleware, interface and config inventory, plus coherence checks). The capstone design document, Build I–III notes, the freeze checklist, the demo script, and review prep (seven questions, decisions and trade-offs). |

## Running any folder

Each folder is its own Go module (Go 1.22) with its own README.

```bash
cd day-57-to-63
go run ./cmd/api
gofmt -l .          # prints nothing
go vet ./...        # prints nothing
go build ./...
go test -race ./... # the race detector needs cgo; without a C compiler:
docker run --rm -v "$PWD":/src -w /src golang:1.22 go test -race ./...
```

Every folder passes all four checks.
