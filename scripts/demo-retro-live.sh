#!/usr/bin/env bash
# Phase 8 demo (M5): a retro's live stream and who is here, through the real API.
# Run against a running, seeded demo stack (make demo && make demo-seed). It
# starts a retro for Mobile App's closed "Sprint 1", opens streams as Carol and
# Dave, changes the retro as Bob, and removes it at the end.
set -euo pipefail

BASE="${GSD_URL:-http://localhost:8080}"
PASSWORD="demo-password"
work="$(mktemp -d)"
pids=""
cleanup() { [ -z "$pids" ] || kill $pids 2>/dev/null || true; rm -rf "$work"; }
trap cleanup EXIT

pass=0
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { pass=$((pass + 1)); echo "ok   $*"; }
step() { echo; echo "== $*"; }

# req JAR METHOD PATH [JSON]  -> sets STATUS and BODY
req() {
  local jar="$1" method="$2" path="$3" data="${4:-}"
  local args=(-sS -o "$work/body" -w '%{http_code}' -X "$method" -b "$work/$jar" -c "$work/$jar")
  if [ -n "$data" ]; then args+=(-H 'Content-Type: application/json' -d "$data"); fi
  STATUS="$(curl "${args[@]}" "$BASE/api/v1$path")"
  BODY="$(cat "$work/body")"
}

# expect STATUS DESCRIPTION [SUBSTRING]
expect() {
  [ "$STATUS" = "$1" ] || fail "$2: HTTP $STATUS, want $1: $BODY"
  if [ -n "${3:-}" ]; then
    case "$BODY" in *"$3"*) ;; *) fail "$2: body lacks $3: $BODY" ;; esac
  fi
  ok "$2"
}

lacks() {
  case "$BODY" in *"$2"*) fail "$1: body contains $2: $BODY" ;; *) ok "$1" ;; esac
}

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
}

id_of() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }

# stream NAME -> holds the retro's event stream open in the background, into $work/NAME.sse
stream() {
  curl -sN --max-time 120 -b "$work/$1" "$BASE/api/v1/retros/$R/events" > "$work/$1.sse" 2>/dev/null &
  pids="$pids $!"
  disown "$!" 2>/dev/null || true
  for _ in $(seq 1 50); do
    grep -q 'event: changed' "$work/$1.sse" 2>/dev/null && return 0
    sleep 0.1
  done
  fail "$1's stream sent nothing"
}
changes() { grep -c 'event: changed' "$work/$1.sse" || true; }
# heard NAME N DESCRIPTION: the stream has seen at least N changes (within 3 s)
heard() {
  for _ in $(seq 1 30); do
    [ "$(changes "$1")" -ge "$2" ] && { ok "$3"; return 0; }
    sleep 0.1
  done
  fail "$3: $1's stream has seen only $(changes "$1") changes, want $2"
}

step "Sign in: Alice (admin), Bob (maintainer), Carol (contributor), Dave (read-only)"
login alice admin@demo.test
login bob bob@demo.test
login carol carol@demo.test
login dave dave@demo.test

step "Bob starts the retro of the closed Sprint 1"
req bob GET /projects/APP/sprints
S1="$(id_of "Sprint 1")"
[ -n "$S1" ] || fail "Sprint 1 not found: $BODY"
req bob GET "/sprints/$S1/retro"
if [ "$STATUS" = 200 ]; then
  old="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"
  req bob GET "/retros/$old/actions"
  for k in $(printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | grep -o 'APP-[0-9]*'); do req bob DELETE "/tickets/$k"; done
  req bob DELETE "/retros/$old"
  expect 204 "removed a retro (and its action tickets) left by an earlier run"
fi
req bob POST "/sprints/$S1/retro"
expect 201 "retro started"
R="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"

step "The stream is for signed-in people and for retros that exist"
STATUS="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "$BASE/api/v1/retros/$R/events")"
[ "$STATUS" = 401 ] || fail "anonymous stream: HTTP $STATUS, want 401"
ok "an anonymous stream is refused"
STATUS="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 -b "$work/carol" "$BASE/api/v1/retros/999999/events")"
[ "$STATUS" = 404 ] || fail "missing retro stream: HTTP $STATUS, want 404"
ok "a retro that does not exist has no stream"

