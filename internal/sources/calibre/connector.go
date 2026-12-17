// Package calibre contains the Calibre SourceConnector implementation.
//
// Calibre is a "special" connector: unlike LibraryThing (and future
// Goodreads / OpenLibrary / TasteDive integrations) it does NOT store its
// instance rows in source_configs. It adapts the existing
// calibre_libraries table (migration 004 / 014) so the rich per-library
// UX the user already relies on -- add / edit / delete libraries, sync
// history, overlap matrix, schedules -- is preserved verbatim.
//
// The connector's role in the registry is:
//   - to advertise Calibre as a "Source" alongside LibraryThing in
//     /api/source-connectors so the frontend can render a single unified
//     "Sources" list.
//   - to expose Sync(ctx, cfg) as a thin wrapper over
//     CalibreSyncService.Sync so future generic dispatch paths
//     (scheduler, bulk operations) can treat Calibre uniformly.
//
// Calibre's cfg.Settings is expected to carry:
//
//	{"library_id": <int64>}    // canonical
//	{"library_path": "..."}    // accepted but currently unused; reserved
//	                           // for future "add library from sources
//	                           // page" flow that adapts the calibre-
//	                           // libraries endpoint behind the scenes.
//
// Tests drive the connector through a CalibreSyncAdapter so they do not
// need to spin up a real CalibreSyncService.
package calibre

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	calibrepkg "github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
)

// SourceID is the connector's identifier; must be present in
// internal/sources.Registry.
const SourceID = "calibre"

// CalibreSyncAdapter is the minimal surface the connector needs from the
// sync service. Keeping this an interface lets tests inject a fake
// without constructing the full CalibreSyncService.
type CalibreSyncAdapter interface {
	Sync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error)
	GetLibrary(ctx context.Context, libraryID int64) (*models.CalibreLibrary, error)
}

// PathValidator reports whether a filesystem path is within the server's
// configured allowlist of browseable roots (FS_BROWSE_ROOTS plus $HOME /
// $DATA_DIR). The Calibre connector's Test operation opens
// metadata.db at a caller-supplied path; without an allowlist check, an
// API caller could probe arbitrary filesystem paths for the file's
// existence. services.FilesystemService.IsAllowed satisfies this
// interface in production.
type PathValidator interface {
	IsAllowed(path string) bool
}

// Connector is the Calibre SourceConnector.
type Connector struct {
	svc       CalibreSyncAdapter
	validator PathValidator
}

// New returns a Calibre connector backed by the given sync adapter. The
// PathValidator is optional: when nil, Test enforces no allowlist (used
// by unit tests that exercise the adapter directly). Production wiring
// in router.go passes services.FilesystemService so caller-supplied
// paths are confined to the configured roots.
func New(svc CalibreSyncAdapter) *Connector {
	return &Connector{svc: svc}
}

// NewWithValidator is the production constructor: it wires a
// PathValidator so the Test operation refuses paths outside the
// allowlist.
func NewWithValidator(svc CalibreSyncAdapter, v PathValidator) *Connector {
	return &Connector{svc: svc, validator: v}
}

// settingsSchema is served verbatim by SettingsSchema. It documents the
// shape the frontend form renderer uses when a user configures a Calibre
// instance -- although the UI deep-links to /calibre/libraries instead of
// rendering a generic form today.
var settingsSchema = json.RawMessage(`{
  "$schema": "http://json-schema.org/draft-07/schema#",
  "type": "object",
  "properties": {
    "library_id": {
      "type": "integer",
      "description": "ID of the row in calibre_libraries this connector config references."
    },
    "library_path": {
      "type": "string",
      "description": "Absolute filesystem path to the Calibre library root (directory containing metadata.db). Optional when library_id is supplied."
    }
  },
  "additionalProperties": false
}`)

// SourceID returns the stable source identifier.
func (c *Connector) SourceID() string { return SourceID }

// DefaultMediaType satisfies connector.MediaTyped: every book a Calibre
// library exports is a digital ebook file (epub/pdf/mobi/…). The ingest
// path still calls DeriveMediaType per-book from the format set, so this
// return value is authoritative only for hypothetical Calibre rows that
// carry no formats at all.
func (c *Connector) DefaultMediaType() string { return models.MediaTypeDigital }

// Capabilities advertises the operations Calibre supports.
func (c *Connector) Capabilities() []connector.Capability {
	return []connector.Capability{
		connector.CapContinuousSync,
		connector.CapTestConnection,
		connector.CapMultipleAccounts,
	}
}

