# Demo: Phase 4 - Metrics

Build tag: `demo-phase-4`. Delivers: cycle time, lead time, and throughput; velocity, burndown, and burnup; the cumulative flow diagram and a time-in-status view that flags the bottleneck; a control chart with a rolling average and standard-deviation band; created vs resolved, average age, and workload; the sprint report and epic report; and completion rate against due dates with deferral tracking. Everything can be filtered by project, team, ticket type, and date range, and cycle-time statuses are configurable per board. It builds on the Phase 1-3 demos.

Requirements covered: FR-27 to FR-35, FR-49, FR-50, FR-55 to FR-59 (FR-56's epic panel was Phase 3; its Epic Report is here).

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 4's history
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 120 scripted API checks, including the numbers below
```

App: http://localhost:8080. Reports are at **Reports** in the top bar (any projects) and on each project's **Reports** tab. Stop and wipe all data with `make demo-down`. As in Phase 3, `make demo-smoke` leaves a small scratch project, `SMK`.

### Demo accounts

All passwords are `demo-password`. Everyone can read every report. Only a **maintainer** or above can change which stages count toward cycle time.

| Login | In the Payments project (PLT) |
|-------|-------------------------------|
| `admin@demo.test` (Alice Admin) | Project admin |
| `bob@demo.test` (Bob Maintainer) | Maintainer: can change cycle-time stages |
| `carol@demo.test` (Carol Contributor) | Contributor |
| `dave@demo.test` (Dave Viewer) | No role: read-only (reports are still visible) |

### Seed data: "Payments" (PLT), eight weeks of history

A scrum project whose tickets have scripted timelines, so every number in the reports can be worked out by hand.

- **Three closed sprints** (Sprint 1 to 3, two weeks each) and **Sprint 4, running** (it ends in two days), plus a planned Sprint 5.
- **36 tickets** (two epics, "Checkout flow" and "Payments platform", are not counted as work): 23 finished, 5 in Sprint 4 still open, 2 planned for Sprint 5, and 6 in the backlog (two are unestimated).
- **A deliberate bottleneck:** work waits in Code Review about five days per visit, against about two and a half in In Progress. Three tickets are sitting in review right now.
- **Scope changes in Sprint 4:** a late bug joins on day -6 and one ticket is re-estimated from 3 to 5 points on day -8.
- **Slipped work:** five tickets were carried over when their sprint closed, and five had their due dates pushed later: ten deferrals.
- Two teams own the components: Platform owns "Payments API" (odd-numbered tickets), Web owns "Checkout UI" (even).
- GSD, WEB, and APP from earlier phases have realistic histories too (stages two days apart), so org-wide reports are not full of zero-day tickets.

Days below are offsets from today (UTC), and every move happens at 09:00 UTC.

<details>
<summary>The timeline of every ticket (so the numbers can be redone on paper)</summary>

Days in each stage before moving on. A ticket's *cycle time* is the days from its first In Progress to Done; its *lead time* adds the days in To Do. "–" means the stage was skipped, "open" that the ticket is still there.

| Ticket | Title | Type | Pts | Sprint | Created | To Do | In Progress | Code Review | QA | Done (day) |
|--------|-------|------|-----|--------|---------|-------|-------------|-------------|----|-----------|
| PLT-3 | Payment form validation | story | 5 | Sprint 1 | -50 | 2 | 2 | 5 | 1 | -40 |
| PLT-4 | Saved cards list | story | 3 | Sprint 1 | -50 | 3 | 2 | 4 | 1 | -40 |
| PLT-5 | Tokenize card numbers | story | 5 | Sprint 1 | -49 | 2 | 1 | 6 | – | -40 |
| PLT-6 | Order summary page | story | 8 | Sprint 1 | -50 | 4 | 3 | 5 | 1 | -37 |
| PLT-7 | Currency formatting bug | bug | 2 | Sprint 1 | -49 | 3 | 2 | 4 | – | -40 |
| PLT-8 | Receipt email template | task | 3 | Sprint 1 | -49 | 5 | 3 | 4 | – | -37 |
| PLT-9 | Refund endpoint | story | 5 | Sprint 1 (carried on) | -50 | 6 | 5 | 9 | – | -30 |
| PLT-10 | Address autocomplete | story | 3 | Sprint 1 (carried on) | -49 | 14 | 3 | 5 | – | -27 |
| PLT-11 | Apple Pay button | story | 5 | Sprint 2 | -38 | 2 | 2 | 6 | 1 | -27 |
| PLT-12 | Declined card messaging | story | 3 | Sprint 2 | -38 | 3 | 1 | 5 | – | -29 |
| PLT-13 | Split payments | story | 8 | Sprint 2 | -37 | 2 | 3 | 4 | 1 | -27 |
| PLT-14 | 3-D Secure challenge | story | 5 | Sprint 2 | -37 | 4 | 2 | 5 | – | -26 |
| PLT-15 | Tax rounding bug | bug | 3 | Sprint 2 | -37 | 4 | 4 | 4 | – | -25 |
| PLT-16 | Invoice PDF export | story | 2 | Sprint 2 (carried on) | -37 | 6 | 2 | 7 | – | -22 |
| PLT-17 | Wallet balance widget | story | 5 | Sprint 3 | -26 | 2 | 2 | 5 | 1 | -16 |
| PLT-18 | Retry failed charges | story | 3 | Sprint 3 | -26 | 3 | 1 | 4 | – | -18 |
| PLT-19 | Webhook signature check | story | 8 | Sprint 3 | -26 | 3 | 2 | 6 | 1 | -14 |
| PLT-20 | Checkout timeout bug | bug | 5 | Sprint 3 | -25 | 4 | 3 | 5 | – | -13 |
| PLT-21 | Promo code field | story | 3 | Sprint 3 | -25 | 4 | 2 | 5 | – | -14 |
| PLT-22 | Subscription upgrade flow | story | 8 | Sprint 3 (carried on) | -25 | 6 | 4 | 6 | – | -9 |
| PLT-23 | Usage-based billing | story | 3 | Sprint 3 (carried on) | -25 | 9 | 2 | 6 | 1 | -7 |
| PLT-24 | Chargeback dashboard | story | 5 | Sprint 4 | -14 | 2 | 2 | 5 | 1 | -4 |
| PLT-25 | Payout schedule | story | 3 | Sprint 4 | -14 | 3 | 2 | 6 | – | -3 |
| PLT-26 | Fee calculator | story | 3→5 | Sprint 4 | -13 | 2 | 3 | open | – | Code Review |
| PLT-27 | Dispute evidence upload | story | 5 | Sprint 4 | -13 | 4 | 2 | open | – | Code Review |
| PLT-28 | Ledger export | task | 3 | Sprint 4 | -13 | 4 | open | – | – | In Progress |
| PLT-29 | Rate limiting on charges | task | 2 | Sprint 4 | -13 | open | – | – | – | To Do |
| PLT-30 | Duplicate charge bug | bug | 2 | Sprint 4 (added day -6) | -6 | 1 | 1 | open | – | Code Review |
| PLT-31 | Saved receipts search | story | 5 | Sprint 5 | -40 | open | – | – | – | To Do |
| PLT-32 | Multi-currency payouts | story | 3 | Sprint 5 | -35 | open | – | – | – | To Do |
| PLT-33 | Tipping at checkout | story | 8 | backlog | -30 | open | – | – | – | To Do |
| PLT-34 | Fix rounding on refunds | bug | 2 | backlog | -20 | open | – | – | – | To Do |
| PLT-35 | Gift card support | story | 5 | backlog | -15 | open | – | – | – | To Do |
| PLT-36 | Receipt dark mode | task | 3 | backlog | -10 | open | – | – | – | To Do |
| PLT-37 | Investigate slow checkout | task | – | backlog | -5 | open | – | – | – | To Do |
| PLT-38 | Audit payment logs | task | – | backlog | -3 | open | – | – | – | To Do |

</details>

## Hand-computed values

Set **To** to **yesterday** (From stays at its default, 83 days before today). Tickets still open at that point would otherwise add a sliver of time that changes by the hour.

| Report | Value | How it comes out |
|--------|-------|------------------|
| Cycle time | 23 tickets; average 8.04; median 8; 85th percentile 9; fastest 5, slowest 14; deviation 1.71 | The 23 cycle times sum to 185; 185 / 23 = 8.04. The 20th of 23 sorted values is 9 |
| Lead time | average 12.22; median 11; 85th percentile 16; 8 to 22; deviation 3.56 | Cycle time plus the days in To Do: they sum to 281 |
| Rolling average window | 5 tickets | 20% of 23 is 4, raised to the minimum of 5 |
| Throughput (12 weeks, oldest first) | 0, 0, 0, 0, 0, 0, 6, 2, 6, 2, 4, 3 | Count the Done days in the table by week; points: 26, 8, 26, 8, 24, 11 |
| Created vs resolved | created 0, 0, 0, 0, 4, 4, 7, 2, 7, 2, 7, 3; the backlog grew by 13 | 36 created, 23 resolved |
| Time in status, per visit | To Do 7.63; In Progress 2.58 (27 visits); **Code Review 5.34 (26 visits)**; QA 1.00 (9 visits) | Total days per stage divided by visits; Code Review: 138.88 / 26 |
| Bottleneck | **Code Review** | The in-progress stage with the longest average visit |
| Cumulative flow, end of day -30 | To Do 3, In Progress 2, Code Review 5, Done 7 | Count each ticket's stage at that moment |
| Cumulative flow, end of day -1 | To Do 9, In Progress 1, Code Review 3, Done 23 | All 36 tickets |
| Velocity | Sprint 1: committed 34, done 26. Sprint 2: 34 / 32. Sprint 3: 37 / 26. Trailing average 26, 29, 28 | Points done are the points of tickets finished by each sprint's end |
| Sprint 3 report | pushed back: 2 tickets, 11 points | PLT-22 (8) and PLT-23 (3) were still open at the end |
| Sprint 4 burndown | committed 32; day by day remaining: 32, 32, 32, 24, 26, 23, 25, 25, 20, 17, 17, 17, 17 | Scope 32, then 34 (re-estimate, day -8), then 36 (late bug, day -6); done 0, 0, 0, 8, 8, 11, 11, 11, 16, 19, 19, 19, 19 |
| Workload (open work) | Bob 2 tickets / 7 points; Carol 2 / 7; Alice 1 / 3; unassigned 8 / 26 points, 2 unestimated | Open tickets by assignee |
| Epics | Checkout flow: 7 of 9 done, 31 of 38 points, 7 left. Payments platform: 8 of 10, 35 of 42, 7 left | |
| Completion rate by team | Platform: 12 due, 7 on time, 5 late, 58%, 4 deferrals. Web: 12 due, 9 on time, 2 late, 1 overdue, 75%, 6 deferrals | On time means finished on or before the due date |
| Completion rate by project | PLT: 24 due, 16 on time, 7 late, 1 overdue, 67%, 10 deferrals | Range to today |
| With cycle time starting at Code Review only | average 5.65 | 130 days in review over 23 tickets |

## Demo script (web UI)

Sign in as `bob@demo.test` and open **Payments** (PLT), then its **Reports** tab. Where a step gives numbers, set the date range as above.

### Flow

| # | Step | Expected |
|---|------|----------|
| 1 | Open **Reports** | Five tabs: Flow, Bottlenecks, Sprints, Work, Delivery. The filter bar has From, To, four range presets (4, 8, 12, 26 weeks), Team, and ticket Types |
| 2 | On **Flow**, read **Cycle time** | 23 tickets, average 8.04 days, median 8, 85th percentile 9, 5 to 14, deviation 1.71. A dot per ticket, an orange rolling average, a shaded band. The text names the stages that start the clock: In Progress, Code Review, QA/Testing |
| 3 | Open **Show the numbers** under it | One row per ticket with its resolution date, days, rolling average, and band. Hover a dot: its ticket and days |
| 4 | Read **Lead time** | Average 12.22 days, median 11, 85th percentile 16, 8 to 22 |
| 5 | Read **Throughput** | Twelve weekly bars; the values in the table above |
| 6 | Read **Created vs resolved** | Paired bars. "Over the range, the backlog grew by 13." |

### Bottlenecks

| # | Step | Expected |
|---|------|----------|
| 7 | Open **Bottlenecks** | A highlighted note: **Bottleneck: Code Review.** Work waits 5.34 days per visit there, across 26 visits |
| 8 | Read the bars | To Do 7.63, In Progress 2.58, Code Review 5.34 (orange, labelled Bottleneck), QA 1 day. To Do is longest but is waiting, not work in flight, so it is never the bottleneck |
| 9 | Read the **Cumulative flow** diagram | Done (green) grows steadily; the Code Review band (orange) is visibly the widest of the in-flight bands: the pile-up |
| 10 | Open **Show the numbers** under it | A row per day. Day -30: To Do 3, In Progress 2, Code Review 5, Done 7 |

### Sprints

| # | Step | Expected |
|---|------|----------|
| 11 | Open **Sprints** | **Velocity**: three sprints, committed (grey) against completed (green). "Average velocity over the last 3 sprints: 28 points." |
| 12 | Open its numbers | Sprint 1 34/26 (trailing 26), Sprint 2 34/32 (29), Sprint 3 37/26 (28) |
| 13 | Read **Burndown** for Sprint 4 (chosen because it is running) | Remaining points fall from 32 but are lifted by the late addition and the re-estimate, against a dashed ideal line to zero at the end date |
| 14 | Read **Burnup** | Scope (grey) steps up from 32 to 34 to 36; completed (green) climbs to 19 |
| 15 | Read the **Sprint report** | Committed 32 points; completed 19; not finished 17; added 2 (PLT-30); "1 ticket was re-estimated, adding 2 points." Each group expands to its tickets |
| 16 | Choose **Sprint 3** | Completed 26 points (6 tickets); pushed back 11 points (2 tickets) |

### Work in hand

| # | Step | Expected |
|---|------|----------|
| 17 | Open **Work** | **Average age** of the 13 unfinished tickets, by status, and the oldest ("Saved receipts search" first). **Workload** per person (table above) |
| 18 | Expand **Checkout flow** under **Epics** | 7 of 9 done, 31 of 38 points, 7 points left; its nine tickets with status, points, and sprint |

### Delivery

| # | Step | Expected |
|---|------|----------|
| 19 | Open **Delivery** | **Completion rate** by team: Platform 58%, Web 75%, with on-time, late, overdue, and deferral columns |
| 20 | Switch **Group by** to Project | PLT 67% |
| 21 | Read **Deferrals** | "10 deferrals in this range": five due dates pushed later and five carry-overs (Sprint 1 to 2, 2 to 3, 3 to 4), newest first, each with who did it |
| 22 | Open one of the tickets (for example PLT-16) and its **History** tab | The change appears once, as "changed the due date from ... to ..." and "moved it from Sprint 2 to Sprint 3". Deferrals are report data and are not repeated in history |

### Filters and configuration

| # | Step | Expected |
|---|------|----------|
| 23 | On **Flow**, tick **bug** under Types | The reports narrow to the three bugs; the URL carries `type=bug`. Untick it |
| 24 | Choose the **Web** team | Only tickets whose component Web owns. The URL carries the team; reload keeps it |
| 25 | Click **4 weeks**, then **12 weeks** | The range and every report follow |
| 26 | Open the top bar's **Reports** | The same page for any projects; tick projects to narrow it. Sprint and epic reports ask you to choose exactly one |
| 27 | In **Settings, Board**, tick only **Code Review** under **Cycle time** and save | The note explains the default |
| 28 | Back on **Reports, Flow** | Cycle time now says the clock starts at Code Review; the average is 5.65 days |
| 29 | Return to Settings and click **Use the default** | Back to 8.04 |
| 30 | Sign in as `dave@demo.test` | Every report is readable; the settings are not |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json'   -d '{"email":"dave@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login

Y=$(date -u -d yesterday +%F 2>/dev/null || date -u -v-1d +%F)
S=$(date -u -d '-83 days' +%F 2>/dev/null || date -u -v-83d +%F)
for r in cycle-time lead-time throughput time-in-status cfd created-vs-resolved; do
  curl -b jar "localhost:8080/api/v1/metrics/$r?project=PLT&from=$S&to=$Y"
done
curl -b jar "localhost:8080/api/v1/metrics/velocity?project=PLT"
curl -b jar "localhost:8080/api/v1/metrics/completion-rate?project=PLT&group_by=team"
curl -b jar "localhost:8080/api/v1/metrics/deferrals?project=PLT"
curl -b jar localhost:8080/api/v1/sprints/<id>/progress     # burndown and burnup days
curl -b jar localhost:8080/api/v1/sprints/<id>/report
curl -b jar localhost:8080/api/v1/tickets/PLT-1/epic-report
```

## Test checklist

Tick the displayed number against the hand-computed value above.

| Check | Requirement | Pass? |
|-------|-------------|-------|
| Cycle time shows 23 tickets, average 8.04, median 8, 85th percentile 9, 5 to 14 | FR-29 | Y |
| Lead time shows average 12.22, median 11, 85th percentile 16 | FR-30 | Y |
| Throughput shows 0, 0, 0, 0, 0, 0, 6, 2, 6, 2, 4, 3 | FR-33 | Y |
| Velocity shows 26, 32, 26 completed against 34, 34, 37 committed; trailing average 26, 29, 28 | FR-27 | Y |
| Sprint 4's burndown starts at 32 and ends at 17, with scope 32, 34, 36 | FR-28, FR-57, FR-64 | Y |
| The cumulative flow diagram shows the Code Review band widening; day -30 and day -1 match the table | FR-31 | Y |
| Time in status names **Code Review** the bottleneck at 5.34 days per visit over 26 visits | FR-32 | Y |
| The control chart's rolling average uses a window of 5 and a band of one standard deviation | FR-34, FR-59 | Y |
| Every report filters by project, team, ticket type, and date range, and the filter survives a reload | FR-35 | Y |
| Choosing only Code Review as the cycle-time stage changes the average to 5.65, and "Use the default" restores 8.04; contributors cannot change it | FR-55 | Y |
| Epic report: Checkout flow 7 of 9 done, 31 of 38 points, 7 left; Payments platform 8 of 10, 35 of 42, 7 left | FR-56 | Y |
| Sprint report for Sprint 3: 26 points completed, 2 tickets (11 points) pushed back; for Sprint 4: 2 points added and a re-estimate | FR-57 | Y |
| Created vs resolved shows the backlog growing by 13; average age counts 13 unfinished tickets; workload matches | FR-58 | Y |
| Completion rate: Platform 58%, Web 75%, PLT 67% | FR-49 | Y |
| Deferrals: 10 in the range (five due dates, five carry-overs), each with who did it | FR-50 | Y |
| Dave (viewer) can read every report | FR-65 | Y |
| An upgraded Phase 3 database still opens, and tickets resolved before this phase report sensibly | migration | Y |
| `make demo-smoke` passes (120 checks) | plan: demo gate | Y |
| CI green, including the demo job | plan: Phase 4 exit | Y |

## Known limitations

- **Days are UTC.** A report's day boundaries are UTC calendar days, so near midnight a ticket can fall on a different day than your local clock. The page says so under the filters.
- **Weekly buckets end on the last date.** Seven-day buckets run backward from the range's end date, not Monday to Sunday. A range always gives the same buckets, but they will not line up with calendar weeks unless the end date is a Sunday.
- **Computed on demand.** Each report replays the matching tickets' history when you open it. That is instant at demo scale and comfortable into the thousands of tickets; a nightly rollup table is the planned next step if it ever slows down.
- **Team means the component's owning team.** A ticket with no component, or a component with no owner, has no team ("No team" in the completion report). Assignee team membership is not used.
- **Deferrals are recorded from this phase on.** Earlier due-date moves and sprint carry-overs in an upgraded database were not logged as deferrals. Milestones do not exist yet, so only due dates and sprints can defer.
- **Leaving a *planned* sprint is not a deferral.** Only unfinished work leaving a *running* sprint, or being carried over when one closes, counts.
- **Re-estimates are replayed from history.** A ticket whose points were set before this phase and never changed is read at its current value.
- **A re-added ticket loses its gap.** A ticket removed from a running sprint and put back is shown as a member for the whole time in the burndown.
- **No CSV export or saved report views yet.** The filter is shareable as a URL.
- **Charts are hand-drawn SVG with a table of the numbers beside each one.** They are keyboard- and screen-reader-friendly through those tables; the drawing itself is not interactive beyond hover text.
- **Seeded history is relative to today.** It is rebuilt each time the demo is seeded; the numbers above stay the same because they depend only on the differences between days.
- **The UI has been exercised in headless Chrome during development** (about 250 checks over four scripted passes, 50 of them for reports, including every number above and 400px layouts), but there are no automated UI tests in the repo yet.
- The `demo-phase-4` tag and image are created at the gate, after the demo is run by someone other than the author.
