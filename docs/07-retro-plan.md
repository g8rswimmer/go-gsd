# Phase 8 - Sprint retrospective

## Status

All six milestones are built (M1, the retro shell: migration `00014_retro`, create, list, delete, goal check, retro settings, and the screens; M2, the sprint data: `GET /retros/{id}/data`, `internal/metrics/sprint.go`, the Sprint data step; M3, write, reveal, vote: migration `00015_retro_cards`, `GET /retros/{id}/board` and the card, reveal, merge, dots, and pulse routes, the Write and Discuss steps; M4, actions and close: migration `00016_retro_actions`, `GET`/`POST /retros/{id}/actions`, `DELETE .../actions/{ticketKey}`, `GET .../previous-actions`, `POST .../close`, and the Last actions, Actions, and Close steps; M5, live: `GET /retros/{id}/events`, `viewers` on the board, the shared `liveHub` and `useLive`, and `gsd bench-live --target retro`; M6, trends and release: `GET /projects/{key}/retro-trends`, the trends panel on the Retros tab, the Platform Ops (OPS) seed project, smoke checks, and `docs/demos/phase-8.md`). The `demo-phase-8` tag is created at the gate. Written after Phase 7 (grooming, tag `demo-phase-7`). All decisions are confirmed, including the nine defaults at the end under "Confirmed decisions". Changes from the plan as it is built:

