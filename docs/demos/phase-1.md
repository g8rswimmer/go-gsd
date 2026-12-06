# Demo: Phase 1 - Identity and tickets

Build tag: `demo-phase-1`. Delivers: accounts and sessions, org roles, per-project permissions, teams, projects, the default workflow, tickets with comments and labels, an append-only history, and the web pages to use them.

Requirements covered: FR-1, 2, 3, 5, 6, 7, 8, 9, 13, 15, 65 (FR-11 search and filter is partly in: see known limitations).

## Run it

Requires Docker.

```sh
make demo         # builds from source and starts app + clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 29 scripted API checks against the running stack
```

Or run the published image for a tagged phase: `ghcr.io/g8rswimmer/go-gsd:demo-phase-1` (needs a Postgres; see the README).

App: http://localhost:8080. Stop and wipe all data with `make demo-down`.

### Demo accounts

All passwords are `demo-password`.

| Login | Org role | Access |
|-------|----------|--------|
| `admin@demo.test` (Alice Admin) | admin | Everything. Project admin of GSD. |
| `bob@demo.test` (Bob Maintainer) | member | Maintainer in GSD; project admin of WEB |
| `carol@demo.test` (Carol Contributor) | member | Contributor in GSD and WEB |
| `dave@demo.test` (Dave Viewer) | member | No project roles: read-only everywhere |

Seed data: projects `GSD` (9 tickets across every stage, including an epic with stories and sub-tasks, a bug, comments, and full history) and `WEB` (4 tickets), and a team "Platform".

## Demo script (web UI)

Use a private window per user, or sign out between steps.

| # | Step | Expected |
|---|------|----------|
| 1 | Open http://localhost:8080 | Sign-in page |
| 2 | Sign in with a wrong password | "invalid email or password"; same message for an unknown email |
| 3 | Sign in as `dave@demo.test` | Projects page lists GSD and WEB; "Your access" is `viewer` for both |
| 4 | Open GSD | Ticket table with stage badges (Backlog, To Do, In Progress, Code Review, QA/Testing, Done), assignees, points. A notice says you can view but not change; there is no New ticket button and no Settings link |
| 5 | Filter by Status = Code Review; search `login`; filter Label = `auth` | The table narrows each time; filters survive a page reload (they are in the URL) |
| 6 | Open GSD-3 | Two-column page. Main panel: title, Description card, and an Activity area whose **Comments** tab is selected and **History** tab is not. Side panel: stage badge and collapsible **Details** (assignee, reporter, type, priority, points, parent, labels) and **Dates** sections. No edit, move, comment, or assign controls |
| 6a | Click the **History** tab (or focus the tabs and press the right arrow), then click the Details and Dates headers | History lists every move from Backlog to Code Review with who and when; arrow keys, Home and End switch tabs; the side sections collapse and expand |
| 7 | Sign out, sign in as `carol@demo.test`, open GSD | A **New ticket** button and a **Settings** link are at the top of the page. Click New ticket: a modal opens with the title focused. Escape, the × button, Cancel, and clicking outside all close it and discard what you typed. Open it again and create "Demo ticket" (type bug, priority high, 3 points, label `demo`) |
| 8 | The modal closes and "Created GSD-N" appears above the list, with the new ticket in the table. Open it | It is in Backlog, reported by Carol. Open the History tab: "created the ticket" and "set the stage to Backlog" |
| 9 | Use the stage dropdown at the top of the side panel to take it In Progress, then Done | Badge changes colour; Done sets a Resolved time; History records each move. Move it back to In Progress: Resolved disappears (reopen) |
| 10 | Click **Edit** in the toolbar under the title: change the title, assign it to Bob, set points to 5, add label `smoke`. Then click **Assign to me** in the side panel | The edit form replaces the Description card; History lists one line per changed field; Assign to me assigns Carol and the link disappears |
| 11 | Add a comment | Appears in the thread and in History |
| 12 | Open GSD-3 (a ticket Carol did not create) and move it to QA/Testing | Allowed: contributors edit any ticket in the project |
| 13 | On Carol's ticket, look in the toolbar for Delete | Not offered: contributors cannot delete |
| 14 | Sign out, sign in as `bob@demo.test`, open Carol's ticket | Delete is offered (maintainer); delete it. It disappears from the list |
| 15 | As Bob in GSD, open **Settings** from the project header | An Access table of members with their roles, read-only: maintainers cannot manage membership |
| 16 | Sign out, sign in as `admin@demo.test`, open GSD **Settings** | Role dropdowns and Remove buttons; add Dave as `contributor` |
| 17 | Sign in as Dave again | Dave now sees New ticket and Settings (read-only) on GSD and can create tickets there, but still sees neither on WEB. If Dave opens `/p/WEB/settings` directly, he is told settings are for members and administrators |
| 18 | As Alice, remove Dave; then try to remove or demote the only project admin | Dave is a viewer again; the last project admin cannot be removed ("a project must keep at least one project admin") |
| 19 | As anyone, "New project": key `DEMO`, name "Demo" | You become its project admin; the project starts with the six default stages |
| 20 | Reload GSD-3 in two tabs, edit the title in both, save the second | The second save is refused: "the resource was modified by someone else; reload and retry" |

