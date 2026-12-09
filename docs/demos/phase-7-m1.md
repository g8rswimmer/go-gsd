# Demo: Phase 7, M1: grooming sessions and the ticket queue

Branch `phase-7/m1-foundations`. Delivers the first slice of ticket grooming (planning poker): a maintainer creates a grooming session for a project, queues the tickets to be groomed, previews them, reorders and removes them, and starts the session. It also adds the plan itself (`docs/06-grooming-plan.md`), the migration for the whole feature (sessions, queue, votes), the new `PermGroomManage` permission, and the vote statistics code that later milestones use.

Requirements covered: FR-63 (queue and preview part), FR-65 for who may run a session.

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-grooming
```

`make demo-grooming` runs `scripts/demo-grooming.sh`: a narrated, self-checking walk through this milestone's API against the running stack (`GSD_URL` overrides `http://localhost:8080`). It creates a scratch session and three scratch tickets in **Mobile App (APP)** and removes them when it finishes, so it can be re-run. There is no screen for grooming yet; the UI arrives in M5, so this milestone is shown through the API.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum project (APP) |
|-------|----------|----------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: runs grooming sessions** |
| `carol@demo.test` (Carol Contributor) | member | Contributor: can vote, cannot run a session |
| `dave@demo.test` (Dave Viewer) | member | No role: read-only |

## Demo script (API)

The script prints each step as it checks it. By hand, sign in with `curl -c jar -H 'Content-Type: application/json' -d '{"email":"bob@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login` and use `-b jar`; the routes are in `api/openapi.yaml` under `/grooming-sessions`.

| # | Step | Expected |
|---|------|----------|
| 1 | Sign in as Carol or Dave and try to create a session in APP | Refused with 403: only maintainers and up run sessions |
| 2 | As Bob, create a session | 201, state `planned`, Bob as facilitator. A second session whose name differs only by case is refused with 409 |
| 3 | Try to start the empty session | 400: add at least one ticket first |
| 4 | Queue three tickets, one of them listed twice | 200; the queue holds three. Each queue entry carries the ticket's title, description, type, and current points, which is what the preview shows |
| 5 | Move the last ticket to position 1, then remove the middle one | The order follows; positions stay 1, 2, ... A ticket key from another project is refused |
| 6 | As Dave, read the session; as Carol, try to rename it | Reading works for everyone signed in; changing needs a maintainer (403) |
| 7 | As Bob, rename it and start it | The session becomes `active`; a started session cannot start again |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A maintainer can create, rename, start, close, and delete a session; contributors and read-only people cannot | FR-63, FR-65 | Y |
| Tickets of the project can be queued, reordered, and removed; duplicates and foreign tickets are refused | FR-63 | Y |
| The queue shows each ticket's title, description, type, and current points for preview | FR-63 | Y |
| Anyone signed in can view a session | FR-65 | Y |
| The migration is reversible; every new route is in the access audit and in `api/openapi.yaml` | definition of done | Y |
| Vote statistics (average, median, low, high, spread, ? count, suggested card) are unit tested | FR-63 | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- No voting yet: opening a ticket, voting, and the reveal arrive in M2; writing the points to the ticket in M3.
- No live updates (M4) and no screens (M5).
- The demo seed has no grooming data yet; it is added with the release milestone (M6).
