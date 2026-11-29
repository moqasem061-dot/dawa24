-- Rollback of 267: remove the Stryve runtime switch row. Code that finds no row
-- falls back to its built-in default, which is off.

BEGIN;

DELETE FROM platform_admin.feature_flags WHERE key = 'stryve.enabled';

COMMIT;
