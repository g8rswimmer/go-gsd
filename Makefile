.PHONY: build test test-integration lint vet web run db-up db-down demo demo-seed demo-smoke demo-replay demo-receiver demo-down ci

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

# Send a recorded GitHub webhook to the demo, as if GitHub had:
#   make demo-replay EVENT=pr-opened KEY=GSD-12     (events: pr-opened pr-merged pr-closed pr-draft pr-reopened push ping)
demo-replay:
	$(DEMO_COMPOSE) run --rm app replay --url http://app:8080 --event $(EVENT) --key $(KEY) $(ARGS)

# Watch outbound webhooks arrive (add a webhook to http://receiver:9000 in Settings).
demo-receiver:
	$(DEMO_COMPOSE) logs -f --since 10m receiver

demo-down:
	$(DEMO_COMPOSE) down -v
