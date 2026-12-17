-- 027_identity.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive identity schema lives in
-- migrations/postgres/029_identity.sql.
-- Identity foundation tables for Phase 4. This migration is additive: it
-- creates new auth-owned tables without changing existing single-user
-- content tables, so old binaries keep their current write paths during
-- rolling deploys.

CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    display_name TEXT NOT NULL,
    email TEXT,
    avatar_url TEXT,
    avatar_asset_ref TEXT,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK(status IN ('active', 'disabled', 'deleted')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_users_email ON users(email) WHERE email IS NOT NULL;
CREATE INDEX idx_users_status ON users(status);

CREATE TABLE instance_admins (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    granted_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    bootstrap INTEGER NOT NULL DEFAULT 0 CHECK(bootstrap IN (0, 1)),
    granted_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_instance_admins_granted_by_user_id ON instance_admins(granted_by_user_id)
    WHERE granted_by_user_id IS NOT NULL;

CREATE TABLE identity_bootstrap (
    id INTEGER PRIMARY KEY CHECK(id = 1),
    completed_by_user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    completed_at INTEGER NOT NULL
) STRICT;

CREATE TABLE external_identities (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    issuer TEXT NOT NULL,
    subject TEXT NOT NULL,
    email_snapshot TEXT,
    last_login_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(provider, issuer, subject)
) STRICT;

CREATE INDEX idx_external_identities_user_id ON external_identities(user_id);

CREATE TABLE sessions (
    id INTEGER PRIMARY KEY,
    session_token_hash TEXT NOT NULL UNIQUE
        CHECK(length(session_token_hash) = 71
              AND substr(session_token_hash, 1, 7) = 'sha256:'
              AND substr(session_token_hash, 8) NOT GLOB '*[^0-9a-f]*'),
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL,
    revoked_at INTEGER,
    user_agent TEXT,
    ip_address TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_sessions_user_id ON sessions(user_id);
CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);
CREATE INDEX idx_sessions_revoked_at ON sessions(revoked_at) WHERE revoked_at IS NOT NULL;

CREATE TABLE invitations (
    id INTEGER PRIMARY KEY,
    target_email TEXT,
    label TEXT,
    library_scope TEXT,
    role TEXT NOT NULL
        CHECK(role IN ('instance_admin', 'library_admin', 'contributor', 'reader', 'revoked')),
    token_hash TEXT NOT NULL UNIQUE
        CHECK(length(token_hash) = 71
              AND substr(token_hash, 1, 7) = 'sha256:'
              AND substr(token_hash, 8) NOT GLOB '*[^0-9a-f]*'),
    expires_at INTEGER NOT NULL,
    redeemed_at INTEGER,
    redeemed_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    revoked_at INTEGER,
    created_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK(target_email IS NOT NULL OR label IS NOT NULL)
) STRICT;

CREATE INDEX idx_invitations_target_email ON invitations(target_email) WHERE target_email IS NOT NULL;
CREATE INDEX idx_invitations_created_by_user_id ON invitations(created_by_user_id);
CREATE INDEX idx_invitations_redeemed_by_user_id ON invitations(redeemed_by_user_id);
