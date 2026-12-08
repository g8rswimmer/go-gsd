# 02 - Architecture

## 1. Overview

A modular monolith in Go: one deployable binary serving a REST API and the web UI, backed by PostgreSQL. A monolith keeps the MVP simple to build, test, and self-host; module boundaries leave room to split later.

```
 Browser (SPA) ──HTTPS──▶ ┌────────────────────────────┐
 CLI / scripts ──REST───▶ │  go-gsd server (single bin)│
 GitHub / Slack ─webhook▶ │  ┌──────────────────────┐  │
                          │  │ HTTP layer (router,  │  │
                          │  │ authN/Z, validation) │  │
                          │  ├──────────────────────┤  │
                          │  │ Domain services      │  │
                          │  │ projects, tickets,   │  │
                          │  │ workflow, boards,    │  │
                          │  │ sprints, metrics,    │  │
                          │  │ integrations         │  │
                          │  ├──────────────────────┤  │
                          │  │ Store (repositories) │  │
                          │  ├──────────────────────┤  │
                          │  │ Background workers   │  │
                          │  └──────────────────────┘  │
                          └─────────────┬──────────────┘
                                        │ SQL
                                   PostgreSQL
```

## 2. Technology choices

| Concern | Choice | Rationale |
|---------|--------|-----------|
| Language | Go | Project is `go-gsd`; single binary, strong concurrency |
| Router | `net/http` + `chi` | Stdlib-compatible, minimal |
| DB access | `pgx` with hand-written SQL | No ORM magic; metrics need hand-written SQL. `sqlc` can be adopted later if the query count warrants a generator |
| Migrations | `goose` (or `golang-migrate`) | Versioned SQL migrations |
| Frontend | React + TypeScript + Vite (decided), `dnd-kit` for drag/drop, Recharts for charts | Rich board interactions; embedded into binary via `go:embed` |
| Auth | Session cookie (HttpOnly) for UI, personal access tokens for API | Simple, secure |
| API spec | OpenAPI 3 | Client generation, docs |
| Jobs | In-process worker with a Postgres-backed queue table (`FOR UPDATE SKIP LOCKED`) | No extra infra |
| Observability | `slog`, `/healthz`, Prometheus `/metrics` | NFR-8 |

## 3. Code layout

```
cmd/gsd/            main, config, wiring
internal/
  auth/             users, sessions, tokens, RBAC
  team/             teams, membership
  project/          projects, keys, ticket sequence
  ticket/           tickets, comments, links, history
  workflow/         statuses, transitions, categories
  board/            boards, columns, WIP limits, swimlanes
  sprint/           sprints, backlog ranking
  metrics/          cycle/lead time, throughput, CFD, velocity, burndown, completion (pure, tested on fixtures)
  integration/      github, slack, webhooks
  httpapi/          handlers, middleware, DTOs
  store/            SQL queries, migrations
  domain/           types and validation shared by store and httpapi (no I/O)
  seed/             demo dataset for `gsd seed`
web/                frontend source (built assets embedded)
docs/
```

Rules: domain packages do not import `httpapi`; `httpapi` calls domain services; only `store` touches SQL.

## 4. Data model (core tables)

```
users(id, email, name, password_hash, role, created_at)
teams(id, name)  team_members(team_id, user_id, role)
projects(id, org_id, key UNIQUE, name, team_id, next_ticket_num)
project_members(project_id, user_id, role ENUM(contributor,maintainer,project_admin))
              -- no row = implicit read-only viewer; org admin bypasses

workflows(id, org_id, project_id UNIQUE, name)   -- one workflow per project
statuses(id, workflow_id, name, category ENUM(todo,in_progress,done), position)
transitions(workflow_id, from_status_id, to_status_id)

tickets(id, project_id, number, type, title, description, priority,
        status_id, assignee_id, reporter_id, parent_id,
        points, rank, sprint_id NULL, created_at, updated_at, resolved_at)
        UNIQUE(project_id, number)
ticket_labels(ticket_id, label)
ticket_links(from_id, to_id, kind)
comments(id, ticket_id, author_id, body, created_at)

ticket_events(id, ticket_id, actor_id, type, field, old_value, new_value,
              from_status_id, to_status_id, at)
              -- append-only; includes status transitions

boards(id, org_id, project_id, name, type ENUM(scrum,kanban))   -- Phase 2: kanban only
board_columns(id, board_id, name, position, wip_limit NULL)     -- wip_limit is advisory
column_statuses(board_id, column_id, status_id)                 -- UNIQUE(board_id, status_id)

sprints(id, org_id, project_id, name, goal, state ENUM(planned,active,closed),
        starts_on DATE, ends_on DATE, started_at, completed_at)
        -- UNIQUE(project_id, lower(name)); at most one 'active' per project
sprint_tickets_snapshot(sprint_id, ticket_id, committed, points_at_start, added_at,
                        removed_at, points_at_end, completed)

ticket_external_links(ticket_id, kind, external_id, repo, title, url, state, author)
project_github_rules(project_id, on_opened_status_id, on_merged_status_id,
                     close_when_all_merged, reopen_on_new_pr)
webhook_endpoints(id, org_id, project_id, url, secret_enc, events[], active, since_event_id)
webhook_deliveries(id, endpoint_id, event, ticket_event_id, payload, status, attempts, response_code, error)
notifications(id, org_id, user_id, ticket_id, type, actor_id, data, read_at, created_at)
reminder_log(ticket_id, due_date, kind, sent_at)
intake_tokens(id, org_id, project_id, name, token_hash, created_by, last_used_at, revoked_at)
jobs(id, kind, payload, run_at, attempts, max_attempts, status, locked_at, last_error)
event_cursors(name, last_id)
```

