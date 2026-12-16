# Module: Platform Admin

## Overview

The `platform_admin` bounded context provides global administrative configurations, geographical reference data (countries, cities), and public tenant settings.

## Schema Mapping

- **PostgreSQL Schemas:** `platform_admin`
- **Migrations:** `012_platform_admin.up.sql`, `082_developer_tables.up.sql`
- **Tables Owned:**
  - `platform_admin.system_settings` — Key-value system configurations with public visibility flags.
  - `platform_admin.countries` & `platform_admin.cities` — Normalized geography master data.
  - `platform_admin.sql_logs` — Audit log of all queries executed through the Developer SQL Console.
  - `platform_admin.error_logs` — System diagnostic error tracking and resolution workflow.

## Invariants & Rules

1. **Global Configuration:** System settings can be marked `is_public: true` to be safely exposed to frontend clients without authentication.
   Non-public settings (they include the Gateway and AI `api_key`/`virtual_key`) are returned by `GET /api/v1/platform/settings/{key}` only to holders of `platform.setting.view`, `platform.setting.update` or `platform.admin`, and read as not found otherwise. `GET /api/v1/platform/contact` requires `platform.message.view` (security fix 2026-09-24).
2. **Normalized Geography:** Countries and cities are structured with standardized ISO-3166 alpha codes, international dialing prefixes, and local currencies.
3. **Hardened SQL Console (Phase 0 Task 0.3):**
   - **Read-only enforcement:** Enforced at PostgreSQL engine level via `SET LOCAL transaction_read_only = on` in addition to query prefix pre-filtering. Any write (DML/DDL/write CTEs) is rejected.
   - **Statement timeout:** Strict 10-second timeout via `SET LOCAL statement_timeout = '10s'`.
   - **Row cap:** Maximum 1,000 rows returned per execution with `Truncated: true` indicator.
   - **Always rolled back:** Diagnostic transactions never commit state.
   - **Full audit trail:** Every execution is asynchronously recorded in `platform_admin.sql_logs`.
4. **Error Log Porting Decision:**
   - Laravel's `full_error_logs` table had 69 columns. The Go version retains all operational diagnostic fields (`error_level`, `error_message`, `exception_class`, `stack_trace`, `file_path`, `line_number`, `http_method`, `url_path`, `ip_address`, `user_agent`, `request_payload`, `status`, `developer_notes`, `fixed_by`, `fixed_at`), while dropping PHP/Laravel framework-specific columns (`php_version`, `laravel_version`, `composer_lock_hash`, etc.).

### Expanded activity records (2026-10-12)

Tenant activity screens translate technical records through an allowlisted
presentation model. The source audit retains routes, methods, outcomes and JSON;
supplier/pharmacy users see localized business actions, sections, outcomes and
field values. Generic fallbacks do not expose new machine codes.

All authenticated UI and API mutations now emit an operation-response record,
including attempts denied by downstream permission gates. Records include the
real actor, current organization, route pattern, entity identifier, HTTP method,
response status/outcome, duration, trusted client IP, request correlation ID,
user agent and bounded allowlisted form parameters. Passwords, tokens, arbitrary
JSON, free-form notes and file contents are excluded. An HTTP response record
does not claim that a business transaction committed; existing transactional
before/after audits remain the authoritative mutation records.

Document creation and status/type changes now write their structured audit in
the same transaction as the document mutation. Activity screens distinguish
the route/method/status and retain before/after details. Request correlation IDs
are exposed separately from route URLs; audit-write failures are logged.

### Document access hardening (2026-09-30)

Documents in `platform_admin.documents` are accessible to their owning user or organization; platform staff need `hr.document.view` for cross-organization downloads, including the shared `/documents/{id}` routes. Document confirmation applies the same ownership check even when `user_id` is null, before storage checks or deletion.

Local document resolution retains legacy upload-directory fallbacks, but every file opens through `os.OpenRoot` confined to an upload directory. Metadata paths and symlinks cannot grant access to server configuration or other files outside those roots. Namespaced organization/user records resolve only their own canonical key: caller-supplied original filenames cannot alias a different user's flat legacy upload. Existing flat records created by local uploads or migration keep their directory fallbacks. Object-storage keys reject traversal and foreign organization/user namespaces. Regression tests cover malformed metadata, escaping symlinks, namespace-to-legacy aliasing, ordinary downloads, restricted staff and documents without uploader ownership.


**Behaviour change: SQL console role switching is refused (security audit run 6).** The console applies `SET LOCAL ROLE dawa24_sql_console` on a connection whose login role can switch back, so `set_config('role', …)` inside a `SELECT` escaped the restriction. Statements containing `set_config` or `U&` identifiers are now refused, and after every statement the console checks `current_user` and discards the result if the role changed. The durable fix is operational: run the console on its own pool that logs in as `dawa24_sql_console` (a LOGIN role with no membership in a wider role) and revoke that role's grant to `dawa24_app`.

## Audit 2026-12 fixes (H5)

The SQL console reads through its own pool, `SQL_CONSOLE_DATABASE_URL`, which logs in as the read-only LOGIN role `dawa24_sql_console_login` (a member of `dawa24_sql_console`). It is not run inside `AsSystem`. Unset, the console answers "not configured". Setup and rollback: `deploy/hostinger/SQL_CONSOLE.md`.
