-- 017_source_configs.sql
-- Generic source-connector configuration tables.
--
-- Calibre keeps its existing rich per-library UX via the calibre_libraries
-- table (migration 014) and the calibre_schedules table (migration 015):
-- the Calibre connector ADAPTS those tables rather than using the generic
-- source_configs table below. Every other connector (LibraryThing today;
-- Goodreads / OpenLibrary / TasteDive in the future) stores its user-
-- created instances here.
--
-- Schema notes:
--   - settings is an opaque TEXT blob validated against the connector's
--     SettingsSchema at write time in the API layer, not in SQLite. Keeping
--     the column schema-free lets new connectors ship without a migration.
--   - UNIQUE(source_id, label) prevents a single user from creating two
--     configs for the same source with the same label and makes mutation
--     endpoints idempotent-friendly.
--   - source_config_schedules sits beside source_configs and cascades on
--     delete so removing a config cannot orphan a schedule row.
--
-- Non-goals: this migration deliberately does NOT migrate any existing
-- calibre_libraries rows into source_configs. The Calibre connector adapts
-- the legacy table; merging is not reversible and would silently change
-- the URL structure and API semantics the user is already relying on.

CREATE TABLE IF NOT EXISTS source_configs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    source_id  TEXT NOT NULL,
    label      TEXT NOT NULL,
    settings   TEXT NOT NULL DEFAULT '{}',
    enabled    INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(source_id, label),
    CHECK (enabled IN (0, 1)),
    CHECK (length(label) > 0)
);

CREATE INDEX IF NOT EXISTS idx_source_configs_source_id ON source_configs(source_id);
CREATE INDEX IF NOT EXISTS idx_source_configs_enabled ON source_configs(enabled);

CREATE TABLE IF NOT EXISTS source_config_schedules (
    config_id  INTEGER PRIMARY KEY REFERENCES source_configs(id) ON DELETE CASCADE,
    cron       TEXT NOT NULL,
    last_run   DATETIME,
    next_run   DATETIME,
    CHECK (length(cron) > 0)
);
