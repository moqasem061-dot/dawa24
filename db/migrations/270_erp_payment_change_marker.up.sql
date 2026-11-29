BEGIN;
ALTER TABLE erp.order_imports ADD COLUMN payment_changed_at TIMESTAMPTZ;
COMMENT ON COLUMN erp.order_imports.payment_changed_at IS 'آخر تغير في دفع الطلب؛ يظل ظاهراً كتغير حتى يعيد نظام ERP الإقرار';
COMMIT;
