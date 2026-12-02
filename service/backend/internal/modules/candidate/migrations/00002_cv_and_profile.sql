-- +goose Up

-- The main CV: one per owner (D-06). The document is the JSON of the CvDocument schema
-- (internal/platform/cvdoc, its schema_version inside); revision increases with every change.
CREATE TABLE candidate.main_cv (
    owner_id   UUID PRIMARY KEY,
    document   JSONB NOT NULL,
    revision   INTEGER NOT NULL CHECK (revision >= 1),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

-- Earlier versions of the main CV: the document as it was before each save, restore or photo
-- change. Retired, never deleted (the app role cannot delete them).
CREATE TABLE candidate.cv_revision (
    id          UUID PRIMARY KEY,
    owner_id    UUID NOT NULL,
    revision    INTEGER NOT NULL CHECK (revision >= 1),
    document    JSONB NOT NULL,
    saved_at    TIMESTAMPTZ NOT NULL,
    replaced_at TIMESTAMPTZ NOT NULL,
    UNIQUE (owner_id, revision)
);

-- The revision list: the owner's revisions, most recently replaced first, paged by (replaced_at, id).
CREATE INDEX cv_revision_owner_replaced_idx ON candidate.cv_revision (owner_id, replaced_at DESC, id DESC);

-- CV photos (D-08): re-encoded JPEGs in the blob store under blob_key. A replaced or removed photo
-- is retired, not deleted: earlier revisions (and later, tailored CVs) still name it.
CREATE TABLE candidate.cv_photo (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL,
    blob_key     TEXT NOT NULL UNIQUE,
    content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg')),
    size_bytes   INTEGER NOT NULL CHECK (size_bytes > 0),
    width        INTEGER NOT NULL CHECK (width > 0),
    height       INTEGER NOT NULL CHECK (height > 0),
    created_at   TIMESTAMPTZ NOT NULL,
    retired_at   TIMESTAMPTZ
);

CREATE INDEX cv_photo_owner_idx ON candidate.cv_photo (owner_id, created_at DESC);

-- The application profile (D-18): one per owner, the JSON of the ApplicationProfile schema.
-- References in it are other people's personal data: answered to the owner, never logged.
CREATE TABLE candidate.application_profile (
    owner_id   UUID PRIMARY KEY,
    profile    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

-- Nothing of the candidate module is ever deleted by the app: history is retired.
REVOKE DELETE ON candidate.main_cv, candidate.cv_revision, candidate.cv_photo, candidate.application_profile FROM app_runtime;

-- +goose Down
DROP TABLE candidate.application_profile;
DROP TABLE candidate.cv_photo;
DROP TABLE candidate.cv_revision;
DROP TABLE candidate.main_cv;