Key points:

- **`ticket_events` is the source of truth for metrics.** Every status change writes a row in the same transaction as the ticket update. Cycle time, lead time, time-in-status, and CFD are all derived from it.
- **Rank** is a project-wide `BIGINT` (smaller is higher) spaced 2^20 apart, so a reorder normally rewrites one row. Placing a ticket takes the midpoint of its new neighbors; when two neighbors have no room between them, the project's ranks are renumbered and the placement retried. New tickets go to the bottom. (A lexorank-style string was considered; integers are simpler to reason about and test, and renumbering is rare.)
- **Ticket IDs**: `projects.next_ticket_num` incremented in the creating transaction (row lock) for gap-free `KEY-N`.
- **History details (implemented in Phase 1).** Creating a ticket writes a `created` event and a `status_changed` event with `from_status_id` NULL, so time-in-status and flow metrics see a ticket's whole life. Status changes carry `from_status_id`/`to_status_id`; field changes carry text old/new values (assignee values are user ids; description changes record the event but not the text). Re-saving a ticket with no real change writes nothing. Deleting a ticket deletes its history by cascade.
- **Sessions and users.** `users(id, org_id, email, name, password_hash, role)` with a unique `(org_id, lower(email))`; `sessions(token_hash, user_id, expires_at)` holds only token hashes. `teams` and `team_members` are org-scoped; `project_members` holds explicit project roles.
- **Optimistic concurrency.** Ticket reads return an `ETag` derived from `updated_at` (microseconds); `PATCH` honors `If-Match` and answers 412 on a mismatch.
- **`org_id` everywhere**: every top-level table (users, teams, projects, workflows, boards, integrations, components, milestones, and so on) carries `org_id NOT NULL`. MVP runs a single seeded org, but all repository queries take the org from the request context, and child tables are scoped through their parent's `org_id` (composite foreign keys where cheap). This keeps a later multi-tenant path open without a data migration.
- **Meta/Jira additions** (see 05-research.md):
  ```
  components(id, org_id, project_id, name, owner_team_id)
  tickets += component_id, due_at, dedupe_key, template_id
  ticket_templates(id, org_id, type, body_md, checklist_json)
  ticket_checklist_items(ticket_id, position, text, done)
  milestones(id, org_id, name, due_at)  tickets += milestone_id
  saved_filters(id, org_id, owner_id, name, filter_json)
  auto_close_rules(id, org_id, project_id, trigger, action)
  boards += cycle_time_status_ids  statuses += is_global_target BOOL
  ```
