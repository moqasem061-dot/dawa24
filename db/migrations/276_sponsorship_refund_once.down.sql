-- 276_sponsorship_refund_once (down)
--
-- Drops the refund-once index and narrows admin_status again. Rows the up
-- migration or the new code marked 'cancelled' go back to 'pending' (their
-- status stays 'cancelled'). Relabelled duplicate refund entries are left as
-- 'adjustment': they are history, and restoring them would break nothing but
-- would also tell nobody anything new.
BEGIN;

SET LOCAL app.is_system = 'on';

DROP INDEX IF EXISTS promo.sponsorship_credit_entries_refund_once;

UPDATE promo.sponsorship_requests
SET admin_status = 'pending'
WHERE admin_status = 'cancelled';

ALTER TABLE promo.sponsorship_requests
    DROP CONSTRAINT IF EXISTS sponsorship_requests_admin_status_check;
ALTER TABLE promo.sponsorship_requests
    ADD CONSTRAINT sponsorship_requests_admin_status_check
    CHECK (admin_status IN ('pending','approved','rejected'));

COMMIT;
