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
  metrics/          velocity, burndown, cycle/lead time, CFD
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

sprints(id, board_id, name, goal, state ENUM(planned,active,closed),
        starts_at, ends_at, completed_at)
sprint_tickets_snapshot(sprint_id, ticket_id, points_at_start, points_at_end,
                        completed BOOL)

integrations(id, kind, config_json, secret_ref)
ticket_external_links(ticket_id, kind, external_id, url, state)
notifications(id, user_id, ticket_id, type, read_at, created_at)
jobs(id, kind, payload, run_at, attempts, status)
```

Key points:

- **`ticket_events` is the source of truth for metrics.** Every status change writes a row in the same transaction as the ticket update. Cycle time, lead time, time-in-status, and CFD are all derived from it.
- **Rank** uses a lexorank-style string (or fractional index) so reordering touches one row.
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
- **Phase 2 tables (implemented).** `transitions`; `statuses.is_global_target`; `boards`/`board_columns`/`column_statuses`; `components(id, org_id, project_id, name, owner_team_id)`; `ticket_templates(project_id, type, body, checklist jsonb)`; `ticket_checklist_items(ticket_id, position, text, done)`; `saved_filters(id, org_id, project_id, owner_id, name, shared, params jsonb)`; `tickets.due_date` (a date, not an instant) and `tickets.component_id`. Saved filters hold the same query parameters the ticket list accepts, validated against a whitelist, and each is personal or shared with the project. The `boards += cycle_time_status_ids` and `tickets += dedupe_key, template_id, milestone_id` additions above are not built yet (they belong to later phases or are post-MVP). Templates are copied onto tickets, so no `template_id` is stored.
- **Deferrals** are `ticket_events` of type `deferred` (due date moved later, removed from sprint or milestone), so deferral rates need no extra table.
- **Filters** are structured JSON from the filter form, translated to a parameterized SQL `WHERE` (never string-concatenated). A query language can be layered on later by parsing into the same structure.
- **Scope changes**: adding/removing a ticket or editing points while its sprint is `active` writes a `scope_changed` event (with points delta); the sprint header and burnup/Sprint Report read from these events and from `sprint_tickets_snapshot`.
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

## 6. Metrics design

All computed with SQL over `ticket_events` (plus caching if needed).

| Metric | Definition |
|--------|------------|
| Lead time | `resolved_at - created_at` |
| Cycle time | `resolved_at - first entry into an in_progress-category status` |
| Time in status | Sum of intervals between consecutive status events, per status |
| Velocity | Sum of `points_at_end` for tickets completed in the sprint, per closed sprint |
| Burndown | For each day in the sprint: points of sprint tickets not yet in a done category at end of day (replay events) |
| CFD | For each day: count of tickets per status (or category), via window over events |
| Throughput | Count of tickets resolved per week |
| Burnup | Per day: total sprint scope vs completed points |
| Control chart | Cycle time per resolved ticket (over the board's cycle-time statuses); rolling average over a window of 20% of items (odd, min 5) and standard deviation band |
| Created vs Resolved | Daily counts of created and resolved tickets, cumulative difference |
| Average age | Mean age of unresolved tickets, by status or filter |
| Completion rate | Done-by-due-date / due, per team and project; deferral count from `deferred` events |
| Bottleneck flag | Status with highest average time-in-status or columns repeatedly at or over WIP limit |

Sprint start/close snapshot rows (`sprint_tickets_snapshot`) freeze committed vs completed points so later edits don't rewrite history. If queries get slow, add a nightly `metric_daily` rollup table; avoid premature caching.

## 7. API (REST, `/api/v1`)

The authoritative description is `api/openapi.yaml`; a test fails if it and the router disagree. Summary:

```
POST   /auth/login | /auth/logout          GET /me
GET/POST /users, /teams, /teams/{id}/members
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
-- later phases
POST   /boards/{id}/rank                   {ticket_id, before/after}
GET/POST /boards/{id}/sprints              POST /sprints/{id}/start | /complete
GET    /metrics/velocity|burndown|cycle-time|lead-time|cfd|time-in-status|throughput
POST   /integrations/github/webhook
```

Permissions: reading is open to every signed-in user. Contributors write tickets, comments, checklists, and transitions; maintainers also delete tickets and configure the workflow, boards, components, and templates; project admins also manage membership. Saved filters are personal preferences, so anyone may keep their own; sharing one with the project needs contributor.

Conventions: JSON, cursor pagination, RFC 7807 problem responses, optimistic concurrency via `updated_at`/ETag on ticket PATCH.

## 8. Integrations

- **GitHub**: GitHub App or webhook with HMAC verification. Parse ticket keys (`[A-Z]+-\d+`) from branch names, PR titles, and commit messages; store in `ticket_external_links`. Configurable rules map PR events to transitions.
- **Slack**: out of MVP. A later Slack app would create tickets and post ticket updates, reusing the ticket event stream. Delivery would use to a channel on selected events, delivered by the job queue with retry and backoff.
- **Generic webhooks**: signed outbound POSTs on ticket events.

## 9. Security

- RBAC: reads are open to all authenticated users; every mutation requires the matching project role (contributor < maintainer < project_admin) or org admin. The rules live in one place (`auth.Allowed`) and every mutating handler calls `Server.authorize` before touching data; integration tests assert the denial for each role on each mutating route. (A separate service layer was not introduced in Phase 1; revisit if non-HTTP entry points such as the intake API or webhooks need the same checks.)
- Sessions: random 256-bit token in an HttpOnly, SameSite=Lax cookie (`Secure` via `GSD_COOKIE_SECURE`); only the SHA-256 of the token is stored; 7-day expiry. CSRF: SameSite=Lax plus rejection of state-changing requests whose `Origin` names another host. Passwords: argon2id (19 MiB, 2 iterations). Login errors are identical for unknown email and wrong password, with equalized timing. The Origin check compares against the request `Host`, so a reverse proxy must pass the original `Host` header through. Login rate limiting is planned for Phase 6.
- Secrets (integration tokens) encrypted at rest with an app key from env.
- All SQL parameterized (including dynamic filters, which only vary the `WHERE` structure, never splice values); markdown, when rendered, is sanitized.

## 10. Deployment

Docker image (distroless) + `docker-compose.yml` with Postgres. Config via env vars. Migrations run on startup (flag-controlled). Backups are the operator's responsibility (documented).

## 11. Testing strategy

- Unit tests for workflow rules and metric calculations (table-driven, with fixture event streams).
- Integration tests with a real Postgres (testcontainers).
- API contract tests from OpenAPI; a few end-to-end UI tests (Playwright) for drag/drop and sprint flow.
