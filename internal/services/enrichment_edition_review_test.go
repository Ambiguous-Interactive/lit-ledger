package services

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestBulkEnrichmentEditionReview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		title      string
		authors    []string
		year       string
		floor      float64
		strategy   string
		noChanges  bool
		winner     metadata.Candidate
		competing  metadata.Candidate
		wantReview bool
	}{
		{
			name:       "title symbol changes the work",
			title:      "C++: The Complete Reference",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "C#: The Complete Reference"}},
			wantReview: true,
		},
		{
			name:       "verified contributors disagree on meaningful title symbol",
			title:      "C++",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "C++", ISBN13: "9780262046305"}, Reason: metadata.ReasonISBN},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "C#", ISBN13: "9780262046305"}, Reason: metadata.ReasonISBN, Confidence: 1},
			wantReview: true,
		},
		{
			name:       "verified contributors return unrelated titles for one ISBN",
			title:      "Pride and Prejudice",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "The Matrix", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		{
			name:      "verified contributors use an extended subtitle for the same work",
			title:     "Frankenstein",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Frankenstein", ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Frankenstein, or, The modern Prometheus: Penguin Classics", ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
		},
		{
			name:   "undated verified edition can retain a subtitle after an em dash",
			title:  "Frankenstein",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Frankenstein—or, The Modern Prometheus", ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
		},
		{
			name:       "spaced dash does not bypass the dated sequel check",
			title:      "Dune",
			year:       "1965",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Dune — Messiah", PublicationDate: "1969", ISBN13: "9780441172696"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		// Titles and dates come from DC's Batman (2016) catalog. The shared
		// ISBN deliberately simulates a provider assigning it to two issues.
		{
			name:  "verified ISBN points to another issue in the same series",
			title: "Batman #1",
			year:  "2016-06-15",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Batman #2", PublicationDate: "2016-07-06", Authors: []string{"Tom King"},
				ISBN13: "9780141439518", CoverURL: "https://example.com/batman-2.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "verified ISBN points to a conflicting issue with a series year",
			title: "Batman #1",
			year:  "2016-06-15",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Batman (2016-) #2", PublicationDate: "2016-07-06", Authors: []string{"Tom King"},
				ISBN13: "9780141439518", CoverURL: "https://example.com/batman-2.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "bestseller badge does not hide a conflicting qualified issue",
			title: "Batman #1",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Batman (2016-) #2, #1 New York Times Bestseller", ISBN13: "9780141439518",
				CoverURL: "https://example.com/batman-2.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "verified ISBN confirms the same issue with a series year",
			title: "Batman #1",
			year:  "2016-06-15",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Batman (2016-) # 1", PublicationDate: "2016-06-15", Authors: []string{"Tom King"},
				ISBN13: "9780141439518",
			}},
		},
		{
			name:  "verified ISBN points to the same number in a different run",
			title: "The Amazing Spider-Man (2015) #1",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title:  "The Amazing Spider-Man (2018) #1",
				ISBN13: "9780141439518", CoverURL: "https://example.com/spider-man-2018-1.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "verified ISBN points to a glyph half issue",
			title: "Hulk (1999) #1",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Hulk (1999) #½", ISBN13: "9780141439518", CoverURL: "https://example.com/hulk-half.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "verified ISBN points to a spaced half issue",
			title: "Hulk (1999) #1",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Hulk (1999) #1 / 2", ISBN13: "9780141439518", CoverURL: "https://example.com/hulk-half.jpg",
			}},
			wantReview: true,
		},
		{
			name:  "verified ISBN confirms a differently formatted half issue",
			title: "Hulk #½",
			year:  "1999",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Hulk #1 / 2", ISBN13: "9780141439518", PublicationDate: "2001",
			}},
		},
		{
			name:  "slash before a subtitle preserves conflicting issue evidence",
			title: "Hulk #2",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Hulk #1 / Dogs of War", ISBN13: "9780141439518",
			}},
			wantReview: true,
		},
		{
			name:  "a fractional collection range does not identify a single issue",
			title: "Hulk #1",
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "Hulk #1 / 2–#5", ISBN13: "9780141439518",
			}},
		},
		{
			name:       "verified contributors identify different issues",
			title:      "Batman 1",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman #1", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman# 2", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		{
			name:   "verified issue number formatting differs from catalog",
			title:  "Batman #1",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
		},
		{
			name:   "verified issue marker is attached to the title",
			title:  "Batman#1 Annual",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1 Annual", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
		},
		{
			name:   "attached issue marker has whitespace before the issue number",
			title:  "Batman# 1 Annual",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1 Annual", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
		},
		{
			name:       "a sequel shares the verified title prefix",
			title:      "Dune",
			year:       "1965",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Dune Messiah", PublicationDate: "1969", ISBN13: "9780441172696"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		{
			name:       "same year does not establish a shared work for a verified ISBN",
			title:      "Pride and Prejudice",
			year:       "2002",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "The Matrix", PublicationDate: "2002", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		{
			name:   "verified provider can omit the title",
			title:  "Frankenstein",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
		},
		{
			name:       "conflicting editions still require review when no fields would change",
			title:      "Dune",
			year:       "1965",
			noChanges:  true,
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Dune", PublicationDate: "2005"}},
			wantReview: true,
		},
		{
			name:       "attached language version retains its symbol",
			title:      "C#8 in a Nutshell",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "C 8 in a Nutshell", ISBN13: "9781492051138"}, Reason: metadata.ReasonISBN},
			wantReview: true,
		},
		{
			name:   "language versions may place whitespace after the symbol",
			title:  "C#8 in a Nutshell",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "C# 8 in a Nutshell", ISBN13: "9781492051138"}, Reason: metadata.ReasonISBN},
		},
		{
			name:      "delimited subtitle follows a comma within the work title",
			title:     "Washington, D.C.",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Washington, D.C.: A Guide", ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Washington, D.C.", ISBN13: "9780141439471"}, Reason: metadata.ReasonISBN},
		},
		{
			name:   "verified issue number has whitespace after marker",
			title:  "Batman # 1",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
		},
		{
			name:      "verified contributors format issue numbers differently",
			title:     "Batman 1",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman #1", ISBN13: "9780141439518"}, Reason: metadata.ReasonISBN},
		},
		{
			name:       "issue number formatting does not hide competing editions",
			title:      "Batman 1",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman 1", ISBN13: "9780141439518"}},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Batman #1", ISBN13: "9781904633013"}},
			wantReview: true,
		},
		{
			name:       "leading symbol changes the work",
			title:      "# Logic Workbook",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Logic Workbook"}},
			wantReview: true,
		},
		{
			name:   "embedded symbol does not conflate tokens",
			title:  "A+B",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "AB"}},
		},
		{
			name:       "catalog year conflicts with unverified candidate",
			title:      "Introduction to Algorithms",
			year:       "2009",
			strategy:   MergeStrategyConfidentOverwrite,
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", PublicationDate: "2022", ISBN13: "9780262046305"}},
			wantReview: true,
		},
		{
			name:   "candidate and catalog agree on year",
			title:  "Introduction to Algorithms",
			year:   "2022",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", PublicationDate: "2022-04-05", ISBN13: "9780262046305"}},
		},
		{
			name:   "catalog year range does not contradict candidate year",
			title:  "Introduction to Algorithms",
			year:   "1999-2000",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", PublicationDate: "2000"}},
		},
		{
			name:   "verified edition can correct year",
			title:  "Introduction to Algorithms",
			year:   "2009",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", PublicationDate: "2022", ISBN13: "9780262046305"}, Reason: metadata.ReasonISBN},
		},
		{
			name:  "reused ISBN points to another work",
			title: "The direct fluoroscopically guided approach to renal, thoracic, and skeletal lesions",
			year:  "1972",
			winner: metadata.Candidate{
				Metadata: metadata.BookMetadata{
					Title: "Angiocardiographic quantitation of ventricular volume, shape, and mass", PublicationDate: "1974", ISBN10: "0815199120",
				},
				Reason: metadata.ReasonISBN,
			},
			wantReview: true,
		},
		{
			name:       "competing edition claims",
			title:      "Introduction to Algorithms",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", ISBN13: "9780262046305"}},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", ISBN13: "9780262033848"}},
			wantReview: true,
			floor:      0.92,
		},
		{
			name:       "competing years with no catalog date",
			title:      "Pride and Prejudice",
			winner:     metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", ISBN13: "9780141439518", PublicationDate: "2002-12-31"}},
			competing:  metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", PublicationDate: "1917"}, Confidence: 0.8},
			wantReview: true,
		},
		{
			name:      "author words keep their order without a comma",
			title:     "Pride and Prejudice",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", Authors: []string{"Jane Austen"}, PublicationDate: "2002"}},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", Authors: []string{"Austen Jane"}, PublicationDate: "1917"}},
		},
		{
			name:      "two inverted authors keep their order",
			title:     "Pride and Prejudice",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", Authors: []string{"Austen, Jane"}, PublicationDate: "2002"}},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", Authors: []string{"Jane, Austen"}, PublicationDate: "1917"}},
		},
		{
			name:      "equivalent edition claims",
			title:     "Introduction to Algorithms",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", ISBN13: "9780262046305", PublicationDate: "2022"}},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Introduction to Algorithms", ISBN10: "026204630X", PublicationDate: "2021"}},
		},
		{
			name:      "work summary date is not an edition claim",
			title:     "Pride and Prejudice",
			winner:    metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", ISBN13: "9780141439518", PublicationDate: "2002-12-31"}},
			competing: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice", ISBN13: "9781904633013", PublicationDate: "1813", OpenLibraryID: "/works/OL14921850W"}},
		},
		{
			name:    "undated short story shares a title and first author with a later novel",
			title:   "Nightfall",
			authors: []string{"Isaac Asimov"},
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{
				Title: "Nightfall", Authors: []string{"Isaac Asimov", "Robert Silverberg"}, ISBN10: "0330314688",
				PublicationDate: "1991", CoverURL: "https://books.google.com/books?id=A6F8AAAACAAJ",
			}},
			wantReview: true,
		},
		{
			name:    "verified ISBN confirms a novel with an incomplete catalog author list",
			title:   "The Talisman",
			authors: []string{"Stephen King"},
			winner: metadata.Candidate{Reason: metadata.ReasonISBN, Metadata: metadata.BookMetadata{
				Title: "The Talisman", Authors: []string{"Stephen King", "Peter Straub"}, ISBN13: "9781501192272",
				PublicationDate: "2018-04-17",
			}},
		},
		{
			name:    "undated record credits both authors",
			title:   "The Talisman",
			authors: []string{"Stephen King", "Peter Straub"},
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{
				Title: "The Talisman", Authors: []string{"Stephen King", "Peter Straub"}, ISBN13: "9781501192272",
				PublicationDate: "2018-04-17",
			}},
		},
		{
			name:   "ISBN-less work can still enrich",
			title:  "Pride and Prejudice",
			winner: metadata.Candidate{Metadata: metadata.BookMetadata{Title: "Pride and Prejudice"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, database := newTestEnrichmentSvc(t)
			id := seedBlankBook(t, database, tc.title)
			var authorIDs []int64
			for _, name := range tc.authors {
				authorID, err := svc.authorRepo.Create(t.Context(), &models.Author{Name: name})
				if err != nil {
					t.Fatal(err)
				}
				authorIDs = append(authorIDs, authorID)
			}
			if len(authorIDs) > 0 {
				if err := svc.bookRepo.SetBookAuthors(t.Context(), id, authorIDs); err != nil {
					t.Fatal(err)
				}
			}
			if tc.year != "" {
				if _, err := database.Writer().ExecContext(t.Context(), "UPDATE books SET publication_date = ? WHERE id = ?", tc.year, id); err != nil {
					t.Fatal(err)
				}
			}
			winner := tc.winner
			winner.Confidence = 1
			if !tc.noChanges {
				winner.Metadata.Description = "A provider description"
			}
			if len(winner.Metadata.Authors) == 0 {
				winner.Metadata.Authors = []string{"Fixture author"}
			}
			result := &metadata.EnrichmentResult{
				Merged:              winner.Metadata,
				TopConfidence:       winner.Confidence,
				Sources:             []metadata.SourceResult{{Source: "google", Candidates: []metadata.Candidate{winner}}},
				ContributingByField: map[string]float64{"publicationDate": winner.Confidence},
			}
			if tc.competing.Metadata.Title != "" {
				competing := tc.competing
				if competing.Confidence == 0 {
					competing.Confidence = 0.9
				}
				if len(competing.Metadata.Authors) == 0 {
					competing.Metadata.Authors = winner.Metadata.Authors
				}
				result.Sources = append(result.Sources, metadata.SourceResult{Source: "loc", Candidates: []metadata.Candidate{competing}})
			}
			before, err := svc.bookRepo.GetByID(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			floor := tc.floor
			if floor == 0 {
				floor = metadata.DefaultBulkConfidenceFloor
			}
			strategy := tc.strategy
			if strategy == "" {
				strategy = MergeStrategyBlankWins
			}
			changed, err := svc.ApplyMergedToBook(t.Context(), id, result, BulkApplyPolicy{Floor: floor, Strategy: strategy})
			after, readErr := svc.bookRepo.GetByID(t.Context(), id)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.wantReview {
				if changed || !errors.Is(err, ErrConflictingEdition) || !reflect.DeepEqual(before, after) {
					t.Fatalf("want review with no catalog changes, changed = %v, error = %v, description = %q", changed, err, after.Description)
				}
			} else if !changed || err != nil || after.Description != winner.Metadata.Description {
				t.Fatalf("want applied description, changed = %v, error = %v, description = %q", changed, err, after.Description)
			}
			if after.CoverGeneration != before.CoverGeneration && tc.wantReview {
				t.Fatalf("review advanced the cover generation")
			}
		})
	}
}