step "Carol and Dave open the stream, and are shown as here"
stream carol
ok "Carol's stream opens and sends a first \"changed\" so she can sync"
stream dave
ok "Dave's stream opens the same way"
heard carol 2 "Carol is told Dave arrived"
req bob GET "/retros/$R/board"
expect 200 "Bob reads the board" '"viewers":[{'
case "$BODY" in *'Carol'*'Dave'*) ok "it lists who is here: Carol and Dave" ;; *) fail "viewers lack Carol and Dave: $BODY" ;; esac
sleep 0.3 # let the hub's batch flush so each change is its own event

step "A change by anyone reaches every stream, and the stream carries no cards"
before="$(changes carol)"; before_dave="$(changes dave)"
req bob POST "/retros/$R/cards" '{"column":"keep","body":"Secret pairing note"}'
expect 200 "Bob writes a card"
heard carol $((before + 1)) "Carol's stream is told of Bob's card"
heard dave $((before_dave + 1)) "Dave's stream is told too"
req carol GET "/retros/$R/board"
lacks "but Carol's refetch does not show Bob's card" "Secret pairing note"
expect 200 "it only counts it" '"counts":{"keep":1'

step "The reveal reaches everyone, and then they can read the card"
before="$(changes dave)"
req bob POST "/retros/$R/reveal"
expect 200 "Bob reveals the cards"
heard dave $((before + 1)) "Dave's stream is told of the reveal"
req dave GET "/retros/$R/board"
expect 200 "Dave's refetch now shows the card" "Secret pairing note"

step "Votes, pulse, an action and the goal check are changes too"
CARD="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*,"column":"keep"' | head -1 | grep -o '"id":[0-9]*' | grep -o '[0-9]*')"
before="$(changes carol)"
req carol PUT "/retros/$R/votes/$CARD" '{"dots":2}'
expect 200 "Carol puts two dots on the card"
sleep 0.3 # a burst inside the hub's 100 ms batch is one event, so space them out
req carol PUT "/retros/$R/pulse" '{"score":4}'
expect 200 "Carol gives a pulse score"
sleep 0.3
req bob PUT "/retros/$R/goal" '{"result":"met","note":"live"}'
expect 200 "Bob records the goal check"
sleep 0.3
req bob GET /projects/APP/members
BOB_ID="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*,"name":"Bob[^"]*"' | head -1 | grep -o '[0-9]*' | head -1)"
[ -n "$BOB_ID" ] || fail "Bob's id not found: $BODY"
req bob POST "/retros/$R/actions" "{\"title\":\"Live demo action\",\"assignee_id\":$BOB_ID}"
expect 201 "Bob makes an action"
sleep 0.3
after="$(changes carol)"
[ "$after" -ge $((before + 3)) ] || fail "Carol's stream saw only $((after - before)) of these changes"
ok "Carol's stream was told of each of them ($((after - before)) events)"

step "Someone leaving is a change, and they stop being listed"
before="$(changes carol)"
kill "$(jobs -p | tail -1)" 2>/dev/null || true
pkill -f "curl -sN --max-time 120 -b $work/dave" 2>/dev/null || true
heard carol $((before + 1)) "Carol is told Dave left"
req bob GET "/retros/$R/board"
lacks "Dave is no longer listed" "Dave"

step "Closing reaches the streams, and nothing carried a card"
before="$(changes carol)"
req bob POST "/retros/$R/close"
expect 200 "Bob closes the retro"
heard carol $((before + 1)) "Carol's stream is told it closed"
case "$(cat "$work/carol.sse" "$work/dave.sse")" in
  *Secret*|*pairing*|*'"body"'*|*score*) fail "a stream carried card or score data" ;;
  *) ok "no stream carried a card, a score, or any text" ;;
esac

step "Clean up"
kill $pids 2>/dev/null || true
pids=""
req bob DELETE "/retros/$R"
expect 400 "a retro with an action cannot be deleted"
req bob GET "/retros/$R/actions"
KEY="$(printf '%s' "$BODY" | grep -o '"key":"[A-Z]*-[0-9]*"' | head -1 | grep -o '[A-Z]*-[0-9]*')"
req bob DELETE "/tickets/$KEY"
expect 204 "deleted the action's ticket (a closed retro cannot unlink it)"
req bob DELETE "/retros/$R"
expect 204 "deleted the retro"

echo
echo "All $pass checks passed."
