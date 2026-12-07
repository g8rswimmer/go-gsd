#!/usr/bin/env bash
# Smoke test for a running, seeded demo stack (make demo && make demo-seed).
# Exercises login, read access, and the permission model through the real API.
# It cleans up after itself, so it can be re-run.
set -euo pipefail

BASE="${GSD_URL:-http://localhost:8080}"
PASSWORD="demo-password"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

pass=0
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { pass=$((pass + 1)); echo "ok   $*"; }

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

# id_of NAME -> the id of the status or board named NAME in BODY ({"id":N,"name":"NAME"...})
id_of() { printf '%s' "$BODY" | grep -o "\"id\":[0-9]*,\"name\":\"$1\"" | head -1 | grep -o '[0-9]*' | head -1; }

# ticket_key PROJECT -> first ticket key of that project found in BODY
ticket_key() { printf '%s' "$BODY" | grep -o "\"key\":\"$1-[0-9]*\"" | head -1 | cut -d'"' -f4; }

login() {
  req "$1" POST /auth/login "{\"email\":\"$2\",\"password\":\"$PASSWORD\"}"
  expect 200 "login as $2"
  LAST_ID="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
}

req anon GET /me
expect 401 "anonymous request is refused"
req anon POST /auth/login '{"email":"admin@demo.test","password":"wrong-password"}'
expect 401 "wrong password is refused"

login alice admin@demo.test
login bob bob@demo.test
login carol carol@demo.test
login dave dave@demo.test
dave_id="$LAST_ID"

# A user with no project role can read everything and change nothing.
req dave GET /projects
expect 200 "viewer lists projects" '"key":"GSD"'
req dave GET /projects/GSD/tickets
expect 200 "viewer lists tickets" 'Create and edit tickets'
req dave GET /tickets/GSD-2
expect 200 "viewer reads a ticket" '"name":"Done"'
req dave GET /tickets/GSD-3/history
expect 200 "viewer reads history" '"type":"status_changed"'
req dave POST /projects/GSD/tickets '{"title":"viewer cannot do this"}'
expect 403 "viewer cannot create a ticket"
req dave PATCH /tickets/GSD-3 '{"title":"nope"}'
expect 403 "viewer cannot edit a ticket"

# Contributors write, maintainers also delete.
req carol POST /projects/GSD/tickets '{"title":"Smoke test ticket","labels":["smoke"]}'
expect 201 "contributor creates a ticket"
key="$(ticket_key GSD)"
[ -n "$key" ] || fail "could not read the new ticket key"
req carol DELETE "/tickets/$key"
expect 403 "contributor cannot delete"
req bob DELETE "/tickets/$key"
expect 204 "maintainer deletes the ticket"
req carol GET "/tickets/$key"
expect 404 "deleted ticket is gone"

# Project membership: only project admins (and org admins) manage it.
req carol PUT "/projects/GSD/members/$dave_id" '{"role":"contributor"}'
expect 403 "contributor cannot manage members"
req bob PUT "/projects/GSD/members/$dave_id" '{"role":"contributor"}'
expect 403 "maintainer cannot manage members"
req alice PUT "/projects/GSD/members/$dave_id" '{"role":"contributor"}'
expect 204 "project admin grants access"
req dave POST /projects/GSD/tickets '{"title":"dave can write now"}'
expect 201 "new contributor creates a ticket"
dave_key="$(ticket_key GSD)"
req alice DELETE "/projects/GSD/members/$dave_id"
expect 204 "project admin revokes access"
req dave POST /projects/GSD/tickets '{"title":"dave is a viewer again"}'
expect 403 "revoked user is a viewer again"

# Org admins act without a project role; roles do not carry across projects.
req alice POST /projects/GSD/tickets '{"title":"org admin writes anywhere"}'
expect 201 "org admin writes without a project role"
admin_key="$(ticket_key GSD)"
req carol POST /projects/WEB/tickets '{"title":"contributor in WEB"}'
expect 201 "contributor writes where they have a role"
web_key="$(ticket_key WEB)"
req dave POST /projects/WEB/tickets '{"title":"viewer in WEB"}'
expect 403 "viewer cannot write in another project"
req carol GET /projects/NOPE
expect 404 "unknown project is a 404"

