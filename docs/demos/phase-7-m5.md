# Demo: Phase 7, M5: the grooming screens

Branch `phase-7/m5-ui`. Builds on M1 to M4. Delivers the web screens for ticket grooming (planning poker): a **Grooming** tab on every project, a session list, and a session screen with the ticket queue, a preview of the selected ticket, the card deck, live participant status, the reveal with statistics, and accepting the points onto the ticket. The page updates live over the M4 stream and falls back to polling if the stream drops.

Requirements covered: FR-63 (all of it, in the UI), FR-65 for who sees which controls, and the project's accessibility rule (the access audit covers the new pages in both themes at desktop and phone width).

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-grooming-ui   # optional: the flow below, scripted in real Chrome as two people (needs Chrome)
make a11y               # optional: axe-core over every page, including the grooming pages
```

App: http://localhost:8080. `make demo-grooming` (the API walkthrough from M1 to M4) still works. The scripted flow leaves a scratch session behind and sets the points of one APP ticket; `make demo-down` wipes everything.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | In the scrum project (APP) |
|-------|----------|----------------------------|
| `admin@demo.test` (Alice Admin) | admin | Project admin |
| `bob@demo.test` (Bob Maintainer) | member | **Maintainer: runs the session** |
| `carol@demo.test` (Carol Contributor) | member | Contributor: votes |
| `dave@demo.test` (Dave Viewer) | member | No role: can watch, cannot vote |

Use two browser profiles (or one normal and one private window) so two people are signed in at once.

## Demo script (web UI)

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, then the **Grooming** tab | "Grooming sessions" with a **New session** button. (With the demo seed from M6 on, it also lists two sessions; a stack seeded before that shows "No sessions yet".) |
| 2 | Click **New session**, name it, create | You land on the session. It is **planned**; the notice says to add tickets and start. **Start session** is disabled until there is a ticket |
| 3 | Click **Add tickets**, search, tick two or three, **Add** | The queue lists them in order, each with its state and current points (or "unestimated"). Tickets already queued show as ticked and disabled |
| 4 | Use the arrows in the queue to reorder; use × to take one out | The order follows. Only tickets that have not been voted on can move or leave |
| 5 | Click a ticket in the queue | The **preview** shows its title, type, points, and description, with a link to the full ticket (comments, checklist, history) |
| 6 | Click **Start session**, then **Open ... for voting** | The session is **active**. The voting panel shows the deck (? 1 2 3 5 8 13) for the open ticket, round 1 |
| 7 | As Carol, open the same session (Bob can copy the address) | The header says **Live**. Bob's page now lists Carol under "Here now" and in the participants, as "Not voted" |
| 8 | Carol clicks **5** | The card stays pressed for her. On Bob's page, with no reload, Carol shows as **Voted**; her card is not shown |
| 9 | Bob clicks **8**, then **Reveal votes** | On both pages at once: each person's card, and the statistics (average 6.5, median, low, high, spread, ? count) with a bar per card. Carol can no longer change her card |
| 10 | As Bob, see the accept area | "Suggested 8: the average, rounded to the nearest card." Pick a card (or keep it) and click **Accept ... points** |
| 11 | Look at both pages | The ticket shows as **Estimated** in both queues, and the header counts "1 estimated" with its points. Open the ticket: it has the points, and its History shows the change |
| 12 | Try **Vote again** on a revealed ticket (as Bob) | A new round starts with a clean slate (round 2); earlier rounds are kept |
| 13 | **Skip** a ticket, then use **Reopen** in the queue | It is set aside, counted as skipped, and can be opened again for a fresh round |
| 14 | Click **Close session** | The page says the session is closed, with the estimated count and points. Closed sessions take no more votes |

### Who sees what

| # | Step | Expected |
|---|------|----------|
| 15 | As Carol, look at the session | No Add tickets, Start, Reveal, Accept, or Close; she can vote. "The facilitator will reveal the cards" while voting |
| 16 | As Dave | The deck is replaced by "You can watch but not vote in this project"; the page still updates live |
| 17 | In your browser's developer tools, block requests to `/events` and have Bob open a ticket | The header says "Reconnecting: refreshing every few seconds" and the page still follows Bob within a few seconds. Unblock it and it says Live again |

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| A maintainer creates a session, queues tickets from the project, reorders, removes, and starts it from the UI | FR-63 | Y |
| Participants preview the selected ticket (title, type, points, description) and can open the full ticket | FR-63 | Y |
| Contributors vote with the deck; the pressed card is their own; changing a card before the reveal works | FR-63 | Y |
| Cards are hidden from others until the reveal, in the UI as in the API | FR-63 | Y |
| The reveal shows average, median, low, high, spread, ? count, and a bar per card, on every page at once | FR-63 | Y |
| The facilitator accepts a card (the suggestion is preselected); the points land on the ticket and in its history | FR-63, FR-64 | Y |
| Join, vote, reveal, and accept appear on other people's pages without a reload; presence is listed | FR-63 | Y |
| With the stream down the page falls back to polling and recovers by itself | FR-63 | Y |
| Contributors and read-only people see only the controls they may use | FR-65 | Y |
| `make a11y` passes with the new pages, in both themes, at desktop and phone width | accessibility rule | Y |

The Pass column is filled in when someone other than the author runs the demo.

## Known limitations

- **Reordering uses the arrow buttons**, not drag and drop.
- **Adding tickets lists the project's tickets with a text search only**; there are no status or sprint filters in the picker yet, and finished tickets are listed too.
- **"Here now" counts people with the page open.** A read-only watcher shows as "Not voted" in the participant list, as the screen cannot tell who intends to vote.
- **Live updates need a single server instance** and a proxy that does not buffer event streams (see the operator guide).
- **The demo seed has no grooming data yet**, and there is no changelog entry, release notes, or `demo-phase-7` tag; those come with M6.
- **The browser flow is scripted, not unit tested.** The front end has no unit-test framework; `make demo-grooming-ui` and `make a11y` are its checks.
