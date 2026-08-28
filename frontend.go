// Package litledger provides embedded frontend assets for the lit-ledger server.
package litledger

import "embed"

// FrontendDist contains the built frontend assets from web/dist/.
// The embed directive is in this root-level file because Go's embed
// does not allow parent directory references (../).
//
// A tracked, empty web/dist/.gitkeep is what makes this directive compile on a
// fresh clone: `go:embed` fails with "contains no embeddable files" on a
// directory whose entries all start with `.` or `_`, so the `all:` prefix is
// required to pick the keepfile up. The build output itself is NOT tracked —
// run `make build-frontend` (or `make build`) to populate web/dist before
// running the server, or the embedded filesystem holds only the keepfile.
//
//go:embed all:web/dist
var FrontendDist embed.FS
