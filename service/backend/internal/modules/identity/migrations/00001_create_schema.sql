-- +goose Up

-- The identity module's own schema. The app's runtime role may read and write its tables, but
-- never delete rows: tokens are revoked, the owner is kept.
CREATE SCHEMA identity;
GRANT USAGE ON SCHEMA identity TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA identity GRANT SELECT, INSERT, UPDATE ON TABLES TO app_runtime;

-- +goose Down
DROP SCHEMA identity;
