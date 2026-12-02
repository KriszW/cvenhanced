-- +goose Up

-- The candidate module's own schema; its tables come with its slices. The app's runtime role may use
-- the schema and read and write the tables created in it later (by this owner role).
CREATE SCHEMA candidate;
GRANT USAGE ON SCHEMA candidate TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA candidate GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;

-- +goose Down
DROP SCHEMA candidate;
