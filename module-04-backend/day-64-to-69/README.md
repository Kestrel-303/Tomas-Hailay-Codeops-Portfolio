# Days 64–69: uploads, notifications, real time, classification, background jobs and contract tests

Each day adds one package under `internal/`. `cmd/demo` wires all of them
into a small server, and `postman/` holds the contract tests for the Days
57–63 API.

```bash
go test ./...              # every package plus an end-to-end demo test
go test -race ./...        # needs cgo (a C compiler)
go run ./cmd/demo          # :8081, uploads go to ./uploads (git-ignored)
```

| Package | Day | What it does |
|---|---|---|
| `internal/storage` | 64 | `Local` file store with temp-and-rename writes, image sniffing, multipart reading, orphan sweep |
| `internal/notify` | 65 | `Notifier` interface, `LogNotifier`, `SMTPNotifier`, and an `Outbox` with retry backoff and dead-lettering |
| `internal/realtime` | 66 | `Hub` for per-order events and a WebSocket handler (`github.com/coder/websocket`) |
| `internal/ai` | 67 | complaint `Classifier`: keyword `Stub`, `HTTPClassifier` with timeout, token cap and daily budget, and `Fallback` |
| `internal/jobs` | 68 | worker `Pool` with a bounded queue, `Every` for tickers, and drain-on-shutdown |
| `postman/` | 69 | 85 requests in 6 folders, with a local environment |

## Day 64: file uploads

```bash
curl -F image=@kitfo.png localhost:8081/dishes/dsh_kitfo/image
```

1. **Cap the body first.** `storage.FormFile` wraps the body in
   `http.MaxBytesReader` (the image limit plus room for multipart headers)
   before parsing anything.
2. **`ParseMultipartForm(1 MB)`** keeps up to 1 MB in memory and spills the
   rest to temp files. The cleanup function calls
   **`MultipartForm.RemoveAll()`** to delete them. It is returned even on
   errors, and callers `defer` it straight away.
3. **Never trust the client's type or name.** `SaveImage` sniffs the first
   512 bytes with `http.DetectContentType`. Only JPEG, PNG and WebP pass,
   and a script named `cat.png` is refused with 415. The stored name is
   random (`dish_<24 hex>.png`), so it cannot collide, be guessed or carry
   a path.
4. **Temp-and-rename.** `Local.Put` streams into `.tmp/upload-*`, refuses
   anything over the limit, calls `Sync`, then `os.Rename`s into place.
   Readers never see half a file.
5. **Orphan sweep.** If a dish gets a new image, or a record is never saved,
   the old file has no owner. `SweepOrphans(keep, grace, now)` deletes
   files `keep` does not claim, plus stale temp files, but only after a
   grace period so an upload still in flight survives. The demo runs it
   every 10 minutes.

Images are served with `http.ServeContent` (Range and `If-Modified-Since`
support) and `X-Content-Type-Options: nosniff`.

## Day 65: email and notifications

- **`Notifier`** has one method, `Send(ctx, Message)`.
  - `LogNotifier` is the development default. It logs a masked address
    (`a***@addiseats.test`) and the subject, but not the body.
  - `SMTPNotifier` builds an RFC 5322 message and sends it with
    `net/smtp`. Any CR or LF in From, To or Subject is refused
    (`ErrHeaderInjection`), because a line break there would let input add
    its own `Bcc:`. `net/smtp` has no context support, so the send runs in
    a goroutine and `Send` stops waiting at the timeout.
- **Outbox pattern.** Handlers never call the mail server. They
  `Enqueue`, and a ticker calls `Flush`:
  - A failure is retried after 1×, 2×, 4× … the base delay.
  - After `maxAttempts` the entry is marked dead and kept for someone to
    inspect.
  - Sent entries are pruned after an hour.

  A slow or broken mail server never slows an order update, and a failed
  send is retried instead of lost. The store here is memory; with a
  database the outbox row would be written in the same transaction as the
  order change.

## Day 66: WebSockets and real time

`realtime.Handler` streams `{"order_id","status","at"}` events for one
order:

1. **Subscribe first**, then read the current status, so no event can fall
   between the snapshot and the subscription.
2. **Authorise before the upgrade.** The `Authorizer` sees the plain HTTP
   request. No token is a 401, and someone else's order is a 404, the same
   as a missing order. After `websocket.Accept` there is no status code
   left to refuse with.
