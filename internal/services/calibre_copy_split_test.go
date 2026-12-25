package services_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func TestCalibreCopySplitConcurrentConfirmationsReturnOneBook(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := setupTestDB(t)
	repo := db.NewCalibreRepository(database)
	books := db.NewBookRepository(database)
	service := newSyncService(t, database)

	short, _ := seedCalibreSharedFormatLibrary(t, repo, "short", "1977-08-01", "short EPUB", "", 0)
	shortMapping := syncCalibreSharedFormatLibrary(t, service, repo, short)
	original, err := books.GetByID(ctx, shortMapping.BookID)
	if err != nil {
		t.Fatal(err)
	}
	novel, novelPath := seedCalibreSharedFormatLibrary(t, repo, "novel", "1985-01-15", "novel EPUB", "", 0)
	selected := &models.CalibreBookMapping{
		LibraryID: novel.ID, BookID: original.ID, CalibreBookID: 1,
		SourceBookUUID: "novel", SourceTitleBaseline: &original.Title,
	}
	mappingID, err := repo.CreateBookMapping(ctx, selected)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := repo.RefreshMappedBook(ctx, mappingID, novel.LibraryPath, original.Title, selected.SourceBookUUID, "", []db.CalibreFormatAsset{{
		Format: "epub", EditionFormat: "epub", Path: novelPath,
		Hash: fmt.Sprintf("%x", sha256.Sum256([]byte("novel EPUB"))), Size: int64(len("novel EPUB")),
	}}, db.CalibreSourceFields{}); err != nil {
		t.Fatal(err)
	}

	principal := &services.AuthPrincipal{User: services.UserView{ID: 1}, InstanceAdmin: true}
	preview, err := service.GetCalibreCopySplitProposalForPrincipal(ctx, principal, original.ID, mappingID)
	if err != nil || preview.Proposal == nil {
		t.Fatalf("split preview = %+v, %v, want confirmed evidence", preview, err)
	}
	if _, err := service.UpdateCalibreCopyForPrincipal(ctx, nil, original.ID, mappingID, preview.Proposal.Token); !errors.Is(err, services.ErrUnauthenticated) {
		t.Fatalf("unauthenticated split = %v, want unauthenticated", err)
	}
	type result struct {
		id  int64
		err error
	}
	confirmCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan result, 2)
	for range cap(results) {
		go func() {
			<-start
			id, err := service.UpdateCalibreCopyForPrincipal(confirmCtx, principal, original.ID, mappingID, preview.Proposal.Token)
			results <- result{id: id, err: err}
		}()
	}
	close(start)
	wait := func() result {
		t.Helper()
		select {
		case outcome := <-results:
			return outcome
		case <-confirmCtx.Done():
			t.Fatal(confirmCtx.Err())
			return result{}
		}
	}
	first, second := wait(), wait()
	if first.err != nil || second.err != nil || first.id <= 0 || first.id == original.ID || second.id != first.id {
		t.Fatalf("two confirmations returned %+v and %+v, original %d", first, second, original.ID)
	}
	if count, err := books.CountTotal(ctx); err != nil || count != 2 {
		t.Fatalf("catalog count = %d, %v, want 2", count, err)
	}
	if retained, err := repo.GetBookMappingByCalibreID(ctx, short.ID, 1); err != nil || retained.BookID != original.ID {
		t.Fatalf("retained source mapping = %+v, %v, want original %d", retained, err, original.ID)
	}
}
