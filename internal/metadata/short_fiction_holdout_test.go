package metadata

import "testing"

// TestBulkEditionReviewShortFictionHoldout compares catalog projections using
// bibliographic records cited in the metadata matching evaluation.
func TestBulkEditionReviewShortFictionHoldout(t *testing.T) {
	t.Parallel()

	type outcome struct {
		eligible, wrongTargets, correctISBNLessDeferred, verifiedRetained int
	}
	var sparse, dated, reviewKnown, reviewAll outcome
	record := func(outcome *outcome, review, wrongTarget, verified bool) {
		switch {
		case review && !wrongTarget && !verified:
			outcome.correctISBNLessDeferred++
		case !review:
			outcome.eligible++
			if wrongTarget {
				outcome.wrongTargets++
			}
			if verified {
				outcome.verifiedRetained++
			}
		}
	}

	run := func(t *testing.T, candidate BookMetadata, date, isbn string, wrongTarget, knownCollision, wantReview bool) {
		t.Helper()
		title, author := candidate.Title, candidate.Authors[0]
		result, err := NewEnricher(matchingEvaluationProvider{"google", candidate}).Enrich(t.Context(), isbn, title, author)
		if err != nil {
			t.Fatal(err)
		}
		if result.NeedsISBNReview || result.TopConfidence < DefaultBulkConfidenceFloor {
			t.Fatalf("candidate did not pass production ISBN and confidence checks: %+v", result)
		}
		verified := result.Sources[0].Candidates[0].Reason == ReasonISBN
		if verified != (isbn != "") {
			t.Fatalf("verified ISBN = %t for input ISBN %q", verified, isbn)
		}
		authorCredit := func() (string, error) { return author, nil }
		withoutDate, err := BulkEditionNeedsReview(result, title, "", authorCredit)
		if err != nil {
			t.Fatal(err)
		}
		withDate, err := BulkEditionNeedsReview(result, title, date, authorCredit)
		if err != nil {
			t.Fatal(err)
		}
		if withoutDate || withDate != wantReview {
			t.Errorf("review = %t without date, %t with date %q; want false and %t", withoutDate, withDate, date, wantReview)
		}
		isSparse := !verified && date == ""
		record(&sparse, withoutDate, wrongTarget, verified)
		record(&dated, withDate, wrongTarget, verified)
		record(&reviewKnown, withDate || isSparse && knownCollision, wrongTarget, verified)
		record(&reviewAll, withDate || isSparse, wrongTarget, verified)
		t.Logf("confidence %.2f, verified %t, review with date %q: %t (without date: %t)",
			result.TopConfidence, verified, date, withDate, withoutDate)
	}

	pairs := []struct {
		novel                     BookMetadata
		shortYear, firstNovelYear string
	}{
		{
			novel: BookMetadata{
				Title: "Flowers for Algernon", Authors: []string{"Daniel Keyes"},
				ISBN13: "9780156030083", PublicationDate: "2004", PageCount: 311,
				CoverURL: "https://books.google.com/books?id=0kxQNdebNBoC",
			},
			shortYear: "1959", firstNovelYear: "1966",
		},
		{
			novel: BookMetadata{
				Title: "Ender's Game", Authors: []string{"Orson Scott Card"},
				ISBN13: "9780312932084", PublicationDate: "1991-08-15", PageCount: 256,
				CoverURL: "https://mpd-biblio-covers.imgix.net/9780312932084.jpg",
			},
			shortYear: "1977", firstNovelYear: "1985",
		},
	}
	for _, pair := range pairs {
		t.Run(pair.novel.Title, func(t *testing.T) {
			for _, row := range []struct {
				name, date, isbn        string
				wrongTarget, wantReview bool
			}{
				{name: "sparse short fiction", wrongTarget: true},
				{name: "sparse novel"},
				{name: "dated short fiction", date: pair.shortYear, wrongTarget: true, wantReview: true},
				{name: "same edition with date", date: pair.novel.PublicationDate},
				{name: "novel with original work year", date: pair.firstNovelYear, wantReview: true},
				{name: "verified edition with original work year", date: pair.firstNovelYear, isbn: pair.novel.ISBN13},
			} {
				t.Run(row.name, func(t *testing.T) {
					run(t, pair.novel, row.date, row.isbn, row.wrongTarget, true, row.wantReview)
				})
			}
		})
	}
	t.Run("unrelated sparse title", func(t *testing.T) {
		run(t, BookMetadata{
			Title: "Kindred", Authors: []string{"Octavia Butler"},
			ISBN13: "9780807083697", PublicationDate: "2004-02-01", PageCount: 288,
			CoverURL: "https://books.google.com/books?id=3LNKEAAAQBAJ",
		}, "", "", false, false, false)
	})

	for _, policy := range []struct {
		name      string
		got, want outcome
	}{
		{"omit dates", sparse, outcome{13, 4, 0, 2}},
		{"retain dates", dated, outcome{9, 2, 2, 2}},
		{"retain dates and review known sparse collisions", reviewKnown, outcome{5, 0, 4, 2}},
		{"retain dates and review all sparse records", reviewAll, outcome{4, 0, 5, 2}},
	} {
		t.Logf("%s: %+v", policy.name, policy.got)
		if policy.got != policy.want {
			t.Errorf("%s: got %+v, want %+v", policy.name, policy.got, policy.want)
		}
	}
}
