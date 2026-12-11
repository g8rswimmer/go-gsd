.PHONY: build test test-integration lint vet web run db-up db-down demo demo-seed demo-smoke demo-grooming demo-grooming-ui demo-retro demo-retro-data demo-retro-cards demo-retro-actions demo-retro-live demo-retro-ui demo-load demo-bench demo-bench-live a11y demo-replay demo-receiver demo-down ci

VERSION ?= dev
DEMO_COMPOSE := docker compose -f deploy/demo/compose.yml
TEST_DB_URL ?= postgres://gsd:gsd@localhost:5432/gsd?sslmode=disable

build: web
	go build -ldflags "-X main.version=$(VERSION)" -o bin/gsd ./cmd/gsd

web:
	cd web && npm ci && npm run build

test:
	go test ./...

test-integration: db-up
	GSD_TEST_DATABASE_URL="$(TEST_DB_URL)" go test -count=1 ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

run: db-up
	GSD_DATABASE_URL="$(TEST_DB_URL)" GSD_AUTO_MIGRATE=true go run ./cmd/gsd

db-up:
	docker compose up -d --wait db

db-down:
	docker compose down

ci: vet lint test

# Demo artifact (see docs/03-project-plan.md, "Phase gate").
demo:
	$(DEMO_COMPOSE) up -d --build --wait
	@echo "Demo running at http://localhost:$${GSD_PORT:-8080}"

demo-seed:
	$(DEMO_COMPOSE) run --rm app seed

demo-smoke:
	./scripts/demo-smoke.sh

demo-grooming:
	./scripts/demo-grooming.sh

# Sprint retrospectives through the API (the web screens are in docs/demos/phase-8-m1.md).
demo-retro:
	./scripts/demo-retro.sh

# The retro's sprint data through the API, checked against the seeded Sprint 1.
demo-retro-data:
	./scripts/demo-retro-data.sh

demo-retro-cards:
	./scripts/demo-retro-cards.sh

demo-retro-actions:
	./scripts/demo-retro-actions.sh

demo-retro-live:
	./scripts/demo-retro-live.sh

# The retro screens in real Chrome as two people (needs Chrome; see scripts/a11y).
demo-retro-ui:
	cd scripts/a11y && npm ci --silent && node retro-flow.mjs

# The same flow through the web UI in real Chrome, as two people at once (needs Chrome; see scripts/a11y).
demo-grooming-ui:
	cd scripts/a11y && npm ci --silent && node grooming-flow.mjs

# Performance check (docs/operator-guide.md, "Performance"): a LOAD project of 50,000 tickets
# with a year of history, then 30 simulated people against it. Fails if a board
# interaction's 95th percentile is over 200 ms. TICKETS, DURATION, USERS, and BOARD_P95 can be set.
# Thirty people at 200 ms needs a host with 4 or more CPUs (docs/operator-guide.md, "Sizing").
demo-load:
	$(DEMO_COMPOSE) run --rm app seed-load --tickets $${TICKETS:-50000}

demo-bench:
	$(DEMO_COMPOSE) run --rm app bench --url http://app:8080 --duration $${DURATION:-30s} --users $${USERS:-30} --board-p95 $${BOARD_P95:-200ms}

# The live streams, grooming's and a retro's: N people each hold a stream while it changes (needs `make demo-load`).
demo-bench-live:
	$(DEMO_COMPOSE) run --rm app bench-live --target grooming --url http://app:8080 --users $${USERS:-30} --rounds $${ROUNDS:-20} --fanout-p95 $${FANOUT_P95:-1s}
	$(DEMO_COMPOSE) run --rm app bench-live --target retro --url http://app:8080 --users $${USERS:-30} --rounds $${ROUNDS:-20} --fanout-p95 $${FANOUT_P95:-1s}

# Accessibility audit of every page, dark and light, desktop and phone (needs Chrome and a seeded demo).
a11y:
	cd scripts/a11y && npm ci && node a11y.mjs

# Send a recorded GitHub webhook to the demo, as if GitHub had:
#   make demo-replay EVENT=pr-opened KEY=GSD-12     (events: pr-opened pr-merged pr-closed pr-draft pr-reopened push ping)
demo-replay:
	$(DEMO_COMPOSE) run --rm app replay --url http://app:8080 --event $(EVENT) --key $(KEY) $(ARGS)

# Watch outbound webhooks arrive (add a webhook to http://receiver:9000 in Settings).
demo-receiver:
	$(DEMO_COMPOSE) logs -f --since 10m receiver

demo-down:
	$(DEMO_COMPOSE) down -v
