# Demo: Phase 5 - Integrations and notifications

Build tag: `demo-phase-5`. Delivers: a GitHub webhook that links branches, pull requests, and commits to tickets by key and can move tickets as pull requests open and merge (with options to wait for every pull request and to reopen); signed outbound webhooks with retries and a delivery log; in-app notifications for assignments, mentions, and comments; daily reminder and escalation digests for due and overdue tickets; and a ticket intake API with de-duplication. It builds on the Phase 1-4 demos.

Requirements covered: FR-36, FR-37, FR-39, FR-40, FR-42, FR-46, FR-47. (Slack, FR-38, and email, FR-41, are out of the MVP.)

**Exit criterion:** a merged pull request naming `GSD-12` moves that ticket to Done. You can try it without a GitHub repository: the demo includes a replay tool with recorded payloads.

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo: old data has none of Phase 5's
make demo         # builds from source and starts the app, a clean Postgres, and a webhook receiver
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 157 scripted API checks
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`.

Two helpers drive the integrations without any outside service:

```sh
make demo-replay EVENT=pr-opened KEY=GSD-12            # send a recorded GitHub webhook, signed as GitHub signs
make demo-replay EVENT=pr-merged KEY=GSD-12 ARGS="--pr 77"
make demo-receiver                                     # watch outbound webhooks arrive (Ctrl-C to stop)
```

`EVENT` is one of `pr-opened`, `pr-draft`, `pr-reopened`, `pr-merged`, `pr-closed`, `push`, or `ping`. `KEY` is the ticket the pull request or commit names. Other options go in `ARGS`: `--pr` (number), `--repo`, `--branch`, `--title`, `--commit`. Without `make`, the same tool is `gsd replay --url http://localhost:8080 --secret demo-github-secret --event pr-merged --key GSD-12`.

The demo stack sets these, which are **demo-only values**; a real install generates its own (see the README): `GSD_GITHUB_WEBHOOK_SECRET=demo-github-secret`, a fixed `GSD_SECRET_KEY`, and `GSD_WEBHOOK_ALLOW_PRIVATE=true` (so webhooks can reach the receiver on the private network).

### Demo accounts

All passwords are `demo-password`.

| Login | Role | Can |
|-------|------|-----|
| `admin@demo.test` (Alice Admin) | Org admin; project admin of GSD | Everything, including webhooks, intake tokens, and "Send reminders now" |
| `bob@demo.test` (Bob Maintainer) | Maintainer of GSD and project admin of WEB | Change GitHub rules in GSD |
| `carol@demo.test` (Carol Contributor) | Contributor | See the integrations settings read-only |
| `dave@demo.test` (Dave Viewer) | No role | No settings; still gets notifications (none yet) |

### Seed data

