-- 273_replace_true_policies (down)
--
-- Restores the USING (true) policies. This re-opens M4 for these tables; use it
-- only to roll back a deploy.
BEGIN;

DROP POLICY IF EXISTS tenant_isolation ON platform_admin.document_requests;
CREATE POLICY document_requests_policy ON platform_admin.document_requests USING (true) WITH CHECK (true);

DO $$
BEGIN
    IF to_regclass('promo.special_offers') IS NOT NULL THEN
        DROP POLICY IF EXISTS tenant_isolation ON promo.special_offers;
        CREATE POLICY special_offers_tenant_isolation ON promo.special_offers USING (true) WITH CHECK (true);
    END IF;
    IF to_regclass('promo.special_offer_products') IS NOT NULL THEN
        DROP POLICY IF EXISTS tenant_isolation ON promo.special_offer_products;
        CREATE POLICY special_offer_prods_tenant_isolation ON promo.special_offer_products USING (true) WITH CHECK (true);
    END IF;
    IF to_regclass('promo.special_offer_locations') IS NOT NULL THEN
        DROP POLICY IF EXISTS tenant_isolation ON promo.special_offer_locations;
        CREATE POLICY special_offer_locs_tenant_isolation ON promo.special_offer_locations USING (true) WITH CHECK (true);
    END IF;
END $$;

COMMIT;
