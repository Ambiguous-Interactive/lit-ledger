// Package librarything contains the LibraryThing SourceConnector.
//
// LibraryThing supports two ingest flows in Wave 5:
//
//  1. One-shot TSV upload — the user exports their full library from
//     librarything.com and posts the file to /api/source-configs/:id/import.
//     The TSV path remains the authoritative backfill path; LibraryThing's
//     terms of service forbid programmatic full-library pulls via the
//     REST API, so a fresh export still owns cold-start ingestion.
//
//  2. Incremental RSS sync — when the user has populated an apiKey +
//     username in cfg.Settings, Sync fetches the per-user RSS feed at
//     /rss/books/<username> and ingests recently-catalogued items
//     through the same ImportService path TSV import uses. This is safe
//     to schedule and keeps the library in sync between TSV refreshes
//     without violating LibraryThing's ToS.
//
// The Test button does a live probe against librarything.ck.getauthor
// with a known author key ("lewis,c_s"). A 200-parseable response is
// sufficient to prove the configured API key works; no user-identifying
// information is included in the probe request or in any logged output.
//
// Credential hygiene: the API key is the only sensitive value in
// cfg.Settings. It is NEVER logged, NEVER included in error messages,
// and NEVER round-tripped through user-facing HTTP bodies.
package librarything

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
)

// SourceID is the connector's identifier; must be present in
// internal/sources.Registry.
const SourceID = "librarything"

// probeAuthorKeys is the ordered fallback list of LibraryThing
// Common-Knowledge author keys Test uses to smoke-test an API key. We
// prefer a set of well-established authors whose catalog entries are
// effectively permanent; iterating through the list protects Test from a
// single upstream record being temporarily unavailable or renamed.
//
// Order matches descending cultural prevalence so the first probe is
// almost always enough in practice.
var probeAuthorKeys = []string{"lewis,c_s", "tolkien,jrr", "austen,jane"}

// LibraryThingImportAdapter is the minimal surface the connector needs
// from the import service. Tests substitute a fake. The detailed variant
// is used so the connector can project the in-memory "skipped" counter
// (dedupe hits) into connector.SyncReport.Skipped, and the RSS variant is
// used by Sync.
type LibraryThingImportAdapter interface {
	ImportLibraryThingTSVDetailedToLibrary(ctx context.Context, libraryID int64, filename string, reader io.Reader) (*services.LibraryThingImportResult, error)
	ImportLibraryThingRSSItemsToLibrary(ctx context.Context, libraryID int64, items []ltapi.RSSItem) (*services.LibraryThingImportResult, error)
}

// APIClient is the subset of *ltapi.Client the connector consumes. Kept as
// an interface so tests can substitute a stubbed client that does not hit
// the network.
type APIClient interface {
	GetAuthor(ctx context.Context, authorKey string) (*ltapi.AuthorResponse, error)
	FetchUserRSS(ctx context.Context, username string) ([]ltapi.RSSItem, error)
}

// APIClientFactory builds an APIClient bound to the per-config settings
// (primarily the developer API key, with forward-looking room for a future
// per-config URL override). Each Test / Sync call rebuilds a client with
// the settings from cfg.Settings so one connector instance in the registry
// can serve multiple source configs that each have their own credentials.
//
// Production wiring uses ltapi.NewClient under the hood with shared
// REST/RSS base URLs; tests substitute a closure that returns a stub
// implementation so no network I/O happens.
type APIClientFactory func(settings *LibraryThingSettings) APIClient

