# Demo: Phase 8, M6: trends, seed data, and release

Branch `phase-8/m6-trends`. The last milestone of the retro phase ([07-retro-plan.md](../07-retro-plan.md)). The end-to-end script for the whole phase is [phase-8.md](phase-8.md); this page covers what is new in M6.

- **Trends panel** on the **Retros** tab, under the list of retros. It reads the project's retros together: whether the actions got done (done on time, done late, open, overdue), the team's pulse over time, say/do and carry-over, and the topics that keep coming back. It shows only for a project that has retros.
- **Platform Ops (OPS)**, a new demo project with three closed sprints and three closed retros, so the trends have something to show. Its fourth sprint is running with no retro, so you can start one.
- **Smoke checks** for the retro routes, privacy, and the stream; **accessibility audit** of the retros page with the trends; and the **docs** (changelog, API guide, operator guide, requirements, decisions).

Requirements covered: FR-73 (follow-through across retros), FR-76 (recurring themes), and the release items of the plan.

## Run it

Requires Docker, and Chrome for the optional browser checks.

```sh
make demo-down    # only if you ran an earlier demo: old data has no Platform Ops
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization, including Platform Ops
make demo-smoke       # optional: 231 scripted API checks, including the retro routes
make demo-retro-ui    # optional: the screens in real Chrome as two people, ending with the trends
make a11y             # optional: axe-core over every page, including the trends
```

App: http://localhost:8080. Demo accounts are as in [phase-8-m1.md](phase-8-m1.md). The seed is only loaded into an empty database: an older demo needs `make demo-down` first to get Platform Ops.

### The Platform Ops history

| Retro | Sprint goal | Pulse | Actions | Cards of note |
|-------|-------------|-------|---------|---------------|
| Sprint 1 | Partly met | 3.3 | 3: one done on time, one done late, one open | Stop: "Code reviews wait too long" (the most dots); Stop: "Deploys that fail for no reason" |
| Sprint 2 | Met | 3.7 | 3: two done on time, one open | Stop: "Reviews still sit for days" (a repeat of Sprint 1's) |
| Sprint 3 | Met | 4.3 | 2, both open | Keep: "The review rota is working" (a repeat: slow reviews turned into something to keep); Stop: "Deploys that fail for no reason, again" |

Eight actions in all: 3 done on time, 1 done late, 4 open, none overdue. (None is overdue, so the Phase 5 reminder counts do not change.)

## Demo script (web UI)

| # | Step | Expected |
|---|------|----------|
| 1 | As Carol (or anyone), open **Platform Ops**, then **Retros** | Three closed retros (Sprint 3, 2, 1, newest first) and, below them, **How the retros are going** |
| 2 | Read **Did the actions get done?** | "Of 8 actions agreed in all: 3 done on time, 1 done late, 4 still open, 0 overdue", and a bar chart per retro: Sprint 1 has one of each of done, done late, and open; Sprint 2 two done and one open; Sprint 3 two open |
| 3 | Open **Show the numbers** under the charts | A table with one row per retro: actions, done, done late, open, overdue, pulse, answers, say/do, carry-over |
| 4 | Read **Team health** | A line rising from 3.3 to 3.7 to 4.3 |
| 5 | Read **Against the commitment** | Say/do and carry-over lines over the three closed retros |
| 6 | Read **Topics that keep coming back** | "The review rota is working" (Keep doing), "Came back in 3 retros: Sprint 1, Sprint 2, Sprint 3"; and two topics that came back in two retros |
| 7 | Open the Sprint 2 retro, **Discuss**, and look at the card "Reviews still sit for days" | Under it, "Came up before in Sprint 1: “Code reviews wait too long”" |
| 8 | Check that the page names nobody | No author and no score appears in the trends panel |
| 9 | Open **Mobile App**, then **Retros** | No retros, so no trends panel; as Bob, **Start retro** works as in M1 |
| 10 | As Bob, open **Platform Ops**, **Retros**, **Start a retro for** Sprint 4 (running), then add a card in **Write** and reveal it, and use **Came up before** to mark it as a repeat of "Deploys that fail for no reason, again" | After the reveal the trends show the Sprint 4 retro, and the theme now says it came back in 3 retros |
| 11 | Close the Sprint 4 retro with no actions | It joins the trends with its pulse, say/do, and carry-over once closed |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"dave@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/projects/OPS/retro-trends
```

The new route (`GET /projects/{key}/retro-trends`) is in `api/openapi.yaml`.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| The Retros tab shows the trends panel for a project with retros, and not for one without | FR-73 | |
| Follow-through counts every action of every retro as done, done late, open, or overdue | FR-73 | |
| The pulse trend shows averages only for retros with 3 or more answers, never a person's score | FR-75 | |
| Say/do and carry-over come from the data frozen at close | FR-70 | |
| A topic marked as a repeat across retros is listed with how many retros it appeared in | FR-76 | |
| Only revealed cards count towards themes | FR-71 | |
| The panel names nobody (no author, no score per person) | FR-75 | |
| Platform Ops has three closed retros and a running sprint; Mobile App has none | demo gate | |
| The earlier demos' numbers (Phase 3, 4, 5 reminders) are unchanged | demo gate | |
| `make demo-smoke` passes (231 checks) and can be re-run | demo gate | |
| `make a11y` passes with the trends | NFR-6 | |
| The new route is in the access audit and `api/openapi.yaml` | definition of done | |

## Known limitations

- **The trends are read on request** for the most recent 12 retros; nothing is stored, so very old retros drop off the charts (they are still in the list).
- **Say/do and carry-over are blank** for a retro that has not closed, because they come from the data frozen at close.
- **A theme is what the team marked,** not text matching: two cards about the same thing that nobody linked do not count together.
- **The charts' axes count in halves** for small action counts (0.5, 1.5); the table below them is exact.
