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
alice_id="$LAST_ID"
login bob bob@demo.test
bob_id="$LAST_ID"
login carol carol@demo.test
carol_id="$LAST_ID"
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
# The seed computes due dates from the UTC date, so compare against UTC too.
today="$(date -u +%F)"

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

# ---- Phase 3: backlog ranking, sprints, scope changes ----
end_date="$(date -u -d '+7 days' +%F 2>/dev/null || date -u -v+7d +%F)"

# The demo data: a scrum project with a closed sprint, a planned one, and a ranked backlog.
req dave GET /projects/APP/boards
expect 200 "the scrum project has a scrum board" '"type":"scrum"'
app_board="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req dave GET "/boards/$app_board/view"
expect 200 "the sprint board is idle with no active sprint" '"sprint":null'
req dave GET "/boards/$app_board/planning"
expect 200 "viewer reads the planning view" 'Cache recent items'
case "$BODY" in *'"name":"Sprint 2"'*) ok "the planned sprint is listed with the backlog" ;; *) fail "Sprint 2 missing from planning" ;; esac
case "$BODY" in *'"name":"Onboarding"'*) fail "an epic is in the planning view" ;; *) ok "epics stay out of the backlog list" ;; esac
req dave GET /projects/APP/sprints
expect 200 "the closed sprint kept its numbers" '"completed_points":13'
case "$BODY" in *'"scope_changed":true'*) ok "its mid-sprint scope change was kept" ;; *) fail "scope change missing from Sprint 1" ;; esac
req dave GET /projects/APP/epics
expect 200 "epics report progress" '"title":"Onboarding"'

# Ranking is open to contributors, refused for viewers, and reversible.
req dave POST /tickets/APP-17/rank '{"before":"APP-9"}'
expect 403 "viewer cannot rank"
req carol POST /tickets/APP-17/rank '{"before":"APP-9"}'
expect 200 "contributor ranks a ticket to the top"
req carol POST /tickets/APP-17/rank '{"after":"APP-15"}'
expect 200 "and puts it back"
req carol POST /projects/APP/sprints '{"name":"Not allowed"}'
expect 403 "contributor cannot create a sprint"

# The full lifecycle runs in a scratch scrum project, because a completed sprint cannot be undone.
# The first run creates project SMK; later runs reuse it. `make demo-down` wipes it.
req alice POST /projects '{"key":"SMK","name":"Smoke test project","method":"scrum"}'
case "$STATUS" in 201 | 409) ok "scratch scrum project SMK is available" ;; *) fail "creating SMK: HTTP $STATUS $BODY" ;; esac
req alice PUT "/projects/SMK/members/$bob_id" '{"role":"maintainer"}'
expect 204 "scratch project: maintainer added"
req alice PUT "/projects/SMK/members/$carol_id" '{"role":"contributor"}'
expect 204 "scratch project: contributor added"
# An interrupted earlier run can leave a sprint active, which would block this one: close it.
req bob GET /projects/SMK/sprints
leftover="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*,"name":"[^"]*","goal":"[^"]*","state":"active"' | head -1 | grep -o '"id":[0-9]*' | cut -d: -f2 || true)"
if [ -n "$leftover" ]; then
  req bob POST "/sprints/$leftover/complete" '{"destination":"backlog"}'
  expect 200 "cleanup: completed a sprint left active by an interrupted run"
