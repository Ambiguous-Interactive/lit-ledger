package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ErrBelowConfidenceFloor is returned by [EnrichmentService.ApplyMergedToBook]
// when the result's TopConfidence is below the policy floor (and the
// floor is greater than zero). The bulk job worker maps this sentinel
// to a Skipped per-book audit row so operators see "this book was
// reached but the candidate quality did not meet the floor" rather
// than a misleading generic failure.
var ErrBelowConfidenceFloor = errors.New("enrichment: top candidate confidence below configured floor")

// ErrUnverifiedISBN identifies an ISBN lookup whose candidates require manual review.
var ErrUnverifiedISBN = errors.New("enrichment: no provider verified the requested ISBN")

// ErrConflictingEdition identifies a bulk result that requires edition review.
var ErrConflictingEdition = errors.New("conflicting edition evidence requires review on the book")

// LowConfidenceSkipReasonPrefix is the literal prefix the bulk job
// worker uses when recording a per-book skip caused by
// [ErrBelowConfidenceFloor]. Tests assert on this prefix; production
// log scrapers can also key off it.
const LowConfidenceSkipReasonPrefix = "low-confidence:"

// ApplyMergedToBook applies the merged metadata from the most recent
// enrichment of `bookID` onto the book row, mirroring the field-merge
// rules the EnrichmentPanel UI uses on the per-field "Apply to Book"
// path. It is the bulk-enrichment counterpart to the per-book
// EnrichmentPanel apply: the bulk job cannot show a per-field source
// picker for hundreds of books, so it falls back to the merged result
// (first non-empty per field), which is also the EnrichmentPanel's
// default selection.
//
// Policy controls the per-job behavior. policy.Floor (when > 0) is the
// confidence floor below which the apply is rejected with
// [ErrBelowConfidenceFloor] before any book mutation; policy.Strategy
// is one of [MergeStrategyBlankWins] (fill blanks only) or
// [MergeStrategyConfidentOverwrite] (replace curated values when the
// per-field contributor's confidence is at or above the floor).
//
// Auto-apply trade-off (documented in
// `.llm/skills/enrichment-jobs/SKILL.md`): bulk apply uses merged defaults;
// the per-book EnrichmentPanel still lets users cherry-pick per-field
// sources. Operators who need per-field control should run individual
// enrichments after the bulk pass.
//
// Returns changed=true when the book row was actually mutated, false
// (no error) when no merged result exists OR every field is a no-op.
// Returns (false, ErrBelowConfidenceFloor) when the policy floor
// rejects the apply, or a review sentinel if the ISBN is unverified or
// the candidates present conflicting edition evidence.
func (s *EnrichmentService) ApplyMergedToBook(ctx context.Context, bookID int64, result *metadata.EnrichmentResult, policy BulkApplyPolicy) (bool, error) {
	if result == nil {
		return false, nil
	}
	if result.NeedsISBNReview {
		return false, ErrUnverifiedISBN
	}
	if policy.Floor > 0 && result.TopConfidence < policy.Floor {
		return false, ErrBelowConfidenceFloor
	}
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return false, fmt.Errorf("apply merged to book %d: fetch: %w", bookID, err)
	}
	needsReview, err := metadata.BulkEditionNeedsReview(result, book.Title, book.PublicationDate, func() (string, error) {
		return s.soleCatalogAuthor(ctx, bookID)
	})
	if err != nil {
		return false, err
	}
	if needsReview {
		return false, ErrConflictingEdition
	}
	coverPath, coverURL := book.CoverImagePath, book.CoverImageURL

	merged := result.Merged

	// fieldConfident reports whether policy.Strategy permits overwriting
	// a non-empty book value for fieldTag. Under blank-wins this is
	// always false; under confident-overwrite it requires the
	// contributing candidate's per-field confidence (tracked in
	// result.ContributingByField) to meet the policy floor. Floor=0
	// disables both the upfront skip AND per-field overwrites because
	// "any candidate is good enough" implicitly removes the quality
	// bar that distinguishes "trust this enrichment" from "fall back
	// to fill-blanks".
	fieldConfident := func(fieldTag string) bool {
		if policy.Strategy != MergeStrategyConfidentOverwrite {
			return false
		}
		if policy.Floor <= 0 {
			return false
		}
		conf, ok := result.ContributingByField[fieldTag]
		return ok && conf >= policy.Floor
	}

	hasCover := strings.TrimSpace(coverURL) != "" || strings.TrimSpace(coverPath) != ""
	applyCover := strings.TrimSpace(merged.CoverURL) != "" && (!hasCover || fieldConfident("coverUrl"))
	if applyCover {
		coverValue := merged.CoverURL
		emptyURL := ""
		// Preserve a curated remote cover when applying a local cover path.
		if isURLShapedForCover(coverValue) {
			book.CoverImageURL = ""
		}
		book.CoverImagePath = coverValue
		RouteCoverFields(book, CoverFieldUpdate{
			CoverImageURL:  &emptyURL,
			CoverImagePath: &coverValue,
		})
	}
	coverChanged := book.CoverImagePath != coverPath || book.CoverImageURL != coverURL
	if coverChanged {
		needsReview, err := metadata.BulkCoverNeedsReview(result, book.Title, func() ([]string, error) {
			return s.catalogCoauthors(ctx, bookID)
		})
		if err != nil {
			return false, err
		}
		if needsReview {
			return false, ErrConflictingEdition
		}
	}
	changed := applyCover

	// applyString consolidates the "blank wins, with optional confident
	// overwrite" pattern for scalar string fields.
	applyString := func(dst *string, src, fieldTag string) {
		if strings.TrimSpace(src) == "" {
			return
		}
		if strings.TrimSpace(*dst) == "" {
			*dst = src
			changed = true
			return
		}
		if fieldConfident(fieldTag) && *dst != src {
			*dst = src
			changed = true
		}
	}

	applyString(&book.Title, merged.Title, "title")
	applyString(&book.Subtitle, merged.Subtitle, "subtitle")
	applyString(&book.Description, merged.Description, "description")
	applyString(&book.Language, merged.Language, "language")
	applyString(&book.PublicationDate, merged.PublicationDate, "publicationDate")

	if merged.PageCount > 0 {
		switch {
		case book.PageCount == 0:
			book.PageCount = merged.PageCount
			changed = true
		case fieldConfident("pageCount") && book.PageCount != merged.PageCount:
			book.PageCount = merged.PageCount
			changed = true
		}
	}

	// Cover generation is bumped for accepted results, even on no-op
	// merges where every field would be a wash. The bump is the
	// cache-bust signal the frontend cover URL bakes into
	// `?v=${updatedAt}.${gen}`. Without it a no-op apply leaves the
	// browser serving the stale cover for up to an hour
	// (`Cache-Control: private, max-age=3600` on /api/books/{id}/cover).
	// When the row also changed, the bump shares a transaction with the
	// row update so a tx rollback rolls both back. When the row did not
	// change, the bump runs as a single statement against the writer
	// pool — it is the only write we want to land in that case.
	if !changed {
		if err := s.bookRepo.BumpCoverGeneration(ctx, nil, bookID); err != nil {
			return false, fmt.Errorf("apply merged to book %d: bump cover_generation: %w", bookID, err)
		}
		return false, nil
	}
	// Keep classification changes committed since this enrichment read.
	book.MediaType = ""
	update := s.bookRepo.UpdateMetadataInTx
	if coverChanged {
		update = s.bookRepo.UpdateInTx
	}
	if err := s.bookRepo.WithTxWriter(ctx, func(tx *sql.Tx) error {
		if err := update(ctx, tx, book); err != nil {
			return fmt.Errorf("update: %w", err)
		}
		if err := s.bookRepo.BumpCoverGeneration(ctx, tx, bookID); err != nil {
			return fmt.Errorf("bump cover_generation: %w", err)
		}
		return nil
	}); err != nil {
		return false, fmt.Errorf("apply merged to book %d: %w", bookID, err)
	}
	s.publishBookUpdated(ctx, bookID)
	return true, nil
}

