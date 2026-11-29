BEGIN;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM supplierpay.invoices WHERE amount_review) THEN
  RAISE EXCEPTION 'Cannot remove unresolved payment amount reviews';
 END IF;
END $$;
DROP TABLE supplierpay.callback_receipts;
ALTER TABLE supplierpay.invoices DROP COLUMN amount_review,DROP COLUMN last_signal_at;
ALTER TABLE supplierpay.connections DROP COLUMN callback_token_hash,DROP COLUMN callback_token_created_at,DROP COLUMN callback_token_created_by;
COMMIT;