// LibraryThingSettings is the exported, parsed form of a LibraryThing
// connector's Settings blob. It is the argument passed to APIClientFactory
// so factories can reach per-config fields (e.g., future URL overrides)
// without a breaking signature change.
type LibraryThingSettings struct {
	Username string `json:"username,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
}

// Connector is the LibraryThing SourceConnector.
type Connector struct {
	svc     LibraryThingImportAdapter
	factory APIClientFactory
}

// New returns a LibraryThing connector backed by the given import service.
// The connector starts in TSV-only mode; callers that want Test / Sync to
// be functional must attach an APIClientFactory via WithAPIClient.
func New(svc LibraryThingImportAdapter) *Connector {
	return &Connector{svc: svc}
}

// WithAPIClient attaches an APIClientFactory used for the live Test probe
// and the RSS-based Sync path. Passing nil is a no-op so callers can
// thread a shared factory in conditionally.
func (c *Connector) WithAPIClient(factory APIClientFactory) *Connector {
	if factory != nil {
		c.factory = factory
	}
	return c
}

// settingsSchema documents the shape of cfg.Settings. Username is the
// subject of the RSS fetch; apiKey is the developer key required for the
// live Test probe. Both are optional in the schema because the one-shot
// TSV upload path does not need either — the connector surfaces a clear
// error at call time if Test or Sync is invoked without them.
var settingsSchema = json.RawMessage(`{
  "$schema": "http://json-schema.org/draft-07/schema#",
  "type": "object",
  "properties": {
    "username": {
      "type": "string",
      "description": "LibraryThing username. Required for Sync (fetches https://www.librarything.com/rss/books/<username>)."
    },
    "apiKey": {
      "type": "string",
      "format": "password",
      "description": "LibraryThing developer API key (https://www.librarything.com/services/keys.php). Required for Test and Sync; the one-shot TSV upload path does NOT need this."
    }
  },
  "additionalProperties": false
}`)

// SourceID returns the stable source identifier.
func (c *Connector) SourceID() string { return SourceID }

// DefaultMediaType satisfies connector.MediaTyped: LibraryThing is
// physical-only by contract (TSV + RSS carry no ebook-file metadata).
// The ingest path still invokes DeriveMediaType so an operator-specific
// variant that gains formats in the future reclassifies correctly.
func (c *Connector) DefaultMediaType() string {
	return models.MediaTypePhysical
}

// Capabilities advertises the operations LibraryThing supports. Wave 5
// adds CapContinuousSync: with an APIClient attached, Sync pulls the
// per-user RSS feed and dispatches each item through ImportService.
func (c *Connector) Capabilities() []connector.Capability {
	return []connector.Capability{
		connector.CapOneShotImport,
		connector.CapTestConnection,
		connector.CapContinuousSync,
		connector.CapMultipleAccounts,
	}
}

// SettingsSchema returns the JSON Schema document describing cfg.Settings.
func (c *Connector) SettingsSchema() json.RawMessage {
	return settingsSchema
}

// parseSettings decodes cfg.Settings into a LibraryThingSettings with
// DisallowUnknownFields so a common typo ({"apikey":"..."} with lowercase
// k) fails fast rather than being silently dropped and surfacing later as
// a confusing "requires settings.apiKey" error. The returned error NEVER
// includes the raw bytes — cfg.Settings carries the user's freshly-typed
// apiKey and echoing it into an error would leak the secret into logs.
func parseSettings(raw json.RawMessage) (*LibraryThingSettings, error) {
	if len(raw) == 0 {
		return &LibraryThingSettings{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s LibraryThingSettings
	if err := dec.Decode(&s); err != nil {
		// If the underlying error is a *json.SyntaxError, surface its byte
		// offset (n3) — that is position-only information and cannot echo
		// the content, including the apiKey. For everything else (type
		// mismatch, unknown field) use a generic message.
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			return nil, fmt.Errorf("librarything settings: invalid JSON at byte %d", syn.Offset)
		}
		return nil, fmt.Errorf("librarything settings: invalid JSON shape")
	}
	s.Username = strings.TrimSpace(s.Username)
	s.APIKey = strings.TrimSpace(s.APIKey)
	return &s, nil
}

// Test probes librarything.ck.getauthor with a known author key. A
// successful parse is a sufficient smoke test that the configured API
// key is accepted by LibraryThing.
//
// Error messages NEVER include the API key; they reference the HTTP
// status / method only.
func (c *Connector) Test(ctx context.Context, cfg connector.Config) error {
	settings, err := parseSettings(cfg.Settings)
	if err != nil {
		return err
	}
	if settings.APIKey == "" {
		return errors.New("librarything: Test requires settings.apiKey (the one-shot TSV upload path does not need credentials, but Test calls the LibraryThing REST API)")
	}
	if c.factory == nil {
		return errors.New("librarything: Test: no API client configured on this connector instance")
	}
	client := c.factory(settings)
	if client == nil {
		return errors.New("librarything: Test: API client factory returned nil")
	}
	// Iterate the canonical probe keys in order; any single success is a
	// sufficient smoke test. Only if every probe fails do we surface the
	// last error, which preserves the underlying typed error
	// (ErrUnauthorized, ErrRateLimited, network failures sanitised by the
	// client) for callers that run errors.Is on it.
	var lastErr error
	for _, key := range probeAuthorKeys {
		if _, err := client.GetAuthor(ctx, key); err == nil {
			return nil
		} else {
			lastErr = fmt.Errorf("librarything: probe %s: %w", key, err)
		}
	}
	return lastErr
}

// ImportOnce reads a LibraryThing TSV from payload and dispatches to the
// import service. The resulting ImportHistory row's count is projected
// into SyncReport.Added; Errors carries any per-row failures surfaced by
// the import service.
func (c *Connector) ImportOnce(ctx context.Context, cfg connector.Config, payload io.Reader) (*connector.SyncReport, error) {
	if c.svc == nil {
		return nil, fmt.Errorf("librarything: ImportOnce: import service not configured")
	}
	if payload == nil {
		return nil, fmt.Errorf("librarything: ImportOnce: payload must not be nil")
	}
	filename := fmt.Sprintf("librarything-%s.tsv", cfg.Label)
	start := time.Now()
	res, err := c.svc.ImportLibraryThingTSVDetailedToLibrary(ctx, configLibraryID(cfg), filename, payload)
	duration := time.Since(start)
	if err != nil {
		return nil, fmt.Errorf("librarything: importing TSV: %w", err)
	}
	return projectResult(res, duration), nil
}

// Sync fetches the user's RSS feed and ingests each item through the
// shared ImportService path. Requires both apiKey and username in
// cfg.Settings (apiKey is not attached to the RSS fetch itself, but its
// presence is treated as a proxy for "the operator has set up a real
// LibraryThing integration" — an RSS-only configuration would bypass the
// Test button and silently misbehave if the username were wrong).
func (c *Connector) Sync(ctx context.Context, cfg connector.Config) (*connector.SyncReport, error) {
	if c.factory == nil {
		return nil, fmt.Errorf("librarything: Sync: %w: no API client configured", connector.ErrUnsupported)
	}
	if c.svc == nil {
		return nil, fmt.Errorf("librarything: Sync: import service not configured")
	}
	settings, err := parseSettings(cfg.Settings)
	if err != nil {
		return nil, err
	}
	if settings.APIKey == "" {
		return nil, errors.New("librarything: Sync requires settings.apiKey")
	}
	if settings.Username == "" {
		return nil, errors.New("librarything: Sync requires settings.username")
	}

	client := c.factory(settings)
	if client == nil {
		return nil, errors.New("librarything: Sync: API client factory returned nil")
	}
	start := time.Now()
	items, err := client.FetchUserRSS(ctx, settings.Username)
	if err != nil {
		// Preserve ErrRateLimited through the wrap so the scheduler (which
		// runs errors.Is on Sync's return) can push the next tick out. The
		// username is safe to include (public feed identifier); the apiKey
		// is NEVER part of the RSS URL or headers.
		wrapped := fmt.Errorf("librarything: fetching RSS for %q: %w", settings.Username, err)
		if errors.Is(err, ltapi.ErrRateLimited) {
			retry := defaultRateLimitedBackoff
			return &connector.SyncReport{
				Duration:   time.Since(start),
				RetryAfter: &retry,
			}, wrapped
		}
		return nil, wrapped
	}
	res, err := c.svc.ImportLibraryThingRSSItemsToLibrary(ctx, configLibraryID(cfg), items)
	duration := time.Since(start)
	if err != nil {
		return projectResult(res, duration), fmt.Errorf("librarything: ingesting RSS items: %w", err)
	}
	return projectResult(res, duration), nil
}

func configLibraryID(cfg connector.Config) int64 {
	if cfg.LibraryID == 0 {
		return models.DefaultLibraryID
	}
	return cfg.LibraryID
}

// defaultRateLimitedBackoff is the RetryAfter value surfaced on SyncReport
// when the upstream returns 429/503 and no Retry-After header was parsed.
// Five minutes is well inside LibraryThing's documented "polite client"
// cadence and comfortably longer than typical transient rate-limit windows.
const defaultRateLimitedBackoff = 5 * time.Minute

// projectResult converts a LibraryThingImportResult + wall-clock duration
// into the generic connector.SyncReport shape. Shared between ImportOnce
// and Sync so both paths surface counts identically.
func projectResult(res *services.LibraryThingImportResult, duration time.Duration) *connector.SyncReport {
	report := &connector.SyncReport{Duration: duration}
	if res == nil {
		return report
	}
	if res.History != nil {
		report.Added = res.History.RecordCount
		if res.History.Errors != "" {
			report.Errors = []string{res.History.Errors}
		}
	}
	report.Skipped = res.Skipped
	return report
}
