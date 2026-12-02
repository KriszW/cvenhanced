-- +goose Up

-- The single owner (D-19). The singleton key lets only one row in, also when two instances
-- bootstrap at the same moment (INSERT ... ON CONFLICT (singleton) DO NOTHING).
CREATE TABLE identity.owner (
    id           UUID PRIMARY KEY,
    singleton    BOOLEAN NOT NULL DEFAULT TRUE UNIQUE CHECK (singleton),
    display_name TEXT NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 100),
    locale       TEXT NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'hu')),
    created_at   TIMESTAMPTZ NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL
);

-- Personal access tokens for the browser extension. Only the SHA-256 of a token is stored; the
-- plaintext is shown once, when it is created.
CREATE TABLE identity.personal_access_token (
    id             UUID PRIMARY KEY,
    owner_id       UUID NOT NULL REFERENCES identity.owner (id),
    name           TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    token_hash     TEXT NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    display_prefix TEXT NOT NULL CHECK (char_length(display_prefix) = 8),
    created_at     TIMESTAMPTZ NOT NULL,
    last_used_at   TIMESTAMPTZ,
    revoked_at     TIMESTAMPTZ
);

-- The token list: the owner's tokens, newest first, paged by (created_at, id).
CREATE INDEX personal_access_token_owner_created_idx
    ON identity.personal_access_token (owner_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE identity.personal_access_token;
DROP TABLE identity.owner;
