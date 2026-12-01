TEST_DB_PORT ?= 5433
TEST_DATABASE_URL ?= postgres://test:test@localhost:$(TEST_DB_PORT)/test?sslmode=disable
COMPOSE_TEST = docker compose --profile test

.PHONY: up test verify test-db

up:
	docker compose up --build

# Needs only Docker and make: Go and Node run inside the test images.
test: test-db
	$(COMPOSE_TEST) run --rm --build backend-test
	$(COMPOSE_TEST) run --rm --build frontend-test

# Uses the local Go and Node toolchains.
verify: test-db
	@unformatted="$$(gofmt -l backend)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	cd backend && go vet ./...
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 ./...
	cd frontend && npm ci --include=dev && npm run typecheck && npm test
	docker compose config -q
	$(COMPOSE_TEST) config -q

test-db:
	$(COMPOSE_TEST) up -d --wait postgres-test
