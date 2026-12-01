TEST_DB_PORT ?= 5433
TEST_DATABASE_URL ?= postgres://test:test@localhost:$(TEST_DB_PORT)/test?sslmode=disable
COMPOSE_TEST = docker compose --profile test

.PHONY: up test verify verify-steps test-db

VERIFY_LOCK = .verify.lock

up:
	docker compose up --build

# Needs only Docker and make: Go and Node run inside the test images.
test: test-db
	$(COMPOSE_TEST) run --rm --build backend-test
	$(COMPOSE_TEST) run --rm --build frontend-test

# Uses the local Go and Node toolchains. mkdir is atomic, so a second verify
# waits here instead of sharing node_modules and the test database (DECISIONS #47).
verify:
	@until mkdir $(VERIFY_LOCK) 2>/dev/null; do \
		echo "waiting for another make verify; remove $(VERIFY_LOCK) if none is running"; sleep 2; \
	done; \
	trap 'rmdir $(VERIFY_LOCK)' EXIT; trap 'exit 1' INT TERM; \
	$(MAKE) --no-print-directory verify-steps

verify-steps: test-db
	@unformatted="$$(gofmt -l backend)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	cd backend && go vet ./...
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 ./...
	cd frontend && npm ci --include=dev && npm run typecheck && npm test
	docker compose config -q
	$(COMPOSE_TEST) config -q

test-db:
	$(COMPOSE_TEST) up -d --wait postgres-test