### API spot checks

```sh
# Anonymous requests are refused
curl -i localhost:8080/api/v1/projects                                  # 401, application/problem+json

# Log in, then read with the cookie
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"dave@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar localhost:8080/api/v1/tickets/GSD-3/history

# A viewer cannot write
curl -b jar -i -H 'Content-Type: application/json' -d '{"title":"x"}' \
  localhost:8080/api/v1/projects/GSD/tickets                            # 403

# A cross-origin write is rejected even with a valid session
curl -b jar -i -H 'Origin: https://evil.example' -H 'Content-Type: application/json' \
  -d '{"title":"x"}' localhost:8080/api/v1/projects/GSD/tickets         # 403
```

The full API is described in `api/openapi.yaml`; a test fails if the spec and the router disagree.

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| Email + password login and logout; wrong credentials give one generic error | FR-1, NFR-4 | Y |
| Session cookie is HttpOnly and SameSite=Lax; passwords stored as argon2id | NFR-4 | Y |
| Org roles admin and member exist; only admins create users and teams | FR-2 | Y |
| Teams can be created and have members (API) | FR-3 | Y |
| Any signed-in user can view every project, board data, ticket, and history | FR-2 | Y |
| A user with no project role cannot create, edit, transition, comment, or delete | FR-65 | Y |
| Contributor edits any ticket; cannot delete or manage members | FR-65 | Y |
| Maintainer also deletes tickets; cannot manage members | FR-65 | Y |
| Project admin manages members; last project admin is protected | FR-65 | Y |
| Org admin acts in any project without a role | FR-65 | Y |
| Roles do not carry across projects | FR-65 | Y |
| Project key is validated and unique; creator becomes project admin | FR-5 | Y |
| New ticket is a button at the top of the project page that opens a modal; the modal closes on Escape, backdrop, ×, and Cancel, keeps your input on a server error, and discards it on close | FR-6 | Y |
| Project Settings (access management) is available to project members and org admins; only project admins and org admins can change access; users with no project role see neither the link nor the list | FR-65 | Y |
| Ticket IDs are `KEY-N`, sequential and gap-free under concurrent creation | FR-7 | Y |
| Ticket CRUD with type, priority, assignee, reporter, labels, points, parent | FR-6 | Y |
| Sub-task / epic parent rules enforced | FR-6 | Y |
| Comments on tickets | FR-8 | Y |
| Every field change, status move, comment, and creation is in the history, with actor and time | FR-9 | Y |
| Current stage is shown on list and detail; default workflow has six stages in three categories | FR-13, FR-15 | Y |
| Moving to a done-category stage sets resolved time; reopening clears it | FR-53 | Y |
| Stale edit is refused (ETag / If-Match) | architecture 7 | Y |
| Unknown routes and bad input return problem+json errors | NFR-5 | Y |
| `make demo-smoke` passes (29 checks) | plan: demo gate | Y |
| CI green, including the demo job | plan: Phase 1 exit | Y |

## Known limitations

- **No board, drag/drop, or WIP limits yet** (Phase 2). The list view is the only view of tickets.
- **Any-to-any transitions.** Every status is reachable from every other; configurable workflows and transitions arrive in Phase 2 (FR-14, FR-52).
- **Filters are basic.** Status, assignee, type, label, and text search work; saved filters, due date, epic, and component filters come later (FR-60).
- **Descriptions and comments are plain text**, not rendered markdown. Rendering needs a sanitizing renderer and is left for a later phase.
- **No user or team screens in the web UI.** Admins create users and teams through the API (`POST /api/v1/users`, `/teams`); the demo seed creates them for you. First admin on a real install comes from `GSD_ADMIN_EMAIL` and `GSD_ADMIN_PASSWORD`.
- **No password change, reset, or user disable** yet; no login rate limiting (planned for Phase 6 hardening).
- **No due dates, components, templates, or sprints** (Phases 2 and 3).
- **Settings holds only Access for now.** Rename, team assignment, and workflow editing (Phase 2) will land on the same page. Settings is shown to project members and org admins; the API itself still lets any signed-in user read a project's member list.
- **No automated UI tests in the repo yet.** The ticket page was exercised once in headless Chrome during development (tabs and keyboard navigation, collapsing panels, moving, assigning, commenting, editing, the viewer's read-only view, and a 420px-wide layout). Playwright end-to-end tests are planned (see the testing strategy); the steps above are the manual check.
- The `demo-phase-1` tag and image are created at the gate, after the demo is run by someone other than the author.
