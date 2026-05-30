-- 040_oidc_native_handoff_verifier.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive auth-state column lives in
-- migrations/037_oidc_native_handoff_verifier.sql.

ALTER TABLE oidc_auth_states
    ADD COLUMN native_handoff_verifier_hash TEXT
        CHECK(native_handoff_verifier_hash IS NULL
              OR native_handoff_verifier_hash ~ '^sha256:[0-9a-f]{64}$');
