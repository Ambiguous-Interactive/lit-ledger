-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent migration uses BIGINT for catalog keys and timestamps.
CREATE TABLE opds_credentials (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) = 36),
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE
        CHECK (length(token_hash) = 71 AND substr(token_hash, 1, 7) = 'sha256:'
               AND substr(token_hash, 8) NOT GLOB '*[^0-9a-f]*'),
    label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 120),
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_opds_credentials_user ON opds_credentials(user_id, created_at DESC, id DESC);
CREATE INDEX idx_opds_credentials_library ON opds_credentials(library_id);
