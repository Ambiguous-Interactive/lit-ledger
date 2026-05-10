package metadata

import (
	"github.com/wallstop/lit-ledger/internal/metadata/querynorm"
)

// MaxCandidates caps the number of ranked candidates a title-search
// provider may return per call. Five is a balance between giving the
// candidate-picker UI enough material to disambiguate and keeping the
// payload small.
const MaxCandidates = 5

// DefaultBulkConfidenceFloor is the floor below which the bulk
// enrichment job worker treats a top candidate as "not safe to apply"
// and records the per-book audit row as Skipped. Mirrors the frontend's
// `CANDIDATE_CONFIDENCE_THRESHOLD` (web/src/lib/candidates.ts) so the
// per-book picker auto-expand and the bulk skip threshold agree on
// what counts as "low confidence". Operators can override the floor
// per-process via the `enrichment.bulk.confidence_floor` setting and
// per-job via the API request body.
const DefaultBulkConfidenceFloor = 0.85

// Candidate wraps one BookMetadata result with the provider's confidence
// in the match relative to the original query. Reason names the variant
// that produced the hit (see querynorm.QueryVariant.Label) — must be
// one of the Reason* constants below.
type Candidate struct {
	Metadata   BookMetadata `json:"metadata"`
	Confidence float64      `json:"confidence"`
	Reason     string       `json:"reason,omitempty"`
}

// Reason* are the closed set of Candidate.Reason values. They mirror
// querynorm.QueryVariant.Label one-for-one for the four cascade
// variants, plus ReasonISBN for ISBN-direct lookups (where no
// title-cascade applies). A unit test (TestReasonValues_Closed) asserts
// every Candidate.Reason set in the metadata package belongs to this
// enum, so a typo or stale literal can't escape into wire payloads.
const (
	ReasonOriginal           = "original"
	ReasonStrippedDecoration = "stripped-decoration"
	ReasonStrippedSubtitle   = "stripped-subtitle"
	ReasonNoAuthor           = "no-author"
	ReasonISBN               = "isbn"
)

// ReasonValues is the canonical iteration order of every legal
// Candidate.Reason value. Tests range over it; a contributor who adds a
// new Reason* constant MUST also add it to this slice.
var ReasonValues = []string{
	ReasonOriginal,
	ReasonStrippedDecoration,
	ReasonStrippedSubtitle,
	ReasonNoAuthor,
	ReasonISBN,
}

// Scoring weights, expressed as fractions of 1.0. Exported so the
// TestScoreCandidate_WeightsSumToOne / MaxAchievable invariants
// reference them by name and a maintainer who tweaks one weight is
// forced to keep the sum-to-one invariant explicit. Documented in the
// source-query-resilience skill.
const (
	WeightTitle         = 0.55
	WeightAuthor        = 0.25
	WeightISBNPresence  = 0.10
	WeightCoverPresence = 0.10
	emptyAuthorBonus    = 1.0 // when origAuthor is empty, the author term contributes its full weight
)

// titleWeight / authorWeight / isbnWeight / coverWeight kept as
// unexported aliases so existing callers in the same package don't
// churn — new callers should reference the Weight* exports.
const (
	titleWeight  = WeightTitle
	authorWeight = WeightAuthor
	isbnWeight   = WeightISBNPresence
	coverWeight  = WeightCoverPresence
)

// ScoreCandidate computes a [0,1] confidence given the original query
// title/author and the candidate metadata. Pure function: deterministic
// for the same inputs, no I/O. Weights:
//
//	0.55 * Jaccard(origTitle,  candidate.Title) on normalized tokens
//	0.25 * Jaccard(origAuthor, candidate.Authors[0]) on normalized tokens
//	     (when origAuthor=="", this term contributes 1.0 — we don't
//	     penalize a candidate for matching a query that named no author)
//	0.10 if the candidate has any ISBN10 or ISBN13
//	0.10 if the candidate has a cover URL
//
// A nil md is treated as a zero-information candidate and scores 0.
func ScoreCandidate(origTitle, origAuthor string, md *BookMetadata) float64 {
	if md == nil {
		return 0
	}

	titleScore := jaccardTokens(
		querynorm.NormalizeForCompare(origTitle),
		querynorm.NormalizeForCompare(md.Title),
	)

	var authorScore float64
	if origAuthor == "" {
		authorScore = emptyAuthorBonus
	} else {
		var candAuthor string
		if len(md.Authors) > 0 {
			candAuthor = md.Authors[0]
		}
		authorScore = jaccardTokens(
			querynorm.NormalizeForCompare(origAuthor),
			querynorm.NormalizeForCompare(candAuthor),
		)
	}

	score := titleWeight*titleScore + authorWeight*authorScore
	if md.ISBN10 != "" || md.ISBN13 != "" {
		score += isbnWeight
	}
	if md.CoverURL != "" {
		score += coverWeight
	}

	return score
}

// jaccardTokens returns |A∩B|/|A∪B|. Both empty → 0 (no signal). Token
// comparison is exact: callers must normalize beforehand.
func jaccardTokens(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	aSet := make(map[string]struct{}, len(a))
	for _, t := range a {
		aSet[t] = struct{}{}
	}
	bSet := make(map[string]struct{}, len(b))
	for _, t := range b {
		bSet[t] = struct{}{}
	}
	intersect := 0
	for t := range aSet {
		if _, ok := bSet[t]; ok {
			intersect++
		}
	}
	union := len(aSet) + len(bSet) - intersect
	if union == 0 {
		return 0
	}
	return float64(intersect) / float64(union)
}
