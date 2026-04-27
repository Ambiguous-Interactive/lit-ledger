package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ApplyMergedToBook applies the merged metadata from the most recent
// enrichment of `bookID` onto the book row, mirroring the field-merge
// rules the EnrichmentPanel UI uses on the per-field "Apply to Book"
// path. It is the bulk-enrichment counterpart to the per-book
// EnrichmentPanel apply: the bulk job cannot show a per-field source
// picker for hundreds of books, so it falls back to the merged result
// (first non-empty per field), which is also the EnrichmentPanel's
// default selection.
//
// Auto-apply trade-off (documented in
// `.llm/skills/enrichment-jobs.md`): bulk apply uses merged defaults;
// the per-book EnrichmentPanel still lets users cherry-pick per-field
// sources. Operators who need per-field control should run individual
// enrichments after the bulk pass.
//
// Field merge rules — mirror `defaultSelectionForField` in
// `web/src/lib/enrichment.ts`:
//
//   - Skip if the book already has a value for the field. The merged
//     result is a fallback, not an overwrite. This preserves curated
//     values exactly as the per-book panel's "Keep current" default
//     does.
//   - Skip if the merged value is empty / zero / whitespace.
//   - For coverUrl, route through services.RouteCoverFields so a URL
//     value lands on coverImageUrl and a path value on coverImagePath
//     (mirror of the frontend `routeCoverValue` helper used by the
//     per-book apply path; see services/cover_routing.go).
//
// Returns changed=true when the book row was actually mutated, false
// (no error) when no merged result exists OR every field is a no-op.
func (s *EnrichmentService) ApplyMergedToBook(ctx context.Context, bookID int64, result *metadata.EnrichmentResult) (bool, error) {
	if result == nil {
		return false, nil
	}
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return false, fmt.Errorf("apply merged to book %d: fetch: %w", bookID, err)
	}

	merged := result.Merged
	changed := false

	// Scalar string fields. The "blank wins" rule (skip when the book
	// already has a value) preserves curated data — exactly the
	// EnrichmentPanel's "Keep current" default for already-populated
	// fields.
	if strings.TrimSpace(book.Title) == "" && strings.TrimSpace(merged.Title) != "" {
		book.Title = merged.Title
		changed = true
	}
	if strings.TrimSpace(book.Subtitle) == "" && strings.TrimSpace(merged.Subtitle) != "" {
		book.Subtitle = merged.Subtitle
		changed = true
	}
	if strings.TrimSpace(book.Description) == "" && strings.TrimSpace(merged.Description) != "" {
		book.Description = merged.Description
		changed = true
	}
	if strings.TrimSpace(book.Language) == "" && strings.TrimSpace(merged.Language) != "" {
		book.Language = merged.Language
		changed = true
	}
	if strings.TrimSpace(book.PublicationDate) == "" && strings.TrimSpace(merged.PublicationDate) != "" {
		book.PublicationDate = merged.PublicationDate
		changed = true
	}
	if book.PageCount == 0 && merged.PageCount > 0 {
		book.PageCount = merged.PageCount
		changed = true
	}

	// Cover routing mirrors the EnrichmentPanel apply: a single
	// `coverUrl` metadata field splits across coverImageUrl (URL-shaped)
	// vs coverImagePath (everything else). Skip when the book already
	// has either column populated — same "blank wins" rule.
	if strings.TrimSpace(book.CoverImageURL) == "" &&
		strings.TrimSpace(book.CoverImagePath) == "" &&
		strings.TrimSpace(merged.CoverURL) != "" {
		// Stage the candidate on the path column and let RouteCoverFields
		// promote it to the URL column when URL-shaped. Pass both update
		// pointers so the helper takes its non-nil branch — the same
		// shape the API handler uses on the explicit "user picked a
		// cover" branch.
		coverValue := merged.CoverURL
		emptyURL := ""
		book.CoverImagePath = coverValue
		RouteCoverFields(book, CoverFieldUpdate{
			CoverImageURL:  &emptyURL,
			CoverImagePath: &coverValue,
		})
		changed = true
	}

	if !changed {
		return false, nil
	}
	if err := s.bookRepo.Update(ctx, book); err != nil {
		return false, fmt.Errorf("apply merged to book %d: update: %w", bookID, err)
	}
	return true, nil
}

// EnrichBookAndApply runs the per-book enrichment AND then applies
// the merged result to the book row. Used by the bulk job worker so a
// successful bulk enrichment actually updates the books rows
// (otherwise users see "succeeded" in the job audit but their library
// is unchanged). Returns the inner enrichment error verbatim when
// EnrichBook fails; an apply-step failure is wrapped distinctly so
// the job's per-book row reflects "fetch succeeded but apply failed"
// rather than masking the apply error as an enrichment error.
//
// Lives on the service so the wiring goes through one entry point —
// the bulk job's per-book goroutine calls this and records
// success/failure based on the single returned error. The
// metadata.EnrichmentResult is dropped after apply (the per-source
// raw_data rows already landed during EnrichBook); we only need it
// in-memory long enough to merge and write the book row.
//
// `_ = result` is unused at the caller, but exposing it via the
// signature is deliberate — a future refactor that surfaces per-job
// merge stats can read the in-memory result without re-fetching.
func (s *EnrichmentService) EnrichBookAndApply(ctx context.Context, bookID int64) (*metadata.EnrichmentResult, bool, error) {
	result, err := s.EnrichBook(ctx, bookID)
	if err != nil {
		return nil, false, err
	}
	changed, applyErr := s.ApplyMergedToBook(ctx, bookID, result)
	if applyErr != nil {
		return result, false, applyErr
	}
	return result, changed, nil
}

// Compile-time check: book repo's Update accepts *models.Book and
// returns error. If the signature ever changes, this assertion line
// is the breakpoint that points the next reader at this file.
var _ = func(s *EnrichmentService, ctx context.Context, b *models.Book) error {
	return s.bookRepo.Update(ctx, b)
}
