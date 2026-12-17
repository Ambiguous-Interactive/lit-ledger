-- 013_file_hash_index.sql
-- Enforce SHA-256 identity on digital_files.file_hash.
-- The column already exists (see 001_initial_schema.sql); this migration adds
-- a partial UNIQUE index so that two rows cannot share a non-null hash, and a
-- pair of BEFORE triggers that enforce the canonical 64-hex-char format.
--
-- Plan-fidelity note (D52): the original plan called for a CHECK constraint
-- on digital_files.file_hash. SQLite does not support adding a CHECK
-- constraint to an existing column via ALTER TABLE, and rebuilding
-- digital_files would require coordinated data copy across editions and
-- instances that is out of scope for this migration. BEFORE INSERT / BEFORE
-- UPDATE triggers give us equivalent enforcement: any write that leaves
-- file_hash in a non-null, non-canonical state raises ABORT with a clear
-- message. Future phases (and the Phase 8 "calibre-multi-library" skill)
-- must treat "plan says CHECK on existing column" as shorthand for
-- "substitute BEFORE triggers here".

-- Pre-flight: coerce any pre-existing non-canonical hash to NULL so that the
-- UNIQUE index and triggers below cannot fail on legacy data. Anything that
-- is either not 64 chars or contains a non-[0-9a-f] byte is considered
-- non-canonical.
UPDATE digital_files
   SET file_hash = NULL
 WHERE file_hash IS NOT NULL
   AND (length(file_hash) != 64
        OR file_hash GLOB '*[^0-9a-f]*');

CREATE UNIQUE INDEX idx_digital_files_file_hash
    ON digital_files(file_hash)
    WHERE file_hash IS NOT NULL;

-- The GLOB `*[^0-9a-f]*` check rejects any string that contains a character
-- outside the lowercase-hex class at any position. Combined with the length
-- check this is exactly `^[0-9a-f]{64}$`.
CREATE TRIGGER digital_files_file_hash_format_insert
BEFORE INSERT ON digital_files
FOR EACH ROW
WHEN NEW.file_hash IS NOT NULL
  AND (length(NEW.file_hash) != 64
       OR NEW.file_hash GLOB '*[^0-9a-f]*')
BEGIN
    SELECT RAISE(ABORT, 'digital_files.file_hash must be 64 lowercase hex characters');
END;

CREATE TRIGGER digital_files_file_hash_format_update
BEFORE UPDATE OF file_hash ON digital_files
FOR EACH ROW
WHEN NEW.file_hash IS NOT NULL
  AND NEW.file_hash IS NOT OLD.file_hash
  AND (length(NEW.file_hash) != 64
       OR NEW.file_hash GLOB '*[^0-9a-f]*')
BEGIN
    SELECT RAISE(ABORT, 'digital_files.file_hash must be 64 lowercase hex characters');
END;
