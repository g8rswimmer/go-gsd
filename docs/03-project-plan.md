# 03 - MVP Project Plan

Estimates assume 1-2 engineers and are rough; refine after Phase 0. Each phase ends in a demoable increment.

## Phase gate: demo artifact (required)

**A phase is not complete, and the next phase does not start, until its demo artifact exists and has been demoed.** Every phase (and therefore every milestone) produces a demo artifact that lets someone other than the author test and demo the increment without a dev environment.

Each demo artifact consists of:

1. **Tagged build:** a git tag per phase (`demo-phase-N`, with `v0.1.0` for the release) and a published container image of that tag. Pushing the tag runs `.github/workflows/release.yml`, which builds the demo stack from the tag, runs `make demo-smoke`, and only then publishes `ghcr.io/<repo>:<tag>` and a GitHub release. To publish an older tag, run the workflow manually with that tag as `ref`.
2. **One-command run:** `docker compose -f deploy/demo/compose.yml up` (or `make demo`) starts the app on that build with a clean database.
3. **Seed data:** a repeatable seed (`make demo-seed`) and a scripted API check (`make demo-smoke`, `scripts/demo-smoke.sh`) with a realistic org, users in each role, projects, tickets, and, from Phase 3 on, closed sprints with history so metrics have data to show. Seeds are cumulative: each phase extends the previous one.
4. **Demo script:** `docs/demos/phase-N.md` with the exact click-path or API calls, the expected result at each step, and the demo logins.
5. **Test checklist:** the same file lists acceptance checks mapped to the FR numbers delivered in the phase, so a reviewer can mark each pass or fail.
6. **Known limitations:** anything in the phase scope that is not working yet.

Gate steps: build tagged and image published, fresh `compose up` plus seed verified in CI, demo script run end to end by someone other than the author, checklist results recorded in the demo doc, and findings triaged (fix now or log) before the next phase begins.

## Phase 0 - Foundations (1 week)
- Repo scaffolding, Go module layout, CI (lint, vet, test), Docker Compose with Postgres
- Config, logging, migrations, health endpoint
- OpenAPI skeleton; frontend scaffold embedded via `go:embed`
- **Exit:** `docker compose up` serves an empty app; CI green
- **Demo artifact:** the demo compose file and Makefile targets (`demo`, `demo-seed`), the CI job that verifies a fresh `compose up`, and `docs/demos/phase-0.md` (health check, empty UI, migrations applied)

## Phase 1 - Identity and tickets (2 weeks)
- Users, login, sessions, org roles and per-project permissions with implicit read-only access (FR-1..3, FR-65)
- Teams, projects with keys (FR-5, FR-7)
- Ticket CRUD, comments, labels, `ticket_events` history (FR-6, 8, 9)
- Default workflow with statuses and categories (FR-13, 15)
- Ticket list and detail pages
- Release workflow: pushing a `demo-phase-*` or `v*` tag gates on the demo smoke test, then publishes the container image and a GitHub release
- **Exit:** a user can create projects and tickets and see current stage and history
- **Demo artifact:** `demo-phase-1` build; seed with admin, contributor, and read-only users, two projects, and tickets in several statuses; script covers login, creating a project and tickets, history view, and a read-only user being refused a mutation (FR-1..3, 5..9, 13, 15, 65); see `docs/demos/phase-1.md`

## Phase 2 - Workflow and Kanban (2 weeks)
- Configurable workflow and transitions (FR-14)
- Kanban board: drag/drop transition, columns, WIP limits (FR-17, 18)
- Search and filter (FR-11), time-in-status on cards (FR-16)
- Global transitions, reopen handling (FR-52, 53), due dates (FR-44), components and ownership (FR-43), templates/checklists (FR-48)
- Saved form-based filters (FR-60), Kanban backlog (FR-61)
- **Exit:** a Kanban team can run on the board; WIP breaches are visible
- **Demo artifact:** `demo-phase-2` build; seed adds a Kanban board with a column over its WIP limit and tickets with due dates; script covers drag/drop, WIP warning, custom workflow edit, filters, and time-in-status; see `docs/demos/phase-2.md`

