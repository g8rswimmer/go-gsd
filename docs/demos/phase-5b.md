# Demo: Phase 5b - People administration

Build tag: `demo-phase-5b`. Delivers: an org-admin **People** page (add a person, edit name, email, and role, reset a password, disable or re-enable an account), teams managed in the UI, an **Account** page where anyone changes their own name and password, and `gsd passwd` for recovering an install whose admins are locked out. It builds on the Phase 1-5 demos and changes no seed data: the script adds and disables a person live.

Requirements covered: FR-3 (teams in the UI), FR-66, FR-67, FR-68.

**Exit criterion:** an admin can bring a new person on, change their access, and shut their account off, entirely from the UI, and a disabled person is locked out at once.

## Run it

Requires Docker.

```sh
make demo-down    # only if you ran an earlier demo
make demo         # builds from source and starts the app and a clean Postgres
make demo-seed    # loads the demo organization (idempotent)
make demo-smoke   # optional: 177 scripted API checks
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`.

Accounts are the same as in the earlier demos (password `demo-password`): `admin@demo.test` (Alice, the only org admin), `bob@demo.test`, `carol@demo.test`, `dave@demo.test`. Use two browser windows, or one normal and one private, so you can be Alice and the new person at once.

## Demo script (web UI)

### Adding a person

| # | Step | Expected |
|---|------|----------|
| 1 | Sign in as `bob@demo.test` | The top bar shows **Reports** only, no **People** |
| 2 | Go to http://localhost:8080/people | "Only organization administrators can manage people and teams." |
| 3 | Sign in as `admin@demo.test` (other window) | **People** is in the top bar |
| 4 | Open **People** | **Accounts**: Alice (marked "you"), Bob, Carol, Dave, all Active, with **Edit**, **Reset password**, and **Disable** (not on your own row) |
| 5 | Under the table, add **Erin Early**, `erin@demo.test`, starting password `erin-starting-pass`, role member. Click **Add person** | "Erin Early was added."; she is in the table as Active; the form clears |
| 6 | Add her again | "a user with that email already exists" |
| 7 | In the other window, sign in as `erin@demo.test` / `erin-starting-pass` | She is in. She can read every project and change none |

### Access, role, and password

| # | Step | Expected |
|---|------|----------|
| 8 | As Alice, click **Edit** on Erin, change her name to **Erin Earlybird** and role to admin, **Save** | "Saved."; the row shows the new name and role admin. Set her back to member the same way |
| 9 | As Alice, open GSD's **Settings → Access** and add Erin as contributor. As Erin, open GSD-5 and comment "Hello from Erin" | She appears in the picker by her new name; the comment is posted |
| 10 | Click **Reset password** on Erin; type `short` and submit | The browser refuses it (12 characters minimum) |
| 11 | Type `erin-second-pass-1` and submit | "Password set for Erin Earlybird. Tell them the new password; they were signed out." |
| 12 | In Erin's window, reload | She is at the sign-in page: the reset ended her session. The old password is refused; `erin-second-pass-1` works |

### Disabling

| # | Step | Expected |
|---|------|----------|
| 13 | As Alice, click **Disable** on Erin | "Erin Earlybird was signed out and can no longer sign in."; her row is greyed and says Disabled, with an **Enable** button |
| 14 | In Erin's window, reload | Signed out. Signing in again fails with "invalid email or password" |
| 15 | As Alice, open a ticket's assignee picker, and **Settings → Access** | Erin is not offered |
| 16 | Open GSD-5 | Erin's comment is still there under her name: history is kept |
| 17 | On **People**, click **Enable** on Erin | Active again; she can sign in with `erin-second-pass-1`, and her project role is back |

### The last-admin guard

| # | Step | Expected |
|---|------|----------|
| 18 | As Alice (the only admin), **Edit** herself and set the role to member | "the organization needs at least one active administrator" |
| 19 | Set Erin to admin. Then **Edit** Alice and set her to member | Allowed: another admin exists. Sign in as Erin and set Alice back to admin, and Erin back to member, to continue |

### Teams

| # | Step | Expected |
|---|------|----------|
| 20 | Under **Teams**, create **Ops** | It appears with "No members." |
| 21 | Choose Erin in **Add a person** and click **Add** | A chip "Erin Earlybird ×" appears |
| 22 | Click the **×** | She is removed again |

