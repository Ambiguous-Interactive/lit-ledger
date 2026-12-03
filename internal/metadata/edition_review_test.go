package metadata

import (
	"context"
	"errors"
	"testing"
)

func TestCoverReviewTitle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, left, right string
		wantComparable    bool
	}{
		{"edition label", "Signal Notebook", "Signal Notebook (Second Edition)", true},
		{"hardcover edition label", "Signal Notebook", "Signal Notebook (Hardcover Edition)", true},
		{"large print edition label", "Signal Notebook", "Signal Notebook (Large Print Edition)", true},
		{"abbreviated edition label", "Signal Notebook", "Signal Notebook (2nd ed.)", true},
		{"retain a shared qualifier with abbreviated edition", "Signal Notebook (Digging Deep)", "Signal Notebook (Digging Deep, 2nd ed.)", true},
		{"abbreviated edition label with unknown wording", "Signal Notebook", "Signal Notebook (Digging Deep, 2nd ed.)", false},
		{"same comic issue", "Batman (2016) #1", "Batman (2016) #1 (Second Edition)", true},
		{"comic issue", "Batman (2016) #1", "Batman (2016) #2 (Second Edition)", false},
		{"comic series", "Batman (2011 series) #1", "Batman (2016 series) #1 (Second Edition)", false},
		{"trailing comic series", "Batman #1 (2011 series)", "Batman #1 (2016 series)", false},
		{"different books", "Signal Notebook (Book 1)", "Signal Notebook (Book 2)", false},
		{"same book with edition label", "Signal Notebook (Book 1)", "Signal Notebook (Book 1) (Second Edition)", true},
		{"same book with combined edition label", "Signal Notebook (Book 1)", "Signal Notebook (Book 1, Second Edition)", true},
		{"same series position with combined edition label", "Signal Notebook (1 of 2)", "Signal Notebook (1 of 2; Second Edition)", true},
		{"same issue with combined edition label", "Signal Notebook (#1)", "Signal Notebook (#1, Second Edition)", true},
		{"different trailing runs with combined edition label", "Batman #1 (2011 series, Second Edition)", "Batman #1 (2016 series, Second Edition)", false},
		{"retain unknown clause after an edition label", "Signal Notebook (Book 1, Second Edition, Digging Deep)", "Signal Notebook (Book 1)", false},
		{"retain unknown wording that contains an edition word", "Signal Notebook (Illustrated through Letters from Jules)", "Signal Notebook", false},
		{"different positions in a series", "Signal Notebook (1 of 2)", "Signal Notebook (2 of 2)", false},
		{"language symbols", "Café C++ Recipes", "Cafe C# Recipes (Second Edition)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameCoverReviewTitle(parseCoverReviewTitle(tc.left), parseCoverReviewTitle(tc.right)); got != tc.wantComparable {
				t.Errorf("titles %q and %q comparable = %v, want %v", tc.left, tc.right, got, tc.wantComparable)
			}
		})
	}
}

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
		{name: "series year before conflicting issue", catalog: "Batman #1", provider: "Batman (2016) #2", wantReview: true},
		{name: "open series years before conflicting issue", catalog: "Batman #1", provider: "Batman (2016-) #2", wantReview: true},
		{name: "same issue across distinct series spans", catalog: "Batman (2011–2016) #1", provider: "Batman (2016-) #1", wantReview: true},
		{name: "same issue across equivalent series spans", catalog: "Batman (2016–2025) #1", provider: "Batman (2016-) #1"},
		{name: "same issue across explicit publisher series years", catalog: "Batman (DC, 2011 series) #1", provider: "Batman (DC, 2016 series) #1", wantReview: true},
		{name: "named publisher series year compares with plain year", catalog: "Batman (2016) #1", provider: "Batman (DC, 2011 series) #1", wantReview: true},
		{name: "compact volume before conflicting issue", catalog: "Batman #1", provider: "Batman Vol.3 #2", wantReview: true},
		{name: "year conflicts in a volume and year label", catalog: "Batman (2016) #1", provider: "Batman Vol. 3 (2025) #1", wantReview: true},
		{name: "volume conflicts in a year and volume label", catalog: "Batman Vol. 3 #1", provider: "Batman (2025) Vol. 4 #1", wantReview: true},
		{name: "combined qualifiers with equivalent formatting", catalog: "Batman (2016) (Vol. 3) #1", provider: "Batman Vol.3 (2016-) #1"},
		{name: "date following issue remains a qualifier", catalog: "Batman (2016) #1", provider: "Batman #1 (2025)"},
		{name: "suffixed bare range is not a single issue", catalog: "Batman #2", provider: "Batman (2016) #1–6A"},
		{name: "multi-letter suffixed range is not a single issue", catalog: "Batman and Robin #2", provider: "Batman and Robin (2009) #1–6AU: Collected Edition"},
		{name: "punctuated ordinal subtitle keeps first issue", catalog: "Batman #2", provider: "Batman (2016) #1 — 21st: A New Century", wantReview: true},
		{name: "comma separated range is not a single issue", catalog: "Batman #1", provider: "Batman (2016) #2, #3"},
		{name: "bestseller badge does not replace the issue", catalog: "Batman #1", provider: "Batman #2, #1 New York Times Bestseller", wantReview: true},
		{name: "qualified issue retains issue number before bestseller badge", catalog: "Batman #1", provider: "Batman (2016) #2, #1 New York Times Bestseller", wantReview: true},
		{name: "ampersand links marked issues", catalog: "Batman #1", provider: "Batman (2016) #2 & #3"},
		{name: "spaced slash links marked issues", catalog: "Batman #1", provider: "Batman (2016) #2 / #3"},
		{name: "comma list ends in a marked range", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3–#4"},
		{name: "comma list ends in slash separated marked issues", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3 / #4"},
		{name: "dash introduces collection subtitle", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3 – Collected Edition"},
		{name: "conjunction links marked issues", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2 and #3"},
		{name: "plus sign links marked issues", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2 + #3"},
		{name: "list ends in explicit collection descriptor", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3 Collected Edition"},
		{name: "compound list uses case insensitive conjunction and descriptor", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3 AND #4 COLLECTED EDITION"},
		{name: "conjunction introduces bestseller badge", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2 and #1 New York Times Bestseller", wantReview: true},
		{name: "longer subtitle remains issue prose", catalog: "The Amazing Spider-Man #1", provider: "The Amazing Spider-Man (2018) #2, #3 Collected Edition of Marvel", wantReview: true},
		{name: "qualified issue preserves ordinal subtitle", catalog: "Batman #2", provider: "Batman (2016) #1 — 21st Century", wantReview: true},
		{name: "same issue across confirmed series years", catalog: "The Amazing Spider-Man (2015) #1", provider: "The Amazing Spider-Man (2018) #1", wantReview: true},
		{name: "series year and volume use different labels", catalog: "Batman (2016) #1", provider: "Batman Vol. 3 #1"},
		{name: "matching bare and parenthesized series digits still compare", catalog: "Batman 2016 #1", provider: "Batman (2016) #2", wantReview: true},
		{name: "series volume before conflicting issue", catalog: "Batman #1", provider: "Batman Vol. 3 #2", wantReview: true},
		{name: "same issue across series volumes", catalog: "Batman (Vol. 2) #1", provider: "Batman Volume 3 #1", wantReview: true},
		{name: "equivalent volume labels", catalog: "Batman (Vol. 03) #1", provider: "Batman Volume 3 # 1"},
		{name: "year attached to a collection range", catalog: "Batman #2", provider: "Batman (2016) #1–#6"},
		{name: "year in a subtitle", catalog: "Batman #1", provider: "Batman: Gotham (2016) #2"},
		{name: "year without a qualifier delimiter", catalog: "Batman #1", provider: "Batman 2016 #2"},
		{name: "literal digits in series name", catalog: "Judge Dredd 2099 #1", provider: "Judge Dredd #2"},
		{name: "year as the entire series title still compares", catalog: "1984 #1", provider: "(1984) #2", wantReview: true},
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
			if got, err := BulkEditionNeedsReview(result, tc.catalog, "", nil); err != nil || got != tc.wantReview {
				t.Fatalf("review for %q with %q = %v, error = %v, want %v", tc.catalog, tc.provider, got, err, tc.wantReview)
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
			if got, err := BulkEditionNeedsReview(result, merged.Title, "", nil); err != nil || got != tc.wantReview {
				t.Fatalf("review for %q with competing ISBN for %q = %v, error = %v, want %v", tc.merged, tc.alternate, got, err, tc.wantReview)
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
			if got, err := BulkEditionNeedsReview(result, tc.catalogTitle, tc.catalogDate, nil); err != nil || got != tc.wantReview {
				t.Fatalf("review = %v, error = %v, want %v", got, err, tc.wantReview)
			}
		})
	}
}

func TestBulkEditionReviewOnlyLooksUpRelevantAuthorCredits(t *testing.T) {
	t.Parallel()

	const isbn = "9781501192272"
	distinctCredits := []string{"Stephen King", "Peter Straub"}
	lookupErr := errors.New("catalog author lookup failed")
	for _, tc := range []struct {
		name, catalogTitle, catalogDate, isbn string
		authors                               []string
		reason                                string
		lookUp, review                        bool
	}{
		{name: "ordinary title lookup", catalogTitle: "The Talisman", isbn: isbn, authors: distinctCredits, lookUp: true},
		{name: "verified ISBN", catalogTitle: "The Talisman", isbn: isbn, authors: distinctCredits, reason: ReasonISBN},
		{name: "competing edition year", catalogTitle: "The Talisman", catalogDate: "1984", isbn: isbn, authors: distinctCredits, review: true},
		{name: "matching edition year", catalogTitle: "The Talisman", catalogDate: "2018", isbn: isbn, authors: distinctCredits},
		{name: "different title", catalogTitle: "Talisman: The Novel", isbn: isbn, authors: distinctCredits},
		{name: "no ISBN on the candidate", catalogTitle: "The Talisman", authors: distinctCredits},
		{name: "duplicate and reordered credits", catalogTitle: "The Talisman", isbn: isbn, authors: []string{"King, Stephen", "Stephen King", "King, Stephen", " "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			candidate := BookMetadata{Title: "The Talisman", ISBN13: tc.isbn, Authors: tc.authors, PublicationDate: "2018"}
			result := &EnrichmentResult{
				Merged:  candidate,
				Sources: []SourceResult{{Candidates: []Candidate{{Metadata: candidate, Reason: tc.reason}}}},
			}
			called := false
			review, err := BulkEditionNeedsReview(result, tc.catalogTitle, tc.catalogDate, func() (string, error) {
				called = true
				return "", lookupErr
			})
			if review != tc.review || called != tc.lookUp || (err != nil) != tc.lookUp || tc.lookUp && !errors.Is(err, lookupErr) {
				t.Errorf("review = %v, looked up = %v, error = %v, want review = %v and lookup = %v",
					review, called, err, tc.review, tc.lookUp)
			}
		})
	}
}
