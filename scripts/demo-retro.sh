#!/usr/bin/env bash
# Phase 8 demo (M1): sprint retrospectives through the real API.
# Run against a running, seeded demo stack (make demo && make demo-seed). It
# starts a retro for Mobile App's closed "Sprint 1" and removes it at the end,
# and leaves the retro settings as it found them (the defaults), so it can be re-run.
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

step "The demo's sprints"
req bob GET /projects/APP/sprints
expect 200 "Bob lists Mobile App's sprints" '"name":"Sprint 1"'
S1="$(id_of "Sprint 1")"
S2="$(id_of "Sprint 2")"
[ -n "$S1" ] && [ -n "$S2" ] || fail "sprint ids not found: $BODY"
ok "Sprint 1 (closed) is $S1 and Sprint 2 (planned) is $S2"
# A retro or changed settings left by an earlier run would make this one differ.
req bob GET "/sprints/$S1/retro"
if [ "$STATUS" = 200 ]; then
  old="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"
  req bob DELETE "/retros/$old"
  expect 204 "removed a retro left by an earlier run"
fi
req bob PUT /projects/APP/retro-settings '{"action_due_days":14,"dots_per_person":3,"pulse_enabled":true}'
expect 200 "retro settings start at the defaults"

step "Who may start a retro"
req carol POST "/sprints/$S1/retro"
expect 403 "a contributor cannot start a retro"
req dave POST "/sprints/$S1/retro"
expect 403 "a read-only person cannot start one"
req bob POST "/sprints/$S2/retro"
expect 400 "a sprint that has not started has nothing to look back on"
req bob GET "/sprints/$S1/retro"
expect 404 "Sprint 1 has no retro yet"

step "Bob starts the retro of the closed Sprint 1"
req bob POST "/sprints/$S1/retro"
expect 201 "Bob starts it; it is collecting, with Bob as facilitator" '"state":"collecting"'
R="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"
case "$BODY" in *'"name":"Bob Maintainer"'*) ok "the facilitator is Bob" ;; *) fail "facilitator: $BODY" ;; esac
case "$BODY" in *'"dots_per_person":3'*) ok "each person starts with 3 votes (the project's setting)" ;; *) fail "dots: $BODY" ;; esac
case "$BODY" in *'"name":"Sprint 1"'*'"committed_points":'*) ok "it carries the sprint, with its committed and completed numbers" ;; *) fail "sprint: $BODY" ;; esac
req bob POST "/sprints/$S1/retro"
expect 409 "a sprint has only one retro"

step "Everyone signed in can read it"
req dave GET "/retros/$R"
expect 200 "a read-only person can open the retro" '"state":"collecting"'
req carol GET "/sprints/$S1/retro"
expect 200 "and find it from the sprint"
req dave GET /projects/APP/retros
expect 200 "and in the project's list" '"name":"Sprint 1"'

step "The sprint goal check"
req carol PUT "/retros/$R/goal" '{"result":"met"}'
expect 403 "a contributor cannot record it"
req bob PUT "/retros/$R/goal" '{"result":"great"}'
expect 400 "only met, partly, or not are accepted"
req bob PUT "/retros/$R/goal" '{"result":"partly","note":"Onboarding slipped into the next sprint"}'
expect 200 "Bob records \"partly met\" with a note" '"goal_result":"partly"'
req dave GET "/retros/$R"
expect 200 "everyone sees the goal check" 'Onboarding slipped'
req bob PUT "/retros/$R/goal" '{"result":null,"note":""}'
expect 200 "Bob can clear it" '"goal_result":null'

step "Retro settings (Settings, Retros in the UI)"
req dave GET /projects/APP/retro-settings
expect 200 "anyone can read the settings" '"action_due_days":14'
req carol PUT /projects/APP/retro-settings '{"action_due_days":7}'
expect 403 "a contributor cannot change them"
req bob PUT /projects/APP/retro-settings '{"action_due_days":0}'
expect 400 "an action must be due in at least 1 day"
req bob PUT /projects/APP/retro-settings '{"dots_per_person":11}'
expect 400 "and a person gets at most 10 votes"
req bob PUT /projects/APP/retro-settings '{"action_due_days":7,"dots_per_person":5}'
expect 200 "Bob sets actions due in 7 days and 5 votes each" '"dots_per_person":5'
case "$BODY" in *'"pulse_enabled":true'*) ok "fields not sent stay as they were" ;; *) fail "pulse: $BODY" ;; esac
req bob GET "/retros/$R"
expect 200 "the retro already started keeps its 3 votes" '"dots_per_person":3'

step "A retro started after the change uses the new settings"
req bob DELETE "/retros/$R"
expect 204 "Bob deletes the first retro"
req bob GET "/retros/$R"
expect 404 "it is gone"
req bob POST "/sprints/$S1/retro"
expect 201 "and starts it again" '"dots_per_person":5'
R="$(printf '%s' "$BODY" | grep -o '^{"id":[0-9]*' | grep -o '[0-9]*')"

step "Clean up"
req carol DELETE "/retros/$R"
expect 403 "a contributor cannot delete a retro"
req bob DELETE "/retros/$R"
expect 204 "Bob deletes it"
req bob PUT /projects/APP/retro-settings '{"action_due_days":14,"dots_per_person":3,"pulse_enabled":true}'
expect 200 "and puts the settings back"

echo
echo "All $pass checks passed."