fi
sprint_name="Smoke $(date +%s)"
req carol POST /projects/SMK/sprints "{\"name\":\"$sprint_name\"}"
expect 403 "contributor cannot create a sprint (scratch project)"
req bob POST /projects/SMK/sprints "{\"name\":\"$sprint_name\"}"
expect 201 "maintainer creates a sprint"
sprint_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req carol POST /projects/SMK/tickets '{"title":"Smoke one","points":3}'
expect 201 "scratch ticket one"
one="$(ticket_key SMK)"
req carol POST /projects/SMK/tickets '{"title":"Smoke two","points":5}'
expect 201 "scratch ticket two"
two="$(ticket_key SMK)"
req carol POST "/tickets/$one/rank" "{\"sprint_id\":$sprint_id}"
expect 200 "contributor moves a ticket into the planned sprint" "\"name\":\"$sprint_name\""
req carol POST "/sprints/$sprint_id/start" "{\"ends_on\":\"$end_date\"}"
expect 403 "contributor cannot start a sprint"
req bob POST "/sprints/$sprint_id/start"
expect 400 "a sprint cannot start without an end date" 'end date'
req bob POST "/sprints/$sprint_id/start" "{\"ends_on\":\"$end_date\"}"
expect 200 "maintainer starts the sprint" '"committed_points":3'
req carol POST "/tickets/$two/rank" "{\"sprint_id\":$sprint_id}"
expect 200 "a ticket can still be added mid-sprint" '"scope_change":{"kind":"added"'
req dave GET "/sprints/$sprint_id"
expect 200 "the sprint reports the scope change" '"scope_changed":true'
case "$BODY" in *'"added_count":1'*) ok "with one ticket added" ;; *) fail "added_count wrong: $BODY" ;; esac
case "$BODY" in *'"committed_points":3'*) ok "and the commitment unchanged" ;; *) fail "commitment changed: $BODY" ;; esac
req bob POST /projects/SMK/sprints "{\"name\":\"$sprint_name second\"}"
expect 201 "a second sprint can be planned"
second_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req bob POST "/sprints/$second_id/start" "{\"ends_on\":\"$end_date\"}"
expect 400 "only one sprint can be active" "$sprint_name"
req bob DELETE "/sprints/$second_id"
expect 204 "the extra planned sprint is deleted again"
req carol POST "/sprints/$sprint_id/complete" '{"destination":"backlog"}'
expect 403 "contributor cannot complete a sprint"
req bob POST "/sprints/$sprint_id/complete" '{"destination":"backlog"}'
expect 200 "maintainer completes it, moving unfinished work to the backlog" '"carried_count":2'
req dave GET "/tickets/$one"
expect 200 "carried tickets are back in the backlog" '"sprint":null'

# ---- Phase 4: reports ----
# The Payments project (PLT) has eight weeks of scripted history; these are the
# values worked out by hand in docs/demos/phase-4.md. The range ends yesterday so
# tickets still open do not add a sliver of time that changes by the hour.
date_offset() { date -u -d "$1 days" +%F 2>/dev/null || date -u -v"${1}"d +%F; }
yesterday="$(date_offset -1)"
start="$(date_offset -83)"
today_utc="$(date -u +%F)"
range="project=PLT&from=$start&to=$yesterday"

req dave GET "/metrics/cycle-time?$range"
expect 200 "viewer reads cycle time: 23 finished tickets" '"count":23'
case "$BODY" in *'"mean":8.04'*'"median":8'*'"p85":9'*) ok "cycle time: mean 8.04, median 8, 85th percentile 9" ;; *) fail "cycle time summary wrong: $BODY" ;; esac
req dave GET "/metrics/lead-time?$range"
expect 200 "lead time: mean 12.22 days" '"mean":12.22'
req dave GET "/metrics/time-in-status?$range"
expect 200 "Code Review is the bottleneck" '"bottleneck":"Code Review"'
case "$BODY" in *'"avg_days":5.34'*) ok "its average is 5.34 days per visit" ;; *) fail "review average wrong: $BODY" ;; esac
req dave GET "/metrics/throughput?$range"
expect 200 "throughput has twelve weekly buckets" '"count":6'
req dave GET "/metrics/cfd?$range"
expect 200 "cumulative flow has a series per status" '"series"'
req dave GET "/metrics/created-vs-resolved?$range"
expect 200 "created vs resolved" '"cumulative"'
req dave GET "/metrics/velocity?project=PLT"
expect 200 "velocity: three closed sprints" '"completed_points":32'
case "$BODY" in *'"trailing_average":28'*) ok "trailing average of the last three is 28" ;; *) fail "trailing average wrong: $BODY" ;; esac
req dave GET "/metrics/workload?project=PLT"
expect 200 "workload lists the unassigned work" '"name":"Unassigned"'
req dave GET "/metrics/age?project=PLT"
expect 200 "average age counts 13 unfinished tickets" '"count":13'
req dave GET "/metrics/completion-rate?project=PLT&from=$start&to=$today_utc"
expect 200 "completion rate by team" '"group":"Platform"'
case "$BODY" in *'"rate":0.58'*'"rate":0.75'*) ok "Platform 58%, Web 75%" ;; *) fail "completion rates wrong: $BODY" ;; esac
req dave GET "/metrics/deferrals?project=PLT"
expect 200 "ten deferrals in the demo history" '"total":10'

