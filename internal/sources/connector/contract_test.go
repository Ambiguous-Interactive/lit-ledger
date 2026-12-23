// Package connector_test exercises the cross-connector contract that every
// real (production-wired) Connector implementation must satisfy.
//
// This test is deliberately an external test package (package
// connector_test) so it can import the concrete calibre + librarything
// packages — something internal tests in `package connector` cannot do
// without creating an import cycle (the concrete packages import
// `connector`).
//
// The guardrail it encodes: every connector registered in the production
// wiring (cmd/server + internal/api/router.go) MUST satisfy the shared
// contract — non-empty SourceID present in internal/sources.Registry,
// parseable JSON settings schema, non-empty capabilities drawn from the
// known set, and ErrUnsupported returned for every capability the
// connector did NOT declare. Adding a new connector to router.go without
// adding it to the table below will make this test fail at wiring time
// (by falling behind) rather than in production.
package connector_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	connectorprod "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector/production"
	sourceslt "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
)

// stubCalibreSync satisfies sourcescalibre.CalibreSyncAdapter for the
// contract test. Every method is a no-op because the contract test only
// exercises capability + unsupported-dispatch paths, never an actual Sync.
type stubCalibreSync struct{}

func (stubCalibreSync) Sync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	return &models.CalibreSyncLog{}, nil
}

func (stubCalibreSync) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	return &models.CalibreLibrary{ID: id}, nil
}

// stubLTImport satisfies sourceslt.LibraryThingImportAdapter for the
// contract test. It never reads payload and returns a zero result so
// ImportOnce can be exercised without spinning up a real DB.
type stubLTImport struct{}

func (stubLTImport) ImportLibraryThingTSVDetailedToLibrary(
	ctx context.Context,
	libraryID int64,
	filename string,
	reader io.Reader,
) (*services.LibraryThingImportResult, error) {
	return &services.LibraryThingImportResult{}, nil
}

// ImportLibraryThingRSSItemsToLibrary satisfies the adapter surface required by the
// LibraryThing connector's Sync path. The contract test never exercises
// Sync with a real client (LibraryThingAPIClient is intentionally left
// nil in the production deps below), so this method is unreachable from
// the table-driven assertions; it exists only so the interface check
// compiles.
func (stubLTImport) ImportLibraryThingRSSItemsToLibrary(
	ctx context.Context,
	libraryID int64,
	items []ltapi.RSSItem,
) (*services.LibraryThingImportResult, error) {
	return &services.LibraryThingImportResult{}, nil
}

// productionConnectors delegates to the shared helper in
// internal/sources/connector/production so router.go and this test both
// pull from a single source of truth. Adding a new connector to the
// production list auto-enrolls it in this test's invariant checks.
func productionConnectors() []connector.Connector {
	return connectorprod.Connectors(connectorprod.Deps{
		CalibreSync:        stubCalibreSync{},
		LibraryThingImport: stubLTImport{},
		// CalibrePathValidator intentionally left nil: the contract test
		// never exercises Test() against a real filesystem. Leaving it
		// nil exercises the no-validator production constructor path.
	})
}

// stubLTAPIClient is a no-op APIClient that returns empty success for
// every method. It exists so the positive-direction contract test (every
// declared capability reaches real code) can exercise LibraryThing.Sync
// without any network I/O.
type stubLTAPIClient struct{}

func (stubLTAPIClient) GetAuthor(ctx context.Context, key string) (*ltapi.AuthorResponse, error) {
	return &ltapi.AuthorResponse{Raw: map[string]any{}}, nil
}

func (stubLTAPIClient) FetchUserRSS(ctx context.Context, username string) ([]ltapi.RSSItem, error) {
	return nil, nil
}

// productionConnectorsWithStubs returns the production connectors wired
// with minimal stubs so every declared capability has a code path that
// reaches the connector's real implementation (rather than short-
// circuiting on a nil dependency). This is the companion to
// productionConnectors(): that list covers the negative contract
// (undeclared caps return ErrUnsupported); this one covers the positive
// contract (declared caps do NOT return ErrUnsupported).
func productionConnectorsWithStubs() []connector.Connector {
	return connectorprod.Connectors(connectorprod.Deps{
		CalibreSync:        stubCalibreSync{},
		LibraryThingImport: stubLTImport{},
		LibraryThingAPIClient: func(settings *sourceslt.LibraryThingSettings) sourceslt.APIClient {
			return stubLTAPIClient{}
		},
	})
}

