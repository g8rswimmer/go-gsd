# Demo: Phase 8, M4: actions and closing

Branch `phase-8/m4-actions-close`. The end of a retro ([07-retro-plan.md](../07-retro-plan.md)). The retro page now has seven tabs: **Sprint data**, **Last actions**, **Write**, **Discuss**, **Actions**, **Sprint goal**, **Close**.

- **Last actions** opens the review: what the project's previous retro agreed, each marked done, done late, open, or overdue, plus anything still open from retros before it.
- **Actions** turns ideas into work. An action is an ordinary ticket (type task by default, label `retro`) with a required owner and a due date (pre-filled from the project's "due in N days" setting), optionally in the next planned sprint. It can come straight from a card in **Discuss** (**Make an action**). More than three actions gets a soft warning, not a block.
- **Close** freezes the sprint data as the team saw it and makes the retro read-only.

Requirements covered: FR-72 (actions as tickets), FR-73 (review of the previous retro's actions; the follow-through trend over time is M6), and closing for FR-70 (frozen data).

## Run it

Requires Docker, and Chrome for the optional browser check.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-retro-actions  # this milestone's API, scripted and self-checking (42 checks)
make demo-retro-ui       # optional: the screens in real Chrome as two people (needs Chrome)
```

App: http://localhost:8080. Both scripts start a retro for Mobile App's closed **Sprint 1**, and delete it and the tickets its actions made when they finish, so they can be re-run. `make a11y` leaves a retro with one action ticket in place; the demo scripts remove both when they start. Demo accounts are as in [phase-8-m1.md](phase-8-m1.md): Bob is the facilitator.

## Demo script (web UI)

Use two browsers so you can be Bob and Carol at once. Do M3's steps first (cards written and revealed) or write and reveal a couple of cards now.

| # | Step | Expected |
|---|------|----------|
| 1 | As Bob, open the retro and click **Last actions** | "This project has no earlier retro, so there are no actions to review yet" (it is the project's first) |
| 2 | As Bob, click **Discuss**, then **Make an action** on a card | A dialog quoting the card, with Owner, Due (14 days from today by default), Type, Details, and "Add it to the next planned sprint" |
| 3 | Choose Carol as owner and click **Create action** | The dialog closes. On **Actions**: "1 action", with the ticket key, Carol, the due date, **Open**, **To Do**, and "From the card ..." |
| 4 | On **Actions**, create another with a due date a week out and **Add it to the next planned sprint** ticked | It shows "In Sprint 2". Open the key: a task or story, label `retro`, described with a link back to the retro and the quoted card |
| 5 | Create two more (four in all) | After the third, the form warns "Teams rarely finish more than 3; you can still add another"; the list says "That is more than the 3 a team usually finishes". Nothing is blocked |
| 6 | Open the **Backlog** or **All tickets**, filter by label `retro` | The actions are there like any ticket; Sprint 2's is under Sprint 2 |
| 7 | As Carol, open **Actions** | The same list, with no New action form and no Remove buttons |
| 8 | As Bob, **Remove** one action and confirm | It leaves the list, but its ticket still exists (open the key) |
| 9 | As Bob, open **Close** and click **Close retro**, confirm | The header changes to **Closed**; the tab says when it was closed |
| 10 | Open **Write**, **Discuss**, **Actions**, and **Sprint goal** | Everything is readable; there is no card box, no dots buttons, no pulse choice, no New action form, and the goal check is read-only |
| 11 | Click **Sprint data** | It says "The numbers as the team saw them when the retro closed". Change a ticket in the sprint, reload: the retro data does not move |
| 12 | Optional (changes the demo data): start Sprint 2, complete it, and start its retro. Click **Last actions** | Sprint 1's actions, each done, done late, open, or overdue, with "N of M done". Finish one of the tickets and reload to see it turn **Done** |

### How an action stands

| State | Meaning |
|-------|---------|
| Done | The ticket is resolved on or before its due date, or it has no due date |
| Done late | Resolved after its due date |
| Open | Not resolved, and not past its due date |
| Overdue | Not resolved, and past its due date |

Dates are compared by UTC calendar day, as in the other reports.

### API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"bob@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/retros/<retro id>/actions
curl -b jar localhost:8080/api/v1/retros/<retro id>/previous-actions
curl -b jar -X POST localhost:8080/api/v1/retros/<retro id>/close
```

The new routes (`/actions`, `/actions/{ticketKey}`, `/previous-actions`, `/close`) are in `api/openapi.yaml` and the access audit.

## Checklist

| Check | Requirement | Pass |
|-------|-------------|------|
| The retro page has Last actions, Actions, and Close tabs beside the earlier ones | FR-69 | Y |
| Only the facilitator creates actions; each needs an owner and a due date; an epic is refused | FR-72 | Y |
| An action is an ordinary ticket labelled `retro`, with the card quoted and a link back to the retro | FR-72 | Y |
| The due date defaults to today plus the project's "due in N days" and can be changed | FR-72 | Y |
| An action can go straight into the next planned sprint (refused if there is none) | FR-72 | Y |
| More than three actions gives a warning, not a block | FR-72 | Y |
| Actions show on the backlog and tickets list, are reminded when due, and escalate when overdue | FR-72, FR-46 | Y |
| Unlinking an action keeps its ticket; a retro with actions cannot be deleted | FR-72 | Y |
| The first retro of a project has no actions to review; the next one shows the last retro's, each done, done late, open, or overdue | FR-73 | Y |
| Actions still open from earlier retros are listed too | FR-73 | Y |
| Closing needs the reveal first, freezes the sprint data, and cannot be undone | FR-70 | Y |
| A closed retro refuses new cards, dots, pulse, goal changes, and actions, but everyone can still read it | FR-69 | Y |
| Deleting a sprint's ticket after close does not change the retro's data | FR-70 | Y |
| `make a11y` passes on the new steps | NFR-6 | Y |
| The new routes are in the access audit and `api/openapi.yaml` | definition of done | Y |

## Known limitations

- **No live updates yet** (M5): a second person's action or the close shows after a reload.
- **Closing is final.** There is no reopen (a decision confirmed in the plan).
- **The data freezes when the retro is closed,** not when the sprint is. A retro closed while its sprint still runs freezes that moment.
- **Follow-through over time** (done, late, and open per retro across the project) is M6; this milestone only reviews the last retro and anything still open.
- **Only people with an explicit project role appear as owners** in the form, because the owner list is the project's member list.
