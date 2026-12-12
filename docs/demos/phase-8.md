# Demo: Phase 8 - Sprint retrospective

Build tag: `demo-phase-8` (created at the gate, after the demo is run by someone other than the author). Delivers the sprint retrospective: a retro for any sprint that has begun, with the sprint's numbers, keep doing / stop doing / start doing cards hidden until the facilitator reveals them, dot voting, an anonymous team pulse, owned and dated actions that are real tickets, a review of the last retro's actions, a close that freezes the numbers, live updates for everyone in the room, and trends across a project's retros. It builds on the Phase 1 to 7 demos (accounts, tickets, scrum projects, sprints, grooming and its live hub, the release stack).

Requirements covered: FR-69 to FR-77. Each milestone also has its own demo: [phase-8-m1.md](phase-8-m1.md) (the shell), [m2](phase-8-m2.md) (the sprint data), [m3](phase-8-m3.md) (write, reveal, vote), [m4](phase-8-m4.md) (actions and closing), [m5](phase-8-m5.md) (live), and [m6](phase-8-m6.md) (trends and seed data).

## Run it

Requires Docker, and Chrome for the two optional browser checks.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 8's seed
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke         # optional: 231 scripted API checks against the running stack
make demo-retro         # optional: the retro shell through the API
make demo-retro-data    # optional: the sprint data, checked against the seeded Sprint 1
make demo-retro-cards   # optional: cards, the reveal, voting, and the pulse (51 checks)
make demo-retro-actions # optional: actions, the review, and the close (41 checks)
make demo-retro-live    # optional: the live stream and who is here (33 checks)
make demo-retro-ui      # optional: the web flow in real Chrome as two people, with no reloads
make a11y               # optional: axe-core over every page, including every retro step
make demo-load && make demo-bench-live   # optional: 30 live streams, grooming and a retro
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`. **The retro scripts start a retro for Mobile App's closed Sprint 1 and remove it (and the tickets its actions made) when they finish; `make a11y` leaves one in place and the scripts remove it when they next start.** Run the demo script first, or `make demo-down` afterwards, if you want it tidy.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum projects (APP, OPS) |
|-------|----------|----------------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: facilitates retros** |
| `carol@demo.test` (Carol Contributor) | member | Contributor: writes cards, votes, gives a pulse |
| `dave@demo.test` (Dave Viewer) | member | No role: can read, cannot write |

Chrome shares one cookie jar between all incognito windows. To be two people at once, use a normal window and an incognito one, two browser profiles, or open one at `http://localhost:8080` and the other at `http://127.0.0.1:8080`.

### Seed data

- **Mobile App (APP)** has a closed Sprint 1 (four completed tickets, two not, one added late) and a planned Sprint 2. It has no retro: the demo starts the first one.
- **Platform Ops (OPS)** has three closed sprints, each with a closed retro (cards, a pulse, owned actions, a goal check), and a running Sprint 4 with no retro. Eight actions in all: 3 done on time, 1 done late, 4 open. Slow reviews come up in all three retros and end as something to keep; flaky deploys come up in the first and third.

## Demo script (web UI)

Use two browsers so you can be Bob and Carol at once, and do not reload either after both have the retro open.