req dave GET /projects/PLT/sprints
s4="$(id_of 'Sprint 4')"
req dave GET "/sprints/$s4/progress"
expect 200 "sprint 4 burndown commits 32 points" '"committed":32'
req dave GET "/sprints/$s4/report"
expect 200 "sprint report: two points added mid-sprint" '"added_points":2'
req dave GET /tickets/PLT-1/epic-report
expect 200 "epic report: the epic has nine tickets" '"total_count":9'
req dave GET "/metrics/velocity"
expect 400 "velocity needs one project"
req dave GET "/metrics/cycle-time?project=NOPE"
expect 400 "an unknown project is refused"
req anon GET "/metrics/cycle-time"
expect 401 "reports need a login"

# Cycle-time statuses are a board setting for maintainers; this puts it back.
req dave GET /projects/PLT/boards
plt_board="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req dave GET /projects/PLT/workflow
review_id="$(id_of 'Code Review')"
req carol PUT "/boards/$plt_board/cycle-time-statuses" "{\"status_ids\":[$review_id]}"
expect 403 "contributor cannot change the cycle-time statuses"
req bob PUT "/boards/$plt_board/cycle-time-statuses" "{\"status_ids\":[$review_id]}"
expect 200 "maintainer starts the clock at Code Review"
req dave GET "/metrics/cycle-time?$range"
expect 200 "cycle time follows the setting: mean 5.65" '"mean":5.65'
req bob PUT "/boards/$plt_board/cycle-time-statuses" '{"status_ids":[]}'
expect 200 "maintainer restores the default"
req dave GET "/metrics/cycle-time?$range"
expect 200 "back to mean 8.04" '"mean":8.04'

# Deferrals are recorded as they happen: a due date pushed later, and carry-over.
soon="$(date_offset 3)"; later="$(date_offset 5)"
req carol PATCH "/tickets/$one" "{\"due_date\":\"$soon\"}"
expect 200 "scratch ticket gets a due date (not a deferral)"
req carol PATCH "/tickets/$one" "{\"due_date\":\"$later\"}"
expect 200 "and then pushes it later"
req dave GET "/metrics/deferrals?project=SMK"
expect 200 "the push shows as a due-date deferral" '"field":"due_date"'
case "$BODY" in *'"field":"sprint"'*) ok "and carrying work over shows as a sprint deferral" ;; *) fail "no sprint deferral: $BODY" ;; esac

# ---- Phase 5: GitHub, webhooks, notifications, intake ----
gh_secret="${GSD_GITHUB_WEBHOOK_SECRET:-demo-github-secret}"

