# Install guide

This installs go-gsd on one Linux host with Docker, behind HTTPS, in about fifteen minutes. For trying it out first, see the demo in the [README](../README.md#demo). For running it afterwards (backups, upgrades, monitoring), see the [operator guide](operator-guide.md).

## What you need

- A host with Docker and the Docker Compose plugin. 2 CPUs and 2 GB of memory suits about 10 active people, even on a project of 50,000 tickets; for 30 active people use 4 or more CPUs (the operator guide's "Sizing" has the measurements).
- A DNS name pointing at the host, and ports 80 and 443 open to the internet. Caddy gets and renews the certificate by itself.
- About 1 GB of disk to start. A year of history for a busy team is a few hundred megabytes of database.

go-gsd is one Go binary (the web UI is built into it) and a PostgreSQL database. The compose file below adds Caddy for HTTPS; any reverse proxy works (see [Another proxy](#another-reverse-proxy)).

## 1. Get the files

You only need the `deploy/` directory of this repository:

```sh
git clone --depth 1 --branch v0.1.0 https://github.com/g8rswimmer/go-gsd.git
cd go-gsd/deploy
cp .env.production.example .env
```

## 2. Fill in `.env`

Open `.env` and set:

| Setting | What to put |
|---------|-------------|
| `GSD_DOMAIN` | The address people will use, such as `gsd.example.com`. |
| `POSTGRES_PASSWORD` | A new password for the database: `openssl rand -base64 24`. |
| `GSD_ADMIN_EMAIL`, `GSD_ADMIN_PASSWORD` | The first administrator. The password must be at least 12 characters. They can change it afterwards under their name in the top bar. |
| `GSD_SECRET_KEY` | `openssl rand -base64 32`. It encrypts the signing secrets of outbound webhooks. **Keep a copy:** without it, saved webhooks cannot be used and must be recreated. |
| `GSD_GITHUB_WEBHOOK_SECRET` | Optional. Leave empty until you connect GitHub (below). |
| `GSD_METRICS_TOKEN` | Optional. Set it (16+ characters) to let a monitoring system read `/metrics`. |
| `GSD_VERSION` | The release to run. |

`.env` holds secrets. Keep it out of version control, and readable by you only: `chmod 600 .env`.

## 3. Start it

```sh
docker compose up -d
docker compose ps          # db, app, and caddy should be running (healthy)
docker compose logs app    # "listening" with the version
```

Open `https://<your domain>` and sign in with the administrator you set. The first start creates the schema (`GSD_AUTO_MIGRATE`) and the administrator.

## 4. Set up your people and your first project

1. **People** in the top bar: add each person (name, email, a starting password you tell them), and make a second person an administrator so that one lost password is not a lockout.
2. **Projects → New project**: pick a key (it becomes the prefix of ticket IDs, such as `GSD-42`) and a method, Kanban or Scrum. The person who creates it is its project admin.
3. In the project's **Settings → Access**, add the people who will change it, as contributors (tickets and comments), maintainers (also workflow, boards, sprints), or project admins (also membership). Everyone in the organization can *view* every project.

## Connecting GitHub (optional)

Branches, pull requests, and commits that name a ticket (`GSD-42`) are linked to it, and merged pull requests can move it to Done.

1. Choose a secret: `openssl rand -hex 32`. Put it in `.env` as `GSD_GITHUB_WEBHOOK_SECRET` and run `docker compose up -d` to apply it.
2. In the GitHub repository: **Settings → Webhooks → Add webhook**. Payload URL `https://<your domain>/api/v1/integrations/github/webhook`, content type `application/json`, the secret from step 1, and select the events *Pull requests*, *Pushes*, and *Branch or tag creation* (and deletion).
3. In the go-gsd project: **Settings → Integrations**, set the rules (for example "pull request opened moves to Code Review; merged moves to Done"). Until a maintainer sets rules, pull requests are only linked.

One secret serves the whole installation, so every repository you connect uses the same one.

## Upgrading

```sh
cd go-gsd/deploy
# Back up first (operator guide, "Backups"), then:
sed -i 's/^GSD_VERSION=.*/GSD_VERSION=v0.2.0/' .env
docker compose pull
docker compose up -d
```

The server applies new migrations when it starts. There is no automatic downgrade: to go back, restore the backup taken before the upgrade and start the older version.

## Another reverse proxy

Anything that terminates HTTPS and forwards to port 8080 works. Three things matter:

- Pass the original **`Host`** header through. The server compares it with the browser's `Origin` to refuse cross-site requests; a proxy that rewrites `Host` makes every change fail with "cross-origin request rejected".
- Set `GSD_COOKIE_SECURE=true` so session cookies are sent only over HTTPS.
- If the proxy sets `X-Forwarded-For`, and there is **exactly one** proxy in front, set `GSD_TRUST_PROXY=true` so that sign-in limits count each client separately instead of counting the proxy's address. Do not set it when clients can reach the server directly: the header is theirs to forge.

## Without Docker Compose

Run the image or the binary directly; it needs a PostgreSQL 14 or later and the settings in the [operator guide's configuration reference](operator-guide.md#configuration). For example:

```sh
docker run -d --name gsd --restart unless-stopped -p 127.0.0.1:8080:8080 \
  -e GSD_DATABASE_URL='postgres://gsd:PASSWORD@db-host:5432/gsd?sslmode=require' \
  -e GSD_AUTO_MIGRATE=true -e GSD_COOKIE_SECURE=true -e GSD_SECRET_KEY="$(cat secret-key)" \
  -e GSD_ADMIN_EMAIL=you@example.com -e GSD_ADMIN_PASSWORD='a-long-password' \
  ghcr.io/g8rswimmer/go-gsd:v0.1.0
```

## If something goes wrong

| Symptom | Likely cause |
|---------|--------------|
| `docker compose up` stops with "set X in .env" | A required value in `.env` is empty. |
| The browser shows a certificate error | `GSD_DOMAIN` does not resolve to this host yet, or ports 80/443 are blocked. `docker compose logs caddy` says which. |
| Everything you change fails with "cross-origin request rejected" | The proxy is not passing the original `Host` header. |
| Sign-in works but you are signed out at once | `GSD_COOKIE_SECURE=true` over plain HTTP: serve over HTTPS or turn it off for a local test. |
| "too many failed sign-ins" for everybody | `GSD_TRUST_PROXY` is off behind a proxy, so every client looks like the proxy. Turn it on (one proxy only). |
| The app restarts in a loop | `docker compose logs app`. A bad `GSD_*` value is reported by name at start. |
| Locked out: no administrator can sign in | On the host: `docker compose run --rm -e GSD_PASSWD_EMAIL=you@example.com -e GSD_NEW_PASSWORD='a-new-long-password' app passwd`. |
