-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: the equivalent migration uses INTEGER for catalog keys and timestamps.
CREATE TABLE opds_credentials (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) = 36),
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    library_id BIGINT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE CHECK (token_hash ~ '^sha256:[0-9a-f]{64}$'),
    label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 120),
    created_at BIGINT NOT NULL
);

CREATE INDEX idx_opds_credentials_user ON opds_credentials(user_id, created_at DESC, id DESC);
CREATE INDEX idx_opds_credentials_library ON opds_credentials(library_id);
