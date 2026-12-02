-- +goose Up

-- Fill plans: one per form scan (D-15 to D-17), kept for the history and the audit. fills is the
-- JSON of the plan's fills in the form's order, file the CV it attaches (null when none). The
-- fields' labels are not kept, only what each key got. No CHECK on ai_status: the service
-- validates it, and widening a CHECK later would be a contract change.
CREATE TABLE autofill.plan (
    id          UUID PRIMARY KEY,
    owner_id    UUID NOT NULL,
    listing_id  UUID,
    page_url    TEXT NOT NULL,
    page_host   TEXT NOT NULL DEFAULT '',
    page_title  TEXT NOT NULL DEFAULT '',
    language    TEXT NOT NULL DEFAULT '',
    field_count INTEGER NOT NULL,
    fills       JSONB NOT NULL,
    file        JSONB,
    ai_status   TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX plan_owner_created_idx ON autofill.plan (owner_id, created_at DESC, id DESC);

-- The answer library: the owner's answers to application questions (D-16). question_key is the
-- question's normalised words (domain.QuestionKey): one active answer per key and owner. A retired
-- answer keeps its row (retired_at); search_text is the question and the answer folded for the
-- list's search.
CREATE TABLE autofill.answer (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL,
    question     TEXT NOT NULL,
    question_key TEXT NOT NULL,
    answer       TEXT NOT NULL,
    language     TEXT NOT NULL DEFAULT '',
    tags         TEXT[] NOT NULL DEFAULT '{}',
    origin       TEXT NOT NULL,
    was_ai_draft BOOLEAN NOT NULL DEFAULT false,
    field_type   TEXT NOT NULL DEFAULT '',
    source_host  TEXT NOT NULL DEFAULT '',
    listing_id   UUID,
    times_used   INTEGER NOT NULL DEFAULT 0,
    last_used_at TIMESTAMPTZ,
    search_text  TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL,
    retired_at   TIMESTAMPTZ
);

CREATE UNIQUE INDEX answer_owner_key_idx ON autofill.answer (owner_id, question_key) WHERE retired_at IS NULL;
CREATE INDEX answer_owner_created_idx ON autofill.answer (owner_id, created_at DESC, id DESC) WHERE retired_at IS NULL;

-- Plans and answers are history: the app retires answers, it never deletes anything.
REVOKE DELETE ON autofill.plan, autofill.answer FROM app_runtime;

-- +goose Down
DROP TABLE autofill.answer;
DROP TABLE autofill.plan;
