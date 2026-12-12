# 04 - Decisions and Open Questions

## Decided

| # | Decision | Choice |
|---|----------|--------|
| D1 | Interface | Web UI + REST API |
| D2 | Deployment | Self-hosted, single tenant |
| D3 | Database | PostgreSQL |
| D4 | MVP scope | Auth/teams, Scrum, Kanban, GitHub integration (Slack moved out) |
| D5 | Architecture | Modular monolith in Go |
| D6 | Frontend | React + TypeScript |
| D7 | `org_id` | Included on all top-level tables from day one |
| D8 | Git provider | GitHub only for MVP |
| D9 | Slack | Out of MVP; later a Slack app to create tickets and post updates (FR-38, P2) |
| D10 | Meta GSD | Reference only; Privacy Waves practices folded in as FR-42..51 |
| D11 | Cut order if schedule grows | FR-47 (auto-close) and FR-42 (intake API) first |
| D12 | Due dates | P0 (FR-44) |
| D13 | WIP limits | Soft warning only (FR-18) |
| D14 | Estimation | Story points only; planning poker explored post-MVP (FR-63) |
| D15 | Workflows | One workflow per project (FR-14) |
| D16 | Sprint scope changes | Allowed mid-sprint, with an indicator and recorded events (FR-64) |
| D17 | Permissions | All users can view all projects; mutations need a per-project role (FR-65) |
| D18 | Filters | Form-based for MVP; query language post-MVP (FR-60) |
| D19 | Versions/releases | Post-MVP (FR-62) |
| D20 | Scale target | 50k tickets, tens of concurrent users; no extra scaling complexity |
| D21 | License | MIT (already in repo) |
| D22 | Project roles | `contributor`, `maintainer`, `project_admin` confirmed (FR-65) |
| D23 | Ticket edit rights | A contributor can edit and transition any ticket in the project, not only their own |
| D24 | Private projects | Not needed; users not invited to a project can only view it |
| D25 | Planning poker | Real-time voting over SSE (not WebSocket); maintainer+ facilitates, contributors vote; facilitator picks the final points (FR-63, Phase 7) |

## Phase 1 implementation decisions (please review)

These were not specified in the requirements; Phase 1 picked a default so work could proceed. Reverse any you disagree with.

| # | Decision | Where |
|---|----------|-------|
| P1 | Only org admins create users and teams. Any org member can create a project and becomes its project admin. | FR-2, FR-3, FR-5 |
| P2 | Org roles are `admin` and `member`; there is no separate `viewer` org role (viewing is implicit, per D17/D24). | FR-2 |
| P3 | Any user can be an assignee, including users with no project role. | FR-6 |
| P4 | Deleting a ticket is allowed for maintainers and up, and hard-deletes its comments and history. | FR-6, FR-65 |
| P5 | Phase 1 allows any-to-any status transitions; configurable transitions arrive in Phase 2. | FR-14 |
| P6 | Sub-task needs a parent that is not an epic or sub-task; epics have no parent; parents must be in the same project. | FR-6 |
| P7 | Sessions last 7 days and are not renewed. *(Password change, reset, and account disabling arrived in Phase 5b: P60-P67.)* | FR-1 |
| P8 | Descriptions and comments are plain text in Phase 1 (no markdown rendering yet). | FR-6 |
| P9 | The first admin on a real install is created from `GSD_ADMIN_EMAIL` / `GSD_ADMIN_PASSWORD`; the demo seed creates its own accounts. | FR-1 |
| P10 | Hand-written SQL with pgx instead of `sqlc` (architecture updated). | NFR |

## Phase 2 implementation decisions (please review)

Defaults chosen where the requirements were silent. Reverse any you disagree with.

