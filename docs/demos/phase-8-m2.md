# Demo: Phase 8, M2: the sprint data

Branch `phase-8/m2-sprint-data`. The first step of a retro, **Sprint data**: everything the team should look at before talking. The retro page now has **step tabs** (Sprint data, Sprint goal) and the Sprint data tab opens first. It lists the sprint's tickets (completed, not completed, new work that came in, removed) and shows the numbers worked out from them, each with its definition. Cards, voting, and actions arrive in M3 and M4 ([07-retro-plan.md](../07-retro-plan.md)).

Requirements covered: FR-70 (sprint data). The numbers are live while the sprint runs; freezing them when the retro closes arrives with closing, in M4 (the endpoint already returns a frozen copy once one exists).

## Run it

Requires Docker, and Chrome for the optional browser check.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-retro-data  # this milestone's API, scripted and self-checking (35 checks)
make demo-retro-ui    # optional: the screens in real Chrome as two people (needs Chrome)
```

App: http://localhost:8080. Both scripts start a retro for Mobile App's closed **Sprint 1** and remove it when they finish, so they can be re-run. Demo accounts are the same as in [phase-8-m1.md](phase-8-m1.md); everyone signed in can read a retro's data.

## What Sprint 1 was seeded with

The checks below use these numbers, which were worked out by hand from the seed.

| | Tickets | Points |
|-|---------|--------|
| Committed at the start | 5 | 20 |
| Delivered of those | 3 | 10 |
| Added during the sprint (APP-7) | 1 | 3 |
| Removed | 0 | 0 |
| Completed (including APP-7) | 4 | 13 |
| Not completed (APP-5, APP-8, carried to Sprint 2) | 2 | 13 |

So the **say/do ratio** is 10 of 20 = **0.5** by points (3 of 5 = 0.6 by tickets), the **carry-over rate** is 13 of (20 + 3) = **57%**, and **scope added** is 3 of 20 = **15%**. One committed ticket (APP-8) was re-estimated by +3 points.

## Demo script (web UI)

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, **Retros**, and start the retro for **Sprint 1** | The retro page opens with two tabs, **Sprint data** (selected) and **Sprint goal** |
| 2 | Read the headline numbers | Say/do ratio **0.5** (60% by tickets), Committed **20 points** (5 tickets), Completed **13 points** (4 tickets), Carry-over rate **57%** (13 points not done), Scope added **15%** (3 added, 0 removed), Velocity 13 points with "no earlier sprints to compare". Hover a number for its definition |
| 3 | Scroll the ticket lists | **Completed (4)**; **Not completed (2)** (APP-5 and APP-8, each "Times carried" 1, "Went to" Sprint 2, with days in status); **New work that came in (1)** (APP-7, with the day it joined); **Removed (0)** |
| 4 | Look at **Burndown** | Remaining, scope, and ideal lines. **Show the numbers** gives the table behind it |
| 5 | Look at **Time in each lane** | A bar per status, and a table with total days, share, visits, and average per visit. **In Progress** is marked **Bottleneck** |
| 6 | Look at **Cycle time** | 4 tickets, average, median, and 85th percentile, and the slowest tickets |
| 7 | Look at **Cumulative flow**, **Workload by person**, and **Work mix** | Flow bands for this sprint's tickets only; Bob and Carol each with done and open points; the finished work by type with the one bug fixed |
| 8 | Look at **Against the last sprints** | One row (Sprint 1), because it is the only closed sprint. A chart appears once there are two |
| 9 | Open **How these numbers are worked out** | Every definition in words |
| 10 | Click a ticket key | The ticket opens over the retro |
| 11 | As Carol and Dave, open the same retro | They see the same numbers; only the facilitator controls differ |
| 12 | Click **Sprint goal** | The goal check from M1, now a step of its own |
| 13 | Optional: **Start sprint** on Sprint 2, add or remove a ticket, then open its retro | The data is live: the burndown, scope, and lists follow the sprint. This changes the demo data (`make demo-down`, `make demo`, `make demo-seed` reset it) |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"bob@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/retros/<retro id>/data
```

`GET /retros/{id}/data` is in `api/openapi.yaml`. Ratios are `null` when nothing was committed; unestimated tickets count as zero points and are listed under `unestimated`.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| The Sprint data step opens first; the Sprint goal step is a tab beside it | FR-69 | Y |
| The sprint's tickets are listed as completed, not completed, added, and removed | FR-70 | Y |
| Unfinished tickets show days in status, how many times they were carried, and where they went | FR-70 | Y |
| Say/do ratio, carry-over rate, scope added, and velocity match the table above | FR-70 | Y |
| Time in lane, cycle time, and cumulative flow cover only the sprint's own tickets, during the sprint | FR-70 | Y |
| Workload by person and work mix are shown | FR-70 | Y |
| The trend reads the sprint against up to six closed sprints before it | FR-70 | Y |
| Every number has its definition, on hover and in the definitions list | FR-70 | Y |
| Everyone signed in can read the data; a sprint that has not started has none | FR-65, FR-69 | Y |
| Burndown, lanes, and trend have a table of their numbers behind them | NFR-6 | Y |
| `make a11y` passes with the new tabs and tables | NFR-6 | Y |
| The new route is in the access audit and `api/openapi.yaml` | definition of done | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- **Not frozen at close yet.** A retro is closed in M4; until then the data is always worked out from the tickets as they are now. After a sprint closes, a ticket that is later deleted or re-estimated changes the closed sprint's *ticket-level* views (the committed and completed figures come from the frozen sprint record and do not move).
- **The seeded Sprint 1's burndown starts at 23 points while its commitment is 20.** The demo seed back-dates APP-8's re-estimate to before the sprint began, so the existing burndown replays it as part of the start. This is the seed's timing, not the retro's numbers, and the same chart on the Reports tab shows it too.
- **Cycle time uses the project's cycle-time statuses**; tickets that never entered one are counted as left out.
- **No judgement is attached to any number.** There are no authoritative thresholds for cycle time or bug counts, so they are shown as they are. A carry-over of 0% can mean the team under-committed.
- **No live updates yet** (M5): reload to see a change.
