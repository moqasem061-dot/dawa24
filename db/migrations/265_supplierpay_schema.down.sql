-- Rollback of 265: remove the supplierpay schema and everything in it.
-- Nothing outside the schema references it, so the previous image is unaffected.

BEGIN;

DROP SCHEMA IF EXISTS supplierpay CASCADE;

COMMIT;
