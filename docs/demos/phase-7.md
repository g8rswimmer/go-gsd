# Demo: Phase 7 - Ticket grooming

Build tag: `demo-phase-7` (created at the gate, after the demo is run by someone other than the author). Delivers planning poker for estimating tickets together: grooming sessions with a ticket queue and preview, multi-user voting with the deck `?`, 1, 2, 3, 5, 8, 13, a reveal with the average, median, low, high, spread, and a suggested card, and the agreed points written onto the ticket, all live across everyone's screens. It builds on the Phase 1 to 6 demos (accounts, tickets, scrum projects, sprints, the release stack).

Requirements covered: FR-63 (planning poker, real-time), with FR-64 (an estimate change in a running sprint is still a scope change) and FR-65 (who may run a session). Each milestone also has its own demo, [phase-7-m1.md](phase-7-m1.md) to [phase-7-m5.md](phase-7-m5.md).

## Run it

Requires Docker, and Chrome for the two optional browser checks.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 7's seed
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke       # optional: 216 scripted API checks against the running stack
make demo-grooming    # optional: a narrated API walkthrough of a whole session (57+ checks)
make demo-grooming-ui # optional: the web flow in real Chrome as two people at once
make a11y             # optional: axe-core over every page, including the grooming pages
make demo-load && make demo-bench-live   # optional: 30 live streams on a 50,000-ticket stack
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`. **`make demo-smoke`, `make demo-grooming`, and `make demo-grooming-ui` add scratch sessions and tickets to Mobile App (the smoke and API scripts remove them; the browser flow leaves a session behind and sets the points of one ticket). Run the demo script first, or `make demo-down` afterwards, if you want it tidy.**

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum project (APP) |
|-------|----------|----------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: runs sessions** |
| `carol@demo.test` (Carol Contributor) | member | Contributor: votes |
| `dave@demo.test` (Dave Viewer) | member | No role: can watch, cannot vote |

### Seed data: two sessions in "Mobile App" (APP)

- **Sprint 2 grooming** (closed, facilitated by Bob): four tickets voted on by Alice, Bob, and Carol. *Cache recent items* needed a second round (5, 8, 13, then 8, 8, 5) and settled on 8; *Sync conflict rules* on 13; *Offline banner* on 3 by consensus; *Accessibility audit* was skipped as too vague. 3 estimated, 24 points. The accepted points equal what the tickets already carry, so the backlog and sprint totals in the Phase 3 demo do not move.
- **Backlog grooming** (planned, Bob): four tickets queued and ready to start, two of them unestimated (*Accessibility audit*, *Analytics events*).

## Demo script (web UI)

Use two browser profiles, or a normal and a private window, so two people are signed in at once.

### See what is there

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, then the **Grooming** tab | A table with **Backlog grooming** (planned, 4 tickets) and **Sprint 2 grooming** (closed, 3 of 4 estimated, 24 points, 1 skipped) |
| 2 | Open **Sprint 2 grooming** | The queue with each ticket's state and points; the header says it is closed, with "3 of 4 tickets were estimated, 24 points in all". Click *Cache recent items*: the preview shows its description and current points. Its second round (5, 8, 13, then 8, 8, 5) is kept in the data; the screen shows the settled result |

### Run a session

| # | Step | Expected |
|---|------|----------|
| 3 | Open **Backlog grooming**. Try the buttons: reorder with the arrows, remove one with ×, **Add tickets** and search for another | Only tickets that have not been voted on can move or leave; tickets already queued show as in the queue |
| 4 | Click a ticket in the queue | The **preview**: title, type, points, description, and a link to the full ticket |
| 5 | Click **Start session**, then **Open ... for voting** | The session is active; the deck (? 1 2 3 5 8 13) appears for the open ticket, round 1 |
| 6 | In the other profile, sign in as Carol and open the same session | Her header says **Live**. Bob's page lists Carol under "Here now", as "Not voted" |
| 7 | Carol clicks **5** | Her card stays pressed. On Bob's page, with no reload, Carol shows as **Voted**: her card is not shown |
| 8 | Bob clicks **8**, then **Reveal votes** | On both pages at once: each card, the statistics (average 6.5, median, low, high, spread, ? count), and a bar per card |
| 9 | As Bob, accept the suggested card (or another) | The ticket shows as **Estimated** in both queues, the header counts it, and the ticket now carries the points; its History shows the change by Bob |
| 10 | Open another ticket, vote, reveal, and click **Vote again** | A new round with a clean slate. **Skip** a ticket, then **Reopen** it from the queue |
| 11 | Click **Close session** | It is closed; no more votes |

### Who sees what, and when the stream drops

| # | Step | Expected |
|---|------|----------|
| 12 | As Carol, look at a session | No Add tickets, Start, Reveal, Accept, or Close. She can vote |
| 13 | As Dave | The deck is replaced by "You can watch but not vote in this project"; the page still updates live |
| 14 | In developer tools, block requests to `/events`, then have Bob open a ticket | The header says "Reconnecting: refreshing every few seconds" and the page still follows Bob within a few seconds. Unblock it and it says Live again |
| 15 | Over the API, as Dave, read a session during voting (`GET /api/v1/grooming-sessions/{id}`) | No card appears anywhere in the body until the reveal |

### Under load (optional)

| # | Step | Expected |
|---|------|----------|
| 16 | `make demo-load`, then `make demo-bench-live` | 30 simulated people each hold a live stream while a facilitator changes the session and everyone votes at once. It prints the time for a change to reach a stream (about 110 ms: the deliberate batching), vote times, and re-read times; it ends with `PASS` and fails on any missed change or failed call |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A maintainer creates a session, queues tickets of the project, reorders and removes them, and starts it | FR-63 | |
| Participants see the ticket under discussion: title, type, description, current points | FR-63 | |
| Contributors vote with the deck `?` 1 2 3 5 8 13; a card can be changed until the reveal | FR-63 | |
| Cards stay hidden from everyone but their owner until the reveal, in the screens and the API | FR-63 | |
| The reveal shows each card, average, median, low, high, spread, the `?` count, and a suggested card | FR-63 | |
| A re-vote starts a new round; skipped tickets can be reopened; accepted ones re-estimated | FR-63 | |
| Accepting writes the points to the ticket and its history; in a running sprint it is flagged as a scope change | FR-63, FR-64 | |
| Joins, votes, the reveal, and accepted points appear on other people's pages without a reload; presence is listed | FR-63 | |
| With the stream blocked, the page falls back to polling and recovers by itself | FR-63 | |
| Maintainers run a session, contributors vote, read-only people watch, and the screens show only what each may use | FR-65 | |
| The seed has a closed session with history and a planned one, and the earlier demos' totals are unchanged | demo gate | |
| `make demo-smoke` passes (216 checks) and can be re-run | plan: demo gate | |
| `make demo-grooming` and `make demo-grooming-ui` pass | plan: demo gate | |
| `make a11y` passes with the grooming pages, in both themes at desktop and phone width | NFR-6 | |
| `make demo-bench-live` passes: no change missed by a stream, no failed call | NFR-1 | |
| CI green, including the demo job | plan: Phase 7 exit | |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- **Live updates work for a single server instance** (they are held in memory). Several instances would need a shared channel such as Postgres LISTEN/NOTIFY. A reverse proxy must not buffer `text/event-stream` (operator guide, "Live updates").
- **Accepting overwrites the ticket's points** without checking whether it was edited since it was queued; the latest decision wins.
- **Reordering uses buttons**, not drag and drop. **The ticket picker searches by text only**; there are no status or sprint filters, and finished tickets are listed too.
- **No grooming-specific webhook events or notifications.** The accepted points reach webhooks as the ticket's ordinary `ticket.updated`.
- **A read-only watcher shows as "Not voted"** in the participant list; the page cannot tell who intends to vote.
- **The front end has no unit-test framework.** The scripted browser flow, the accessibility audit, and the smoke test are its checks. A screen-reader pass is not done (as in Phase 6).
- **The `demo-phase-7` tag and image are created at the gate**, after the demo is run by someone other than the author.
