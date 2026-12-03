# CLAUDE.md

Smart Campaign Composer: a marketer writes a campaign brief, Claude proposes a segment rule and SMS/email content, the backend validates, a human approves, a worker sends to a mock provider, a dashboard shows live status.

Core principle: **the LLM proposes, the backend enforces the rules, the human approves.**

## Map

- `DECISIONS.md` — every decision with its alternative and reason. Source of truth for "why".
- `docs/architecture.md` — services, data model, state machine, request path, delivery timing rules.
- `docs/plan.md` — slices D1..D10 with status.
- `backend/cmd/server` — one binary: `api` (also runs the delivery worker), `migrate`, `seed` subcommands.
- `backend/cmd/mockprovider` — mock SMS/email provider.
- `backend/internal/` — `segment` (DSL validate/compile), `content` (schema, render, limits), `llm` (interface, claude, mock), `campaign` (state machine, approve), `delivery` (queue, ticker, provider client, worker), `mockprovider`, `httpapi`, `store`.
- `backend/migrations/`, `frontend/` (Vue 3 + Vite + TypeScript).

## Commands

- `make up` — `docker compose up` with seed and mock provider.
- `make test` — backend and frontend tests, mock LLM only.
- `make verify` — invisible-character, repo guard and security-gate count checks (`scripts/`), gofmt check, go vet, `go test -race` against `postgres-test`, frontend typecheck and tests, `docker compose config`. The Stop hook runs it at the end of every task that changed code.
- No `make eval`: the segment eval was not built (DECISIONS #29). `make smoke` checks the API flow against the contract in mock mode instead (`scripts/smoke.sh`, DECISIONS #67).
- `make e2e` — full compose flow from brief to completed campaign.

## Invariants

1. LLM output never becomes SQL. Only the compiled segment DSL runs, with bound parameters.
2. No LLM output is persisted as usable before the validator passes. No silent truncation or auto-fix.
3. Campaign status changes only through `campaign.Transition` and its set form `campaign.FinishDelivered` (both `WHERE status = $from`).
4. `messages` rows are inserted only by the approve transaction. Never relax `UNIQUE (campaign_id, channel, user_id)`.
5. Consent filtering lives in the snapshot query, never only in the UI.
6. Delivery timing: at most 100 messages per channel in any 1-second window, retries included (one ticker per channel, 95/s); provider timeout < lease; 429 pauses the channel and does not consume attempts.
7. Tests never call the real Anthropic API. The Claude adapter is tested with `httptest` and recorded responses.
8. A test that needs Postgres fails, not skips, when the database is missing.
9. Claude API and SDK shapes are verified against the official docs before use, not written from memory.
10. Code, comments, commits and this file in English; UI strings, README, DECISIONS.md and `docs/` in Turkish.

## Workflow

- One slice per session. Read the slice's row in `docs/plan.md` first.
- A new architectural choice is proposed to the user first; then it gets a `DECISIONS.md` entry in the same three-line format.
- `make verify` runs automatically: the Stop hook (`.claude/hooks/verify-on-stop.sh`) runs it when `backend/`, `frontend/`, `scripts/`, `.claude/` or `Makefile` differs from `HEAD` and from the last green run. A red run blocks the stop and returns the failing lines; fix them, do not work around the hook. Full log: `.git/claude-verify.log`. A PostToolUse hook runs gofmt and the invisible-character check after every edit.
- Mid-task, run only the targeted `go test` package; full `make verify` is the Stop hook's job. Never build invisible or escaped test input as escape text in source (DECISIONS #48).
- Files under a settings `ask` rule (`DECISIONS.md`, security and fuzz tests, `backend/security-gates.min`, `eval/expected/`) change only through Edit or Write, never through Bash (`sed`, `perl`, `cat >>`, heredoc); Bash skips the `ask` prompt (DECISIONS #49).
- Before using an external API, SDK or tool shape, ask the `docs-researcher` agent (invariant 9).
- Slice start and end follow the skills `/slice-start <slice>` and `/slice-close <slice>` (`.claude/skills/`); a part is done only when `slice-close` says so.
- A new agent file may not be loaded in the session that writes it ("not found"). Define an agent one session before it is needed; if it is still not found, run a general-purpose agent with the same role file, model and effort (DECISIONS #52).
- Agent models and effort levels: DECISIONS #42.
- Never loosen, skip or delete a test to get green; if a test looks wrong, ask the user.
- If an assumption or a limit does not hold, stop and show the options; do not continue on a guess.
- Never commit unless asked. Never push.

## Answer style

- Reply in Turkish, technical terms in English.
- Short. Result first, then only the points the user must decide.
- Do not repeat in the answer what is already written in a file; point to the file.
- Tables only for comparisons.
