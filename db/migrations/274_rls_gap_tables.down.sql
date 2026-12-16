-- 274_rls_gap_tables (down)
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
        EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %s', t);
        EXECUTE format('ALTER TABLE %s NO FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %s DISABLE ROW LEVEL SECURITY', t);
    END LOOP;
END $$;

COMMIT;
