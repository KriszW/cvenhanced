-- +goose Up

-- Server-side sessions for OpenID Connect sign-in (internal/infra/oidclogin.SessionStore).
-- Only SHA-256 hashes of browser refresh cookies are stored, never the cookie value.
-- Expand-only (new table and indexes; general rules §6).
CREATE TABLE identity.session (
    id                     UUID PRIMARY KEY,
    subject                TEXT NOT NULL,
    username               TEXT NOT NULL,
    display_name           TEXT NOT NULL,
    roles                  TEXT[] NOT NULL DEFAULT '{}',
    refresh_token_hash     BYTEA NOT NULL UNIQUE,
    provider_refresh_token TEXT NOT NULL DEFAULT '',
    created_at             TIMESTAMPTZ NOT NULL,
    last_refreshed_at      TIMESTAMPTZ NOT NULL,
    idle_expires_at        TIMESTAMPTZ NOT NULL,
    absolute_expires_at    TIMESTAMPTZ NOT NULL,
    revoked_at             TIMESTAMPTZ,
    revoke_reason          TEXT
);

CREATE INDEX session_subject_idx ON identity.session (subject);
CREATE INDEX session_ended_idx ON identity.session (revoked_at, idle_expires_at, absolute_expires_at);

-- +goose Down
DROP TABLE identity.session;
