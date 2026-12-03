TEST_DB_PORT ?= 5433
TEST_DATABASE_URL ?= postgres://test:test@localhost:$(TEST_DB_PORT)/test?sslmode=disable
COMPOSE_TEST = docker compose --profile test

.PHONY: up test smoke e2e reset-data verify verify-steps test-db ai-sessions

VERIFY_LOCK = .verify.lock

up:
	docker compose up --build

# Needs only Docker and make: Go and Node run inside the test images.
test: test-db
	$(COMPOSE_TEST) run --rm --build backend-test
	$(COMPOSE_TEST) run --rm --build frontend-test

# Starts the api in mock mode, whatever .env says, and walks one campaign
# through it. Needs Docker, curl and jq. Leaves the api running in mock mode.
smoke:
	LLM_MODE=mock LLM_MOCK_SCENARIO=valid LLM_MOCK_DELAY=0s docker compose up -d --build api
	scripts/smoke.sh

# Starts the whole system in mock mode, whatever .env says, and drives the real
# page with Playwright until a campaign completes. Not part of verify. Needs
# Docker and Node; downloads a headless Chromium once. Leaves the api running in
# mock mode. The restart is needed because nginx resolves the api address only
# when it starts, and a recreated api may get another one.
e2e:
	LLM_MODE=mock LLM_MOCK_SCENARIO=valid LLM_MOCK_DELAY=0s docker compose up -d --build web
	docker compose restart web
	cd e2e && npm ci --include=dev && npx playwright install --only-shell chromium
	cd e2e && npm run typecheck && npm test

# Deletes every campaign and message of the local database and seeds the users
# again. There is no undo.
reset-data:
	docker compose run --rm --build migrate migrate
	docker compose run --rm migrate seed -reset

# Uses the local Go and Node toolchains. mkdir is atomic, so a second verify
# waits here instead of sharing node_modules and the test database. The holder
# writes its PID; a lock whose process is gone, or that has no PID after a
# minute, is stale and removed (DECISIONS #47).
verify:
	@while ! mkdir $(VERIFY_LOCK) 2>/dev/null; do \
		holder="$$(cat $(VERIFY_LOCK)/pid 2>/dev/null)"; \
		if [ -n "$$holder" ] && ! kill -0 "$$holder" 2>/dev/null; then \
			echo "removing stale $(VERIFY_LOCK) of exited process $$holder"; \
			rm -f $(VERIFY_LOCK)/pid; rmdir $(VERIFY_LOCK) 2>/dev/null; continue; \
		fi; \
		if [ -z "$$holder" ] && [ -n "$$(find $(VERIFY_LOCK) -maxdepth 0 -mmin +1 2>/dev/null)" ]; then \
			echo "removing stale $(VERIFY_LOCK) without a PID"; \
			rmdir $(VERIFY_LOCK) 2>/dev/null; continue; \
		fi; \
		echo "waiting for make verify (PID $${holder:-unknown})"; sleep 2; \
	done; \
	echo $$$$ >$(VERIFY_LOCK)/pid; \
	trap 'rm -f $(VERIFY_LOCK)/pid; rmdir $(VERIFY_LOCK)' EXIT; trap 'exit 1' INT TERM; \
	$(MAKE) --no-print-directory verify-steps

# npm ci runs only when package-lock.json differs from the last install.
verify-steps: test-db
	scripts/check-invisible.pl
	scripts/check-guards.sh
	node --test scripts/ai-sessions.test.ts
	@unformatted="$$(gofmt -l backend)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi
	cd backend && go vet ./...
	cd backend && TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 ./...
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' scripts/check-security-gates.sh
	@cd frontend && hash="$$( (sha256sum package-lock.json 2>/dev/null || shasum -a 256 package-lock.json) | cut -d' ' -f1)"; \
	if [ "$$(cat node_modules/.package-lock.sha256 2>/dev/null)" != "$$hash" ]; then \
		echo "npm ci --include=dev"; npm ci --include=dev && echo "$$hash" >node_modules/.package-lock.sha256; \
	fi
	cd frontend && npm run typecheck && npm test
	docker compose config -q
	$(COMPOSE_TEST) config -q

test-db:
	$(COMPOSE_TEST) up -d --wait postgres-test

# Rewrites ai-sessions/ from the local Claude Code transcripts. Needs Node 24
# and ~/scc-mask.txt, so it runs only on the author's machine.
ai-sessions:
	node scripts/ai-sessions.ts
