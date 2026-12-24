> Copy of `docs/DESIGN.md` from the Addis Eats API capstone repository. Commands and paths are relative to that repository's root.

# Addis Eats API: design document

## Problem

In Addis Ababa, small restaurants take delivery orders by phone and
Telegram. Orders get lost, prices are miscalculated, and customers ring
back to ask "where is my food?". Addis Eats is the backend for one app
that customers, restaurants and couriers share. It prices orders
correctly, moves each order through a fixed set of steps, and tells
everyone the moment the status changes.

## Users and roles

| Role | Who | Main jobs |
|---|---|---|
| customer | anyone who registers | browse dishes, order, watch an order live, cancel before it is accepted, complain |
| restaurant | a kitchen account tied to one `restaurant_id` | manage its own dishes and photos, accept and prepare its own orders |
| courier | a rider account | see ready orders nobody has claimed, pick one up, deliver it |
| admin | operations staff | see and fix everything, work the complaint queue |

Registration always creates a customer. The other roles are created by
operations, and in this module they come from seed data.

## Scope

### Must (done)

- Menu: list with filters and pagination, read, create, partial update.
- Orders priced on the server in integer santim, with the delivery fee.
- A status machine with role-checked transitions and courier claiming.
- Ownership: every list and read is scoped to what the caller may see.
  Other people's orders are 404.
- Auth: register, login, refresh rotation with reuse detection, and
  logout.
- Validation with field-level 422 errors. Unknown fields are refused.
- Security:
  - security headers
  - CORS allowlist
  - per-IP rate limits, stricter on auth
  - body caps
  - `per_page` cap
- Structured JSON logs with secrets redacted.
- An OpenAPI document that tests keep in sync with the route table.

### Should (done)

- Dish photos: sniffed type, size cap, temp-and-rename write, and a sweep
  for orphaned files.
- Email on every status change, through an outbox with retries.
- A live order-status WebSocket.
- Complaint classification with a model, a budget and a fallback.
- A bounded worker pool and ordered graceful shutdown.
- A Postman collection that runs the whole contract, including the
  permission matrix.

### Will not (this module)

- Charging TeleBirr. The payment method is recorded only.
- A database. Stores are in memory behind interfaces.
- More than one instance (hub, limits and outbox are per-process).
- A support chat assistant. The model only labels complaints.
- Courier GPS tracking, ratings, promotions.

## Shape of the system

```
               ┌───────────── cmd/api ─────────────┐
 request ──►   │ global middleware → route table    │
               │ → per-route: body cap, auth limit, │
               │   authenticate, authorize          │
               │ → handler (returns error)          │
               │ → errors.go (only status writer)   │
               └──┬─────────┬─────────┬─────────┬───┘
                  │         │         │         │
              menu.Store order.Store user.Store storage.Store
                  │         │
                  │     order.Hub ──► WebSocket clients
                  │         │
                  │     jobs.Pool ──► notify.Outbox ──► Notifier (log | SMTP)
                  │
              ai.Classifier (HTTP model → keyword stub)
```

`cmd/api/main.go` is the composition root. It reads config, builds every
store and service, starts the tickers, and runs the ordered shutdown.
It contains no business rules.

## Data

| Entity | Key fields | Rules |
|---|---|---|
| Dish | `id` (dsh_), `restaurant_id`, `name`, `category`, `price_santim`, `available`, `image_url` | category from a closed list; price 100–10,000,000 santim (1–100,000 birr) |
| Order | `id` (ord_), `customer_id`, `restaurant_id`, `courier_id`, `status`, `items[]`, `subtotal_santim`, `delivery_fee_santim`, `total_santim`, `payment_method` | 1–20 lines, one restaurant per order, only available dishes, `telebirr` or `cash` |
| User | `id` (usr_), `email`, `role`, `restaurant_id`, bcrypt hash | email unique, case-insensitive |
| Refresh token | SHA-256 hash, family, expiry | single use; reuse revokes the family |
| Complaint | `id` (cmp_), `order_id`, `text`, `category`, `priority`, `source` | 10–2000 characters; only the order's customer |

## Order lifecycle

```
placed ──► accepted ──► preparing ──► ready ──► picked_up ──► delivered
   │           │            │
   └───────────┴────────────┴──► cancelled
```

Only the customer can cancel, and only while the order is still `placed`.
After that, cancelling is the restaurant's or an admin's decision. Every
change is published to the hub and queues an email to the customer.

## Risks and how they are handled

| Risk | Handling |
|---|---|
| Customer reads another customer's order | ownership check on every order route, 404, 105-cell matrix test, audit S4 and C1 |
| Price tampering | the server prices from the menu; client prices are unknown fields and refused |
| Credential stuffing | strict auth rate limit, constant-time login, bcrypt cost 12 |
| Stolen refresh token | rotation and family revocation on reuse |
| Upload abuse | size cap before parsing, content sniffing, random keys, `nosniff`, orphan sweep |
| Slow email or model | outbox and worker pool, model timeout, budget and fallback |
| Overload | per-IP limits, bounded queue answering 503 with `Retry-After` |
| Lost work on deploy | ordered shutdown with a final outbox flush |
