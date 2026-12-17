// Package connector defines the generic "source connector" contract that
// every external book-data source (Calibre, LibraryThing, future Goodreads
// / OpenLibrary / TasteDive integrations) implements.
//
// The design mirrors Sonarr/Radarr's "Indexers" layer: each connector is a
// self-describing plug-in that tells the caller which capabilities it
// supports, emits a JSON Schema describing the shape of its Settings blob,
// and exposes a small set of lifecycle methods (Test / ImportOnce / Sync).
// The Registry in registry.go keeps the running set of installed
// connectors, guarded by the package-level sources registry so a connector
// cannot advertise a SourceID the rest of the system does not know about.
//
// Operation contract: any connector that is asked to perform an operation
// outside its declared Capabilities MUST return ErrUnsupported (wrapped is
// acceptable). HasCapability is the canonical check callers use before
// dispatching; failing the check surfaces a clear error rather than a
// "method returned nil" footgun.
package connector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// ErrUnsupported is returned when a Connector is asked to perform an
// operation outside its declared Capabilities.
var ErrUnsupported = errors.New("operation unsupported by connector")

// Capability enumerates the operations a connector may advertise. The
// enumeration is intentionally narrow: any new capability is a new public
// method on Connector and must land in the interface + contract tests at
// the same time so the frontend cannot gate UI on a capability the backend
// does not actually honor.
type Capability string

const (
	// CapOneShotImport indicates the connector can process a single
	// user-uploaded payload (e.g. a LibraryThing TSV). Dispatches to
	// Connector.ImportOnce.
	CapOneShotImport Capability = "one_shot_import"
	// CapContinuousSync indicates the connector can pull data from its
	// source on demand (via Connector.Sync) and is safe to schedule.
	CapContinuousSync Capability = "continuous_sync"
	// CapTestConnection indicates the connector exposes a cheap
	// reachability/credential check via Connector.Test.
	CapTestConnection Capability = "test_connection"
	// CapMultipleAccounts indicates more than one active Config for this
	// connector is meaningful (as opposed to a singleton connector where
	// a second Config would duplicate the first).
	CapMultipleAccounts Capability = "multiple_accounts"
)

// Config holds a user-created instance of a source (e.g. "My LibraryThing").
// Settings is a connector-defined JSON blob whose shape must match
// SettingsSchema; the HTTP layer parses/validates before it reaches the
// connector. LibraryID is the shared library that owns any rows the connector
// imports or syncs. Timestamps are populated from the DB row on load.
type Config struct {
	ID        int64           `json:"id"`
	LibraryID int64           `json:"libraryId"`
	SourceID  string          `json:"sourceId"`
	Label     string          `json:"label"`
	Settings  json.RawMessage `json:"settings"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// SyncReport is the common result surface of ImportOnce and Sync. Added /
// Updated / Removed / Skipped are counts; Errors is a free-form slice of
// error messages encountered during the run (non-fatal errors). Duration
// is the wall-clock elapsed time the connector measured.
//
// RetryAfter, when non-nil, advises the scheduler to push the next tick
// out by the given duration. Connectors SHOULD populate this on a rate-
// limited run so the scheduler can back off rather than retry on the next
// cron tick. Callers other than the scheduler MAY ignore RetryAfter.
type SyncReport struct {
	Added      int            `json:"added"`
	Updated    int            `json:"updated"`
	Removed    int            `json:"removed"`
	Skipped    int            `json:"skipped"`
	Errors     []string       `json:"errors,omitempty"`
	Duration   time.Duration  `json:"durationNanos"`
	RetryAfter *time.Duration `json:"retryAfter,omitempty"`
}

// Connector is the contract every source implementation must satisfy.
// Implementations register themselves with a Registry at startup (see
// cmd/server/main.go).
type Connector interface {
	// SourceID returns the stable machine identifier that links this
	// connector to a row in internal/sources.Registry.
	SourceID() string
	// Capabilities returns the operations this connector supports.
	// Callers SHOULD use HasCapability to check before dispatch.
	Capabilities() []Capability
	// SettingsSchema returns a JSON-Schema document describing the shape
	// of a valid Settings blob. The schema drives the frontend form
	// renderer and is the authoritative contract for Settings content.
	SettingsSchema() json.RawMessage
	// Test performs a cheap reachability / credential check. Connectors
	// that do not advertise CapTestConnection MUST return ErrUnsupported.
	Test(ctx context.Context, cfg Config) error
	// ImportOnce processes a single user-uploaded payload (e.g. a TSV).
	// Connectors without CapOneShotImport MUST return ErrUnsupported.
	ImportOnce(ctx context.Context, cfg Config, payload io.Reader) (*SyncReport, error)
	// Sync pulls data from the connector's origin source. Connectors
	// without CapContinuousSync MUST return ErrUnsupported.
	Sync(ctx context.Context, cfg Config) (*SyncReport, error)
}

// MediaTyped is an OPTIONAL add-on interface: connectors that can declare
// a default `media_type` for the books they ingest implement it so the
// ingest path can short-circuit derivation when the per-book signal is
// weak. Connectors that produce mixed media (a future Hardcover / Goodreads
// integration that surfaces both ebook and paperback editions) either
// return `models.MediaTypeUnknown` from this method OR decline to
// implement it, in which case the ingest path falls back to
// `internal/services/mediatype.go::DeriveMediaType`.
//
// This is NOT in the required Connector interface: it is strictly opt-in.
// The test suite (see contract_test.go::TestConnectorContract_MediaTypeOrDerived)
// asserts that every connector either implements MediaTyped OR is
// documented as deriving per-book.
type MediaTyped interface {
	// DefaultMediaType returns one of `models.MediaType*` constants.
	// Callers MUST treat an empty string as equivalent to MediaTypeUnknown.
	DefaultMediaType() string
}

// HasCapability reports whether c declares the given capability. Callers
// use this to gate dispatch; it is safe to call with a nil Connector
// (returns false).
func HasCapability(c Connector, cap Capability) bool {
	if c == nil {
		return false
	}
	for _, have := range c.Capabilities() {
		if have == cap {
			return true
		}
	}
	return false
}
