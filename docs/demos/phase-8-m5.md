# Demo: Phase 8, M5: live

Branch `phase-8/m5-live`. The retro now updates by itself ([07-retro-plan.md](../07-retro-plan.md)). Nobody clicks Refresh any more: a card, a dot, an answer to the pulse, the reveal, an action, or the close made by one person shows on everyone else's page within a moment, and the page says who is here.

- **Live badge.** The retro page header shows **Live** while its stream is connected, or "Reconnecting: refreshing every few seconds" when it is not. While the stream is down the page polls every 3 seconds, and it refetches at once when the stream returns.
- **Here now.** A line under the header lists the people who have the retro open.
- **One hub for grooming and retros.** The hub that grooming used is now keyed by kind and id, and the page code is a shared `useLive` hook; grooming's tests and browser flow ran unchanged as the safety net.
- **The stream never carries content.** It says only "changed". The page then refetches the board, so what each person may see (their own cards before the reveal, nobody's pulse score) is still decided by the board endpoint.

Requirements covered: FR-77 (live updates for a retro, as for grooming).

## Run it

Requires Docker, and Chrome for the optional browser check.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-retro-live     # this milestone's API and streams, scripted and self-checking (33 checks)
make demo-retro-ui       # optional: the screens in real Chrome as two people, with no reloads (needs Chrome)
make demo-load && make demo-bench-live   # optional: the load check, grooming and a retro (30 people, 20 changes)
```

App: http://localhost:8080. The scripts start a retro for Mobile App's closed **Sprint 1** and remove it, and the tickets its actions made, when they finish. Demo accounts are as in [phase-8-m1.md](phase-8-m1.md): Bob is the facilitator.

## Demo script (web UI)

Use two browsers (or a normal and a private window): Bob in one, Carol in the other. Open the same retro in both and **do not reload either one** from now on.

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, start a retro for Sprint 1 and open it. Then open it as Carol | Both pages show **Live**. Each shows "Here now:" with both names, and Bob's page updated when Carol arrived |
| 2 | Carol closes her tab | Bob's "Here now" drops her within a moment |
| 3 | Carol opens it again. On **Write**, Carol adds a card | Bob's **Write** tab, with no reload, now says "1 card written so far", and shows no text of the card |
| 4 | Bob adds a card | Carol sees "2 cards written so far, 1 yours" and not Bob's text |
| 5 | Bob clicks **Reveal cards** | Carol's page, with no reload, now has both cards and the authors on **Discuss**, and her header says **Discussing** |
| 6 | Carol puts a dot on a card | Bob's page shows the new total on that card, but not who put it there |
| 7 | Carol gives a pulse score | Bob's page says "1 person answered", with no average |
| 8 | Bob makes an action from a card (**Discuss**, **Make an action**) | Carol's **Actions** tab shows it, with no reload |
| 9 | Bob changes the goal check on **Sprint goal** and saves | Carol's **Sprint goal** tab shows the result |
| 10 | Bob closes the retro (**Close**) | Carol's page turns **Closed** and her card box, dots, and pulse go read-only, with no reload |
| 11 | Stop the server (`docker compose stop app`), wait 10 seconds, start it again | The badge shows "Reconnecting: refreshing every few seconds", then **Live** again, and the page shows the latest state |
| 12 | Open a grooming session in two browsers and vote | Unchanged from Phase 7: the votes are hidden until the reveal, and "Here now" lists both people |

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"bob@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -N -b jar localhost:8080/api/v1/retros/<retro id>/events      # leave this running...
curl -b jar -X POST -H 'Content-Type: application/json' \
  -d '{"column":"keep","body":"hello"}' localhost:8080/api/v1/retros/<retro id>/cards   # ...and watch it print "event: changed"
curl -b jar localhost:8080/api/v1/retros/<retro id>/board          # now includes "viewers"
```

The new route (`GET /retros/{retroID}/events`) is in `api/openapi.yaml` and the access audit; `viewers` is new on the board.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A card, a dot, a pulse score, the reveal, an action, the goal check, and the close show on another person's page without a reload | FR-77 | |
| The header says **Live**, and says it is reconnecting when the stream is down | FR-77 | |
| "Here now" lists who has the retro open and drops people who leave | FR-77 | |
| The stream carries no card text, author, or score; hidden cards stay hidden through the refetch | FR-71, FR-75 | |
| Anonymous people and missing retros get 401 and 404 on the stream | NFR-5 | |
| One person can hold at most 10 streams across grooming and retros | NFR-5 | |
| With the server down the page polls, and recovers by itself | FR-77 | |
| Grooming still works: tests, browser flow, and "Here now" are unchanged | FR-63 | |
| `make demo-bench-live` passes for grooming and for a retro | NFR-1 | |
| `make a11y` passes on the retro pages | NFR-6 | |
| The new route is in the access audit and `api/openapi.yaml` | definition of done | |

## Known limitations

- **One server only.** The hub lives in the server's memory, as grooming's did. Running several instances would need a shared channel (Postgres LISTEN/NOTIFY), noted in the operator guide.
- **The Sprint data step does not follow the stream** until the retro closes (it does not depend on cards); reload to see tickets that changed in the sprint meanwhile.
- **Someone typing a card is not shown** to others; only the written card is.
- **The previous-actions review** (Last actions) does not follow other people's ticket changes; it loads when the page does.
