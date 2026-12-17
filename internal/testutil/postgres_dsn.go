package testutil

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// PostgresDSNWithSearchPath returns dsn with an options parameter that pins
// search_path to schemaName, so a contract run stays inside its isolated
// schema. It refuses a dsn that already sets options or search_path, using
// the same case-insensitive guard the server applies to DATABASE_URL.
func PostgresDSNWithSearchPath(dsn, schemaName string) (string, error) {
	trimmed := strings.TrimSpace(dsn)
	overrides, err := dialect.PostgresDSNOverridesSearchPath(trimmed)
	if err != nil {
		return "", fmt.Errorf("the Postgres test DSN must be a valid Postgres URL or keyword/value string: %w", err)
	}
	if overrides {
		return "", errors.New("the Postgres test DSN must not set options or search_path; the test adds an isolated search_path itself")
	}
	if !dialect.IsPostgresURL(trimmed) {
		return fmt.Sprintf("%s options='-c search_path=%s'", trimmed, schemaName), nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("the Postgres test DSN must be a valid Postgres URL: %w", err)
	}
	// libpq treats '+' as a literal. Encode only the added option so
	// existing parameters retain their caller-supplied encoding.
	parsed.RawQuery = strings.TrimRight(parsed.RawQuery, "&")
	if parsed.RawQuery != "" {
		parsed.RawQuery += "&"
	}
	parsed.RawQuery += "options=" + strings.ReplaceAll(url.QueryEscape("-c search_path="+schemaName), "+", "%20")
	return parsed.String(), nil
}
