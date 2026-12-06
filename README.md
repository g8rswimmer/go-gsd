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

Configuration is by environment variable; see [.env.example](.env.example).

## Demo

`make demo` starts the full stack from source with a clean database; `make demo-seed` loads demo data; `make demo-down` removes it. Per-phase demo scripts are in [docs/demos/](docs/demos/).

## License

MIT