func TestEnrichBookAndApply_UndatedAuthorCredits(t *testing.T) {
	t.Parallel()

	const isbn = "0330314688"
	for _, tc := range []struct {
		name, catalogISBN string
		wantReview        bool
	}{
		{name: "short story without ISBN", wantReview: true},
		{name: "verified novel", catalogISBN: isbn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			svc, database := newTestEnrichmentSvc(t)
			id := seedBlankBook(t, database, "Nightfall")
			authorID, err := svc.authorRepo.Create(ctx, &models.Author{Name: "Isaac Asimov"})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.bookRepo.SetBookAuthors(ctx, id, []int64{authorID}); err != nil {
				t.Fatal(err)
			}
			if tc.catalogISBN != "" {
				if _, err := svc.metadataRepo.CreateIdentifier(ctx, &models.Identifier{
					BookID: id, Type: "isbn10", Value: tc.catalogISBN,
				}); err != nil {
					t.Fatal(err)
				}
			}
			const description = "Provider description for the novel"
			svc.enricher = metadata.NewEnricher(stubMetadataProvider{name: "google", md: &metadata.BookMetadata{
				Title: "Nightfall", Authors: []string{"Isaac Asimov", "Robert Silverberg"},
				ISBN10: isbn, PublicationDate: "1991", Description: description,
				CoverURL: "https://books.google.com/books?id=A6F8AAAACAAJ",
			}})
			before, err := svc.bookRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			result, changed, applyErr := svc.EnrichBookAndApply(ctx, id, BulkApplyPolicy{Floor: metadata.DefaultBulkConfidenceFloor})
			if result == nil || result.TopConfidence < metadata.DefaultBulkConfidenceFloor {
				t.Fatalf("expected a fetched candidate above the floor, result = %+v, error = %v", result, applyErr)
			}
			after, err := svc.bookRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantReview {
				if changed || !errors.Is(applyErr, ErrConflictingEdition) || !reflect.DeepEqual(before, after) {
					t.Fatalf("want review with no catalog changes, changed = %v, error = %v, description = %q", changed, applyErr, after.Description)
				}
				return
			}
			if !changed || applyErr != nil || after.Description != description {
				t.Fatalf("want verified edition applied, changed = %v, error = %v, description = %q", changed, applyErr, after.Description)
			}
		})
	}
}
