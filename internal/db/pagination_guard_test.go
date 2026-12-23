package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestDBPaginationQueriesAvoidWindowTotalCount(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	dbDir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(dbDir)
	if err != nil {
		t.Fatalf("ReadDir(%q) returned unexpected error: %v", dbDir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		fullPath := filepath.Join(dbDir, name)
		content, err := os.ReadFile(fullPath)
		if err != nil {
			t.Fatalf("ReadFile(%q) returned unexpected error: %v", fullPath, err)
		}
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, fullPath, content, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned unexpected error: %v", fullPath, err)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}

			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("Unquote() failed for %s literal %q: %v", name, lit.Value, err)
			}

			upper := strings.ToUpper(value)
			if strings.Contains(upper, "COUNT(*) OVER()") {
				t.Fatalf("%s contains COUNT(*) OVER(); use a dedicated SELECT COUNT(*) query for paginated totals to keep total metadata correct when OFFSET returns zero rows", name)
			}
			if strings.Contains(upper, "SELECT COUNT(*)") && (strings.Contains(upper, " ORDER BY ") || strings.Contains(upper, " LIMIT ") || strings.Contains(upper, " OFFSET ")) {
				t.Fatalf("%s has SELECT COUNT(*) query literal with ORDER BY/LIMIT/OFFSET; count queries for pagination must not include paging clauses", name)
			}
			return true
		})
	}
}

func TestLLMPaginationGuidanceAvoidsWindowTotalCount(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	paths := []string{
		filepath.Join(repoRoot, ".llm", "context.md"),
		filepath.Join(repoRoot, ".llm", "skills", "library-data-model", "SKILL.md"),
		filepath.Join(repoRoot, ".llm", "skills", "go-sqlite-operations", "SKILL.md"),
	}

	var violations []string
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q) returned unexpected error: %v", path, err)
		}
		for lineNumber, line := range strings.Split(string(content), "\n") {
			if !strings.Contains(strings.ToUpper(line), "COUNT(*) OVER()") {
				continue
			}
			if strings.Contains(strings.ToLower(line), "avoid") ||
				strings.Contains(strings.ToLower(line), "wrong") ||
				strings.Contains(strings.ToLower(line), "must not") ||
				strings.Contains(strings.ToLower(line), "forbidden") {
				continue
			}
			violations = append(violations, filepath.ToSlash(path)+":"+strconv.Itoa(lineNumber+1))
		}
	}
	if len(violations) > 0 {
		t.Fatalf(
			"LLM pagination guidance recommends COUNT(*) OVER() for totals:\n%s\n\nFix: document a separate SELECT COUNT(*) query for paginated totals so docs match repository contracts.",
			strings.Join(violations, "\n"),
		)
	}
}