| # | Decision | Where |
|---|----------|-------|
| P11 | New projects start with every stage reachable from every other (flexible); upgraded Phase 1 projects keep that behavior. Maintainers tighten it. | FR-14, FR-52 |
| P12 | A ticket's **team** is derived from its component's owning team rather than copied or separately assigned. People remain the only assignees. | FR-43 |
| P13 | Configuring the workflow, boards, components, and templates needs **maintainer** (new permission); sharing a saved filter needs contributor; personal saved filters are open to anyone, including viewers. | FR-65, FR-60 |
| P14 | The default board has one column per stage except the first stage, which is the backlog (kept off the board). | FR-61 |
| P15 | A board column returns at most 100 cards; done-category columns show only the last 14 days of resolved work. WIP counts ignore filters and the window. | FR-17, FR-18 |
| P16 | Board cards are ordered by priority, then recency (no manual ranking until Phase 3). | FR-17 |
| P17 | A workflow keeps at least one done stage; stage names are unique ignoring case; a stage can be deleted only when empty. | FR-14 |
| P18 | Templates are copied onto new tickets (never linked). One template per type per project. | FR-48 |
| P19 | Ticking a checklist step does not change the ticket's `updated_at`, so it never invalidates someone's open edit. | FR-48 |
| P20 | Due dates are calendar dates (no time or zone); "overdue" is evaluated against the viewer's local date for filters. | FR-44 |
| P21 | The project home is the **Board**; the Phase 1 ticket table is now "All tickets". | UI |
| P22 | `Settings` now has sections: Access, Workflow, Board, Components, Templates. | UI |
| P23 | A ticket opened from the board, backlog, or list shows in a modal whose state lives in the URL (`?ticket=KEY`), so it can be linked to and Back closes it. Closing while editing asks first. "Open as a page" leads to `/t/KEY`. | UI |
| P24 | Settings is its own page (`/p/KEY/settings/...`) outside the project's Board/Backlog/All tickets tabs, with a "Back to project" menu instead of tabs and no New ticket button. | UI |

## Phase 3 implementation decisions (please review)

Defaults chosen where the requirements were silent. Reverse any you disagree with.

| # | Decision | Where |
|---|----------|-------|
| P25 | Sprints belong to a **project**, not a board. A project has one backlog and at most one active sprint. A scrum board shows the active sprint; the Backlog tab is the planning view. | FR-22, FR-26 |
| P26 | Contributors rank tickets and move them between the backlog and sprints, including into or out of a running sprint (flagged, not blocked). Maintainers and up create, edit, delete, start, and complete sprints. | FR-65, FR-54 |
| P27 | Ranking is project-wide, with gapped integers and an automatic renumber when a gap runs out. New tickets go to the bottom. Ranking and moving never change a ticket's ETag. | FR-21 |
| P28 | A scrum project has **no Backlog stage**: its workflow starts at To Do and its board shows every stage, so sprint work always appears on the board. Kanban projects are unchanged. | FR-26 |
| P29 | Completing a sprint: finished tickets stay with it as history; unfinished ones go to the backlog, a planned sprint, or a new sprint. "Sub-tasks must be done first" is read as: a finished ticket with unfinished sub-tasks blocks completion. | FR-54 |
| P30 | A scope change is any difference from the start-of-sprint snapshot (added, removed, re-estimated). Restoring the estimate or re-adding a removed ticket clears the flag. Re-estimating a late-added ticket is part of its addition, not a second change. | FR-64 |
| P31 | Epics are left out of the planning backlog and managed from an epic panel that shows progress (done, points left, unestimated) and filters the work. The full Epic Report page is Phase 4. | FR-56 |
| P32 | A sprint can start with no tickets; it needs an end date; the start date defaults to today; it may overrun its end date (the UI says "N days over"). | FR-22 |
| P33 | New scrum projects are chosen on the Projects page ("Way of working"); a scrum board can also be added to any project from Settings, Board. | FR-26 |

## Phase 4 implementation decisions (please review)

Defaults chosen where the requirements were silent. Reverse any you disagree with.

| # | Decision | Where |
|---|----------|-------|
| P34 | Reports are computed on demand by replaying ticket history in Go, not by SQL window queries or a rollup table. Fine at MVP scale; the rollup is the planned next step. | NFR, architecture 6 |
| P35 | Days are UTC calendar days in every report, and the page says so. A per-org or per-project time zone is not built. | FR-35 |
| P36 | Weekly buckets are seven-day runs ending on the range's end date, not Monday to Sunday, so a range always gives the same buckets. | FR-33 |
| P37 | Cycle time starts at a ticket's **first** entry into a cycle-time status and ends at its latest resolution. Tickets resolved without ever entering one are left out and counted, not treated as zero. With no statuses configured, every in-progress-category status counts. | FR-29, FR-55 |
| P38 | The cycle-time setting belongs to a board (maintainer). The reports use the project's oldest board unless a board is named; across projects, each project's own oldest board. | FR-55 |
| P39 | The bottleneck is the in-progress status with the longest average time per visit among those entered at least three times. To Do and Done are never bottlenecks. | FR-32 |
| P40 | The control chart's rolling average is centred, with a population standard-deviation band over the same window; the window is 20% of the points, odd, at least 5, never more than the points there are. | FR-34, FR-59 |
| P41 | "Team" in filters and the completion report means the team that owns the ticket's component. Tickets with no owned component are "No team". | FR-35, FR-49 |
| P42 | Epics are never counted in flow reports. Sub-tasks are counted as tickets. | FR-29 to 35 |
| P43 | A deferral is a due date moved later, or unfinished work leaving a *running* sprint (including carry-over at completion). Setting, clearing, or advancing a due date, and rearranging planned sprints, are not. Existing history is not backfilled. | FR-50 |
| P44 | Completion rate is on time / (on time + late + overdue): work not yet due is not counted against a team. | FR-49 |
| P45 | Average age and workload are snapshots of now; the date range does not apply to them. | FR-58 |
| P46 | Velocity is per project (a sprint belongs to one) and, without an explicit range, shows the latest twelve closed sprints. | FR-27 |

