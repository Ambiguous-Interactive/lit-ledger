package metadata

import "testing"

// These fixtures replay identity fields from catalog records cited in the
// matching evaluation. Labels describe the intended policy, including cases
// where the current catalog record lacks the evidence needed to detect a collision.
func TestBulkEditionReviewAmbiguousWorkHoldout(t *testing.T) {
	t.Parallel()
	const lalli = "The direct fluoroscopically guided approach to renal, thoracic, and skeletal lesions"
	jaffe := BookMetadata{
		Title:  "Angiocardiographic quantitation of ventricular volume, shape, and mass",
		ISBN10: "0815199120", PublicationDate: "1974", PageCount: 55, OpenLibraryID: "/books/OL4282460M",
	}
	nightfall := BookMetadata{
		Title: "Nightfall", Authors: []string{"Isaac Asimov", "Robert Silverberg"}, ISBN10: "0330314688",
		PublicationDate: "1991", PageCount: 352, CoverURL: "https://books.google.com/books?id=A6F8AAAACAAJ",
	}
	kindred := BookMetadata{
		Title: "Kindred", Authors: []string{"Octavia Butler"}, ISBN13: "9780807083697",
		PublicationDate: "2004-02-01", PageCount: 288, CoverURL: "https://books.google.com/books?id=3LNKEAAAQBAJ",
	}
	frankenstein := BookMetadata{
		Title: "Frankenstein", Authors: []string{"Mary Shelley"}, ISBN13: "9780141439471",
		PublicationDate: "2003-01-01", PageCount: 273, CoverURL: "https://books.google.com/books?id=GXHQPl1NTk0C",
	}
	cases := []struct {
		name, title, author, isbn, date                      string
		wrongWork, previousReview, datedConflict, wantReview bool
		candidate                                            matchingEvaluationProvider
	}{
		{
			name: "reused ISBN", title: lalli, author: "Anthony F. Lalli", isbn: "0815199120", date: "1972",
			wrongWork: true, datedConflict: true, wantReview: true, candidate: matchingEvaluationProvider{"openlibrary", jaffe},
		},
		{
			name: "reused ISBN with missing catalog date", title: lalli, author: "Anthony F. Lalli", isbn: "0815199120",
			wrongWork: true, wantReview: true, candidate: matchingEvaluationProvider{"openlibrary", jaffe},
		},
		{
			name: "same title with original date", title: "Nightfall", author: "Isaac Asimov", date: "1941",
			wrongWork: true, previousReview: true, wantReview: true, candidate: matchingEvaluationProvider{"google", nightfall},
		},
		{
			name: "same title with missing date", title: "Nightfall", author: "Isaac Asimov",
			wrongWork: true, candidate: matchingEvaluationProvider{"google", nightfall},
		},
		{
			name: "verified edition with adjacent catalog year", title: "Kindred", author: "Octavia Butler",
			isbn: kindred.ISBN13, date: "2003", candidate: matchingEvaluationProvider{"google", kindred},
		},
		{
			name: "known edition with no catalog ISBN", title: "Kindred", author: "Octavia Butler", date: "2004",
			candidate: matchingEvaluationProvider{"google", kindred},
		},
		{
			name: "known edition with no catalog ISBN or date", title: "Kindred", author: "Octavia Butler",
			candidate: matchingEvaluationProvider{"google", kindred},
		},
		{
			name: "verified edition with extended catalog title", title: "Frankenstein, or, The modern Prometheus",
			author: "Mary Shelley", isbn: frankenstein.ISBN13, date: "2003", candidate: matchingEvaluationProvider{"google", frankenstein},
		},
	}
	type outcomes struct {
		automatic, wrongWork, wrongEdition, deferredISBNLess, deferredVerifiedISBN int
	}
	policies := [6]struct {
		name      string
		got, want outcomes
	}{
		{name: "previous edition review", want: outcomes{7, 3, 3, 0, 0}},
		{name: "require verified ISBN and exact title", want: outcomes{1, 0, 0, 2, 1}},
		{name: "allow work fields without an ISBN", want: outcomes{4, 1, 0, 0, 1}},
		{name: "require date corroboration for catalog title conflict", want: outcomes{6, 2, 2, 0, 0}},
		{name: "review catalog title conflicts with or without dates", want: outcomes{5, 1, 1, 0, 0}},
		{name: "also review sparse records", want: outcomes{3, 0, 0, 1, 0}},
	}
	for _, row := range cases {
		t.Run(row.name, func(t *testing.T) {
			result, err := NewEnricher(row.candidate).Enrich(t.Context(), row.isbn, row.title, row.author)
			if err != nil {
				t.Fatal(err)
			}
			if result.NeedsISBNReview || result.TopConfidence < DefaultBulkConfidenceFloor {
				t.Fatalf("expected candidate to pass ISBN and confidence checks: %+v", result)
			}
			// This historical comparison predates the author-credit check.
			priorReview, err := BulkEditionNeedsReview(result, row.title, row.date, nil)
			if err != nil {
				t.Fatal(err)
			}
			if priorReview != row.wantReview {
				t.Errorf("bulk review = %t, want %t", priorReview, row.wantReview)
			}
			hasISBN := row.isbn != ""
			exactVerifiedTitle := hasISBN && editionReviewTitleKey(row.title) == editionReviewTitleKey(result.Merged.Title)
			sparse := !hasISBN && publicationYear(row.date) == 0
			// Keep historical decisions fixed so changes to the title and year checks remain measurable.
			decisions := [...]struct{ review, editionFields bool }{
				{row.previousReview, true},
				{row.previousReview || !exactVerifiedTitle, true},
				{row.previousReview || hasISBN && !exactVerifiedTitle, exactVerifiedTitle},
				{row.previousReview || row.datedConflict, true},
				{priorReview, true},
				{priorReview || sparse, true},
			}
			for i, decision := range decisions {
				got := &policies[i].got
				if !decision.review {
					got.automatic++
				}
				switch {
				case !decision.review && row.wrongWork:
					got.wrongWork++
					if decision.editionFields {
						got.wrongEdition++
					}
				case decision.review && !row.wrongWork && hasISBN:
					got.deferredVerifiedISBN++
				case decision.review && !row.wrongWork:
					got.deferredISBNLess++
				}
			}
		})
	}
	for _, policy := range policies {
		t.Logf("%s: %+v", policy.name, policy.got)
		if policy.got != policy.want {
			t.Errorf("%s produced %+v, want %+v", policy.name, policy.got, policy.want)
		}
	}
}

