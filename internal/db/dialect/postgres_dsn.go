package dialect

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// IsPostgresURL reports whether dsn uses the postgres:// or postgresql://
// URL form rather than the libpq keyword/value form.
func IsPostgresURL(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	return strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://")
}

// PostgresDSNOverridesSearchPath reports whether dsn, a Postgres URL or libpq
// keyword/value connection string, sets the options or search_path
// parameter. Keys are trimmed and matched case-insensitively because
// Postgres GUC names are case-insensitive and pgx forwards unrecognized keys
// as startup RuntimeParams. Only the caller-supplied text is inspected:
// pgx's own parser would also merge PG* environment and service-file values.
//
// Errors describe the syntax problem without echoing dsn, which may carry a
// password.
func PostgresDSNOverridesSearchPath(dsn string) (bool, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return false, errors.New("empty Postgres connection string")
	}
	if IsPostgresURL(trimmed) {
		return postgresURLOverridesSearchPath(trimmed)
	}
	return postgresKeywordValueOverridesSearchPath(trimmed)
}

func postgresURLOverridesSearchPath(dsn string) (bool, error) {
	parsed, err := url.Parse(dsn)
	if err != nil {
		// *url.Error repeats the whole URL, password included.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return false, fmt.Errorf("invalid Postgres URL: %w", err)
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false, fmt.Errorf("invalid Postgres URL query string: %w", err)
	}
	for key := range query {
		if isSearchPathControlKey(key) {
			return true, nil
		}
	}
	return false, nil
}

func postgresKeywordValueOverridesSearchPath(dsn string) (bool, error) {
	for len(dsn) > 0 {
		dsn = strings.TrimLeft(dsn, keywordValueSpaces)
		if dsn == "" {
			return false, nil
		}

		eq := strings.IndexByte(dsn, '=')
		if eq < 0 {
			return false, errors.New("invalid Postgres keyword/value connection string: missing '='")
		}
		key := strings.Trim(dsn[:eq], keywordValueSpaces)
		if key == "" {
			return false, errors.New("invalid Postgres keyword/value connection string: empty key")
		}
		// A spaced key such as "x options" would otherwise slip past the
		// exact-key comparison below.
		if strings.ContainsAny(key, keywordValueSpaces) {
			return false, errors.New("invalid Postgres keyword/value connection string: key contains whitespace")
		}
		if isSearchPathControlKey(key) {
			return true, nil
		}

		remainder := strings.TrimLeft(dsn[eq+1:], keywordValueSpaces)
		if remainder == "" {
			return false, errors.New("invalid Postgres keyword/value connection string: empty trailing value")
		}
		var err error
		if remainder[0] == '\'' {
			dsn, err = consumeQuotedKeywordValue(remainder)
		} else {
			dsn, err = consumeUnquotedKeywordValue(remainder)
		}
		if err != nil {
			return false, err
		}
	}
	return false, nil
}

const keywordValueSpaces = " \t\n\r\v\f"

func isSearchPathControlKey(key string) bool {
	trimmed := strings.TrimSpace(key)
	return strings.EqualFold(trimmed, "options") || strings.EqualFold(trimmed, "search_path")
}

func consumeQuotedKeywordValue(value string) (string, error) {
	for i := 1; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == '\'' {
			return value[i+1:], nil
		}
	}
	return "", errors.New("invalid Postgres keyword/value connection string: unterminated quoted value")
}

func consumeUnquotedKeywordValue(value string) (string, error) {
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			if i == len(value) {
				return "", errors.New("invalid Postgres keyword/value connection string: trailing backslash")
			}
			continue
		}
		if strings.IndexByte(keywordValueSpaces, value[i]) >= 0 {
			return value[i+1:], nil
		}
	}
	return "", nil
}
