#!/bin/sh
# One-shot database bootstrap of the cvenhanced stack (infra/homelab/compose.yml), run as the
# PostgreSQL superuser before the backend starts, on every `up`. Idempotent: it creates what is
# missing and leaves the rest as it is; only the owner's password is set again each time, so it always
# matches the secret file DB_OWNER_PASSWORD.
#
# What it creates is what service/backend/README.md ("Database") asks for before the backend's first
# migration:
#   cvenhanced   login role (password DB_OWNER_PASSWORD) that owns the database and migrates it
#   cvenhanced   the database, owned by that role
#   app_runtime  NOLOGIN role the app runs as (GRANT app_runtime TO cvenhanced)
#   idp_runtime  NOLOGIN role the built-in OIDC IdP runs as (GRANT idp_runtime TO cvenhanced)
#   app_monitor  login role without a password for a metrics exporter later (GRANT pg_monitor)
#
# Secrets (one file per key, mounted read-only): POSTGRES_PASSWORD, DB_OWNER_PASSWORD. Neither is
# ever printed; the statement that carries the owner's password is kept out of the server log even if
# it fails.
set -eu

secrets=/run/secrets
for key in POSTGRES_PASSWORD DB_OWNER_PASSWORD; do
    if [ ! -s "$secrets/$key" ]; then
        echo "db-bootstrap: the secret $key is missing or empty" >&2
        exit 1
    fi
done

export PGHOST="${PGHOST:-postgres}" PGPORT="${PGPORT:-5432}" PGUSER=postgres PGDATABASE=postgres
export PGCONNECT_TIMEOUT=5 PGAPPNAME=cvenhanced-db-bootstrap
PGPASSWORD="$(cat "$secrets/POSTGRES_PASSWORD")"
export PGPASSWORD

tries=0
until pg_isready -q; do
    tries=$((tries + 1))
    if [ "$tries" -ge 60 ]; then
        echo "db-bootstrap: PostgreSQL at $PGHOST:$PGPORT did not answer within 60 s" >&2
        exit 1
    fi
    sleep 1
done

# The owner's password is read by psql itself (backquotes), trimmed like the backend trims secret
# values, and quoted by psql (:'owner_password'), so it is never on a command line or in this script.
psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 <<'SQL'
SET client_min_messages = warning;
SET log_statement = 'none';
SET log_min_error_statement = panic;
\set owner_password `sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' /run/secrets/DB_OWNER_PASSWORD`

SELECT 'CREATE ROLE cvenhanced LOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'cvenhanced')\gexec
ALTER ROLE cvenhanced WITH LOGIN PASSWORD :'owner_password';
\unset owner_password

SELECT 'CREATE DATABASE cvenhanced OWNER cvenhanced'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'cvenhanced')\gexec

SELECT 'CREATE ROLE app_runtime NOLOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app_runtime')\gexec
GRANT app_runtime TO cvenhanced;

SELECT 'CREATE ROLE idp_runtime NOLOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'idp_runtime')\gexec
GRANT idp_runtime TO cvenhanced;

SELECT 'CREATE ROLE app_monitor LOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app_monitor')\gexec
GRANT pg_monitor TO app_monitor;
SQL

psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 --dbname=cvenhanced <<'SQL'
SET client_min_messages = warning;
CREATE SCHEMA IF NOT EXISTS idp AUTHORIZATION cvenhanced;
REVOKE ALL ON SCHEMA idp FROM PUBLIC;
GRANT USAGE ON SCHEMA idp TO idp_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA idp TO idp_runtime;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA idp TO idp_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE cvenhanced IN SCHEMA idp GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO idp_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE cvenhanced IN SCHEMA idp GRANT USAGE, SELECT ON SEQUENCES TO idp_runtime;

DO $$
DECLARE
    s text;
BEGIN
    FOREACH s IN ARRAY ARRAY['listings', 'alerts'] LOOP
        IF EXISTS (SELECT 1 FROM information_schema.schemata WHERE schema_name = s) THEN
            EXECUTE format('GRANT USAGE ON SCHEMA %I TO app_runtime', s);
            EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %I TO app_runtime', s);
            EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO app_runtime', s);
            EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE cvenhanced IN SCHEMA %I GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_runtime', s);
            EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE cvenhanced IN SCHEMA %I GRANT USAGE, SELECT ON SEQUENCES TO app_runtime', s);
        END IF;
    END LOOP;
END
$$;
SQL

echo "db-bootstrap: roles cvenhanced, app_runtime, idp_runtime, app_monitor and database cvenhanced are ready"
