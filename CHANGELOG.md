# Changelog

## v0.3.0: sidebar navigation and pinned headers

Two web UI changes; no API, database, or configuration changes.

### What changed

- **A sidebar replaces the stacked navigation.** Projects, All-project reports and People (admins) are under Workspace. Inside a project, a project switcher, Board, Backlog, Grooming, Retros, All tickets, Project reports and Settings are under Project, so the project tab strip, the settings side menu and the reports tab strip are gone. Project reports and Settings open in place. The sidebar collapses to an icon rail (remembered per browser) and is a drawer on narrow screens. The two "Reports" links are now named **All-project reports** and **Project reports**. Routes are unchanged.
- **Headers stay in view.** The top bar, page titles with their breadcrumbs, and each page's toolbar (ticket filters, report filters, retro tabs, the grooming session header) are pinned while the page scrolls.
- **Content scrolls on its own.** Tables scroll in their own box with a pinned header row, board columns scroll with a pinned column title, the grooming queue scrolls inside the page (which no longer scrolls), and each retro tab scrolls under its pinned header.
- **Retro page.** The "The sprint" overview card is removed (its figures are on the Sprint data tab) and the sprint goal is shown on the header line instead.
- **All-project reports** now has the same side padding as other pages.

### Known limitations

- On a short window the pinned area takes a large share of the screen; the filter bars are the tallest part.
- A long table inside a retro tab can have its own scroll box inside the tab's scroll area.

## Unreleased: Phase 8, sprint retrospective

Look back on a sprint together (FR-69 to FR-77). Design and milestones: [docs/07-retro-plan.md](docs/07-retro-plan.md); the end-to-end script is [docs/demos/phase-8.md](docs/demos/phase-8.md).

### What it does

