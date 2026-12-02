-- 271_policies_ceo_terms (down)
BEGIN;

DELETE FROM platform_admin.policies WHERE policy_key IN ('terms', 'shipping_return', 'payment') AND version = '2026-12-02';

-- Republish the newest remaining version of each key.
UPDATE platform_admin.policies p SET is_published = true, updated_at = NOW()
WHERE p.id IN (
    SELECT DISTINCT ON (policy_key) id FROM platform_admin.policies
    WHERE policy_key IN ('terms', 'shipping_return', 'payment')
    ORDER BY policy_key, published_at DESC NULLS LAST, updated_at DESC, id DESC
);

COMMIT;