// SettingsSchema returns the JSON Schema document describing cfg.Settings.
func (c *Connector) SettingsSchema() json.RawMessage {
	return settingsSchema
}

// calibreSettings is the parsed form of a Calibre connector's Settings
// blob. Either LibraryID or LibraryPath may be populated; LibraryID is
// preferred because it ties the config to an existing calibre_libraries
// row.
type calibreSettings struct {
	LibraryID   int64  `json:"library_id,omitempty"`
	LibraryPath string `json:"library_path,omitempty"`
}

func parseSettings(raw json.RawMessage) (*calibreSettings, error) {
	if len(raw) == 0 {
		return &calibreSettings{}, nil
	}
	// Match the LibraryThing connector: DisallowUnknownFields promotes
	// typos (e.g., "libraryId" vs "library_id") to an explicit parse error
	// rather than a silently-dropped field that surfaces later as a
	// confusing "neither library_id nor library_path supplied" error.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s calibreSettings
	if err := dec.Decode(&s); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			return nil, fmt.Errorf("calibre settings: invalid JSON at byte %d", syn.Offset)
		}
		return nil, fmt.Errorf("calibre settings: invalid JSON shape")
	}
	return &s, nil
}

// Test opens the Calibre metadata.db at Settings.library_path (or the
// path attached to Settings.library_id) and returns nil on success.
//
// Filesystem allowlist (H5): when a PathValidator was wired in, the
// resolved path MUST satisfy validator.IsAllowed before any os/Lstat is
// issued. Without this check, an API caller could probe arbitrary
// filesystem paths (e.g., "../../../etc") for the existence of
// metadata.db and use the error shape as a side-channel oracle.
func (c *Connector) Test(ctx context.Context, cfg connector.Config) error {
	settings, err := parseSettings(cfg.Settings)
	if err != nil {
		return err
	}
	path := settings.LibraryPath
	if path == "" && settings.LibraryID != 0 {
		lib, err := c.svc.GetLibrary(ctx, settings.LibraryID)
		if err != nil {
			return fmt.Errorf("calibre: loading library %d: %w", settings.LibraryID, err)
		}
		path = lib.LibraryPath
	}
	if path == "" {
		return fmt.Errorf("calibre: neither library_id nor library_path supplied in settings")
	}
	if c.validator != nil && !c.validator.IsAllowed(path) {
		return fmt.Errorf("calibre: library_path %q is outside the filesystem allowlist", path)
	}
	reader, err := calibrepkg.NewReader(filepath.Join(path, "metadata.db"))
	if err != nil {
		return fmt.Errorf("calibre: opening metadata.db at %q: %w", path, err)
	}
	defer func() { _ = reader.Close() }()
	// A successful open + a cheap ListBooks is the canonical smoke test.
	if _, err := reader.ListBooks(ctx); err != nil {
		return fmt.Errorf("calibre: reading metadata.db: %w", err)
	}
	return nil
}

// ImportOnce is not supported: Calibre is a continuous source. Callers
// must invoke Sync instead.
func (c *Connector) ImportOnce(ctx context.Context, cfg connector.Config, payload io.Reader) (*connector.SyncReport, error) {
	return nil, fmt.Errorf("calibre: %w: use Sync for Calibre libraries", connector.ErrUnsupported)
}

// Sync triggers a Calibre library sync for the library identified by
// cfg.Settings.library_id. The returned SyncReport mirrors the counts in
// the models.CalibreSyncLog the sync service produced.
func (c *Connector) Sync(ctx context.Context, cfg connector.Config) (*connector.SyncReport, error) {
	settings, err := parseSettings(cfg.Settings)
	if err != nil {
		return nil, err
	}
	if settings.LibraryID == 0 {
		return nil, fmt.Errorf("calibre: Sync requires settings.library_id")
	}
	start := time.Now()
	log, err := c.svc.Sync(ctx, settings.LibraryID)
	duration := time.Since(start)
	if err != nil {
		// If a partial log was returned, surface the counts anyway.
		report := &connector.SyncReport{Duration: duration, Errors: []string{err.Error()}}
		if log != nil {
			report.Added = log.BooksAdded
			report.Updated = log.BooksUpdated
			report.Skipped = log.BooksSkipped
		}
		return report, err
	}
	report := &connector.SyncReport{Duration: duration}
	if log != nil {
		report.Added = log.BooksAdded
		report.Updated = log.BooksUpdated
		report.Skipped = log.BooksSkipped
	}
	return report, nil
}
