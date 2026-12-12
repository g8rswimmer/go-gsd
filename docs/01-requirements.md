# 01 - Requirements

## 1. Vision

Give developer teams a fast, low-ceremony way to track work, see exactly where each ticket is in the flow, and find bottlenecks with data. Fewer fields and clicks than Jira; same core concepts.

## 2. Personas

| Persona | Needs |
|---------|-------|
| Developer | Create/update tickets quickly, see my work, move tickets across stages |
| Team lead / Scrum master | Plan sprints, set WIP limits, review velocity and flow metrics |
| Engineering manager | Cross-team visibility, bottleneck trends |
| Admin | Manage users, teams, projects, workflows |

## 3. Core concepts (Jira-aligned vocabulary)

- **Project**: container for tickets, with a key (e.g. `GSD`) used for ticket IDs (`GSD-42`).
- **Ticket** (Jira "issue"): types `Epic`, `Story`, `Task`, `Bug`, `Sub-task`.
- **Workflow**: ordered set of **statuses** with allowed **transitions**. Each status maps to a **status category**: `To Do`, `In Progress`, `Done` (as in Jira). Default statuses: Backlog, To Do, In Progress, Code Review, QA/Testing, Done.
- **Board**: a view of tickets by status. Type `scrum` (sprint-scoped) or `kanban` (continuous).
- **Sprint**: time-boxed iteration (scrum only).
- **Team**: group of users that owns boards/projects.

## 4. Functional requirements

Priority: **P0** = MVP must, **P1** = MVP should, **P2** = post-MVP.

### 4.1 Auth, users, teams
- FR-1 (P0) Local account login (email + password), session/JWT.
- FR-2 (P0) Org roles: `admin` and `member`. Every authenticated user can **view all projects** (read-only), including boards, backlogs, tickets, and metrics.
- FR-65 (P0) **Per-project permissions.** Mutating a project (create/edit/transition tickets, comment, rank, add to sprint) requires a project role: `contributor` (create and edit **any** ticket in the project, comment, transition, rank, add tickets to sprints), `maintainer` (adds sprint management, board and workflow configuration, WIP limits), `project_admin` (adds project membership and settings). Users without a project role are implicit viewers. Org `admin` has all rights everywhere.
- FR-3 (P0) Create/manage teams and membership. *The people and teams screens arrived in Phase 5b (see FR-66).*
- FR-66 (P0) **People administration.** An org admin can add a person, change their name, email, and org role, set a new password for them, and disable or re-enable the account, all in the UI. Disabling ends the person's sessions and blocks sign-in but keeps their history, project roles, and assignments. The last active admin cannot be demoted or disabled, and nobody can disable themself.
- FR-67 (P1) **Self-service account.** Anyone can change their own display name and password (the current password is required, and their other sessions end).
- FR-68 (P1) **Operator recovery.** `gsd passwd` resets any account's password, and re-enables it, from the server, for an install where every admin is locked out.
- FR-4 (P2) SSO (OIDC/SAML).

### 4.2 Projects and tickets
- FR-5 (P0) Create projects with a unique key.
- FR-6 (P0) CRUD tickets with: title, description (markdown), type, priority, assignee, reporter, labels, estimate (story points), status, parent (epic/sub-task), timestamps.
- FR-7 (P0) Auto-generated human-readable ID (`KEY-N`).
- FR-8 (P0) Comments on tickets.
- FR-9 (P0) Full **activity history** for every field change and status transition (required for metrics).
- FR-10 (P1) Ticket links (blocks / is blocked by / relates to).
- FR-11 (P1) Search and filter (status, assignee, type, label, text).
- FR-12 (P2) Attachments, custom fields, watchers.

### 4.3 Workflow and status visibility
- FR-13 (P0) Each ticket always shows its current stage (e.g. In Progress, Code Review).
- FR-14 (P0) One configurable workflow per project (no shared schemes in MVP): add/rename/reorder statuses, define allowed transitions.
- FR-15 (P0) Each status maps to a category (To Do / In Progress / Done) used by metrics.
- FR-16 (P1) Time-in-status shown on the ticket and board card.

### 4.4 Kanban
- FR-17 (P0) Board with columns mapped to one or more statuses; drag-and-drop to transition.
- FR-18 (P0) Per-column **WIP limits** with a visual **soft warning** when exceeded. Moves are never blocked in MVP (hard block is post-MVP).
- FR-19 (P1) Swimlanes (by assignee, epic, priority).
- FR-20 (P1) Quick filters.

