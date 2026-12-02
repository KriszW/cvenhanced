-- +goose Up

-- Restricted runtime role for the IdP service. Separate from app_runtime so the main backend
-- never reads password hashes, private signing keys, auth codes, or sessions.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'idp_runtime') THEN
        CREATE ROLE idp_runtime NOLOGIN;
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT pg_has_role(current_user, 'idp_runtime', 'MEMBER') THEN
        EXECUTE format('GRANT idp_runtime TO %I', current_user);
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
END
$$;
-- +goose StatementEnd

CREATE SCHEMA IF NOT EXISTS idp;
REVOKE ALL ON SCHEMA idp FROM PUBLIC;
GRANT USAGE ON SCHEMA idp TO idp_runtime;

ALTER DEFAULT PRIVILEGES IN SCHEMA idp GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO idp_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA idp GRANT USAGE, SELECT ON SEQUENCES TO idp_runtime;

CREATE TABLE idp.users (
    id            UUID PRIMARY KEY,
    username      TEXT NOT NULL,
    username_norm TEXT NOT NULL UNIQUE,
    display_name  TEXT NOT NULL,
    email         TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL,
    groups        TEXT[] NOT NULL DEFAULT '{}',
    roles         TEXT[] NOT NULL DEFAULT '{}',
    is_admin      BOOLEAN NOT NULL DEFAULT FALSE,
    disabled      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE idp.signing_keys (
    kid             TEXT PRIMARY KEY,
    private_key_pem TEXT NOT NULL,
    public_jwk      JSONB NOT NULL,
    active          BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idp_signing_keys_active_idx ON idp.signing_keys (created_at DESC) WHERE active;

CREATE TABLE idp.clients (
    client_id                 TEXT PRIMARY KEY,
    client_secret_hash        BYTEA NOT NULL,
    redirect_uris             TEXT[] NOT NULL,
    post_logout_redirect_uris TEXT[] NOT NULL DEFAULT '{}',
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE idp.sessions (
    id         UUID PRIMARY KEY,
    token_hash BYTEA NOT NULL UNIQUE,
    user_id    UUID NOT NULL REFERENCES idp.users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idp_sessions_user_idx ON idp.sessions (user_id, expires_at DESC);

CREATE TABLE idp.authorization_codes (
    code_hash             BYTEA PRIMARY KEY,
    client_id             TEXT NOT NULL REFERENCES idp.clients(client_id) ON DELETE CASCADE,
    user_id               UUID NOT NULL REFERENCES idp.users(id) ON DELETE CASCADE,
    redirect_uri          TEXT NOT NULL,
    scope                 TEXT NOT NULL,
    nonce                 TEXT NOT NULL DEFAULT '',
    code_challenge        TEXT NOT NULL,
    code_challenge_method TEXT NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at            TIMESTAMPTZ NOT NULL,
    used_at               TIMESTAMPTZ
);

CREATE TABLE idp.refresh_tokens (
    id         UUID PRIMARY KEY,
    family_id  UUID NOT NULL,
    token_hash BYTEA NOT NULL UNIQUE,
    client_id  TEXT NOT NULL REFERENCES idp.clients(client_id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES idp.users(id) ON DELETE CASCADE,
    scope      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idp_refresh_tokens_family_idx ON idp.refresh_tokens (family_id) WHERE revoked_at IS NULL;
CREATE INDEX idp_refresh_tokens_user_idx ON idp.refresh_tokens (user_id) WHERE revoked_at IS NULL;

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA idp TO idp_runtime;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA idp TO idp_runtime;

-- +goose Down
DROP SCHEMA IF EXISTS idp CASCADE;
