> Copy of `docs/DEMO.md` from the Addis Eats API capstone repository. Commands and paths are relative to that repository's root.

# Demo script (about 10 minutes)

The demo follows one order from the menu to the door, with three people
watching. Each step shows a security rule doing its job. Commands use
`curl` and `jq`. The live stream step uses `npx wscat`, which needs
Node.js.

## 0. Before the demo (2 minutes)

```bash
make verify                     # gate green on screen: fmt, vet, build, race tests, audit
make run                        # terminal 1, leave running; logs are JSON lines
```

In terminal 2:

```bash
API=http://localhost:8080
login() { curl -s $API/v1/auth/login -H 'Content-Type: application/json' \
  -d "{\"email\":\"$1\",\"password\":\"DemoPass!2026\"}" | jq -r .data.access_token; }
ALMAZ=$(login almaz@addiseats.test)
BEREKET=$(login bereket@addiseats.test)
KITCHEN=$(login kitchen@kategna.test)
RIDER=$(login rider@addiseats.test)
OPS=$(login ops@addiseats.test)
```

## 1. Browse the menu (1 minute)

```bash
curl -s "$API/v1/dishes?restaurant_id=rst_kategna&per_page=5" | jq '(.data[] | {id,name,price_santim}), .meta'
KITFO=$(curl -s "$API/v1/dishes?q=kitfo" | jq -r '.data[0].id')
```

Point out three things:

- The envelope: `ok`, `data`, `meta`.
- Prices are integer santim.
- `per_page=500` comes back as 50.

## 2. A customer orders (1 minute)

```bash
ORDER=$(curl -s $API/v1/orders -H "Authorization: Bearer $ALMAZ" -H 'Content-Type: application/json' \
  -d "{\"items\":[{\"dish_id\":\"$KITFO\",\"quantity\":2}],\"delivery_address\":\"Bole, near Edna Mall\",\"payment_method\":\"telebirr\"}")
echo "$ORDER" | jq '.data | {id,status,subtotal_santim,delivery_fee_santim,total_santim}'
OID=$(echo "$ORDER" | jq -r .data.id)
```

The server did the pricing: 2 × 42000 + 3500 = 87500 santim.

Next, send a total, which the client is not allowed to set:

```bash
curl -s $API/v1/orders -H "Authorization: Bearer $ALMAZ" -H 'Content-Type: application/json' \
  -d "{\"items\":[{\"dish_id\":\"$KITFO\",\"quantity\":1}],\"delivery_address\":\"Bole\",\"payment_method\":\"telebirr\",\"total_santim\":1}" | jq .error
```

The answer is 400 `unknown_field`: a client cannot set the price.

## 3. Someone else's order is not there (1 minute)

```bash
curl -s -o /dev/null -w '%{http_code}\n' $API/v1/orders/$OID -H "Authorization: Bearer $BEREKET"   # 404
curl -s -o /dev/null -w '%{http_code}\n' $API/v1/orders/$OID -H "Authorization: Bearer $ALMAZ"     # 200
```

Bereket gets 404, not 403, so the ID tells him nothing.

## 4. Watch it live (3 minutes)

Terminal 3, the customer's phone:

```bash
npx -y wscat -c "ws://localhost:8080/v1/orders/$OID/stream?access_token=$ALMAZ" -H "Origin: http://localhost:3000"
```

It receives the current status at once.

In terminal 2, the kitchen and then the rider move the order:

```bash
step() { curl -s -X PATCH $API/v1/orders/$OID -H "Authorization: Bearer $1" \
  -H 'Content-Type: application/json' -d "{\"status\":\"$2\"}" | jq -c '{ok, status: .data.status, error: .error.code}'; }
step $KITCHEN accepted
step $KITCHEN preparing
step $RIDER   picked_up        # rider cannot see it yet: not ready → 404
step $KITCHEN ready
step $RIDER   picked_up        # claims it
step $KITCHEN delivered        # wrong role → 403
step $RIDER   delivered
```

Each change appears in terminal 3. In terminal 1, every change also logs
a queued email, because SMTP is not configured.

Then try it from another origin:

```bash
npx -y wscat -c "ws://localhost:8080/v1/orders/$OID/stream?access_token=$ALMAZ" -H "Origin: https://evil.example"
```

The server refuses it before upgrading. The terminal 1 log shows the
path, with no query string, so the token is not written to the log.

## 5. A complaint (1 minute)

```bash
curl -s $API/v1/orders/$OID/complaints -H "Authorization: Bearer $ALMAZ" -H 'Content-Type: application/json' \
  -d '{"text":"I was charged twice on TeleBirr for this order"}' | jq '.data | {category,priority,source}'
curl -s $API/v1/complaints -H "Authorization: Bearer $OPS" | jq '.data[0] | {category,priority}'
```

The complaint is filed as `payment` with `high` priority by the keyword
stub (`source: "stub"`), because `AI_ENDPOINT` is not set. With a model
configured, the same request goes to the model, which runs with a
timeout and a token budget and falls back to the stub on any failure.
High-priority complaints also email support.

## 6. A dish photo (30 seconds)

```bash
curl -s $API/v1/dishes/$KITFO/image -H "Authorization: Bearer $KITCHEN" -F image=@postman/fixtures/dish.png | jq .data.image_url
curl -s $API/v1/dishes/$KITFO/image -H "Authorization: Bearer $KITCHEN" -F image=@postman/fixtures/not-an-image.txt | jq .error.code
```

The second upload fails because the file content is sniffed. The file
name does not matter.

## 7. Shut down cleanly (30 seconds)

Press Ctrl+C in terminal 1. The `shutdown step` lines show this order:

1. http
2. hub
3. tickers
4. pool
5. outbox

The open stream in terminal 3 closes normally.

## If something goes wrong

- **Rate limit (429) during rehearsal:** wait a minute, or start with
  `AUTH_RATE_LIMIT_PER_MIN=60 make run`.
- **Port in use:** `PORT=8090 make run`, and change `API`.
- **No Node.js:** skip the live stream. `make api-test` output and the
  `TestOrderStreamPushesStatusChanges` test show the same behaviour.
