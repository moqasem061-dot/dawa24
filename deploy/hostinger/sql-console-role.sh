#!/bin/bash
set -euo pipefail

# =============================================================================
# Creates the admin SQL console's read-only LOGIN role (audit H5).
# =============================================================================
# Run once by the database owner (the POSTGRES_USER), after migration 217 has
# created the dawa24_sql_console role and its grants. Re-running it rotates the
# password and re-applies the role's settings.
#
#   SQL_CONSOLE_DB_PASSWORD='<24+ chars, not the app password>' \
#     POSTGRES_USER=postgres POSTGRES_DB=dawa24_store \
#     ./sql-console-role.sh
#
# The password is read from the environment and quoted by psql (:'pw'); it is
# never written into this file or spliced into SQL text.
# =============================================================================

if [ -z "${SQL_CONSOLE_DB_PASSWORD:-}" ] || [ "${#SQL_CONSOLE_DB_PASSWORD}" -lt 24 ]; then
    echo "!!! SQL_CONSOLE_DB_PASSWORD must be set and at least 24 characters" >&2
    exit 1
fi
if [ -n "${DB_APP_PASSWORD:-}" ] && [ "$SQL_CONSOLE_DB_PASSWORD" = "$DB_APP_PASSWORD" ]; then
    echo "!!! The console password must differ from DB_APP_PASSWORD" >&2
    exit 1
fi

psql -v ON_ERROR_STOP=1 \
     -v console_pw="$SQL_CONSOLE_DB_PASSWORD" \
     --username "${POSTGRES_USER:?Set POSTGRES_USER}" --dbname "${POSTGRES_DB:?Set POSTGRES_DB}" <<-'EOSQL'
    DO $$
    BEGIN
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dawa24_sql_console') THEN
            RAISE EXCEPTION 'dawa24_sql_console does not exist: apply migration 217 first';
        END IF;
    END $$;

    -- LOGIN, read-only, BYPASSRLS (the console is a platform-wide diagnostic;
    -- the attribute is not inherited through role membership, so the login role
    -- needs it itself), no superuser, no role or database creation. Its table
    -- privileges come only from membership of dawa24_sql_console, which holds
    -- SELECT everywhere except the credential tables and columns.
    SELECT format('CREATE ROLE dawa24_sql_console_login WITH LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS INHERIT CONNECTION LIMIT 5', :'console_pw')
     WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dawa24_sql_console_login')
    \gexec

    SELECT format('ALTER ROLE dawa24_sql_console_login WITH LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS INHERIT CONNECTION LIMIT 5', :'console_pw')
    \gexec

    GRANT dawa24_sql_console TO dawa24_sql_console_login;

    -- Read-only by default, and capped, whatever the session asks for.
    ALTER ROLE dawa24_sql_console_login SET default_transaction_read_only = on;
    ALTER ROLE dawa24_sql_console_login SET statement_timeout = '15s';

    SELECT format('REVOKE ALL ON DATABASE %I FROM dawa24_sql_console_login', current_database()) \gexec
    SELECT format('GRANT CONNECT ON DATABASE %I TO dawa24_sql_console_login', current_database()) \gexec
EOSQL

echo ">>> dawa24_sql_console_login is ready. Set SQL_CONSOLE_DATABASE_URL on the server."
