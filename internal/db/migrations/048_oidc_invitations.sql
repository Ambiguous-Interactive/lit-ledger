-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: migration 052_oidc_invitations.sql enforces the same rule with a PL/pgSQL trigger.

ALTER TABLE invitations ADD COLUMN require_oidc INTEGER NOT NULL DEFAULT 0
    CHECK (require_oidc IN (0, 1));

ALTER TABLE oidc_auth_states ADD COLUMN invitation_token_hash TEXT;

-- Older application revisions can still write during rollout. They cannot
-- redeem an SSO invitation without linking its verified recipient first.
CREATE TRIGGER invitations_require_oidc_redemption
BEFORE UPDATE OF redeemed_at ON invitations
WHEN OLD.redeemed_at IS NULL
    AND NEW.redeemed_at IS NOT NULL
    AND OLD.require_oidc = 1
    AND NOT EXISTS (
        SELECT 1
        FROM external_identities
        WHERE user_id = NEW.redeemed_by_user_id
          AND provider = 'oidc'
          AND email_snapshot = OLD.target_email
    )
BEGIN
    SELECT RAISE(ABORT, 'single sign-on invitation requires a matching OIDC identity');
END;
