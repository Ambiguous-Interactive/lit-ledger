-- 039_libraries.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive library/membership schema lives in
-- migrations/postgres/043_libraries.sql.
-- Phase 6 foundation tables for shared libraries and per-library roles. This
-- migration is additive: it creates new tables without changing existing
-- content write paths, so old binaries keep working during rolling deploys.
-- A default library row is created so existing single-library installs and
-- legacy pending library-role invitations have a real membership target.

CREATE TABLE libraries (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT,
    created_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_libraries_created_by_user_id ON libraries(created_by_user_id)
    WHERE created_by_user_id IS NOT NULL;

INSERT INTO libraries (id, name, description, created_by_user_id, created_at, updated_at)
VALUES (
    1,
    'Default Library',
    'Default library for existing single-library data and legacy invitations.',
    NULL,
    unixepoch('now') * 1000,
    unixepoch('now') * 1000
)
ON CONFLICT(id) DO NOTHING;

CREATE TABLE library_memberships (
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL
        CHECK(role IN ('library_admin', 'contributor', 'reader', 'revoked')),
    granted_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK(
        (role = 'revoked' AND revoked_at IS NOT NULL)
        OR (role <> 'revoked' AND revoked_at IS NULL)
    ),
    PRIMARY KEY(library_id, user_id)
) STRICT;

CREATE INDEX idx_library_memberships_user_id ON library_memberships(user_id);
CREATE INDEX idx_library_memberships_granted_by_user_id
    ON library_memberships(granted_by_user_id)
    WHERE granted_by_user_id IS NOT NULL;
CREATE INDEX idx_library_memberships_role ON library_memberships(role);

UPDATE invitations
SET library_scope = 'library:1',
    updated_at = unixepoch('now') * 1000
WHERE role IN ('library_admin', 'contributor', 'reader');
