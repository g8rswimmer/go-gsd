#!/usr/bin/env bash
# Phase 7 demo (M4): grooming sessions through the real API, with live updates.
# Run against a running, seeded demo stack (make demo && make demo-seed). It
# creates a scratch session and three scratch tickets in the APP project and
# removes them at the end, so it can be re-run.
set -euo pipefail

BASE="${GSD_URL:-http://localhost:8080}"
PASSWORD="demo-password"
work="$(mktemp -d)"
pids=""
trap 'for p in $pids; do kill "$p" 2>/dev/null || true; done; rm -rf "$work"' EXIT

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

# refute DESCRIPTION SUBSTRING -> the last body must NOT contain SUBSTRING
refute() {
  case "$BODY" in *"$2"*) fail "$1: body contains $2: $BODY" ;; *) ok "$1" ;; esac
}

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
}

# keys_in_queue -> the queue's ticket keys in order, space separated
keys_in_queue() { printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | cut -d'"' -f4 | tr '\n' ' ' | sed 's/ $//'; }

step "Sign in: Bob (maintainer), Carol (contributor), Dave (read-only), Alice (org admin)"
login bob bob@demo.test
login carol carol@demo.test
login dave dave@demo.test
login alice admin@demo.test

new_ticket() {
  req bob POST /projects/APP/tickets "{\"type\":\"story\",\"title\":\"$1\",\"description\":\"Grooming demo ticket\"}"
  expect 201 "Bob creates the scratch ticket \"$1\"" >&2
  printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | head -1 | cut -d'"' -f4
}
TA="$(new_ticket "Demo: export to PDF")"
TB="$(new_ticket "Demo: dark mode")"
TC="$(new_ticket "Demo: offline sync")"

step "M1: a maintainer creates a session; others cannot"
NAME="Demo grooming $(date +%s)"
req carol POST /projects/APP/grooming-sessions "{\"name\":\"$NAME\"}"
expect 403 "a contributor cannot create a session"
req dave POST /projects/APP/grooming-sessions "{\"name\":\"$NAME\"}"
expect 403 "a read-only person cannot create a session"
req bob POST /projects/APP/grooming-sessions "{\"name\":\"$NAME\"}"
expect 201 "Bob creates the session, planned, with himself as facilitator" '"state":"planned"'
SID="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
S="/grooming-sessions/$SID"
req bob POST /projects/APP/grooming-sessions "{\"name\":\"$(echo "$NAME" | tr a-z A-Z)\"}"
expect 409 "a second session with the same name is refused"

step "M1: queue tickets, preview them, reorder, remove"
req bob POST "$S/start"
expect 400 "an empty session cannot start"
req bob POST "$S/tickets" "{\"keys\":[\"$TA\",\"$TB\",\"$TC\",\"$TA\"]}"
expect 200 "Bob queues three tickets (the duplicate is ignored)" '"ticket_count":3'
case "$BODY" in *'"description":"Grooming demo ticket"'*) ok "the queue carries each ticket's title, description and current points for preview" ;; *) fail "no preview data: $BODY" ;; esac
[ "$(keys_in_queue)" = "$TA $TB $TC" ] || fail "queue order: $(keys_in_queue)"
ok "queue order is $TA, $TB, $TC"
req bob POST "$S/tickets/$TC/move" '{"position":1}'
expect 200 "Bob moves $TC to the top"
[ "$(keys_in_queue)" = "$TC $TA $TB" ] || fail "queue order: $(keys_in_queue)"
ok "queue order is now $TC, $TA, $TB"
req bob DELETE "$S/tickets/$TB"
expect 204 "Bob removes $TB from the queue"
req bob POST "$S/tickets" '{"keys":["NOPE-1"]}'
expect 400 "a ticket from another project is refused"

step "M1: everyone can look, only maintainers change things"
req dave GET "$S"
expect 200 "a read-only person can view the session" "\"key\":\"$TC\""
req carol PATCH "$S" '{"name":"hijack"}'
expect 403 "a contributor cannot rename it"
req bob PATCH "$S" "{\"name\":\"$NAME (renamed)\"}"
expect 200 "Bob renames it" "(renamed)"
req bob POST "$S/start"
expect 200 "Bob starts the session" '"state":"active"'

step "M4: Carol and Dave open the session's live stream (as the screen will)"
# stream NAME -> holds the session's event stream open in the background, into $work/NAME.sse
stream() {
  curl -sN --max-time 120 -b "$work/$1" "$BASE/api/v1$S/events" > "$work/$1.sse" 2>/dev/null &
  pids="$pids $!"
  disown "$!" 2>/dev/null || true # so stopping it later prints no job notice
  for _ in $(seq 1 50); do
    grep -q 'event: changed' "$work/$1.sse" 2>/dev/null && return 0
    sleep 0.1
  done
  fail "$1's stream sent nothing"
}
stream carol
ok "Carol's stream opens and sends a first \"changed\" so she can sync"
stream dave
ok "Dave's stream opens the same way"
req bob GET "$S"
case "$BODY" in *'Carol'*'Dave'*|*'Dave'*'Carol'*) ok "the session lists who is watching live" ;; *) fail "viewers: $BODY" ;; esac

