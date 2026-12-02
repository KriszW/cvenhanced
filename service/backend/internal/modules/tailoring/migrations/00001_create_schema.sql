-- +goose Up

-- The tailoring module's own schema; its tables come with its slices. The app's runtime role may use
-- the schema and read and write the tables created in it later (by this owner role).
CREATE SCHEMA tailoring;
GRANT USAGE ON SCHEMA tailoring TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA tailoring GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;

-- +goose Down
DROP SCHEMA tailoring;