### 4.5 Scrum
- FR-21 (P0) Backlog view with drag-to-rank.
- FR-22 (P0) Create sprints (name, goal, start/end); states `planned`, `active`, `closed`.
- FR-23 (P0) Move tickets between backlog and sprints; start and complete a sprint.
- FR-24 (P0) On sprint completion, unfinished tickets return to backlog or move to next sprint.
- FR-25 (P0) Story-point estimation. Story points only; no time estimates or t-shirt sizes.
- FR-26 (P1) Sprint board uses the same board component, scoped to the active sprint.

### 4.6 Metrics and reporting
- FR-27 (P0) **Velocity**: points completed per sprint, with trailing average.
- FR-28 (P0) **Sprint burndown**: remaining points per day.
- FR-29 (P0) **Cycle time**: first move into an In Progress category to Done.
- FR-30 (P0) **Lead time**: creation to Done.
- FR-31 (P0) **Cumulative flow diagram** (tickets per status over time) to expose bottlenecks.
- FR-32 (P1) **Time in status** distribution/average per status (bottleneck highlight).
- FR-33 (P1) **Throughput**: tickets completed per week.
- FR-34 (P1) Control chart (cycle time scatter with rolling average).
- FR-35 (P1) Filter metrics by team, project, date range, ticket type.

### 4.7 Integrations
- FR-36 (P1) Git provider (GitHub only for MVP): link branches/PRs/commits to tickets by key in name or message; show PR state on ticket.
- FR-37 (P1) PR events can drive transitions (PR opened -> Code Review, merged -> Done), configurable.
- FR-38 (P2) Slack integration, **out of MVP**. Future: a Slack app to create tickets and post updates to them (`/gsd create`), plus notifications.
- FR-39 (P1) Outbound webhooks (generic).

### 4.7a Jira-derived additions (see [05-research.md](05-research.md))
- FR-52 (P0) Global transitions: a status can be marked reachable from any status.
- FR-53 (P0) Reopening a done ticket clears `resolved_at`; time in reopened work is added to cycle time.
- FR-54 (P0) Completing a sprint requires the project `maintainer` role (FR-65); sub-tasks must be done first; incomplete tickets go to backlog, a future sprint, or a new sprint. Done = ticket in a done-category status. *Implemented as: a finished ticket that still has unfinished sub-tasks blocks completion (see 02-architecture.md, section 5).*
- FR-55 (P0) Cycle-time statuses are configurable per board (e.g. In Progress + Code Review).
- FR-56 (P0) Epic panel on backlog; filter by epic; Epic Report (progress, remaining and unestimated work).
- FR-57 (P1) Burnup chart and Sprint Report (completed vs pushed back, scope change).
- FR-58 (P1) Created vs Resolved, Average Age, Resolution Time, and User Workload reports.
- FR-59 (P1) Control chart with rolling average (window 20% of items, odd, min 5) and standard deviation band.
- FR-60 (P1) Saved **form-based** filters (status, assignee, type, label, epic, component, due). A JQL-like query language is post-MVP (P2).
- FR-61 (P1) Separate Kanban backlog view so unplanned items do not clutter the board.
- FR-62 (P2) Versions/releases with Release Burndown and Version Report. Confirmed post-MVP.
- FR-63 (P1) Planning poker for story-point estimation: grooming sessions with a ticket queue, preview, multi-user voting (`?`, 1, 2, 3, 5, 8, 13), reveal with stats, and write-back of the agreed points. Real-time via SSE. Planned in [06-grooming-plan.md](06-grooming-plan.md) (Phase 7).
- FR-64 (P0) **Sprint scope-change indicator.** Adding or removing a ticket (or changing its points) after a sprint starts is allowed, recorded as a `scope_changed` event, and flagged with an indicator on the ticket, the sprint board, and the sprint header (count and points added/removed). FR-57 reports on it.

### 4.7b Meta-inspired additions (see [05-research.md](05-research.md))
- FR-42 (P1, **cut first**) Ticket intake API: create tickets programmatically, with a dedupe key to group or skip duplicates.
- FR-43 (P1) Component/ownership catalog: components map to owning teams; tickets with a component auto-assign to the owning team. *Implemented as: a ticket's team is the owning team of its component, always current (see 02-architecture.md, section 5).*
- FR-44 (P0) Due dates on tickets; overdue indicator on cards and lists.
- FR-45 (P2) Milestones ("waves"): a batch of tickets sharing one deadline, with completion tracking.
- FR-46 (P1) Reminders and escalation for due and overdue tickets, throttled per user to avoid notification fatigue. *Implemented as: one digest per person per day (see 02-architecture.md, section 8).*
- FR-47 (P1, **cut first**) Auto-close rules: a linked event (PR merged) closes a ticket; reopen if the condition regresses. *Implemented as: two options on a project's pull-request rules, "wait for every linked pull request" and "reopen when a new one opens" (see 02-architecture.md, section 8).*
- FR-48 (P1) Ticket templates with checklists (guided steps) per ticket type.
- FR-49 (P1) Completion-rate report by team and project (completed vs due, deferrals).
- FR-50 (P1) Deferral tracking: changing a due date or moving a ticket out of a sprint/milestone records a deferral event.
- FR-51 (P2) Short feedback survey on closed tickets.

