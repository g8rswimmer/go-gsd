# Demo: Phase 8, M1: the retro shell

Branch `phase-8/m1-retro-shell`. The first slice of sprint retrospectives ([07-retro-plan.md](../07-retro-plan.md)): a **Retros** tab on every project, starting a retro for any sprint that has begun (running or completed), a retro page with the sprint's goal and headline numbers, the **sprint goal check**, and the per-project **retro settings** (how soon action items are due, votes per person, the team health pulse). The cards, the full sprint data, voting, and actions arrive in the next milestones.

Requirements covered: FR-69 (the retro itself), FR-74 (the goal check), and FR-65 for who may do what. The settings are the start of FR-72 and FR-71.

## Run it

Requires Docker, and Chrome for the optional browser check.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-retro       # optional: this milestone's API, scripted and self-checking (36 checks)
make demo-retro-ui    # optional: the screens in real Chrome as two people (needs Chrome)
```

App: http://localhost:8080. `make demo-retro` starts a retro for Mobile App's closed **Sprint 1**, and removes it and restores the retro settings when it finishes, so it can be re-run. `make demo-retro-ui` also removes the retro it starts. The accessibility audit (`make a11y`) leaves one retro for Sprint 1 in place.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum project (APP) |
|-------|----------|----------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: starts and runs retros** |
| `carol@demo.test` (Carol Contributor) | member | Contributor |
| `dave@demo.test` (Dave Viewer) | member | No role: can read |

## Demo script (web UI)

Use two browser profiles, or a normal and a private window, so two people are signed in at once.

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, then the **Retros** tab | "Retrospectives" with "No retrospectives yet" and a **Start a retro for** picker listing the sprints that have begun (Sprint 1, which is closed). Sprint 2 is planned, so it is not offered |
| 2 | Click **Start retro** | You land on **Retro: Sprint 1**, state **Collecting**, facilitator Bob. The sprint box shows its goal and numbers: committed 20 points (5 tickets), completed 13 points (4 tickets), and the scope-change banner (1 ticket added, 1 re-estimated) |
| 3 | Open the **Sprint goal** tab (added in M2; in M1 it is on the page itself). In **Sprint goal check**, pick **Partly met**, type a note, **Save goal check** | "Saved". Reload: the answer and note are still there. **Clear** removes the answer |
| 4 | As Carol, open the same retro (copy the address) | She reads the goal check and its note, but has no **Save goal check**, no **Delete retro**, and no Start retro on the Retros tab |
| 5 | As Dave | The same read-only view |
| 6 | As Bob, open **Settings**, then **Retros** | Three settings: action items due in **14** days, **3** votes per person, the pulse on. Everyone with a project role can see them |
| 7 | Change the due days to 10 and the votes to 5, **Save** | "Saved". Reload: the values stick. Carol sees the same page with the fields disabled |
| 8 | Try 0 or 91 days, or 11 votes | Refused with a message: days are 1 to 90, votes 1 to 10 |
| 9 | Go back to the retro you started in step 2 | It still has **3** votes per person: a retro keeps the budget it started with. Delete it (**Delete retro**) and start Sprint 1's retro again: it now has **5** |
| 10 | Optional: on the **Backlog** tab, **Start sprint** on Sprint 2, then open the **Board** | The sprint header (now running) has a **Retro** button that opens the Retros tab with Sprint 2 ready to start. A retro can be started for a running sprint as well as a completed one. (This changes the demo data: `make demo-down` and `make demo` / `make demo-seed` reset it.) |
| 11 | Put the settings back to 14 days and 3 votes; delete the retro | Back to the starting state |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"bob@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/projects/APP/retros
curl -b jar -X POST localhost:8080/api/v1/sprints/<sprint id>/retro
curl -b jar localhost:8080/api/v1/projects/APP/retro-settings
```

`make demo-retro` walks the whole API (who may start one, one retro per sprint, a sprint that has not started, the goal check, the settings and their limits, and a retro keeping its vote budget). The routes are under `/retros` and `/sprints/{id}/retro` in `api/openapi.yaml`.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A maintainer starts a retro for a running or completed sprint, and not for one that has not started | FR-69 | Y |
| A sprint has at most one retro; deleting it lets the sprint have another | FR-69 | Y |
| Contributors and read-only people cannot start, delete, or record the goal check; everyone signed in can read | FR-65, FR-69 | Y |
| The retro page shows the sprint's goal, committed and completed numbers, and scope change | FR-69 | Y |
| The sprint goal check (met, partly, not, with a note) is recorded, shown to everyone, and can be cleared | FR-74 | Y |
| The retro settings (due days 1 to 90, votes 1 to 10, pulse) can be read by anyone and changed by maintainers, with the limits enforced | FR-72 | Y |
| A retro keeps the vote budget it started with when the setting changes | FR-71 | Y |
| The sprint header has a Retro button; the Retros tab and the settings page are reachable from the project | FR-69 | Y |
| The migration is reversible; every new route is in the access audit and in `api/openapi.yaml` | definition of done | Y |
| `make a11y` passes with the new pages | NFR-6 | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- **No cards, voting, or actions yet** (M3 and M4). The full sprint data (burndown, time in each lane, carry-over) is M2; until then the page links to the existing sprint report.
- **No live updates yet** (M5): reload to see another person's change.
- **A retro is never closed in this milestone**; closing arrives with the actions in M4. Until then the goal check can always be changed.
- **The demo seed has no retro data**; it is added with the release milestone (M6).
