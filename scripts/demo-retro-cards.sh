#!/usr/bin/env bash
# Phase 8 demo (M3): retro cards, the reveal, grouping, dot voting, and the
# team health pulse, through the real API. Run against a running, seeded demo
# stack (make demo && make demo-seed). It starts a retro for Mobile App's closed
# "Sprint 1", runs it as four people, and removes it at the end.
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

# lacks DESCRIPTION SUBSTRING: the last body must not contain it.
lacks() {
  case "$BODY" in *"$2"*) fail "$1: body contains $2: $BODY" ;; *) ok "$1" ;; esac
}

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
}

# id_of NAME -> the id of the object named NAME in BODY ({"id":N,"name":"NAME"...})
id_of() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }
# card_id TEXT -> the id of the card with that text in BODY
card_id() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"column\":\"[a-z]*\",\"body\":\"$1\"" | head -1 | grep -o '"id":[0-9]*' | grep -o '[0-9]*'; }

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
  req bob DELETE "/retros/$old"
  expect 204 "removed a retro left by an earlier run"
fi
req bob POST "/sprints/$S1/retro"
expect 201 "retro started"
R="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"

step "Writing cards: contributors write, read-only people cannot"
req dave POST "/retros/$R/cards" '{"column":"keep","body":"Dave tries"}'
expect 403 "Dave cannot write a card"
req carol POST "/retros/$R/cards" '{"column":"keep","body":"Pairing sessions helped"}'
expect 200 "Carol writes a Keep card"
req carol POST "/retros/$R/cards" '{"column":"stop","body":"Too many status meetings"}'
expect 200 "Carol writes a Stop card"
req bob POST "/retros/$R/cards" '{"column":"keep","body":"Pairing is great"}'
expect 200 "Bob writes a Keep card"
req bob POST "/retros/$R/cards" '{"column":"keep","body":""}'
expect 400 "an empty card is refused"
req bob POST "/retros/$R/cards" '{"column":"mad","body":"x"}'
expect 400 "a column that is not keep, stop, or start is refused"

step "Before the reveal nobody sees another person's cards"
for who in alice bob dave; do
  req "$who" GET "/retros/$R/board"
  expect 200 "$who reads the board" '"counts":{"keep":2,"start":0,"stop":1}'
done
req dave GET "/retros/$R/board"
lacks "Dave sees none of the text" "Pairing"
lacks "Dave sees none of the authors" "Carol"
req alice GET "/retros/$R/board"
lacks "the org admin sees none of the text either" "Too many status meetings"
req bob GET "/retros/$R/board"
lacks "the facilitator does not see Carol's cards" "Pairing sessions"
expect 200 "but sees their own" "Pairing is great"
req carol GET "/retros/$R/board"
expect 200 "Carol sees her own cards" "Pairing sessions helped"
lacks "and not Bob's" "Pairing is great"
CARD_STOP="$(card_id "Too many status meetings")"
req bob DELETE "/retros/$R/cards/$CARD_STOP"
expect 404 "Bob cannot even delete a card he cannot see"
req bob PUT "/retros/$R/votes/$CARD_STOP" '{"dots":1}'
expect 400 "voting waits for the reveal, for everyone"
req carol PATCH "/retros/$R/cards/$CARD_STOP" '{"body":"Too many status meetings!"}'
expect 200 "Carol edits her own card"

step "The team health pulse is anonymous"
req dave PUT "/retros/$R/pulse" '{"score":3}'
expect 403 "Dave cannot answer"
req carol PUT "/retros/$R/pulse" '{"score":6}'
expect 400 "a score above 5 is refused"
req carol PUT "/retros/$R/pulse" '{"score":4}'
expect 200 "Carol answers 4" '"answers":1,"average":null,"mine":4'
req bob PUT "/retros/$R/pulse" '{"score":2}'
expect 200 "Bob answers 2" '"answers":2,"average":null,"mine":2'
req dave GET "/retros/$R/board"
expect 200 "with two answers there is no average" '"pulse":{"enabled":true,"answers":2,"average":null,"mine":null}'
req alice PUT "/retros/$R/pulse" '{"score":3}'
expect 200 "a third answer shows the average" '"answers":3,"average":3,"mine":3'
req dave GET "/retros/$R/board"
expect 200 "Dave sees the average and not who gave what" '"average":3,"mine":null'

step "The reveal"
req carol POST "/retros/$R/reveal"
expect 403 "Carol cannot reveal"
req bob POST "/retros/$R/reveal"
expect 200 "Bob reveals" '"state":"discussing"'
req bob POST "/retros/$R/reveal"
expect 400 "it cannot be revealed twice"
req dave GET "/retros/$R/board"
expect 200 "Dave now sees every card" "Pairing sessions helped"
expect 200 "with its author" '"author":{"id":'
has() { case "$BODY" in *"$2"*) ok "$1" ;; *) fail "$1: body lacks $2: $BODY" ;; esac; }
has "including Bob's" "Pairing is great"
CARD_A="$(card_id "Pairing sessions helped")"
CARD_B="$(card_id "Pairing is great")"
req carol PATCH "/retros/$R/cards/$CARD_A" '{"body":"changed"}'
expect 400 "a revealed card can no longer be edited"
req carol POST "/retros/$R/cards" '{"column":"start","body":"Try mobbing on bugs"}'
expect 200 "a late card can still be added"

step "Grouping and dot voting (three dots each)"
req bob POST "/retros/$R/cards/$CARD_B/merge" "{\"into\":$CARD_STOP}"
expect 400 "cards can only be merged within a column"
req carol POST "/retros/$R/cards/$CARD_B/merge" "{\"into\":$CARD_A}"
expect 403 "Carol cannot merge"
req bob PUT "/retros/$R/votes/$CARD_B" '{"dots":1}'
expect 200 "Bob puts a dot on his own card" '"dots_left":2'
req carol PUT "/retros/$R/votes/$CARD_A" '{"dots":2}'
expect 200 "Carol puts two dots on Pairing sessions" '"dots_left":1'
req bob POST "/retros/$R/cards/$CARD_B/merge" "{\"into\":$CARD_A}"
expect 200 "Bob merges his card into Carol's" "\"merged_into\":$CARD_A"
has "the group now holds all three dots" '"votes":3'
req carol PUT "/retros/$R/votes/$CARD_STOP" '{"dots":2}'
expect 400 "Carol cannot spend more than her three dots"
req carol PUT "/retros/$R/votes/$CARD_STOP" '{"dots":1}'
expect 200 "her last dot is fine" '"dots_left":0'
req carol PUT "/retros/$R/votes/$CARD_B" '{"dots":1}'
expect 400 "a merged card takes no votes; the group head does"
req dave PUT "/retros/$R/votes/$CARD_A" '{"dots":1}'
expect 403 "Dave cannot vote"
req bob POST "/retros/$R/cards/$CARD_B/merge" '{"into":null}'
expect 200 "Bob splits the card off again" '"merged_into":null'

step "Clean up"
req bob DELETE "/retros/$R"
expect 204 "Bob deletes the retro"

echo
echo "All $pass checks passed."
