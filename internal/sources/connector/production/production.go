// Package production wires the concrete SourceConnector implementations
// (Calibre, LibraryThing, …) into a single ordered list used by BOTH the
// production HTTP router (internal/api/router.go) AND the cross-connector
// contract test (internal/sources/connector/contract_test.go).
//
// Why a dedicated subpackage: the concrete connectors
// (internal/sources/calibre, internal/sources/librarything) import
// internal/sources/connector, so placing this helper in
// internal/sources/connector would create an import cycle. Putting it in
// a leaf subpackage that depends on the concrete implementations lets
// everyone -- router, contract test, future one-off utilities -- call a
// single constructor and keep a single source of truth for which
// connectors are wired into production.
//
// Adding a new Connector: plumb its dependency into ProductionDeps, then
// append its constructor to the slice returned by Connectors(). Both the
// router and the contract test will pick it up automatically on the next
// compile.
package production

import (
	sourcescalibre "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	sourceslt "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything"
)

// Deps bundles the adapters each production connector needs. Tests pass
// stub implementations; the router passes concrete services. Keeping this
// a struct (vs positional args) means adding a new connector only touches
// callers that need its dependency.
type Deps struct {
	// CalibreSync implements Calibre library sync / lookup.
	CalibreSync sourcescalibre.CalibreSyncAdapter
	// CalibrePathValidator confines caller-supplied Calibre library_path
	// values to the configured filesystem allowlist. May be nil in test
	// configurations that do not exercise the Test operation.
	CalibrePathValidator sourcescalibre.PathValidator
	// LibraryThingImport implements the one-shot TSV import used by the
	// LibraryThing connector and the RSS-based Sync path.
	LibraryThingImport sourceslt.LibraryThingImportAdapter
	// LibraryThingAPIClient, when non-nil, enables the LibraryThing
	// connector's Test probe (librarything.ck.getauthor) and its RSS-
	// based Sync. The factory receives the per-source-config apiKey and
	// returns an APIClient bound to that credential. Contract tests
	// leave this nil so the connector falls back to "no API client
	// configured" guard rails without performing any network I/O.
	LibraryThingAPIClient sourceslt.APIClientFactory
}

// Connectors returns the ordered list of SourceConnectors wired into
// production. Both the router and the contract test consume this list so
// drift between "what runs in prod" and "what the contract asserts" is
// caught at compile time (missing dependency) or test time (connector
// fails the shared invariants).
func Connectors(deps Deps) []connector.Connector {
	var calibreConn *sourcescalibre.Connector
	if deps.CalibrePathValidator != nil {
		calibreConn = sourcescalibre.NewWithValidator(deps.CalibreSync, deps.CalibrePathValidator)
	} else {
		calibreConn = sourcescalibre.New(deps.CalibreSync)
	}
	ltConn := sourceslt.New(deps.LibraryThingImport)
	if deps.LibraryThingAPIClient != nil {
		ltConn = ltConn.WithAPIClient(deps.LibraryThingAPIClient)
	}
	return []connector.Connector{
		calibreConn,
		ltConn,
	}
}
