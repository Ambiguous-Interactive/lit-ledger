package metadata

import (
	"context"
	"testing"
)

func TestEditionReviewPublicationYear(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		date string
		year int
	}{
		{date: "2000", year: 2000},
		{date: "2000-02", year: 2000},
		{date: "  2000-02-29 ", year: 2000},
		{date: "1999-2000"},
		{date: "2000-13"},
		{date: "2000-02-30"},
		{date: "2001-02-29"},
		{date: "2000-2-1"},
		{date: "2000-"},
		{date: "2000-02-29T12:00:00Z"},
		{date: "2000-circa"},
	} {
		t.Run(tc.date, func(t *testing.T) {
			t.Parallel()
			if got := publicationYear(tc.date); got != tc.year {
				t.Fatalf("publicationYear(%q) = %d, want %d", tc.date, got, tc.year)
			}
		})
	}
}

type editionHoldoutProvider struct {
	matchingEvaluationProvider
	alternative BookMetadata
}

func (p editionHoldoutProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	candidates, raw, err := p.matchingEvaluationProvider.SearchByTitle(ctx, title, author)
	if p.alternative.Title != "" {
		candidates = append(candidates, Candidate{
			Metadata: p.alternative, Confidence: ScoreCandidate(title, author, &p.alternative), Reason: ReasonOriginal,
		})
	}
	return candidates, raw, err
}

// The holdout transcribes the identity fields needed by the scorer and
// merger from the linked public records. The cases control which results
// the providers return so they can be repeated without network access.
func TestBulkEditionReviewProviderHoldout(t *testing.T) {
	t.Parallel()
	// https://books.google.com/books?id=WKhVAAAAMAAJ
	sharp := BookMetadata{
		Title: "C#", Subtitle: "The Complete Reference", Authors: []string{"Herbert Schildt"},
		ISBN10: "0072134852", CoverURL: "https://books.google.com/books?id=WKhVAAAAMAAJ",
	}
	// https://books.google.com/books?id=obMP1xBBhh8C
	penguin := BookMetadata{
		Title: "Pride and Prejudice", Authors: []string{"Jane Austen"}, PublicationDate: "2002-12-31",
		ISBN13: "9780141439518", CoverURL: "https://books.google.com/books?id=obMP1xBBhh8C",
	}
	// https://books.google.com/books?id=mYmMtKx_nwUC
	collectors := BookMetadata{
		Title: "Pride and Prejudice", Authors: []string{"Jane Austen"}, PublicationDate: "2003",
		ISBN13: "9781904633013", CoverURL: "https://books.google.com/books?id=mYmMtKx_nwUC",
	}
	// https://openlibrary.org/books/OL37076991M
	penguinOL := BookMetadata{
		Title: "Pride and Prejudice", PublicationDate: "2003", ISBN13: "9780141439518",
		OpenLibraryID: "/books/OL37076991M",
	}
	// https://www.loc.gov/item/18001222/
	loc1917 := locResultToMetadata(locResult{
		Title: "Pride and prejudice,", Contributor: []string{"austen, jane", "sicha, frank, jr"},
		Date: "1917", NumberLCCN: []string{"18001222"},
	})
	for _, tc := range []struct {
		name          string
		catalogTitle  string
		catalogDate   string
		requestedISBN string
		records       []matchingEvaluationProvider
		alternative   BookMetadata
		wantWinner    string
		wantReview    bool
	}{
		{
			// https://openlibrary.org/books/OL489331M
			name: "C++ catalog entry receives C# suggestion", catalogTitle: "C++",
			records:    []matchingEvaluationProvider{{source: "google", metadata: sharp}},
			wantWinner: sharp.ISBN10,
			wantReview: true,
		},
		{
			// https://www.loc.gov/item/18001222/
			name: "1917 catalog edition receives modern reprint", catalogTitle: "Pride and Prejudice", catalogDate: "1917",
			records:    []matchingEvaluationProvider{{source: "google", metadata: penguin}},
			wantReview: true,
		},
		{
			// The catalog copy is the 1917 edition. The candidate names
			// follow the different ordering used by the two providers.
			name: "provider editions conflict with no catalog date", catalogTitle: "Pride and Prejudice",
			records: []matchingEvaluationProvider{
				{source: "google", metadata: penguin},
				{source: "loc", metadata: loc1917},
			},
			wantReview: true,
		},
		{
			// The catalog copy is the Collector's Library edition. The
			// editor's catalog entry contains only the title and author.
			name: "two plausible modern editions", catalogTitle: "Pride and Prejudice",
			records:     []matchingEvaluationProvider{{source: "google", metadata: penguin}},
			alternative: collectors,
			wantReview:  true,
		},
		{
			name: "providers give adjacent years for the verified edition", catalogTitle: "Pride and Prejudice",
			catalogDate: "2003", requestedISBN: "9780141439518",
			records: []matchingEvaluationProvider{
				{source: "google", metadata: penguin},
				{source: "openlibrary", metadata: penguinOL},
			},
		},
		{
			name: "ISBN-less catalog row with matching publication date", catalogTitle: "Pride and Prejudice", catalogDate: "2002",
			records: []matchingEvaluationProvider{{source: "google", metadata: penguin}},
		},
		{
			name: "ISBN-less catalog row with date variance for same edition", catalogTitle: "Pride and Prejudice", catalogDate: "2003",
			records:    []matchingEvaluationProvider{{source: "google", metadata: penguin}},
			wantReview: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			providers := make([]Provider, len(tc.records))
			for i, provider := range tc.records {
				providers[i] = provider
			}
			if tc.alternative.Title != "" {
				providers[0] = editionHoldoutProvider{matchingEvaluationProvider: tc.records[0], alternative: tc.alternative}
			}
			author := tc.records[0].metadata.Authors[0]
			result, err := NewEnricher(providers...).Enrich(t.Context(), tc.requestedISBN, tc.catalogTitle, author)
			if err != nil {
				t.Fatal(err)
			}
			if result.NeedsISBNReview || result.TopConfidence < DefaultBulkConfidenceFloor {
				t.Fatalf("baseline would not auto-apply case: %+v", result)
			}
			if tc.wantWinner != "" && result.Merged.ISBN10 != tc.wantWinner ||
				tc.wantWinner == "" && result.Merged.ISBN13 != penguin.ISBN13 {
				t.Fatalf("baseline chose an unexpected edition: %+v", result.Merged)
			}
			if got := BulkEditionNeedsReview(result, tc.catalogTitle, tc.catalogDate); got != tc.wantReview {
				t.Fatalf("review = %v, want %v", got, tc.wantReview)
			}
		})
	}
}
