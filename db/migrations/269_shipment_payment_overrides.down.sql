BEGIN;

DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM commerce.order_shipments WHERE payment_method_override IS NOT NULL)
       OR EXISTS (SELECT 1 FROM supplierpay.invoices WHERE status = 'cancelled' AND credentials_version IS NULL) THEN
        RAISE EXCEPTION 'Cannot remove shipment payment overrides while replacement payments are in use';
    END IF;
END $$;

ALTER TABLE commerce.order_shipments DROP COLUMN manual_paid_at, DROP COLUMN payment_method_override;
ALTER TABLE supplierpay.invoices DROP CONSTRAINT invoices_version_unless_needs_connection;
ALTER TABLE supplierpay.invoices ADD CONSTRAINT invoices_version_unless_needs_connection CHECK
    (status = 'needs_connection' OR credentials_version IS NOT NULL);

COMMIT;
