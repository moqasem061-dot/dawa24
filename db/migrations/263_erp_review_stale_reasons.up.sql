-- Migration 263: clear stale ERP review items.
--
-- Two gaps kept old review items on the supplier's screens:
--   * a sync that later linked a code never closed the code's open review item;
--   * a code flagged again kept the reason it was first parked with, so items
--     first parked with ERP_ITEM_DELETED_LINK ("the product linked to this code
--     was deleted in Dawa24") kept that reason even after the sync stopped
--     emitting it (see docs/modules/erp.md, 2026-11-18).
-- The code now closes and refreshes them as it syncs; this repairs the rows
-- already stored. Data only, no schema change, safe to re-run (every statement
-- targets open rows it then changes).

BEGIN;

-- erp.review_items, erp.product_links and catalog.product_variants force RLS;
-- the repair spans every organization.
SET LOCAL app.is_system = 'on';

-- 1. An open review item whose code is now linked to a live variant was
--    answered by a later sync: resolve it the way the sync now does.
UPDATE erp.review_items r
SET state = 'resolved',
    resolved_variant_id = l.variant_id,
    resolved_product_id = l.product_id,
    resolved_at = now(),
    updated_at = now()
FROM erp.product_links l
JOIN catalog.product_variants v ON v.id = l.variant_id AND v.deleted_at IS NULL
WHERE r.state = 'open'
  AND l.organization_id = r.organization_id
  AND l.integration_id = r.integration_id
  AND l.external_code = r.external_code;

-- 2. What is still open with the deleted-link reason has no live link: under
--    the current sync it needs matching, and the next sync of the code writes
--    its exact reason (or closes it when it links).
UPDATE erp.review_items
SET reason_code = 'ERP_ITEM_MATCH_REVIEW', updated_at = now()
WHERE state = 'open' AND reason_code = 'ERP_ITEM_DELETED_LINK';

COMMIT;
