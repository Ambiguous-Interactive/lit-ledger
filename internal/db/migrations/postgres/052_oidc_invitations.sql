-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: migration 048_oidc_invitations.sql enforces the same rule with RAISE(ABORT).

ALTER TABLE invitations ADD COLUMN require_oidc INTEGER NOT NULL DEFAULT 0
    CHECK (require_oidc IN (0, 1));

ALTER TABLE oidc_auth_states ADD COLUMN invitation_token_hash TEXT;

-- Older application revisions can still write during rollout. They cannot
-- redeem an SSO invitation without linking its verified recipient first.
CREATE FUNCTION require_oidc_invitation_redemption()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM external_identities
        WHERE user_id = NEW.redeemed_by_user_id
          AND provider = 'oidc'
          AND email_snapshot = OLD.target_email
    ) THEN
        RAISE EXCEPTION 'single sign-on invitation requires a matching OIDC identity'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER invitations_require_oidc_redemption
BEFORE UPDATE OF redeemed_at ON invitations
FOR EACH ROW
WHEN (OLD.redeemed_at IS NULL AND NEW.redeemed_at IS NOT NULL AND OLD.require_oidc = 1)
EXECUTE FUNCTION require_oidc_invitation_redemption();
