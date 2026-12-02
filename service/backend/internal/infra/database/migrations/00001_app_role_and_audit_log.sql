-- +goose Up

-- The application's runtime role. The owner (who runs migrations) is made a member so the app's
-- pool can `SET ROLE app_runtime` and work with these reduced privileges.
-- Roles are cluster-wide and the migration lock is per database, so another database (a parallel
-- test package, a second service) may create the role or the grant at the same moment: losing
-- that race is fine.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app_runtime') THEN
        CREATE ROLE app_runtime NOLOGIN;
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT pg_has_role(current_user, 'app_runtime', 'MEMBER') THEN
        EXECUTE format('GRANT app_runtime TO %I', current_user);
    END IF;
EXCEPTION WHEN duplicate_object OR unique_violation THEN
    NULL;
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO app_runtime;

-- Tables and sequences created later by the owner (i.e. every feature migration) are usable by the app.
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO app_runtime;

CREATE TABLE audit_log (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor_id         TEXT,
    actor_roles      TEXT[] NOT NULL DEFAULT '{}',
    action           TEXT NOT NULL,
    target_type      TEXT NOT NULL,
    target_id        TEXT NOT NULL,
    before           JSONB,
    after            JSONB,
    request_id       TEXT,
    trace_id         TEXT,
    ip               TEXT,
    user_agent       TEXT,
    env              TEXT NOT NULL,
    -- Groups the records one audience may read (e.g. "org:<id>" for an organisation's own audit
    -- view); NULL for everything else.
    scope            TEXT
);

CREATE INDEX audit_log_occurred_at_idx ON audit_log (occurred_at DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, occurred_at DESC);
CREATE INDEX audit_log_action_idx ON audit_log (action, occurred_at DESC);
CREATE INDEX audit_log_scope_idx ON audit_log (scope, id DESC) WHERE scope IS NOT NULL;

-- Append-only for the app role...
REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM app_runtime;

-- ...and for everyone else, including the owner.
-- +goose StatementBegin
CREATE FUNCTION audit_log_reject_change() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_reject_change();

CREATE TRIGGER audit_log_no_truncate
    BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_log_reject_change();

-- +goose Down
DROP TABLE audit_log;
DROP FUNCTION audit_log_reject_change();
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE USAGE, SELECT ON SEQUENCES FROM app_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM app_runtime;
REVOKE USAGE ON SCHEMA public FROM app_runtime;
