-- Migration 267: Stryve runtime switch (specs/003).
-- The deployment switch (STRYVE_ENABLED) decides whether the integration exists
-- on a deployment. This row lets an admin turn it on and off from the Stryve
-- page without a restart. Unlike erp.enabled it is seeded OFF: nothing changes
-- until an admin turns it on.

BEGIN;

INSERT INTO platform_admin.feature_flags (key, name, description, is_enabled) VALUES
  ('stryve.enabled',
   '{"ar":"الدفع للموردين عبر Stryve","en":"Pay suppliers with Stryve"}'::jsonb,
   '{"ar":"تشغيل أو إيقاف الدفع للموردين عبر Stryve لكل الصيدليات والموردين","en":"Turns paying suppliers with Stryve on or off for every pharmacy and supplier"}'::jsonb,
   false)
ON CONFLICT (key) DO NOTHING;

COMMIT;
