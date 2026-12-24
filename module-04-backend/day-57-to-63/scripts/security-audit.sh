#!/usr/bin/env bash
# Nine live security checks against the Day 57-63 API.
#
#   bash scripts/security-audit.sh                         # builds and starts its own server
#   BASE_URL=http://localhost:8080 bash scripts/security-audit.sh   # audit a running server
#
# A running server must have SEED_DEMO_DATA=true (the checks log in as demo users).
set -u

PASSWORD='DemoPass!2026'
ALLOWED_ORIGIN="${ALLOWED_ORIGIN:-http://localhost:3000}"
pass=0
fail=0

ok()  { pass=$((pass + 1)); printf 'PASS  %s\n' "$1"; }
bad() { fail=$((fail + 1)); printf 'FAIL  %s  (%s)\n' "$1" "$2"; }

if [ -z "${BASE_URL:-}" ]; then
  cd "$(dirname "$0")/.." || exit 1
  mkdir -p bin
  go build -o bin/audit-api ./cmd/api || exit 1
  PORT=18080 SEED_DEMO_DATA=true APP_ENV=development LOG_LEVEL=error ./bin/audit-api >/dev/null 2>&1 &
  server_pid=$!
  trap 'kill "$server_pid" 2>/dev/null; rm -f bin/audit-api' EXIT
  BASE_URL=http://127.0.0.1:18080
  for _ in $(seq 1 50); do
    curl -fs "$BASE_URL/v1/health" >/dev/null 2>&1 && break
    sleep 0.2
  done
fi
echo "auditing $BASE_URL"

# code METHOD PATH [TOKEN] [BODY] -> prints the status code only
code() {
  local auth=()
  [ -n "${3:-}" ] && auth=(-H "Authorization: Bearer $3")
  curl -s -o /dev/null -w '%{http_code}' -X "$1" "${auth[@]}" \
    -H 'Content-Type: application/json' ${4:+--data "$4"} "$BASE_URL$2"
}

# body METHOD PATH [TOKEN] [BODY] -> prints the response body
body() {
  local auth=()
  [ -n "${3:-}" ] && auth=(-H "Authorization: Bearer $3")
  curl -s -X "$1" "${auth[@]}" -H 'Content-Type: application/json' ${4:+--data "$4"} "$BASE_URL$2"
}

field() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" | head -n 1; }

login() { body POST /v1/auth/login "" "{\"email\":\"$1\",\"password\":\"$PASSWORD\"}" | field access_token; }

# S1 security headers
headers=$(curl -s -D - -o /dev/null "$BASE_URL/v1/health")
if grep -qi '^x-content-type-options: nosniff' <<<"$headers" &&
   grep -qi '^x-frame-options: deny' <<<"$headers" &&
   grep -qi "^content-security-policy: default-src 'none'" <<<"$headers" &&
   grep -qi '^cache-control: no-store' <<<"$headers"; then
  ok "S1 security headers present"
else
  bad "S1 security headers present" "missing one of nosniff, DENY, CSP, no-store"
fi

# S2 CORS allowlist
good=$(curl -s -D - -o /dev/null -H "Origin: $ALLOWED_ORIGIN" "$BASE_URL/v1/health" | grep -i '^access-control-allow-origin:')
evil=$(curl -s -D - -o /dev/null -H 'Origin: https://evil.example' "$BASE_URL/v1/health" | grep -i '^access-control-allow-origin:')
if [ -n "$good" ] && [ -z "$evil" ]; then
  ok "S2 CORS echoes only allowlisted origins"
else
  bad "S2 CORS echoes only allowlisted origins" "allowed='$good' evil='$evil'"
fi

# S3 missing and forged tokens
forged='eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c3JfeCIsInJvbGUiOiJhZG1pbiJ9.c2lnbmF0dXJl'
c1=$(code GET /v1/me)
c2=$(code GET /v1/me "$forged")
if [ "$c1" = 401 ] && [ "$c2" = 401 ]; then
  ok "S3 protected routes reject missing and forged tokens"
else
  bad "S3 protected routes reject missing and forged tokens" "missing=$c1 forged=$c2"
fi

# S4 cross-user order access answers 404
almaz=$(login almaz@addiseats.test)
bereket=$(login bereket@addiseats.test)
dish=$(body GET '/v1/dishes?category=starters' | field id)
order=$(body POST /v1/orders "$almaz" "{\"items\":[{\"dish_id\":\"$dish\",\"quantity\":1}],\"delivery_address\":\"Bole Road, Addis Ababa\",\"payment_method\":\"cash\"}" | field id)
own=$(code GET "/v1/orders/$order" "$almaz")
other=$(code GET "/v1/orders/$order" "$bereket")
if [ -n "$order" ] && [ "$own" = 200 ] && [ "$other" = 404 ]; then
  ok "S4 another customer's order answers 404"
else
  bad "S4 another customer's order answers 404" "order='$order' own=$own other=$other"
fi

# S5 role matrix: a customer cannot create dishes
c=$(code POST /v1/dishes "$almaz" '{"name":"Free Food","category":"mains","price_santim":100}')
if [ "$c" = 403 ]; then ok "S5 customer cannot create dishes (403)"; else bad "S5 customer cannot create dishes (403)" "got $c"; fi

# S6 mass assignment: role in the sign-up body is refused
c=$(code POST /v1/auth/register "" '{"email":"audit-sneaky@addiseats.test","name":"Sneaky","password":"long-enough-pass","role":"admin"}')
if [ "$c" = 400 ]; then ok "S6 mass assignment of role is refused"; else bad "S6 mass assignment of role is refused" "got $c"; fi

# S7 oversized body
big=$(head -c 1100000 /dev/zero | tr '\0' 'a')
c=$(printf '{"email":"%s","password":"x"}' "$big" | curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' --data-binary @- "$BASE_URL/v1/dishes")
if [ "$c" = 413 ]; then ok "S7 oversized body answers 413"; else bad "S7 oversized body answers 413" "got $c"; fi

# S8 page size cap
if body GET '/v1/dishes?per_page=1000' | grep -q '"per_page":50'; then
  ok "S8 per_page is capped at 50"
else
  bad "S8 per_page is capped at 50" "meta.per_page was not 50"
fi

# S9 login brute force is rate limited
limited=no
for _ in $(seq 1 15); do
  c=$(code POST /v1/auth/login "" '{"email":"almaz@addiseats.test","password":"wrong-guess-123"}')
  if [ "$c" = 429 ]; then limited=yes; break; fi
done
if [ "$limited" = yes ]; then ok "S9 repeated logins are rate limited (429)"; else bad "S9 repeated logins are rate limited (429)" "no 429 after 15 attempts"; fi

echo "----"
echo "passed: $pass  failed: $fail"
[ "$fail" -eq 0 ]