- **GitHub rules.** **GSD**: a pull request opening moves a ticket to Code Review; merging moves it to Done. **WEB** (whose workflow puts QA before Done): opening moves to Code Review; the ticket moves to **QA/Testing** only once *every* linked pull request is merged; and a new pull request on a ticket the integration finished moves it back to Code Review.
- **Linked work.** GSD-2 has a merged pull request (#28), GSD-3 and GSD-10 have open ones (#31, #33), and GSD-12 has a branch and a commit.
- **Inboxes.** Everyone starts empty except for a few deliberate items: Carol is mentioned on GSD-3 (1 unread), Alice too (1 unread), Bob has been assigned GSD-9 and asked about GSD-12 (2 unread), Dave has none.
- **Overdue work** for the reminders: GSD-6 (due 3 days ago), GSD-12 (4 days ago), GSD-11 (due today), GSD-7 (due tomorrow), PLT-26 and WEB-2 (3 days ago).
- **An intake token** for GSD, `gsdi_demo_token_for_local_use_only`.

The reminder numbers below assume you seed on the day you demo: due dates are relative to the day of seeding.

## Demo script (web UI)

Keep a terminal open for the `make demo-replay` steps.

### Notifications

| # | Step | Expected |
|---|------|----------|
| 1 | Sign in as `carol@demo.test` | The top bar shows **Notifications** with a red **1** |
| 2 | Open it | "Bob Maintainer mentioned you on GSD-3 Create and edit tickets", with the comment text quoted. It is highlighted as unread |
| 3 | Click **Mark read** | The highlight goes and the count disappears. Tick **Unread only**: "Nothing unread." |
| 4 | Sign in as `bob@demo.test` | Two unread: a comment on GSD-12 from Alice, and being assigned GSD-9. Click the link on the assignment: it opens GSD-9 |
| 5 | Open a ticket and write a comment containing `@carol please check this` | (As Bob or Alice.) Carol's count goes up by one, within about 30 seconds or when she refocuses the window. The comment box reminds you how to mention |
| 6 | Sign in as `dave@demo.test` | No unread; his inbox explains what will appear there |

### Reminders and escalation

| # | Step | Expected |
|---|------|----------|
| 7 | As `admin@demo.test`, open **Notifications** | A **Send reminders now** button, only for org admins. (The server also does this itself every hour.) |
| 8 | Click it | "Sent 3 reminder digests (6 tickets) and 2 escalations (4 tickets)." |
| 9 | Click it again | "Nothing to send": each person gets at most one digest of each kind a day, and each ticket is reminded about once |
| 10 | Still as Alice, read her inbox | A **reminder**: her GSD-6 is 3 days overdue. An **escalation**: GSD-12 (4 days, assigned to Bob) and PLT-26 (3 days, assigned to Bob), because she is the project's admin and they have stayed overdue |
| 11 | Sign in as Bob | A reminder: GSD-11 is due (today); GSD-12 (4 days) and PLT-26 (3 days) are overdue. An escalation: GSD-6 (Alice's) and WEB-2 (Carol's). **Not** GSD-12: it is his own, and he has his own reminder |
| 12 | Sign in as Carol | A reminder: GSD-7 due tomorrow; WEB-2 overdue (3 days) |

### GitHub: linked work

| # | Step | Expected |
|---|------|----------|
| 13 | Open **GSD-3** | A **Linked work** panel: pull request `acme/gsd#31`, state **open**, linking to GitHub. In **History**: "GitHub linked pull request acme/gsd#31 (open)" |
| 14 | Open **GSD-12** | A branch (`feature/gsd-12-workflow-editor`) and a commit (`GSD-12: add the status list`) |
| 15 | Open **GSD-5** | No Linked work panel: nothing names it |

### GitHub: the exit criterion

| # | Step | Expected |
|---|------|----------|
| 16 | Open **GSD-7** (status To Do) | |
| 17 | `make demo-replay EVENT=pr-opened KEY=GSD-7 ARGS="--pr 61"` | The tool prints the server's answer: the pull request was linked and the ticket `moved` to `Code Review` |
| 18 | Reload GSD-7 | **Code Review**, with `acme/app#61` open under Linked work |
| 19 | `make demo-replay EVENT=pr-merged KEY=GSD-7 ARGS="--pr 61"` | `moved` to `Done` |
| 20 | Reload GSD-7 | **Done**, the link now **merged**. History: "GitHub moved it from Code Review to Done" |
| 21 | Repeat step 19 | Nothing moves and nothing is added: GitHub may redeliver an event, and it changes nothing |
| 22 | `make demo-replay EVENT=ping KEY=GSD-7 ARGS="--secret wrong"` | Refused with 401: the signature is the authentication |
| 23 | `make demo-replay EVENT=push KEY=GSD-12 ARGS='--commit "GSD-12: wire up reordering"'` | A new branch and a new commit appear on GSD-12 |

### GitHub: rules

| # | Step | Expected |
|---|------|----------|
| 24 | As Alice, open **GSD, Settings, Integrations** | The GitHub card: opened → Code Review, merged → Done, with the webhook setup steps under "How to connect a repository" |
| 25 | Change *merged* to QA/Testing and **Save** | "Saved." (Change it back afterwards.) |
| 26 | Click **Only record links** | The rules clear; pull requests are recorded but no longer move tickets |
| 27 | Open **WEB, Settings, Integrations** | Both options ticked. Replay `pr-opened` twice for `WEB-1` (`--pr 71`, then `--pr 72`), then `pr-merged` for `--pr 71`: the answer says "1 other pull request(s) are still open" and the ticket stays. Merge `--pr 72`: it moves to QA/Testing (WEB's workflow has no direct Code Review to Done, so the rule uses QA) |
| 28 | Replay `pr-opened` for `WEB-3` (a Backlog ticket): `make demo-replay EVENT=pr-opened KEY=WEB-3 ARGS="--pr 81"` | The rule asks for Code Review, but WEB's workflow does not allow Backlog to Code Review, so the answer says `skipped: the workflow does not allow moving a ticket from "Backlog" to "Code Review"`. The ticket stays; the pull request is still linked to it |
| 29 | Sign in as Carol and open GSD's Integrations | The GitHub rules are visible but not editable, and a note says webhooks and tokens are for project admins |

### Outbound webhooks

| # | Step | Expected |
|---|------|----------|
| 30 | In another terminal, `make demo-receiver` | It follows the receiver's log |
| 31 | As Alice, in **GSD, Settings, Integrations**, add a webhook to `http://receiver:9000`, ticking only `ticket.status_changed` | A **signing secret** is shown once (`whsec_...`). Click "I have copied it": it is gone, and not shown again after a reload |
| 32 | **Send a test** | The delivery log opens and, within a few seconds, shows the ping as **delivered** (answer 204). The receiver prints a `ping` |
| 33 | Move any GSD ticket to another status | Within a few seconds the receiver prints `ticket.status_changed` with the ticket, who moved it, and from and to which status. A comment on the same ticket sends nothing: that event was not subscribed to |
| 34 | **Switch off**, move another ticket | Nothing arrives. **Switch on** again and it resumes (only events from then on) |
| 35 | Add a webhook to `http://receiver:1` (nothing listens) and send a test | The delivery shows **pending** with the error ("connection refused") and one try. Retries wait 30 seconds, 2 minutes, 10 minutes, an hour, then 6 hours, after which it is **failed**. **Send again** puts it back in the queue at once |
| 36 | Try adding `ftp://x` or `http://user:pw@host/` | Refused |

To check a signature yourself: the receiver can verify it if you restart it with the secret: `docker compose -f deploy/demo/compose.yml run --rm -p 9000:9000 app receive --secret whsec_...`. A delivery's `X-GSD-Signature` is `sha256=` and the hex HMAC-SHA256 of the raw body under the secret.

### Intake API

| # | Step | Expected |
|---|------|----------|
| 37 | In **Settings, Integrations, Intake API**, see the `demo` token | "never used". Its secret is not shown: only a hash is kept |
| 38 | Create a token named `monitoring` | Shown once. The **Example request** fills in the new token |
| 39 | Run the example (it needs no cookie): `curl -X POST http://localhost:8080/api/v1/intake/tickets -H "Authorization: Bearer gsdi_demo_token_for_local_use_only" -H "Content-Type: application/json" -d '{"title":"Disk almost full on db-1","type":"bug","dedupe_key":"disk:db-1","on_duplicate":"group"}'` | `201` with the new ticket, reported by **Intake API**, `"duplicate": false` |
| 40 | Run it again | `200`, `"duplicate": true`, `"occurrences": 2`. No new ticket: the existing one has a comment "Received again through the intake API: occurrence 2" |
| 41 | Resolve that ticket and run it once more | `201`: a new ticket, because the problem has come back |
| 42 | **Revoke** the `monitoring` token | Requests using it get `401` at once |

### Who is who

| # | Step | Expected |
|---|------|----------|
| 43 | Look at the assignee list on any ticket | "GitHub" and "Intake API" are not offered: they are accounts the system acts as, not people |
| 44 | Try to sign in as `github@system.invalid` | Refused, whatever the password |

### API spot checks

```sh
# Sign a webhook the way GitHub does, and send it.
BODY='{"zen":"hello","repository":{"full_name":"acme/app"}}'
SIG="sha256=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac demo-github-secret | awk '{print $NF}')"
curl -X POST localhost:8080/api/v1/integrations/github/webhook \
  -H "X-GitHub-Event: ping" -H "X-Hub-Signature-256: $SIG" -H 'Content-Type: application/json' -d "$BODY"

curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"carol@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar "localhost:8080/api/v1/notifications?unread=true"        # with the unread total
curl -b jar -X POST localhost:8080/api/v1/notifications/read-all
curl -b jar localhost:8080/api/v1/tickets/GSD-3/links
curl -b jar localhost:8080/api/v1/projects/GSD/integrations/github
```

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| A merged pull request naming a ticket moves it to Done; an opened one moves it to Code Review; a redelivered event changes nothing | FR-37 | Y |
| Branches, pull requests, and commits that name a ticket (in a branch, title, description, or message, in any case) are linked and shown on the ticket and in its history | FR-36 | Y |
| A wrong or missing signature is refused; an unconfigured server answers 503 | FR-36, security | Y |
| A project with no rules only links; rules only move a ticket forward and respect the workflow; a refused move still records the link | FR-37 | Y |
| "Wait for every pull request" holds the merge move until none is open; "reopen" moves back only a ticket the integration finished | FR-47 | Y |
| An outbound webhook is signed correctly, receives only subscribed events from after it was created, and shows each delivery in a log | FR-39 | Y |
| A delivery that fails is retried with growing waits, fails after six tries, and can be sent again | FR-39 | Y |
| A webhook cannot be aimed at a private or loopback address unless the operator allows it; non-http and credentialed URLs are refused | security | Y |
| The signing secret is shown once and stored encrypted; webhooks cannot be added without `GSD_SECRET_KEY` | FR-39, security | Y |
| Assignments, mentions, and comments notify the right people exactly once, never the person who did it; an ambiguous `@name` notifies nobody | FR-40 | Y |
| The bell shows the unread count; marking read, marking all read, paging, and "unread only" work; nobody can read another's notifications | FR-40 | Y |
| Reminders are one digest per person per day, each ticket once per due date; overdue 3+ days escalates once to the project's owners (not the assignee); a second run the same day sends nothing | FR-46 | Y |
| The intake API creates tickets with a token, refuses bad or revoked tokens, and de-duplicates by key (skip or group), including under concurrent requests | FR-42 | Y |
| Webhook and token management is for project admins only | FR-39, FR-42 | Y |
| System accounts cannot sign in and are not listed as people | FR-36, FR-42 | Y |
| An upgraded Phase 4 database migrates up and back down | migration | Y |
| `make demo-smoke` passes (157 checks) | plan: demo gate | Y |
| CI green, including the demo job | plan: Phase 5 exit | Y |

## Known limitations

- **One GitHub secret for the install**, not per repository, and any repository that can sign with it can link and move tickets. Per-repository secrets and a GitHub App are future work. Rules are per project, not per repository.
- **No status or CI checks come back to GitHub**: the integration only receives. A pull request's state is read from the webhook, so it is as current as GitHub's last delivery; there is no periodic re-sync if a delivery is lost.
- **Matching tickets is by key text.** A branch, title, or message that names a key is linked, including keys of tickets in other projects; a key that is not a ticket is ignored.
- **Pull-request moves only go forward** (and back only for the reopen option). A pull request closed without merging is recorded but moves nothing.
- **Notifications are in-app only and polled** (every 30 seconds, and when the window regains focus); there is no email (FR-41) or push. A per-person preference for which notifications to get is not built.
- **Mentions are by the part of an email before the `@`**, and an ambiguous name notifies nobody. There is no autocomplete.
- **Reminders use UTC dates** and an hourly pass; a ticket due "today" means today in UTC. Digests are per person per day, so a ticket that becomes overdue after today's digest waits for tomorrow's. No snooze.
- **Outbound webhooks are best effort at-least-once:** a delivery that succeeds but whose answer is lost is sent again, so a receiver should de-duplicate on `X-GSD-Delivery`. Deliveries are not strictly ordered. The timestamp header is not part of the signature, so a captured delivery could be replayed within a receiver that does not check the delivery id.
- **The event tailer reads in the database's order of event ids**, so an event committed late with a lower id than one already read could be missed under heavy concurrent writes. At this scale that is vanishingly unlikely, but a high-volume install would want a transactional outbox.
- **Intake has no rate limit** yet (Phase 6, with login rate limiting) and only creates tickets: no updates, no attachments.
- **Webhook and delivery records are kept two weeks.**
- **Demo values are public**: the demo's secrets and intake token are in the repository. Do not reuse them.
- **The UI has been exercised in headless Chrome during development** (about 310 checks over seven scripted passes, 57 of them for this phase), but there are no automated UI tests in the repo yet.
- The `demo-phase-5` tag and image are created at the gate, after the demo is run by someone other than the author.
