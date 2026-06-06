-- 046_sync_library_scope.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive library scope columns live in
-- migrations/042_sync_library_scope.sql.
-- The columns intentionally remain nullable for rolling deploy compatibility.
-- Postgres uses DEFAULT 1 as the old-binary effective-default mechanism for
-- configless rows; config-backed events are repaired by trigger/backfill so
-- they inherit the owning config library. Do not convert these rollout columns
-- to NOT NULL without a separate compatibility plan.

ALTER TABLE ebook_sync_configs
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE ebook_sync_configs SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_ebook_sync_configs_library_id ON ebook_sync_configs(library_id);

ALTER TABLE ebook_sync_events
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE ebook_sync_events e
   SET library_id = cfg.library_id
  FROM ebook_sync_configs cfg
 WHERE e.config_id = cfg.id
   AND cfg.library_id IS NOT NULL
   AND e.library_id IS DISTINCT FROM cfg.library_id;
UPDATE ebook_sync_events SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_ebook_sync_events_library_id ON ebook_sync_events(library_id);

CREATE OR REPLACE FUNCTION ebook_sync_events_library_id_config_bi()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    config_library_id BIGINT;
BEGIN
    IF NEW.config_id IS NOT NULL THEN
        SELECT cfg.library_id INTO config_library_id
          FROM ebook_sync_configs cfg
         WHERE cfg.id = NEW.config_id;
        IF config_library_id IS NOT NULL THEN
            NEW.library_id := config_library_id;
        END IF;
    ELSIF NEW.library_id IS NULL THEN
        NEW.library_id := 1;
    END IF;
    IF NEW.book_id IS NOT NULL AND NEW.library_id IS NOT NULL THEN
        UPDATE books
           SET library_id = NEW.library_id
         WHERE id = NEW.book_id
           AND source = 'ebook_sync'
           AND library_id IS DISTINCT FROM NEW.library_id;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER ebook_sync_events_library_id_config_bi
BEFORE INSERT ON ebook_sync_events
FOR EACH ROW EXECUTE FUNCTION ebook_sync_events_library_id_config_bi();

CREATE OR REPLACE FUNCTION ebook_sync_events_book_library_repair_au()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.book_id IS NOT NULL AND NEW.library_id IS NOT NULL THEN
        UPDATE books
           SET library_id = NEW.library_id
         WHERE id = NEW.book_id
           AND source = 'ebook_sync'
           AND library_id IS DISTINCT FROM NEW.library_id;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER ebook_sync_events_book_library_repair_au
AFTER UPDATE OF book_id ON ebook_sync_events
FOR EACH ROW
WHEN (
    NEW.book_id IS NOT NULL
    AND NEW.library_id IS NOT NULL
    AND (OLD.book_id IS NULL OR NEW.book_id IS DISTINCT FROM OLD.book_id)
)
EXECUTE FUNCTION ebook_sync_events_book_library_repair_au();

UPDATE books b
   SET library_id = fixed.library_id
  FROM (
      SELECT book_id, MIN(library_id) AS library_id
        FROM ebook_sync_events
       WHERE book_id IS NOT NULL
         AND library_id IS NOT NULL
       GROUP BY book_id
      HAVING COUNT(DISTINCT library_id) = 1
  ) fixed
 WHERE b.id = fixed.book_id
   AND b.source = 'ebook_sync'
   AND b.library_id IS DISTINCT FROM fixed.library_id;
