-- 042_sync_library_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive library scope columns live in
-- migrations/postgres/046_sync_library_scope.sql.
-- Phase 6 library scope for the ebook-sync feature. ebook_sync_configs and
-- ebook_sync_events gain a nullable library_id so their routes can move from
-- instance-admin-only into per-library library-admin enforcement, mirroring the
-- source_configs ownership stamp in migration 040. The columns stay nullable
-- during rollout because older binaries do not bind them; AFTER INSERT repair
-- triggers claim omitted values for the migration-created default library, and
-- events with a config_id inherit that config's library.

ALTER TABLE ebook_sync_configs ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE ebook_sync_configs SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_ebook_sync_configs_library_id ON ebook_sync_configs(library_id);

CREATE TRIGGER ebook_sync_configs_library_id_default_ai
AFTER INSERT ON ebook_sync_configs
WHEN NEW.library_id IS NULL
BEGIN
    UPDATE ebook_sync_configs SET library_id = 1 WHERE id = NEW.id;
END;

ALTER TABLE ebook_sync_events ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE ebook_sync_events
   SET library_id = (
       SELECT cfg.library_id
       FROM ebook_sync_configs cfg
       WHERE cfg.id = ebook_sync_events.config_id
   )
 WHERE config_id IS NOT NULL
   AND EXISTS (
       SELECT 1
       FROM ebook_sync_configs cfg
       WHERE cfg.id = ebook_sync_events.config_id
         AND cfg.library_id IS NOT NULL
   )
   AND (
       library_id IS NULL
       OR library_id IS NOT (
           SELECT cfg.library_id
           FROM ebook_sync_configs cfg
           WHERE cfg.id = ebook_sync_events.config_id
       )
   );
UPDATE ebook_sync_events SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_ebook_sync_events_library_id ON ebook_sync_events(library_id);

CREATE TRIGGER ebook_sync_events_library_id_default_ai
AFTER INSERT ON ebook_sync_events
WHEN NEW.config_id IS NULL AND NEW.library_id IS NULL
BEGIN
    UPDATE ebook_sync_events SET library_id = 1 WHERE id = NEW.id;
    UPDATE books
       SET library_id = 1
     WHERE id = NEW.book_id
       AND source = 'ebook_sync'
       AND library_id IS NOT 1;
END;

CREATE TRIGGER ebook_sync_events_library_id_config_ai
AFTER INSERT ON ebook_sync_events
WHEN NEW.config_id IS NOT NULL
BEGIN
    UPDATE ebook_sync_events
       SET library_id = (
           SELECT cfg.library_id
           FROM ebook_sync_configs cfg
           WHERE cfg.id = NEW.config_id
       )
     WHERE id = NEW.id
       AND EXISTS (
           SELECT 1
           FROM ebook_sync_configs cfg
           WHERE cfg.id = NEW.config_id
             AND cfg.library_id IS NOT NULL
       )
       AND library_id IS NOT (
           SELECT cfg.library_id
           FROM ebook_sync_configs cfg
           WHERE cfg.id = NEW.config_id
       );
    UPDATE books
       SET library_id = (
           SELECT e.library_id
           FROM ebook_sync_events e
           WHERE e.id = NEW.id
       )
     WHERE id = NEW.book_id
       AND source = 'ebook_sync'
       AND EXISTS (
           SELECT 1
           FROM ebook_sync_events e
           WHERE e.id = NEW.id
             AND e.library_id IS NOT NULL
       )
       AND library_id IS NOT (
           SELECT e.library_id
           FROM ebook_sync_events e
           WHERE e.id = NEW.id
       );
END;

CREATE TRIGGER ebook_sync_events_book_library_id_au
AFTER UPDATE OF book_id ON ebook_sync_events
WHEN NEW.book_id IS NOT NULL
 AND NEW.library_id IS NOT NULL
 AND (OLD.book_id IS NULL OR OLD.book_id IS NOT NEW.book_id)
BEGIN
    UPDATE books
       SET library_id = NEW.library_id
     WHERE id = NEW.book_id
       AND source = 'ebook_sync'
       AND library_id IS NOT NEW.library_id;
END;

UPDATE books
   SET library_id = (
       SELECT MIN(e.library_id)
       FROM ebook_sync_events e
       WHERE e.book_id = books.id
         AND e.library_id IS NOT NULL
   )
 WHERE source = 'ebook_sync'
   AND EXISTS (
       SELECT 1
       FROM ebook_sync_events e
       WHERE e.book_id = books.id
         AND e.library_id IS NOT NULL
       GROUP BY e.book_id
       HAVING COUNT(DISTINCT e.library_id) = 1
          AND MIN(e.library_id) IS NOT books.library_id
   );
