-- Migration 264: ERP smart-order drafts share the idempotency table.
--
-- POST /erp/v1/smart-orders keys each draft by the integration's reference, the
-- same way a purchase order is keyed by externalReference. The scope column only
-- allowed 'purchase_order'; this adds 'smart_order'. Expand only: existing rows
-- and the running version keep working.

BEGIN;

ALTER TABLE erp.idempotency_records DROP CONSTRAINT IF EXISTS idempotency_records_scope_check;
ALTER TABLE erp.idempotency_records
    ADD CONSTRAINT idempotency_records_scope_check CHECK (scope IN ('purchase_order', 'smart_order'));

COMMIT;
