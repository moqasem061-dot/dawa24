-- 277_user_mfa_last_totp_step (up)
--
-- Audit L4: a TOTP code could be replayed inside its 90 second window. The
-- newest accepted time step is kept per user; a code from that step or an
-- earlier one is refused. Nullable, so the deployed image (which never writes
-- it) keeps working: expand-only.
BEGIN;

ALTER TABLE identity.user_mfa ADD COLUMN IF NOT EXISTS last_totp_step BIGINT;

COMMENT ON COLUMN identity.user_mfa.last_totp_step IS
    'آخر خطوة زمنية (RFC 6238) قُبل رمزها؛ يمنع إعادة استخدام الرمز نفسه';

COMMIT;
