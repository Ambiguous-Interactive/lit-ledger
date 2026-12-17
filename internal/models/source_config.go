package models

import (
	"encoding/json"
	"time"
)

// SourceConfig is a persistent user-created instance of a source
// connector (e.g. "My LibraryThing account"). It mirrors the shape of the
// source_configs table created in migration 017 and carries an opaque
// Settings JSON blob whose shape is defined by the connector's
// SettingsSchema.
// LibraryID identifies the shared library that owns imports and syncs
// produced by this config.
//
// The Calibre connector does NOT use SourceConfig rows -- Calibre adapts
// the calibre_libraries table (migration 004 / 014) so its per-library
// UX is preserved. Every other connector (LibraryThing today; Goodreads
// / OpenLibrary / TasteDive in the future) stores its instances as
// SourceConfig rows.
type SourceConfig struct {
	ID        int64           `json:"id"`
	LibraryID int64           `json:"libraryId"`
	SourceID  string          `json:"sourceId"`
	Label     string          `json:"label"`
	Settings  json.RawMessage `json:"settings"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// SourceConfigSchedule is the optional cron-driven schedule attached to a
// SourceConfig. Rows live in source_config_schedules and cascade on
// delete of the parent config. LastRun/NextRun are populated by the
// scheduler service after each tick; Cron is the user-supplied expression.
type SourceConfigSchedule struct {
	ConfigID int64      `json:"configId"`
	Cron     string     `json:"cron"`
	LastRun  *time.Time `json:"lastRun,omitempty"`
	NextRun  *time.Time `json:"nextRun,omitempty"`
}