// knownCapabilities is the exhaustive set of connector capabilities the
// system understands. Any capability returned by a Connector that is not
// in this set is a bug — either the constant is missing from the
// Connector interface or the test table has drifted.
var knownCapabilities = map[connector.Capability]struct{}{
	connector.CapOneShotImport:    {},
	connector.CapContinuousSync:   {},
	connector.CapTestConnection:   {},
	connector.CapMultipleAccounts: {},
}

// TestConnectorContract iterates every production-wired connector and
// enforces the shared invariants. A connector that fails here is either
// misimplemented or has drifted from the registry — both are blocking.
func TestConnectorContract(t *testing.T) {
	t.Parallel()

	for _, c := range productionConnectors() {
		c := c
		t.Run(c.SourceID(), func(t *testing.T) {
			t.Parallel()

			// SourceID is non-empty and registered.
			id := c.SourceID()
			if id == "" {
				t.Fatalf("SourceID is empty")
			}
			if !sources.Valid(id) {
				t.Fatalf("SourceID %q is not in internal/sources.Registry", id)
			}

			// SettingsSchema parses as valid JSON.
			schema := c.SettingsSchema()
			if len(schema) == 0 {
				t.Fatalf("SettingsSchema returned empty bytes")
			}
			if !json.Valid(schema) {
				t.Fatalf("SettingsSchema is not valid JSON: %s", string(schema))
			}

			// Capabilities is non-empty and every entry is known.
			caps := c.Capabilities()
			if len(caps) == 0 {
				t.Fatalf("Capabilities returned empty slice")
			}
			declared := make(map[connector.Capability]struct{}, len(caps))
			for _, cap := range caps {
				if _, ok := knownCapabilities[cap]; !ok {
					t.Fatalf("Capabilities returned unknown capability %q", cap)
				}
				declared[cap] = struct{}{}
			}

			ctx := context.Background()
			cfg := connector.Config{
				ID:       1,
				SourceID: id,
				Label:    "contract-test",
				Settings: json.RawMessage(`{}`),
				Enabled:  true,
			}

			// For each undeclared capability, the corresponding method MUST
			// return ErrUnsupported (wrapped acceptable). We deliberately
			// tolerate other errors ALONGSIDE ErrUnsupported (e.g. wrapped
			// with extra context) via errors.Is.
			if _, undeclared := declared[connector.CapTestConnection]; !undeclared {
				if err := c.Test(ctx, cfg); err == nil {
					t.Errorf("Test without CapTestConnection: got nil error, want ErrUnsupported")
				} else if !errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("Test without CapTestConnection: err=%v, want ErrUnsupported", err)
				}
			}
			if _, undeclared := declared[connector.CapOneShotImport]; !undeclared {
				_, err := c.ImportOnce(ctx, cfg, bytes.NewReader(nil))
				if err == nil {
					t.Errorf("ImportOnce without CapOneShotImport: got nil error, want ErrUnsupported")
				} else if !errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("ImportOnce without CapOneShotImport: err=%v, want ErrUnsupported", err)
				}
			}
			if _, undeclared := declared[connector.CapContinuousSync]; !undeclared {
				_, err := c.Sync(ctx, cfg)
				if err == nil {
					t.Errorf("Sync without CapContinuousSync: got nil error, want ErrUnsupported")
				} else if !errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("Sync without CapContinuousSync: err=%v, want ErrUnsupported", err)
				}
			}
		})
	}
}

