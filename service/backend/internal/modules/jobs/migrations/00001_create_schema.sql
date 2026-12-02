-- +goose Up

-- The jobs module's own schema; its tables come with its slices. The app's runtime role may use
-- the schema and read and write the tables created in it later (by this owner role).
CREATE SCHEMA jobs;
GRANT USAGE ON SCHEMA jobs TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA jobs GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;

-- +goose Down
DROP SCHEMA jobs;
