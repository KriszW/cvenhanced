-- +goose Up

-- CV imports (D-06): an uploaded PDF, DOCX or JSON Resume and the CV draft read from it. The file
-- itself lives in the blob store under blob_key and is deleted 7 days after the upload
-- (file_deleted_at; it is personal data); the row and its draft are retired, never deleted.
-- A pending import is claimed by a worker until lease_until (attempts counts the claims).
CREATE TABLE candidate.cv_import (
    id               UUID PRIMARY KEY,
    owner_id         UUID NOT NULL,
    format           TEXT NOT NULL,
    file_name        TEXT NOT NULL,
    file_size        INTEGER NOT NULL CHECK (file_size >= 0),
    blob_key         TEXT NOT NULL UNIQUE,
    status           TEXT NOT NULL,
    error_code       TEXT NOT NULL DEFAULT '',
    text_stats       JSONB,
    draft            JSONB,
    flags            JSONB NOT NULL DEFAULT '[]',
    created_at       TIMESTAMPTZ NOT NULL,
    completed_at     TIMESTAMPTZ,
    applied_at       TIMESTAMPTZ,
    applied_mode     TEXT NOT NULL DEFAULT '',
    applied_revision INTEGER NOT NULL DEFAULT 0,
    discarded_at     TIMESTAMPTZ,
    file_deleted_at  TIMESTAMPTZ,
    lease_until      TIMESTAMPTZ,
    attempts         INTEGER NOT NULL DEFAULT 0
);

-- The import list: the owner's imports, newest first, paged by (created_at, id).
CREATE INDEX cv_import_owner_created_idx ON candidate.cv_import (owner_id, created_at DESC, id DESC);
-- The worker's queue and the file clean-up: only the few rows still to do.
CREATE INDEX cv_import_pending_idx ON candidate.cv_import (created_at) WHERE status = 'pending';
CREATE INDEX cv_import_file_kept_idx ON candidate.cv_import (created_at) WHERE file_deleted_at IS NULL;

-- Improvement suggestions (D-10): one row per analysis of the main CV. document is the CV the AI
-- analyses (cleared once it has answered); items holds the checks and the AI's suggestions with
-- their state (open, accepted, dismissed).
CREATE TABLE candidate.cv_suggestion_run (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL,
    status       TEXT NOT NULL,
    ai_status    TEXT NOT NULL,
    ai_error     TEXT NOT NULL DEFAULT '',
    locale       TEXT NOT NULL DEFAULT '',
    cv_revision  INTEGER NOT NULL CHECK (cv_revision >= 0),
    document     JSONB,
    items        JSONB NOT NULL DEFAULT '[]',
    dropped      JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    lease_until  TIMESTAMPTZ,
    attempts     INTEGER NOT NULL DEFAULT 0
);

-- The latest run of an owner, and the worker's queue.
CREATE INDEX cv_suggestion_run_owner_created_idx ON candidate.cv_suggestion_run (owner_id, created_at DESC, id DESC);
CREATE INDEX cv_suggestion_run_pending_idx ON candidate.cv_suggestion_run (created_at) WHERE ai_status = 'pending';

-- Imports and analyses are retired, never deleted by the app.
REVOKE DELETE ON candidate.cv_import, candidate.cv_suggestion_run FROM app_runtime;

-- +goose Down
DROP TABLE candidate.cv_suggestion_run;
DROP TABLE candidate.cv_import;
