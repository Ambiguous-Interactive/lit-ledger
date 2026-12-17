package db

import (
	"strconv"
	"strings"
	"testing"
)

func TestPostgresTriggerFunctionsEndWithExplicitReturn(t *testing.T) {
	t.Parallel()

	const dir = "migrations/postgres"
	names, err := migrationNames(migrationFS, dir)
	if err != nil {
		t.Fatalf("migrationNames(%q) returned error: %v", dir, err)
	}
	if len(names) == 0 {
		t.Fatalf("migrationNames(%q) returned no migrations; the guard would scan nothing", dir)
	}

	var violations []string
	for _, name := range names {
		content, err := migrationFS.ReadFile(dir + "/" + name)
		if err != nil {
			t.Fatalf("reading migration %q: %v", dir+"/"+name, err)
		}
		violations = append(violations, postgresTriggerFunctionReturnViolations(dir+"/"+name, string(content))...)
	}

	if len(violations) > 0 {
		t.Fatalf(
			"Postgres trigger function return violations:\n%s\n\nFix: end every RETURNS trigger LANGUAGE plpgsql function's outer BEGIN block with RETURN NEW, RETURN OLD, or RETURN NULL. Rejection triggers that always raise must still include an explicit RETURN NULL after the RAISE so the trigger contract is visible and statically checked.",
			strings.Join(violations, "\n"),
		)
	}
}

func TestPostgresTriggerFunctionReturnScannerSelfCheck(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{
			name: "tail return new",
			sql: `CREATE OR REPLACE FUNCTION touch_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	RETURN NEW;
END;
$$;`,
			want: false,
		},
		{
			name: "tail return null after raise",
			sql: `CREATE OR REPLACE FUNCTION reject_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	RAISE EXCEPTION 'books is append-only';
	RETURN NULL;
END;
$$;`,
			want: false,
		},
		{
			name: "missing return",
			sql: `CREATE OR REPLACE FUNCTION reject_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	RAISE EXCEPTION 'books is append-only';
END;
$$;`,
			want: true,
		},
		{
			name: "comments and strings do not satisfy return",
			sql: `CREATE OR REPLACE FUNCTION reject_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	RAISE EXCEPTION 'RETURN NEW';
	-- RETURN NEW;
END;
$$;`,
			want: true,
		},
		{
			name: "conditional-only return requires outer tail return",
			sql: `CREATE OR REPLACE FUNCTION touch_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	IF NEW.id IS NOT NULL THEN
		RETURN NEW;
	END IF;
END;
$$;`,
			want: true,
		},
		{
			name: "tail return must be exact trigger row or null",
			sql: `CREATE OR REPLACE FUNCTION touch_books()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	RETURN NEW.id;
END;
$$;`,
			want: true,
		},
		{
			name: "language after named dollar body",
			sql: `CREATE FUNCTION touch_books()
RETURNS trigger
AS $body$
BEGIN
	RETURN OLD;
END;
$body$ LANGUAGE plpgsql;`,
			want: false,
		},
		{
			name: "non trigger function ignored",
			sql: `CREATE FUNCTION normalize_book_title(raw TEXT)
RETURNS TEXT
LANGUAGE plpgsql
AS $$
BEGIN
	RETURN raw;
END;
$$;`,
			want: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := len(postgresTriggerFunctionReturnViolations("fixture.sql", tc.sql)) > 0
			if got != tc.want {
				t.Fatalf("postgresTriggerFunctionReturnViolations found violation = %v, want %v", got, tc.want)
			}
		})
	}
}

func postgresTriggerFunctionReturnViolations(path, sqlText string) []string {
	tokens := lexSQLTokens(sqlText)
	var violations []string
	for i := 0; i < len(tokens); i++ {
		name, nameLine, stmtEnd, ok := postgresCreateFunctionAt(tokens, i)
		if !ok || !postgresFunctionReturnsTrigger(tokens, i, stmtEnd) || !postgresFunctionLanguagePLpgSQL(tokens, i, stmtEnd) {
			continue
		}

		statement := sqlStatementAround(sqlText, tokens[i].start)
		body, ok := sqlFunctionBody(statement)
		_, hasTailReturn := plpgsqlOuterBlockTailTriggerReturn(body)
		if ok && hasTailReturn {
			continue
		}
		violations = append(violations, path+":"+strconv.Itoa(nameLine)+": trigger function "+name+" must end with RETURN NEW, RETURN OLD, or RETURN NULL")
	}
	return violations
}

