-- +goose Up
CREATE TABLE llm_calls (
    id                bigserial PRIMARY KEY,
    campaign_id       bigint      NOT NULL REFERENCES campaigns (id),
    kind              text        NOT NULL CHECK (kind IN ('segment', 'content')),
    attempt           smallint    NOT NULL CHECK (attempt IN (1, 2)),
    model             text        NOT NULL,
    prompt_version    text        NOT NULL,
    raw_output        text        NOT NULL,
    stop_reason       text        NOT NULL,
    validation_errors jsonb       NOT NULL,
    passed            boolean     NOT NULL,
    error_kind        text        NOT NULL,
    latency_ms        bigint      NOT NULL,
    input_tokens      bigint      NOT NULL,
    output_tokens     bigint      NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX llm_calls_campaign_created ON llm_calls (campaign_id, created_at);

-- +goose Down
DROP TABLE llm_calls;