## Phase 5 implementation decisions (please review)

Defaults chosen where the requirements were silent. Reverse any you disagree with.

| # | Decision | Where |
|---|----------|-------|
| P47 | Background work runs in the server process, from a Postgres queue (`SKIP LOCKED`), as the architecture said. Several servers can share it. `GSD_DISABLE_WORKER` turns it off for an instance. | NFR, arch. 8 |
| P48 | Outbound webhooks are driven by a tailer over `ticket_events` (a stored cursor), not hooks in each write path, and an endpoint only sees events after it was created. | FR-39 |
| P49 | The GitHub webhook secret comes from the environment (`GSD_GITHUB_WEBHOOK_SECRET`) and is never stored. Outbound-webhook secrets are generated by the server, shown once, and encrypted under `GSD_SECRET_KEY`. There is one GitHub secret for the install, not one per repository. | FR-36 |
| P50 | Pull-request rules are **off until a maintainer sets them**: a project with none only records links. Rules only move a ticket forward (never back from QA), and respect the workflow's transitions; a refused move still records the link. | FR-37 |
| P51 | A draft pull request is not "opened" for rules; marking it ready is. A pull request's state is read from the payload, not the action name. | FR-37 |
| P52 | FR-47 is two options on the GitHub rules: *wait for every linked pull request* before the merge move, and *reopen* a ticket the integration finished when a new PR opens. A ticket a person finished is never reopened. | FR-47 |
| P53 | The system acts as accounts named "GitHub" and "Intake API". They have no usable password, are hidden from people pickers, and are never notified. | FR-36, FR-42 |
| P54 | Outbound webhooks cannot reach private, loopback, or link-local addresses unless the operator sets `GSD_WEBHOOK_ALLOW_PRIVATE`. A delivery is retried 6 times with growing waits, then failed; a failed one can be sent again from the log. | FR-39 |
| P55 | A mention is `@name`, the part of an email before the `@`, and only reaches someone if exactly one person has that name. A comment notifies the ticket's assignee and reporter unless already notified by a mention. Nobody is notified of their own actions. | FR-40 |
| P56 | Reminders are digests: one per person per day, due today or tomorrow and newly overdue, each ticket once per due date. Tickets overdue 3+ days are escalated once to the project's maintainers and admins (org admins if none), never to the assignee, one digest a day. Overflow waits for tomorrow. | FR-46 |
| P57 | A dedupe key matches **open** tickets only, per project; once resolved, a repeat opens a new ticket. `group` counts the repeat and comments; `skip` (default) returns the existing ticket. Intake tokens are per project with contributor rights, hashed at rest. | FR-42 |
| P58 | Listing webhook endpoints and intake tokens needs the project-admin role, unlike most reads, because URLs can carry credentials. | FR-39 |
| P59 | The seeded demo starts each person with an empty inbox plus a few deliberate notifications, and includes a public demo intake token. Both are demo-only. | demo |

## Phase 5b implementation decisions (please review)