func postgresCreateFunctionAt(tokens []sqlToken, createIndex int) (name string, line int, stmtEnd int, ok bool) {
	if !tokenKeyword(tokens, createIndex, "CREATE") {
		return "", 0, 0, false
	}
	j := createIndex + 1
	if tokenKeyword(tokens, j, "OR") && tokenKeyword(tokens, j+1, "REPLACE") {
		j += 2
	}
	if !tokenKeyword(tokens, j, "FUNCTION") {
		return "", 0, 0, false
	}
	nameIndex := j + 1
	if nameIndex >= len(tokens) || !tokenLooksLikeIdentifier(tokens[nameIndex]) {
		return "", 0, 0, false
	}
	return postgresFunctionName(tokens, nameIndex), tokens[nameIndex].line, sqlStatementEnd(tokens, createIndex), true
}

func postgresFunctionName(tokens []sqlToken, nameIndex int) string {
	parts := []string{tokens[nameIndex].text}
	for i := nameIndex + 1; i+1 < len(tokens) && tokens[i].text == "." && tokenLooksLikeIdentifier(tokens[i+1]); i += 2 {
		parts = append(parts, ".", tokens[i+1].text)
	}
	return strings.Join(parts, "")
}

func postgresFunctionReturnsTrigger(tokens []sqlToken, start, end int) bool {
	for i := start; i+1 < end; i++ {
		if tokenKeyword(tokens, i, "RETURNS") && tokenKeyword(tokens, i+1, "TRIGGER") {
			return true
		}
	}
	return false
}

func postgresFunctionLanguagePLpgSQL(tokens []sqlToken, start, end int) bool {
	for i := start; i+1 < end; i++ {
		if tokenKeyword(tokens, i, "LANGUAGE") && strings.EqualFold(tokens[i+1].text, "plpgsql") {
			return true
		}
	}
	return false
}

func sqlFunctionBody(statement string) (string, bool) {
	tokens := lexSQLTokens(statement)
	for i := 0; i < len(tokens); i++ {
		if tokenKeyword(tokens, i, "AS") {
			return sqlLiteralBodyAfter(statement, tokens[i].start+len(tokens[i].text))
		}
	}
	return "", false
}

func sqlLiteralBodyAfter(sqlText string, start int) (string, bool) {
	i := skipSQLSpaceAndComments(sqlText, start)
	if i >= len(sqlText) {
		return "", false
	}
	switch sqlText[i] {
	case '$':
		openEnd, ok := sqlDollarQuoteOpenEnd(sqlText, i)
		if !ok {
			return "", false
		}
		tag := sqlText[i:openEnd]
		closeRel := strings.Index(sqlText[openEnd:], tag)
		if closeRel < 0 {
			return "", false
		}
		return sqlText[openEnd : openEnd+closeRel], true
	case '\'':
		body, _ := sqlSingleQuotedStringBody(sqlText, i)
		return body, true
	default:
		return "", false
	}
}

func skipSQLSpaceAndComments(sqlText string, start int) int {
	i := start
	for i < len(sqlText) {
		switch {
		case sqlText[i] == '\n' || isSQLSpace(sqlText[i]):
			i++
		case strings.HasPrefix(sqlText[i:], "--"):
			i += 2
			for i < len(sqlText) && sqlText[i] != '\n' {
				i++
			}
		case strings.HasPrefix(sqlText[i:], "/*"):
			i += 2
			for i < len(sqlText) && !strings.HasPrefix(sqlText[i:], "*/") {
				i++
			}
			if i < len(sqlText) {
				i += 2
			}
		default:
			return i
		}
	}
	return i
}

func plpgsqlOuterBlockTailTriggerReturn(body string) (string, bool) {
	tokens := lexSQLTokens(body)
	outerBegin := -1
	depth := 0
	for i := 0; i < len(tokens); i++ {
		switch {
		case tokenKeyword(tokens, i, "BEGIN"):
			if depth == 0 {
				outerBegin = i
			}
			depth++
		case tokenKeyword(tokens, i, "END"):
			if tokenKeyword(tokens, i+1, "IF") || tokenKeyword(tokens, i+1, "LOOP") || tokenKeyword(tokens, i+1, "CASE") {
				continue
			}
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 {
				return tailTriggerReturnBeforeEnd(tokens, outerBegin, i)
			}
		}
	}
	return "", false
}

func tailTriggerReturnBeforeEnd(tokens []sqlToken, beginIndex, endIndex int) (string, bool) {
	last := endIndex - 1
	for last > beginIndex && tokens[last].text == ";" {
		last--
	}
	if last <= beginIndex {
		return "", false
	}

	first := last
	for first > beginIndex && tokens[first].text != ";" {
		first--
	}
	first++
	if !tokenKeyword(tokens, first, "RETURN") || first+1 > last {
		return "", false
	}
	if first+1 != last {
		return "", false
	}
	for _, value := range []string{"NEW", "OLD", "NULL"} {
		if tokenKeyword(tokens, first+1, value) {
			return value, true
		}
	}
	return "", false
}
