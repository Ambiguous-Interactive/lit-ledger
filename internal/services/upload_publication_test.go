package services

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func TestVerifiedKOReaderDocumentRequiresExactCatalogBytes(t *testing.T) {
	t.Parallel()
	const contents = "verified EPUB bytes"
	expected := db.PublishedEPUBMedia{SizeBytes: int64(len(contents)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))}
	temporary := errors.New("storage read failed")
	t.Run("verified file keeps its position", func(t *testing.T) {
		file := strings.NewReader(contents)
		if _, err := file.Seek(3, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		document, err := VerifiedKOReaderDocument(t.Context(), file, expected)
		if err != nil || document == "" {
			t.Fatalf("verified bytes returned document %q, error %v", document, err)
		}
		if position, err := file.Seek(0, io.SeekCurrent); err != nil || position != 3 {
			t.Fatalf("verification changed the file position to %d: %v", position, err)
		}
	})
	for _, tc := range []struct {
		name string
		file io.ReaderAt
		want error
	}{
		{"short file", strings.NewReader(contents[:len(contents)-1]), db.ErrNotFound},
		{"long file", strings.NewReader(contents + "!"), db.ErrNotFound},
		{"wrong digest", strings.NewReader(strings.ToUpper(contents)), db.ErrNotFound},
		{"temporary read error", epubReadFailure{temporary}, temporary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if document, err := VerifiedKOReaderDocument(t.Context(), tc.file, expected); document != "" || !errors.Is(err, tc.want) {
				t.Fatalf("unverified bytes returned document %q, error %v, want %v", document, err, tc.want)
			}
		})
	}
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if document, err := VerifiedKOReaderDocument(ctx, strings.NewReader(contents), expected); document != "" || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled verification returned document %q, error %v", document, err)
		}
	})
}