- **People (Phase 5b).** `users.disabled_at` (null while active). A disabled account keeps its row, history, project roles, and assignments, but cannot sign in or hold a session, is left out of people pickers and of notification, mention, and reminder targets, and cannot be newly added to a project. Admin writes lock the org's active administrators (`SELECT ... FOR UPDATE`) so two requests cannot each remove the other's admin rights.
- **Phase 5 tables (implemented).** The block above. Other changes: `users.system` (accounts the system acts as: "GitHub" and "Intake API"; they appear in history but cannot sign in, and are left out of people pickers, notifications, and workload); `tickets.dedupe_key` and `tickets.occurrences` (intake API); the `linked` event type; the planned `integrations(kind, config_json)` table was not needed (see section 8). `auto_close_rules(trigger, action)` became two columns on `project_github_rules`.
- **Phase 4 tables (implemented).** `board_cycle_statuses(board_id, status_id)` for the configurable cycle-time statuses (FR-55); the `deferred` event type and an index on `ticket_events(type, at)`. The planned `boards += cycle_time_status_ids` became this table. No other schema: every report is computed from `ticket_events`, `tickets`, and the sprint snapshot.
- **Phase 3 tables (implemented).** `sprints`; `tickets.rank` (backfilled in creation order for existing tickets) and `tickets.sprint_id`; `sprint_tickets_snapshot`; `ticket_events.sprint_id` and the `scope_changed` event type. Sprints belong to a **project** (one backlog, one active sprint), not to a board: a scrum *board* is a view of the active sprint's tickets. Snapshot rows: `committed` (in the sprint when it started) with `points_at_start`; `added_at` for tickets that joined later; `removed_at` for tickets that left; and at completion `points_at_end` and `completed`. They are written when the sprint starts, when a ticket enters or leaves it while active, and when it completes, so later edits never rewrite a finished sprint. A closed sprint reads its points from `points_at_end`, an active one from the live tickets.
- **Phase 2 tables (implemented).** `transitions`; `statuses.is_global_target`; `boards`/`board_columns`/`column_statuses`; `components(id, org_id, project_id, name, owner_team_id)`; `ticket_templates(project_id, type, body, checklist jsonb)`; `ticket_checklist_items(ticket_id, position, text, done)`; `saved_filters(id, org_id, project_id, owner_id, name, shared, params jsonb)`; `tickets.due_date` (a date, not an instant) and `tickets.component_id`. Saved filters hold the same query parameters the ticket list accepts, validated against a whitelist, and each is personal or shared with the project. The `boards += cycle_time_status_ids` and `tickets += dedupe_key, template_id, milestone_id` additions above are not built yet (they belong to later phases or are post-MVP). Templates are copied onto tickets, so no `template_id` is stored.
- **Deferrals** are `ticket_events` of type `deferred` (due date moved later, removed from sprint or milestone), so deferral rates need no extra table.
- **Filters** are structured JSON from the filter form, translated to a parameterized SQL `WHERE` (never string-concatenated). A query language can be layered on later by parsing into the same structure.
- **Scope changes** (implemented in Phase 3): adding or removing a ticket, or re-estimating one, while its sprint is `active` writes a `scope_changed` event (`field` = `added`, `removed`, or `points`, with `sprint_id`), alongside the ordinary `field_changed` event for the sprint assignment. The sprint's *scope summary* and each ticket's *flag* are not summed from events: they are computed by comparing the current sprint with the start-of-sprint snapshot (below), so putting a removed ticket back, or restoring an estimate, clears the flag. Events remain the audit trail and the input to Phase 4's sprint report.
- **WIP limits** are soft: `wip_limit` is advisory, and the API returns a `wip_exceeded` flag per column rather than rejecting the move.

## 5. Workflow engine

**Statuses and transitions (Phase 2).** `statuses` carries `is_global_target`; `transitions(workflow_id, from_status_id, to_status_id)` holds explicit one-way moves. A move from A to B is allowed when `A = B`, or B is a global target, or a transition `A -> B` exists (`domain.Workflow.Allows`, mirrored in the web client so the UI can grey out impossible drops). The store re-checks inside the transaction that moves the ticket and answers refused moves with HTTP 409 naming both statuses; refused moves write no history. Creating a ticket directly in a status is not a transition and is always allowed.

New projects start flexible (every status is a global target). Upgraded Phase 1 projects keep their old any-to-any behavior (migration 00005 marks every existing status global); maintainers tighten it from the workflow editor.

**Editing rules.** Status names are unique per workflow ignoring case. A workflow keeps at least one status and at least one `done`-category status. A status can only be deleted when no ticket is in it; deleting one removes board columns left with no status and renumbers positions. Changing a status into or out of the `done` category sets or clears `resolved_at` on the tickets currently in it (this is not recorded as a ticket event, because no ticket changed). Reordering needs the full id list; the first status is where new tickets start. All workflow edits take a row lock on the project's workflow so concurrent edits serialize.

**Resolution.** Entering a `done`-category status sets `resolved_at`; leaving it (reopen) clears it. The first entry into an `in_progress`-category status marks the start of cycle time (computed in Phase 4 from `ticket_events`).

