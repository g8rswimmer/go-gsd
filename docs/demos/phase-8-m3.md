# Demo: Phase 8, M3: write, reveal, vote

Branch `phase-8/m3-cards-voting`. The middle of a retro ([07-retro-plan.md](../07-retro-plan.md)). The retro page now has four tabs: **Sprint data**, **Write**, **Discuss**, and **Sprint goal**. In **Write** each person adds **Keep doing**, **Stop doing**, and **Start doing** cards that nobody else can see, and gives an anonymous **team health pulse**. The facilitator **reveals** the cards; in **Discuss** everyone then sees every card with its author, the facilitator groups similar cards, and each person spends three **dots** on the cards worth talking about. A card can be marked **Came up before** when it repeats one from an earlier retro.

Requirements covered: FR-71 (cards, reveal, merge, dots), FR-75 (the pulse), FR-76 (marking a repeat; the trend of recurring themes comes in M6). Actions, the previous-actions review, and closing are M4; live updates are M5, so for now the page has a **Refresh** link and a second person's change shows after it.

## Run it

Requires Docker, and Chrome for the optional browser check.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-retro-cards  # this milestone's API, scripted and self-checking (51 checks)
make demo-retro-ui     # optional: the screens in real Chrome as two people (needs Chrome)
```

App: http://localhost:8080. Both scripts start a retro for Mobile App's closed **Sprint 1** and remove it when they finish, so they can be re-run. Demo accounts are the same as in [phase-8-m1.md](phase-8-m1.md): Bob is the facilitator (maintainer), Carol a contributor, Dave a read-only member, Alice an org admin.

## Demo script (web UI)

Use two browsers (or a private window) so you can be Bob and Carol at once.

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open **Mobile App**, **Retros**, start the retro for **Sprint 1**, and click **Write** | Three columns, each "0 cards written · 0 yours", a card box, and the **Team health pulse**. Bob is offered **Reveal cards** |
| 2 | As Bob, add "Pairing is great" under **Keep doing** | The card shows under Keep doing with Edit, Delete, and Came up before; the count reads "1 card written · 1 yours" |
| 3 | As Carol, open the same retro, click **Write**, and add "Too many status meetings" under **Stop doing** | Carol sees only her own card. Keep doing reads "1 card written · 0 yours": she can see that one was written, not what it says. She has no Reveal button |
| 4 | As Carol, choose **4 Good** in the pulse | "1 person answered. The average shows once 3 people have answered." Nobody sees her score; she sees her own selected |
| 5 | As Carol, click **Edit** on her card, change the text, **Save**; then add and **Delete** a throw-away card | Both work while the retro is collecting |
| 6 | As Bob, click **Refresh**, then **Reveal cards** and confirm | "2 cards written so far" first; the retro header changes to **Discussing**; the Write tab says the cards are revealed |
| 7 | As Bob, click **Discuss** | Both cards with their authors (Bob Maintainer, Carol Contributor). "You have 3 of 3 dots left" |
| 8 | As Bob, click **+** on Carol's card, then on his own | The dot counts rise and "dots left" falls; **−** takes one back; at 0 left the **+** buttons are disabled |
| 9 | As Bob, add a second Keep card, then use **Merge into…** to put it under the first | One card with the other listed beneath it (with **Split off**); dots on the merged card move to the group |
| 10 | As Carol, click **Refresh** and open **Discuss** | Everyone's cards with names, the dot totals (not who gave them), her own dots; no Merge or Delete controls |
| 11 | As Carol, open **Write** | Her cards no longer have Edit or Delete, but a new card can still be added: late thoughts are allowed after the reveal |
| 12 | As Dave (read-only), open the retro | He reads the cards, dots, and pulse average but has no card box, pulse, or dot buttons |
| 13 | Optional: complete a second sprint, start its retro, add a card, click **Came up before** | The picker lists the first retro's revealed cards of that column; choosing one shows "Came up before in Sprint 1: ..." on the card |

### What each person can see before the reveal

| | Own cards | Others' cards and authors | Counts per column | Pulse |
|-|-----------|---------------------------|-------------------|-------|
| Writer (contributor) | yes | **no** | yes | own score; the average once 3 have answered |
| Facilitator (maintainer) | yes | **no** | yes | same |
| Project admin, org admin | yes | **no** | yes | same |
| Read-only | none to write | **no** | yes | the average only |

After the reveal everyone sees every card and its author. No one ever sees another person's pulse score or who put dots where.

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"carol@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/retros/<retro id>/board
```

The new routes (`/board`, `/earlier-cards`, `/cards`, `/cards/{id}`, `/cards/{id}/repeat`, `/cards/{id}/merge`, `/reveal`, `/votes/{id}`, `/pulse`) are in `api/openapi.yaml` and the access audit.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| The retro page has Sprint data, Write, Discuss, and Sprint goal tabs | FR-69 | Y |
| A contributor writes Keep, Stop, and Start cards and edits or deletes their own while collecting | FR-71 | Y |
| Before the reveal nobody (including the facilitator and admins) sees another person's card or author, only a count per column | FR-71 | Y |
| A read-only member cannot write, vote, or give a pulse | FR-65 | Y |
| The facilitator reveals once; after that every card shows its author and late cards can still be added | FR-71 | Y |
| Revealed cards cannot be edited or deleted by their author | FR-71 | Y |
| The facilitator merges cards within a column, splits them off again, and can delete a card | FR-71 | Y |
| Each person has the retro's dots (3 by default), in any split; more than that is refused; taking dots off gives them back | FR-71 | Y |
| Dots on a merged card move to the group; the board shows totals and your own dots, never who voted | FR-71 | Y |
| The pulse is 1 to 5, anyone can change their own, no average under 3 answers, and no individual score is ever returned | FR-75 | Y |
| A card can be marked as a repeat of a revealed card from an earlier retro of the project, and the mark can be cleared | FR-76 | Y |
| `make a11y` passes on every retro step, before and after the reveal | NFR-6 | Y |
| The new routes are in the access audit and `api/openapi.yaml` | definition of done | Y |

## Known limitations

- **No live updates yet.** A change by someone else shows after **Refresh** (or a reload). M5 adds the live stream and presence.
- **The pulse can be inferred in a tiny team.** The average appears once three people have answered, and it changes as people answer, so someone watching it closely in a team of three or four could work out a colleague's score. The API never returns an individual's score, but anyone reading the database can. See the plan's risks.
- **Facilitator cannot see or remove a card before the reveal.** That is deliberate (the facilitator is a participant too), but it means a card cannot be moderated until the cards are revealed.
- **Merging is within a column**, and into the card heading a group.
- **The sprint goal check is its own tab,** not part of Write as the plan first described.
