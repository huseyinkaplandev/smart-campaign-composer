# CLAUDE.md

Smart Campaign Composer: a marketer writes a campaign brief, Claude proposes a segment rule and SMS/email content, the backend validates, a human approves, a worker sends to a mock provider, a dashboard shows live status.

Core principle: **the LLM proposes, the backend enforces the rules, the human approves.**

## Map

- `DECISIONS.md` — every decision with its alternative and reason. Source of truth for "why".
- `docs/architecture.md` — services, data model, state machine, request path, delivery timing rules.
- `docs/plan.md` — slices D1..D10 with status.
- `backend/cmd/server` — one binary: `api`, `worker`, `migrate`, `seed` subcommands.
- `backend/cmd/mockprovider` — mock SMS/email provider.
- `backend/internal/` — `segment` (DSL validate/compile), `content` (schema, render, limits), `llm` (interface, claude, mock), `campaign` (state machine, approve), `delivery` (queue, limiter, worker), `httpapi`, `store`.
- `backend/migrations/`, `frontend/` (Vue 3 + Vite + TypeScript), `eval/`.

## Commands

- `make up` — `docker compose up` with seed and mock provider.
- `make test` — backend and frontend tests, mock LLM only.
- `make verify` — gofmt check, go vet, `go test -race` against `postgres-test`, frontend typecheck and tests, `docker compose config`. Run at the end of every task.
- `make eval` — segment eval against the real Claude API. Needs `ANTHROPIC_API_KEY`. Not part of `make test`.
- `make e2e` — full compose flow from brief to completed campaign.

## Invariants

1. LLM output never becomes SQL. Only the compiled segment DSL runs, with bound parameters.
2. No LLM output is persisted as usable before the validator passes. No silent truncation or auto-fix.
3. Campaign status changes only through the transition function (`WHERE status = $from`).
4. `messages` rows are inserted only by the approve transaction. Never relax `UNIQUE (campaign_id, channel, user_id)`.
5. Consent filtering lives in the snapshot query, never only in the UI.
6. Delivery timing: at most 100 messages per channel in any 1-second window, retries included (rate 95/s, burst 5); provider timeout < lease; 429 pauses the channel and does not consume attempts.
7. Tests never call the real Anthropic API. The Claude adapter is tested with `httptest` and recorded responses.
8. A test that needs Postgres fails, not skips, when the database is missing.
9. Claude API and SDK shapes are verified against the official docs before use, not written from memory.
10. Code, comments, commits and this file in English; UI strings, README, DECISIONS.md and `docs/` in Turkish.

## Workflow

- One slice per session. Read the slice's row in `docs/plan.md` first.
- A new architectural choice is proposed to the user first; then it gets a `DECISIONS.md` entry in the same three-line format.
- End of slice: `make verify` green, then run the `reviewer` agent with the slice id, `git diff` output and changed file list in the prompt. Report its findings; fix only what the user accepts. Update the slice's status in `docs/plan.md`.
- Never commit unless asked. Never push.

## Answer style

- Reply in Turkish, technical terms in English.
- Short. Result first, then only the points the user must decide.
- Do not repeat in the answer what is already written in a file; point to the file.
- Tables only for comparisons.