3. **`OriginPatterns`** lists the allowed browser origins
   (`localhost:3000`). Any other `Origin` gets 403 from `Accept`, which
   stops other sites from opening a socket with a user's cookies.
4. The stream is one-way. `CloseRead` handles control frames and cancels
   the context when the client leaves. A ping every 25 s keeps proxies
   from dropping idle connections. Every write has a timeout.
5. `delivered` and `cancelled` end the stream with a normal close.
   `Hub.Close()` at shutdown sends "going away".

`Hub.Publish` never blocks. A subscriber with a full buffer misses the
event (counted in `Dropped`) instead of stalling the order update. The hub
is per process; several instances would need a shared broker.

**WebSockets or Server-Sent Events?** SSE (`text/event-stream`) is plain
HTTP, works through every proxy, reconnects on its own and fits one-way
status updates well. We use WebSockets because the curriculum targets
them and because the same connection can later carry chat between
customer and courier, which SSE cannot (it is server-to-client only). The
costs are an upgrade step, origin checks we must do ourselves, and our own
keep-alive pings.

## Day 67: complaint classification

A complaint comes back as one of six categories and one of three
priorities, so support staff see urgent ones first.

| Guard | How |
|---|---|
| Timeout | `context.WithTimeout` around the HTTP call |
| Token cap | `max_tokens` on every request; input truncated to `MaxInputChars` |
| Cost cap | `Budget` reserves the worst case before calling, settles to real usage after, resets each UTC day, and refuses with `ErrBudgetExceeded` |
| Prompt injection | the system prompt says to treat the complaint as data; the answer is validated anyway |
| Response validation | `parseAnswer` decodes with `DisallowUnknownFields`, refuses trailing text, checks both enums and limits the summary to 200 characters on one line |
| Outage | `Fallback{Primary: HTTP, Secondary: Stub}` drops to the keyword stub on any error and reports it through `OnError` |

All tests run offline. `httptest` servers play the model, covering a good
answer, a 500, a malformed answer and a slow answer that hits the timeout.
`Stub` is deterministic.

## Day 68: concurrency and background jobs

- **`Pool`** starts N workers reading a buffered channel.
  - `Submit` never blocks. A full queue returns `ErrQueueFull`, so a burst
    is refused with 503 instead of growing memory without limit.
  - A panicking job is recovered and counted, and the worker survives.
  - `Shutdown(ctx)` stops intake, lets the queue drain and, if the
    deadline passes, cancels the jobs' context.
- **`Every(interval, fn)`** runs a ticker. The `stop` function waits for a
  run in progress, so after it returns nothing is still running.
- **Shutdown order** (in `cmd/demo/main.go`; the end-to-end test checks
  the order in the log):
  1. `srv.Shutdown`: stop taking requests and finish in-flight ones.
  2. `hub.Close`: WebSocket clients get "going away".
  3. Stop the tickers, so nothing new gets scheduled.
  4. `pool.Shutdown`: running jobs may still enqueue notifications.
  5. A final `outbox.Flush`, so those notifications go out.

## Day 69: API contract testing with Postman and Newman

`postman/addis-eats-api.postman_collection.json` targets the Days 57–63
API:

| Folder | Covers |
|---|---|
| 1. System and headers | health, OpenAPI, JSON 404/405, security headers, CORS allowlist |
| 2. Auth | a login per role that **stores tokens for later requests**; register, mass-assignment 400, 422 with `fields`, 409, the same 401 for wrong password and unknown email, refresh rotation, reuse revoking the family, logout |
| 3. Dishes | ID lookup chained into variables, filters, the page cap, pagination meta, 404, create, update, 401 and 403 |
| 4. Orders | server-side totals, client-set total refused, 422, scoped reads (404 for another customer), the full status walk, 409 |
| 5. Authorisation matrix | 21 cells: three endpoints × seven actors |
| 6. Rate limit | loops login with `pm.execution.setNextRequest` until a 429 with `Retry-After` |

Run it:

```bash
cd ../day-57-to-63
AUTH_RATE_LIMIT_PER_MIN=30 go run ./cmd/api      # 30 so the auth folder fits in one minute
cd ../day-64-to-69
npx newman@6 run postman/addis-eats-api.postman_collection.json \
  -e postman/local.postman_environment.json
```

The last run executed 116 requests (the rate-limit loop repeats one) with
146 assertions and 0 failures.
