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
| D25 | Planning poker | Real-time voting (WebSocket) when built, post-MVP (FR-63) |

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
| P7 | Sessions last 7 days, are not renewed, and there is no password change/reset or user disable yet. | FR-1 |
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

## Open

None. All questions are resolved; the next step is review and commit.
