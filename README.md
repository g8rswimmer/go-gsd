# go-gsd

Get shit done: a ticket management system for developers, with Scrum and Kanban support and flow metrics. See [docs/](docs/README.md) for requirements, architecture, and the project plan.

## Development

Requires Go, Node 22+, and Docker.

```sh
make db-up             # Postgres on :5432
make web               # build the frontend into web/dist (embedded in the binary)
make run               # run the server on :8080 (applies migrations)
make test              # unit tests
make test-integration  # unit + integration tests against Postgres
make lint
```

Frontend dev server with hot reload: `cd web && npm run dev` (proxies API calls to :8080).

Configuration is by environment variable; see [.env.example](.env.example). The integrations are off until configured: `GSD_GITHUB_WEBHOOK_SECRET` switches on the GitHub webhook, and `GSD_SECRET_KEY` (`openssl rand -base64 32`) lets projects add outbound webhooks.

## Demo

```sh
make demo         # full stack from source with a clean database, on :8080
make demo-seed    # demo organization: users, projects, tickets, history
make demo-smoke   # scripted API checks against the running stack
make demo-down    # stop and delete all demo data

make demo-replay EVENT=pr-merged KEY=GSD-12   # send a recorded GitHub webhook, as GitHub would
make demo-receiver                            # watch outbound webhooks arrive
```

The seed only loads into an empty database. After upgrading, run `make demo-down` first so the new demo data (boards, sprints, eight weeks of ticket history for the reports) is created.

Admins manage people under **People** in the top bar (add, edit, reset a password, disable). Anyone can change their own name and password under their name. If every admin is locked out, run `GSD_PASSWD_EMAIL=you@example.com GSD_NEW_PASSWORD=... gsd passwd` on the server.

Demo logins (password `demo-password`): `admin@demo.test`, `bob@demo.test`, `carol@demo.test`, `dave@demo.test`. Per-phase demo scripts and test checklists are in [docs/demos/](docs/demos/).

## Running a published image

Tagged phases are published to `ghcr.io/g8rswimmer/go-gsd:<tag>` (for example `demo-phase-1`). The image needs a Postgres and its configuration in the environment:

```sh
docker run --rm -p 8080:8080 \
  -e GSD_DATABASE_URL='postgres://gsd:gsd@host.docker.internal:5432/gsd?sslmode=disable' \
  -e GSD_AUTO_MIGRATE=true \
  -e GSD_ADMIN_EMAIL=admin@example.com -e GSD_ADMIN_PASSWORD='a-long-password' \
  ghcr.io/g8rswimmer/go-gsd:demo-phase-1
```

`GSD_ADMIN_EMAIL` and `GSD_ADMIN_PASSWORD` create the first org admin on startup. Set `GSD_COOKIE_SECURE=true` when serving over HTTPS. Behind a reverse proxy, pass the original `Host` header through (the CSRF check compares it with the request `Origin`). To load the demo data into that database, run the same image with the argument `seed`.

## License

MIT
