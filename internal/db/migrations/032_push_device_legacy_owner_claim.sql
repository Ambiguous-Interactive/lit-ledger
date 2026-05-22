-- 032_push_device_legacy_owner_claim.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent trigger/backfill migration lives in
-- migrations/postgres/034_push_device_legacy_owner_claim.sql.
--
-- Migration 031 added nullable user_id columns so old binaries could keep
-- inserting push/device rows while a deployment rolled forward. Rows that
-- existed when 031 ran were backfilled immediately, and rows on fresh installs
-- are backfilled by BootstrapFirstAdmin. The remaining mixed-version edge case
-- is an already-bootstrapped instance where an old binary inserts after 031's
-- one-time UPDATE. Those rows default to NULL and would be invisible to the new
-- per-user list/delete APIs.
--
-- Keep the schema additive, but make ownership repair durable:
--   * rerun an idempotent post-bootstrap backfill for any late NULL rows;
--   * install AFTER INSERT triggers so future old-binary inserts are stamped to
--     the completed bootstrap admin whenever bootstrap has already happened.
-- The columns intentionally remain nullable so not-yet-bootstrapped installs can
-- still accept pre-bootstrap rows and let BootstrapFirstAdmin claim them later.

CREATE TRIGGER push_subscriptions_claim_legacy_userless_ai
AFTER INSERT ON push_subscriptions
WHEN NEW.user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1)
BEGIN
    UPDATE push_subscriptions
    SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
    WHERE id = NEW.id AND user_id IS NULL;
END;

CREATE TRIGGER device_registrations_claim_legacy_userless_ai
AFTER INSERT ON device_registrations
WHEN NEW.user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1)
BEGIN
    UPDATE device_registrations
    SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
    WHERE id = NEW.id AND user_id IS NULL;
END;

UPDATE push_subscriptions
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);

UPDATE device_registrations
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
