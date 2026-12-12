# Operator guide

For whoever keeps a go-gsd installation running. To install it, start with the [install guide](install-guide.md). For people using the API, see the [API guide](api-guide.md).

Contents: [What runs](#what-runs) · [Configuration](#configuration) · [Commands](#commands) · [Security](#security) · [Backups](#backups-and-restore) · [Upgrading](#upgrading) · [Monitoring](#monitoring) · [Performance](#performance) · [Accessibility](#accessibility) · [Troubleshooting](#troubleshooting)

## What runs

One Go binary, `gsd`, and one PostgreSQL database.

- The binary serves the web UI (built in), the REST API, and the health and metrics endpoints on one port, and runs the **background worker** in the same process: outbound webhook delivery with retries, and the hourly reminders and escalations. Several instances can share one database; the worker's queue is in Postgres and an instance takes work with `SKIP LOCKED`, so no job runs twice at once.
- PostgreSQL holds everything. There is no other state: no cache to warm, no files to back up besides the database, and the only secret that lives outside it is `GSD_SECRET_KEY`.
- An installation is **one organization**. People, teams, projects, and tickets all belong to it.

## Configuration

All configuration is environment variables. A value that is present but not valid stops the server at start with the variable's name, rather than being ignored.

| Variable | Default | Meaning |
|----------|---------|---------|
| `GSD_DATABASE_URL` | *(required)* | Postgres connection string, e.g. `postgres://gsd:pw@db:5432/gsd?sslmode=require`. |
| `GSD_ADDR` | `:8080` | Address to listen on. |
| `GSD_AUTO_MIGRATE` | `false` | Apply database migrations at start. Turn on for single-instance installs; with several instances, run `gsd migrate` once instead. |
| `GSD_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error`. Logs are JSON, one line per request. |
| `GSD_DEFAULT_ORG` | `default` | Name of the organization created on first start. |
| `GSD_ADMIN_EMAIL`, `GSD_ADMIN_PASSWORD` | unset | Create this administrator at start if the email has no account. Both or neither. Password at least 12 characters. |
| `GSD_COOKIE_SECURE` | `false` | Mark session cookies `Secure` and send HSTS. **Set `true` whenever the site is served over HTTPS.** The server logs a warning at start if it is off. |
| `GSD_TRUST_PROXY` | `false` | Take the client address from the last `X-Forwarded-For` entry. Set only behind exactly one reverse proxy. |
| `GSD_RATE_LIMIT` | `true` | The limits described under [Security](#rate-limits). `false` turns them all off. |
| `GSD_RATE_LIMIT_API_PER_MINUTE` | `1200` | Requests per signed-in person per minute; `0` for no cap. The other limits are fixed. |
| `GSD_SECRET_KEY` | unset | Base64 of 32 random bytes (`openssl rand -base64 32`). Encrypts outbound-webhook signing secrets; webhooks cannot be added without it. **Back it up with the database.** |
| `GSD_GITHUB_WEBHOOK_SECRET` | unset | The secret GitHub signs deliveries with. The GitHub endpoint answers 503 without it. |
| `GSD_WEBHOOK_ALLOW_PRIVATE` | `false` | Let outbound webhooks reach private, loopback, and link-local addresses. Off, so that a webhook cannot be aimed at your internal network. |
| `GSD_DISABLE_WORKER` | `false` | Do not run the background worker in this instance (for an instance that should only serve requests). At least one instance must run it. |
| `GSD_REMINDER_INTERVAL` | `1h` | How often due and overdue reminders are sent (at least `1m`). People still get at most one digest a day. |
| `GSD_ESCALATE_AFTER_DAYS` | `3` | How many days overdue before the project's maintainers are told. |
| `GSD_REPORT_CACHE` | `30s` | How long an identical report is reused (`0` to compute each one afresh). Any change made through the server invalidates it. |
| `GSD_METRICS_TOKEN` | unset | Serves `/metrics` to callers presenting it as a bearer token (16+ characters). Off without it. |

Used only by the compose files and the command-line tools: `GSD_PORT` and `GSD_VERSION` (the demo's port and image tag), `GSD_URL` (where `gsd replay` and `gsd bench` send requests), `GSD_PASSWD_EMAIL` and `GSD_NEW_PASSWORD` (for `gsd passwd`).

## Commands

`gsd` takes a command as its first argument; with none it serves.

| Command | What it does |
|---------|--------------|
| `serve` | Run the server (the default). |
| `migrate` | Apply pending migrations and exit. |
| `passwd` | Reset a password from the server, end that person's sessions, and re-enable the account. The email and new password come from `GSD_PASSWD_EMAIL` and `GSD_NEW_PASSWORD`, so neither is in a process list. This is the way back in if every administrator is locked out. |
| `healthcheck` | Exit 0 if a server on this machine answers `/healthz`. The container image uses it as its `HEALTHCHECK`. |
| `seed` | Load the demo organization into an empty database. **Not for production.** |
| `seed-load` | Add a `LOAD` project of 50,000 tickets (`--tickets N`) for performance testing. **Not for production.** |
| `bench` | Measure a running server with simulated people (see [Performance](#performance)). |
| `bench-live` | Measure how fast grooming and retro changes reach people's live streams (`--target grooming` or `retro`) (see [Grooming live updates](#live-updates-grooming-and-retros)). |
| `replay`, `receive` | The GitHub and webhook demo helpers. |

In a container, `docker compose run --rm app <command>`.

## Security

### What protects what

- **Sign-in.** Passwords are stored as argon2id hashes. A wrong password and an unknown email give the same answer in the same time. Sessions are random 256-bit tokens in an `HttpOnly`, `SameSite=Lax` cookie, stored only as SHA-256 hashes, valid 7 days. A password change or reset, and disabling an account, end the sessions involved.
- **Who can do what.** Everyone signed in can read every project; changing one needs a project role, and the people and teams screens need an organization admin. Every route is classified in `internal/httpapi/rbac_test.go`, and a test checks each one, for each role, in both directions: refused below its level, allowed at it. A new route without a classification fails the build.
- **Cross-site requests.** `SameSite=Lax` cookies plus refusing changes whose `Origin` names another host. This is why a proxy must pass the original `Host` header.
- **The web UI.** A Content-Security-Policy that allows only this server's scripts (no inline scripts, no `eval`), no framing (`frame-ancestors 'none'`, `X-Frame-Options: DENY`), `nosniff`, a same-origin referrer policy, and HSTS when `GSD_COOKIE_SECURE` is on. Styles allow inline attributes, because the charts size themselves with them. API answers are `no-store`.
- **Secrets.** Outbound-webhook signing secrets are encrypted with AES-256-GCM under `GSD_SECRET_KEY` and shown once; intake tokens are stored only as SHA-256 hashes and shown once; the GitHub secret is only in the environment.
- **Outbound webhooks cannot reach your network.** The address is checked on the connection about to be made, after DNS, so a hostname that resolves to a private, loopback, link-local (cloud metadata), or CGNAT address is refused, redirects are not followed, and proxies are ignored. `GSD_WEBHOOK_ALLOW_PRIVATE` lifts this.
- **Dependencies** are scanned: `govulncheck` finds nothing in the Go modules and `npm audit` finds nothing in the web or audit-tool packages as of v0.1.0. Run both before upgrading a release; the Go toolchain version in `go.mod` is the one that carries the standard-library fixes.

### Rate limits

All are per client address, which is why `GSD_TRUST_PROXY` matters behind a proxy.

| Limit | Value |
|-------|-------|
| Failed sign-ins | 10 per account and 40 per address, per 15 minutes. Only failures count, and a good sign-in clears the account's count. A locked account answers 429 even to the right password, until the window passes. |
| Rejected intake tokens, bad GitHub signatures | 20 per address per minute |
| Intake volume | burst of 30, then 2 per second, per token |
| API use | 1200 per minute per signed-in person (`GSD_RATE_LIMIT_API_PER_MINUTE`) |

The counters are in memory per instance: a restart clears them, and with several instances each counts separately. A determined attacker who controls many addresses can still guess slowly at one account; the account limit keeps that slow, at the price that someone can deliberately lock a colleague out for up to 15 minutes. If that matters to you, make the passwords long (they must be at least 12 characters) and watch the `429` rate in the metrics.

### A hardening checklist

- [ ] Served over HTTPS, with `GSD_COOKIE_SECURE=true`.
- [ ] The proxy passes `Host`, and `GSD_TRUST_PROXY=true` only if exactly one proxy is in front.
- [ ] The database is not reachable from outside the host (the compose file publishes no database port).
- [ ] `GSD_SECRET_KEY` and the database are backed up, in different places.
- [ ] At least two administrators, and `GSD_ADMIN_PASSWORD` removed from the environment after first start (it is only used when the account does not exist).
- [ ] `/metrics` is off, or has a token and is reachable only from your collector.
- [ ] Someone watches the logs for `level":"ERROR"` and for a sudden rise of `429` and `401`.

### Known limits

- No SSO or two-factor sign-in (post-MVP).
- Passwords are set by an administrator and passed on by hand; there is no email, so no invitation or reset links.
- Admin actions (password resets, disabling) are written to the server log, not to an in-app audit trail.
- Sessions cannot be listed or revoked one by one; changing the password ends all the others.
- Webhook and delivery records are kept two weeks.

## Backups and restore

Everything is in Postgres. Back up the database, and keep `GSD_SECRET_KEY` with it (stored separately: the key plus the dump is everything an attacker needs for the webhook secrets).

```sh
# A dump you can restore anywhere (compose install):
docker compose exec -T db pg_dump -U gsd -d gsd --format=custom > gsd-$(date +%F).dump

# Restore into an empty database (here a scratch one, to prove the backup works):
docker compose exec -T db createdb -U gsd gsd_restore
docker compose exec -T db pg_restore -U gsd -d gsd_restore --no-owner < gsd-2026-12-07.dump
```

To restore for real: stop the app, drop and recreate the `gsd` database, `pg_restore` into it, start the app. Do a restore into a scratch database every so often: a backup you have never restored is a hope, not a backup. How often to back up is how much work you can afford to lose; a nightly dump suits most teams, and Postgres's continuous archiving (WAL) gives point-in-time recovery if you need it.

## Upgrading

1. Read the release notes in [CHANGELOG.md](../CHANGELOG.md).
2. Back up (above).
3. Pull the new image and start it. Migrations run at start with `GSD_AUTO_MIGRATE=true`; with several instances, stop them, run `gsd migrate` once, then start them.
4. Check `/readyz` and the version at `/api/v1/version`.

Migrations only go forward. To go back, stop the app, restore the backup, and start the older image. The schema changes in a release are listed in its notes.

## Monitoring

| Endpoint | Use |
|----------|-----|
| `GET /healthz` | The process is up. For a container or load-balancer liveness check. |
| `GET /readyz` | The process can reach the database (503 if not). For readiness. |
| `GET /metrics` | Prometheus text format; needs `GSD_METRICS_TOKEN`. |

`/metrics` exposes:

| Metric | Meaning |
|--------|---------|
| `gsd_http_requests_total{method,route,status}` | Requests by route *pattern* (so `/tickets/{ticketKey}`, not one series per ticket). |
| `gsd_http_request_duration_seconds` | A histogram per route. |
| `gsd_http_requests_in_flight` | Requests being served now. |
| `gsd_jobs{state}` | Background jobs pending, running, or failed. A `pending` count that keeps growing means the worker is not keeping up or is not running. |
| `gsd_db_connections{state}` | Connections in use, idle, and the pool maximum. In use near the maximum means requests are waiting for the database. |
| `gsd_build_info{version}`, `gsd_start_time_seconds` | What is running, and since when. |

A starting set of alerts:

- `/readyz` failing for 2 minutes.
- `rate(gsd_http_requests_total{status=~"5.."}[5m])` above zero for 10 minutes.
- `histogram_quantile(0.95, sum by (le) (rate(gsd_http_request_duration_seconds_bucket{route=~"/boards/.*|/tickets/.*"}[5m])))` above 0.2.
- `gsd_jobs{state="pending"}` above 100 for 15 minutes.
- `rate(gsd_http_requests_total{status="429"}[5m])` far above its normal.

Logs are JSON on standard error: one `request` line per request with `method`, `path`, `status`, `duration`, and `request_id` (the same id is in the `X-Request-Id` response header, so a user's report can be matched to a line). Errors that are the server's fault are logged with the cause; the user sees only "internal error".

## Live updates (grooming sessions)

Grooming sessions and retros push changes to open pages over Server-Sent Events (`GET /api/v1/grooming-sessions/{id}/events` and `GET /api/v1/retros/{id}/events`). Both share one hub, and the limits below count both. Each stream is one long-lived HTTP request, so:

- **Reverse proxy:** do not buffer or time out the stream. The server sends `X-Accel-Buffering: no` (nginx honors it) and a keepalive comment every 15 seconds; keep the proxy's read timeout above that (nginx `proxy_read_timeout` of at least 60s) and do not compress `text/event-stream`.
- **Write timeout:** the server's 60 second write timeout is lifted for these streams only.
- **Batching:** a stream waits 100 ms after a change before telling its viewer, so a room voting at once costs one or two reads per person instead of one per vote. A change therefore reaches a viewer in about 110 ms.
- **Limits:** one person may hold 10 streams; an 11th gets 429. Streams are left out of `gsd_http_request_duration_seconds`, since their length is the viewer's, but they do count in `gsd_http_requests_in_flight`.
- **Shutdown:** streams are ended first, so a restart does not wait on them; clients reconnect on their own.
- **One instance only:** the list of who is watching and the change fan-out live in the server's memory. Running several instances behind a balancer would need a shared channel (for example Postgres LISTEN/NOTIFY) first; until then, pages on another instance only update when they refetch.

## Performance

The target (NFR-1): board interactions at the 95th percentile under **200 ms with 50,000 tickets and tens of concurrent people**. That holds on a host with 4 or more CPUs (see [Sizing](#sizing)). It is checked with two tools that ship in the binary, so you can repeat it on your own hardware:

```sh
make demo-load     # a LOAD project: 50,000 tickets, ~230,000 events, 26 closed sprints, a running one
make demo-bench    # 30 simulated people for 30 seconds; fails if board p95 is over 200 ms
                   # (USERS=10 BOARD_P95=500ms make demo-bench for a smaller host)
```

(Without the demo stack: `gsd seed-load`, then `gsd bench --url https://your-host`. Never load test data into a production database.)

The simulated people each pause about 300 ms between actions and mix what a team does: opening the Kanban and sprint boards and the planning view, moving cards and re-ranking, listing, filtering and searching tickets, opening tickets with their history and comments, loading every report, and creating tickets and comments. "Board interactions" are the five that drag-and-drop and board pages make: the two board views, the planning view, moving a card, and re-ranking. The `LOAD` data is deterministic, so two runs on two machines see the same project.

### Results at v0.1.0

Measured with `make demo-bench` on a developer laptop (8 CPUs) running the demo stack in Docker: the app and Postgres 17 (stock configuration) in containers, the benchmark in a third container, all sharing the same CPUs. 50,000 tickets, 30 simulated people, 30 seconds, no errors:

| Call | Requests | p50 | p95 | p99 |
|------|---------:|----:|----:|----:|
| **Board interactions (target: p95 under 200 ms)** | 956 | 23.4 ms | **86.2 ms** | 155.2 ms |
| &nbsp;&nbsp;Kanban board | 241 | 25.1 ms | 53.6 ms | 155.2 ms |
| &nbsp;&nbsp;Sprint board | 246 | 26.8 ms | 49.5 ms | 77.2 ms |
| &nbsp;&nbsp;Backlog and sprint planning | 156 | 69.7 ms | 154.6 ms | 335.5 ms |
| &nbsp;&nbsp;Move a card | 213 | 3.6 ms | 14.8 ms | 44.5 ms |
| &nbsp;&nbsp;Re-rank a ticket | 100 | 4.8 ms | 20.1 ms | 45.4 ms |
| Open a ticket / its history / its comments | 435 | 1.5-1.7 ms | 8-10 ms | 15-48 ms |
| Filtered list, by assignee, text search | 404 | 7-16 ms | 29-34 ms | 35-67 ms |
| Create a ticket, add a comment | 150 | 3-4 ms | 10-14 ms | 28-80 ms |
| Sprint progress | 43 | 49.6 ms | 93.0 ms | 157.6 ms |
| Reports (seven kinds, in this deliberately report-heavy mix) | 286 | 0.65-0.83 s | 0.96-1.16 s | 0.98-1.34 s |
| **All calls** | 2,274 (76/s) | 17.4 ms | 813 ms | 1,026 ms |

The reports line is the honest weak spot. In this mix a simulated person opens a report about one action in nine, which is far more than a real team does, and they queue behind the two-at-a-time limit; one person opening a report alone gets it in 200 to 400 ms. The limit is what keeps the boards at 25 ms while they wait.

Before the work described below, the same test (with the app run directly on the same laptop rather than in a container) gave board interactions a 95th percentile of **2.0 seconds** (Kanban board 2.2 s, planning 1.6 s, sprint board 1.3 s, moving a card 0.56 s) and everything else was slow with them, because the heavy calls kept the CPUs busy. Loading the `LOAD` project takes under two minutes in the container (about 20 seconds directly against a local Postgres).

CI and the release gate run the same test with 10 people and a coarse 2 s limit. A GitHub runner has about 2 slow shared CPUs (loading the 50,000 tickets takes nearly three minutes there, and 10 people measured about 660 ms), so a tight limit would fail for reasons that are not the code. The 2 s limit still catches a real regression, since the same test gave several seconds on a fast machine before the performance work, and the numbers are in the log. It does not prove the 30-person figure, which is the reference run above; repeat that on your own hardware.

### Live updates (grooming and retros)

`gsd bench-live` (`make demo-bench-live`) opens one live stream per simulated person on a single grooming session in the LOAD project (or, with `--target retro`, on a retro of one of its sprints), has the facilitator change it, has everyone vote (or write a card) at once, and has each person re-read the session or board after events the way the web page does (one read at a time, at most every 250 ms). `make demo-bench-live` runs both targets, one after the other; the retro it starts is deleted at the end. It fails if any stream misses a change, any call fails, or the 95th percentile of a change reaching a stream is over `--fanout-p95` (default 1 s).

```sh
make demo-bench-live                         # 30 people, 20 changes
USERS=10 ROUNDS=10 FANOUT_P95=2s make demo-bench-live   # CI and the release gate
```

Measured on a developer laptop against the app run directly, with a 1,000-ticket LOAD project (a stream's cost does not depend on the number of tickets). The retro target gave the same shape: a change reached a stream in 112 ms (p95 116 ms), a card written with all 30 streams open took 57 ms (p95 75 ms), and re-reading the board took 30 ms (p95 48 ms). Grooming:

| 30 people, 20 changes | Count | p50 | p95 | max |
|-----------------------|------:|----:|----:|----:|
| A change reaching a stream | 600 | 112 ms | 116 ms | 122 ms |
| A vote, with all 30 streams open | 600 | 52 ms | 69 ms | 84 ms |
| Re-reading the session after an event | 1,259 | 19 ms | 34 ms | 94 ms |

No change was missed and nothing failed; with 40 people the figures are the same within a few milliseconds. The 110 ms for a change to arrive is the deliberate batching window. Before batching and read pacing, the same run needed 13,380 re-reads (every vote sent every person an event, so 30 people voting together cost 30 x 30 reads per ticket), 5,509 of them were refused by the per-person rate limit, and vote p95 was 690 ms.

### What made it fast

Measuring at 50,000 tickets found, and fixed:

- **The board built a card for every ticket in a column** before cutting the column to its 100-card limit. It now ranks ticket ids first and builds cards only for the ones shown, and asks for "open or recently resolved" in a form an index answers: the board went from about 680 ms to under 30 ms for one person.
- **Sprint counts read every ticket of every sprint, and the planning page asked for all 26 closed sprints it then threw away.** Counts now come from one covering index, closed sprints' frozen points are read from their snapshot without touching tickets, and the planning page asks only for the sprints it shows: from about 215 ms to 35 ms.
- **Two partial indexes** (`tickets_open`, `tickets_resolved`) serve "open work" and "recently finished work" without reading the long tail of finished tickets; one covering index (`tickets_sprint_cover`) serves sprint totals.
- **Reports replay a project's whole history** (50,000 tickets and 140,000 status changes at this scale), 200 to 400 ms each, enough for a handful of people opening reports to slow everyone. So only a few reports are computed at once (a quarter of the CPUs, one to four; two on the reference host), identical requests share one computation, and an answer is reused for up to 30 seconds unless something changed through the server. Boards and tickets stay quick while reports are loading; reports themselves are the slowest thing in the product, and the next step for a larger installation would be a rollup table (see the architecture notes).

### Sizing

Board speed depends on CPUs more than on anything else, because the app and the database both do real work for each request. The same 50,000-ticket test, with the whole stack limited to about 2 CPUs (a database container and an app container at one CPU each):

| Hardware | People | Board interactions p95 | p99 |
|----------|-------:|-----------------------:|----:|
| 8 CPUs (the reference run) | 30 | 86 ms | 155 ms |
| About 2 CPUs | 10 | 147 ms | 545 ms |
| About 2 CPUs | 30 | 1.3 s | 1.7 s |

So: **2 CPUs is comfortable for about 10 active people** on a 50,000-ticket project, and a small team's projects are far smaller than that. **For 30 active people, use 4 or more CPUs**, and give Postgres its share (see Tuning). On a small host the server computes one report at a time, so that reports leave the CPU to boards: the number of concurrent reports is a quarter of the CPUs, between one and four. If boards slow down while people are opening reports, that is the first thing to look at in `gsd_http_request_duration_seconds` by route.

### Tuning

- **Postgres.** The stock configuration is what these numbers used. On a host with more memory, raising `shared_buffers` (about a quarter of RAM) and `effective_cache_size` (about three quarters) helps everything; `pg_stat_statements` finds slow queries.
- **Connections.** The server's pool holds at least 10 connections, or two per CPU, whichever is more; add `pool_max_conns=N` to `GSD_DATABASE_URL` to set it. `gsd_db_connections` shows if it is the limit, and Postgres's own `max_connections` (100 by default) must cover every instance's pool.
- **Reports.** `GSD_REPORT_CACHE=0` computes every report afresh (the two-at-a-time limit still applies); a longer value suits a large installation that can accept older reports.
- **Rate limit.** The default of 1200 a minute per person is far above what a person does by hand, and about six times what a simulated person in the benchmark uses.

### Capacity

Nothing is known to break at 50,000 tickets in one project with 30 active people on 4 or more CPUs, or 10 on 2. The numbers say nothing about much larger projects, many hundreds of simultaneous people, or sustained heavy report use; those would need a rollup table for reports first and possibly read replicas. Neither is built.

## Accessibility

The target (NFR-6) is a UI that works by keyboard and meets WCAG 2.1 AA contrast. It is checked with an automated audit of every page, and by hand for what automation cannot see.

**Automated.** `make a11y` runs [axe-core](https://github.com/dequelabs/axe-core) (rules for WCAG 2.0 and 2.1, levels A and AA) in headless Chrome over all 18 pages (sign-in, projects, both boards, backlog and planning, ticket list, a ticket, both report pages, notifications, all six settings pages, people, account), in the dark and the light theme, at desktop width and at 400 px, and fails on any violation. At v0.1.0 it reports none: 0 violations across 76 page views. The audit found and fixed, before release: avatar contrast below 4.5:1, a link inside a draggable card that dnd-kit had marked as a button (nested interactive controls), notification text dimmed below AA contrast, scrolling tables that a keyboard could not reach, and visible labels that did not match their accessible names (the notification bell and "Mark read").

**By hand, and what it covers.**

- **Everything works by keyboard.** Every control is reachable with Tab and has a visible focus ring; a "Skip to content" link is the first tab stop. Cards on a board lift with Space or Enter, move with the arrow keys, and drop with Space, which is the alternative to dragging; Escape cancels. Tables that scroll sideways on a small screen take focus and scroll with the arrow keys.
- **Contrast** is AA in both themes, and the theme follows the system setting.
- **Reflow.** Pages work at 400 px (a phone, or a desktop zoomed to 400%) without horizontal scrolling of the page.
- **Meaning is not by colour alone:** priority and status carry text and symbols, due dates say "overdue", and the board's WIP warning is text.

**Not yet covered.** The audit finds about a third of accessibility problems; it does not judge whether a screen reader's experience is *good*. A pass with a screen reader (VoiceOver, NVDA) over the board and the ticket page has not been done, and the board does not announce a card's move as it happens beyond dnd-kit's own announcements. Reduced-motion preferences are not specially handled (the UI has almost no animation). Please report what you find.

## Troubleshooting

| Symptom | What to check |
|---------|---------------|
| Everything returns 401 right after signing in | `GSD_COOKIE_SECURE=true` but the site is served over HTTP. |
| Every change fails with "cross-origin request rejected" | The proxy rewrites `Host`; pass the original. |
| 429 for everybody | `GSD_TRUST_PROXY` is off behind a proxy, so all clients share the proxy's address. |
| The UI is slow only on reports | Expected on large projects (see Performance); check `gsd_http_request_duration_seconds` by route. |
| Webhooks stay "pending" | `GSD_DISABLE_WORKER=true` on every instance, or the worker is stuck: look at `gsd_jobs` and the logs. |
| Webhook creation says the secret key is missing | `GSD_SECRET_KEY` is not set. |
| Webhooks to an internal service fail with "address is not allowed" | By design; set `GSD_WEBHOOK_ALLOW_PRIVATE=true` if you mean it. |
| GitHub deliveries show 401 | The secret in GitHub differs from `GSD_GITHUB_WEBHOOK_SECRET`. |
| GitHub deliveries show 503 | `GSD_GITHUB_WEBHOOK_SECRET` is not set. |
| A migration fails at start | Restore the backup and report it with the log line; do not edit the `goose_db_version` table. |
| Nobody can sign in as an administrator | `gsd passwd` (see Commands). |
| A person left | **People → Disable** keeps their history and ends their sessions at once. |
