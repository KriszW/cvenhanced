-- +goose Up

-- The cover letter a plan attaches to cover letter upload fields (domain.PlanCoverLetterFile:
-- the tailoring and the file name), null when no fill attaches one. Nullable: plans stored
-- before have none, and the previous release does not write it.
SET LOCAL lock_timeout = '5s';
ALTER TABLE autofill.plan ADD COLUMN cover_letter_file JSONB;

-- +goose Down
ALTER TABLE autofill.plan DROP COLUMN cover_letter_file;