// TestConnectorContract_DeclaredCapabilitiesDoNotReturnErrUnsupported is
// the positive-direction companion to TestConnectorContract. For each
// declared capability, it wires a minimal stub (via
// productionConnectorsWithStubs) so the corresponding method reaches the
// real connector code path, then asserts the result is NOT
// errors.Is(err, connector.ErrUnsupported). A connector that declares
// CapX but has a nil factory / adapter guard that surfaces ErrUnsupported
// would vacuously pass the negative test while shipping broken; this test
// catches that class of bug.
//
// The assertions tolerate any OTHER error (a stub is allowed to return a
// domain error); the bar is specifically "don't return ErrUnsupported
// when you said you support this".
func TestConnectorContract_DeclaredCapabilitiesDoNotReturnErrUnsupported(t *testing.T) {
	t.Parallel()

	// Use connector-specific settings that satisfy the connectors' own
	// guards so the method reaches the stubbed dependency rather than
	// bouncing on a "missing setting" precondition. Each value is a
	// throwaway test fixture; none of it touches a real upstream.
	settingsFor := func(id string) json.RawMessage {
		switch id {
		case "librarything":
			return json.RawMessage(`{"apiKey":"stub-key","username":"stub-user"}`)
		case "calibre":
			// library_id=1 is satisfied by stubCalibreSync returning a
			// nonzero CalibreLibrary. For Test, the stub returns
			// LibraryPath="" which our Calibre connector rejects with a
			// sentinel error — not ErrUnsupported. That is the shape we
			// want: Test reached real code and returned a non-unsupported
			// domain error.
			return json.RawMessage(`{"library_id":1}`)
		default:
			return json.RawMessage(`{}`)
		}
	}

	for _, c := range productionConnectorsWithStubs() {
		c := c
		t.Run(c.SourceID(), func(t *testing.T) {
			t.Parallel()
			declared := map[connector.Capability]struct{}{}
			for _, cap := range c.Capabilities() {
				declared[cap] = struct{}{}
			}
			ctx := context.Background()
			cfg := connector.Config{
				ID:       1,
				SourceID: c.SourceID(),
				Label:    "contract-positive",
				Settings: settingsFor(c.SourceID()),
				Enabled:  true,
			}

			if _, ok := declared[connector.CapTestConnection]; ok {
				err := c.Test(ctx, cfg)
				if err != nil && errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("Test returned ErrUnsupported despite declaring CapTestConnection: %v", err)
				}
			}
			if _, ok := declared[connector.CapOneShotImport]; ok {
				_, err := c.ImportOnce(ctx, cfg, strings.NewReader(""))
				if err != nil && errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("ImportOnce returned ErrUnsupported despite declaring CapOneShotImport: %v", err)
				}
			}
			if _, ok := declared[connector.CapContinuousSync]; ok {
				_, err := c.Sync(ctx, cfg)
				if err != nil && errors.Is(err, connector.ErrUnsupported) {
					t.Errorf("Sync returned ErrUnsupported despite declaring CapContinuousSync: %v", err)
				}
			}
		})
	}
}

// TestConnectorContract_AllRegisteredInSharedRegistry proves that every
// connector exercised by the contract test can be Register()-ed in a
// connector.Registry without error. This catches the case where a
// connector's SourceID got renamed but the internal/sources registry did
// not, which Register validates via sources.Valid.
func TestConnectorContract_AllRegisteredInSharedRegistry(t *testing.T) {
	t.Parallel()
	r := connector.NewRegistry()
	for _, c := range productionConnectors() {
		if err := r.Register(c); err != nil {
			t.Fatalf("Register(%q): %v", c.SourceID(), err)
		}
	}
	if got, want := r.Len(), len(productionConnectors()); got != want {
		t.Fatalf("Registry.Len=%d, want %d", got, want)
	}
}