### Start it and read the numbers

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, **Retros**, choose Sprint 1, **Start retro** | A retro page, "Collecting", Bob as facilitator, with tabs Sprint data, Last actions, Write, Discuss, Actions, Sprint goal, Close |
| 2 | Read **Sprint data** | Four completed and two not completed tickets (each says it went to Sprint 2), one that came in late, the say/do and carry-over figures with their definitions, the time-in-lane table with the bottleneck flagged, and the charts. Each chart has **Show the numbers** |
| 3 | Open **Last actions** | "This project has no earlier retro" (it is Mobile App's first) |
| 4 | Open **Sprint goal**, choose **Partly met**, add a note, **Save goal check** | "Saved" |
| 5 | As Carol, open the same retro | Both headers say **Live**; each lists the other under "Here now"; Carol sees the same data and the goal check, read-only |

### Write, reveal, vote

| # | Step | Expected |
|---|------|----------|
| 6 | As Bob, **Write**, add "Pairing is great" to Keep doing. As Carol, add "Too many status meetings" to Stop doing | Each sees only their own card and "2 cards written so far" (updating without a reload). Neither sees the other's text |
| 7 | As Carol, give the team pulse a 4 | Bob's page says "1 person answered. The average shows once 3 people have answered." |
| 8 | As Bob, **Reveal cards** and confirm | Carol's page switches to **Discuss** content without a reload: every card with its author. Both headers say Discussing |
| 9 | Each person puts their three dots anywhere, then Carol tries a fourth | Plus buttons are disabled with no dots left. The totals show on cards, not who put them |
| 10 | As Bob, merge two similar cards, then split one off | Dots move with the group |
| 11 | In a second retro (or a later one), mark a card **Came up before** | The card shows "Came up before in Sprint 1: ..." |

### Actions and closing

| # | Step | Expected |
|---|------|----------|
| 12 | As Bob, **Discuss**, **Make an action** on a card; owner Carol, keep the due date | **Actions** shows "1 action": the ticket key, Carol, the due date 14 days out, **Open**, and the quoted card. Carol's page shows it with no reload |
| 13 | Make three more | A warning after the third: more than the 3 a team usually finishes; nothing is blocked |
| 14 | Open the action's ticket | A task labelled `retro`, described with a link to the retro and the quoted card; it is on the backlog like any ticket |
| 15 | As Bob, **Close**, **Close retro** | Header says **Closed**; Carol's page goes read-only without a reload; the sprint data says it is as the team saw it when it closed |
| 16 | Optional (changes the demo data): start Sprint 2, complete it, start its retro, open **Last actions** | Sprint 1's actions, each done, done late, open, or overdue |

### Trends

| # | Step | Expected |
|---|------|----------|
| 17 | Open **Platform Ops**, **Retros** | Three closed retros, and **How the retros are going**: "Of 8 actions agreed in all: 3 done on time, 1 done late, 4 still open, 0 overdue", the pulse rising from 3.3 to 4.3, say/do and carry-over, and topics that came back (one in all three retros). The page names nobody |

### Who sees what

| # | Step | Expected |
|---|------|----------|
| 18 | As Dave (read-only), open a retro | He can read everything (after the reveal), and has no card box, dots, pulse choice, or any button |
| 19 | As Carol, look at **Close** and **Actions** | No Close retro button, no New action form |
| 20 | Over the API as Dave before a reveal, `GET /api/v1/retros/{id}/board` | A count per column and nothing else: no card text, no author |

### Under load (optional)

| # | Step | Expected |
|---|------|----------|
| 21 | `make demo-load`, then `make demo-bench-live` | Grooming first, then a retro: 30 people each hold a stream while a facilitator changes it and everyone acts at once. Each prints the time for a change to reach a stream (about 115 ms: the deliberate batching), action times, and re-read times; each ends with `PASS` |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A maintainer starts a retro for any sprint that has begun, one per sprint | FR-69 | |
| The retro moves from collecting to discussing to closed; everyone signed in can read it | FR-69 | |
| The sprint data lists committed, added, removed, completed, and not completed tickets with the carry count, and the standard metrics with their definitions | FR-70 | |
| Closing freezes the numbers; later ticket changes and deletions do not move them | FR-70 | |
| Cards are hidden from everyone but their author until the reveal, in the screens and the API | FR-71 | |
| Cards can be merged; each person has a budget of dots; totals show, not who voted | FR-71 | |
| An action is a ticket with an owner and a due date, labelled `retro`, linked to its retro and card, optionally in the next sprint | FR-72 | |
| More than three actions warns and does not block | FR-72 | |
| The retro opens with the last retro's actions and what is still open from earlier ones | FR-73 | |
| The trends show follow-through across retros | FR-73 | |
| The sprint goal check can be recorded and is read-only after close | FR-74 | |
| The pulse shows only as an average, only with 3 or more answers, never per person | FR-75 | |
| A card can be marked as a repeat; the trends list topics that came back | FR-76 | |
| Cards, dots, the pulse, the reveal, actions, and the close show on other people's pages without a reload; presence is listed | FR-77 | |
| With the stream blocked, the page falls back to polling and recovers by itself | FR-77 | |
| Grooming still works after the shared live hub | FR-63 | |
| `make demo-smoke` passes (231 checks) and can be re-run | demo gate | |
| `make demo-retro`, `-data`, `-cards`, `-actions`, `-live`, and `-ui` pass | demo gate | |
| `make a11y` passes with every retro step and the trends, in both themes at desktop and phone width | NFR-6 | |
| `make demo-bench-live` passes for grooming and a retro | NFR-1 | |
| The earlier demos' numbers (Phase 3, 4, and 5) are unchanged | demo gate | |
| CI green, including the demo job | plan: Phase 8 exit | |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- **Live updates work for a single server instance** (held in memory), as for grooming.
- **The pulse hides individuals from the screens and the API, not from someone reading the database.** Retros are readable by everyone signed in, so cards are broadly visible.
- **Closing is final.** There is no reopen. The data freezes when the retro closes, not when the sprint does.
- **A theme is what the team marked,** not text matching.
- **Only people with an explicit project role appear as owners** when making an action.
- **No export or print view** (Confluence, Slack, PDF) in this phase.
- **Someone typing a card is not shown** to others; only the written card is.
- **The front end has no unit-test framework.** The scripted browser flow, the accessibility audit, and the smoke test are its checks. A screen-reader pass is not done (as in Phase 6).
- **The `demo-phase-8` tag and image are created at the gate**, after the demo is run by someone other than the author.
