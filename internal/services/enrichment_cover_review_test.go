package services

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type coverReviewProvider struct {
	source string
	book   metadata.BookMetadata
}

func (p coverReviewProvider) Name() string { return p.source }

func (p coverReviewProvider) SearchByISBN(context.Context, string) (*metadata.BookMetadata, string, error) {
	return &p.book, "{}", nil
}

func (p coverReviewProvider) SearchByTitle(_ context.Context, title, author string) ([]metadata.Candidate, string, error) {
	return []metadata.Candidate{{
		Metadata:   p.book,
		Confidence: metadata.ScoreCandidate(title, author, &p.book),
		Reason:     metadata.ReasonOriginal,
	}}, "{}", nil
}

func TestBulkCoverReview(t *testing.T) {
	const (
		selected = "https://covers.example.test/selected.jpg"
		other    = "https://covers.example.test/other.jpg"
		curated  = "https://covers.example.test/curated.jpg"
		penguin  = "9780141439518"
	)
	for _, tc := range []struct {
		name, title, author, coauthor                           string
		alternateSource, selectedTitle, alternateTitle          string
		alternateAuthors                                        []string
		catalogCoauthor                                         string
		additionalAuthors                                       []string
		selectedISBN, alternateISBN, catalogISBN                string
		selectedCover, alternateCover, existingCover, wantCover string
		existingPath, wantPath, description                     string
		overwrite, wantReview                                   bool
	}{
		{
			name: "same-label-different-works", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: other, wantReview: true,
		},
		{
			name: "rival title includes an edition label", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateTitle: "Signal Notebook (Second Edition)", alternateCover: other, wantReview: true,
		},
		{
			name: "rival title includes a format edition label", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateTitle: "Signal Notebook (Large Print Edition)", alternateCover: other, wantReview: true,
		},
		{
			name: "rival title shares a qualifier and abbreviates its edition", title: "Signal Notebook (Digging Deep)", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateTitle: "Signal Notebook (Digging Deep, 2nd ed.)", alternateCover: other, wantReview: true,
		},
		{
			name: "rival includes the same book number and an edition label", title: "Signal Notebook (Book 1)", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateTitle: "Signal Notebook (Book 1, Second Edition)", alternateCover: other, wantReview: true,
		},
		{
			name: "cover supplier and rival agree on credits before merge", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Owen Rivers",
			alternateSource: "openlibrary", alternateAuthors: []string{"Owen Rivers", "Jules Shaw"}, alternateCover: other, wantReview: true,
			additionalAuthors: []string{"Jules Shaw", "Toni Stone", "Mo Lee"},
		},
		{
			name: "catalog credits distinguish two works with the same primary author", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Owen Rivers",
			catalogCoauthor: "Owen Rivers", alternateSource: "openlibrary", alternateAuthors: []string{"Jules Shaw", "Toni Stone"}, alternateCover: other, wantCover: selected,
		},
		{
			name: "catalog credits match reordered rival against conflicting selected credits", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Toni Stone",
			catalogCoauthor: "Owen Rivers", alternateSource: "openlibrary", alternateAuthors: []string{"Owen Rivers", "Jules Shaw"}, alternateCover: other, wantReview: true,
		},
		{
			name: "catalog credits match reordered rival against partial selected credits", title: "Signal Notebook", author: "Jules Shaw",
			catalogCoauthor: "Owen Rivers", alternateSource: "openlibrary", alternateAuthors: []string{"Owen Rivers", "Jules Shaw"}, alternateCover: other, wantReview: true,
		},
		{
			name: "single catalog credit leaves shared primary credits ambiguous", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Owen Rivers",
			alternateSource: "openlibrary", alternateAuthors: []string{"Jules Shaw", "Toni Stone"}, alternateCover: other, wantReview: true,
		},
		{
			name: "different-works-with-one-isbn", title: "Field Test", author: "Finn Wells",
			alternateSource: "loc", selectedISBN: "9780990100461", wantReview: true,
		},
		{
			name: "novel cover competes with a sparse short story", title: "Flowers for Algernon", author: "Daniel Keyes",
			alternateSource: "loc", selectedISBN: "9780156030083", wantReview: true,
		},
		{
			name: "sparse records use distinct cover URLs for the same edition", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", alternateCover: other, wantReview: true,
		},
		{
			name: "providers agree on edition ISBN without catalog ISBN", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", selectedISBN: penguin, alternateISBN: penguin, alternateCover: other,
			wantCover: selected,
		},
		{
			name: "verified catalog ISBN", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", selectedISBN: penguin, alternateISBN: penguin, catalogISBN: penguin,
			alternateCover: other, wantCover: selected,
		},
		{
			name: "two providers supply the same cover URL", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", alternateCover: selected, selectedISBN: penguin, wantCover: selected,
		},
		{
			name: "cover URLs differ only in host case and default port", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: "https://COVERS.Example.TEST:443/selected.jpg", wantCover: selected,
		},
		{
			name: "raster cover URLs differ only in a named anchor", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: selected + "#cover", wantCover: selected,
		},
		{
			name: "raster cover URLs specify a distinct crop", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: selected + "#xywh=1,2,3,4", wantReview: true,
		},
		{
			name: "SVG cover URLs have a distinct anchor", title: "Signal Notebook", author: "Jules Shaw",
			selectedCover:   "https://covers.example.test/selected.svg",
			alternateSource: "openlibrary", alternateCover: "https://covers.example.test/selected.svg#cover", wantReview: true,
		},
		{
			name: "cover URLs differ in their query", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: selected + "?size=large", wantReview: true,
		},
		{
			name: "cover URLs differ in path case", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: "https://covers.example.test/Selected.jpg", wantReview: true,
		},
		{
			name: "rival cover URL contains credentials", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: "https://user:password@covers.example.test/other.jpg", wantCover: selected,
		},
		{
			name: "accent varies between merged and catalog title", title: "Cafe Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", selectedTitle: "Café Notebook", alternateTitle: "Café Notebook", alternateCover: other, wantReview: true,
		},
		{
			name: "accent varies in rival title", title: "Café Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateTitle: "Cafe Notebook", alternateCover: other, wantReview: true,
		},
		{
			name: "accent varies in rival author credit", title: "Signal Notebook", author: "Júles Shaw",
			alternateSource: "openlibrary", alternateAuthors: []string{"Jules Shaw"}, alternateCover: other, wantReview: true,
		},
		{
			name: "rival credits the same coauthors in reverse order", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Owen Rivers",
			alternateSource: "openlibrary", alternateAuthors: []string{"Owen Rivers", "Jules Shaw"}, alternateCover: other, wantReview: true,
		},
		{
			name: "rival shares one coauthor but has a different set of credits", title: "Signal Notebook", author: "Jules Shaw", coauthor: "Owen Rivers",
			alternateSource: "openlibrary", alternateAuthors: []string{"Owen Rivers", "Toni Stone"}, alternateCover: other, wantCover: selected,
		},
		{
			name: "only one candidate offers a cover and neither claims an ISBN", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "loc", wantCover: selected,
		},
		{
			name: "one provider result", title: "Pride and Prejudice", author: "Jane Austen",
			selectedISBN: penguin, wantCover: selected,
		},
		{
			name: "blank wins keeps curated cover", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", alternateCover: other, existingCover: curated, wantCover: curated,
		},
		{
			name: "ambiguous confident overwrite preserves curated cover", title: "Pride and Prejudice", author: "Jane Austen",
			alternateSource: "openlibrary", alternateCover: other, existingCover: curated, wantCover: curated,
			overwrite: true, wantReview: true,
		},
		{
			name: "unchanged remote cover permits other metadata", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: other, existingCover: selected, wantCover: selected,
			overwrite: true, description: "Newly acquired description",
		},
		{
			name: "unchanged local cover permits other metadata", title: "Signal Notebook", author: "Jules Shaw",
			alternateSource: "openlibrary", alternateCover: other, selectedCover: "Signal Notebook/cover.jpg",
			existingPath: "Signal Notebook/cover.jpg", wantPath: "Signal Notebook/cover.jpg",
			overwrite: true, description: "Newly acquired description",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, _ := newTestEnrichmentSvc(t)
			ctx := t.Context()
			id, err := svc.bookRepo.Create(ctx, &models.Book{
				Title: tc.title, Source: "manual", CoverImageURL: tc.existingCover, CoverImagePath: tc.existingPath,
			})
			if err != nil {
				t.Fatal(err)
			}
			authorID, err := svc.authorRepo.Create(ctx, &models.Author{Name: tc.author})
			if err != nil {
				t.Fatal(err)
			}
			catalogAuthors := []int64{authorID}
			if tc.catalogCoauthor != "" {
				coauthorID, err := svc.authorRepo.Create(ctx, &models.Author{Name: tc.catalogCoauthor})
				if err != nil {
					t.Fatal(err)
				}
				catalogAuthors = append(catalogAuthors, coauthorID)
			}
			if err := svc.bookRepo.SetBookAuthors(ctx, id, catalogAuthors); err != nil {
				t.Fatal(err)
			}
			if tc.catalogISBN != "" {
				if _, err := svc.metadataRepo.CreateIdentifier(ctx, &models.Identifier{
					BookID: id, Type: "isbn13", Value: tc.catalogISBN,
				}); err != nil {
					t.Fatal(err)
				}
			}
			authors := []string{tc.author}
			if tc.coauthor != "" {
				authors = append(authors, tc.coauthor)
			}
			selectedCover := tc.selectedCover
			if selectedCover == "" {
				selectedCover = selected
			}
			providers := []metadata.Provider{coverReviewProvider{"google", metadata.BookMetadata{
				Title: firstNonEmpty(tc.selectedTitle, tc.title), Authors: authors, ISBN13: tc.selectedISBN,
				CoverURL: selectedCover, Description: tc.description,
			}}}
			if tc.alternateSource != "" {
				alternateAuthors := tc.alternateAuthors
				if alternateAuthors == nil {
					alternateAuthors = authors
				}
				providers = append(providers, coverReviewProvider{tc.alternateSource, metadata.BookMetadata{
					Title: firstNonEmpty(tc.alternateTitle, tc.title), Authors: alternateAuthors, ISBN13: tc.alternateISBN,
					CoverURL: tc.alternateCover,
				}})
			}
			if len(tc.additionalAuthors) > 0 {
				providers = append(providers, coverReviewProvider{"loc", metadata.BookMetadata{
					Title: tc.title, Authors: tc.additionalAuthors,
				}})
			}
			svc.enricher = metadata.NewEnricher(providers...)
			policy := DefaultBulkApplyPolicy()
			if tc.overwrite {
				policy.Strategy = MergeStrategyConfidentOverwrite
			}
			result, changed, err := svc.EnrichBookAndApply(ctx, id, policy)
			if tc.wantReview {
				if !errors.Is(err, ErrConflictingEdition) || changed {
					t.Errorf("apply changed = %v, err = %v, want edition review without a write", changed, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if result == nil || result.Merged.CoverURL != selectedCover {
				t.Fatalf("fixture did not select its intended candidate: %+v", result)
			}
			if len(tc.additionalAuthors) > 0 && !slices.Equal(result.Merged.Authors, tc.additionalAuthors) {
				t.Fatalf("fixture did not merge the longer credits: %+v", result.Merged.Authors)
			}
			book, err := svc.bookRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if book.CoverImageURL != tc.wantCover {
				t.Errorf("stored cover = %q, want %q", book.CoverImageURL, tc.wantCover)
			}
			if book.CoverImagePath != tc.wantPath {
				t.Errorf("stored cover path = %q, want %q", book.CoverImagePath, tc.wantPath)
			}
			if tc.description != "" && (!changed || book.Description != tc.description) {
				t.Errorf("apply changed = %v, stored description = %q, want write of %q", changed, book.Description, tc.description)
			}
		})
	}
}
