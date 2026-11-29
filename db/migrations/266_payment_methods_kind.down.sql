-- Rollback of 266: remove the Stryve method row, the constraints and the two columns.

BEGIN;

DELETE FROM billing.platform_payment_methods WHERE id = 'stryve';

ALTER TABLE billing.platform_payment_methods
    DROP CONSTRAINT IF EXISTS platform_payment_methods_provider_type_check,
    DROP CONSTRAINT IF EXISTS platform_payment_methods_kind_check,
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS kind;

COMMIT;
