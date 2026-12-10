#!/usr/bin/env bash
# Phase 8 demo (M2): the sprint data of a retro, through the real API.
# Run against a running, seeded demo stack (make demo && make demo-seed). It
# starts a retro for Mobile App's closed "Sprint 1", checks the numbers against
# the ones worked out by hand for the seed, and removes the retro at the end.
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

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
}

# id_after NAME -> the id of the object named NAME in BODY ({"id":N,"name":"NAME"...})
id_of() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }

step "Sign in: Bob (maintainer), Carol (contributor), Dave (read-only)"
login bob bob@demo.test
login carol carol@demo.test
login dave dave@demo.test

has() { case "$BODY" in *"$2"*) ok "$1" ;; *) fail "$1: body lacks $2" ;; esac; }

step "Sign in: Bob (maintainer), Carol (contributor), Dave (read-only)"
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

step "Everyone signed in can read the sprint data"
req dave GET "/retros/$R/data"
expect 200 "Dave, who is read-only, reads it" '"frozen":false'
req carol GET "/retros/$R/data"
expect 200 "Carol reads it too"
req bob GET "/retros/999999/data"
expect 404 "a retro that does not exist has no data"

step "The commitment and the outcome (Sprint 1 was seeded with these numbers)"
req bob GET "/retros/$R/data"
expect 200 "Bob reads the data"
has "committed 5 tickets and 20 points" '"committed":{"count":5,"points":20}'
has "3 committed tickets (10 points) were delivered" '"delivered_committed":{"count":3,"points":10}'
has "one ticket (3 points) joined late" '"added":{"count":1,"points":3}'
has "nothing was removed" '"removed":{"count":0,"points":0}'
has "4 tickets and 13 points were completed" '"completed":{"count":4,"points":13}'
has "2 tickets and 13 points were not completed" '"not_completed":{"count":2,"points":13}'

step "The ratios"
has "say/do is 0.5 by points (10 of 20) and 0.6 by tickets (3 of 5)" '"say_do":{"points":0.5,"count":0.6}'
has "carry-over is 0.57 (13 of 23 points)" '"carry_over":{"points":0.57,"count":0.33}'
has "scope added is 0.15 (3 of 20 points)" '"scope_added":{"points":0.15,"count":0.2}'
has "the re-estimate during the sprint is +3 points" '"net_reestimate":3'
has "velocity is 13 points with no earlier sprint to compare" '"velocity":{"completed":13,"trailing_average":0,"sprints":0}'
has "the trend has this sprint as its only row" '"trend":[{"sprint_id":'"$S1"

step "The ticket lists"
has "the unfinished tickets say they were carried once, to Sprint 2" '"carried":1,"destination":"Sprint 2"'
has "the late ticket is in the added group" '"group":"added"'
has "nothing is unestimated" '"unestimated":[]'

step "The flow views are about this sprint's own tickets"
has "In Progress is the bottleneck lane" '"status":"In Progress","category":"in_progress","visits":'
has "the bottleneck is flagged" '"bottleneck":true'
has "4 tickets have a cycle time" '"summary":{"count":4'
has "the work mix counts the bug that was fixed" '"bugs_done":1'
has "the burndown is included" '"progress":{"committed":'
has "workload names the people who held the work" 'Carol Contributor'

step "A sprint that has not started has no data to show"
req bob GET /projects/APP/sprints
S2="$(id_of "Sprint 2")"
req bob POST "/sprints/$S2/retro"
expect 400 "so it cannot have a retro to read data from"

step "Clean up"
req bob DELETE "/retros/$R"
expect 204 "Bob deletes the retro"

echo
echo "All $pass checks passed."
