-- Expand-only support for a buyer replacing an uncreated Stryve invoice.
BEGIN;

ALTER TABLE commerce.order_shipments
    ADD COLUMN payment_method_override TEXT REFERENCES billing.platform_payment_methods(id) ON DELETE RESTRICT,
    ADD COLUMN manual_paid_at TIMESTAMPTZ,
    ADD CONSTRAINT shipment_payment_override_not_stryve CHECK
        (payment_method_override IS NULL OR (payment_method_override <> 'stryve' AND length(btrim(payment_method_override)) > 0)),
    ADD CONSTRAINT shipment_manual_payment_requires_override CHECK
        (manual_paid_at IS NULL OR (payment_method_override IS NOT NULL AND payment_method_override NOT IN ('wallet','stryve')));

COMMENT ON COLUMN commerce.order_shipments.payment_method_override IS 'طريقة دفع بديلة لهذه الشحنة فقط؛ لا تغير طريقة دفع بقية الطلب';
COMMENT ON COLUMN commerce.order_shipments.manual_paid_at IS 'وقت إثبات سداد بديل يدوي من فاتورة المورد؛ مدفوعات المحفظة تبقى في سجلها الحالي';

ALTER TABLE supplierpay.invoices DROP CONSTRAINT invoices_version_unless_needs_connection;
ALTER TABLE supplierpay.invoices ADD CONSTRAINT invoices_version_unless_needs_connection CHECK
    (credentials_version IS NOT NULL OR status = 'needs_connection' OR (status = 'cancelled' AND stryve_invoice_id IS NULL));

COMMIT;