// These scenarios use records separate from the Nightfall and Kindred cases
// that motivated the rule. The catalog omits identifiers and dates unless
// the scenario explicitly supplies an ISBN.
func TestBulkEditionReviewAuthorCreditHoldout(t *testing.T) {
	t.Parallel()

	uglyLittleBoy := BookMetadata{
		Title: "The Ugly Little Boy", Authors: []string{"Isaac Asimov", "Robert Silverberg"},
		ISBN13: "9780553561227", PublicationDate: "1993", PageCount: 387, GoogleID: "EatOPgAACAAJ",
		CoverURL: "https://books.google.com/books?id=EatOPgAACAAJ",
	}
	flowersForAlgernon := BookMetadata{
		Title: "Flowers for Algernon", Authors: []string{"Daniel Keyes"},
		ISBN13: "9780156030083", PublicationDate: "2004", GoogleID: "0kxQNdebNBoC",
		CoverURL: "https://books.google.com/books?id=0kxQNdebNBoC",
	}
	talisman := BookMetadata{
		Title: "The Talisman", Subtitle: "A Novel", Authors: []string{"Stephen King", "Peter Straub"},
		ISBN13: "9781501192272", PublicationDate: "2018-04-17", PageCount: 800, GoogleID: "61H6yQEACAAJ",
		CoverURL: "https://books.google.com/books?id=61H6yQEACAAJ",
	}
	cases := []struct {
		name, catalogTitle, isbn string
		catalogAuthors           []string
		candidate                BookMetadata
		wrongTarget, wantReview  bool
	}{
		{
			name: "The Ugly Little Boy short story", catalogTitle: "The Ugly Little Boy", catalogAuthors: []string{"Isaac Asimov"},
			candidate: uglyLittleBoy, wrongTarget: true, wantReview: true,
		},
		{
			name: "Flowers for Algernon short story", catalogTitle: "Flowers for Algernon", catalogAuthors: []string{"Daniel Keyes"},
			candidate: flowersForAlgernon, wrongTarget: true,
		},
		{
			name: "Flowers for Algernon novel", catalogTitle: "Flowers for Algernon", catalogAuthors: []string{"Daniel Keyes"},
			candidate: flowersForAlgernon,
		},
		{
			name: "The Talisman with one catalog credit", catalogTitle: "The Talisman", catalogAuthors: []string{"Stephen King"},
			candidate: talisman, wantReview: true,
		},
		{
			name: "The Talisman with both catalog credits", catalogTitle: "The Talisman", catalogAuthors: []string{"Stephen King", "Peter Straub"},
			candidate: talisman,
		},
		{
			name: "The Talisman with a verified ISBN", catalogTitle: "The Talisman", isbn: "9781501192272", catalogAuthors: []string{"Stephen King"},
			candidate: talisman,
		},
	}

	type outcomes struct {
		eligibleTargets, wrongTarget, wrongEditionFields, deferredISBNLess, deferredVerifiedISBN int
	}
	policies := []struct {
		name      string
		got, want outcomes
	}{
		{name: "previous bulk policy", want: outcomes{6, 2, 2, 0, 0}},
		{name: "work fields only without verified ISBN", want: outcomes{6, 2, 0, 0, 0}},
		{name: "require a verified ISBN", want: outcomes{1, 0, 0, 3, 0}},
		{name: "review additional author credit", want: outcomes{4, 1, 1, 1, 0}},
	}
	for _, row := range cases {
		t.Run(row.name, func(t *testing.T) {
			result, err := NewEnricher(matchingEvaluationProvider{"google", row.candidate}).Enrich(
				t.Context(), row.isbn, row.catalogTitle, row.catalogAuthors[0],
			)
			if err != nil {
				t.Fatal(err)
			}
			if result.NeedsISBNReview || result.TopConfidence < DefaultBulkConfidenceFloor {
				t.Fatalf("expected candidate to pass ISBN and confidence checks: %+v", result)
			}
			priorReview, err := BulkEditionNeedsReview(result, row.catalogTitle, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			review, err := BulkEditionNeedsReview(result, row.catalogTitle, "", func() (string, error) {
				if len(row.catalogAuthors) == 1 {
					return row.catalogAuthors[0], nil
				}
				return "", nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if review != row.wantReview {
				t.Errorf("bulk review = %t, want %t", review, row.wantReview)
			}
			verified := result.Sources[0].Candidates[0].Reason == ReasonISBN
			if verified != (row.isbn != "") {
				t.Fatalf("verified ISBN = %t, requested ISBN = %q", verified, row.isbn)
			}
			// These decisions model eligibility. They do not count changes
			// to catalog fields, which depend on the bulk apply strategy.
			for i, decision := range []struct{ review, editionFields bool }{
				{priorReview, true},
				{priorReview, verified},
				{priorReview || !verified, true},
				{review, true},
			} {
				got := &policies[i].got
				switch {
				case !decision.review:
					got.eligibleTargets++
					if row.wrongTarget {
						got.wrongTarget++
						if decision.editionFields {
							got.wrongEditionFields++
						}
					}
				case !row.wrongTarget && verified:
					got.deferredVerifiedISBN++
				case !row.wrongTarget:
					got.deferredISBNLess++
				}
			}
		})
	}
	for _, policy := range policies {
		t.Logf("%s: %+v", policy.name, policy.got)
		if policy.got != policy.want {
			t.Errorf("%s produced %+v, want %+v", policy.name, policy.got, policy.want)
		}
	}
}
