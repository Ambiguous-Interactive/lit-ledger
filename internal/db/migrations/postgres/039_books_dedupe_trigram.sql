-- 039_books_dedupe_trigram.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: dedupe fuzzy scoring is performed in the repository fallback path;
-- no SQLite schema change is required.
--
-- pg_trgm is an optional Postgres extension on some managed installs. Enable
-- it when available so the narrow dedupe fallback can preselect candidates
-- with similarity(), but do not make migrations fail closed when the extension
-- cannot be installed. The repository catches missing similarity() support and
-- falls back to the portable Go scorer.

DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm;
EXCEPTION
    WHEN insufficient_privilege OR undefined_file THEN
        RAISE NOTICE 'pg_trgm extension unavailable; dedupe fuzzy matching will use portable scoring without trigram indexes';
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM pg_opclass
        WHERE opcname = 'gin_trgm_ops'
          AND pg_opclass_is_visible(oid)
    ) THEN
        CREATE INDEX IF NOT EXISTS idx_books_title_trgm
            ON books USING GIN (lower(title) gin_trgm_ops);
        CREATE INDEX IF NOT EXISTS idx_authors_name_trgm
            ON authors USING GIN (lower(name) gin_trgm_ops);
    ELSE
        RAISE NOTICE 'gin_trgm_ops unavailable; skipping trigram dedupe indexes';
    END IF;
END
$$;
