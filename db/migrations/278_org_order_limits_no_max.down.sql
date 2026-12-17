-- 278_org_order_limits_no_max (down)
BEGIN;

ALTER TABLE org.organizations DROP CONSTRAINT IF EXISTS org_price_range;

UPDATE org.organizations
SET max_order_price = GREATEST(min_order_price, 50.00)
WHERE max_order_price = 0;

ALTER TABLE org.organizations ALTER COLUMN max_order_price SET DEFAULT 50.00;

ALTER TABLE org.organizations ADD CONSTRAINT org_price_range
    CHECK (max_order_price >= min_order_price);

COMMIT;
