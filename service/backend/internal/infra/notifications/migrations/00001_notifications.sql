-- +goose Up

-- In-app inbox: the source of truth for every user-facing message (package notifications).
-- Applied only by services that use the package; version table goose_notifications.
CREATE TABLE notification (
    -- UUIDv7, so ordering by id is ordering by creation (inbox paging uses it as the cursor).
    id          UUID PRIMARY KEY,
    user_id     TEXT NOT NULL,
    type        TEXT NOT NULL,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    -- Same-origin path the notification opens, e.g. /dispensers/3.
    link        TEXT,
    data        JSONB NOT NULL DEFAULT '{}',
    -- Lets a producer that may run twice notify once.
    dedupe_key  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at     TIMESTAMPTZ
);

CREATE INDEX notification_user_idx ON notification (user_id, id DESC);
CREATE INDEX notification_unread_idx ON notification (user_id) WHERE read_at IS NULL;
CREATE UNIQUE INDEX notification_dedupe_idx ON notification (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- Outbox: one row per notification and external channel, written in the producer's transaction
-- and worked off by the delivery job.
CREATE TABLE notification_delivery (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    notification_id  UUID NOT NULL REFERENCES notification (id),
    channel          TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed', 'cancelled')),
    attempts         INT NOT NULL DEFAULT 0,
    -- While a job works on the row this is its lease expiry; afterwards the next retry time.
    next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- An error code from the sender (e.g. "mailbox_full"), never message content.
    last_error       TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at      TIMESTAMPTZ,
    CONSTRAINT notification_delivery_channel_key UNIQUE (notification_id, channel)
);

CREATE INDEX notification_delivery_due_idx ON notification_delivery (next_attempt_at) WHERE status = 'pending';

-- Per-user, per-type switch for external channels (the inbox is always on). No row: the
-- type's default applies.
CREATE TABLE notification_preference (
    user_id     TEXT NOT NULL,
    type        TEXT NOT NULL,
    channel     TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, type, channel)
);

-- +goose Down
DROP TABLE notification_preference;
DROP TABLE notification_delivery;
DROP TABLE notification;
