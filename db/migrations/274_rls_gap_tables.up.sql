-- 274_rls_gap_tables (up)
--
-- Audit M5: six tenant-owned tables (they carry organization_id) had no
-- row-level security. RLS is enabled and forced, with
-- platform.tenant_visible(organization_id). A row with no organization is
-- visible to the system context only: these tables hold payout destinations,
-- plan history and deletion requests, none of which is meant to be public.
--
-- Checked before writing it, query by query:
--   billing.wallet_withdrawals          every billing repository statement runs
--                                       under database.AsSystem
--   identity.account_deletion_requests  every statement in
--                                       identity/postgres/admin_deletions.go
--                                       runs under database.AsSystem
--   catalog.decision_memory_preferences read and written under AsSystem by the
--                                       matching, catalog, ingest and smartorder
--                                       repositories
--   billing.user_plan_histories, identity.session_plan_requests,
--   inventory.user_plan_temparte_warehouses
--                                       no application code touches them
--
-- Not changed: platform.import_runs. It is read and written from about thirty
-- places, some under the request tenant and some under AsSystem (the admin
-- temp-warehouse screens create runs for the acting admin), and a policy there
-- must be verified against a database before it can be trusted not to hide a
-- run from its worker. It is on the allowlist in test/integration/rls_catalog_test.go.
BEGIN;

DO $$
DECLARE t TEXT;
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'billing.wallet_withdrawals',
        'billing.user_plan_histories',
        'catalog.decision_memory_preferences',
        'identity.session_plan_requests',
        'identity.account_deletion_requests',
        'inventory.user_plan_temparte_warehouses'
    ] LOOP
        IF to_regclass(t) IS NULL THEN
            CONTINUE;
        END IF;
        EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %s', t);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %s
               USING (platform.tenant_visible(organization_id))
               WITH CHECK (platform.tenant_visible(organization_id))', t);
    END LOOP;
END $$;

COMMIT;
