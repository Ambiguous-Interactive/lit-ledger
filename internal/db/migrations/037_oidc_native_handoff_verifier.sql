-- 037_oidc_native_handoff_verifier.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive auth-state column lives in
-- migrations/postgres/040_oidc_native_handoff_verifier.sql.
--
-- Native/mobile OIDC flows use app custom-scheme callbacks for Expo handoff.
-- Because custom schemes are not app-owned, the callback state also carries a
-- server-side verifier hash. Only the initiating app receives the raw verifier
-- from POST /api/auth/oidc/start; a different app that intercepts code/state
-- cannot exchange them for a bearer session.

ALTER TABLE oidc_auth_states
    ADD COLUMN native_handoff_verifier_hash TEXT
        CHECK(native_handoff_verifier_hash IS NULL
              OR (length(native_handoff_verifier_hash) = 71
                  AND substr(native_handoff_verifier_hash, 1, 7) = 'sha256:'
                  AND substr(native_handoff_verifier_hash, 8) NOT GLOB '*[^0-9a-f]*'));
