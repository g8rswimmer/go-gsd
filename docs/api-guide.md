# API guide

The REST API is versioned under `/api/v1` and described endpoint by endpoint in [`api/openapi.yaml`](../api/openapi.yaml) (OpenAPI 3.0). A test fails the build if that file and the server's routes disagree, so it is the complete list. This guide covers what the spec does not say once: how to sign in, what the errors look like, paging, concurrent edits, limits, and a few worked examples.

Everything the web UI does goes through this API, so anything you can click you can script.

## Conventions

- **Base URL:** `https://<your host>/api/v1`. Bodies are JSON (`Content-Type: application/json`); unknown fields are rejected with 400, which catches typos.
- **Times** are RFC 3339 in UTC. **Dates** (due dates, sprint dates) are `YYYY-MM-DD`.
- **Ticket keys** look like `GSD-42`: the project key, a dash, and a number that is never reused. Most ticket routes take the key in the path: `/tickets/GSD-42`.
- **Reads are open, writes need a role.** Any signed-in person can read every project. Changing one needs a project role (contributor, maintainer, project admin) or being an organization admin. A request that lacks it gets `403`.

## Signing in

There are two ways to authenticate, for two kinds of caller.

**People and scripts acting as a person** use a session cookie:

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"..."}' \
  https://gsd.example.com/api/v1/auth/login
curl -b jar https://gsd.example.com/api/v1/me
```

The cookie (`gsd_session`) lasts 7 days. Changing your password, or an administrator resetting it or disabling your account, ends your other sessions at once. Requests that change data and carry an `Origin` header must name the same host as the request, which blocks cross-site requests from browsers; `curl` and servers send no `Origin` and are unaffected.

**Systems that only create tickets** (monitors, CI, support forms) use an **intake token**: a project admin creates one under the project's *Settings → Integrations*, shown once, and the system sends it as a bearer token to one endpoint:

```sh
curl -X POST https://gsd.example.com/api/v1/intake/tickets \
  -H 'Authorization: Bearer gsdi_...' -H 'Content-Type: application/json' \
  -d '{"title":"Checkout 500s","type":"bug","priority":"high","dedupe_key":"checkout-500"}'
