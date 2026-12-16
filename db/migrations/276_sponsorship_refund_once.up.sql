-- 276_sponsorship_refund_once (up)
--
-- Audit H1/M2: a sponsorship request's reserved credit could be refunded more
-- than once. A vendor cancel left admin_status = 'pending', so the same row
-- matched every later cancel (and a later admin reject), and each call refunded
-- credits_used again.
--
-- 1. admin_status gains 'cancelled' (طلب سحبه المورد قبل المراجعة) so a
--    withdrawn request leaves the pending queue for good. Backward compatible:
--    the deployed image never writes it and only widens what it may read.
-- 2. Requests already cancelled by their vendor are moved to it, so the admin
--    pending tab no longer offers them for approval or rejection.
-- 3. A unique index allows one refund entry per request. Refund entries that
--    the bug already duplicated are kept (the balance they moved is history)
--    but relabelled 'adjustment' with a note, so the index can be built and
--    the duplicates stay findable.
BEGIN;

-- sponsorship_requests and sponsorship_credit_entries force RLS; the repair
-- spans every organization.
SET LOCAL app.is_system = 'on';

ALTER TABLE promo.sponsorship_requests
    DROP CONSTRAINT IF EXISTS sponsorship_requests_admin_status_check;
ALTER TABLE promo.sponsorship_requests
    ADD CONSTRAINT sponsorship_requests_admin_status_check
    CHECK (admin_status IN ('pending','approved','rejected','cancelled'));

COMMENT ON COLUMN promo.sponsorship_requests.admin_status IS
    'حالة المراجعة: pending بانتظار المراجعة، approved مقبول، rejected مرفوض، cancelled سحبه المورد';

UPDATE promo.sponsorship_requests
SET admin_status = 'cancelled', updated_at = now()
WHERE status = 'cancelled' AND admin_status = 'pending';

WITH ranked AS (
    SELECT id,
           row_number() OVER (PARTITION BY entity_type, entity_id ORDER BY created_at, id) AS rn
    FROM promo.sponsorship_credit_entries
    WHERE reason = 'sponsorship_rejected' AND entity_id IS NOT NULL
)
UPDATE promo.sponsorship_credit_entries e
SET reason = 'adjustment',
    note = trim(both ' ' FROM e.note || ' [duplicate refund of sponsorship request; relabelled by migration 276]')
FROM ranked
WHERE e.id = ranked.id AND ranked.rn > 1;

CREATE UNIQUE INDEX IF NOT EXISTS sponsorship_credit_entries_refund_once
    ON promo.sponsorship_credit_entries (entity_type, entity_id, reason)
    WHERE reason = 'sponsorship_rejected' AND entity_id IS NOT NULL;

COMMIT;