func (s *EnrichmentService) catalogAuthorIDs(ctx context.Context, bookID int64) ([]int64, error) {
	links, err := s.bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching author links for book %d: %w", bookID, err)
	}
	var ids []int64
	for _, link := range links {
		if link.Role == "author" {
			ids = append(ids, link.AuthorID)
		}
	}
	return ids, nil
}

func (s *EnrichmentService) soleCatalogAuthor(ctx context.Context, bookID int64) (string, error) {
	ids, err := s.catalogAuthorIDs(ctx, bookID)
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", nil
	}
	author, err := s.authorRepo.GetByID(ctx, ids[0])
	if err != nil {
		return "", fmt.Errorf("fetching sole author for book %d: %w", bookID, err)
	}
	return author.Name, nil
}

func (s *EnrichmentService) catalogCoauthors(ctx context.Context, bookID int64) ([]string, error) {
	ids, err := s.catalogAuthorIDs(ctx, bookID)
	if err != nil || len(ids) < 2 {
		return nil, err
	}
	authors, err := s.authorRepo.ListByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("fetching coauthors for book %d: %w", bookID, err)
	}
	names := make([]string, 0, len(authors))
	for _, author := range authors {
		names = append(names, author.Name)
	}
	return names, nil
}

// EnrichBookAndApply runs the per-book enrichment AND then applies the
// merged result to the book row using the supplied policy. Used by the
// bulk job worker so a successful bulk enrichment actually updates the
// books rows (otherwise users see "succeeded" in the job audit but
// their library is unchanged). Returns the inner enrichment error
// verbatim when EnrichBook fails; an apply-step failure surfaces
// distinctly so the job's per-book row reflects "fetch succeeded but
// apply failed" rather than masking the apply error as an enrichment
// error.
//
// The policy is supplied by the caller (cached at job start by the
// worker) so a single bulk job uses one consistent policy across every
// book even when an operator edits the underlying setting mid-run.
// Callers that previously relied on the implicit "blank-wins, no
// floor" defaults can pass the zero value [BulkApplyPolicy]{} —
// Floor=0 disables the floor check.
func (s *EnrichmentService) EnrichBookAndApply(ctx context.Context, bookID int64, policy BulkApplyPolicy) (*metadata.EnrichmentResult, bool, error) {
	result, err := s.EnrichBook(ctx, bookID)
	if err != nil {
		return nil, false, err
	}
	changed, applyErr := s.ApplyMergedToBook(ctx, bookID, result, policy)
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
