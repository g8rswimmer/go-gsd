# Phase 7 - Ticket Grooming (planning poker)

## Status

All six milestones are built (M1 to M6); each was one pull request with its own demo (`docs/demos/phase-7-m1.md` to `phase-7-m5.md`), and [demos/phase-7.md](demos/phase-7.md) is the end-to-end script. The plan below is as written before the build. What changed along the way:

- **The stream carries only "changed", with no version number.** Clients re-read the session on every event; the version column stays for debugging but nothing depends on it.
- **Presence is part of M4.** The session lists the people connected to the stream (`viewers`), which also fills in "who has not voted yet".
- **Events are batched (100 ms) and the page throttles its reads (250 ms).** A load test with 30 people voting at once found the plan's design cost N x N reads per ticket and tripped the rate limit; the two fixes brought it down by about 10x (decision P84).
- **Accepting does not use the ticket's ETag.** The latest decision wins (P82).
- **Reordering uses buttons, not drag and drop.**
- **Added in M6:** `gsd bench-live` (`make demo-bench-live`) and its place in CI and the release gate; demo seed data; Phase 7 smoke checks. Grooming-specific webhook events were not built.

## Context
go-gsd has tickets with a nullable `points` field, sprints, RBAC and notifications, but no way to estimate collaboratively. FR-63 (planning poker, real-time, post-MVP) and D25 (WebSocket) are open. This phase adds grooming sessions: a facilitator queues tickets, participants preview them and vote with a Fibonacci deck, results are revealed with stats, and the agreed points are written to the ticket.

## Decisions
- **Realtime:** SSE. The stream carries only a "version changed" event; clients refetch state via the normal authorized endpoint, so votes stay hidden until reveal (server filters per viewer). Polling fallback on stream drop. Update FR-63/D25 (WebSocket -> SSE).
- **Roles:** new `PermGroomManage` (maintainer) to create/edit sessions, add tickets, reveal, re-vote, accept points. Voting requires `PermTicketWrite` (contributor). Read-only users can watch.
- **Final points:** facilitator picks after reveal; default is the consensus value (all equal) or the average rounded to the nearest deck value. Written via `Store.UpdateTicket` so `field_changed`, `scope_changed` and webhooks apply.
- **Deck:** `?, 1, 2, 3, 5, 8, 13`. `?` is excluded from stats and shown as a count. Tickets come from the project backlog or a sprint.

## Data model (migration `00013_grooming.sql`, reversible, modeled on `00008_sprints.sql`)
- `grooming_sessions`: id, org_id, project_id (cascade), name, state (`planned|active|closed`), facilitator_id, created_at, closed_at; unique `(project_id, lower(name))`.
- `grooming_session_tickets`: session_id, ticket_id, position, state (`pending|voting|revealed|accepted|skipped`), round, final_points, accepted_by/at.
- `grooming_votes`: session_ticket_id, round, user_id, value (`?` or deck int), unique `(session_ticket_id, round, user_id)`; upsert allows changing a vote before reveal.
- `grooming_sessions.version` bumped in every mutating transaction (drives SSE).

## API (under `/api/v1`, all added to `api/openapi.yaml` and `rbac_test.go` accessRules)
- `GET/POST /projects/{key}/grooming-sessions`, `GET/PATCH/DELETE /grooming-sessions/{id}`
- `POST /grooming-sessions/{id}/tickets` (add/remove/reorder), `POST .../start`, `.../close`
- `POST .../tickets/{ticketKey}/open` (set current), `/vote` (PUT own vote), `/reveal`, `/revote` (new round), `/accept` ({points}), `/skip`
- `GET /grooming-sessions/{id}` returns per-viewer state: own vote always; others' votes only as "voted" flags until revealed. Revealed state includes stats: average, median, high, low, spread, `?` count, per-value distribution, votes by user.
- `GET /grooming-sessions/{id}/events`: SSE stream (keepalive ~15s, per-stream write deadline cleared via `http.ResponseController`, `X-Accel-Buffering: no`).

## Code layout (follow existing patterns)
- `internal/domain`: session/vote types, `ValidateVote`, deck constants, pure `Stats(votes)` (unit-tested).
- `internal/store/grooming.go`: CRUD, vote upsert, reveal, accept (calls the existing ticket update path in the same tx via `inTx`), version bump.
- `internal/httpapi/grooming.go` + `sse.go`: handlers (`loadProject`, `authorize`, `decode`, `s.fail`), in-process hub (`map[sessionID]subscribers`), publish after commit. Check `requestLogger`, `prom.instrument` and CSP/timeouts for the stream.
- `internal/auth/permission.go`: `PermGroomManage` + `minRole` entry.
- Optional `webhooks`: `grooming.*` events later (out of scope unless requested).
- `web/src/pages/Grooming*.tsx`, components (`PokerDeck`, `TicketPreview`, `VoteResults`, `ParticipantList`), route in `App.tsx` under `/p/:key`, calls and an `EventSource` hook in `api.ts`.

## Milestones
1. **M1 – Foundations:** migration, domain types/stats with unit tests, permission, store CRUD for sessions and ticket queue, session CRUD endpoints, RBAC/openapi entries, integration tests.
2. **M2 – Voting engine (polling-capable):** open ticket, vote, reveal, re-vote, stats, per-viewer hiding of votes, state endpoint. Tests prove votes are never leaked pre-reveal and non-contributors cannot vote.
3. **M3 – Accept and write-back:** accept/skip, points written through `UpdateTicket` (history, scope-change, ETag conflict handling), session summary (estimated/skipped counts).
4. **M4 – SSE:** hub, events endpoint, version bump + publish after commit, keepalive/timeouts, reconnect + resync, tests with `httptest` (concurrent clients, disconnect cleanup). Optionally LISTEN/NOTIFY note for multi-instance.
5. **M5 – UI:** session list/create, facilitator controls, ticket preview panel (description, type, assignee, comments), deck, live participant status, reveal view with stats, accept dialog, a11y pass (`make a11y`).
6. **M6 – Hardening and release:** seed data, `scripts/demo-smoke.sh` additions, `docs/demos/phase-7.md`, update `01-requirements.md` (FR-63), `04-open-questions.md` (D25), CHANGELOG, rate limits on vote/events, load test of N concurrent streams (extend `bench`), tag `demo-phase-7`.

## Risks
- Long-lived streams vs server `WriteTimeout`/proxy buffering (mitigated in M4, test through the real server).
- In-process hub is single-instance only; document and note LISTEN/NOTIFY upgrade path.
- Vote privacy: enforce at the store/handler layer, not the UI.
- Concurrent accept vs a manual ticket edit: use existing If-Match/updated_at check; surface conflicts.

## Verification
- `make test-integration` (new `phase7_test.go`: lifecycle, permissions, privacy, stats, write-back event history, SSE fan-out), `rbac_test.go` route classification and `openapi_test.go` pass.
- `make ci`, `make demo-smoke`, `make a11y`.
- Manual: run app, two browser sessions as different users, vote, confirm hidden until reveal, reveal shows stats on both instantly, accept updates the ticket's points and history.
