-- +goose Up
-- The alerts module's own schema (D-04, D-21). Its tables are created here, never in public.
CREATE SCHEMA IF NOT EXISTS alerts;
GRANT USAGE ON SCHEMA alerts TO app_runtime;
-- Tables and sequences the owner creates here later are usable by the app's restricted role, as
-- the base's platform migration does for public.
ALTER DEFAULT PRIVILEGES IN SCHEMA alerts GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA alerts GRANT USAGE, SELECT ON SEQUENCES TO app_runtime;

-- +goose Down
ALTER DEFAULT PRIVILEGES IN SCHEMA alerts REVOKE USAGE, SELECT ON SEQUENCES FROM app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA alerts REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM app_runtime;
REVOKE USAGE ON SCHEMA alerts FROM app_runtime;
DROP SCHEMA IF EXISTS alerts;
