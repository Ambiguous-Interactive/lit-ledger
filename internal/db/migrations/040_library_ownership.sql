-- 040_library_ownership.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive ownership columns live in
-- migrations/postgres/044_library_ownership.sql.
-- Phase 6 ownership stamp for catalog/source/import rows. Columns stay
-- nullable during rollout because older binaries do not bind them; repair
-- triggers claim omitted values for the migration-created default library.

ALTER TABLE books ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
DROP TRIGGER IF EXISTS books_au;
CREATE TRIGGER books_au AFTER UPDATE OF title, subtitle, description ON books BEGIN
    INSERT INTO books_fts(books_fts, rowid, title, subtitle, description)
    VALUES ('delete', old.id, old.title, old.subtitle, old.description);
    INSERT INTO books_fts(rowid, title, subtitle, description)
    VALUES (new.id, new.title, new.subtitle, new.description);
END;
UPDATE books SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_books_library_id ON books(library_id);
DROP INDEX IF EXISTS idx_books_work_key_unique;
CREATE UNIQUE INDEX idx_books_library_work_key_unique
    ON books(library_id, work_key)
    WHERE work_key IS NOT NULL;

CREATE TRIGGER books_library_id_default_ai
AFTER INSERT ON books
WHEN NEW.library_id IS NULL
BEGIN
    UPDATE books SET library_id = 1 WHERE id = NEW.id;
END;

ALTER TABLE source_configs ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE source_configs SET library_id = 1 WHERE library_id IS NULL;

-- SQLite cannot drop the inline UNIQUE(source_id, label) from migration 017,
-- so rebuild source_configs to replace it with the Phase 6 per-library
-- uniqueness key. source_config_schedules is the only child table; copy it
-- aside first so dropping/recreating the parent cannot cascade-delete schedule
-- state while foreign_keys stays enabled inside the migration transaction.
CREATE TABLE source_config_schedules_040_saved (
    config_id INTEGER PRIMARY KEY,
    cron      TEXT NOT NULL,
    last_run  DATETIME,
    next_run  DATETIME
);
INSERT INTO source_config_schedules_040_saved (config_id, cron, last_run, next_run)
SELECT config_id, cron, last_run, next_run FROM source_config_schedules;
DROP TABLE source_config_schedules;

CREATE TABLE source_configs_040_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT,
    source_id  TEXT NOT NULL,
    label      TEXT NOT NULL,
    settings   TEXT NOT NULL DEFAULT '{}',
    enabled    INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (enabled IN (0, 1)),
    CHECK (length(label) > 0)
);
INSERT INTO source_configs_040_new (id, library_id, source_id, label, settings, enabled, created_at, updated_at)
SELECT id, COALESCE(library_id, 1), source_id, label, settings, enabled, created_at, updated_at
FROM source_configs;
DROP TABLE source_configs;
ALTER TABLE source_configs_040_new RENAME TO source_configs;

CREATE INDEX idx_source_configs_source_id ON source_configs(source_id);
CREATE INDEX idx_source_configs_enabled ON source_configs(enabled);
CREATE UNIQUE INDEX idx_source_configs_library_source_label_unique
    ON source_configs(library_id, source_id, label);

CREATE TABLE source_config_schedules (
    config_id  INTEGER PRIMARY KEY REFERENCES source_configs(id) ON DELETE CASCADE,
    cron       TEXT NOT NULL,
    last_run   DATETIME,
    next_run   DATETIME,
    CHECK (length(cron) > 0)
);
INSERT INTO source_config_schedules (config_id, cron, last_run, next_run)
SELECT config_id, cron, last_run, next_run FROM source_config_schedules_040_saved;
DROP TABLE source_config_schedules_040_saved;

CREATE TRIGGER source_configs_library_id_default_ai
AFTER INSERT ON source_configs
WHEN NEW.library_id IS NULL
BEGIN
    UPDATE source_configs SET library_id = 1 WHERE id = NEW.id;
END;

ALTER TABLE import_history ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE import_history SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_import_history_library_imported_id
    ON import_history(library_id, imported_at DESC, id DESC);

CREATE TRIGGER import_history_library_id_default_ai
AFTER INSERT ON import_history
WHEN NEW.library_id IS NULL
BEGIN
    UPDATE import_history SET library_id = 1 WHERE id = NEW.id;
END;

ALTER TABLE calibre_libraries ADD COLUMN owner_library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE calibre_libraries SET owner_library_id = 1 WHERE owner_library_id IS NULL;
CREATE INDEX idx_calibre_libraries_owner_library_id
    ON calibre_libraries(owner_library_id);

CREATE TRIGGER calibre_libraries_owner_library_id_default_ai
AFTER INSERT ON calibre_libraries
WHEN NEW.owner_library_id IS NULL
BEGIN
    UPDATE calibre_libraries SET owner_library_id = 1 WHERE id = NEW.id;
END;
