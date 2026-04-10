package calibre

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWriter_Add_Validation(t *testing.T) {
	t.Parallel()

	w := NewWriter("/nonexistent/library/path")

	t.Run("empty file path", func(t *testing.T) {
		t.Parallel()

		_, err := w.Add(context.Background(), "")
		if err == nil {
			t.Fatal("expected error for empty file path")
		}
	})

	t.Run("non-existent file", func(t *testing.T) {
		t.Parallel()

		_, err := w.Add(context.Background(), "/nonexistent/file.epub")
		if err == nil {
			t.Fatal("expected error for non-existent file")
		}
	})

	t.Run("file exists but library path invalid", func(t *testing.T) {
		t.Parallel()

		tmpFile := filepath.Join(t.TempDir(), "book.epub")
		if err := os.WriteFile(tmpFile, []byte("fake epub"), 0644); err != nil {
			t.Fatalf("creating temp file: %v", err)
		}

		_, err := w.Add(context.Background(), tmpFile)
		if err == nil {
			t.Fatal("expected error for invalid library path")
		}
	})

	t.Run("file is a directory", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		_, err := w.Add(context.Background(), dir)
		if err == nil {
			t.Fatal("expected error when file path is a directory")
		}
	})
}

func TestWriter_SetMetadata_Validation(t *testing.T) {
	t.Parallel()

	w := NewWriter("/nonexistent/library/path")

	t.Run("non-positive bookID zero", func(t *testing.T) {
		t.Parallel()

		err := w.SetMetadata(context.Background(), 0, "title", "New Title")
		if err == nil {
			t.Fatal("expected error for zero bookID")
		}
	})

	t.Run("non-positive bookID negative", func(t *testing.T) {
		t.Parallel()

		err := w.SetMetadata(context.Background(), -1, "title", "New Title")
		if err == nil {
			t.Fatal("expected error for negative bookID")
		}
	})

	t.Run("empty field", func(t *testing.T) {
		t.Parallel()

		err := w.SetMetadata(context.Background(), 1, "", "value")
		if err == nil {
			t.Fatal("expected error for empty field")
		}
	})

	t.Run("invalid field name", func(t *testing.T) {
		t.Parallel()

		err := w.SetMetadata(context.Background(), 1, "not_a_real_field", "value")
		if err == nil {
			t.Fatal("expected error for invalid field name")
		}
	})

	t.Run("valid field but invalid library", func(t *testing.T) {
		t.Parallel()

		err := w.SetMetadata(context.Background(), 1, "title", "New Title")
		if err == nil {
			t.Fatal("expected error for invalid library path")
		}
	})

	t.Run("all valid fields accepted past field validation", func(t *testing.T) {
		t.Parallel()

		// Use a writer with a real directory so validateLibrary passes,
		// but calibredb is missing so it will fail at exec.
		dir := t.TempDir()
		dirWriter := NewWriter(dir)
		dirWriter.SetBinaryPath("/nonexistent/calibredb-binary")

		for _, field := range []string{
			"title", "authors", "tags", "series", "series_index",
			"publisher", "rating", "comments", "isbn", "languages",
			"pubdate", "identifiers",
		} {
			err := dirWriter.SetMetadata(context.Background(), 1, field, "test")
			if err == nil {
				// This would mean calibredb was found and ran successfully, which
				// is unexpected with a fake binary. But if validation passed that
				// is the point of this test - the field name was accepted.
				continue
			}
			// The error should NOT be about the field name being invalid.
			if contains(err.Error(), "unknown field") {
				t.Errorf("field %q was rejected as unknown, but it should be valid", field)
			}
		}
	})
}

func TestWriter_AddFormat_Validation(t *testing.T) {
	t.Parallel()

	w := NewWriter("/nonexistent/library/path")

	t.Run("non-positive bookID zero", func(t *testing.T) {
		t.Parallel()

		err := w.AddFormat(context.Background(), 0, "/some/file.epub")
		if err == nil {
			t.Fatal("expected error for zero bookID")
		}
	})

	t.Run("non-positive bookID negative", func(t *testing.T) {
		t.Parallel()

		err := w.AddFormat(context.Background(), -5, "/some/file.epub")
		if err == nil {
			t.Fatal("expected error for negative bookID")
		}
	})

	t.Run("empty file path", func(t *testing.T) {
		t.Parallel()

		err := w.AddFormat(context.Background(), 1, "")
		if err == nil {
			t.Fatal("expected error for empty file path")
		}
	})

	t.Run("non-existent file", func(t *testing.T) {
		t.Parallel()

		err := w.AddFormat(context.Background(), 1, "/nonexistent/file.pdf")
		if err == nil {
			t.Fatal("expected error for non-existent file")
		}
	})

	t.Run("file exists but library path invalid", func(t *testing.T) {
		t.Parallel()

		tmpFile := filepath.Join(t.TempDir(), "book.pdf")
		if err := os.WriteFile(tmpFile, []byte("fake pdf"), 0644); err != nil {
			t.Fatalf("creating temp file: %v", err)
		}

		err := w.AddFormat(context.Background(), 1, tmpFile)
		if err == nil {
			t.Fatal("expected error for invalid library path")
		}
	})
}