| # | Decision | Where |
|---|----------|-------|
| P60 | Accounts are **disabled, never deleted**: history names people, so a deleted account would leave holes. A disabled account cannot sign in, loses its sessions, cannot be newly added to a project, is hidden from pickers, and is skipped for notifications and reminders. Its project roles, team membership, and assigned tickets stay, so work it held remains visible and re-enabling restores everything. The API does not yet refuse assigning a ticket to a disabled account; the pickers just do not offer one. | FR-66 |
| P61 | An admin sets a person's starting password and passes it on out of band. There are no email invitations or reset links (email is post-MVP, FR-41), and no forced change at first sign-in. | FR-66 |
| P62 | A password reset, a disable, and a person changing their own password all end sessions. A self-change and an admin resetting their own password keep the session in use. | FR-66, FR-67 |
| P63 | The last active admin cannot be demoted or disabled, and nobody can disable themself. An admin can demote themself when another active admin exists. A disabled admin does not count. | FR-66 |
| P64 | `gsd passwd` is the recovery path when no admin can sign in: it sets the password, ends sessions, and re-enables the account. It reads the email and password from the environment, not arguments. | FR-68 |
| P65 | An admin can change a person's email. Mentions are the part before the `@` (P55), so a changed email changes the person's `@name`. Anyone can change only their own display name. | FR-66, FR-67 |
| P66 | Users and teams cannot be deleted, and teams cannot be renamed, yet. A disabled person stays on their teams. | FR-3, FR-66 |
| P67 | Admin account actions are logged by the server, not recorded in an in-app audit trail. | FR-66 |

## Phase 6 implementation decisions (please review)

| # | Decision | Where |
|---|----------|-------|
| P68 | Sign-in is limited on **failures only**: 10 per account and 40 per client address per 15 minutes, and a good sign-in clears the account's count, so someone who types their password right is never slowed. The price: someone can deliberately lock a colleague's account for up to 15 minutes. Unknown emails are counted like real ones so the limit reveals nothing. Counters are in memory, per instance. | NFR-4 |
| P69 | Other limits: 20 rejected intake tokens or bad GitHub signatures per address per minute; intake bursts of 30 then 2 a second per token; 1200 API requests a minute per signed-in person (`GSD_RATE_LIMIT_API_PER_MINUTE`). All can be turned off with `GSD_RATE_LIMIT=false`. | NFR-4 |
| P70 | The client address is the connection's. `GSD_TRUST_PROXY=true` takes it from the **last** `X-Forwarded-For` entry, which is right for exactly one trusted proxy and wrong for any other setup, so it is off by default. | NFR-4 |
| P71 | The Content-Security-Policy allows inline **styles** (the charts size themselves with style attributes) but no inline or eval scripts, no framing, and no other origins. | NFR-4 |
| P72 | `/metrics` is off unless `GSD_METRICS_TOKEN` is set (16+ characters) and then needs it as a bearer token. The Prometheus text is hand-written rather than using a client library. Labels are route patterns, so cardinality is bounded. | NFR-8 |
| P73 | Reports are limited to a quarter of the CPUs computed at a time (one to four), share one computation across identical requests, and are reused for up to 30 seconds (`GSD_REPORT_CACHE`) unless a change succeeded through the same server. Another instance's changes can go unseen for up to the time limit. A rollup table, not a bigger cache, is the answer if an installation outgrows this. | NFR-1 |
| P74 | The performance check is a synthetic but deterministic project (`LOAD`, 50,000 tickets) driven by 30 simulated people with a mix that is heavier on reports than a real team. "Board interactions" are the two board views, the planning view, moving a card, and re-ranking. The 200 ms target at 30 people needs 4 or more CPUs (measured on 8; about 2 CPUs gives 147 ms at 10 people and 1.3 s at 30). CI and the release gate run 10 people at a coarse 2 s limit, which catches a real regression, because a GitHub runner has about 2 slow shared CPUs (10 people measured about 660 ms there); the 30-person figure is the reference run, repeated on suitable hardware. | NFR-1 |
| P75 | Accessibility is judged by an automated axe-core audit of every page (both themes, desktop and phone width) plus keyboard checks. A screen-reader pass is not done and is listed as a limit. | NFR-6 |
| P76 | The Go version in `go.mod` is pinned to a patch release that carries the standard-library fixes (1.26.11), and the web build moved to React Router 7 and Vite 7 to clear advisories. The scans run in CI. | NFR-4 |
| P77 | The database pool holds at least 10 connections, or two per CPU, unless the URL sets `pool_max_conns`: pgx's own default (the CPU count, at least 4) is thin for a team on a small host. | NFR-1 |
| P78 | Schema changes in Phase 6 only add (a column, indexes), so upgrading from a demo build needs no data migration, and there is still no automated downgrade: restore the backup. | operability |

## Phase 7 implementation decisions (please review)

