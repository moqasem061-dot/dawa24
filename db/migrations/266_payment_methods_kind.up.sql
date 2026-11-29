-- Migration 266: payment methods get a kind and can be archived (specs/003, research R12).
-- `manual` methods are bank, InstaPay, wallet and card accounts an admin types in;
-- `integrated` methods (wallet, cod, stryve) are built into the platform: they
-- cannot be deleted and carry no account fields. Archived methods stay for
-- history but are not offered. provider_type is now validated by the database;
-- the CHECK is NOT VALID so rows written before it existed are left alone and
-- only new writes are held to it.
-- Expand-only: the previous image ignores both columns.

BEGIN;

ALTER TABLE billing.platform_payment_methods
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'manual',
    ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;

ALTER TABLE billing.platform_payment_methods
    ADD CONSTRAINT platform_payment_methods_kind_check CHECK (kind IN ('manual', 'integrated'));

ALTER TABLE billing.platform_payment_methods
    ADD CONSTRAINT platform_payment_methods_provider_type_check
    CHECK (provider_type IN ('bank', 'instapay', 'wallet', 'card', 'cash', 'stryve')) NOT VALID;

COMMENT ON COLUMN billing.platform_payment_methods.kind IS 'نوع الوسيلة: يدوية يدخلها المدير، أو مدمجة في المنصة ولا تحذف';
COMMENT ON COLUMN billing.platform_payment_methods.archived_at IS 'وقت الأرشفة؛ الوسيلة المؤرشفة لا تعرض ولا تحذف حفاظا على السجل';

UPDATE billing.platform_payment_methods SET kind = 'integrated' WHERE id IN ('wallet', 'cod');

-- The Stryve method is integrated and starts hidden at checkout until an admin
-- turns it on (and the platform switch stryve.enabled is on).
INSERT INTO billing.platform_payment_methods (
    id, name_ar, name_en, provider_type, description_ar, description_en,
    is_active, is_deposit_enabled, is_checkout_enabled, display_order, kind
) VALUES (
    'stryve',
    'الدفع عبر Stryve',
    'Pay with Stryve',
    'stryve',
    'ادفع للمورد مباشرة من حسابك في Stryve بعد قبول المورد للشحنة',
    'Pay each supplier directly from your Stryve account after the supplier accepts the shipment',
    true, false, false, 90, 'integrated'
) ON CONFLICT (id) DO NOTHING;

COMMIT;