```

A token belongs to one project and can do nothing else. With a `dedupe_key`, a repeat while the first ticket is still open either returns it (`"on_duplicate":"skip"`, the default) or adds an occurrence and a comment (`"group"`).

GitHub's webhook endpoint (`/integrations/github/webhook`) is a third door, authenticated by GitHub's HMAC signature; see the [install guide](install-guide.md#connecting-github-optional).

## Errors

Errors are [RFC 7807](https://www.rfc-editor.org/rfc/rfc7807) problem documents:

```json
{"type":"about:blank","title":"Forbidden","status":403,"detail":"you do not have permission to do this in project GSD"}
```

| Status | Meaning |
|--------|---------|
| 400 | The request is malformed or breaks a rule; `detail` says which. |
| 401 | No valid session (or token). Sign in again. |
| 403 | Signed in, but not allowed to do this. |
| 404 | There is no such thing, or (for a few settings routes) you may not know whether there is. |
| 409 | A conflict: a name already taken, or a workflow that forbids the move you asked for (`detail` says which transition). |
| 412 | An edit raced someone else's (see below). |
| 429 | Too many requests (see below). Wait `Retry-After` seconds. |
| 5xx | The server's fault. The `request_id` in its log (and the `X-Request-Id` response header) identifies the request. |

## Paging

List routes that can be long take `limit` (at most 200 unless the spec says otherwise) and return `next_cursor`. Pass it back as `after` to get the next page; `null` means you have everything.

```sh
curl -b jar 'https://gsd.example.com/api/v1/projects/GSD/tickets?status_id=3&limit=100'
curl -b jar 'https://gsd.example.com/api/v1/projects/GSD/tickets?status_id=3&limit=100&after=41'
```

Ticket lists filter by `status_id`, `assignee_id`, `type`, `label`, `component_id`, `q` (text in the title and description), `epic`, `due` and `resolved`; see the spec for the values. The backlog pages with `after_rank` instead, because its order is the team's ranking, not creation time.

## Editing a ticket without overwriting someone else

`GET /tickets/{key}` returns an `ETag`. Send it back as `If-Match` when you `PATCH`; if the ticket changed in between, you get `412` instead of silently replacing the other person's edit. Re-read, reapply your change, and retry. Without `If-Match` the edit is applied as sent.

```sh
etag=$(curl -sD- -o /dev/null -b jar .../tickets/GSD-42 | awk -F': ' 'tolower($1)=="etag"{print $2}' | tr -d '\r')
curl -b jar -X PATCH -H "If-Match: $etag" -H 'Content-Type: application/json' -d '{"points":5}' .../tickets/GSD-42
```

## Moving work

```sh
curl -b jar -X POST .../tickets/GSD-42/transition -d '{"status_id":4}'    # 409 if the workflow forbids it
curl -b jar -X POST .../tickets/GSD-42/rank -d '{"before":"GSD-17"}'      # reorder the backlog or a sprint
curl -b jar -X POST .../tickets/GSD-42/rank -d '{"sprint_id":9}'          # move it into a sprint
```

Moving a ticket into or out of a running sprint is allowed and recorded as a scope change.

## Reports

`/metrics/*` returns the data behind each report: `cycle-time`, `lead-time`, `throughput`, `cfd`, `time-in-status`, `created-vs-resolved`, `age`, `workload`, `velocity`, `completion-rate`, and `deferrals`. They take `project` (repeatable), `team`, `type`, and a date range `from`/`to` (at most 366 days; the default is 12 weeks).

```sh
curl -b jar 'https://gsd.example.com/api/v1/metrics/cycle-time?project=GSD&from=2026-09-01&to=2026-11-30'
```

Reports replay a project's history, which takes a few hundred milliseconds on a large project. So the server computes only a few at a time, and reuses an identical report for up to 30 seconds (`GSD_REPORT_CACHE`) until anything is changed through that server, after which the next request computes it afresh. A change made through a *different* server instance of the same installation can take up to 30 seconds to show.

## Limits

| Limit | Value | Applies to |
|-------|-------|------------|
| Failed sign-ins | 10 per account and 40 per client address, per 15 minutes | `POST /auth/login`. Only failures count. |
| Rejected intake tokens and webhook signatures | 20 per client address per minute | `/intake/tickets`, `/integrations/github/webhook` |
| Intake volume | a burst of 30, then 2 per second, per token | `/intake/tickets` |
| API use | 1200 requests a minute per signed-in person (adjustable) | everything behind sign-in |
| Request body | 1 MiB (5 MiB for the GitHub webhook) | all |

A `429` carries a `Retry-After` header in seconds. An operator can change or turn off the limits: see the [operator guide](operator-guide.md#configuration).

## Outbound webhooks

A project admin can add an endpoint under *Settings → Integrations* to be told about changes. Each delivery is a `POST` of a JSON body with these headers:

| Header | Value |
|--------|-------|
| `X-GSD-Event` | `ticket.created`, `ticket.updated`, `ticket.status_changed`, `ticket.commented`, `ticket.scope_changed`, or `ticket.linked` (the endpoint chooses which it receives) |
| `X-GSD-Delivery` | The delivery's id, the same on every retry of it. Deliveries are at-least-once: **de-duplicate on this**. |
| `X-GSD-Timestamp` | When this attempt was made, in Unix seconds. Reject old ones to stop replays. |
| `X-GSD-Signature` | `sha256=` and the hex HMAC-SHA256 of the raw body, keyed with the endpoint's secret (shown once, at creation). |

Verify the signature before trusting a delivery:

```python
import hmac, hashlib
expected = "sha256=" + hmac.new(secret.encode(), raw_body, hashlib.sha256).hexdigest()
ok = hmac.compare_digest(expected, request.headers["X-GSD-Signature"])
```

A delivery that does not get a `2xx` answer within 10 seconds is retried after 30 seconds, 2 minutes, 10 minutes, 1 hour, and 6 hours, then marked failed; a failed one can be sent again from the delivery log. Redirects are not followed, and endpoints on private networks are refused unless the operator allows them (`GSD_WEBHOOK_ALLOW_PRIVATE`).

## Grooming sessions and live updates

A grooming session is planning poker for a project's tickets. The routes are under `/projects/{key}/grooming-sessions` and `/grooming-sessions/{id}` in [openapi.yaml](../api/openapi.yaml). In short:

- A **maintainer** creates a session, queues tickets (`POST .../tickets`), starts it, opens one ticket at a time (`.../tickets/{key}/open`), reveals the votes, and **accepts** a card (`.../accept` with `{"points": 5}`), which writes the points to the ticket. A **contributor** votes with `PUT .../tickets/{key}/vote` and `{"points": 5}` or `{"unsure": true}`. Everyone signed in can read.
- The deck is `?` (send `unsure`), 1, 2, 3, 5, 8, 13. `?` votes are counted but left out of the average, median, low, high, and spread.
- `GET /grooming-sessions/{id}` returns the queue and the open round **as the caller may see it**: your own card always, other people's only after the reveal (until then, just that they have voted). Its `viewers` lists the people connected to the live stream.
- Every action answers with the same session body, so a client can show the result without a second request.

### The live stream

`GET /grooming-sessions/{id}/events` is a Server-Sent Events stream (`text/event-stream`). It sends a `changed` event when it opens and whenever the session changes or someone joins or leaves; a burst of changes (a room voting at once) arrives as one event. **The event carries no data.** On `changed`, read the session again with the endpoint above, so what you may see is decided in one place. Pace those reads (the web page waits at least 250 ms between them), and if the stream drops, poll the session every few seconds until it returns; a browser's `EventSource` reconnects by itself.

A comment line (`: keepalive`) is sent every 15 seconds. One person can hold at most 10 streams (the eleventh gets `429`). The stream needs your session cookie, so a browser's `EventSource` works as is; other clients send the cookie they got from `POST /auth/login`.

## Retrospectives

A retro is one sprint's look back. Routes: `/projects/{key}/retros`, `/sprints/{id}/retro`, `/retros/{id}` and what hangs off it, all in [openapi.yaml](../api/openapi.yaml). In short:

- A **maintainer** starts a retro for a sprint that has begun (`POST /sprints/{id}/retro`; one per sprint), reveals the cards (`POST .../reveal`), merges cards, makes **actions** (`POST .../actions`), and closes it (`POST .../close`). A **contributor** writes cards (`POST .../cards`), spends dots (`PUT .../votes/{cardID}`), and gives a pulse score (`PUT .../pulse`). Everyone signed in can read.
- `GET /retros/{id}/board` returns the cards **as the caller may see them**: before the reveal only your own, with a count per column; after it every card with its author. A card of someone else's before the reveal answers `404`, so its existence is not confirmed. The pulse is never returned per person, and its average only once 3 people have answered. Its `viewers` lists the people connected to the live stream.
- An action is an ordinary ticket (label `retro`) with a required `assignee_id` and a due date (the request's, else today plus the project's `action_due_days`). `GET .../previous-actions` is the review of the project's previous retro.
- `GET /retros/{id}/data` is the sprint's numbers, worked out live until the retro closes and frozen then.
- `GET /projects/{key}/retro-trends` reads the project's retros together: the most recent 12 (oldest first) with how their actions stand, the pulse average, and say/do and carry-over; the follow-through over every action; and the topics that returned in two or more retros. It is all aggregate: no author, no score.
- `GET /retros/{id}/events` is a Server-Sent Events stream like grooming's (see above): `changed` on connect and on any change, no data in it, the same pacing and the same limit of 10 streams per person, shared with grooming.

## Versioning

The API is `v1`. Within `v1`, new fields and new routes can appear; fields and routes are not removed or repurposed, so ignore fields you do not know. A breaking change would be a `v2` alongside `v1`.