func TestWriter_Remove_Validation(t *testing.T) {
	t.Parallel()

	w := NewWriter("/nonexistent/library/path")

	t.Run("no book IDs", func(t *testing.T) {
		t.Parallel()

		err := w.Remove(context.Background())
		if err == nil {
			t.Fatal("expected error for no book IDs")
		}
	})

	t.Run("non-positive book ID zero", func(t *testing.T) {
		t.Parallel()

		err := w.Remove(context.Background(), 0)
		if err == nil {
			t.Fatal("expected error for zero book ID")
		}
	})

	t.Run("non-positive book ID negative", func(t *testing.T) {
		t.Parallel()

		err := w.Remove(context.Background(), -1)
		if err == nil {
			t.Fatal("expected error for negative book ID")
		}
	})

	t.Run("mixed valid and invalid IDs", func(t *testing.T) {
		t.Parallel()

		err := w.Remove(context.Background(), 1, -2, 3)
		if err == nil {
			t.Fatal("expected error when any book ID is non-positive")
		}
	})

	t.Run("valid IDs but invalid library", func(t *testing.T) {
		t.Parallel()

		err := w.Remove(context.Background(), 1, 2, 3)
		if err == nil {
			t.Fatal("expected error for invalid library path")
		}
	})
}

func TestWriter_IsAvailable(t *testing.T) {
	t.Parallel()

	t.Run("non-existent binary", func(t *testing.T) {
		t.Parallel()

		w := NewWriter(t.TempDir())
		w.SetBinaryPath("/nonexistent/calibredb-binary-does-not-exist")

		available, err := w.IsAvailable(context.Background())
		if err == nil {
			t.Fatal("expected error for non-existent binary")
		}
		if available {
			t.Fatal("expected available to be false for non-existent binary")
		}
	})
}

func TestWriter_SetBinaryPath(t *testing.T) {
	t.Parallel()

	t.Run("set custom path", func(t *testing.T) {
		t.Parallel()

		w := NewWriter(t.TempDir())
		w.SetBinaryPath("/custom/calibredb")
		if w.binaryPath != "/custom/calibredb" {
			t.Errorf("binaryPath = %q, want %q", w.binaryPath, "/custom/calibredb")
		}
	})

	t.Run("empty resets to default", func(t *testing.T) {
		t.Parallel()

		w := NewWriter(t.TempDir())
		w.SetBinaryPath("/custom/calibredb")
		w.SetBinaryPath("")
		if w.binaryPath != "calibredb" {
			t.Errorf("binaryPath = %q, want %q", w.binaryPath, "calibredb")
		}
	})
}

func TestValidateFileExists(t *testing.T) {
	t.Parallel()

	t.Run("file exists", func(t *testing.T) {
		t.Parallel()

		tmpFile := filepath.Join(t.TempDir(), "test.txt")
		if err := os.WriteFile(tmpFile, []byte("content"), 0644); err != nil {
			t.Fatalf("creating temp file: %v", err)
		}

		if err := validateFileExists(tmpFile); err != nil {
			t.Fatalf("expected no error for existing file, got: %v", err)
		}
	})

	t.Run("file does not exist", func(t *testing.T) {
		t.Parallel()

		if err := validateFileExists("/nonexistent/file.txt"); err == nil {
			t.Fatal("expected error for non-existent file")
		}
	})

	t.Run("path is a directory", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := validateFileExists(dir); err == nil {
			t.Fatal("expected error when path is a directory")
		}
	})
}

func TestValidateLibrary(t *testing.T) {
	t.Parallel()

	t.Run("valid directory", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		w := NewWriter(dir)
		if err := w.validateLibrary(); err != nil {
			t.Fatalf("expected no error for valid directory, got: %v", err)
		}
	})

	t.Run("non-existent path", func(t *testing.T) {
		t.Parallel()

		w := NewWriter("/nonexistent/library/path")
		if err := w.validateLibrary(); err == nil {
			t.Fatal("expected error for non-existent path")
		}
	})

	t.Run("path is a file", func(t *testing.T) {
		t.Parallel()

		tmpFile := filepath.Join(t.TempDir(), "notadir.txt")
		if err := os.WriteFile(tmpFile, []byte("not a directory"), 0644); err != nil {
			t.Fatalf("creating temp file: %v", err)
		}

		w := NewWriter(tmpFile)
		if err := w.validateLibrary(); err == nil {
			t.Fatal("expected error when library path is a file")
		}
	})
}

// contains checks whether s contains substr. Avoids importing strings in the test.
func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