// TestConnectorContract_MediaTypeOrDerived enforces the PR-3 invariant
// that every production connector either implements the optional
// MediaTyped interface (declaring a default media_type for its ingest
// shape) OR is listed on the documented derives-per-book exemption
// table. The derives path (ingest calls services.DeriveMediaType off
// the format set) is legitimate for connectors that mix media types;
// the exemption table makes that decision visible and auditable.
//
// See .llm/skills/media-type-coverage/SKILL.md for the full invariant.
func TestConnectorContract_MediaTypeOrDerived(t *testing.T) {
	t.Parallel()

	// derivesPerBook names connectors that legitimately return
	// MediaTypeUnknown from DefaultMediaType (or do not implement
	// MediaTyped) because their ingest path computes media_type per
	// book from the observed format set. A new connector that does
	// not implement MediaTyped MUST either land in this table with a
	// one-sentence justification OR start implementing MediaTyped.
	// NOTE: this map is intentionally empty today — both production
	// connectors (Calibre, LibraryThing) declare a default via the
	// MediaTyped interface, so the lookup below is currently dead code.
	// It exists as scaffolding for future mixed-media connectors (e.g.
	// a Hardcover / Goodreads connector whose shelf mixes digital and
	// physical editions) where declaring a single `DefaultMediaType`
	// would be misleading and per-book derivation via
	// `services.DeriveMediaType` is the correct shape. When such a
	// connector lands, add its SourceID here with a one-sentence
	// justification.
	derivesPerBook := map[string]string{}

	for _, c := range productionConnectors() {
		c := c
		t.Run(c.SourceID(), func(t *testing.T) {
			t.Parallel()

			if mt, ok := c.(connector.MediaTyped); ok {
				got := mt.DefaultMediaType()
				switch got {
				case "digital", "physical", "both", "unknown":
					// known value — invariant satisfied
				default:
					t.Fatalf("DefaultMediaType() returned %q; want one of digital/physical/both/unknown", got)
				}
				return
			}

			if reason, ok := derivesPerBook[c.SourceID()]; ok {
				t.Logf("connector %q derives media_type per book (documented): %s",
					c.SourceID(), reason)
				return
			}

			t.Errorf("connector %q does not implement connector.MediaTyped and is not in derivesPerBook; either implement the interface or document the exemption",
				c.SourceID())
		})
	}
}

// TestProductionConnectors_ContainsCalibreAndLibraryThing locks in the two
// canonical connectors so a future refactor cannot silently drop one (or
// introduce a typo'd SourceID). Expanding the list is fine; removing
// calibre or librarything requires deliberately updating this test.
func TestProductionConnectors_ContainsCalibreAndLibraryThing(t *testing.T) {
	t.Parallel()
	got := len(productionConnectors())
	if got < 2 {
		t.Fatalf("productionConnectors returned %d connectors; want >= 2 (calibre + librarything)", got)
	}
	seen := map[string]bool{}
	for _, c := range productionConnectors() {
		if seen[c.SourceID()] {
			t.Fatalf("duplicate SourceID %q in productionConnectors", c.SourceID())
		}
		seen[c.SourceID()] = true
	}
	// Lock in the two canonical connectors explicitly so a typo in SourceID
	// fails this test rather than silently "changing" the contract.
	for _, want := range []string{"calibre", "librarything"} {
		if !seen[want] {
			t.Errorf("productionConnectors missing %q (have: %v)", want, keys(seen))
		}
	}
}

// sourcesWithoutConnector enumerates sources intentionally surfaced in the
// registry for UI-only purposes (filters, badges, dashboard strips) that
// deliberately do NOT have a SourceConnector. "csv" and "json" are bulk
// import endpoints with their own HTTP surfaces (/api/import/*); "manual"
// is user-typed data; "ebook_sync" is handled by the separate sync watcher
// subsystem, not a generic connector. Any entry here is a documented
// exception — a new registry entry NOT on this list must have a matching
// connector or the symmetry test below will fail.
var sourcesWithoutConnector = map[string]string{
	"csv":        "bulk import endpoint (/api/import/csv)",
	"json":       "bulk import endpoint (/api/import/json)",
	"manual":     "user-typed data, no external system to connect to",
	"ebook_sync": "handled by the folder-watcher sync subsystem, not a connector",
}

// TestSourcesRegistry_EverySurfacedSourceHasConnector walks
// sources.All() and asserts every entry either has a matching connector in
// the production list OR appears in the documented
// sourcesWithoutConnector skip list. This is the reverse-direction
// guardrail to TestConnectorContract: that test ensures every connector
// maps to a registered source; this one ensures every registered source
// is either backed by a connector or intentionally exempt.
func TestSourcesRegistry_EverySurfacedSourceHasConnector(t *testing.T) {
	t.Parallel()

	haveConnector := map[string]bool{}
	for _, c := range productionConnectors() {
		haveConnector[c.SourceID()] = true
	}

	for _, src := range sources.All() {
		if haveConnector[src.ID] {
			continue
		}
		if reason, ok := sourcesWithoutConnector[src.ID]; ok {
			t.Logf("source %q has no connector (documented exception): %s", src.ID, reason)
			continue
		}
		t.Errorf("source %q (surfaced=%v) has no connector in productionConnectors and is not in sourcesWithoutConnector skip list -- either add a connector or document the exception",
			src.ID, src.Surfaced)
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
