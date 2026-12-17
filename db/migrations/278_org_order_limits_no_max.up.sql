-- 278_org_order_limits_no_max (up)
--
-- A supplier's order value limits were stored but never enforced, and every
-- supplier carried the legacy default maximum of 50.00 EGP. Saving a minimum
-- above 50 was refused by org_price_range, which read as "the save does
-- nothing". Checkout now enforces the limits, so the maximum needs a "no
-- maximum" value: 0. The untouched 50.00 default becomes 0, the column default
-- becomes 0, and the range check only applies when a maximum is set.
--
-- Backward-compatible: the deployed image reads both columns as plain amounts
-- and never enforced the maximum, so 0 changes nothing for it.
BEGIN;

ALTER TABLE org.organizations DROP CONSTRAINT IF EXISTS org_price_range;

UPDATE org.organizations SET max_order_price = 0 WHERE max_order_price = 50.00;

ALTER TABLE org.organizations ALTER COLUMN max_order_price SET DEFAULT 0;

ALTER TABLE org.organizations ADD CONSTRAINT org_price_range
    CHECK (max_order_price = 0 OR max_order_price >= min_order_price);

COMMENT ON COLUMN org.organizations.max_order_price IS
    'الحد الأقصى لقيمة الطلب الواحد لدى المورد؛ صفر يعني بلا حد أقصى';

COMMIT;
