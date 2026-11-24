-- Rollback of 264: drop the smart-order idempotency rows and restore the
-- purchase-only scope check.

BEGIN;

SET LOCAL app.is_system = 'on';
DELETE FROM erp.idempotency_records WHERE scope = 'smart_order';
ALTER TABLE erp.idempotency_records DROP CONSTRAINT IF EXISTS idempotency_records_scope_check;
ALTER TABLE erp.idempotency_records
    ADD CONSTRAINT idempotency_records_scope_check CHECK (scope IN ('purchase_order'));

COMMIT;
