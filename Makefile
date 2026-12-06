.PHONY: build test test-integration lint vet web run db-up db-down demo demo-seed demo-smoke demo-down ci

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

demo-down:
	$(DEMO_COMPOSE) down -v
