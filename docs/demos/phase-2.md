# Demo: Phase 2 - Workflow and Kanban

Build tag: `demo-phase-2`. Delivers: a configurable workflow with enforced transitions, Kanban boards with drag and drop and advisory WIP limits, a Kanban backlog, tickets that open in a modal over the board, time in stage, due dates with overdue flags, components with owning teams, ticket templates and checklists, richer filters, and saved filters. It builds on the Phase 1 demo (accounts, projects, tickets).

Requirements covered: FR-11, 14, 15, 16, 17, 18, 43, 44, 48, 52, 53, 60, 61, and FR-65 for the new configuration rights.

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 2's seed
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 55 scripted API checks against the running stack
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`. The seed is not re-applied on top of existing data, so an upgraded database keeps its old tickets; a fresh one is needed to see everything below.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | Access |
|-------|----------|--------|
| `admin@demo.test` (Alice Admin) | admin | Everything. Project admin of GSD. |
| `bob@demo.test` (Bob Maintainer) | member | Maintainer in GSD (can configure); project admin of WEB |
| `carol@demo.test` (Carol Contributor) | member | Contributor in GSD and WEB |
| `dave@demo.test` (Dave Viewer) | member | No project roles: read-only everywhere |

### Seed data

- **GSD** (any stage to any stage, three components, bug and story templates, two shared filters): 12 tickets across every stage. **Code Review holds 3 tickets against a limit of 2**, In Progress holds 3 against a limit of 3, and several tickets are overdue, due today, or due soon. Tickets entered their current stage between one day and several weeks ago.
- **WEB** (a *strict* workflow: stages advance one at a time, can step back, and Backlog is reachable from anywhere): 4 tickets.
- Teams "Platform" and "Web"; components API (Platform), Web UI (Web), Docs (no owner) on GSD and Marketing site (Web) on WEB.
- Saved filters on GSD: "My open work" (Carol's, personal), "Bugs" and "Overdue" (shared).

## Demo script (web UI)

Use a private window per user, or sign out between steps.

### The board

| # | Step | Expected |
|---|------|----------|
| 1 | Sign in as `carol@demo.test` and open GSD | The project opens on its **Board**. Tabs: Board, Backlog, All tickets. Columns: To Do, In Progress, Code Review, QA/Testing, Done. There is no Backlog column: the Backlog stage is kept off the board, with a "Backlog (2)" link instead |
| 2 | Look at the column headers | In Progress shows `3 / 3` in amber (at its limit). Code Review shows `3 / 2` in red, a red top border, and "Over the limit by 1". Warnings use text and an icon as well as colour |
| 3 | Read a card | Key, priority, title, component and labels, assignee, story points, a due badge (red "Overdue" on GSD-6 and GSD-12, "Due today" on GSD-11), checklist progress such as `1/3`, and "6d in stage" |
| 4 | Drag **GSD-7** (To Do) onto **In Progress** | The card moves at once and "GSD-7 moved to In Progress." is announced. In Progress becomes `4 / 3` with a warning: WIP limits warn but never block. Reload: the move persisted. Open GSD-7 and its History tab: the move is recorded |
| 5 | Move a card with the keyboard: Tab to a card, press Space, press the left or right arrow, press Space | The card moves one column per arrow press and the move is announced. Escape cancels |
| 6 | Drag a card onto Done | It moves and the ticket gets a Resolved time. Drag it back out: Resolved disappears (reopen) |

### Workflow enforcement

| # | Step | Expected |
|---|------|----------|
| 7 | Open **WEB**, pick up **WEB-1** (In Progress) and hold it over the columns | Only **To Do** and **Code Review** are highlighted; the others are dimmed |
| 8 | Drop it on **Done** | Nothing moves. A message says WEB-1 cannot move from In Progress to Done because the workflow does not allow it |
| 9 | Drop it on **Code Review** | It moves |
| 10 | Open WEB-1 and open the stage dropdown in the side panel | It offers only the stages reachable from here (plus the current one), not every stage |

### Filters, saved filters, backlog

| # | Step | Expected |
|---|------|----------|
| 11 | Back on the GSD board, set **Due** to Overdue | Only GSD-6 and GSD-12 remain (resolved tickets are never overdue). WIP counts do not change. The URL carries the filter and the Saved filters dropdown shows "Overdue (Bob Maintainer)" |
| 12 | Click **Clear filters**, then pick **My open work** from Saved filters | Carol's open assigned tickets only |
| 13 | Open **More filters**, choose Epic = GSD-1 on the All tickets tab | Its stories and their sub-tasks (8 tickets); the button reads "More filters (1)" |
| 14 | On All tickets, set Search to `cookie`, click **Save this filter**, name it, leave Share off, save | It appears under "My filters". Pick it again later to reapply. Click **Delete "..."** to remove it |
| 15 | Open the **Backlog** tab | GSD-8 and GSD-9, with a note naming the stages that are not on the board |
| 16 | Open **All tickets** | A table with stage, time in stage, component, due badge, and points |

### Opening a ticket

| # | Step | Expected |
|---|------|----------|
| 16a | On the board, click anywhere on the **GSD-3** card (not by dragging) | The ticket opens in a **modal** over the board; the URL gains `?ticket=GSD-3` and the board stays visible behind it. The modal has an **Open as a page** link and an × |
| 16b | In the modal, change the stage, click **Edit** and save a new title, tick a checklist step, add a comment | Everything works as on the full page (a viewer sees the same modal read-only). Close the modal: the card behind already shows the new title, stage, and checklist count |
| 16c | Press **Escape**, click outside the modal, or click ×; open it again and press the browser's **Back** button | Each closes the modal and leaves you on the board; Back closes it too, Forward reopens it. Copy the URL with `?ticket=` into a new tab: it opens straight to the modal |
| 16d | Open the modal, click **Edit**, type something, press Escape | You are asked whether to discard your changes; Cancel keeps the modal open |
| 16e | Open **GSD-4** and click its parent, **GSD-3**, in the side panel | The modal switches to GSD-3; one close returns to the board |
| 16f | Click **Open as a page** | The full-page ticket opens, with breadcrumbs and the same controls |
| 16g | Do the same from the **Backlog** and **All tickets** tabs (click a key or a title). Tab to a board card's key and press Enter | Each opens the modal over the page you were on, keeping its filters. Dragging a card never opens the modal |

### The ticket page

| # | Step | Expected |
|---|------|----------|
| 17 | Open GSD-7 (in the modal or as a page) | Side panel: stage dropdown with "In ... for N days", Component, Team (the component's owning team), and a Due badge. A **Checklist** card shows `1 of 3 done` with a progress bar |
| 18 | Tick a step, add a step, remove a step | Progress updates. Open History: each change is listed ("updated the checklist (checked: ...)") |
| 19 | Click **Edit**, change the due date and component, save | History records both; Team follows the new component |
| 20 | Click **New ticket**, choose type **bug** | The description fills in from the bug template and the Checklist box lists its three steps. Edit the description, then change the type: your text is kept |
| 21 | Choose component API, set a due date, create it | The new ticket has the three steps, the due date, component API, and team Platform |

### Settings (as a maintainer or admin)

Sign in as `bob@demo.test` (or Alice) and click **Settings** in the project header. It is a page of its own: there are no Board/Backlog/All tickets tabs and no New ticket button. A **Back to project** menu on the left (Board, Backlog, All tickets) and the breadcrumb lead back; below it a **Settings** menu lists Access, Workflow, Board, Components, Templates.

| # | Step | Expected |
|---|------|----------|
| 22 | **Workflow**: add a stage "Blocked" (in progress), rename it, move it up with the arrow buttons | Each change saves immediately. Names are unique ignoring case |
| 23 | Tick "Reachable from any stage" for Blocked | Its column in the *Allowed moves* matrix becomes ticked and locked |
| 24 | Untick "Reachable from any stage" for Done; in the matrix tick only QA/Testing to Done; Save | Dragging a GSD card straight from In Progress to Done is now refused with an explanation. Restore Done's checkbox afterwards |
| 25 | Try to **Delete** In Progress | Refused: tickets are still in it |
| 26 | **Board**: set Code Review's WIP limit to 5, click Add column, name it "Parked", map Blocked to it, Save board | The board loses the over-limit warning and gains a Parked column. A stage left on no column joins the backlog. A column with no stage is rejected before saving |
| 27 | **Components**: add a component owned by Platform; change its owner to Web | Tickets in it show the new team immediately (the team is derived, not copied) |
| 28 | **Templates**: write a template for `task` with a body and a few steps | The next new task starts with them |

### Permissions

| # | Step | Expected |
|---|------|----------|
| 29 | As Carol (contributor), open Settings | Settings are visible but read-only, with a notice that only maintainers and project admins can change them |
| 30 | As Dave (viewer), open the board | The cards are not draggable, there is no New ticket button, the stage is a plain badge, and checklist boxes are disabled. A drag attempt changes nothing |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"carol@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login

curl -b jar localhost:8080/api/v1/projects/GSD/boards                   # board ids and columns
curl -b jar localhost:8080/api/v1/boards/1/view                         # cards, wip_count, wip_exceeded
curl -b jar "localhost:8080/api/v1/projects/GSD/tickets?due=overdue"    # overdue, unresolved tickets
curl -b jar localhost:8080/api/v1/projects/WEB/workflow                 # statuses and transitions

# A forbidden move is a 409 that names both stages
curl -b jar -i -H 'Content-Type: application/json' -d '{"status_id": <WEB Done id>}' \
  localhost:8080/api/v1/tickets/WEB-3/transition
```

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| Clicking a ticket on the board, backlog, or list opens it in a modal (URL carries `?ticket=`); editing and saving there updates the page behind it; Escape, ×, outside click, and Back all close it; unsaved edits ask before closing; 'Open as a page' goes to the full page; keyboard users can open it from a card's key link | FR-6 | Y |
| Settings is a separate page with no project tabs and a 'Back to project' menu | FR-65 | Y |
| The project opens on a Kanban board with one column per stage except Backlog, and a Backlog tab for the rest | FR-17, FR-61 | Y |
| Dragging a card to another column moves the ticket, and the move is in its history | FR-17 | Y |
| Cards can be moved and dropped with the keyboard, and moves are announced | NFR-6 | Y |
| A column over its WIP limit is flagged with text and an icon; moving into it is still allowed | FR-18 | Y |
| WIP counts ignore filters | FR-18 | Y |
| Columns can be reordered, renamed, limited, and can group several stages; unmapped stages join the backlog | FR-17, FR-61 | Y |
| Stages can be added, renamed, reordered, categorised, and deleted (when empty); names are unique ignoring case | FR-14, FR-15 | Y |
| Allowed moves are configurable; forbidden moves are refused by the server (409) and blocked in the UI | FR-14 | Y |
| A stage can be marked reachable from any stage | FR-52 | Y |
| Moving into a done-category stage resolves a ticket; moving out reopens it; changing a stage's category fixes the tickets in it | FR-53 | Y |
| Cards and the ticket page show how long a ticket has been in its stage; editing other fields does not reset it | FR-16 | Y |
| Tickets have an optional due date; overdue open tickets are flagged on cards, lists, and the ticket page; resolved ones never are | FR-44 | Y |
| Filters: search, assignee, type, label, status, component, team, epic, due, open/resolved; they apply to the list, board, and backlog | FR-11, FR-60 | Y |
| Filters can be saved, personal or shared; anyone may keep personal ones, sharing needs contributor | FR-60 | Y |
| Components name an owning team; a ticket's team follows its component | FR-43 | Y |
| A template fills a new ticket's description and checklist; an edited description is kept; templates are copied, not linked | FR-48 | Y |
| Checklist steps can be ticked, added, renamed, and removed, with history, and without making the ticket's ETag stale | FR-48 | Y |
| Workflow, board, component, and template changes need maintainer or above; viewers and contributors see them read-only | FR-65 | Y |
| An upgraded Phase 1 database keeps every ticket, allows any move, and gets a default board per project | migration | Y |
| `make demo-smoke` passes (55 checks) | plan: demo gate | Y |
| CI green, including the demo job | plan: Phase 2 exit | Y |

