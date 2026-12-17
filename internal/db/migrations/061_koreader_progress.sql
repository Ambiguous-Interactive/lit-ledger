-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent migration uses BIGINT and DOUBLE PRECISION.
ALTER TABLE opds_credentials ADD COLUMN koreader_key_hash TEXT;
CREATE UNIQUE INDEX idx_opds_credentials_koreader_key ON opds_credentials(koreader_key_hash)
    WHERE koreader_key_hash IS NOT NULL;

-- Keep digest aliases after the corresponding asset is removed so a digest
-- collision can never redirect an already downloaded copy to another edition.
CREATE TABLE koreader_documents (
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    document TEXT NOT NULL CHECK (length(document) = 32),
    asset_id TEXT PRIMARY KEY NOT NULL CHECK (length(asset_id) = 36)
) STRICT;

CREATE INDEX idx_koreader_documents_lookup ON koreader_documents(library_id, document);

CREATE TABLE koreader_positions (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES koreader_documents(asset_id) ON DELETE CASCADE,
    locator TEXT NOT NULL CHECK (length(locator) BETWEEN 1 AND 4096),
    percentage REAL NOT NULL CHECK (percentage >= 0 AND percentage <= 1),
    device TEXT NOT NULL CHECK (length(device) BETWEEN 1 AND 255),
    device_id TEXT NOT NULL CHECK (length(device_id) BETWEEN 1 AND 255),
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, asset_id)
) STRICT;

CREATE INDEX idx_koreader_positions_asset ON koreader_positions(asset_id);

CREATE TABLE koreader_receipts (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES koreader_documents(asset_id) ON DELETE CASCADE,
    update_key TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, asset_id, update_key)
) STRICT;

CREATE INDEX idx_koreader_receipts_asset ON koreader_receipts(asset_id);
CREATE INDEX idx_koreader_receipts_updated ON koreader_receipts(updated_at);
CREATE INDEX idx_koreader_receipts_user_updated ON koreader_receipts(user_id, updated_at);