- **A retro for any sprint that has begun.** A **Retros** tab on every project; a maintainer starts one per sprint and facilitates it. It moves from collecting to discussing to closed, and everyone signed in can read it.
- **The sprint's numbers.** Committed, added, removed, completed and not completed tickets (with how many sprints each has been carried), say/do ratio, carry-over, scope change, burndown and burnup, time in each lane and cycle time for the sprint's own tickets, workload, work mix, and a trend over the last six sprints, each with its definition. They are live while the sprint runs and frozen when the retro closes.
- **Keep doing, stop doing, start doing.** Cards are hidden from everyone but their author until the facilitator reveals them (the server enforces it, not the page); then they are merged, voted on with a budget of dots, and can be marked as a repeat of an earlier card. An anonymous team health pulse (1 to 5) shows only as an average, and only once 3 people have answered.
- **Actions are tickets.** The facilitator turns a card into an action with an owner, a due date (the project's "due in N days" by default) and, if wanted, a place in the next sprint. It is an ordinary ticket labelled `retro`, so it shows on the board, is reminded when due and escalated when overdue. The next retro opens with a review of the last one's actions and anything still open from earlier ones.
- **Close.** Closing freezes the numbers and makes the retro read-only. There is no reopen.
- **Live.** Cards, dots, the pulse, the reveal, actions, and the close appear on everyone's page without a reload, with who is here, over the same live hub grooming uses; the page polls if the stream drops.
- **Trends.** The Retros tab reads a project's retros together: whether the actions got done (on time, late, open, overdue), the team's pulse over time, say/do and carry-over, and the topics that keep coming back. It is all aggregate; nothing names who wrote or scored what.
- **Roles.** Maintainers and up facilitate; contributors write, vote, and give a pulse; everyone signed in can watch. Project settings (the action due-in days, dots per person, the pulse) are in **Settings, Retros**.

### Also in this phase

- **Demo data.** A **Platform Ops** project has three closed sprints with closed retros, their actions, pulses, and recurring topics, and a running fourth sprint ready for a retro. Mobile App has none, so the demos start the first.
- **Checks.** `make demo-retro`, `demo-retro-data`, `demo-retro-cards`, `demo-retro-actions`, and `demo-retro-live` (the API walkthroughs), `make demo-retro-ui` (the web flow in real Chrome as two people, with no reloads), new smoke checks, and the accessibility audit over every retro step. `gsd bench-live --target retro` measures the live stream.
- **Operations.** The [operator guide](docs/operator-guide.md#live-updates-grooming-sessions) covers the shared stream limits; the [API guide](docs/api-guide.md#retrospectives) covers the routes.

### Upgrading

Migrations `00014_retro`, `00015_retro_cards`, and `00016_retro_actions` only add tables and reverse cleanly. Live updates need the same proxy settings as grooming.

### Known limitations

- Live updates are held in the server's memory, so they work for one instance.
- The pulse is stored with the person (so each can change their own score) and never returned per person; this hides individuals from the screens and the API, not from someone reading the database.
- Retros are readable by everyone signed in, so what people write in a card is broadly visible.
- Only people with an explicit project role appear as owners when making an action.
- Say/do and carry-over in the trends are blank for a retro that has not closed yet.
- There is no export (to Confluence or Slack) or print view in this phase.

## Unreleased: Phase 7, ticket grooming

Planning poker for estimating tickets together (FR-63). Design and milestones: [docs/06-grooming-plan.md](docs/06-grooming-plan.md); the end-to-end script is [docs/demos/phase-7.md](docs/demos/phase-7.md).

### What it does

- **Grooming sessions.** A maintainer creates a session for a project, queues its tickets (from the backlog or a sprint, reordered or removed as the session goes), and starts it. Everyone can see the ticket under discussion: title, type, description, and current points, with a link to the full ticket.
- **Planning poker.** Contributors vote with the deck `?`, 1, 2, 3, 5, 8, 13 and can change their card until the reveal. Nobody sees anyone else's card before the facilitator reveals; the server enforces this, not the page. The reveal shows each card, the average, median, low, high, spread, the count of `?` votes, and a suggested card (the consensus, or the average rounded to the nearest card). A re-vote starts a new round and keeps the earlier ones.
- **Points on the ticket.** The facilitator accepts a card and the points are written to the ticket in the same transaction, as an ordinary points edit: its history, sprint scope-change tracking, and webhooks all apply. Tickets can be skipped and reopened; an accepted ticket can be re-estimated.
- **Live.** Each session has a Server-Sent Events stream, so joins, votes, the reveal, and accepted points appear on every page at once, along with who is watching. The page falls back to polling if the stream drops.
- **Screens and API.** A **Grooming** tab on every project; everything is in the REST API ([api/openapi.yaml](api/openapi.yaml), [API guide](docs/api-guide.md#grooming-sessions-and-live-updates)).
- **Roles.** Maintainers and up run a session; contributors vote; everyone signed in can watch.

### Also in this phase

- **Demo data.** Mobile App has a closed grooming session with history (a second round, a skipped ticket) and a planned one ready to run. Grooming leaves the estimates the earlier demos describe unchanged.
- **Checks.** `make demo-grooming` (the API walkthrough), `make demo-grooming-ui` (the web flow in real Chrome as two people at once), new smoke checks, and the accessibility audit covers the new pages. `make demo-bench-live` (`gsd bench-live`) measures how fast changes reach people's streams.
- **Operations.** The [operator guide](docs/operator-guide.md#live-updates-grooming-sessions) covers proxies, timeouts, limits, shutdown, and the single-instance constraint.

### Upgrading

Migration `00013_grooming` only adds tables (sessions, their queue, votes) and reverses cleanly. Live updates need a reverse proxy that does not buffer `text/event-stream`, and a single server instance.

### Known limitations

- Live updates are held in the server's memory, so they work for one instance; several would need a shared channel such as Postgres LISTEN/NOTIFY.
- Accepting points overwrites the ticket's estimate without checking whether someone edited the ticket since it was queued; the latest decision wins.
- Reordering the queue uses buttons, not drag and drop; the ticket picker searches by text only.
- Grooming does not yet send its own webhook events or notifications; the accepted points do reach webhooks as the ticket's usual `ticket.updated`.
- The front end has no unit-test framework; the scripted browser flow and the accessibility audit are its checks.

## v0.1.0

The first release: the MVP described in [docs/01-requirements.md](docs/01-requirements.md).

### What it does

- **Accounts and access.** Local sign-in; organization admins and members; per-project roles (contributor, maintainer, project admin); everyone can view every project. Admins add, edit, disable, and reset people and manage teams; everyone changes their own name and password.
- **Tickets.** Epics, stories, tasks, bugs, and sub-tasks with comments, labels, points, due dates, checklists, templates, components, saved filters, and a full history of every change.
- **Kanban.** Boards with columns mapped to configurable workflow statuses, WIP limits that warn, and workflow rules that decide which moves are allowed.
- **Scrum.** A ranked backlog, sprints (plan, start, complete with a choice for unfinished work), scope-change tracking while a sprint runs, epics with progress.
- **Metrics.** Cycle time, lead time, throughput, velocity, burndown, burnup, the sprint report, cumulative flow with a time-in-status bottleneck view, a control chart, created versus resolved, average age, workload, completion rate, and deferrals.
- **Integrations.** A GitHub webhook that links branches, pull requests, and commits to tickets and can move them as pull requests open and merge; signed outbound webhooks with retries; in-app notifications; reminders and escalation for overdue work; an intake API with de-duplication.
- **Web UI and REST API.** Everything in the UI is in the API, documented in [api/openapi.yaml](api/openapi.yaml) and the [API guide](docs/api-guide.md).

### New in this release (Phase 6)

- **Security.** Every route is classified by who may call it and tested in both directions. Rate limits on failed sign-ins, rejected intake tokens and webhook signatures, intake volume, and per-person API use. A Content-Security-Policy, framing and sniffing protections, and HSTS over HTTPS. Server timeouts. `X-Request-Id` on every answer. Dependencies scanned: no known vulnerabilities in the Go modules or the web packages. The Go toolchain is now 1.26.11 for its standard-library fixes.
- **Operations.** `/metrics` in Prometheus format (behind a token), a container health check (`gsd healthcheck`), a production Compose file with HTTPS, and the [install guide](docs/install-guide.md) and [operator guide](docs/operator-guide.md).
- **Performance.** A 50,000-ticket load seed (`gsd seed-load`) and benchmark (`gsd bench`), both in the binary. At 50,000 tickets and 30 simulated people, board interactions' 95th percentile is 86 ms against a 200 ms target on 8 CPUs (147 ms with 10 people on about 2 CPUs; 30 people want 4 or more). Found and fixed along the way: the board built a card for every ticket in a column before cutting it to 100; sprint counts read every ticket in every sprint; two partial indexes and one covering index were missing; only a few reports now run at a time and they are reused for up to 30 seconds unless something changed.
- **Accessibility.** An automated audit of every page in both themes at desktop and phone width (`make a11y`), with no violations. Fixed: avatar contrast, a link nested inside a draggable card's button role, dimmed notification text below AA contrast, scrolling tables a keyboard could not reach, visible labels that did not match their accessible names. Added a "Skip to content" link.
- **Dependencies.** React Router 7 and Vite 7 replace versions with known advisories.

### Upgrading from a demo build

Migrations `00011_people` and `00012_performance` apply at start. Both only add (a column and indexes). The Go toolchain and the web build need Node 22.12 or later.

### Known limitations

See [docs/demos/release.md](docs/demos/release.md#known-limitations-in-v010).
