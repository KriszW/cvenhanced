-- +goose Up

-- Interview preparation (D-30): versions per tailoring, each written by the background job like a
-- cover letter. content and honesty_report are the JSON of the preparation and its honesty check
-- (internal/modules/tailoring/domain); owner_notes the owner's notes and answer drafts per
-- question and the ticked checklist entries. A new table only (expand-only). No CHECK on status,
-- focus or language: the service validates them.
CREATE TABLE tailoring.interview_prep (
    id              UUID PRIMARY KEY,
    tailoring_id    UUID NOT NULL REFERENCES tailoring.tailoring (id),
    owner_id        UUID NOT NULL,
    version         INTEGER NOT NULL CHECK (version >= 1),
    status          TEXT NOT NULL,
    focus           JSONB NOT NULL DEFAULT '[]',
    question_count  INTEGER NOT NULL,
    language        TEXT NOT NULL,
    content         JSONB,
    honesty_report  JSONB,
    owner_notes     JSONB NOT NULL DEFAULT '{}',
    error_code      TEXT,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL,
    lease_until     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    completed_at    TIMESTAMPTZ,
    UNIQUE (tailoring_id, version)
);

-- The versions of a tailoring, newest first (keyset on created_at, id).
CREATE INDEX interview_prep_tailoring_idx ON tailoring.interview_prep (tailoring_id, created_at DESC, id DESC);
-- The job's work: only pending and running rows.
CREATE INDEX interview_prep_due_idx ON tailoring.interview_prep (next_attempt_at) WHERE status IN ('pending', 'running');

-- Like everything of the tailoring module, never deleted by the app.
REVOKE DELETE ON tailoring.interview_prep FROM app_runtime;

-- +goose Down
DROP TABLE tailoring.interview_prep;