# gh_send EVENT BODY [SECRET] -> sets STATUS and BODY, signing as GitHub does
gh_send() {
  local event="$1" payload="$2" secret="${3:-$gh_secret}" sig
  sig="sha256=$(printf '%s' "$payload" | openssl dgst -sha256 -hmac "$secret" | awk '{print $NF}')"
  STATUS="$(curl -sS -o "$work/body" -w '%{http_code}' -X POST -H 'Content-Type: application/json' \
    -H "X-GitHub-Event: $event" -H "X-Hub-Signature-256: $sig" -d "$payload" "$BASE/api/v1/integrations/github/webhook")"
  BODY="$(cat "$work/body")"
}
pr_payload() { # KEY NUMBER STATE(open|merged)
  local state=open merged=false action=opened
  if [ "$3" = merged ]; then state=closed merged=true action=closed; fi
  printf '{"action":"%s","number":%s,"pull_request":{"number":%s,"title":"%s: smoke test","body":"","html_url":"https://github.com/acme/smoke/pull/%s","state":"%s","draft":false,"merged":%s,"head":{"ref":"smoke"},"user":{"login":"smoke"}},"repository":{"full_name":"acme/smoke"}}' \
    "$action" "$2" "$2" "$1" "$2" "$state" "$merged"
}

# The demo's seeded linked work and rules.
req dave GET /tickets/GSD-3/links
expect 200 "a viewer sees the seeded pull request on GSD-3" 'acme/gsd#31'
req dave GET /projects/GSD/integrations/github
expect 200 "GSD has pull-request rules" '"configured":true'
case "$BODY" in *'"webhook_ready":true'*) ok "and the webhook secret is set" ;; *) fail "the webhook is not ready: $BODY" ;; esac

# The exit criterion: a merged pull request naming a ticket moves it to Done.
req carol POST /projects/GSD/tickets '{"title":"Smoke: moved by a pull request","type":"task"}'
expect 201 "scratch ticket for the GitHub flow"
pr_key="$(ticket_key GSD)"
gh_send ping '{"zen":"ok","repository":{"full_name":"acme/smoke"}}'
[ "$STATUS" = 200 ] || fail "signed ping: HTTP $STATUS $BODY"
ok "GitHub's ping is answered"
gh_send ping '{}' wrong-secret
[ "$STATUS" = 401 ] || fail "a wrong signature: HTTP $STATUS, want 401"
ok "a wrong signature is refused"
STATUS="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H 'X-GitHub-Event: ping' -d '{}' "$BASE/api/v1/integrations/github/webhook")"
[ "$STATUS" = 401 ] || fail "an unsigned request: HTTP $STATUS, want 401"
ok "an unsigned request is refused"
gh_send pull_request "$(pr_payload "$pr_key" 9001 open)"
[ "$STATUS" = 200 ] || fail "PR opened: HTTP $STATUS $BODY"
case "$BODY" in *'"to":"Code Review"'*) ok "an opened pull request moves the ticket to Code Review" ;; *) fail "PR opened did not move it: $BODY" ;; esac
req dave GET "/tickets/$pr_key"
expect 200 "the ticket is in Code Review" '"name":"Code Review"'
gh_send pull_request "$(pr_payload "$pr_key" 9001 merged)"
[ "$STATUS" = 200 ] || fail "PR merged: HTTP $STATUS $BODY"
req dave GET "/tickets/$pr_key"
expect 200 "a merged pull request moves it to Done" '"name":"Done"'
req dave GET "/tickets/$pr_key/links"
expect 200 "the pull request is linked and merged" '"state":"merged"'
req dave GET "/tickets/$pr_key/history"
expect 200 "history says GitHub did it" '"name":"GitHub"'

# Notifications: a mention reaches the person named.
req carol GET /notifications
expect 200 "notifications are listed" '"unread"'
req bob POST "/tickets/$pr_key/comments" "{\"body\":\"@carol smoke-test mention\"}"
expect 201 "a comment mentions Carol"
req carol GET "/notifications?limit=1"
expect 200 "Carol is notified of the mention" '"type":"mentioned"'
note_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req carol POST "/notifications/$note_id/read"
expect 204 "and can mark just that one read"
req carol POST /reminders/run
expect 403 "only an org admin can send reminders now"
req anon GET /notifications
expect 401 "notifications need a login"

