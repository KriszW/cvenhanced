-- +goose Up
-- Required spoken languages extracted from each listing (ISO 639-1 lower-case codes, e.g. 'en',
-- 'de', 'hu'), for alerting and listing filters. Expand-only: a new column with a default.
SET LOCAL lock_timeout = '5s';
ALTER TABLE listings.listing ADD COLUMN required_languages text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE listings.listing DROP COLUMN required_languages;
