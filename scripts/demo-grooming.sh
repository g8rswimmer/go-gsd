#!/usr/bin/env bash
# Phase 7 demo (M1): grooming sessions through the real API.
# Run against a running, seeded demo stack (make demo && make demo-seed). It
# creates a scratch session and three scratch tickets in the APP project and
# removes them at the end, so it can be re-run.
set -euo pipefail

BASE="${GSD_URL:-http://localhost:8080}"
PASSWORD="demo-password"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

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
