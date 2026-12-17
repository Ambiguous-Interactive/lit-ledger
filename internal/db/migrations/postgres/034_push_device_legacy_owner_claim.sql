-- 034_push_device_legacy_owner_claim.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent trigger/backfill migration lives in
-- migrations/032_push_device_legacy_owner_claim.sql.
--
-- Migration 033 added nullable user_id columns so old binaries could keep
-- inserting push/device rows while a deployment rolled forward. Rows that
-- existed when 033 ran were backfilled immediately, and rows on fresh installs
-- are backfilled by BootstrapFirstAdmin. The remaining mixed-version edge case
-- is an already-bootstrapped instance where an old binary inserts after 033's
-- one-time UPDATE. Those rows default to NULL and would be invisible to the new
-- per-user list/delete APIs.
--
-- Keep the schema additive, but make ownership repair durable:
--   * rerun an idempotent post-bootstrap backfill for any late NULL rows;
--   * install BEFORE INSERT triggers so future old-binary inserts are stamped to
--     the completed bootstrap admin whenever bootstrap has already happened.
-- The columns intentionally remain nullable so not-yet-bootstrapped installs can
-- still accept pre-bootstrap rows and let BootstrapFirstAdmin claim them later.

CREATE OR REPLACE FUNCTION claim_legacy_userless_push_device_owner()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    owner_id BIGINT;
BEGIN
    IF NEW.user_id IS NULL THEN
        SELECT completed_by_user_id
        INTO owner_id
        FROM identity_bootstrap
        WHERE id = 1;

        IF owner_id IS NOT NULL THEN
            NEW.user_id := owner_id;
        END IF;
    END IF;

    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS push_subscriptions_claim_legacy_userless_bi ON push_subscriptions;
CREATE TRIGGER push_subscriptions_claim_legacy_userless_bi
BEFORE INSERT ON push_subscriptions
FOR EACH ROW
EXECUTE FUNCTION claim_legacy_userless_push_device_owner();

DROP TRIGGER IF EXISTS device_registrations_claim_legacy_userless_bi ON device_registrations;
CREATE TRIGGER device_registrations_claim_legacy_userless_bi
BEFORE INSERT ON device_registrations
FOR EACH ROW
EXECUTE FUNCTION claim_legacy_userless_push_device_owner();

UPDATE push_subscriptions
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);

UPDATE device_registrations
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
