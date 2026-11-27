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

func TestBulkEditionReviewComicIssue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		catalog    string
		provider   string
		wantReview bool
	}{
		{name: "distinct dotted issues", catalog: "Amazing Spider-Man #1.1", provider: "Amazing Spider-Man #1.2", wantReview: true},
		{name: "fractional issue differs from integer", catalog: "Hulk (1999) #1", provider: "Hulk (1999) #1/2", wantReview: true},
		{name: "glyph and compact fraction", catalog: "Hulk #½", provider: "Hulk #1/2"},
		{name: "narrow spaces and fraction slash", catalog: "Hulk #½", provider: "Hulk #1\u202f⁄\u202f2"},
		{name: "distinct fraction glyphs", catalog: "Hulk #½", provider: "Hulk #¼", wantReview: true},
		{name: "negative fraction", catalog: "Hulk #½", provider: "Hulk #−1 / 2", wantReview: true},
		{name: "range with suffixed glyph endpoint", catalog: "Hulk #2", provider: "Hulk #1–#½A"},
		{name: "range with suffixed slash endpoint", catalog: "Hulk #2", provider: "Hulk #1–#1/2A"},
		{name: "range with suffixed whole endpoint", catalog: "Hulk #2A", provider: "Hulk #½–#2A"},
		{name: "range with signed marked glyph endpoint", catalog: "Hulk #½", provider: "Hulk #−1–#−½"},
		{name: "range with signed marked slash endpoint", catalog: "Hulk #½", provider: "Hulk #-1 – #-1 / 2"},
		{name: "range with marked Unicode decimal endpoint", catalog: "Hulk #2", provider: "Hulk #1–#٢"},
		{name: "range with bare Unicode decimal endpoint", catalog: "Hulk #2", provider: "Hulk #1–٢"},
		{name: "range with bare glyph endpoint", catalog: "Hulk #2", provider: "Hulk #1–½"},
		{name: "bare glyph range before subtitle", catalog: "Hulk #2", provider: "Hulk #1–½: Dogs of War"},
		{name: "bare glyph range before spaced parenthesis", catalog: "Hulk #2", provider: "Hulk #1 – ½ (Collected Edition)"},
		{name: "bare glyph range before comma", catalog: "Hulk #2", provider: "Hulk #1–½, Collected Edition"},
		{name: "bare glyph range before period", catalog: "Hulk #2", provider: "Hulk #1–½. Collected Edition"},
		{name: "bare glyph range before bracket", catalog: "Hulk #2", provider: "Hulk #1–½ [Collected Edition]"},
		{name: "bare glyph range before semicolon", catalog: "Hulk #2", provider: "Hulk #1–½; Collected Edition"},
		{name: "bare glyph range with attached issue suffix", catalog: "Hulk #2", provider: "Hulk #1–½A"},
		{name: "slash range before subtitle", catalog: "Hulk #2", provider: "Hulk #1–1/2: Dogs of War"},
		{name: "range with glyph endpoint", catalog: "Hulk #½", provider: "Hulk #1–#½"},
		{name: "fullwidth slash", catalog: "Hulk (1999) #1/2", provider: "Hulk (1999) ＃ １／２"},
		{name: "negative issue differs from positive", catalog: "Hulk #1", provider: "Hulk #-1", wantReview: true},
		{name: "Unicode minus", catalog: "Hulk #-1", provider: "Hulk# −1"},
		{name: "collection range formatting", catalog: "Hulk #1-21", provider: "Hulk # 1 – #21"},
		{name: "slash introduces subtitle", catalog: "Hulk #1", provider: "Hulk #1 / Dogs of War"},
		{name: "slash introduces an ordinal printing qualifier", catalog: "Hulk #1", provider: "Hulk #1 / 2nd Printing"},
		{name: "compact suffixed fractional issue", catalog: "Hulk #1", provider: "Hulk #1/2A", wantReview: true},
		{name: "spaced suffixed fraction differs from integer", catalog: "Hulk #1", provider: "Hulk #1 / 2A", wantReview: true},
		{name: "spaced suffixed fraction matches suffixed glyph", catalog: "Hulk #½A", provider: "Hulk #1 / 2A"},
		{name: "uppercase ordinal suffix starts a qualifier", catalog: "Hulk #1", provider: "Hulk #1 / 3RD Printing"},
		{name: "Unicode ordinal starts a qualifier", catalog: "Hulk #2", provider: "Hulk #1 / 2ª impresión", wantReview: true},
		{name: "dotted feminine ordinal starts a qualifier", catalog: "Hulk #1", provider: "Hulk #1 / 2.ª impresión"},
		{name: "dotted ordinal preserves the conflicting issue", catalog: "Hulk #2", provider: "Hulk #1 / 2.ª impresión", wantReview: true},
		{name: "dotted masculine ordinal starts a qualifier", catalog: "Hulk #1", provider: "Hulk #1 / 2.º tiraje"},
		{name: "period after a bare fraction separates the subtitle", catalog: "Hulk #1", provider: "Hulk #1 / 2. Dogs of War", wantReview: true},
		{name: "period after a suffixed fraction separates the subtitle", catalog: "Hulk #1", provider: "Hulk #1 / 2A. Dogs of War", wantReview: true},
		{name: "dotted ordinal requires a bare denominator", catalog: "Hulk #1", provider: "Hulk #1 / 2A.ª", wantReview: true},
		{name: "compact slash keeps a fraction before a dotted ordinal marker", catalog: "Hulk #1", provider: "Hulk #1/2.ª impresión", wantReview: true},
		{name: "underscore starts a qualifier", catalog: "Hulk #2", provider: "Hulk #1 / 2_Variant", wantReview: true},
		{name: "bare glyph begins prose before a subtitle delimiter", catalog: "Hulk #2", provider: "Hulk #1 — ½ Price Variant: Collection", wantReview: true},
		{name: "bare glyph begins a price variant", catalog: "Hulk #2", provider: "Hulk #1 — ½ Price Variant", wantReview: true},
		{name: "bare glyph begins a hyphenated price variant", catalog: "Hulk #2", provider: "Hulk #1 — ½-Price Variant", wantReview: true},
		{name: "dash introduces subtitle", catalog: "Hulk #1", provider: "Hulk #1 — Dogs of War"},
		{name: "ordinal subtitle preserves the conflicting issue", catalog: "Hulk #2", provider: "Hulk #1 — 21st Century", wantReview: true},
		{name: "distinct letter suffix", catalog: "Superior Spider-Man #6", provider: "Superior Spider-Man #6AU", wantReview: true},
		{name: "matching suffix spacing and case", catalog: "Superior Spider-Man #6AU", provider: "Superior Spider-Man# 6au"},
		{name: "different fullwidth issue", catalog: "Batman #1", provider: "Batman ＃２", wantReview: true},
		{name: "matching fullwidth issue", catalog: "Batman #1", provider: "Batman ＃１"},
		{name: "series year before matching issue", catalog: "Batman #1", provider: "Batman (2016) #1"},
		{name: "bare series year", catalog: "Batman #1", provider: "Batman 2016"},
		{name: "subtitle number differs", catalog: "Batman #1: Story #2", provider: "Batman #1: Story #3"},
		{name: "language versions", catalog: "The C#8 Handbook", provider: "The C#9 Handbook"},
		{name: "matching issue with subtitle", catalog: "Batman# 1", provider: "Batman #1: I Am Gotham"},
		{name: "two bare numbers", catalog: "Batman 1", provider: "Batman 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			edition := BookMetadata{Title: tc.provider, ISBN13: "9780141439518"}
			result := &EnrichmentResult{
				Merged: edition,
				Sources: []SourceResult{{
					Candidates: []Candidate{{Metadata: edition, Reason: ReasonISBN}},
				}},
			}
			if got := BulkEditionNeedsReview(result, tc.catalog, ""); got != tc.wantReview {
				t.Fatalf("review for %q with %q = %v, want %v", tc.catalog, tc.provider, got, tc.wantReview)
			}
		})
	}
}

func TestBulkEditionReviewComicIssueCompetingISBN(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		merged     string
		alternate  string
		wantReview bool
	}{
		{name: "fullwidth and bare issue number", merged: "Batman ＃１", alternate: "Batman １", wantReview: true},
		{name: "equivalent fractions", merged: "Hulk #½", alternate: "Hulk #1 / 2", wantReview: true},
		{name: "fraction and dotted issue", merged: "Hulk #½", alternate: "Hulk #1.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			merged := BookMetadata{Title: tc.merged, Authors: []string{"Tom King"}, ISBN13: "9780141439518"}
			alternative := BookMetadata{Title: tc.alternate, Authors: merged.Authors, ISBN13: "9781904633013"}
			result := &EnrichmentResult{
				Merged: merged,
				Sources: []SourceResult{{
					Candidates: []Candidate{
						{Metadata: merged, Reason: ReasonOriginal},
						{Metadata: alternative, Reason: ReasonOriginal},
					},
				}},
			}
			if got := BulkEditionNeedsReview(result, merged.Title, ""); got != tc.wantReview {
				t.Fatalf("review for %q with competing ISBN for %q = %v, want %v", tc.merged, tc.alternate, got, tc.wantReview)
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
