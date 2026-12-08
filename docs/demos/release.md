# Demo: v0.1.0 release

Build tag: `v0.1.0`. This is the final end-to-end script. It walks the four MVP success criteria with the cumulative demo data, then checks what Phase 6 added: security, performance at 50,000 tickets, accessibility, and the operator's tools. It builds on every earlier demo (`docs/demos/phase-1.md` to `phase-5b.md`), which remain the detailed scripts for each feature.

**MVP success criteria** ([requirements, section 7](../01-requirements.md#7-mvp-success-criteria)):

| # | Criterion | Shown in |
|---|-----------|----------|
| 1 | A team can run a full two-week sprint end to end and see velocity and burndown | Part A |
| 2 | A Kanban team can run a board with WIP limits and see cycle time and CFD | Part B |
| 3 | Every ticket's current stage and time-in-stage are visible without opening it | Part C |
| 4 | A merged PR referencing `GSD-42` moves that ticket to Done | Part D |

## Run it

Requires Docker, and Chrome for the accessibility step.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts the app, a clean Postgres, and a webhook receiver
make demo-seed    # loads the demo organization (Parts A to F)
make demo-smoke   # optional: 183 scripted API checks
```

App: http://localhost:8080. Parts G and H add a 50,000-ticket project to the same database, so do them last. Stop and wipe all data with `make demo-down`.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | Where |
|-------|----------|-------|
| `admin@demo.test` (Alice Admin) | admin | Project admin of GSD, APP, PLT |
| `bob@demo.test` (Bob Maintainer) | member | Maintainer of GSD, APP, PLT; project admin of WEB |
| `carol@demo.test` (Carol Contributor) | member | Contributor |
| `dave@demo.test` (Dave Viewer) | member | No project role: reads everything, changes nothing |

### The projects

| Key | Method | What it is for |
|-----|--------|----------------|
| `APP` | Scrum | Planning and running a sprint (a closed Sprint 1, a planned Sprint 2, a backlog, two epics) |
| `PLT` | Scrum | Eight weeks of scripted history: three closed sprints, a running Sprint 4, a deliberate bottleneck in Code Review. Every report number can be worked out by hand (`phase-4.md`) |
| `GSD` | Kanban | Work in flight with WIP limits, linked pull requests, and the GitHub rules |
| `WEB` | Kanban | A stricter workflow (QA before Done) |

Dates in the seed are relative to the day you seed, so run the script the same day.

## Part A: a full sprint (criterion 1)

Sign in as `bob@demo.test`.

| # | Step | Expected |
|---|------|----------|
| 1 | Open **Mobile App** (APP), then **Backlog** | **Sprint 2** (planned, 4 tickets, 26 points) above the ranked backlog (7 tickets, 31 points) and an epic panel |
| 2 | Drag a backlog ticket into Sprint 2, and give an unestimated ticket points by clicking its `–` | The sprint's totals follow (see `phase-3.md` steps 4 to 8 for the full planning script) |
| 3 | Click **Start sprint** and confirm | Sprint 2 is **Active**; its commitment (tickets and points) is frozen |
| 4 | Open **Board** | The sprint header shows its goal, dates, days left, and a progress bar; only the sprint's tickets are on the board |
| 5 | Drag a card across to **Done**, then another | The header's "points done" follows each move |
| 6 | From **Backlog**, drag a ticket into the running sprint | Allowed, and flagged: "Scope changed since the sprint started: 1 ticket added" |
| 7 | **Complete sprint**, choose **A new sprint** | A summary of what is done and what is not; the unfinished tickets move to the new Sprint 3; the finished ones stay with Sprint 2 |
| 8 | Open **APP, Reports, Sprints** | **Velocity** shows Sprint 1 and Sprint 2, committed against completed; the **Sprint report** for Sprint 2 lists what was added mid-sprint |
| 9 | Open **Payments** (PLT), **Reports**, **Sprints** | **Velocity** over three closed sprints: average 28 points (Sprint 1 34/26, Sprint 2 34/32, Sprint 3 37/26). **Burndown** for the running Sprint 4 falls from 32 points, lifted by the late addition and the re-estimate, against a dashed ideal line |

## Part B: a Kanban board (criterion 2)

Sign in as `carol@demo.test` and open **GSD**.

| # | Step | Expected |
|---|------|----------|
| 10 | Read the column headers | In Progress shows `3 / 3` in amber; Code Review shows `3 / 2` in red, "Over the limit by 1". Warnings use words and an icon as well as colour |
| 11 | Drag **GSD-7** onto **In Progress** | It moves at once; the column becomes `4 / 3` with a warning. WIP limits warn and never block |
| 12 | Open **GSD, Reports** (the Flow tab) | **Cycle time** with a dot per finished ticket, a rolling average and a band; **Cumulative flow** with a band per stage |
| 13 | Open **PLT, Reports, Bottlenecks** | **Bottleneck: Code Review**, 5.34 days per visit across 26 visits, and the widest band in the cumulative flow diagram |
| 14 | On PLT's **Flow** tab, read **Cycle time** | 23 tickets, average 8.04 days, median 8, 85th percentile 9 |

## Part C: stage and time-in-stage at a glance (criterion 3)

| # | Step | Expected |
|---|------|----------|
| 15 | On **GSD's board**, read a card | Its column is its stage, and it says how long it has been there ("6d in stage") without opening it |
| 16 | Open **GSD, All tickets** | Every row shows the ticket's status and how long it has been there |
| 17 | Open a ticket | The side panel says "In Code Review for 6d" |

## Part D: a merged pull request moves the ticket (criterion 4)

| # | Step | Expected |
|---|------|----------|
| 18 | Open **GSD-7** (To Do) | A ticket with no linked work |
| 19 | `make demo-replay EVENT=pr-opened KEY=GSD-7 ARGS="--pr 61"` | The answer says the pull request was linked and the ticket `moved` to `Code Review` |
| 20 | `make demo-replay EVENT=pr-merged KEY=GSD-7 ARGS="--pr 61"` | `moved` to `Done` |
| 21 | Reload GSD-7 | **Done**, with the pull request shown as merged under **Linked work**; History: "GitHub moved it from Code Review to Done" |
| 22 | Repeat step 20 | Nothing moves and nothing is added: a redelivery changes nothing |
| 23 | `make demo-replay EVENT=ping KEY=GSD-7 ARGS="--secret wrong"` | Refused with 401: the signature is the authentication |

The replay tool sends recorded GitHub payloads, signed the way GitHub signs them, so no repository is needed. `phase-5.md` has the rest of the integration script: rules, webhooks, notifications, reminders, and the intake API.

## Part E: people and access

As `admin@demo.test`:

| # | Step | Expected |
|---|------|----------|
| 24 | Open **People**; add **Erin Early**, `erin@demo.test`, starting password `erin-starting-pass` | She appears as Active. In another window she can sign in |
| 25 | **Disable** her | Her window is signed out at once and she cannot sign in; her history is kept |
| 26 | Sign in as `dave@demo.test`, open a project's board, try to drag a card | Cards are not draggable: Dave can read everything and change nothing |

## Part F: security spot checks

Run these from a terminal; the demo stack is on port 8080.

| # | Step | Expected |
|---|------|----------|
| 27 | `curl -sI localhost:8080/ \| grep -iE 'content-security\|x-frame\|x-content\|referrer'` | A Content-Security-Policy that allows only this server's scripts, `X-Frame-Options: DENY`, `nosniff`, a same-origin referrer policy |
| 28 | `curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/api/v1/projects` | `401` without signing in |
| 29 | Eleven times: `curl -s -o /dev/null -w '%{http_code} ' -H 'Content-Type: application/json' -d '{"email":"nobody@demo.test","password":"wrong"}' localhost:8080/api/v1/auth/login` | Ten `401`s, then `429`. (Use an address nobody has; a real account would be locked for 15 minutes.) The `429` carries `Retry-After` |
| 30 | `curl -s -o /dev/null -w '%{http_code}\n' localhost:8080/metrics` | `401` without the token |
| 31 | `curl -s -H 'Authorization: Bearer demo-metrics-token-0000' localhost:8080/metrics \| grep -E '^gsd_(build_info\|jobs\|db_connections)'` | The version, the job counts by state, and the database connection pool |
| 32 | `curl -s -X POST -H 'Authorization: Bearer gsdi_wrong' localhost:8080/api/v1/intake/tickets -d '{"title":"x"}'` | `401`; twenty of these in a minute are answered `429` |
| 33 | `docker compose -f deploy/demo/compose.yml exec app /gsd healthcheck; echo $?` | `0`: the container's own health check |

The demo's metrics token and GitHub and encryption secrets are public demo values. A real install sets its own (`docs/install-guide.md`).

## Part G: performance at 50,000 tickets

Run this last: it adds a `LOAD` project to the demo database.

| # | Step | Expected |
|---|------|----------|
| 34 | `make demo-load` | "Created project LOAD: 50000 tickets, 232425 events, 41 users", in under two minutes |
| 35 | Sign in as `load01@load.test` (password `load-password`) and open **LOAD** | Its board opens at once. Open its other board (LOAD has a Sprint board and a Flow board), the **Backlog**, and a ticket: each loads without a pause |
| 36 | `make demo-bench` (on a host with 4 or more CPUs; on a smaller one `USERS=10 BOARD_P95=500ms make demo-bench`) | 30 simulated people for 30 seconds against the full project. It prints a table of response times by call and ends with **PASS** when board interactions' 95th percentile is under 200 ms and nothing failed. The reference run on an 8-CPU laptop gave 86 ms (p99 155 ms); with about 2 CPUs, 10 people gave 147 ms. See "Sizing" in `docs/operator-guide.md` |
| 37 | Open **LOAD, Reports** while the test is not running | Reports on 50,000 tickets take a few hundred milliseconds. They are the slowest part of the product and are limited so they cannot slow the boards |

## Part H: accessibility and operations

| # | Step | Expected |
|---|------|----------|
| 38 | `make a11y` | Audits all 18 pages in dark and light, desktop and phone width: **no violations** |
| 39 | On any board, press Tab until a card is focused, then Space, an arrow key, and Space | The card moves one column per arrow press, and the move is announced. Escape cancels. The first Tab stop on every page is "Skip to content" |
| 40 | Back up and restore: `docker compose -f deploy/demo/compose.yml exec -T db pg_dump -U gsd -d gsd --format=custom > backup.dump`, then `createdb` a scratch database and `pg_restore` into it (the exact commands are in the operator guide) | The restored database has the same number of tickets as the original |
| 41 | Lock yourself out on purpose: `docker compose -f deploy/demo/compose.yml run --rm -e GSD_PASSWD_EMAIL=admin@demo.test -e GSD_NEW_PASSWORD=a-new-admin-pass-1 app passwd` | "password reset"; Alice's sessions end; she signs in with the new password |

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| A team runs a full sprint: plan, start, run with a scope change, complete, and see velocity and burndown | Success criterion 1 |  |
| A Kanban board warns on WIP limits without blocking moves, and shows cycle time and a cumulative flow diagram | Success criterion 2, FR-18, FR-29 to FR-32 |  |
| Every card and list row shows its stage and time in stage | Success criterion 3 |  |
| A merged pull request moves its ticket to Done, with the history to show it | Success criterion 4, FR-36, FR-37 |  |
| An admin adds, edits, and disables people, and a disabled person is locked out at once | FR-66 to FR-68 |  |
| A viewer can read everything and change nothing | FR-2, FR-65 |  |
| Every route is classified and refuses callers below its level (`TestAccessAudit`) | NFR-4 |  |
| Failed sign-ins, bad intake tokens, and bad webhook signatures are rate limited; a locked account answers 429 | NFR-4 |  |
| Security headers are sent; scripts are limited to this server | NFR-4 |  |
| `/metrics` is off without a token and shows requests, jobs, and the database pool with one; `/healthz` and `/readyz` work | NFR-8 |  |
| At 50,000 tickets and 30 simulated people on 4 or more CPUs, board interactions' 95th percentile is under 200 ms with no errors | NFR-1 |  |
| The accessibility audit reports no violations on any page, either theme, either width | NFR-6 |  |
| Boards work by keyboard alone, including moving a card | NFR-6 |  |
| A backup restores into a fresh database with the same data | operability |  |
| `make demo-smoke` passes (183 checks) and can be re-run | plan: demo gate |  |
| `go test -race` passes against Postgres; `govulncheck` and `npm audit` find nothing | NFR-7 |  |
| The release image builds from the tag and passes this demo's gate in CI | plan: Phase 6 exit |  |

## Known limitations in v0.1.0

These are the limits of the MVP as a whole; the per-phase demos list the detail.

- **Single organization, local accounts.** No SSO, no two-factor sign-in, no email (so no invitations, password-reset links, or email notifications), no Slack. See the requirements' out-of-scope list.
- **Reports are the slowest thing.** They replay a project's history on every request (200 to 400 ms at 50,000 tickets), limited to a few at a time (a quarter of the CPUs) and reused for up to 30 seconds. A rollup table is the next step for larger installations.
- **Scale is tested to one project of 50,000 tickets and 30 active people on 4 or more CPUs** (10 people on 2). Beyond that, nothing is promised.
- **The CI and release gates run 10 people at a coarse 2 s limit**, because a GitHub runner has about 2 slow shared CPUs (10 people measured about 660 ms there); the 30-person, 200 ms figure is the reference run, repeated by `make demo-bench` on suitable hardware.
- **Accessibility is audited automatically and by keyboard**, not yet with a screen-reader pass.
- **Rate-limit counters are in memory**, per server instance, and cleared by a restart.
- **No in-app audit trail** for administrators' actions; they are in the server log.
- **Sessions cannot be listed or revoked one at a time.** A password change ends the others.
- **One GitHub secret per installation**, shared by all repositories; no status checks go back to GitHub.
- **Users and teams cannot be deleted** (disable instead), and teams cannot be renamed.
- **Upgrades only go forward.** To go back, restore the backup taken before upgrading.
- **The UI has no automated tests in the repository**, apart from the accessibility audit. It was exercised in headless Chrome during development.
- The `v0.1.0` tag and image are created at the gate, after the CI checks pass and the demo is run by someone other than the author.
