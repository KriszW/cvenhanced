-- +goose Up

-- The autofill module's own schema; its tables come with its slices. The app's runtime role may use
-- the schema and read and write the tables created in it later (by this owner role).
CREATE SCHEMA autofill;
GRANT USAGE ON SCHEMA autofill TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA autofill GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;

-- +goose Down
DROP SCHEMA autofill;
