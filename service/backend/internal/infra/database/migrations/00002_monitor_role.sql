-- +goose Up

-- A login for a Postgres metrics exporter: server statistics through pg_monitor, no access to any
-- table. Roles are cluster-wide, so it may already exist (other databases, test databases). It has
-- no password here: set one with ALTER ROLE and keep it in the secret store.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app_monitor') THEN
        CREATE ROLE app_monitor LOGIN;
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL; -- created by a concurrent migration in another database
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT pg_has_role('app_monitor', 'pg_monitor', 'MEMBER') THEN
        GRANT pg_monitor TO app_monitor;
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- The role is shared by every database in the cluster, so it is kept (like app_runtime).
SELECT 1;
