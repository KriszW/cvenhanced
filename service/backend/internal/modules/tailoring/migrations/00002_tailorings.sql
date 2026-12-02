-- +goose Up

-- Tailored CVs (D-09, D-10, D-12): one per request, several per listing (the newest ready one is
-- the listing's current one). The documents are the JSON of the CvDocument schema
-- (internal/platform/cvdoc); match, change_log and honesty_report the JSON of their schemas.
-- listing_title and listing_company are what the listing said when it was tailored (for the list
-- and the download's name). No CHECK on status, language or template: the service validates
-- them, and widening a CHECK later would be a contract change.
CREATE TABLE tailoring.tailoring (
    id                   UUID PRIMARY KEY,
    owner_id             UUID NOT NULL,
    listing_id           UUID NOT NULL,
    listing_title        TEXT NOT NULL DEFAULT '',
    listing_company      TEXT NOT NULL DEFAULT '',
    status               TEXT NOT NULL,
    language             TEXT NOT NULL,
    template_id          TEXT NOT NULL,
    include_cover_letter BOOLEAN NOT NULL DEFAULT false,
    source_cv_revision   INTEGER,
    source_document      JSONB,
    document             JSONB,
    revision             INTEGER NOT NULL DEFAULT 0,
    match                JSONB,
    change_log           JSONB NOT NULL DEFAULT '[]',
    honesty_report       JSONB,
    error_code           TEXT,
    -- The background job: attempts so far, when a pending one may run, and how long a running one
    -- belongs to the run that claimed it (claimed with SKIP LOCKED; a run past its lease loses it).
    attempts             INTEGER NOT NULL DEFAULT 0,
    next_attempt_at      TIMESTAMPTZ NOT NULL,
    lease_until          TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL,
    updated_at           TIMESTAMPTZ NOT NULL,
    completed_at         TIMESTAMPTZ
);

-- The list (newest first, keyset on created_at, id), per owner and per listing.
CREATE INDEX tailoring_owner_created_idx ON tailoring.tailoring (owner_id, created_at DESC, id DESC);
CREATE INDEX tailoring_owner_listing_idx ON tailoring.tailoring (owner_id, listing_id, created_at DESC, id DESC);
-- The job's work: only pending and running rows.
CREATE INDEX tailoring_due_idx ON tailoring.tailoring (next_attempt_at) WHERE status IN ('pending', 'running');

-- The cover letter of a tailoring (one; earlier texts in cover_letter_revision).
CREATE TABLE tailoring.cover_letter (
    tailoring_id    UUID PRIMARY KEY REFERENCES tailoring.tailoring (id),
    owner_id        UUID NOT NULL,
    status          TEXT NOT NULL,
    tone            TEXT NOT NULL,
    length          TEXT NOT NULL,
    language        TEXT NOT NULL,
    revision        INTEGER NOT NULL DEFAULT 0,
    content         JSONB,
    honesty_report  JSONB,
    error_code      TEXT,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL,
    lease_until     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);

CREATE INDEX cover_letter_due_idx ON tailoring.cover_letter (next_attempt_at) WHERE status IN ('pending', 'running');

-- Earlier texts of a cover letter: kept when a new letter is written or the owner edits it.
CREATE TABLE tailoring.cover_letter_revision (
    id           UUID PRIMARY KEY,
    tailoring_id UUID NOT NULL REFERENCES tailoring.tailoring (id),
    owner_id     UUID NOT NULL,
    revision     INTEGER NOT NULL CHECK (revision >= 1),
    content      JSONB NOT NULL,
    saved_at     TIMESTAMPTZ NOT NULL,
    replaced_at  TIMESTAMPTZ NOT NULL,
    UNIQUE (tailoring_id, revision)
);

-- Nothing of the tailoring module is ever deleted by the app: history is kept.
REVOKE DELETE ON tailoring.tailoring, tailoring.cover_letter, tailoring.cover_letter_revision FROM app_runtime;

-- +goose Down
DROP TABLE tailoring.cover_letter_revision;
DROP TABLE tailoring.cover_letter;
DROP TABLE tailoring.tailoring;
