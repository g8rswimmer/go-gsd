# Demo: Phase 3 - Scrum

Build tag: `demo-phase-3`. Delivers: a ranked backlog you can reorder by dragging, sprints (create, edit, delete, start, complete) with carry-over of unfinished work, a sprint board, mid-sprint scope changes that are allowed but flagged, story-point estimation in place, and an epic panel with progress. It builds on the Phase 1 and 2 demos (accounts, tickets, Kanban boards, workflow).

Requirements covered: FR-21, 22, 23, 24, 25, 26, 54, 56 (the epic panel; the full Epic Report is Phase 4), 64, and FR-65 for who may plan and who may manage sprints.

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 3's seed
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 90 scripted API checks against the running stack
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`. **`make demo-smoke` adds a small scratch project, `SMK`, to run a full sprint lifecycle (a completed sprint cannot be undone). Run the demo script first, or `make demo-down` afterwards, if you want a tidy project list.**

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum project (APP) |
|-------|----------|----------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: manages sprints** |
| `carol@demo.test` (Carol Contributor) | member | Contributor: ranks and moves tickets, cannot manage sprints |
| `dave@demo.test` (Dave Viewer) | member | No role: read-only |

### Seed data: "Mobile App" (APP), a scrum project

- **Sprint 1** (closed, ran a month ago): committed 5 tickets and 20 points, finished 4 tickets and 13 points. During the sprint one ticket was added late and one was re-estimated, so it shows scope changes. Its unfinished work moved into Sprint 2.
- **Sprint 2** (planned, ready to start): the two carried-over tickets plus two planned from the backlog, 4 tickets and 26 points, with a goal and dates.
- **Backlog**: 7 ranked tickets, 31 points (two are unestimated).
- **Epics**: Onboarding (2 of 4 done) and Offline mode (0 of 3).
- GSD (Kanban) and WEB from earlier phases are still there.

## Demo script (web UI)

### Planning

| # | Step | Expected |
|---|------|----------|
| 1 | Sign in as `bob@demo.test` and open **Mobile App** | It opens on a **Sprint board** that says **No active sprint** and offers *Plan a sprint*. The columns are To Do, In Progress, Code Review, QA/Testing, Done: a scrum project has no Backlog *stage* |
| 2 | Open the **Backlog** tab | "Backlog and sprints". An **Epics** panel on the left (Onboarding 2/4 done, 13 pts left; Offline mode 0/3, 24 pts left). **Sprint 2** (Planned, dated, with its goal, 4 tickets, 26 pts) with Start sprint, Edit, and Delete. Below it the **Backlog**: 7 tickets, 31 pts, in rank order. Epics are not in the list |
| 3 | Click **Onboarding** in the epic panel | Only that epic's work remains; the URL carries `?epic=APP-1`. Click it again to clear |
| 4 | Drag **APP-17** by its ⠿ handle above APP-9 | It moves to the top; the notice says "APP-17 reranked in the backlog." Reload: the order is kept |
| 5 | Rank with the keyboard: Tab to a handle, press Space, press an arrow key, press Space | The ticket moves one place per arrow press. Escape cancels |
| 6 | Drag **APP-12** into **Sprint 2** (or use its **Move to** menu) | It joins the sprint, whose totals update (5 tickets, 31 pts). The menu moves it back to the backlog |
| 7 | Click the points badge of **APP-13** (shows –), type `3`, press Enter | It is estimated in place; the sprint total follows. Escape cancels an edit |
| 8 | Click **Create sprint**; try an end date before the start | The form refuses it. Create a throwaway sprint, then **Delete** it |

### Starting and running a sprint

| # | Step | Expected |
|---|------|----------|
| 9 | In **Sprint 2**, click **Start sprint** | A dialog says what the sprint commits to ("N tickets and M points") with the dates prefilled. Starting refuses a second active sprint ("Sprint X is already active") |
| 10 | Confirm | Sprint 2 is **Active** (its section now has **Complete sprint**, no Start button). Its commitment is frozen |
| 11 | Open the **Board** tab | A sprint header: name, goal, dates and days left, a progress bar ("0 of N points done · committed N points at the start"). Only the sprint's tickets are on the board |
| 12 | Drag a card to **Done** | Same board behavior as Kanban; the header's progress follows |

### Scope changes (FR-64)

| # | Step | Expected |
|---|------|----------|
| 13 | Back on **Backlog**, drag **APP-15** into the running sprint | It is **allowed**, and the notice says it is flagged as a scope change. The row shows **△ Added mid-sprint** and the sprint shows a banner: "Scope changed since the sprint started: 1 ticket added (+2 points)" |
| 14 | Change **APP-5**'s points from 5 to 8 | It shows **△ Re-estimated from 5** and the banner adds "1 ticket re-estimated (+3 points)" |
| 15 | Open the **Board** | The same banner is in the sprint header and the two cards carry the same badges |
| 16 | Click **APP-15** to open it | The side panel shows its **Sprint** and the badge. Open its **History** tab: "added it to the sprint after the sprint started (2 points)" |
| 17 | Set APP-5 back to 5, or move APP-15 out of the sprint | The flag clears: scope is compared with what the sprint started with |

### Who can do what

| # | Step | Expected |
|---|------|----------|
| 18 | Sign in as `carol@demo.test`, open APP's Backlog | She can drag, use *Move to*, and edit points, including into the running sprint (flagged). There is no Create, Start, Complete, Edit, or Delete for sprints |
| 19 | Sign in as `dave@demo.test` | The plan is read-only: no handles, no menus, points are plain numbers |

### Completing a sprint

| # | Step | Expected |
|---|------|----------|
| 20 | As Bob, on the Board, click **Complete sprint** | A dialog: "1 of 8 tickets are done (5 of 34 points)", the unfinished tickets listed, and where they go: **The backlog**, **A planned sprint** (disabled when there is none), or **A new sprint** (the next name is suggested, such as "Sprint 3") |
| 21 | Choose **A new sprint** and confirm | The board is idle again. **Sprint 3** is planned and holds the unfinished tickets. Sprint 2 leaves the planning view. The finished ticket keeps Sprint 2 (shown as "completed") and cannot be moved out of it |
| 22 | Create a **story** that is already Done, give it an open **sub-task**, put the story in a running sprint, and try to complete | Completion is refused, naming the story: finish its sub-tasks first |

### Starting new work

| # | Step | Expected |
|---|------|----------|
| 23 | On **Projects**, create a project with **Scrum (sprints)** selected | It opens on a sprint board. Its workflow starts at To Do (no Backlog stage) |
| 24 | In a Kanban project, open **Settings, Board**, add a board of type **Scrum** | The Backlog tab now offers a board choice; picking the scrum board shows the planning view for that project |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"carol@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login

curl -b jar localhost:8080/api/v1/projects/APP/sprints            # sprints with counts, points, scope summary
curl -b jar localhost:8080/api/v1/projects/APP/epics              # epic progress
curl -b jar localhost:8080/api/v1/projects/APP/boards             # the scrum board's id
curl -b jar localhost:8080/api/v1/boards/<id>/planning            # sprints with tickets, then the ranked backlog

# Rank a ticket, or move it into a sprint (contributor)
curl -b jar -H 'Content-Type: application/json' -d '{"before":"APP-9"}' localhost:8080/api/v1/tickets/APP-17/rank
curl -b jar -H 'Content-Type: application/json' -d '{"sprint_id": <id>}' localhost:8080/api/v1/tickets/APP-17/rank
```

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| The Backlog tab of a scrum board is a ranked list; dragging reorders it, by pointer and by keyboard, and the order persists | FR-21 | Y |
| Ranking never changes a ticket's ETag, and survives running out of room between neighbors (renumbered automatically) | FR-21 | Y |
| Sprints can be created, edited, and deleted (planned only; their tickets return to the backlog); names are unique | FR-22 | Y |
| Tickets move between the backlog and sprints by drag, by the *Move to* menu, and from the ticket page | FR-23 | Y |
| A sprint starts only with an end date and only if none is active; starting freezes its commitment | FR-22, FR-23 | Y |
| Completing a sprint sends unfinished tickets to the backlog, a planned sprint, or a new sprint; finished tickets stay with it; every move is in history | FR-24 | Y |
| A finished ticket with unfinished sub-tasks blocks completion, with a clear message | FR-54 | Y |
| Completing, starting, creating, editing, and deleting sprints need maintainer; ranking and moving need contributor; viewers are read-only | FR-54, FR-65 | Y |
| Story points are estimated in place on the backlog and on the ticket | FR-25 | Y |
| The scrum board shows only the active sprint's tickets, with a sprint header; it is empty and explains itself with no sprint running | FR-26 | Y |
| Adding, removing, or re-estimating a ticket in a running sprint is allowed, recorded, and flagged on the ticket, the board, and the sprint (count and points) | FR-64 | Y |
| Restoring an estimate or re-adding a removed ticket clears the flag; completed sprints keep their scope numbers | FR-64 | Y |
| The epic panel shows each epic's progress and filters the backlog | FR-56 | Y |
| A scrum project is chosen on creation; a scrum board can be added to any project | FR-26 | Y |
| An upgraded Phase 2 database keeps every ticket, ranked in creation order | migration | Y |
| `make demo-smoke` passes (90 checks) | plan: demo gate | Y |
| CI green, including the demo job | plan: Phase 3 exit | Y |

