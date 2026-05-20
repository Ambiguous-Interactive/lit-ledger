-- 028_oidc_auth_states.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive identity schema lives in
-- migrations/postgres/030_oidc_auth_states.sql.
-- Stores short-lived, one-use OIDC authorization-code flow state. This
-- is additive and does not alter existing user/session write paths.

CREATE TABLE oidc_auth_states (
    id INTEGER PRIMARY KEY,
    state_hash TEXT NOT NULL UNIQUE
        CHECK(length(state_hash) = 71
              AND substr(state_hash, 1, 7) = 'sha256:'
              AND substr(state_hash, 8) NOT GLOB '*[^0-9a-f]*'),
    nonce_hash TEXT NOT NULL
        CHECK(length(nonce_hash) = 71
              AND substr(nonce_hash, 1, 7) = 'sha256:'
              AND substr(nonce_hash, 8) NOT GLOB '*[^0-9a-f]*'),
    code_verifier TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    user_agent TEXT,
    ip_address TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_oidc_auth_states_expires_at ON oidc_auth_states(expires_at);