**Boards.** A board maps statuses to columns; a column may group several statuses, and a status is on at most one column per board. Dropping a card on a column moves it to the first status in that column the workflow allows from the card's current status (the client picks; the server enforces). Statuses on no column form the board's **backlog** (FR-61): `GET /boards/{id}/backlog` lists them, and a default board leaves the first (backlog) status off its columns. WIP limits are advisory: the board view reports `wip_count` (every ticket in the column's statuses, ignoring filters, so the warning does not change as people filter) and `wip_exceeded`; no move is ever blocked.

**Board view limits.** Each column returns at most 100 cards (ordered by priority, then most recently updated) and reports the full `total`; columns of `done`-category statuses show only tickets resolved in the last 14 days. Counting and ordering happen in one window-function query.

**Components and teams.** A component belongs to a project and may name an owning team. A ticket's team is *derived* from its component's current owner rather than copied, so reassigning a component moves its tickets with it and nothing goes stale. (FR-43 says tickets "auto-assign to the owning team"; tickets still have a single person as assignee, and the team is shown and filterable alongside it.)

**Templates and checklists.** One template per ticket type per project (a description and a list of steps). When a ticket is created without a description, the template body fills it in; when `checklist` is omitted, the template's steps become the ticket's checklist (an explicit list, even an empty one, wins). Templates are copied, never linked: editing or deleting a template does not change existing tickets. Checklist changes are recorded as `field_changed` events (`field = checklist`) but do not touch `updated_at`, so ticking a step never makes someone else's open edit form stale.

**Time in status.** `status_since` is the time of the ticket's latest `status_changed` event (or its creation), computed in the ticket query, so editing other fields never resets it.

**Sprints (Phase 3).** A sprint is `planned` (editable, deletable, takes tickets freely), `active` (one per project; takes and loses tickets as flagged scope changes), or `closed` (history). *Starting* needs an end date and no other active sprint; it freezes the commitment. *Completing* needs maintainer (FR-54): finished tickets stay with the closed sprint, and unfinished ones move to the backlog, a planned sprint, or a new sprint, each recorded in the ticket's history. A finished ticket that still has unfinished sub-tasks blocks completion (our reading of "sub-tasks must be done first"). Tickets in a closed sprint cannot be moved out of it, and a closed sprint cannot take new tickets. The sprint can overrun its end date; the UI says "N days over" and nothing is forced.

**Backlog and ranking.** The scrum backlog is the project's unresolved, non-epic tickets in no sprint, in rank order, paged by rank. Moving a ticket between the backlog and sprints, and reordering it, is one operation (`POST /tickets/{key}/rank`) so the move and its position are atomic; the project row is locked for the duration so concurrent reorders and ticket creation serialize. Contributors may rank and move (FR-65); neither changes the ticket's `updated_at`, so planning never makes an open edit form stale.

**Scrum boards.** A board of type `scrum` shows only the active sprint's tickets (every one, however long ago it finished, with no 14-day window), with WIP counts scoped to the sprint; with no sprint running it is empty and says so. A scrum project starts with a workflow *without* a "Backlog" stage (its backlog is a list, not a stage), so new tickets start at To Do and appear on the board once they are in a sprint; its default board shows every stage. A project can have kanban and scrum boards side by side; the Backlog tab follows the selected board's type.

## 6. Metrics design

**Implemented in Phase 4.** The calculations live in `internal/metrics`, pure functions of ticket histories (no database, no clock: callers pass `Now`), so each is tested against a small hand-computed fixture. `internal/store/metrics.go` loads the histories: every ticket matching the filter with its status moves (from `status_changed` events) and point changes (from `field_changed` events on `points`). The design note's original idea of doing it all in SQL was dropped for this: replaying events in Go is easier to test, and at MVP scale (thousands of tickets) a report is a few queries and a loop. If that slows, the next step is a nightly `metric_daily` rollup, not caching.

Conventions: days are **UTC** calendar days; durations are days to two places; **epics are never counted** (they contain work, they are not work); a ticket's **team** is the team that owns its component; buckets are **runs of seven days ending on the range's end date**, so a range always yields the same buckets.

| Metric | Definition as built |
|--------|---------------------|
| Lead time | `resolved_at - created_at`, for tickets resolved in the range. Also the "resolution time" report |
| Cycle time | `resolved_at -` the ticket's **first entry into a cycle-time status**, for tickets resolved in the range. Tickets that were resolved without ever entering one are counted as `excluded`, not as zero. A reopened ticket uses its latest resolution |
| Cycle-time statuses | Per board (`board_cycle_statuses`); none configured means every in-progress-category status. The reports use the project's oldest board unless `board_id` names another |
| Time in status | Sum of the intervals between a ticket's status moves, per status name, clipped to the range and to now; per visit, a ticket re-entering a status counts again. A ticket still in a done status is not "in" it |
| Bottleneck | The **in-progress** status with the highest average time per visit, among those entered at least 3 times (so one slow ticket is not a bottleneck). To Do is never one: it is waiting, not work in flight |
| Velocity | Per closed sprint: committed points (snapshot at start) and completed points (`points_at_end` of tickets finished); trailing average over this sprint and the two before |
| Burndown / burnup | For each UTC day of the sprint, replayed from history: points in scope, points whose ticket is in a done status, and the difference. Scope follows tickets added and removed (from the snapshot's `added_at`/`removed_at`) and re-estimates (a ticket's points at a moment: the latest change before it, else the first later change's old value, else current). The ideal line runs from the committed points at the start to zero at the end date |
| CFD | For each day in the range, the number of tickets in each status (grouped by name, in workflow order) at the end of the day |
| Throughput | Tickets (and their points) resolved per bucket |
| Control chart | Cycle time per resolved ticket; rolling average over a window of 20% of the items (odd, at least 5, never more than there are), **centred** on each point and shorter at the ends, with a band of one population standard deviation of the same window |
| Created vs resolved | Tickets created and resolved per bucket, the difference, and its running total |
| Average age | Age of every unresolved ticket now, overall and by status; a snapshot, so the date range does not apply |
| Workload | Open tickets, in-progress tickets, open points, and unestimated tickets per assignee now; a snapshot |
| Completion rate | For tickets whose **due date falls in the range**: on time (resolved on or before the due date), late, overdue (open, past due), upcoming. Rate = on time / (on time + late + overdue), absent when nothing has come due. By team or project; deferral counts come from `deferred` events in the range |
| Sprint report | From the start-of-sprint snapshot: completed, pushed back (not finished when the sprint closed), added after the start, removed. A running sprint reads the live tickets, a closed one its frozen outcome |
| Epic report | Progress (done, points done and left, unestimated) and the epic's tickets by status |

**Deferrals (FR-50)** are `ticket_events` of type `deferred`: a due date moved *later* (field `due_date`), or unfinished work leaving a *running* sprint (field `sprint`), including each ticket carried over when a sprint is completed. Setting or clearing a due date, moving it earlier, or rearranging a *planned* sprint is not a deferral. Milestones do not exist yet. Earlier history is not backfilled. Deferral events are report data: the ticket history endpoint leaves them out, since the same change is already there as a field change.

**Seed and tests only:** `StampTicket`, `SpreadTicketHistory`, and `StampSprint` give tickets and sprints exact times (a real transition stamps "now"), which is how the demo gets eight weeks of history and the integration tests get exact fixtures.

Sprint start/close snapshot rows (`sprint_tickets_snapshot`) freeze committed vs completed points so later edits don't rewrite history.

## 7. API (REST, `/api/v1`)

The authoritative description is `api/openapi.yaml`; a test fails if it and the router disagree. Summary:

```
POST   /auth/login | /auth/logout          GET /me
GET/POST /users           (GET hides disabled people; org admins add ?include_disabled=true)
PATCH  /users/{id}         name, email, role (org admin)
PUT    /users/{id}/password   set a password (org admin)      POST /users/{id}/disable | /enable
PATCH  /me   PUT /me/password   your own name and password
GET/POST /teams, /teams/{id}/members
GET/POST /projects          GET /projects/{key}
GET/PUT/DELETE /projects/{key}/members/{userID}
GET/POST /projects/{key}/tickets           (filters: status, assignee, type, label, q, component,
                                            team, epic, due, resolved; cursor paging)
GET/PATCH/DELETE /tickets/{key}-{n}
POST   /tickets/{key}-{n}/transition       {status_id}   (409 if the workflow forbids the move)
GET/POST /tickets/{key}-{n}/comments       GET /tickets/{key}-{n}/history
POST/PATCH/DELETE /tickets/{key}-{n}/checklist[/{itemID}]
GET    /projects/{key}/workflow            statuses + transitions
POST/PATCH/DELETE /projects/{key}/workflow/statuses[/{id}]
PUT    /projects/{key}/workflow/order | /workflow/transitions
GET/POST /projects/{key}/boards            GET/PATCH/DELETE /boards/{id}
PUT    /boards/{id}/columns                GET /boards/{id}/view | /backlog
GET/POST /projects/{key}/components        PATCH/DELETE /components/{id}
GET    /projects/{key}/templates           PUT/DELETE /projects/{key}/templates/{type}
GET/POST /projects/{key}/filters           DELETE /filters/{id}
GET/POST /projects/{key}/sprints           GET/PATCH/DELETE /sprints/{id}
POST   /sprints/{id}/start | /complete     (complete: {destination: backlog|sprint|new_sprint, ...})
POST   /tickets/{key}/rank                 {sprint_id?, before? | after?}
GET    /boards/{id}/planning               sprints with tickets + ranked backlog (scrum boards)
GET    /projects/{key}/epics               epic progress
-- later phases
GET    /tickets/{key}/links                              branches, pull requests, commits linked to a ticket
GET/PUT/DELETE /projects/{key}/integrations/github       pull-request rules (maintainer to change)
GET/POST /projects/{key}/webhooks    PATCH/DELETE /webhooks/{id}    POST /webhooks/{id}/test
GET    /webhooks/{id}/deliveries     POST /webhook-deliveries/{id}/redeliver          (project admin)
GET/POST /projects/{key}/intake-tokens    DELETE /intake-tokens/{id}                  (project admin)
GET    /notifications                POST /notifications/read-all    POST /notifications/{id}/read
POST   /reminders/run                                    send reminders now (org admin)
POST   /integrations/github/webhook                      public: authenticated by HMAC signature
POST   /intake/tickets                                   public: authenticated by an intake token
GET    /metrics/cycle-time|lead-time|throughput|time-in-status|cfd|created-vs-resolved|age|workload
GET    /metrics/completion-rate|deferrals|velocity      (filters: project, team, type, from, to; velocity needs one project)
GET    /sprints/{id}/progress | /sprints/{id}/report     (burndown + burnup days; sprint report)
GET    /tickets/{key}/epic-report
PUT    /boards/{id}/cycle-time-statuses                  (maintainer)
```

Permissions: reading is open to every signed-in user. Contributors write tickets, comments, checklists, and transitions, and rank tickets and move them between the backlog and sprints; maintainers also delete tickets, configure the workflow, boards, components, and templates, and create, edit, delete, start, and complete sprints; project admins also manage membership. Saved filters are personal preferences, so anyone may keep their own; sharing one with the project needs contributor.

Conventions: JSON, cursor pagination, RFC 7807 problem responses, optimistic concurrency via `updated_at`/ETag on ticket PATCH.

## 8. Integrations

**Implemented in Phase 5.**

**Background work.** `jobs` is a Postgres queue claimed with `FOR UPDATE SKIP LOCKED`, so any number of servers can run workers and each job runs once (a job whose worker died is taken over after five minutes). `internal/worker` runs in the server process (turn it off with `GSD_DISABLE_WORKER`). Jobs are scheduled against the *database's* clock, because they are claimed against it and the app server's may differ by milliseconds. A failed delivery waits 30s, 2m, 10m, 1h, 6h and is then failed for good; the delivery log records each try. Once a day the worker deletes finished jobs and delivery records older than two weeks.

**Event fan-out.** Outbound webhooks are driven by the append-only `ticket_events`, read by a *tailer* from a cursor stored in `event_cursors`. No existing write path changed, an event is fanned out exactly once (one worker holds an advisory lock to read), and it works the same for events written by the API, the GitHub integration, or the seed. A new endpoint only receives events after it was created (`since_event_id`), never history. Events no endpoint wants still advance the cursor.

**GitHub** (FR-36, FR-37, FR-47). `POST /integrations/github/webhook` is public and authenticated by the HMAC-SHA256 signature in `X-Hub-Signature-256`, verified in constant time against `GSD_GITHUB_WEBHOOK_SECRET` (the endpoint is off without it; the secret is never stored). Handled events: `pull_request`, `push`, `create`, `delete`, `ping`.
- Ticket keys are found in the branch name, the pull request title and the first 2000 characters of its description, and commit messages, case-insensitively (`feature/gsd-42-login` names `GSD-42`) and only where the key is not glued to a longer word. A key that names no ticket is ignored. A delivery may touch at most 25 tickets, a push looks at 20 commits.
- Each match becomes a row in `ticket_external_links` (kind `pull_request`, `branch`, or `commit`; state `open`, `draft`, `merged`, `closed`, `active`, `deleted`), written with a `linked` history event only when it is new or its state changed, so GitHub redelivering an event changes nothing.
- A pull request's state comes from the payload (`state`, `merged`, `draft`), not from the action name, which makes the handling robust to actions we do not list.
- **Rules** are per project and off until set: with none, links are only recorded. *Opened* (a draft does not count until marked ready) moves the ticket to the chosen status, but only **forward** in the workflow (an opened PR never pulls a ticket back from QA). *Merged* moves it to the chosen status. *Wait for all* (FR-47) holds the merge move until none of the ticket's other pull requests is open. *Reopen on a new PR* (FR-47) moves a ticket back to the "opened" status when a new pull request opens on a ticket the integration itself finished; a ticket a person finished stays finished (decided from who made the last status change). Every move goes through the same transition check as a person's, so a workflow that forbids it refuses it: the link is still recorded and the response says why.
- The moves are made by the system account "GitHub", so history says who did it.

**Outbound webhooks** (FR-39). Per project, project-admin managed. Each delivery is `POST`ed JSON with `X-GSD-Event`, `X-GSD-Delivery`, `X-GSD-Timestamp`, and `X-GSD-Signature: sha256=<hex HMAC-SHA256 of the body under the endpoint's secret>`. The secret is generated by the server, shown once, and stored encrypted (AES-256-GCM) under `GSD_SECRET_KEY`; endpoints cannot be created without a key. Events: `ticket.created`, `ticket.updated`, `ticket.status_changed`, `ticket.commented`, `ticket.scope_changed`, `ticket.linked`, plus `ping` for tests. A 2xx is success; redirects are not followed.

**Notifications** (FR-40). Written in the same transaction as the change, so a notification exists exactly when its change does: *assigned* (on create or reassign, not to yourself), *mentioned* (`@name`, where name is the part of an email before the `@`, matched only if exactly one person has it), and *commented* (to the ticket's assignee and reporter, unless already told by a mention). System accounts are never notified. The UI polls an unread count every 30 seconds.

**Reminders and escalation** (FR-46). The worker runs a pass at startup and every `GSD_REMINDER_INTERVAL` (an hour). A person is sent **one reminder digest a day** naming their tickets due today or tomorrow and tickets that have become overdue; a ticket is reminded about once per due date and kind. Tickets overdue `GSD_ESCALATE_AFTER_DAYS` (3) or more are **escalated once** to the project's maintainers and admins (the org admins if there are none), excluding the ticket's own assignee, in **one escalation digest a day** per person. Whatever a digest could not include (the person already had one today) waits for tomorrow's: that is the throttle against notification fatigue.

**Intake API** (FR-42). `POST /intake/tickets` with `Authorization: Bearer gsdi_...`. A token belongs to one project and carries contributor-level rights there; only its SHA-256 is stored; it is shown once and can be revoked. Tickets are reported by the system account "Intake API". With a `dedupe_key`, a request matching an **open** ticket of that project is a repeat: `skip` (default) returns it, `group` also adds a comment and increments `occurrences`. Concurrent repeats are serialized by an advisory lock on the key, so exactly one creates a ticket. Once the first ticket is resolved the same key opens a new one.

**Slack**: out of MVP. A later Slack app would create tickets and post ticket updates, reusing the ticket event stream and the same job queue and webhook delivery.

## 9. Security

- RBAC: reads are open to all authenticated users; every mutation requires the matching project role (contributor < maintainer < project_admin) or org admin. The rules live in one place (`auth.Allowed`) and every mutating handler calls `Server.authorize` before touching data; integration tests assert the denial for each role on each mutating route. (A separate service layer was not introduced in Phase 1; revisit if non-HTTP entry points such as the intake API or webhooks need the same checks.)
- Sessions: random 256-bit token in an HttpOnly, SameSite=Lax cookie (`Secure` via `GSD_COOKIE_SECURE`); only the SHA-256 of the token is stored; 7-day expiry. CSRF: SameSite=Lax plus rejection of state-changing requests whose `Origin` names another host. Passwords: argon2id (19 MiB, 2 iterations). Login errors are identical for unknown email and wrong password, with equalized timing. The Origin check compares against the request `Host`, so a reverse proxy must pass the original `Host` header through. Sign-in is rate limited (below).
- Accounts: an admin resetting a password, disabling an account, or a person changing their own password deletes the sessions involved (a self-change keeps the session in use), so a stolen cookie or a leaver's open browser stops working at once. Disabled accounts are refused at login with the same message as a wrong password, and are rejected when a session is looked up. The last active admin cannot be demoted or disabled. `gsd passwd` (email and new password from `GSD_PASSWD_EMAIL` and `GSD_NEW_PASSWORD`, so neither lands in a process list) is the way back in for an install with no usable admin. Admin actions are written to the server log; there is no in-app audit trail yet.
- Secrets: the GitHub webhook secret lives only in the environment. Outbound-webhook signing secrets are encrypted at rest (AES-256-GCM) with `GSD_SECRET_KEY` and shown once; intake tokens are stored only as SHA-256 hashes and shown once. Webhook URLs can carry tokens, so unlike other reads, listing them needs the project-admin role.
- **Outbound webhooks cannot be aimed at the internal network** (SSRF). The check runs on the connection about to be made, after name resolution, so a hostname that resolves (or later changes) to a private, loopback, link-local (including cloud metadata), CGNAT, or multicast address is refused; redirects are not followed and proxies are ignored. `GSD_WEBHOOK_ALLOW_PRIVATE=true` lifts it for installs that deliver to internal services (the demo does).
- The two public endpoints (GitHub webhook, intake) are exempt from the session and `Origin` checks that protect browser requests; each is authenticated by its own credential (HMAC signature, bearer token). Each is rate limited by address on failures (and intake per token).
- **Access audit (Phase 6).** `TestAccessAudit` walks the router, requires every route to be classified in a table (public, any signed-in person, contributor, maintainer, project admin, org admin), and calls each as an anonymous caller and as one person of each level, in a fresh project per call: refused below its level, allowed at it. A route added without a classification fails `TestRoutesAreClassified`, so no endpoint ships without someone deciding who may call it.
- **Rate limits (Phase 6).** In-memory, per instance. Failed sign-ins: 10 per account and 40 per client address per 15 minutes, only failures counted, an account's count cleared by a good sign-in. Rejected intake tokens and bad GitHub signatures: 20 per address per minute. Intake: a bucket per token (burst 30, 2 a second). API: a bucket per signed-in person (1200 a minute by default, `GSD_RATE_LIMIT_API_PER_MINUTE`). The client address is the connection's, or with `GSD_TRUST_PROXY` the last `X-Forwarded-For` entry (exactly one trusted proxy).
- **Browser protections (Phase 6).** A Content-Security-Policy of `default-src 'self'` with scripts from this server only (inline styles allowed, because the charts size themselves with style attributes), `frame-ancestors 'none'`, `X-Frame-Options: DENY`, `nosniff`, a same-origin referrer policy, a permissions policy, HSTS when `GSD_COOKIE_SECURE` is on, `no-store` on API answers, and long-lived caching only for hashed asset files.
- **Server limits (Phase 6).** Header, read, write, and idle timeouts and a header size cap on the HTTP server; request bodies of at most 1 MiB (5 MiB for the GitHub webhook).
- **Dependencies (Phase 6).** `govulncheck` over the Go modules and `npm audit` over the web and audit tooling are release-gate steps and a CI job; the Go version in `go.mod` is pinned to a patch release that carries the standard-library fixes.
- All SQL parameterized (including dynamic filters, which only vary the `WHERE` structure, never splice values); markdown, when rendered, is sanitized.

## 9a. Performance and observability (Phase 6)

**Measured, not guessed.** `gsd seed-load` builds a deterministic project of 50,000 tickets with about 230,000 events, 200 epics, ten components, 26 closed sprints with snapshots, a running sprint and three planned ones, in set-based SQL. `gsd bench` signs in 30 simulated people, each pausing about 300 ms between actions, and mixes board views, planning, moves and re-ranks, ticket lists and search, ticket pages, all reports, and writes. Results and method are in the operator guide.

What it found, and the design that followed:

- **Build only what is shown.** The board query ranks ticket ids (a window function over `id`, column, priority, and recency) and then builds full cards for the at most 100 per column that are shown, in a second query by id. Building a card (labels, checklist, last status move, links to joins) for every ticket before cutting the column was proportional to the project, not the screen.
- **Ask for "open or recently finished" in a form an index answers.** `resolved_at IS NULL OR resolved_at > now() - 14 days` replaces a join to statuses. Partial indexes `tickets_open (project_id, status_id) WHERE resolved_at IS NULL` and `tickets_resolved (project_id, resolved_at) WHERE resolved_at IS NOT NULL` serve open work and recent finishes without reading the long tail of done tickets.
- **Sprint totals from an index, and not at all for closed sprints.** `tickets_sprint_cover (sprint_id) INCLUDE (points, resolved_at)` gives counts and points as index-only scans; a closed sprint's points come from its snapshot, which is frozen, without reading its tickets; the planning view asks only for planned and running sprints.
- **Reports are the expensive read, so they are bounded.** A report replays a project's tickets and status moves in Go (see section 6). At 50,000 tickets that is 200 to 400 ms each, enough to starve everything else when several run at once. So at most a quarter of the CPUs' worth (one to four) are computed at a time (the rest wait), identical concurrent requests share one computation (`singleflight`), and an answer is reused for up to `GSD_REPORT_CACHE` (30 seconds) until any change succeeds through the same server (a write counter is part of the cache key). A change made through another instance can go unseen for up to the time limit. The next step beyond this, when an installation outgrows it, is the rollup table section 6 anticipated.
- **One in-memory cache and limiter set per instance** is deliberate: no shared state beyond the database keeps a second instance a matter of starting it.

**Observability.** `/healthz` (process), `/readyz` (database), and `/metrics` in Prometheus text format when `GSD_METRICS_TOKEN` is set: request counts and latency histograms by route *pattern* (not path, so cardinality is bounded by the router), requests in flight, background jobs by state, database pool use, and build info. The exposition is hand-written (about 150 lines) rather than a client library, to keep the dependency list short. Every response carries `X-Request-Id`, which is also in the request's log line.

## 10. Deployment

Docker image (distroless) + `docker-compose.yml` with Postgres. Config via env vars. Migrations run on startup (flag-controlled). Backups are the operator's responsibility (documented).

## 11. Testing strategy

- Unit tests for workflow rules and metric calculations (table-driven, with fixture event streams).
- Integration tests with a real Postgres (testcontainers).
- API contract tests from OpenAPI; a few end-to-end UI tests (Playwright) for drag/drop and sprint flow.
