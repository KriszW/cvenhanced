-- +goose Up

-- Whether the owner ever chose an interface language (GET /api/v1/me locale_saved): a new owner's
-- locale is only the stored default, and the web app then shows the browser's language. Set by
-- PATCH /api/v1/me with a locale. The owner that exists already counts as having chosen when it
-- shows what the web app took for a choice until now: a display name or a language other than the
-- default (the profile form saves both together).
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.owner ADD COLUMN locale_saved BOOLEAN NOT NULL DEFAULT false;
UPDATE identity.owner SET locale_saved = true WHERE display_name <> '' OR locale <> 'en';

-- +goose Down
ALTER TABLE identity.owner DROP COLUMN locale_saved;