## Known limitations

- **No swimlanes or board quick-filter chips** (FR-19, FR-20, both P1 and not in this phase). The filter bar covers the same ground.
- **Card order on the board is fixed**: priority, then most recently updated. Manual ranking arrives with the Scrum backlog in Phase 3.
- **Only Kanban boards.** Scrum boards and sprints are Phase 3.
- **Time in stage shows the current stage only.** Per-stage totals and bottleneck views are Phase 4 metrics.
- **Workflow changes are not recorded in any ticket's history**, including category changes that resolve or reopen tickets in bulk. A workflow audit log is not built.
- **Transitions are plain allow-lists**: no conditions, validators, or required fields, and no per-role transitions.
- **A saved filter cannot be edited**, only deleted and saved again.
- **The board caps each column at 100 cards** and shows resolved work from the last 14 days only (counts and WIP are still complete). A Done column's WIP limit counts all resolved tickets, so limits belong on in-progress columns.
- **Due-date filters use the viewer's local date** (the page sends it); the server's own default is UTC.
- **Descriptions and comments are still plain text**, and there are still no user or team screens in the UI (Phase 1 limitations).
- **Existing demo data is not upgraded by the seed.** Run `make demo-down` first to see this phase's data.
- **The UI has been exercised in headless Chrome during development** (two scripted passes covered about 135 checks: the board, drag and drop by pointer and keyboard, blocked drops, filters, the ticket page and ticket modal, the new-ticket modal, every Settings section, the viewer's read-only view, and 400px layouts), but there are no automated UI tests in the repo yet. Playwright end-to-end tests are planned; the steps above are the manual check.
- The `demo-phase-2` tag and image are created at the gate, after the demo is run by someone other than the author.
