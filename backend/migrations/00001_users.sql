-- +goose Up
CREATE TABLE users (
    id           bigserial PRIMARY KEY,
    first_name   text        NOT NULL,
    last_name    text        NOT NULL,
    email        text        UNIQUE,
    phone        text        CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
    city         text        NOT NULL,
    sms_opt_in   boolean     NOT NULL DEFAULT false,
    email_opt_in boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE user_events (
    id          bigserial PRIMARY KEY,
    user_id     bigint      NOT NULL REFERENCES users (id),
    type        text        NOT NULL CHECK (type IN ('add_to_cart', 'purchase')),
    occurred_at timestamptz NOT NULL
);

CREATE INDEX user_events_user_type_time_idx ON user_events (user_id, type, occurred_at);

-- +goose Down
DROP TABLE user_events;
DROP TABLE users;
