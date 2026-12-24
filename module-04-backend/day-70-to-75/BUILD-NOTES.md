# Build I–III: consolidation notes

The capstone was built in three passes. Each pass started from the
exercises in this module and ended with `make verify` green. These notes
record what moved where, what changed on the way in, and what broke.

## Build I: the core API (from Days 51–63)

**Brought in**

- **Domain packages:** `menu`, `order`, `user` and `auth` from
  `day-57-to-63`, unchanged apart from package paths.
- **`cmd/api`:**
  - config loading
  - the error door
  - request decoding and validation
  - structured logging with redaction
  - the middleware chain
  - auth, dish and order handlers
  - demo seed data

**Changed on the way in**

- The route struct gained `strict`, `maxBody` and `queryToken`, so the
  route table, not the handlers, decides:
  - which routes get the stricter auth limiter
  - which body cap applies
  - which routes accept a token in the query string (only the stream)
- `limitBody` became `limitBody(n)` so uploads can have a larger cap than
  JSON.
- The Days 57–63 OpenAPI file was replaced by `docs/swagger.json` and
  `docs/swagger.yaml`. Both are served by the API, and a test checks
  that both list exactly the routes in the table.

**What broke and how it was fixed**

- **`PORT=0` was rejected by config.** Tests that start the real `run`
  need a free port, so 0 is now allowed and documented as "any free
  port".
- **A test used a helper that only existed in the old folder.** It now
  creates the courier through `app.users`, like production code does.

## Build II: files, notifications and live updates (from Days 64–66)

**Brought in**

- `storage`: local store and image checks.
- `notify`: log and SMTP notifiers, plus the outbox.
- `realtime.Hub`: now `order.Hub`, because order events are the only
  thing it carries.

**Changed on the way in**

- **Dishes and images.** `menu.Dish` gained `ImageKey` (hidden from JSON)
  and `ImageURL`. Uploading writes the new file first, then swaps the key inside
  `menu.Update`:
  - If the update fails, the new file is deleted and the current photo
    stays.
  - If it succeeds, the previous file is deleted.
  - The orphan sweep is the backstop for any delete that fails.
- **Status changes.** `afterStatusChange` runs after every create and
  every status change:
  1. Publish to the hub.
  2. Queue a pool job that writes the customer email to the outbox.
- **The status writer.** It had to support `Hijack` and `Unwrap`, so the
  WebSocket upgrade works through the access-log middleware.
- **Stream errors.** The stream handler answers 426 for a plain HTTP
  request. It clears the server's read and write deadlines with
  `http.ResponseController` before upgrading, so long streams are not cut
  off at `WriteTimeout`.
- **WebSocket origins.** The origin allowlist is derived from
  `CORS_ALLOWED_ORIGINS`, so there is one list to configure, not two.

**What broke and how it was fixed**

- **A storage test failed only in the Linux container.** It relied on the
  `.txt` MIME type, which the slim image does not have. The test now uses
  `.json`, which Go knows built in.

## Build III: complaints, jobs and shutdown (from Days 67–69)

**Brought in**

- `ai`: stub, HTTP classifier, budget and fallback.
- `jobs`: pool and ticker.
- The Postman collection, regenerated for the capstone: 99 requests in
  9 folders.

**Added**

- **Complaints.** Added `order.Complaint` and `ComplaintMemory`; urgent
  complaints are listed first. Two new matrix actions:
  - `complaint:create`: customers, own orders only
  - `complaint:read`: admins
- **Health counters.** `/v1/health` reports job and outbox counters, so
  overload is visible without logs.
- **Ordered shutdown in `run`**, which logs each step:
  1. http
  2. hub
  3. tickers
  4. pool
  5. outbox

  `TestRunShutsDownInOrder` reads those logs.
- **`scripts/audit.sh`:** nine live security checks against a
  self-started server, plus five grep coherence checks.

**What broke and how it was fixed**

- **The swagger YAML quoted every string.** A Postman test that matches
  `^openapi: 3` failed. The generator now writes plain scalars where YAML
  allows them, and a YAML parser confirmed the file still equals the
  JSON.
- **Postman deprecated `postman.setNextRequest`.** The collection now
  uses `pm.execution.setNextRequest`.
- **The rate-limit loop gave up too early.** With bcrypt cost 12, each
  failed login takes about a second, so the per-minute bucket refilled
  before the loop's 40 tries ran out. The Newman runner now starts the
  server with `BCRYPT_COST=4`, and the loop allows 120 tries.
- **The README claimed 8 interfaces.** The integration audit tool counted
  7; the eighth was `http.Handler`, which is not ours. The README was
  corrected before the tag.

## Lessons kept

- Every deviation between the exercises and the capstone happened at a
  seam (an interface, the route table, the config struct), never inside a
  handler. That is the argument for having those seams.
- Running the race tests in the same image CI would use (`golang:1.22`)
  caught one environment difference that local runs could not.
- Counting things with a tool beats counting them by hand. Both
  inventory mistakes were caught that way.
