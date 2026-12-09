# Demo: Phase 7, M2: voting

Branch `phase-7/m2-voting`. Builds on M1. The facilitator opens one ticket at a time; participants vote with the deck (`?`, 1, 2, 3, 5, 8, 13) and can change their card until the reveal; the facilitator reveals everyone's cards with the average, median, low, high, spread, and a suggested card; a re-vote starts a new round.

Requirements covered: FR-63 (voting, reveal, and statistics).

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
| 1 | As Bob, open a ticket in the active session | State `voting`, round 1 |
| 2 | Carol votes 5, then tries 4; Dave tries to vote | 4 is refused (not on the deck, 400); Dave gets 403 (voting needs contributor) |
| 3 | Bob votes 8, Alice votes `?`, Carol changes her card to 3 | All accepted; each person has one card per round |
| 4 | Read the session as Carol, then as Dave | Carol sees her own card and only "has voted" for the others; Dave sees no cards at all. The reveal has not happened |
| 5 | Carol tries to reveal | 403: only a maintainer reveals |
| 6 | Bob reveals | Everyone's cards are shown. Statistics: 2 numeric cards and 1 `?`, average 5.5, low 3, high 8, no consensus, suggested card 5 |
| 7 | Carol tries to vote again | 400: a revealed round takes no more votes |
| 8 | Bob calls a re-vote; Carol and Bob both vote 5; Bob reveals | Round 2, a clean slate. Consensus is true and the suggested card is 5. Round 1's votes are kept |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| One ticket at a time is open; opening another puts the first back in the queue with its votes kept | FR-63 | Y |
| Cards are hidden from everyone but their owner until the reveal, for every role | FR-63 | Y |
| Voting needs contributor; opening, revealing, and re-voting need maintainer | FR-65 | Y |
| A card can be changed until the reveal; only deck values are accepted | FR-63 | Y |
| `?` votes are counted but excluded from the average, median, low, high, and spread | FR-63 | Y |
| A re-vote starts a new round; earlier rounds are kept | FR-63 | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- The final points are not written to the ticket yet (M3).
- "Who has not voted yet" needs presence tracking, which comes with live updates (M4); the response lists only people who have voted.
- Clients must refresh to see changes until M4; there are no screens until M5.
