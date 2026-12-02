-- +goose Up
-- Retention (A-18 item 7, D-29): the job listings.retention drops the description of a listing not
-- seen for a while and marks it here; the row and every other field stay for retention/dedupe.
-- Expand-only: a new column with a default.
SET LOCAL lock_timeout = '5s';
ALTER TABLE listings.listing ADD COLUMN description_trimmed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE listings.listing DROP COLUMN description_trimmed;
