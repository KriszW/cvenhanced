-- +goose Up
-- cvenhanced:contract widens owner_locale_check to include de while keeping en and hu valid

-- Support German ('de') as a third interface locale alongside 'en' and 'hu'.
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.owner DROP CONSTRAINT IF EXISTS owner_locale_check;
ALTER TABLE identity.owner ADD CONSTRAINT owner_locale_check CHECK (locale IN ('en', 'hu', 'de'));

-- +goose Down
ALTER TABLE identity.owner DROP CONSTRAINT IF EXISTS owner_locale_check;
ALTER TABLE identity.owner ADD CONSTRAINT owner_locale_check CHECK (locale IN ('en', 'hu'));
