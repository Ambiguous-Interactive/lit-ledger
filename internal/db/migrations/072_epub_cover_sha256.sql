-- 072_epub_cover_sha256.sql
-- lit-ledger:db-portability portable
-- Postgres: the equivalent migration lives in
-- migrations/postgres/077_epub_cover_sha256.sql with the same statement.

-- Persist the SHA-256 of the exact JPEG bytes the OPDS cover endpoint serves
-- for a copy, written where those bytes are first produced: at publication
-- for an embedded cover, at cover generation for a drawn one, and after the
-- first full cover read for rows written before the column existed. The
-- cover handler revalidates a conditional request from this column in one
-- indexed row read and skips the storage read and JPEG re-encode on a hit,
-- which is the billed operation on object-storage deployments. Nullable with no
-- default: a rolling deploy keeps the old binary inserting and serving
-- unchanged, and an unknown digest just falls back to the full read.
ALTER TABLE storage_assets ADD COLUMN epub_cover_sha256 TEXT
    CHECK (epub_cover_sha256 IS NULL OR length(epub_cover_sha256) = 64);