### 4.8 Notifications
- FR-40 (P1) In-app notifications for assignment, mention, comment.
- FR-41 (P2) Email notifications.

### 4.9 Sprint retrospective (Phase 8, see [07-retro-plan.md](07-retro-plan.md))
- FR-69 (P1) A **retro** for any sprint that has started (running or completed), one per sprint, facilitated by maintainers and up. It moves from collecting to discussing to closed; everyone signed in can read it.
- FR-70 (P1) **Sprint data** in the retro: the sprint's tickets (committed, added, removed, completed, not completed with how many sprints each has been carried) and the standard metrics (say/do ratio, carry-over rate, scope change, burndown and burnup, time in each lane and cycle time for the sprint's own tickets, workload, work mix, and a six-sprint trend), each with its definition, frozen when the retro closes.
- FR-71 (P1) **Keep doing, stop doing, start doing** cards, hidden from others until the facilitator reveals them; the facilitator merges similar cards; each person spends a budget of votes (dots).
- FR-72 (P1) **Action items are tickets** with an assignee and a due date, linked to the retro and optionally placed in the next sprint. A per-project setting pre-fills the due date (due in N days).
- FR-73 (P1) The retro opens with a **review of the previous retro's actions** and anything still open from earlier retros; follow-through (done, done late, open, overdue) is trended across the project's retros.
- FR-74 (P2) A **sprint goal check** (met, partly met, not met, with a note).
- FR-75 (P2) An anonymous **team health pulse** (1 to 5), shown only in aggregate.
- FR-76 (P2) **Recurring themes**: a card can be marked as a repeat of an earlier one, and the project's retro trends list each topic that came back with how many retros it appeared in.
- FR-77 (P1) **Live updates** for a retro, as for grooming sessions.

## 5. Non-functional requirements

- NFR-1 Board interactions under 200 ms p95 at 50k tickets and tens of concurrent users per install. Larger scale is explicitly not an MVP concern (no sharding, read replicas, or caching layers). *Measured at 86 ms with 30 simulated people on 8 CPUs, 147 ms with 10 on about 2 (operator guide, "Performance" and "Sizing"); reports are the slow part and are limited so they cannot slow the boards.*
- NFR-2 Single-binary Go server plus PostgreSQL; deployable by Docker Compose.
- NFR-3 All state changes recorded immutably (audit/history); metrics derivable by replay.
- NFR-4 Passwords hashed (argon2id/bcrypt); API protected by authN/authZ on every route. *Every route's required role is tested in both directions; sign-in, intake, and webhook endpoints are rate limited; the UI is served with a restrictive Content-Security-Policy (operator guide, "Security").*
- NFR-5 REST API versioned (`/api/v1`) and documented with OpenAPI.
- NFR-6 Accessible UI (keyboard drag alternative, WCAG AA contrast). *Audited on every page with axe-core, in both themes and at phone width, plus keyboard checks; a screen-reader pass is not done (operator guide, "Accessibility").*
- NFR-7 Automated tests: unit for domain logic and metrics, integration against real Postgres.
- NFR-8 Structured logging, health endpoint, basic Prometheus metrics. *`/healthz`, `/readyz`, and `/metrics` (behind a token); JSON logs carry a request id that is also returned in `X-Request-Id`.*

## 6. Out of scope for MVP

SSO, custom fields, attachments, email, roadmaps/timeline views, multi-tenant SaaS, mobile app, time tracking and time/t-shirt estimates, planning poker, versions/releases, JQL-like query language, hard WIP blocking, shared workflow schemes, Slack integration, non-GitHub Git providers, automation rules engine, plugin marketplace.

## 7. MVP success criteria

1. A team can run a full two-week sprint end to end and see velocity and burndown.
2. A Kanban team can run a board with WIP limits and see cycle time and CFD.
3. Every ticket's current stage and time-in-stage are visible without opening it.
4. A merged PR referencing `GSD-42` moves that ticket to Done.