## Phase 3 - Scrum (2 weeks)
- Backlog with ranking (FR-21)
- Sprints: create, start, complete, carry-over (FR-22..24)
- Story points, sprint board (FR-25, 26), sprint snapshots
- Sprint completion rules and permission (FR-54), epic panel (FR-56)
- Mid-sprint scope changes with indicator (FR-64)
- **Exit:** a team can run a full sprint
- **Demo artifact:** `demo-phase-3` build; seed adds a backlog, one closed sprint, and one planned sprint; script covers ranking, starting a sprint, a mid-sprint scope change showing the indicator, and completing a sprint with carry-over; see `docs/demos/phase-3.md`

## Phase 4 - Metrics (2 weeks)
- Cycle time, lead time, throughput (FR-29, 30, 33)
- Velocity and burndown (FR-27, 28)
- Cumulative flow and time-in-status bottleneck view (FR-31, 32)
- Filters by team/project/date (FR-35); configurable cycle-time statuses (FR-55)
- Control chart with rolling average (FR-34, 59), burnup, sprint report (FR-57), created vs resolved / average age / workload (FR-58), epic report (FR-56)
- Completion-rate and deferral reports (FR-49, 50)
- **Exit:** velocity and bottleneck views match hand-computed fixtures
- **Demo artifact:** `demo-phase-4` build; seed adds several weeks of event history across multiple closed sprints and a deliberate bottleneck (long time in Code Review); script covers each report and points out the bottleneck in the CFD and time-in-status views; the checklist compares displayed numbers with the hand-computed fixture values; see `docs/demos/phase-4.md`

## Phase 5 - Integrations and notifications (2 weeks)
- Job queue and workers
- GitHub webhook: link branches/PRs by key, PR-driven transitions (FR-36, 37)
- Outbound webhooks (FR-39); Slack is post-MVP
- In-app notifications (FR-40), reminders and escalation (FR-46)
- Ticket intake API with dedupe (FR-42), auto-close rules (FR-47)
- **Exit:** a merged PR referencing `GSD-42` moves the ticket to Done
- **Demo artifact:** `demo-phase-5` build; includes a GitHub webhook replay tool with recorded sample payloads (PR opened, merged) so the flow can be demoed without a live GitHub repo, plus a sample intake API call; script covers PR linking, PR-driven transition, reminders for overdue tickets, and notifications; see `docs/demos/phase-5.md`

## Phase 5b - People administration (a few days)
Added after Phase 5, once it was clear an install had no way to manage its people from the app.
- Org-admin People page: add a person, edit name/email/role, reset a password, disable or re-enable (FR-66)
- Teams: create, add and remove members, in the UI (FR-3)
- Account page: change your own name and password (FR-67)
- `gsd passwd` operator recovery (FR-68)
- **Exit:** an admin can bring a new person on, change their access, and shut their account off, entirely from the UI, and a disabled person is locked out at once
- **Demo artifact:** `demo-phase-5b` build; the demo seed is unchanged (the script adds and disables a person live); script covers each admin action, the last-admin guard, and the account page; see `docs/demos/phase-5b.md`

## Phase 6 - Hardening and release (1 week)
- Security pass: a route-by-route access audit test (RBAC), rate limits, security headers, server timeouts, dependency scans, secrets handling
- Accessibility pass: an automated audit of every page (axe-core, both themes, desktop and phone), keyboard checks
- Performance test at 50k tickets (`gsd seed-load`, `gsd bench`), index tuning, and the fixes the measurements called for
- Operations: `/metrics`, container health check, a production Compose file
- Docs: install guide, API guide, operator guide, changelog
- Tag `v0.1.0`
- **Exit:** board interactions under 200 ms p95 at 50,000 tickets with 30 simulated people on a 4+ CPU host (10 people on 2 CPUs); the access audit and the accessibility audit pass; no known vulnerabilities
- **Demo artifact:** the `v0.1.0` release image and a final end-to-end demo script (`docs/demos/release.md`) covering both the Scrum and Kanban success criteria, with the full cumulative seed and a 50k-ticket load seed for the performance check; the release gate runs the smoke test, the accessibility audit, and the benchmark (10 people at a coarse 2 s limit on a slow 2-CPU runner)