# Intake: the demo token, de-duplication, and token management.
intake() { # TOKEN JSON -> sets STATUS and BODY
  STATUS="$(curl -sS -o "$work/body" -w '%{http_code}' -X POST -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$2" "$BASE/api/v1/intake/tickets")"
  BODY="$(cat "$work/body")"
}
dedupe="smoke-$(date +%s)"
intake gsdi_demo_token_for_local_use_only "{\"title\":\"Smoke intake alert\",\"type\":\"bug\",\"dedupe_key\":\"$dedupe\",\"on_duplicate\":\"group\"}"
[ "$STATUS" = 201 ] || fail "intake: HTTP $STATUS $BODY"
ok "the demo intake token creates a ticket"
intake_key="$(ticket_key GSD)"
case "$BODY" in *'"name":"Intake API"'*) ok "reported by the Intake API account" ;; *) fail "wrong reporter: $BODY" ;; esac
intake gsdi_demo_token_for_local_use_only "{\"title\":\"Smoke intake alert\",\"dedupe_key\":\"$dedupe\",\"on_duplicate\":\"group\"}"
[ "$STATUS" = 200 ] || fail "a repeat: HTTP $STATUS $BODY"
case "$BODY" in *'"duplicate":true'*'"occurrences":2'*) ok "a repeat is recognized and counted" ;; *) fail "repeat not recognized: $BODY" ;; esac
intake gsdi_not_a_token '{"title":"x"}'
[ "$STATUS" = 401 ] || fail "a bad token: HTTP $STATUS, want 401"
ok "a bad token is refused"
intake gsdi_demo_token_for_local_use_only '{"description":"no title"}'
[ "$STATUS" = 400 ] || fail "no title: HTTP $STATUS, want 400"
ok "a request without a title is refused"

req carol POST /projects/SMK/intake-tokens '{"name":"smoke"}'
expect 403 "only a project admin can create intake tokens"
req alice POST /projects/SMK/intake-tokens '{"name":"smoke"}'
expect 201 "a project admin creates one" '"token":"gsdi_'
smk_token="$(printf '%s' "$BODY" | grep -o '"token":"[^"]*"' | cut -d'"' -f4)"
smk_token_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
intake "$smk_token" '{"title":"Smoke: created with a project token"}'
[ "$STATUS" = 201 ] || fail "project token: HTTP $STATUS $BODY"
smk_key="$(ticket_key SMK)"
ok "the token creates tickets in its own project"
req alice DELETE "/intake-tokens/$smk_token_id"
expect 204 "and can be revoked"
intake "$smk_token" '{"title":"x"}'
[ "$STATUS" = 401 ] || fail "a revoked token: HTTP $STATUS, want 401"
ok "a revoked token stops working"

# Outbound webhooks: an endpoint is created, shown its secret once, and removed again.
req carol POST /projects/GSD/webhooks '{"url":"http://127.0.0.1:9/smoke"}'
expect 403 "only a project admin can add a webhook"
req alice POST /projects/GSD/webhooks '{"url":"http://127.0.0.1:9/smoke","events":["ticket.created"]}'
expect 201 "a project admin adds a webhook" '"secret":"whsec_'
hook_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req alice GET /projects/GSD/webhooks
expect 200 "it is listed" 'http://127.0.0.1:9/smoke'
case "$BODY" in *whsec_*) fail "the secret was listed: $BODY" ;; *) ok "without its secret" ;; esac
req alice POST /projects/GSD/webhooks '{"url":"ftp://example.com/x"}'
expect 400 "a non-http URL is refused"
req alice DELETE "/webhooks/$hook_id"
expect 204 "the webhook is deleted again"

