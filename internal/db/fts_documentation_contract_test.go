package db

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLibraryDataModelFTSExampleIncludesSQLiteTieBreaker(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	path := filepath.Join(repoRoot, ".llm", "skills", "library-data-model-core-tables", "SKILL.md")

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) returned unexpected error: %v", path, err)
	}
	if !strings.Contains(string(content), "WHERE books_fts MATCH ? ORDER BY rank, b.id ASC") {
		t.Fatalf("%s FTS example must order by rank, b.id ASC to match BookRepository.Search deterministic SQLite paging", path)
	}
}
