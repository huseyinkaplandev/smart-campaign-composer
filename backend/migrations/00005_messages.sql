-- +goose Up
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check
    CHECK (status IN ('draft', 'audience_ready', 'content_ready', 'sending', 'completed', 'failed'));
ALTER TABLE campaigns ADD COLUMN approved_at timestamptz;

CREATE TABLE messages (
    id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
    campaign_id         bigint      NOT NULL REFERENCES campaigns (id),
    channel             text        NOT NULL CHECK (channel IN ('sms', 'email')),
    user_id             bigint      NOT NULL REFERENCES users (id),
    recipient           text        NOT NULL CHECK (recipient ~ '\S'),
    rendered_subject    text,
    rendered_preheader  text,
    rendered_body       text        NOT NULL CHECK (rendered_body ~ '\S'),
    status              text        NOT NULL DEFAULT 'queued'
                                    CHECK (status IN ('queued', 'sending', 'sent', 'failed')),
    attempts            integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at     timestamptz NOT NULL DEFAULT now(),
    locked_until        timestamptz,
    claim_id            uuid,
    last_error          text,
    provider_message_id text,
    sent_at             timestamptz,
    CONSTRAINT messages_once_per_recipient UNIQUE (campaign_id, channel, user_id),
    CONSTRAINT messages_sms_length CHECK (channel <> 'sms' OR char_length(rendered_body) <= 160),
    CONSTRAINT messages_subject_length CHECK (char_length(rendered_subject) <= 80),
    CONSTRAINT messages_email_parts
        CHECK (CASE channel
               WHEN 'email' THEN rendered_subject IS NOT NULL AND rendered_preheader IS NOT NULL
               ELSE rendered_subject IS NULL AND rendered_preheader IS NULL END),
    CONSTRAINT messages_claim CHECK ((status = 'sending') = (claim_id IS NOT NULL AND locked_until IS NOT NULL))
);

CREATE INDEX messages_queue_idx ON messages (channel, next_attempt_at) WHERE status = 'queued';
CREATE INDEX messages_claimed_idx ON messages (locked_until) WHERE status = 'sending';
CREATE INDEX messages_campaign_status_idx ON messages (campaign_id, status);

-- +goose Down
-- The old constraint rejects an approved campaign, so this migration rolls back
-- as a whole then: an approved campaign must not become approvable again.
DROP TABLE messages;
ALTER TABLE campaigns DROP COLUMN approved_at;
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check
    CHECK (status IN ('draft', 'audience_ready', 'content_ready'));
