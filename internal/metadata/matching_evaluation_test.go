package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type matchingEvaluationCase struct {
	ID            string
	Script        string
	SameWork      *bool
	SameEdition   *bool
	RequestedISBN string
	Records       []matchingEvaluationRecord
}

type matchingEvaluationRecord struct {
	Source   string
	Metadata BookMetadata
}

// Check adapter output before injecting neutral contribution markers.
func hasMatchingEvaluationProviderShape(record matchingEvaluationRecord, requestedISBN string) bool {
	md := record.Metadata
	switch record.Source {
	case "loc":
		return reflect.DeepEqual(md, BookMetadata{
			Title:           md.Title,
			Authors:         md.Authors,
			PublicationDate: md.PublicationDate,
			Description:     md.Description,
			LCCN:            md.LCCN,
		})
	case "google":
		return md.OpenLibraryID == "" && md.LCCN == "" && md.OCLC == "" && len(md.Publishers) <= 1
	case "openlibrary":
		if md.GoogleID != "" || md.LCCN != "" || md.OCLC != "" || md.Subtitle != "" || md.Language != "" {
			return false
		}
		if requestedISBN != "" {
			if !openLibraryEditionKeyPattern.MatchString(md.OpenLibraryID) || len(md.Authors) != 0 {
				return false
			}
			if md.ISBN10 == "" && md.ISBN13 == "" {
				return md.CoverURL == ""
			}
			isbn10, isbn13 := metadataISBNs(md)
			requested10, requested13 := normalizeISBN(requestedISBN)
			return isbn10 == md.ISBN10 && isbn13 == md.ISBN13 && verifiesRequestedISBN(md, requestedISBN) &&
				(requested10 != "" && isbn10 == requested10 || requested13 != "" && isbn13 == requested13) &&
				md.CoverURL == fmt.Sprintf(openLibraryCoverURL, requestedISBN)
		}
		year, err := strconv.Atoi(md.PublicationDate)
		return strings.HasPrefix(md.OpenLibraryID, "/works/") && md.Description == "" &&
			(md.PublicationDate == "" || err == nil && year > 0 && strconv.Itoa(year) == md.PublicationDate)
	default:
		return false
	}
}

type matchingEvaluationProvider struct {
	source   string
	metadata BookMetadata
}

func (p matchingEvaluationProvider) Name() string { return p.source }

func (p matchingEvaluationProvider) SearchByISBN(context.Context, string) (*BookMetadata, string, error) {
	return &p.metadata, "", nil
}

func (p matchingEvaluationProvider) SearchByTitle(_ context.Context, title, author string) ([]Candidate, string, error) {
	return []Candidate{{
		Metadata:   p.metadata,
		Confidence: ScoreCandidate(title, author, &p.metadata),
		Reason:     ReasonOriginal,
	}}, "", nil
}

type matchingEvaluationObservation struct {
	ID              string            `json:"id"`
	Keys            [2]string         `json:"keys"`
	Result          *EnrichmentResult `json:"result"`
	ISBNReview      bool              `json:"isbnReview"`
	BulkCombined    bool              `json:"bulkCombined"`
	BulkEditionFill bool              `json:"bulkEditionFill"`
}

// TestMetadataMatchingEvaluation supplies the production merger and scorer
// results to scripts/evaluate-metadata-matching.mjs without querying providers.
func TestMetadataMatchingEvaluation(t *testing.T) {
	data, err := os.ReadFile("../../testdata/metadata-matching-evaluation.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Calibration []matchingEvaluationCase
		Holdout     []matchingEvaluationCase
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Calibration) == 0 || len(cases.Holdout) == 0 {
		t.Fatal("the evaluation needs separate calibration and holdout cases")
	}
	seen := make(map[string]bool)
	observations := make([]matchingEvaluationObservation, 0, len(cases.Holdout))
	for _, tc := range append(cases.Calibration, cases.Holdout...) {
		if tc.ID == "" || seen[tc.ID] || tc.Script == "" || tc.SameWork == nil || tc.SameEdition == nil ||
			*tc.SameEdition && !*tc.SameWork ||
			len(tc.Records) != 2 || tc.Records[0].Source == "" || tc.Records[1].Source == "" ||
			tc.Records[0].Source == tc.Records[1].Source {
			t.Fatalf("invalid labeled pair %q", tc.ID)
		}
		for _, record := range tc.Records {
			if !hasMatchingEvaluationProviderShape(record, tc.RequestedISBN) {
				t.Fatalf("%s: invalid %s adapter output shape", tc.ID, record.Source)
			}
		}
		seen[tc.ID] = true
		left, right := tc.Records[0].Metadata, tc.Records[1].Metadata
		if left.Title == "" || right.Title == "" || len(left.Authors) != 1 || len(right.Authors) > 1 {
			t.Fatalf("invalid sample title or author in %q", tc.ID)
		}

		// Distinct neutral markers reveal which source contributed to the merge.
		// They do not affect scoring, which uses the first author, or identity.
		left.Authors = append(left.Authors, "Evaluation second contributor")
		right.Categories = []string{"Evaluation subject"}
		left.LCCN, right.OCLC = "evaluation-left", "evaluation-right"
		result, err := NewEnricher(
			matchingEvaluationProvider{tc.Records[0].Source, left},
			matchingEvaluationProvider{tc.Records[1].Source, right},
		).Enrich(t.Context(), tc.RequestedISBN, left.Title, left.Authors[0])
		if err != nil {
			t.Fatalf("%s: enriching: %v", tc.ID, err)
		}
		observations = append(observations, matchingEvaluationObservation{
			ID: tc.ID,
			Keys: [2]string{
				DedupKeyForCandidate(result.Sources[0].Candidates[0]),
				DedupKeyForCandidate(result.Sources[1].Candidates[0]),
			},
			Result:          result,
			ISBNReview:      result.NeedsISBNReview,
			BulkCombined:    len(result.ContributingSources) == 2,
			BulkEditionFill: result.Merged.LCCN != "" && result.Merged.OCLC != "",
		})
	}
	report, err := json.Marshal(struct {
		Go            string                          `json:"go"`
		Unicode       string                          `json:"unicode"`
		Normalization string                          `json:"normalization"`
		BulkFloor     float64                         `json:"bulkFloor"`
		Observations  []matchingEvaluationObservation `json:"observations"`
	}{runtime.Version(), unicode.Version, norm.Version, DefaultBulkConfidenceFloor, observations})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("matching-evaluation: %s", report)
}