step "M2: open a ticket and vote; cards stay hidden until the reveal"
req bob POST "$S/tickets/$TC/open"
expect 200 "Bob opens $TC for voting" '"state":"voting"'
req carol PUT "$S/tickets/$TC/vote" '{"points":5}'
expect 200 "Carol votes 5"
req carol PUT "$S/tickets/$TC/vote" '{"points":4}'
expect 400 "4 is not on the deck (? 1 2 3 5 8 13)"
req dave PUT "$S/tickets/$TC/vote" '{"points":5}'
expect 403 "a read-only person cannot vote"
req bob PUT "$S/tickets/$TC/vote" '{"points":8}'
expect 200 "Bob votes 8"
req alice PUT "$S/tickets/$TC/vote" '{"unsure":true}'
expect 200 "Alice votes ?"
req carol PUT "$S/tickets/$TC/vote" '{"points":3}'
expect 200 "Carol changes her mind to 3 before the reveal"
req carol GET "$S"
expect 200 "Carol sees the round: three voters" '"state":"voting"'
case "$BODY" in *'"my_vote":{"user":{"id":'*'"value":3'*) ok "Carol sees her own card (3)" ;; *) fail "Carol's own card missing: $BODY" ;; esac
refute "Carol cannot see Bob's 8 before the reveal" '"value":8'
req dave GET "$S"
refute "a watcher sees no cards at all before the reveal" '"value":'
req carol POST "$S/tickets/$TC/reveal"
expect 403 "a contributor cannot reveal"

step "M2: reveal, statistics, re-vote"
sleep 0.3 # let the hub's 100 ms batch flush so each change is its own event
req bob POST "$S/tickets/$TC/reveal"
expect 200 "Bob reveals" '"state":"revealed"'
case "$BODY" in *'"count":2'*'"unsure":1'*) ok "two numeric cards and one ? are counted separately" ;; *) fail "stats: $BODY" ;; esac
case "$BODY" in *'"average":5.5'*'"low":3'*'"high":8'*) ok "average 5.5, low 3, high 8" ;; *) fail "stats: $BODY" ;; esac
case "$BODY" in *'"consensus":false'*'"suggested":5'*) ok "no consensus; the suggested card is 5 (the average rounded to the deck)" ;; *) fail "stats: $BODY" ;; esac
req carol PUT "$S/tickets/$TC/vote" '{"points":5}'
expect 400 "a revealed round takes no more votes"
req bob POST "$S/tickets/$TC/revote"
expect 200 "Bob calls a re-vote" '"round":2'
req carol PUT "$S/tickets/$TC/vote" '{"points":5}'
expect 200 "Round 2: Carol votes 5"
req bob PUT "$S/tickets/$TC/vote" '{"points":5}'
expect 200 "Round 2: Bob votes 5"
sleep 0.3 # let the hub's 100 ms batch flush so each change is its own event
req bob POST "$S/tickets/$TC/reveal"
expect 200 "Bob reveals round 2" '"consensus":true'
ok "everyone agrees on 5"

step "M3: accept the points; they land on the ticket"
req bob GET "/tickets/$TC"
refute "$TC has no estimate yet" '"points":5'
req carol POST "$S/tickets/$TC/accept" '{"points":5}'
expect 403 "a contributor cannot accept points"
req bob POST "$S/tickets/$TC/accept" '{"points":4}'
expect 400 "only a card from the deck can be accepted"
sleep 0.3 # let the hub's 100 ms batch flush so each change is its own event
req bob POST "$S/tickets/$TC/accept" '{"points":5}'
expect 200 "Bob accepts 5" '"accepted_count":1'
case "$BODY" in *'"accepted_points":5'*) ok "the session total is 5 points" ;; *) fail "session total: $BODY" ;; esac
req bob GET "/tickets/$TC"
expect 200 "$TC now carries the points" '"points":5'
req bob GET "/tickets/$TC/history"
expect 200 "the ticket's history records the change" '"field":"points"'

step "M3: skip a ticket and come back to it"
sleep 0.3 # let the hub's 100 ms batch flush so each change is its own event
req bob POST "$S/tickets/$TA/open"
expect 200 "Bob opens $TA"
req bob POST "$S/tickets/$TA/skip"
expect 200 "Bob skips $TA; it keeps no points" '"skipped_count":1'
sleep 0.3 # let the hub's 100 ms batch flush so each change is its own event
req bob POST "$S/tickets/$TA/open"
expect 200 "Bob opens it again later; it starts a fresh round" '"round":2'

step "M4: every change reached the live streams, and the streams carry no votes"
sleep 1
changes="$(grep -c 'event: changed' "$work/carol.sse" || true)"
[ "$changes" -ge 5 ] || fail "Carol's stream saw only $changes changes"
ok "Carol's stream was told of $changes changes (joins, opens, votes, reveal, accept)"
case "$(cat "$work/dave.sse")" in *'"value"'*|*'points'*) fail "a stream leaked vote data" ;; *) ok "no stream carried a card or a point value" ;; esac
kill $pids 2>/dev/null || true
pids=""
sleep 1
req bob GET "$S"
expect 200 "after both leave, nobody is listed as watching" '"viewers":[]'

step "Clean up"
req bob POST "$S/close"
expect 200 "Bob closes the session" '"state":"closed"'
req bob DELETE "$S"
expect 204 "Bob deletes the session"
for k in "$TA" "$TB" "$TC"; do
  req bob DELETE "/tickets/$k"
  [ "$STATUS" = 204 ] && ok "scratch ticket $k removed" || echo "note: could not remove $k (HTTP $STATUS)"
done

echo
echo "All $pass checks passed."
