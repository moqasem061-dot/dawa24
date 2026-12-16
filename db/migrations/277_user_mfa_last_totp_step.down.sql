-- 277_user_mfa_last_totp_step (down)
BEGIN;

ALTER TABLE identity.user_mfa DROP COLUMN IF EXISTS last_totp_step;

COMMIT;