## Known limitations

- **No velocity, burndown, burnup, or sprint report yet** (Phase 4). The numbers they need are already being frozen: committed and completed points, and the start-of-sprint snapshot.
- **Closed sprints cannot be browsed in the UI.** A finished ticket shows its sprint as "(completed)", and the API lists closed sprints; reports will give them a home in Phase 4.
- **One active sprint per project**, and no capacity planning or velocity forecast.
- **The Epic Report page is Phase 4**; the epic panel covers progress and filtering. Epics themselves are left out of the backlog list.
- **A sprint may run past its end date**: it shows "N days over" and nothing is forced.
- **Ranking is one list per project.** Kanban boards order cards by priority and recency, not by rank.
- **Sub-tasks are ranked and sprinted independently**; they do not follow their parent into a sprint automatically.
- **Seeded due dates are relative to the server's UTC date**, while the page judges "today" by your local date. Overdue tickets are seeded at least 3 days late, so they read as overdue in any time zone; only the one ticket due *today* (GSD-11) can show as due a day earlier or later for a few hours. Real due dates are plain calendar dates and are unaffected.
- **The seed only loads into an empty database**, and `make demo-smoke` leaves the scratch project `SMK` behind (see above).
- **The UI has been exercised in headless Chrome during development** (about 200 checks across three scripted passes, including about 60 for the scrum flow: planning, drag by pointer and keyboard, starting, the sprint board, scope changes, completion, permissions, new scrum projects and boards, and 400px layouts), but there are no automated UI tests in the repo yet. Playwright end-to-end tests are planned; the steps above are the manual check.
- The `demo-phase-3` tag and image are created at the gate, after the demo is run by someone other than the author.
