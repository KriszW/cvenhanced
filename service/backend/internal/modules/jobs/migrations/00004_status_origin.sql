-- +goose Up

-- Who made each status change (A-09): `manual` (the owner in the web app, or a client that does
-- not say), `extension_auto` (the browser extension by itself, when it saw the owner send an
-- application) or `extension_manual` (the owner's click in the extension). Every change recorded
-- before this column existed was the owner's own: the default says so, and the previous release,
-- which does not know the column, keeps writing it. No CHECK constraint: a new origin would need a
-- contract migration to widen it; the service validates the values.
SET LOCAL lock_timeout = '5s';
ALTER TABLE jobs.listing_status_change ADD COLUMN origin text NOT NULL DEFAULT 'manual';

-- +goose Down
ALTER TABLE jobs.listing_status_change DROP COLUMN origin;
