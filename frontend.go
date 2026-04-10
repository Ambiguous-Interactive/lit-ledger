// Package litledger provides embedded frontend assets for the lit-ledger server.
package litledger

import "embed"

// FrontendDist contains the built frontend assets from web/dist/.
// The embed directive is in this root-level file because Go's embed
// does not allow parent directory references (../).
//
// A placeholder web/dist/index.html is committed so that `go build` works on
// a fresh clone. Run `make build-frontend` (or `make build`) to replace it
// with the real built frontend before running the server.
//
//go:embed web/dist
var FrontendDist embed.FS
