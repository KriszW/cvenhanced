-- +goose Up
-- The listings module's own schema (D-04, D-21). Its tables are created here, never in public.
CREATE SCHEMA IF NOT EXISTS listings;
GRANT USAGE ON SCHEMA listings TO app_runtime;
-- Tables and sequences the owner creates here later are usable by the app's restricted role, as
-- the base's platform migration does for public.
ALTER DEFAULT PRIVILEGES IN SCHEMA listings GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA listings GRANT USAGE, SELECT ON SEQUENCES TO app_runtime;

-- +goose Down
ALTER DEFAULT PRIVILEGES IN SCHEMA listings REVOKE USAGE, SELECT ON SEQUENCES FROM app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA listings REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM app_runtime;
REVOKE USAGE ON SCHEMA listings FROM app_runtime;
DROP SCHEMA IF EXISTS listings;
