-- +goose Up
CREATE TABLE campaigns (
    id                   bigserial PRIMARY KEY,
    brief                text        NOT NULL CHECK (brief ~ '\S'),
    status               text        NOT NULL DEFAULT 'draft'
                                     CHECK (status IN ('draft', 'audience_ready')),
    segment_rule         jsonb,
    unsupported_criteria jsonb,
    matched_count        bigint,
    sms_eligible_count   bigint,
    email_eligible_count bigint,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE campaigns;
