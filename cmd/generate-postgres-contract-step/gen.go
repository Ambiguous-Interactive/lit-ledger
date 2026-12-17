package main

import (
	"fmt"
	"strings"
)

// runBodyTemplate is the protected step's run-block body verbatim, with
// %s splicing in the assembled `repository_contracts` regex. Everything
// except the regex is byte-identical to the committed ci.yml step. The
// trailing `go test` form (continuation lines, two-space hang indent)
// must stay exactly as CI runs it.
//
// IMPORTANT: this is the body at column 0 (no YAML block indent). The
// locator re-applies the original block's indentation when it writes
// back into ci.yml, and -check compares the de-indented on-disk body to
// this string.
const runBodyTemplate = `host_port="${{ job.services.postgres.ports['5432'] }}"
export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
repository_contracts='^(%s)$'
go test -tags fts5 ./internal/db \
  -run "$repository_contracts" \
  -count=1
`

// generateRunBody returns the canonical run-block body (de-indented,
// trailing newline) for the supplied ordered test names.
func generateRunBody(names []string) string {
	regex := strings.Join(names, "|")
	return fmt.Sprintf(runBodyTemplate, regex)
}

// generateRunBodyFromDir discovers the contract test set under testDir
// and renders the canonical run-block body.
func generateRunBodyFromDir(testDir string) (string, error) {
	names, err := discoverContractTests(testDir)
	if err != nil {
		return "", err
	}
	return generateRunBody(names), nil
}
