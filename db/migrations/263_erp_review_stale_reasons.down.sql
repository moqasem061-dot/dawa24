-- Migration 263 is a one-way data repair of review items: there is no earlier
-- state worth restoring, and the code since 2026-11-18 keeps the rows current.
BEGIN;
COMMIT;
