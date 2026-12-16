# Admin SQL console: its own read-only login

The SQL console (`platform.developer.sql`) reads through a database login of
its own, `dawa24_sql_console_login`, on a separate connection pool. It does not
use the application's `dawa24_app` login and does not run inside `AsSystem`
(audit H5). A `SELECT` that rewrites its own role therefore finds nothing wider
to switch to: the only roles the login can reach are itself and
`dawa24_sql_console`, which holds `SELECT` and nothing else.

When `SQL_CONSOLE_DATABASE_URL` is empty the console answers "not configured"
(in Arabic and English) and runs nothing.

## Deploy steps

Order matters: the new image must not be rolled out before step 3 is set, or
the console will be switched off until it is.

1. Apply the migrations as usual (`cli migrate`). Migration 217 already created
   the `dawa24_sql_console` role and its grants.
2. As the database owner, create the login. Pick a password of 24+ characters
   that is not `DB_APP_PASSWORD`:

   ```sh
   SQL_CONSOLE_DB_PASSWORD='...' POSTGRES_USER=postgres POSTGRES_DB=dawa24_store \
     ./deploy/hostinger/sql-console-role.sh
   ```

   Re-running it rotates the password.
3. Put the connection string in the server's environment (`.env` on the host;
   `docker-compose.yml` passes it through):

   ```
   SQL_CONSOLE_DATABASE_URL=postgres://dawa24_sql_console_login:<password>@postgres:5432/dawa24_store?sslmode=disable
   ```

   The server refuses to start if this names the same user as `DATABASE_URL`.
4. Deploy the new image. The console connects at boot with at most two
   connections; if it cannot, only the console is unavailable.
5. Contract step, once the new image is live everywhere: the application login
   no longer needs to assume the console role, so remove that ability.

   ```sql
   REVOKE dawa24_sql_console FROM dawa24_app;
   ```

   Do not run it before step 4: the previous image switches to that role and
   would lose the console.
6. Check it: sign in as a staff member holding `platform.developer.sql`, run
   `SELECT count(*) FROM commerce.orders` (works) and
   `SELECT password_hash FROM identity.users LIMIT 1` (permission denied).
   `TEST_SQL_CONSOLE_DATABASE_URL` points the integration test
   `TestSQLConsoleRunsWithoutSuperuserOrSecrets` at the same login.

## Rollback

Unset `SQL_CONSOLE_DATABASE_URL` to switch the console off. To remove the login:
`DROP OWNED BY dawa24_sql_console_login; DROP ROLE dawa24_sql_console_login;`

## Not run here

The role-switch behaviour of `query_to_xml` and friends was reasoned from the
PostgreSQL documentation, not run: no database was available when this was
written. Run the integration test above on a development database first.
