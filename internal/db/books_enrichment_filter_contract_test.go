package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	enrichmentFilterContractSlug               = "book_enrichment_filter"
	enrichmentFilterContractTitlePrefix        = "Contract Enrichment Filter Book "
	enrichmentFilterContractAuthorPrefix       = "Contract Enrichment Filter Author "
	enrichmentFilterContractDecoyTitle         = "Seed Decoy Enrichment Filter Book"
	enrichmentFilterContractDecoyAuthor        = "Seed Decoy Enrichment Filter Author"
	enrichmentFilterContractAuthorSearchNeedle = "contract enrichment filter author ada"
)

func TestBookRepository_ListBookIDsForEnrichmentFilterContract(t *testing.T) {
	runRepositoryContract(t, enrichmentFilterContractSlug, runBookIDsForEnrichmentFilterContract)
}

func runBookIDsForEnrichmentFilterContract(t *testing.T, database *DB) {
	t.Helper()

	repo := NewBookRepository(database)
	authors := NewAuthorRepository(database)
	ctx := context.Background()

	decoyID, err := repo.Create(ctx, &models.Book{
		Title:     enrichmentFilterContractDecoyTitle,
		Source:    "manual",
		MediaType: models.MediaTypePhysical,
	})
	if err != nil {
		t.Fatalf("create decoy: %v", err)
	}
	decoyAuthorID, err := authors.Create(ctx, &models.Author{Name: enrichmentFilterContractDecoyAuthor})
	if err != nil {
		t.Fatalf("create decoy author: %v", err)
	}
	if err := repo.SetBookAuthors(ctx, decoyID, []int64{decoyAuthorID}); err != nil {
		t.Fatalf("set decoy authors: %v", err)
	}

	alphaID, err := repo.Create(ctx, &models.Book{
		Title:     enrichmentFilterContractTitlePrefix + "Alpha Physical Missing Description",
		Source:    "manual",
		MediaType: models.MediaTypePhysical,
	})
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	betaID, err := repo.Create(ctx, &models.Book{
		Title:       enrichmentFilterContractTitlePrefix + "Beta Digital Described",
		Description: "contract enrichment filter beta description",
		Source:      "manual",
		MediaType:   models.MediaTypeDigital,
	})
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}
	gammaID, err := repo.Create(ctx, &models.Book{
		Title:       enrichmentFilterContractTitlePrefix + "Gamma Calibre Described",
		Description: "contract enrichment filter gamma description",
		Source:      "calibre",
		MediaType:   models.MediaTypeDigital,
	})
	if err != nil {
		t.Fatalf("create gamma: %v", err)
	}
	adaID, err := authors.Create(ctx, &models.Author{Name: enrichmentFilterContractAuthorPrefix + "Ada Lovelace"})
	if err != nil {
		t.Fatalf("create Ada author: %v", err)
	}
	adaCollaboratorID, err := authors.Create(ctx, &models.Author{Name: enrichmentFilterContractAuthorPrefix + "ADA Collaborator"})
	if err != nil {
		t.Fatalf("create ADA collaborator author: %v", err)
	}
	noMatchID, err := authors.Create(ctx, &models.Author{Name: enrichmentFilterContractAuthorPrefix + "No Match"})
	if err != nil {
		t.Fatalf("create no-match author: %v", err)
	}
	if err := repo.SetBookAuthors(ctx, betaID, []int64{adaID, adaCollaboratorID}); err != nil {
		t.Fatalf("set beta authors: %v", err)
	}
	if err := repo.SetBookAuthors(ctx, gammaID, []int64{noMatchID}); err != nil {
		t.Fatalf("set gamma authors: %v", err)
	}

	// Every book above defaults to the shared default library, so the filter
	// assertions below scope to it. MediaType filter narrows to the contract
	// physical row, while the non-contract physical decoy is excluded by the
	// contract title marker.
	ids, err := repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		TitleContains: enrichmentFilterContractTitlePrefix,
		MediaType:     models.MediaTypePhysical,
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter media: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, alphaID)

	// Missing description matches alpha (no description) but not beta; the
	// non-contract decoy also has no description and must stay isolated.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		TitleContains: enrichmentFilterContractTitlePrefix,
		Missing:       []string{models.EnrichmentMissingDescription},
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter missing: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, alphaID)

	// Title substring (case-insensitive), using a contract-specific title.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		TitleContains: "CONTRACT ENRICHMENT FILTER BOOK BETA",
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter title: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, betaID)

	// Author substring is case-insensitive and SELECT DISTINCT avoids duplicate
	// book IDs when more than one linked contract author matches.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		AuthorContains: enrichmentFilterContractAuthorSearchNeedle,
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter author: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, betaID)

	// Source and author filters combine with AND semantics.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		Source:         "calibre",
		AuthorContains: enrichmentFilterContractAuthorSearchNeedle,
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter source+author: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids)

	// Explicit BookIDs override all other fields, are deduplicated, sorted, and
	// include only ids that still exist.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		BookIDs:   []int64{betaID, alphaID, betaID, 999999},
		MediaType: models.MediaTypePhysical,
		Source:    "does-not-matter",
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter explicit book ids: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, alphaID, betaID)

	// --- Library scope -----------------------------------------------------
	// A book in a SECOND library with the same contract title prefix + missing
	// description must be invisible to a default-library filter and the only
	// match for a second-library filter — proving the library_id constraint on
	// both the composite and explicit-id paths.
	libraries := NewLibraryRepository(database)
	secondLibrary := &models.Library{Name: enrichmentFilterContractTitlePrefix + "Second Library"}
	if _, err := libraries.Create(ctx, secondLibrary); err != nil {
		t.Fatalf("create second library: %v", err)
	}
	otherLibBookID, err := repo.Create(ctx, &models.Book{
		LibraryID: secondLibrary.ID,
		Title:     enrichmentFilterContractTitlePrefix + "Delta Other Library Missing Description",
		Source:    "manual",
		MediaType: models.MediaTypePhysical,
	})
	if err != nil {
		t.Fatalf("create other-library book: %v", err)
	}
	legacyDefaultBookID := insertLegacyZeroLibraryBookForContract(
		t,
		database,
		enrichmentFilterContractTitlePrefix+"Legacy Default Missing Description",
	)

	// Default-library composite filter does NOT include the second-library book
	// (re-run AFTER it exists to prove isolation, not just absence) but DOES
	// include legacy rows stored with library_id=0.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		TitleContains: enrichmentFilterContractTitlePrefix,
		Missing:       []string{models.EnrichmentMissingDescription},
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter default-library scope: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, alphaID, legacyDefaultBookID)

	// Second-library composite filter returns ONLY the second-library book,
	// never the default-library alpha/beta/gamma rows.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		TitleContains: enrichmentFilterContractTitlePrefix,
	}, secondLibrary.ID)
	if err != nil {
		t.Fatalf("filter second-library scope: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, otherLibBookID)

	// Explicit BookIDs are intersected with the library: scoped to the second
	// library, the default-library alpha id is dropped and only the
	// second-library book survives.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		BookIDs: []int64{alphaID, otherLibBookID},
	}, secondLibrary.ID)
	if err != nil {
		t.Fatalf("filter explicit cross-library: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, otherLibBookID)

	// Explicit BookIDs scoped to the shared default library include both normal
	// default rows and legacy library_id=0 rows, while still dropping books from
	// other real libraries.
	ids, err = repo.ListBookIDsForEnrichmentFilter(ctx, models.EnrichmentFilter{
		BookIDs: []int64{otherLibBookID, legacyDefaultBookID, alphaID},
	}, models.DefaultLibraryID)
	if err != nil {
		t.Fatalf("filter explicit default-library legacy scope: %v", err)
	}
	assertEnrichmentFilterContractIDs(t, ids, alphaID, legacyDefaultBookID)
}

func assertEnrichmentFilterContractIDs(t *testing.T, got []int64, want ...int64) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}
