BEGIN;
ALTER TABLE erp.order_imports DROP COLUMN payment_changed_at;
COMMIT;
