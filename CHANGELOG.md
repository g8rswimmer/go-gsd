# Changelog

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
