-- +goose Up
-- The alerts module's tables (D-11, D-12, A-13). The inbox and the outbox are the base's
-- notifications tables (opt-in shared migration `notifications`); these hold what is the
-- module's own.

-- The alert filter: one row (id 1), seeded from config at the first start, changed through
-- PUT /api/v1/alerts/filter (audited). `rule` is filter.Filter as JSON; its shape only grows.
CREATE TABLE alerts.filter (
    id          SMALLINT PRIMARY KEY CHECK (id = 1),
    rule        JSONB NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

-- Where matching stands in the listings feed: one row (id 1). The matching job locks it
-- (FOR UPDATE SKIP LOCKED), so one run at a time advances it, and it moves in the same
-- transaction as the notifications it wrote.
CREATE TABLE alerts.match_cursor (
    id          SMALLINT PRIMARY KEY CHECK (id = 1),
    position    TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

-- The last attempt to reach the Discord webhook (a delivery or a test message): when, and its
-- result code. Never the address.
CREATE TABLE alerts.discord_attempt (
    id            SMALLINT PRIMARY KEY CHECK (id = 1),
    attempted_at  TIMESTAMPTZ NOT NULL,
    result        TEXT NOT NULL
);

-- +goose Down
DROP TABLE alerts.discord_attempt;
DROP TABLE alerts.match_cursor;
DROP TABLE alerts.filter;
