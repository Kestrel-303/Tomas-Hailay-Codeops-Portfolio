> Copy of `docs/REVIEW.md` from the Addis Eats API capstone repository. Commands and paths are relative to that repository's root.

# Review and assessment checklist

## Seven questions for the review

Answer each one in two or three sentences, and point to the file or test
that proves the answer.

1. **What does a request go through, from the socket to the response?**
   - Global middleware, in this order: recoverer, request ID, access log,
     security headers, CORS, per-IP limit.
   - Then the route's own chain: body cap, the auth limiter on
     `/v1/auth/*`, authenticate, authorize against the matrix.
   - Then the handler, which returns an error to `errors.go`.
   - Proof: `cmd/api/routes.go` (the order is documented above `routes()`),
     `TestSecurityHeadersOnEveryResponse`, `TestBodyLimit`, `TestAuthRoutesHaveStricterLimit`.

2. **How do you stop one user from reading another user's data?**
   - The role check comes from `auth.Matrix`.
   - The ownership check is `order.CanSee`, called by `orderFor` on every
     `/orders/{id}` route, including the stream.
   - Failing either gives 404. Lists filter with the same function.
   - Proof: `authz_test.go` (105 cells), audit S4 and C1.

3. **What happens when the login secret leaks, or a refresh token is
   stolen?**
   - Access tokens expire in 15 minutes.
   - Refresh tokens rotate on every use. Reusing an old one revokes the
     whole family, so the thief and the victim are both logged out and
     the victim logs in again.
   - Rotating `JWT_SECRET` invalidates every access token.
   - Proof: `TestRefreshRotationAndReuse` in `internal/auth/auth_test.go`.

4. **Why is money an integer, and where is the price decided?**
   - Floating point cannot represent 0.10 birr exactly.
   - The server reads prices from the menu at order time and stores them
     on the order lines.
   - A client cannot send a price: unknown fields are refused.
   - Proof: `handlers_orders.go`, `internal/money` in day-51-to-56.

5. **What runs outside the request, and what happens when it fails?**
   - Status changes publish to the hub (non-blocking) and queue a pool
     job, which writes to the outbox.
   - The outbox retries with doubling delays, then dead-letters.
   - A full pool gives 503 with `Retry-After`.
   - A failing model falls back to the stub.
   - Proof: `TestOutboxRetriesWithBackoffThenDeadLetters`, `internal/jobs`,
     `capstone_test.go`.

6. **What does Ctrl+C do, and why in that order?**
   - HTTP stops first, so no new work arrives.
   - Then the hub closes, then the tickers stop, then the pool drains,
     and the outbox is flushed last.
   - Producers stop before the things they feed.
   - Proof: `TestRunShutsDownInOrder`.

7. **What would you change first for production, and what is
   deliberately left out?**
   - **First change:** a database behind the existing store interfaces,
     and a shared broker for the hub and rate limits.
   - **Left out:**
     - TeleBirr charging (only modelled)
     - multi-instance real time
     - a support assistant (the model only classifies)
   - Proof: README "Known limitations" and "Out of scope", and
     `DECISIONS.md`.

## Architecture decisions and trade-offs (summary)

`DECISIONS.md` has each entry in full.

| Decision | Gained | Paid |
|---|---|---|
| Standard library `ServeMux` | no framework to learn or upgrade | JSON 404/405 written by hand |
| Handlers return `error`, one status writer | uniform errors, request IDs everywhere | one switch to maintain |
| Integer santim | exact totals | display needs dividing by 100 |
| Random IDs, 404 for others' orders | no enumeration, no existence leak | permission bugs look like "not found" |
| Transition table | illegal moves impossible | edit the table to add a status |
| Short JWT plus rotating refresh | stateless checks, revocable sessions | access tokens live out their 15 minutes |
| `DisallowUnknownFields` | no mass assignment | clients cannot send extra fields |
| In-process outbox and pool | fast requests, visible overload | pending email lost on crash |
| WebSocket hub per process | simple, testable | one instance only |
| Model classifies, never replies | fails safe, capped cost | humans still write replies |
| Memory stores behind interfaces | no database yet, easy swap | restart wipes data |

## Before the review

- [ ] `make verify` is green on a fresh clone. Without cgo, run it in
      Docker.
- [ ] `make api-test` passes: all Postman requests, 0 failed assertions.
- [ ] Tag `v1.0-capstone` points at the commit being reviewed.
- [ ] `git status` is clean, and no `.env`, binaries or uploads are
      tracked.
- [ ] The demo script was rehearsed once, end to end, in under 10
      minutes.