# People: an administrator adds, edits, resets, and disables an account. Each run uses
# a new address, and the account is left disabled so the demo's people lists stay as seeded.
smk_email="smoke$(date +%s)$$@demo.test"
req bob POST /users "{\"email\":\"$smk_email\",\"name\":\"Smoke Person\",\"password\":\"smoke-start-pass-1\"}"
expect 403 "only an org admin can add a person"
req alice POST /users "{\"email\":\"$smk_email\",\"name\":\"Smoke Person\",\"password\":\"smoke-start-pass-1\"}"
expect 201 "an org admin adds a person"
smk_user="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
req smk POST /auth/login "{\"email\":\"$smk_email\",\"password\":\"smoke-start-pass-1\"}"
expect 200 "the new person signs in"
req bob PATCH "/users/$smk_user" '{"name":"Nope"}'
expect 403 "a member cannot edit people"
req alice PATCH "/users/$smk_user" '{"name":"Smoke Renamed"}'
expect 200 "an org admin renames them" 'Smoke Renamed'
req alice PATCH "/users/$alice_id" '{"role":"member"}'
expect 400 "the last administrator cannot be demoted"
req alice POST "/users/$alice_id/disable"
expect 400 "and cannot disable themself"
req alice PUT "/users/$smk_user/password" '{"password":"short"}'
expect 400 "a short password is refused"
req alice PUT "/users/$smk_user/password" '{"password":"smoke-second-pass-2"}'
expect 204 "an org admin resets their password"
req smk GET /me
expect 401 "which ends their old session"
req smk POST /auth/login "{\"email\":\"$smk_email\",\"password\":\"smoke-start-pass-1\"}"
expect 401 "and the old password"
req smk POST /auth/login "{\"email\":\"$smk_email\",\"password\":\"smoke-second-pass-2\"}"
expect 200 "the new password works"
req smk PUT /me/password '{"current_password":"wrong-wrong-wrong","new_password":"smoke-third-pass-3"}'
expect 403 "changing your own password needs the current one"
req smk PUT /me/password '{"current_password":"smoke-second-pass-2","new_password":"smoke-third-pass-3"}'
expect 204 "and then works"
req smk GET /me
expect 200 "the session used for it stays signed in"
req alice POST "/users/$smk_user/disable"
expect 200 "an org admin disables the account" '"disabled":true'
req smk GET /me
expect 401 "which ends its session"
req smk POST /auth/login "{\"email\":\"$smk_email\",\"password\":\"smoke-third-pass-3\"}"
expect 401 "and blocks sign-in"
req bob GET /users
case "$BODY" in *"$smk_email"*) fail "a disabled person is listed for members: $BODY" ;; *) ok "a disabled person is not offered in people lists" ;; esac
req alice GET '/users?include_disabled=true'
expect 200 "an org admin can still list them" "$smk_email"

# ---- Phase 7: grooming sessions (planning poker) ----

# The demo data: a closed session with history and a planned one, in Mobile App.
req dave GET /projects/APP/grooming-sessions
expect 200 "a read-only person can list grooming sessions" '"name":"Sprint 2 grooming"'
case "$BODY" in *'"name":"Backlog grooming"'*) ok "the planned session is listed too" ;; *) fail "Backlog grooming missing: $BODY" ;; esac
case "$BODY" in *'"accepted_count":3'*'"accepted_points":24'*) ok "the closed session shows 3 estimated tickets and 24 points" ;; *) fail "closed session totals: $BODY" ;; esac
closed_id="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*,"name":"Sprint 2 grooming"' | grep -o '[0-9]*' | head -1)"
req dave GET "/grooming-sessions/$closed_id"
expect 200 "its queue can be read" '"state":"skipped"'
case "$BODY" in *'"round":2'*) ok "a ticket needed a second round" ;; *) fail "no second round in the closed session: $BODY" ;; esac