- **One migration per milestone**, not one for the phase (P96). `00014_retro` holds the retro and the project settings; cards, votes, the pulse, and actions get their own migrations in M3 and M4.
- **The retro page has no step tabs in M1.** With only the overview and the goal check built, tabs would be a single tab; they arrive with M2, which has two: **Sprint data** and **Sprint goal**. The goal check moves to its own tab until the Write step exists (M3), where the plan puts it.
- **M2 has no migration and does not freeze the data yet.** `retros.metrics` already exists from M1. `GET /retros/{id}/data` returns it when set and otherwise works the numbers out; M4 writes it at close. The response is not cached: it is computed from one sprint's tickets (see the measurement in the M2 pull request).
- **Removed tickets are left out of time in lane, cycle time, and cumulative flow** (their time after leaving is not the sprint's), but they are listed and counted as removed.
- **M3 reads the board from `GET /retros/{id}/board`, not from `GET /retros/{id}`.** The retro list reuses the retro shape, so the per-viewer cards live in their own route. Every card, merge, dots, and pulse change answers with the caller's new board.
- **The Sprint goal check stays its own tab** after Write and Discuss (it did not move into Write), so the order is Sprint data, Write, Discuss, Sprint goal.
- **Before the reveal not even the facilitator can see, delete, or mark another person's card;** after it the facilitator may delete or mark any card. A card of someone else's before the reveal answers 404 so its existence is not confirmed.
- **Merging is within a column**, into the card that heads a group; a merged card's own group and its dots go with it. Dots go on a group head only.
- **`GET /retros/{id}/earlier-cards?column=` is new:** it lists revealed cards of the project's earlier retros so a card can be marked as a repeat.
- **M4 closes from `discussing` only,** so the cards must have been revealed. The sprint data is computed and frozen at that moment (not when the sprint closes); the frozen copy is the existing `retros.metrics`.
- **A card can become an action only after the reveal;** an action needs an owner (400 without one) and a due date (the request's, else today plus the project's days, in UTC). `next_sprint` picks the project's first planned sprint by start date, then id, and is refused if there is none.
- **Unlinking is allowed only while the retro is open,** and a retro with actions cannot be deleted (unlink them first). The action list answers with `recommended: 3` so the screens can warn without a limit.
- **The previous retro is the project's retro created just before this one,** whatever its state; "still open from earlier retros" lists unresolved action tickets from retros before that.
- **Close is a tab (Close), not only a button,** so the confirmation and what it does are written out; the tab order is Sprint data, Last actions, Write, Discuss, Actions, Sprint goal, Close.
- **M5 puts the live hub in one place:** `groomingHub` became `liveHub`, keyed by kind (`grooming` or `retro`) and id, and a person's ten-stream cap is shared across both. The page code is `useLive(streamPath, fetchNow)`; `useGrooming` and the retro page are built on it. Any change to a retro (cards, dots, pulse, reveal, goal, actions, close, delete) publishes `changed`; the stream never carries content. The board answer gains `viewers` ("here now"). The Sprint data step refetches only when the retro closes, not on every card. `gsd bench-live --target retro` measures it, and `make demo-bench-live` runs both targets.
- **M6's trends are one project read, not stored:** `GET /projects/{key}/retro-trends` takes the most recent 12 retros (oldest first) and a handful of queries. Follow-through counts every action ticket as it stands today (the same four states as the review). Pulse is an average only with 3 or more answers. Say/do and carry-over come from the data frozen at close, so they are blank for a retro still open. A **theme** is a chain of cards, each marked a repeat of one before, that reaches two or more retros; it shows the wording of the latest card, and only revealed cards count. The demo data is a separate project, **Platform Ops (OPS)**, so Mobile App's first retro and Payments' reports stay as the earlier demos describe them; its action due dates are kept clear of the reminder window so the Phase 5 reminder counts do not change.
- **The trend is built from one query per project** (closed sprints' frozen snapshots), so it costs the same whether the project has 6 or 26 closed sprints.

## Context

go-gsd covers the front of a sprint (grooming, planning, running, completing) and has most of the numbers a retrospective needs, but nothing for the retrospective itself. A closed sprint cannot even carry a note (`UpdateSprint` refuses edits after close). This phase adds the missing part of the Scrum loop: look at what happened, capture what to keep doing, stop doing, and start doing, turn the best ideas into owned, dated work, and check at the next retro whether that work happened.

The Scrum Guide's retrospective is where the team inspects "individuals, interactions, processes, tools, and their Definition of Done", plans improvements for the next sprint, and may add the most impactful to the next Sprint Backlog. The common failure is follow-through, not the meeting: surveys cited in the sources below report that most teams complete under 60% of their retro actions and that only about 12% always set deadlines. So the design puts the weight on **owned, dated actions that are real tickets**, a **review of the last retro's actions at the start of the next**, and **follow-through numbers over time**.

### What the research added to the list you gave

| Idea | Source | Where it lands |
|------|--------|----------------|
| Start the retro by reviewing the previous retro's actions | Scrum.org; Atlassian | M4 |
| Share the numbers before the meeting so they start the discussion rather than replace it | Scrum.org (data-informed retrospectives) | M2 (data view opens first) |
| Keep to 1 to 3 high-priority actions per retro | Scrum.org (ditch unfinished action items) | M4 (soft warning, not a limit) |
| Every action has an owner and a due date; put actions in sprint planning | Scrum.org, DZone, Asana | M4 |
| Hide cards while writing (avoids anchoring), then reveal; dot-vote to surface the top items | Parabol, Retrium | M3 |
| Say/do ratio (commitment reliability), carry-over rate, mid-sprint scope tracked apart from the plan | Atlassian, Harness, minware | M2 |
| A carry-over rate of 0% is not automatically good (may be under-committing); it does not say why | minware, Atlassian | metric notes in the UI (M2) |
| Uneven workload across a few people is a signal | Atlassian community | M2 (workload by person) |
| Close the loop: track completion of actions across sprints | Figma; Guideflow | M6 (follow-through trend) |
| Positive framing ("what went well") as well as problems | Atlassian 4Ls | the Keep column is first and always shown |

Sources: [Scrum.org: ditch unfinished action items](https://www.scrum.org/resources/blog/ditch-unfinished-action-items), [Scrum.org: data-informed retrospectives](https://www.scrum.org/resources/blog/data-informed-retrospectives), [Scrum.org: what is a sprint retrospective](https://www.scrum.org/resources/what-is-a-sprint-retrospective), [Atlassian: 5 steps to better team retrospectives](https://www.atlassian.com/blog/productivity/the-5-steps-to-better-team-retrospectives), [Atlassian: 4Ls](https://www.atlassian.com/team-playbook/plays/4-ls-retrospective-technique), [Atlassian community: sprint metrics that explain velocity](https://community.atlassian.com/forums/App-Central-articles/Your-Velocity-Isn-t-the-Problem-5-Sprint-Metrics-That-Explain/ba-p/3272551), [minware: sprint rollover rate](https://www.minware.com/guide/metrics/sprint-rollover-rate), [Harness SEI: sprint metric ratios](https://developer.harness.io/docs/software-engineering-insights/sei-metrics-and-reports/planning/sprint-metrics/sei-sprint-metrics-ratios), [Parabol retro features](https://www.parabol.co/press/the-best-retro-tools/), [Figma: sprint retrospective](https://www.figma.com/resource-library/sprint-retrospective-meeting/). Two caveats: I did not find authoritative thresholds for cycle time or bug rate, so the data view shows them without judgement; and the "69% of teams finish under 60% of actions" figure came from a fragmentary snippet, so the plan does not depend on it.

## Decisions (from your answers)

- **Format: a live session plus asynchronous cards.** People can add cards before and during the meeting; a facilitator runs the meeting (reveal, group, vote, actions, close). The page updates live, reusing the Phase 7 pattern (SSE "changed", client re-read, polling fallback).
- **Privacy and voting:** others' cards stay hidden while people write; after the facilitator's reveal, cards show their authors; each person gets a budget of dots (default 3) to vote.
- **Action items are real tickets** (type `task`, label `retro`) with an assignee and a due date, linked to the retro. They show on the board and backlog, can be put straight into the next sprint, and are covered by the existing reminders and overdue escalation.
- **SLA setting:** a per-project "action items are due in N days" default (default 14), pre-filling the due date; editable per item.
- **Timing:** a retro can be created for any sprint that has started (active or closed). Metrics are live while the sprint runs and frozen into the retro when it closes.
- **Extras, all included:** review of the last retro's actions; a sprint goal check; an anonymous team health pulse; recurring themes.
- **Metrics scope:** time in lane and cycle time cover **only the sprint's own tickets** (new per-sprint computation).
- **Visibility and roles:** everyone signed in can read; contributors write cards, vote, and give a pulse; maintainers and up facilitate (a new `PermRetroManage`, maintainer, like `PermGroomManage`).

## What a retro contains

One retro per sprint (unique on the sprint). Its screen is a short sequence of steps, shown as tabs so people can move back and forth:

1. **Sprint data** (opens first). Everything in the next two sections. Visible to everyone, always.
2. **Last retro's actions.** The previous retro's action items with their current state: done, done late, open, overdue; plus anything still open from earlier retros.
3. **Write.** Three columns: **Keep doing**, **Stop doing**, **Start doing**. Each person adds, edits, and deletes their own cards. Others' cards are hidden; only a count per column is shown ("5 cards written"). A card can be marked "this came up before" (a recurring theme). Optional **team health pulse** (1 to 5) and, for the facilitator, the **sprint goal check** (met, partly met, not met, plus a note).
4. **Discuss** (after the facilitator's **Reveal**). Cards appear with their authors. The facilitator merges similar cards into one; everyone spends their dots; the cards sort by votes. Late cards can still be added.
5. **Actions.** From a card (or from scratch) the facilitator creates an action: title, assignee (required), due date (pre-filled from the SLA setting), optional description, and optionally "add to next sprint". It is created as a ticket and linked back to the retro and the card. A soft warning appears beyond three actions.
6. **Close.** The facilitator closes the retro. The sprint data is frozen into the retro (so it stays as the team saw it even if tickets are changed or deleted later), and cards, votes, and the goal check become read-only. Action tickets continue as ordinary tickets.

### Sprint data (the numbers)

All of it comes from data already frozen or recorded, except the items marked **new**.

**Ticket lists** (existing `SprintReport`, extended)
- **In the sprint:** every ticket (key, title, type, points, assignee, status).
- **Committed at the start** vs **added during** the sprint (with the day it was added) vs **removed**.
- **Completed**, and **Not completed** with status, days in the current status, and **carried N times** (**new**: how many sprints the ticket has already been carried across, from its `deferred` events).
- Where the unfinished work went (next sprint or backlog), read from the carry-over events and the ticket's sprint now.

**Metrics** (definitions below; every one shows its definition on hover and in the data table)
1. **Say/do ratio** (**new** computation, simple): points of originally committed tickets that were completed / committed points. Also by count.
2. **Completed vs committed** and **velocity vs the trailing three-sprint average** (existing `Velocity`).
3. **Carry-over rate** (**new**): unfinished points / (committed + added) points. Shown with the caution that 0% can mean under-commitment and that the rate does not say why.
4. **Scope change** (existing scope numbers, extended): added and removed counts and points, net re-estimate, as a percentage of the commitment, plus a day-by-day timeline of when changes landed.
5. **Burndown and burnup** (existing `SprintProgress`), with the ideal line and the scope line.
6. **Time in each lane** (**new**, per sprint): for the sprint's tickets only, the time each spent in each status **during the sprint window**, summarised per status (total, average, share of time, number of visits), with the existing bottleneck flag (`MinBottleneckVisits`).
7. **Cycle time** (**new**, per sprint): for tickets completed in the sprint, average, median, 85th percentile, and the five slowest, using the project's configured cycle-time statuses.
8. **Cumulative flow** of the sprint's tickets over the window (existing `CumulativeFlow`, member-filtered).
9. **Workload by person** (existing `Workload`, member-filtered): points done and still open per assignee, to show imbalance.
10. **Work mix** (**new**, simple): done work by type, and bugs created during the sprint.
11. **Trend over the last six closed sprints** (**new**): say/do ratio, carry-over rate, scope added %, and velocity, so a single sprint is read against its own history.

### Formal definitions

| Term | Definition |
|------|------------|
| Committed | Tickets in the sprint when it started; `points_at_start` frozen in `sprint_tickets_snapshot`. |
| Added | Joined after the start and not removed (`committed = false`, `removed_at IS NULL`). |
| Removed | Left after the start (`removed_at` set). Excluded from completed and carry-over. |
| Completed | `completed = true` for a closed sprint (frozen); `resolved_at IS NOT NULL` for a running one. |
| Say/do ratio | Sum of `points_at_start` of committed tickets that completed, divided by committed points. 1.0 is every commitment delivered. Tickets completed that were added mid-sprint do not count toward it. |
| Carry-over rate | Points of tickets neither completed nor removed, divided by committed plus added points. |
| Scope added % | Added points divided by committed points. |
| Time in lane | For each ticket, the intervals it spent in a status clipped to `[started_at, completed_at or now]`, UTC days as in the existing reports. |
| Cycle time | The existing definition (first entry to a configured cycle-time status until resolution), for tickets resolved in the window. |

Unestimated tickets count as zero points in every ratio and are listed so the gap is visible.

## Data model (migration `00014_retro.sql`, reversible)

- `retros`: id, org_id, project_id (cascade), **sprint_id (unique, cascade)**, state (`collecting`, `discussing`, `closed`), facilitator_id, version (bumped on every change, drives the stream), dots_per_person (copied from the project setting at creation), goal_result (`met`, `partly`, `not`, null), goal_note, metrics (jsonb, written at close), created_at, revealed_at, closed_at.
- `retro_cards`: id, retro_id (cascade), author_id, column (`keep`, `stop`, `start`), body, merged_into (self-reference, null for a card that heads a group), repeat_of (card of an **earlier** retro in the same project, null), created_at, updated_at.
- `retro_votes`: retro_id, card_id (a group head), user_id, dots (at least 1); primary key (card_id, user_id). A person's dots across the retro may not exceed `dots_per_person` (checked in the transaction).
- `retro_pulse`: retro_id, user_id, score (1 to 5); primary key (retro_id, user_id). The API and screens only ever show the aggregate and the caller's own score (see risks).
- `retro_actions`: retro_id (cascade), ticket_id (cascade), source_card_id (null), created_by, created_at; unique (ticket_id). The ticket itself is an ordinary row in `tickets` with the `retro` label.
- `project_retro_settings`: project_id (primary key, cascade), action_due_days (default 14, 1 to 90), dots_per_person (default 3, 1 to 10), pulse_enabled (default true).
- Indexes: `retros (project_id, created_at)`, `retro_cards (retro_id)`, `retro_actions (retro_id)`.

## API (under `/api/v1`; each route goes in `api/openapi.yaml` and `accessRules`)

| Route | Who | Notes |
|-------|-----|-------|
| `GET /projects/{key}/retros` | anyone | Retros with sprint name, state, card and action counts. |
| `POST /sprints/{sprintID}/retro` | maintainer | Create the sprint's retro (409 if it exists; 400 if the sprint has not started). |
| `GET /sprints/{sprintID}/retro` | anyone | The sprint's retro id, or 404. |
| `GET /retros/{id}` | anyone | Per-viewer detail: state; own cards always; others' cards only after the reveal (before it, a count per column); groups with vote totals; the caller's dots left; pulse aggregate (shown only with 3 or more answers) and the caller's own score; goal check; actions with their ticket status; viewers. |
| `GET /retros/{id}/data` | anyone | The sprint data view. Computed on demand while the sprint or retro is open; the frozen copy once the retro is closed. Cached like the other reports. |
| `GET /retros/{id}/previous-actions` | anyone | The previous retro's actions, plus earlier ones still open, with state (done, done late, open, overdue). |
| `POST /retros/{id}/cards`, `PATCH`/`DELETE .../cards/{cardID}` | contributor (author); facilitator may delete any | Add and edit while collecting; adding allowed in discussing. |
| `PUT /retros/{id}/cards/{cardID}/repeat` | author or maintainer | Mark as a repeat of an earlier card. |
| `POST /retros/{id}/reveal` | maintainer | collecting to discussing. |
| `POST /retros/{id}/cards/{cardID}/merge` | maintainer | Merge into another card, or `null` to split off. |
| `PUT /retros/{id}/votes/{cardID}` | contributor | Set the caller's dots on a group head (0 removes); the budget is enforced; discussing only. |
| `PUT /retros/{id}/pulse` | contributor | The caller's 1 to 5 score. |
| `PUT /retros/{id}/goal` | maintainer | Goal result and note. |
| `POST /retros/{id}/actions` | maintainer | Create the action ticket (below) and link it. |
| `DELETE /retros/{id}/actions/{ticketKey}` | maintainer | Unlink; the ticket is kept. |
| `POST /retros/{id}/close` | maintainer | Freeze the data; read-only afterwards. |
| `DELETE /retros/{id}` | maintainer | Only a retro with no actions. |
| `GET /retros/{id}/events` | anyone | The live stream (as `/grooming-sessions/{id}/events`). |
| `GET`/`PUT /projects/{key}/retro-settings` | anyone / maintainer (`PermConfigure`) | The SLA, dots, and pulse settings. |
| `GET /projects/{key}/retro-trends` | anyone | Follow-through, pulse, say/do, carry-over, and recurring themes across retros (M6). |

Creating an action runs the ordinary ticket creation in one transaction: type `task`, label `retro`, the title, assignee (required, 400 without one), due date (the request's, else today plus `action_due_days`), a description that links back to the retro and quotes the card, and, if asked, the next planned sprint (`sprint_id`). Because it is an ordinary ticket, history, webhooks, reminders, and escalation apply.

## Code layout (following Phase 7)

- `internal/domain/retro.go`: types, column and state constants, validation.
- `internal/metrics/sprint.go`: the new pure computations (say/do, carry-over, per-sprint time in lane and cycle time over a member set and a window, scope timeline, work mix, trend rows). No database, no clock, tested with hand-built inputs.
- `internal/store/retro.go`: the per-viewer detail (the hide-until-reveal rule lives here, as in `currentRound` for grooming), mutations in `inTx` with `bumpRetro`, the action creation through the existing ticket creation, the close and snapshot. `internal/store/retro_data.go`: loads the sprint's members and histories for the metrics (a `TicketIDs` filter on `MetricsFilter`, so the existing flow reports can be member-scoped as well).
- `internal/httpapi/retro.go`, and a **generalised live hub**: rename `groomingHub` to a hub keyed by kind and id, so grooming and retro share one implementation (grooming's tests must stay green). Likewise a generic `useLive` hook in the web app that `useGrooming` and `useRetro` are built on.
- `internal/auth/permission.go`: `PermRetroManage` (maintainer).
- Web: `pages/RetroList.tsx`, `pages/RetroPage.tsx` (the six steps), components for the data view (`RetroData.tsx`, reusing `charts.tsx`), the board of cards, the action dialog, and a `settings/RetroSection.tsx` (SLA, dots, pulse). A "Retro" button on a closed sprint's header and in the sprint picker of Reports, and a nudge on the complete-sprint dialog ("Run a retro").
- Seed (`internal/seed`), smoke checks, `scripts/demo-retro.sh`, and a two-person browser flow, as in Phase 7.

## Milestones

Each milestone is **one pull request with its own working screens** (the lesson from Phase 7, where the first three milestones had no UI to try) and its own demo doc `docs/demos/phase-8-mN.md`, per the phase gate.

1. **M1: the retro shell.** Docs (FR-69 to FR-77 drafted below, decisions P87 onward, Phase 8 in the project plan), migration `00014`, domain types, `PermRetroManage`, create and list retros, delete, the goal check, the settings table and API, and the screens: a **Retros** tab, a retro page with its step tabs (data and later steps showing "coming next"), the goal check, a **Retro settings** section, and a "Start retro" button on a started sprint. Tests, RBAC and OpenAPI entries, demo.
2. **M2: the sprint data.** The new computations with unit tests (hand-built cases, including a sprint with added, removed, carried, and unestimated tickets), the member-scoped store loading, `GET /retros/{id}/data`, caching, the ticket lists with carry count, the charts and tables in the **Sprint data** step with definitions, and the trend over six sprints. Golden-number test against the seeded Sprint 1. Check the response time at the 50,000-ticket load project (26 closed sprints).
3. **M3: write, reveal, vote.** Cards (add, edit, delete, hidden until reveal), reveal, merge, repeat-of, dot voting with the budget, the pulse. Privacy tests for every role in the API (no other person's card or author before the reveal, no individual pulse score ever). Screens for the Write and Discuss steps.
4. **M4: actions and follow-through.** Actions as tickets (assignee required, SLA due date, label, optional next sprint, soft warning beyond three), unlink, the previous-actions review, the close with the frozen data. The Actions and Close steps. Test that an action shows on the board and backlog, appears in reminders when due, and escalates when overdue.
5. **M5: live.** The shared hub and `useLive` (refactor with grooming's tests as the safety net), the retro stream, presence ("here now"), the polling fallback, the two-person browser flow, and `gsd bench-live` extended to retros.
6. **M6: trends, hardening, release.** `GET /retro-trends` and its panel (follow-through per retro: done, late, open; pulse trend; recurring themes and how often they return; say/do and carry-over trends), seed data, smoke checks, accessibility audit of the new pages, CI and release-gate wiring, changelog, API and operator guides, `docs/demos/phase-8.md`, and the `demo-phase-8` tag at the gate.

## Requirements to add (draft; final numbers assigned in M1; next free is FR-69)

- FR-69 (P1) A retro for any started sprint, facilitated by maintainers and up; one per sprint; collecting, discussing, closed.
- FR-70 (P1) Sprint data: the sprint's tickets (committed, added, removed, completed, not completed with carry count) and the metrics listed above, definitions shown, frozen when the retro closes.
- FR-71 (P1) Keep doing, stop doing, start doing cards, hidden from others until the facilitator reveals; merge; dot voting.
- FR-72 (P1) Action items are tickets with an assignee and a due date, linked to the retro and optionally placed in the next sprint; per-project default due-in-days.
- FR-73 (P1) Review of the previous retro's actions and anything still open from earlier retros; follow-through trend.
- FR-74 (P2) Sprint goal check.
- FR-75 (P2) Anonymous team health pulse, shown only in aggregate.
- FR-76 (P2) Recurring themes: mark a card as a repeat and show how often a theme returns.
- FR-77 (P1) Live updates for a retro, as for grooming.

## Risks

- **Pulse anonymity.** Scores are stored with the person (so each can change their own) but never returned by the API or shown per person, and the aggregate appears only with three or more answers. This hides individuals from the screens and the API, not from someone reading the database; the docs say so plainly.
- **Sensitive content, broadly readable.** By your choice everyone signed in can read retros. The docs and the empty state say so, so people know what they are writing into.
- **Disputed metric definitions.** Mitigated by showing every definition and its inputs, and by counting unestimated tickets and showing them.
- **Cost of the per-sprint computations** at 50,000 tickets. A sprint has tens to hundreds of tickets, so loading only its members' histories should be cheap; M2 measures it and the result is cached and, once closed, frozen.
- **Refactoring the live hub** could regress grooming. M5 does it behind grooming's existing tests, the browser flow, and `bench-live`.
- **Data lost after close.** Tickets can be deleted after a sprint closes; the frozen `metrics` copy keeps what the team saw.
- **Sub-tasks and epics in sprints.** The existing sprint report already counts them; the data view follows the same rule and says so.
- **Too many actions.** A soft warning beyond three, not a hard limit, so a team can override.

## Verification

- Unit tests for every new metric with hand-built inputs, including the edge cases: nothing committed, everything added, all removed, all unestimated, a sprint with no completed work.
- Integration tests per milestone, the access audit, and the OpenAPI check; privacy tests for hidden cards and the pulse for every role, through both the API and the stream (the stream never carries content).
- The per-milestone demo scripts and a final end-to-end `docs/demos/phase-8.md`; `scripts/demo-retro.sh` and a browser flow with two people; smoke additions; the accessibility audit over the new pages; `make demo-bench-live` including retros; the response time of `GET /retros/{id}/data` at the 50,000-ticket project.
- Manual: run a retro for the seeded Sprint 1 as three people: review the data, write cards, reveal, merge, vote, create two actions (one due in the SLA window, one into the next sprint), close, then start Sprint 2's retro and see Sprint 1's actions reviewed first.

## Confirmed decisions

These covered points the first answers did not settle, and were all confirmed as written.

1. **An action needs an assignee** (400 without one). Rationale: an action with no owner is the common failure. Alternative: allow unassigned with a warning.
2. **Only the facilitator creates actions.** Contributors can propose in cards. Alternative: any contributor can create an action from a card.
3. **Three dots per person, spent in any split** (all three on one card is allowed); changeable per project.
4. **The pulse needs three answers before an aggregate shows.** Alternative: always show the aggregate.
5. **One retro per sprint**, and a retro can be deleted only while it has no actions.
6. **Column names and set**: "Keep doing", "Stop doing", "Start doing". The column is a constrained value so other formats (for example Mad, Sad, Glad, or 4Ls) can be added later by a migration; they are out of scope now.
7. **The `retro` label is added automatically** and the ticket type defaults to `task`; the type can be changed in the action dialog.
8. **The retro is read-only after close**, with no reopen. Alternative: allow the facilitator to reopen within a few days.
9. **Retro numbers stay in the app**: no export to Confluence or Slack in this phase (Slack is post-MVP per the existing decisions); a printable page is a possible later addition.
