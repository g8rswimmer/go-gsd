# Demo: Phase 0 - Foundations

Build tag: `demo-phase-0`. Delivers: repo scaffolding, config, logging, migrations, health endpoints, OpenAPI skeleton, embedded React shell, CI.

## Run it

Requires Docker.

```sh
make demo        # builds the image and starts app + clean Postgres
make demo-seed   # runs migrations and creates the default org (idempotent)
```

App: http://localhost:8080. Stop and wipe all data with `make demo-down`.

There are no logins yet; authentication arrives in Phase 1.

## Demo script

| # | Step | Expected |
|---|------|----------|
| 1 | Open http://localhost:8080 | "go-gsd" page; shows Version `demo` and Database `ready` |
| 2 | `curl localhost:8080/healthz` | `{"status":"ok"}` |
| 3 | `curl localhost:8080/readyz` | `{"status":"ok"}` |
| 4 | `docker compose -f deploy/demo/compose.yml stop db`, then `curl -i localhost:8080/readyz` | `503`, `{"status":"unavailable"}`; `/healthz` still `200` |
| 5 | `docker compose -f deploy/demo/compose.yml start db`, wait a few seconds, `curl localhost:8080/readyz` | `200` again |
| 6 | `curl localhost:8080/api/v1/version` | `{"version":"demo"}` |
| 7 | `curl -i localhost:8080/api/v1/nope` | `404` with a JSON body, not the HTML app |
| 8 | Open http://localhost:8080/some/client/route | The app shell loads (SPA fallback) |
| 9 | `make demo-seed` twice | Both succeed; the second changes nothing |
| 10 | `docker compose -f deploy/demo/compose.yml logs app` | Structured JSON logs, one `request` line per call, with `request_id` |

## Test checklist

| Check | Requirement | Pass? |
|-------|-------------|-------|
| `compose up` from a clean checkout works | NFR-2 | Y |
| Health and readiness endpoints behave as above | NFR-8 | Y |
| Structured logging with request IDs | NFR-8 | Y |
| Migrations apply on startup and are re-runnable | NFR-3 groundwork | Y |
| `orgs` table exists and a default org is seeded | D7 (`org_id` from day one) | Y |
| OpenAPI skeleton at `api/openapi.yaml` | NFR-5 | Y |
| CI green: vet, lint, tests with Postgres, web build, demo smoke test | Plan: Phase 0 exit | Y |

## Known limitations

- No authentication, users, or tickets yet.
- No Prometheus `/metrics` endpoint yet (NFR-8 partially met; planned with Phase 1 middleware).
- OpenAPI is not yet served or validated against handlers.
- The `demo-phase-0` tag and published image are created at the gate, after the demo is run by someone other than the author.