# ---- Phase 2: boards, workflow, components, templates, checklists, filters ----
today="$(date +%F)"

req dave GET /projects/GSD/boards
expect 200 "viewer lists boards" '"type":"kanban"'
board_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req dave GET "/boards/$board_id/view"
expect 200 "viewer reads the board" '"wip_exceeded":true'
case "$BODY" in *'"name":"Code Review"'*) ok "the Code Review column is over its WIP limit" ;; *) fail "board has no Code Review column" ;; esac
req dave GET "/boards/$board_id/backlog"
expect 200 "viewer reads the Kanban backlog" 'Write the operator guide'
req carol GET "/projects/GSD/tickets?due=overdue&today=$today"
expect 200 "overdue filter finds late open work" 'Per-project permissions'
case "$BODY" in *'Users can log in and out'*) fail "a resolved ticket counted as overdue" ;; *) ok "resolved tickets are never overdue" ;; esac
req carol GET /projects/GSD/components
expect 200 "components exist with owning teams" '"owner_team":{'
req carol GET /projects/GSD/templates
expect 200 "templates exist" '"type":"bug"'
req carol GET /projects/GSD/filters
expect 200 "saved filters: personal and shared" 'My open work'
case "$BODY" in *'"name":"Overdue"'*) ok "shared filters are visible to a contributor" ;; *) fail "the shared Overdue filter is missing" ;; esac
req dave GET /projects/GSD/filters
case "$BODY" in *'My open work'*) fail "a viewer can see someone else's personal filter" ;; *) ok "personal filters stay private" ;; esac

# Workflow configuration needs maintainer or above.
req carol POST /projects/GSD/workflow/statuses '{"name":"Smoke","category":"todo"}'
expect 403 "contributor cannot add a stage"
req dave PUT "/boards/$board_id/columns" '{"columns":[]}'
expect 403 "viewer cannot reconfigure the board"
req bob POST /projects/GSD/workflow/statuses '{"name":"Smoke","category":"todo"}'
expect 201 "maintainer adds a stage"
smoke_status="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req bob DELETE "/projects/GSD/workflow/statuses/$smoke_status"
expect 204 "maintainer removes it again"

# WEB has a strict workflow: moves follow the allowed transitions.
req carol GET /projects/WEB/workflow
expect 200 "workflow lists statuses and transitions" '"transitions":[{'
done_id="$(id_of Done)"
req carol POST "/tickets/WEB-3/transition" "{\"status_id\":$done_id}"
expect 409 "a backlog ticket cannot jump straight to Done in WEB" 'does not allow'

# Templates, checklists, and due dates on a new ticket.
req carol POST /projects/GSD/tickets '{"title":"Smoke bug","type":"bug","due_date":"2031-05-06"}'
expect 201 "a bug picks up its template's checklist" 'Reproduce the problem'
bug_key="$(ticket_key GSD)"
case "$BODY" in *'"due_date":"2031-05-06"'*) ok "due date is stored" ;; *) fail "due date missing: $BODY" ;; esac
case "$BODY" in *'What happened?'*) ok "the template's description is used" ;; *) fail "template description missing" ;; esac
item_id="$(printf '%s' "$BODY" | grep -o '"checklist":\[{"id":[0-9]*' | grep -o '[0-9]*$')"
req carol PATCH "/tickets/$bug_key/checklist/$item_id" '{"done":true}'
expect 200 "contributor ticks a checklist step" '"done":true'
req dave PATCH "/tickets/$bug_key/checklist/$item_id" '{"done":false}'
expect 403 "viewer cannot tick a step"
req carol PATCH "/tickets/$bug_key" '{"due_date":null}'
expect 200 "due date can be cleared" '"due_date":null'
req carol GET "/tickets/$bug_key/history"
expect 200 "checklist and due date changes are in the history" 'checked:'
req bob DELETE "/tickets/$bug_key"
expect 204 "cleanup: delete the smoke bug"

# Time in stage is part of every ticket.
req dave GET /tickets/GSD-3
expect 200 "tickets carry status_since" '"status_since":"'

# Clean up so the script can be re-run against the same demo data.
for k in "$dave_key" "$admin_key" "$web_key"; do
  req alice DELETE "/tickets/$k"
  expect 204 "cleanup: delete $k"
done

echo "$pass checks passed"
