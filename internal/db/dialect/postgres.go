package dialect

import (
	"strconv"
	"strings"
)

// postgresDialect describes the Postgres back-end via jackc/pgx/v5's
// database/sql wrapper. A fresh-install migration baseline exists, but
// repository SQL is still being refactored toward full Postgres runtime
// parity.
//
// Driver registration (the blank import of jackc/pgx/v5/stdlib) lives in
// internal/db/db.go to keep this package free of database/sql side effects
// and trivially testable.
type postgresDialect struct{}

// NewPostgres returns the Postgres dialect implementation. Calling
// NewPostgres does NOT register the dialect; callers that want
// registry-by-name access must additionally call Register.
func NewPostgres() Dialect {
	return postgresDialect{}
}

// Name returns the stable identifier NamePostgres ("postgres").
func (postgresDialect) Name() string { return NamePostgres }

// DriverName returns "pgx", matching the database/sql driver registered by
// jackc/pgx/v5/stdlib. The blank import lives in internal/db/db.go.
func (postgresDialect) DriverName() string { return "pgx" }

// Placeholder returns "$n". Postgres uses 1-based positional parameters
// of the form $1, $2, $N.
func (postgresDialect) Placeholder(n int) string {
	return "$" + strconv.Itoa(n)
}

// RewritePlaceholders rewrites a "?"-style query into Postgres's "$N"
// form. The walker tracks single-quoted strings (including Postgres
// E'...' backslash-escaped strings), dollar-quoted strings
// ($tag$...$tag$), double-quoted identifiers, line comments (-- ... \n),
// and block comments (/* ... */) so that "?" characters inside those
// regions are left alone. Standard SQL block comments do NOT nest;
// this implementation matches that rule and stops at the first "*/".
//
// Backtick-quoted and square-bracket-quoted identifiers are NOT
// recognized: input MUST be standard SQL.
func (postgresDialect) RewritePlaceholders(query string) string {
	if !strings.ContainsRune(query, '?') {
		return query
	}
	return rewritePlaceholders(query)
}

// QuoteIdentifier wraps ident in standard SQL double quotes with internal
// double quotes doubled ("").
func (postgresDialect) QuoteIdentifier(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// NowExpr returns an expression that produces the current time as the
// integer number of milliseconds since the Unix epoch, matching the shape
// used by the SQLite schema_migrations.applied_at default.
func (postgresDialect) NowExpr() string {
	return "(EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT"
}

// BooleanLiteral returns "TRUE" or "FALSE". Postgres has a real boolean
// type and rejects the integer literals used by SQLite.
func (postgresDialect) BooleanLiteral(v bool) string {
	if v {
		return "TRUE"
	}
	return "FALSE"
}

// SupportsSTRICT reports false. Postgres has its own column-type
// enforcement and does not understand the STRICT table modifier.
func (postgresDialect) SupportsSTRICT() bool { return false }

// SupportsFTS5 reports false. Postgres provides full-text search through
// tsvector / tsquery rather than the SQLite FTS5 extension; future search
// code must select the right path.
func (postgresDialect) SupportsFTS5() bool { return false }

// OnConflictDoNothing returns "ON CONFLICT<target> DO NOTHING". target is
// appended verbatim so callers control whitespace and shape; Postgres
// requires either a conflict target (column list or ON CONSTRAINT name)
// or, for tables with a single unique constraint, the empty target.
func (postgresDialect) OnConflictDoNothing(conflictTarget string) string {
	return "ON CONFLICT" + conflictTarget + " DO NOTHING"
}

// OnConflictDoUpdate returns "ON CONFLICT<target> DO UPDATE SET <clause>".
// target and clause are appended verbatim so callers control whitespace,
// assignment shape, and optional WHERE/RETURNING tails.
func (postgresDialect) OnConflictDoUpdate(conflictTarget, updateClause string) string {
	return "ON CONFLICT" + conflictTarget + " DO UPDATE SET " + updateClause
}

// rewritePlaceholders is the inner state machine for Postgres placeholder
// rewriting. It is its own function (rather than a method) for readability;
// no other production caller invokes it directly.
//
// State transitions:
//
//   - default: scan forward; `?` becomes the next $N; `'` enters single-
//     quoted string state (with E-string detection on the preceding
//     token); `$` may open a dollar-quoted string; `"` enters identifier
//     state; `--` enters line comment; `/*` enters block comment.
//   - single-quoted string: two adjacent single-quote bytes are an
//     escaped quote (stay in state); a lone `'` exits. Inside an
//     E-string a `\` escapes the next byte (in particular `\'` does NOT
//     close the string), so the scanner consumes both the backslash and
//     the byte that follows. The two-adjacent-quote doubling rule still
//     applies inside an E-string per the Postgres grammar.
//   - dollar-quoted string: opened by `$<tag>$` where tag is empty or
//     matches [A-Za-z_][A-Za-z0-9_]*. The block ends at the literal
//     `$<tag>$` sequence (same tag). No escaping inside. A mismatched
//     closing tag is consumed as content and the block continues; if no
//     matching closer is found before end of input, the rest of the
//     query is treated as inside the string.
//   - double-quoted identifier: doubled `""` is escaped; a lone `"` exits.
//   - line comment: any character is consumed until a newline.
//   - block comment: consume until `*/`. Standard SQL block comments do
//     NOT nest, so the first `*/` exits.
func rewritePlaceholders(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)

	const (
		stateDefault = iota
		stateSingleQuote
		stateDoubleQuote
		stateLineComment
		stateBlockComment
		stateDollarQuote
	)

	state := stateDefault
	idx := 1
	// isEString is meaningful only while state == stateSingleQuote.
	isEString := false
	// dollarTag holds the tag (without surrounding `$`) of the currently
	// open dollar-quoted block, meaningful only while state ==
	// stateDollarQuote.
	dollarTag := ""

	for i := 0; i < len(query); i++ {
		c := query[i]
		switch state {
		case stateDefault:
			switch c {
			case '?':
				b.WriteByte('$')
				b.WriteString(strconv.Itoa(idx))
				idx++
				continue
			case '\'':
				state = stateSingleQuote
				isEString = isEStringPrefix(query, i)
			case '"':
				state = stateDoubleQuote
			case '$':
				if tag, end, ok := dollarTagAt(query, i); ok {
					b.WriteString(query[i : end+1])
					i = end
					state = stateDollarQuote
					dollarTag = tag
					continue
				}
			case '-':
				if i+1 < len(query) && query[i+1] == '-' {
					state = stateLineComment
					b.WriteByte(c)
					b.WriteByte(query[i+1])
					i++
					continue
				}
			case '/':
				if i+1 < len(query) && query[i+1] == '*' {
					state = stateBlockComment
					b.WriteByte(c)
					b.WriteByte(query[i+1])
					i++
					continue
				}
			}
		case stateSingleQuote:
			if isEString && c == '\\' && i+1 < len(query) {
				// Backslash escapes the next byte inside an E-string. Emit
				// both and stay in string state.
				b.WriteByte(c)
				b.WriteByte(query[i+1])
				i++
				continue
			}
			if c == '\'' {
				if i+1 < len(query) && query[i+1] == '\'' {
					// Escaped quote via doubling -- emit both and stay in
					// string. Applies inside both standard and E-strings
					// per the Postgres grammar.
					b.WriteByte(c)
					b.WriteByte(query[i+1])
					i++
					continue
				}
				state = stateDefault
				isEString = false
			}
		case stateDoubleQuote:
			if c == '"' {
				if i+1 < len(query) && query[i+1] == '"' {
					b.WriteByte(c)
					b.WriteByte(query[i+1])
					i++
					continue
				}
				state = stateDefault
			}
		case stateDollarQuote:
			if c == '$' {
				if tag, end, ok := dollarTagAt(query, i); ok && tag == dollarTag {
					b.WriteString(query[i : end+1])
					i = end
					state = stateDefault
					dollarTag = ""
					continue
				}
			}
		case stateLineComment:
			if c == '\n' {
				state = stateDefault
			}
		case stateBlockComment:
			if c == '*' && i+1 < len(query) && query[i+1] == '/' {
				b.WriteByte(c)
				b.WriteByte(query[i+1])
				i++
				state = stateDefault
				continue
			}
		}
		b.WriteByte(c)
	}

	return b.String()
}

