-- +goose Up
-- The daily Discord digest (A-18 item 5, D-29). Expand only: new tables, nothing the previous
-- release reads changes.

-- Matches waiting for the next digest, written by alerts.match in its transaction while the
-- delivery mode includes the digest, and taken (deleted) by alerts.digest in its transaction.
-- `snapshot` is the notification's snapshot (notice.Snapshot) as JSON.
CREATE TABLE alerts.digest_item (
    listing_id  UUID PRIMARY KEY,
    matched_at  TIMESTAMPTZ NOT NULL,
    snapshot    JSONB NOT NULL
);

CREATE INDEX digest_item_matched_at_idx ON alerts.digest_item (matched_at);

-- Where the digest stands: one row (id 1). `last_until` is the end of the last period handled
-- (the scheduled time of the last digest, or of a day with nothing to send), `last_day` that
-- period's local day. alerts.digest locks it (FOR UPDATE SKIP LOCKED), so one run at a time
-- moves it, in the same transaction as the digest notification.
CREATE TABLE alerts.digest_cursor (
    id          SMALLINT PRIMARY KEY CHECK (id = 1),
    last_until  TIMESTAMPTZ NOT NULL,
    last_day    TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

-- +goose Down
DROP TABLE alerts.digest_cursor;
DROP TABLE alerts.digest_item;