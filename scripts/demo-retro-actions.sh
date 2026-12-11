#!/usr/bin/env bash
# Phase 8 demo (M4): retro actions as tickets, and closing the retro, through
# the real API. Run against a running, seeded demo stack (make demo && make
# demo-seed). It starts a retro for Mobile App's closed "Sprint 1", agrees
# actions, closes it, and deletes the retro and its action tickets at the end.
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
has() { case "$BODY" in *"$2"*) ok "$1" ;; *) fail "$1: body lacks $2: $BODY" ;; esac; }

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
}

id_of() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }
card_id() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"column\":\"[a-z]*\",\"body\":\"$1\"" | head -1 | grep -o '"id":[0-9]*' | grep -o '[0-9]*'; }
# user_id NAME -> the id of the member with that name in BODY (a member list)
user_id() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }
# in_days N -> the date N days from now (UTC), on macOS or Linux
in_days() {
  local n="$1"
  case "$n" in -*) ;; *) n="+$n" ;; esac
  date -u -v"${n}d" +%F 2>/dev/null || date -u -d "$1 days" +%F
}

step "Sign in: Alice (admin), Bob (maintainer), Carol (contributor), Dave (read-only)"
login alice admin@demo.test
login bob bob@demo.test
login carol carol@demo.test
login dave dave@demo.test

step "Bob starts the retro of Sprint 1, Carol writes a card, Bob reveals"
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
req bob GET /projects/APP/members
CAROL="$(user_id "Carol Contributor")"
BOB="$(user_id "Bob Maintainer")"
[ -n "$CAROL" ] && [ -n "$BOB" ] || fail "could not find Carol and Bob in $BODY"
req carol POST "/retros/$R/cards" '{"column":"stop","body":"Too many status meetings"}'
expect 200 "Carol writes a card"
CARD="$(card_id "Too many status meetings")"
req bob POST "/retros/$R/reveal"
expect 200 "Bob reveals"

step "An action is a ticket with an owner and a date"
req bob GET "/retros/$R/previous-actions"
expect 200 "there is nothing to review in the project's first retro" '"retro":null'
req carol POST "/retros/$R/actions" "{\"title\":\"Cut meetings\",\"assignee_id\":$CAROL}"
expect 403 "Carol cannot create an action"
req dave POST "/retros/$R/actions" "{\"title\":\"Cut meetings\",\"assignee_id\":$CAROL}"
expect 403 "nor can Dave"
req bob POST "/retros/$R/actions" '{"title":"Cut meetings"}'
expect 400 "an action without an owner is refused"
req bob POST "/retros/$R/actions" "{\"title\":\"Cut meetings\",\"assignee_id\":$CAROL,\"type\":\"epic\"}"
expect 400 "an epic is not an action"
req bob POST "/retros/$R/actions" "{\"title\":\"Cut meetings to two a week\",\"assignee_id\":$CAROL,\"card_id\":$CARD}"
expect 201 "Bob creates an action from Carol's card" '"from_card":"Too many status meetings"'
has "it is assigned to Carol" '"assignee":{"id":'"$CAROL"
has "it is open" '"state":"open"'
has "it is due in the project's 14 days" "\"due_date\":\"$(in_days 14)\""
A1="$(printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | head -1 | grep -o 'APP-[0-9]*')"
req carol GET "/tickets/$A1"
expect 200 "it is an ordinary ticket" '"type":"task"'
has "labelled retro" '"retro"'
has "quoting the card" "Too many status meetings"
req bob POST "/retros/$R/actions" "{\"title\":\"Write the on-call runbook\",\"assignee_id\":$BOB,\"due_date\":\"$(in_days 7)\",\"next_sprint\":true,\"type\":\"story\"}"
expect 201 "an action can go straight into the next planned sprint" '"sprint":"Sprint 2"'
req bob POST "/retros/$R/actions" "{\"title\":\"Fix the flaky login test\",\"assignee_id\":$CAROL,\"due_date\":\"$(in_days -10)\"}"
expect 201 "an action already past its date is allowed" '"state":"overdue"'
A3="$(printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | tail -1 | grep -o 'APP-[0-9]*')"
req bob POST "/retros/$R/actions" "{\"title\":\"Pair on reviews\",\"assignee_id\":$CAROL}"
expect 201 "a fourth action is allowed, though three is recommended" '"recommended":3'
A4="$(printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | tail -1 | grep -o 'APP-[0-9]*')"
req dave GET "/retros/$R/actions"
expect 200 "anyone can read the actions" "$A1"

step "They are real work: listed on the backlog and reminded"
req dave GET "/projects/APP/tickets?label=retro"
expect 200 "the tickets are found by their retro label" "$A3"
req alice POST /reminders/run
expect 200 "the reminders run"
req carol GET /notifications
expect 200 "Carol was reminded that her action is overdue" "$A3"

step "Unlinking keeps the ticket"
req carol DELETE "/retros/$R/actions/$A4"
expect 403 "Carol cannot unlink"
req bob DELETE "/retros/$R/actions/$A4"
expect 200 "Bob unlinks the fourth action"
req bob GET "/tickets/$A4"
expect 200 "the ticket is still there" "$A4"
req bob DELETE "/retros/$R"
expect 400 "a retro with actions cannot be deleted"

step "Closing the retro freezes it"
req carol POST "/retros/$R/close"
expect 403 "Carol cannot close"
req bob POST "/retros/$R/close"
expect 200 "Bob closes the retro" '"state":"closed"'
req dave GET "/retros/$R/data"
expect 200 "its sprint data is the frozen copy" '"frozen":true'
req bob POST "/retros/$R/close"
expect 400 "it cannot be closed twice"
req carol POST "/retros/$R/cards" '{"column":"keep","body":"too late"}'
expect 400 "no more cards"
req carol PUT "/retros/$R/pulse" '{"score":3}'
expect 400 "no more pulse answers"
req bob PUT "/retros/$R/goal" '{"result":"met","note":""}'
expect 400 "no more goal check"
req bob POST "/retros/$R/actions" "{\"title\":\"Too late\",\"assignee_id\":$CAROL}"
expect 400 "no more actions"
req dave GET "/retros/$R/board"
expect 200 "everyone can still read the cards" "Too many status meetings"
req carol GET "/tickets/$A1"
expect 200 "and the action ticket carries on as a ticket" "$A1"

step "Clean up"
req bob DELETE "/tickets/$A1"; req bob DELETE "/tickets/$A3"; req bob DELETE "/tickets/$A4"
req bob GET "/retros/$R/actions"
for k in $(printf '%s' "$BODY" | grep -o '"key":"APP-[0-9]*"' | grep -o 'APP-[0-9]*'); do req bob DELETE "/tickets/$k"; done
req bob DELETE "/retros/$R"
expect 204 "Bob deletes the retro and the tickets it made"

echo
echo "All $pass checks passed."
