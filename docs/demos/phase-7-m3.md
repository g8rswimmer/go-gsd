# Demo: Phase 7, M3: accepting points

Branch `phase-7/m3-accept`. Builds on M1 and M2. After the reveal the facilitator picks the final card (the statistics suggest one) and accepts it; the points are written to the ticket in the same transaction, as an ordinary points edit, so ticket history, sprint scope-change tracking, and webhooks all apply. Tickets can be skipped and opened again later. The session shows how many tickets were accepted and skipped and the total accepted points.

Requirements covered: FR-63 (write-back), FR-64 (an estimate change in a running sprint is still a scope change), FR-65.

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
| 1 | As Bob, check the ticket that was just voted on | It has no estimate yet |
| 2 | Carol tries to accept 5; Bob tries to accept 4 | 403 for Carol (maintainer only); 400 for 4 (not on the deck) |
| 3 | Bob accepts 5 | The queue entry is `accepted` with final points 5; the session shows 1 accepted and 5 accepted points |
| 4 | Read the ticket and its history | The ticket now has 5 points and the history has a points change made by Bob |
| 5 | Bob opens another ticket and skips it | State `skipped`, counted in the session, and the ticket keeps its points (none) |
| 6 | Bob opens the skipped ticket again | A fresh round (round 2). An accepted ticket can be re-estimated the same way and its points are replaced |
| 7 | Close and delete the session | Closed sessions take no more votes; a session that is not running can be deleted |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| Accepting writes the points to the ticket, in one transaction with the queue update | FR-63 | Y |
| The change appears in ticket history like any points edit, and flags scope change in a running sprint | FR-64 | Y |
| Only a revealed ticket can be accepted, only with a deck card, and only by a maintainer | FR-63, FR-65 | Y |
| A ticket can be skipped and opened again; an accepted ticket can be re-estimated | FR-63 | Y |
| The session reports accepted count, skipped count, and accepted points | FR-63 | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- Accepting overwrites the ticket's points without checking whether someone edited the ticket since it was queued; the most recent decision wins.
- No live updates yet (M4) and no screens (M5).
- The demo seed has no grooming data yet (M6).