# Who may do what.
req carol POST /projects/APP/grooming-sessions '{"name":"Not allowed"}'
expect 403 "a contributor cannot create a session"
req dave POST /projects/APP/grooming-sessions '{"name":"Not allowed"}'
expect 403 "a read-only person cannot create one"
req carol POST "/grooming-sessions/$closed_id/start"
expect 403 "a contributor cannot start or run a session"

# A full session through the API: queue, vote, reveal, accept.
req bob POST /projects/APP/tickets '{"type":"story","title":"Smoke: grooming one"}'
expect 201 "Bob creates a scratch ticket"
g_one="$(ticket_key APP)"
req bob POST /projects/APP/tickets '{"type":"story","title":"Smoke: grooming two"}'
expect 201 "and another"
g_two="$(ticket_key APP)"
g_name="Smoke grooming $(date +%s)$$"
req bob POST /projects/APP/grooming-sessions "{\"name\":\"$g_name\"}"
expect 201 "Bob creates a session" '"state":"planned"'
gid="$(printf '%s' "$BODY" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
G="/grooming-sessions/$gid"
req bob POST "$G/start"
expect 400 "an empty session cannot start"
req bob POST "$G/tickets" "{\"keys\":[\"$g_one\",\"$g_two\"]}"
expect 200 "Bob queues the two tickets" '"ticket_count":2'
req bob POST "$G/start"
expect 200 "Bob starts it" '"state":"active"'
req bob POST "$G/tickets/$g_one/open"
expect 200 "Bob opens the first ticket" '"state":"voting"'
req carol PUT "$G/tickets/$g_one/vote" '{"points":5}'
expect 200 "Carol votes 5"
req carol PUT "$G/tickets/$g_one/vote" '{"points":4}'
expect 400 "4 is not a card"
req dave PUT "$G/tickets/$g_one/vote" '{"points":5}'
expect 403 "a read-only person cannot vote"
req bob PUT "$G/tickets/$g_one/vote" '{"points":8}'
expect 200 "Bob votes 8"
req dave GET "$G"
expect 200 "Dave can watch the session"
case "$BODY" in *'"value":'*) fail "a card is visible before the reveal: $BODY" ;; *) ok "no card is visible before the reveal" ;; esac
req carol POST "$G/tickets/$g_one/reveal"
expect 403 "a contributor cannot reveal"
req bob POST "$G/tickets/$g_one/reveal"
expect 200 "Bob reveals" '"average":6.5'
req carol POST "$G/tickets/$g_one/accept" '{"points":8}'
expect 403 "a contributor cannot accept points"
req bob POST "$G/tickets/$g_one/accept" '{"points":8}'
expect 200 "Bob accepts 8" '"accepted_points":8'
req bob GET "/tickets/$g_one"
expect 200 "the points are on the ticket" '"points":8'
req bob GET "/tickets/$g_one/history"
expect 200 "and in its history" '"field":"points"'

# The live stream: signed-in people only, and it says "changed" as soon as it opens.
req anon GET "$G/events"
expect 401 "the live stream needs a signed-in person"
stream_out="$(curl -sN --max-time 2 -b "$work/carol" "$BASE/api/v1$G/events" 2>/dev/null || true)"
case "$stream_out" in *'event: changed'*) ok "the live stream opens with a changed event" ;; *) fail "stream sent: $stream_out" ;; esac

req bob POST "$G/close"
expect 200 "Bob closes the session"
req bob DELETE "$G"
expect 204 "and deletes it"
for k in "$g_one" "$g_two"; do
  req alice DELETE "/tickets/$k"
  expect 204 "cleanup: delete $k"
done

