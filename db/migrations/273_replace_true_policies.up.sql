-- 273_replace_true_policies (up)
--
-- Audit M4, the tables that carry an organization_id.
--
-- Permissive policies are OR-ed, so the USING (true) policies left by
-- migrations 107 and 172 voided tenant isolation on these tables. They are
-- replaced by platform.tenant_visible(organization_id) policies, and RLS is
-- forced.
--
-- Checked before writing it: every statement on these tables runs under
-- database.AsSystem (platform_admin.document_requests, internal/modules/
-- attachments/postgres/requests_repo.go; promo.special_offers, the bundle-line
-- join in internal/modules/commerce/postgres/carts.go), and the system marker
-- passes tenant_visible. The special_offer_products and special_offer_locations
-- children follow their offer.
--
-- Not changed here, because they carry no organization_id and are read across
-- tenants on purpose: org.review_criteria (a global lookup), org.review_ratings
-- (public review scores), org.branch_institutional_works (buyer-offer coverage
-- matching reads suppliers' branch categories) and hr.job_seeker_profiles
-- (employers browse job seekers). See docs/audit/fixes/REPORT.md.
BEGIN;

DROP POLICY IF EXISTS document_requests_policy ON platform_admin.document_requests;
ALTER TABLE platform_admin.document_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_admin.document_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform_admin.document_requests
    USING (platform.tenant_visible(organization_id))
    WITH CHECK (platform.tenant_visible(organization_id));

DO $$
BEGIN
    IF to_regclass('promo.special_offers') IS NOT NULL THEN
        DROP POLICY IF EXISTS special_offers_tenant_isolation ON promo.special_offers;
        ALTER TABLE promo.special_offers ENABLE ROW LEVEL SECURITY;
        ALTER TABLE promo.special_offers FORCE ROW LEVEL SECURITY;
        CREATE POLICY tenant_isolation ON promo.special_offers
            USING (platform.tenant_visible(organization_id))
            WITH CHECK (platform.tenant_visible(organization_id));
    END IF;

    IF to_regclass('promo.special_offer_products') IS NOT NULL THEN
        DROP POLICY IF EXISTS special_offer_prods_tenant_isolation ON promo.special_offer_products;
        ALTER TABLE promo.special_offer_products ENABLE ROW LEVEL SECURITY;
        ALTER TABLE promo.special_offer_products FORCE ROW LEVEL SECURITY;
        CREATE POLICY tenant_isolation ON promo.special_offer_products
            USING (EXISTS (SELECT 1 FROM promo.special_offers o WHERE o.id = promo.special_offer_products.offer_id))
            WITH CHECK (EXISTS (SELECT 1 FROM promo.special_offers o WHERE o.id = promo.special_offer_products.offer_id));
    END IF;

    IF to_regclass('promo.special_offer_locations') IS NOT NULL THEN
        DROP POLICY IF EXISTS special_offer_locs_tenant_isolation ON promo.special_offer_locations;
        ALTER TABLE promo.special_offer_locations ENABLE ROW LEVEL SECURITY;
        ALTER TABLE promo.special_offer_locations FORCE ROW LEVEL SECURITY;
        CREATE POLICY tenant_isolation ON promo.special_offer_locations
            USING (EXISTS (SELECT 1 FROM promo.special_offers o WHERE o.id = promo.special_offer_locations.offer_id))
            WITH CHECK (EXISTS (SELECT 1 FROM promo.special_offers o WHERE o.id = promo.special_offer_locations.offer_id));
    END IF;
END $$;

COMMIT;
