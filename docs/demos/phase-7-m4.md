# Demo: Phase 7, M4: live updates

Branch `phase-7/m4-sse`. Builds on M1 to M3. Each session has a live stream (Server-Sent Events) that tells everyone watching when something changed, so a screen can refresh at once instead of polling. The stream carries no votes: it only says "changed", and the client refetches the session, where each person is shown only what they may see (their own card until the reveal). It also reports who is watching, so a facilitator can tell who has joined.

Requirements covered: FR-63 (real-time voting; the plan chose SSE over WebSocket, decision D25).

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
| 1 | Carol and Dave each open the session's event stream | Each gets a `changed` event at once, so a reconnecting client resyncs. Opening an unknown session gives 404; signed-out callers get 401 |
| 2 | As Bob, read the session | `viewers` lists Carol and Dave, the people connected to the stream right now |
| 3 | Run the voting and accept steps from M2 and M3 | Every change (a join, opening a ticket, each vote, the reveal, a re-vote, accept, skip) sends `changed` to every stream; a burst of changes may arrive as one event |
| 4 | Look at what a stream sent | No card and no point value appears in any stream; clients refetch the session to see what they are allowed to see |
| 5 | Close both streams and read the session again | `viewers` is empty; people leaving is announced to the others |
| 6 | Open 11 streams as one person | The 11th is refused with 429; other people are unaffected (the limit is 10 per person) |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A change by anyone reaches every open stream for that session | FR-63 | Y |
| The stream carries no votes; hiding cards until the reveal is still decided by the session endpoint | FR-63 | Y |
| Joining and leaving are announced, and `viewers` lists who is connected | FR-63 | Y |
| A stream outlives the server's 60 second write timeout (keepalive every 15 seconds) and ends cleanly on shutdown | operations | Y |
| One person can hold at most 10 streams; streams do not count in the latency metrics | operations | Y |
| The stream route is in the access audit (signed-in people only) and in `api/openapi.yaml` | definition of done | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- The hub lives in the server process, so live updates work for a single instance. Running several instances would need a shared channel (for example Postgres LISTEN/NOTIFY); the operator guide says so.
- A reverse proxy must not buffer the stream (the server sends `X-Accel-Buffering: no` for nginx) and must allow long idle connections.
- Browsers allow about 6 connections per site over HTTP/1.1, so many tabs on one session can queue; HTTP/2 does not have this limit.
- There are no screens yet (M5). The M5 screen falls back to polling if the stream drops.