# ---- Phase 8: sprint retrospectives ----
# Platform Ops (OPS) has three closed retros with actions, a pulse, and themes that return.
req dave GET /projects/OPS/retros
expect 200 "a read-only person can list a project's retros" '"state":"closed"'
retro_id="$(printf '%s' "$BODY" | grep -o '"items":\[{"id":[0-9]*' | grep -o '[0-9]*$')"
[ -n "$retro_id" ] || fail "no retro id in $BODY"
req dave GET /projects/OPS/retro-trends
expect 200 "and read the trends" '"follow_through"'
case "$BODY" in *'"themes":[{'*) ok "the trends include themes that returned" ;; *) fail "no themes in the OPS trends: $BODY" ;; esac
case "$BODY" in *'"pulse":3.'*|*'"pulse":4.'*) ok "and the pulse average of each retro" ;; *) fail "no pulse averages: $BODY" ;; esac
case "$BODY" in *'"score"'*|*'"author"'*) fail "the trends carry a score or an author: $BODY" ;; *) ok "but no individual score or author" ;; esac
req anon GET /projects/OPS/retro-trends
expect 401 "the trends need a signed-in person"
req dave GET /projects/NOPE/retro-trends
expect 404 "and a missing project has none"
req dave GET "/retros/$retro_id"
expect 200 "a closed retro is readable by everyone" '"state":"closed"'
req dave GET "/retros/$retro_id/data"
expect 200 "with its sprint data, frozen" '"frozen":true'
req dave GET "/retros/$retro_id/actions"
expect 200 "and its actions" '"recommended":3'
req dave POST "/retros/$retro_id/cards" '{"column":"keep","body":"nope"}'
expect 403 "a read-only person cannot write a card"
req bob POST "/retros/$retro_id/cards" '{"column":"keep","body":"too late"}'
expect 400 "and nobody can write on a closed retro"
req carol POST "/retros/$retro_id/close"
expect 403 "only a maintainer closes a retro"
req bob POST "/retros/$retro_id/close"
expect 400 "and a closed retro stays closed"
stream_out="$(curl -sN --max-time 2 -b "$work/carol" "$BASE/api/v1/retros/$retro_id/events" 2>/dev/null || true)"
case "$stream_out" in *'event: changed'*) ok "the retro's live stream opens with a changed event" ;; *) fail "retro stream sent: $stream_out" ;; esac

# Hardening: browser protections, request ids, metrics off without a token, and the sign-in limit.
headers="$(curl -sSI "$BASE/")"
case "$headers" in *[Cc]ontent-[Ss]ecurity-[Pp]olicy:*"script-src 'self'"*) ok "the UI is served with a Content-Security-Policy" ;; *) fail "no CSP on the UI: $headers" ;; esac
case "$headers" in *[Xx]-[Ff]rame-[Oo]ptions:*DENY*) ok "and cannot be framed" ;; *) fail "framing is allowed: $headers" ;; esac
case "$headers" in *[Xx]-[Rr]equest-[Ii]d:*) ok "every answer carries a request id" ;; *) fail "no X-Request-Id: $headers" ;; esac
status="$(curl -sS -o /dev/null -w '%{http_code}' "$BASE/metrics")"
[ "$status" != 200 ] || fail "/metrics is served without a token"
ok "/metrics is not served without a token"
ghost="ghost$(date +%s)$$@demo.test"
for i in 1 2 3 4 5 6 7 8 9 10; do
  req anon POST /auth/login "{\"email\":\"$ghost\",\"password\":\"wrong-password-$i\"}"
  [ "$STATUS" = 401 ] || fail "failed sign-in $i: HTTP $STATUS, want 401: $BODY"
done
ok "ten failed sign-ins for one address are refused one by one"
req anon POST /auth/login "{\"email\":\"$ghost\",\"password\":\"wrong-password-11\"}"
expect 429 "the eleventh is rate limited"

# Clean up so the script can be re-run against the same demo data.
for k in "$dave_key" "$admin_key" "$web_key" "$one" "$two" "$pr_key" "$intake_key" "$smk_key"; do
  req alice DELETE "/tickets/$k"
  expect 204 "cleanup: delete $k"
done

echo "$pass checks passed"