## Phase 7 - Ticket grooming (post-v0.1.0)
Planning poker sessions with live voting over Server-Sent Events (FR-63). Design and decisions: [06-grooming-plan.md](06-grooming-plan.md). Built as six milestones, one pull request each:
- M1: sessions and the ticket queue (migration, permission, API). M2: voting, the reveal, and statistics. M3: accepting points onto the ticket. M4: live updates. M5: the screens. M6: seed data, smoke checks, load check, docs, and release.
- **Exit:** a facilitator can run a session, participants vote live without seeing each other's cards, and the agreed points land on the tickets; the access, accessibility, smoke, and live-stream checks pass
- **Demo artifact:** `demo-phase-7` build and `docs/demos/phase-7.md` (with `docs/demos/phase-7-m1.md` to `phase-7-m5.md` for each milestone); the tag is created at the gate, after someone other than the author runs the demo

## Phase 8 - Sprint retrospective (post-v0.1.0)
Look back on a sprint: the numbers, keep/stop/start cards, owned and dated action items that are tickets, and a review of last retro's actions (FR-69 to FR-77). Design and decisions: [07-retro-plan.md](07-retro-plan.md). Six milestones, one pull request each, each with working screens and its own demo:
- M1: the retro shell (create, list, goal check, settings). M2: the sprint data. M3: cards, reveal, and voting (with the pulse). M4: actions and follow-through. M5: live updates. M6: trends, seed data, hardening, and release.
- **Exit:** a facilitator can run a retro for a sprint: review the numbers, collect and reveal cards, vote, create owned and dated actions, and close; the next retro opens with those actions' outcomes; the access, accessibility, smoke, and live checks pass
- **Demo artifact:** `demo-phase-8` build and `docs/demos/phase-8.md` (with `docs/demos/phase-8-m1.md` onward for each milestone); the tag is created at the gate, after someone other than the author runs the demo

**Total: about 12 weeks** for the full MVP. The Jira and Meta additions add scope to Phases 2 to 5; if the estimate grows beyond about 14 weeks, cut P1 items in this order: FR-47 (auto-close) and FR-42 (intake API) first, as you directed, then FR-48, 49, 50, 58, 59. P0 items stay. If time is tight, Phase 5 can slip to v0.2 without breaking the other success criteria (only #4 depends on it).

## Milestones

Each milestone closes with its demo artifact (see the phase gate above).

| Milestone | Target | Demo artifact |
|-----------|--------|---------------|
| M1 Tickets usable | End of Phase 1 | `demo-phase-1`, `docs/demos/phase-1.md` |
| M2 Kanban usable | End of Phase 2 | `demo-phase-2`, `docs/demos/phase-2.md` |
| M3 Scrum usable | End of Phase 3 | `demo-phase-3`, `docs/demos/phase-3.md` |
| M4 Metrics | End of Phase 4 | `demo-phase-4`, `docs/demos/phase-4.md` |
| M5 MVP release v0.1.0 | End of Phase 6 | `v0.1.0`, `docs/demos/release.md` |

Phases 0, 5, and 5b also produce demo artifacts even though they are not named milestones.

## Risks

| Risk | Impact | Mitigation |
|------|--------|------------|
| Metrics wrong because history incomplete | High | Write `ticket_events` from day one; fixture tests for every metric |
| Drag/drop and ranking bugs | Med | Fractional ranking; E2E tests; keyboard alternative |
| Workflow configurability balloons | Med | Ship fixed default plus simple editor first; no conditions/validators |
| Frontend effort underestimated | Med | Reuse component library; keep UI plain at first |
| Integration scope creep | Med | GitHub only; Slack deferred; generic webhooks cover the rest |
| Single-tenant assumption blocks SaaS later | Low | `org_id` on all top-level tables from day one (decided) |
| Demo artifact upkeep slows delivery | Low | Seeds are cumulative and built once in Phase 0 tooling; the CI job catches a broken demo before the gate |

## Definition of done (per feature)

Code reviewed, unit and integration tests pass, OpenAPI updated, migration reversible, RBAC enforced, docs updated, and the feature is covered by the phase's seed data, demo script, and test checklist.

## Definition of done (per phase)

All phase features done, phase exit criterion met, and the demo artifact built, run by someone other than the author, and recorded (see the phase gate).
