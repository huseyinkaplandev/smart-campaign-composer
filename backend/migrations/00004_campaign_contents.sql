-- +goose Up
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check
    CHECK (status IN ('draft', 'audience_ready', 'content_ready'));

CREATE TABLE campaign_contents (
    campaign_id     bigint      PRIMARY KEY REFERENCES campaigns (id),
    sms_body        text        NOT NULL CHECK (sms_body ~ '\S'),
    email_subject   text        NOT NULL CHECK (email_subject ~ '\S'),
    email_preheader text        NOT NULL CHECK (email_preheader ~ '\S'),
    email_body      text        NOT NULL CHECK (email_body ~ '\S'),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE campaign_contents;
UPDATE campaigns SET status = 'audience_ready' WHERE status = 'content_ready';
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check CHECK (status IN ('draft', 'audience_ready'));