| # | Decision | Where |
|---|----------|-------|
| P79 | Live updates use Server-Sent Events, not WebSocket (D25). The stream carries no data, only "changed"; the client then re-reads the session, so what each person may see is decided in one place and a vote can never leak through the stream. | FR-63 |
| P80 | Maintainers and up run a session (create, queue, open, reveal, accept); contributors vote; everyone signed in can watch. The facilitator is the person who creates it. | FR-63, FR-65 |
| P81 | The deck is `?`, 1, 2, 3, 5, 8, 13. `?` is counted but excluded from the average, median, low, high, and spread. The suggested card is the consensus, else the average rounded to the nearest card (a tie goes to the larger). The facilitator may accept any card. | FR-63 |
| P82 | Accepting writes the points through the ordinary ticket update in the same transaction, so history, scope-change tracking, and webhooks apply. It does not check whether the ticket was edited since it was queued: the latest decision wins. | FR-63, FR-64 |
| P83 | A re-vote starts a new round and keeps the earlier rounds' votes. Opening another ticket puts the open one back in the queue with its votes. An accepted or skipped ticket can be opened again for a new round. | FR-63 |
| P84 | A stream waits 100 ms after a change before telling its viewer, and the page re-reads at most every 250 ms, so a room voting at once is one or two reads per person, not one per vote. Measured with 30 people voting together: reads fell from 13,380 to 1,259 and vote p95 from 690 ms to 69 ms. One person may hold 10 streams. | NFR-1 |
| P85 | Live updates are held in the server's memory (a single instance). "Who is here" means people with a stream open. Several instances would need a shared channel such as Postgres LISTEN/NOTIFY. | operability |
| P86 | The demo's grooming data accepts the points the tickets already carry, so the backlog and sprint totals the earlier demos describe do not change. | demo |

## Phase 8 implementation decisions (please review)

| # | Decision | Where |
|---|----------|-------|
| P87 | A retro is a live session plus asynchronous cards: people can add cards before and during the meeting, a facilitator runs it, and the page updates live (the Phase 7 pattern). | FR-69, FR-71, FR-77 |
| P88 | Cards are hidden from everyone but their author until the facilitator reveals them, then shown with their authors; each person spends a budget of dots (default 3, per project, any split). | FR-71 |
| P89 | **Action items are real tickets** (type `task`, label `retro`), linked to the retro and a card, so they show on the board and backlog, can be pulled into the next sprint, and reuse reminders and overdue escalation. An action needs an assignee; only the facilitator creates actions; a soft warning appears beyond three per retro. | FR-72 |
| P90 | The action SLA is a per-project setting: actions are due in N days (default 14, 1 to 90), pre-filled and editable for each action. | FR-72 |
| P91 | A retro can be started for any sprint that has begun. Its numbers are live while the sprint runs and frozen into the retro when it closes, so they stay as the team saw them if tickets change or are deleted. | FR-69, FR-70 |
| P92 | Time in lane and cycle time cover only the sprint's own tickets, over the sprint's window. | FR-70 |
| P93 | Everyone signed in can read retros; contributors write cards, vote, and give a pulse; maintainers and up facilitate (`PermRetroManage`). | FR-65, FR-69 |
| P94 | The pulse is stored with the person (so each can change their score) but never returned or shown per person, and the aggregate appears only with three or more answers. This hides individuals from the screens and API, not from someone reading the database. | FR-75 |
| P95 | One retro per sprint; a retro that has action items cannot be deleted; a closed retro is read-only with no reopen; the columns are fixed to keep, stop, and start, as a constrained value so other formats can be added later. | FR-69, FR-71 |
| P96 | Each milestone adds its own migration (`00014_retro` for the retro and settings, later ones for cards, votes, pulse, and actions) rather than one migration for the phase, so each pull request stands alone and reverses cleanly. | operability |
| P97 | The retro trends are computed on request from the project's retros (the most recent 12), not stored: follow-through is each action ticket as it stands today; the pulse is an average shown only with 3 or more answers; say/do and carry-over come from the data frozen at close. Nothing in the answer names a person. | FR-73, FR-75 |
| P98 | A recurring theme is a chain of cards, each marked as a repeat of an earlier one, that reaches two or more retros; the theme is worded as its latest card and counts only revealed cards. Whether two cards are "the same topic" is the team's call, not text matching. | FR-76 |
| P99 | The retro demo history lives in its own project, Platform Ops (OPS), so the earlier demos' numbers (Mobile App has no retro, Payments' reports, Phase 5's reminder counts) do not move. | demo |

## Open

None. All questions are resolved; the next step is review and commit.