// isEStringPrefix reports whether the single quote at query[i] opens a
// Postgres E-string. The rule: the byte immediately preceding the quote
// must be an ASCII `E` or `e`, AND that `E`/`e` must be at the start of
// an identifier token (i.e. preceded by start of input, whitespace, or a
// non-identifier byte). This rejects `ABCe'...'` (where `e` is part of the
// identifier `ABCe`) while accepting `... E'...'`, `(E'...'`, and `e'...'` at
// the start of input.
func isEStringPrefix(query string, i int) bool {
	if i == 0 {
		return false
	}
	prev := query[i-1]
	if prev != 'E' && prev != 'e' {
		return false
	}
	if i-1 == 0 {
		return true
	}
	pp := query[i-2]
	return !isIdentByte(pp)
}

// isIdentByte reports whether b is part of an ASCII SQL identifier
// (letter, digit, or underscore). Postgres allows Unicode identifiers,
// but the E-string prefix rule we care about only needs ASCII: the
// keyword `E` and the identifier-continuation set overlap on ASCII
// alphanumerics + underscore, which is what we test against.
func isIdentByte(b byte) bool {
	switch {
	case b >= 'A' && b <= 'Z':
		return true
	case b >= 'a' && b <= 'z':
		return true
	case b >= '0' && b <= '9':
		return true
	case b == '_':
		return true
	default:
		return false
	}
}

// dollarTagAt looks at query starting at position i (where query[i] ==
// '$') and reports whether it begins a Postgres dollar-quote tag of the
// form `$<tag>$`. The tag is either empty (the canonical `$$`) or a
// PostgreSQL identifier `[A-Za-z_][A-Za-z0-9_]*`. On success it returns
// the tag (without the surrounding `$`), the index of the closing `$`,
// and true.
func dollarTagAt(query string, i int) (tag string, end int, ok bool) {
	if i >= len(query) || query[i] != '$' {
		return "", 0, false
	}
	j := i + 1
	// Empty tag: $$
	if j < len(query) && query[j] == '$' {
		return "", j, true
	}
	// Identifier tag: [A-Za-z_][A-Za-z0-9_]*$
	if j >= len(query) {
		return "", 0, false
	}
	first := query[j]
	if !((first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || first == '_') {
		return "", 0, false
	}
	k := j + 1
	for k < len(query) {
		c := query[k]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			k++
			continue
		}
		break
	}
	if k >= len(query) || query[k] != '$' {
		return "", 0, false
	}
	return query[j:k], k, true
}