### Your account

| # | Step | Expected |
|---|------|----------|
| 23 | As Erin, click her name in the top bar | **Your account** with her email, a Name form and a Password form |
| 24 | Change the name to `Erin E.` and save | "Saved."; the top bar shows the new name |
| 25 | Change the password with a wrong current password | "the current password is not correct" |
| 26 | Enter new passwords that differ | "The new passwords do not match." |
| 27 | Enter the right current password and a matching new one | "Password changed. You were signed out of your other sessions." She stays signed in here; any other browser she was signed in with is signed out |

### Operator recovery

| # | Step | Expected |
|---|------|----------|
| 28 | Run `docker compose -f deploy/demo/compose.yml run --rm -e GSD_PASSWD_EMAIL=admin@demo.test -e GSD_NEW_PASSWORD=a-new-admin-pass-1 app passwd` | It logs "password reset". Alice's sessions end; she signs in with the new password. The same command re-enables a disabled account |

## API spot checks

```sh
curl -c jar -H 'Content-Type: application/json' -d '{"email":"admin@demo.test","password":"demo-password"}' localhost:8080/api/v1/auth/login
curl -b jar 'localhost:8080/api/v1/users?include_disabled=true'                  # includes "disabled": true/false
curl -b jar -X PATCH -d '{"role":"member"}' localhost:8080/api/v1/users/ALICE_ID   # 400 while Alice is the only admin
curl -b jar -X POST localhost:8080/api/v1/users/ERIN_ID/disable                  # 200; the same call on yourself is a 400
# ids are in the first call's output ("id") and in the /users list
```

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| Only an org admin can add, edit, reset, disable, or enable a person; everyone else gets 403, a signed-out caller 401 | FR-66 |  |
| An admin can change a name, email (normalized), and role; bad input is 400, a taken email 409, an unknown user 404 | FR-66 |  |
| A new person can sign in; the People page shows them | FR-66 |  |
| Resetting a password ends that person's sessions and the old password stops working; an admin resetting their own keeps their session | FR-66 |  |
| Disabling ends sessions, blocks sign-in with the wrong-password message, hides the person from pickers, and keeps their history | FR-66 |  |
| A disabled person cannot be added to a project and is not notified, mentioned, or reminded | FR-66 |  |
| Enabling restores sign-in, roles, and team membership | FR-66 |  |
| The last active admin cannot be demoted or disabled; nobody can disable themself; a disabled admin does not count | FR-66 |  |
| Teams can be created, and members added and removed, in the UI | FR-3 |  |
| Anyone can change their own name; the current password is needed to change the password, and other sessions end | FR-67 |  |
| A member cannot change their role through `PATCH /me` | FR-67 |  |
| `gsd passwd` resets a password, ends sessions, and re-enables the account | FR-68 |  |
| The People page works at 400px wide with no horizontal scroll | usability |  |
| An upgraded Phase 5 database migrates up and back down | migration |  |
| `make demo-smoke` passes (177 checks) and can be re-run | plan: demo gate |  |
| CI green, including the demo job | plan: Phase 5b exit |  |

## Known limitations

- **No email.** An admin chooses a starting password and tells the person; there are no invitation or reset links, and no forced password change at first sign-in. Email arrives with FR-41 (post-MVP).
- **Users and teams cannot be deleted**, and teams cannot be renamed. Disabling is the way to retire an account (decision P60). A disabled person stays on their teams.
- **Assigning a ticket to a disabled account through the API is not refused**; the pickers do not offer them.
- **Changing someone's email changes their `@mention` name** (decision P65).
- **No in-app audit trail** of admin actions: they are written to the server log.
- **No sign-in rate limiting or lockout** yet (Phase 6), so an admin-set password is only as safe as the network is.
- **Sessions are not listed**, so a person cannot see or end their own other sessions except by changing their password.
- **The UI has been exercised in headless Chrome during development** (29 checks for this phase, plus every earlier script re-run), but there are no automated UI tests in the repo yet.
- The `demo-phase-5b` tag and image are created at the gate, after the demo is run by someone other than the author.
