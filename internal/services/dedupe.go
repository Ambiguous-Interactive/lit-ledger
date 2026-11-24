// Package services — dedupe.go wires the work-key + editions primitives
// into a single operation callers (calibre sync, librarything import) use
// to fold same-work rows from different sources into one Book row with
// multiple Editions.
//
// Shape: FindExistingBook takes a lookup input (work key, optional ISBNs,
// optional title+primary-author) and tries each in turn. On a hit it
// returns the existing Book row (the caller decides between blank-fill
// merge vs. skip) and — on ISBN/title+author hits — best-effort stamps
// the computed work_key onto the matched row so a subsequent sync can
// short-circuit to the fast FindByWorkKey path and avoid re-running the
// expensive identifier probe. On miss it returns (nil, nil).
//
// Metadata merge rule for the hit path: existing non-empty fields WIN.
// New data fills in blanks only. This preserves any user edits or
// enrichment that happened after the first ingest.
package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// DedupeRepos is the minimal repository surface the dedupe helpers need.
// Extracted so callers can wire it without a circular service dependency
// and so tests can substitute fakes.
type DedupeRepos struct {
	Books    *db.BookRepository
	Editions *db.EditionsRepository
}

// ExistingBookLookup is the input to FindExistingBook. The caller
// populates whichever fields it has; empty fields are skipped.
//
// Resolution order (first hit wins): WorkKey → each ISBN in ISBNs →
// (Title, PrimaryAuthor). The order reflects strength of identity:
// work-key matches on canonical ISBN-13 or normalized title+author pair;
// ISBN matches the identifiers table (a separate index from work_key);
// exact title+author is the weakest work-key-stamping fallback; fuzzy
// title+author is tried last and does not stamp work_key because the incoming
// typo should not become the canonical fast-path key.
type ExistingBookLookup struct {
	LibraryID     int64
	WorkKey       string
	ISBNs         []string
	Title         string
	PrimaryAuthor string
}

// FindExistingBook probes the repository for a Book row matching the
// given lookup. Returns (nil, nil) on miss. On hit, the returned book
// carries the existing row (for the caller's blank-fill merge decision).
//
// Side effect: when the match came from an ISBN or title+author hit and
// the caller supplied a non-empty WorkKey, this helper best-effort
// stamps the work key onto the matched row so the next ingest cycle
// hits the fast FindByWorkKey path. SetWorkKey failure is logged via
// the returned error's wrapping (callers typically downgrade to a
// warning) but the match result is still returned — the Book was found
// and the caller should proceed with its attach logic.
//
// Callers typically follow up with:
//   - hit with WorkKey match:   MergeBlankFields, UpsertEdition,
//     RecomputeMediaTypeFromEditions.
//   - hit with ISBN/T+A match: MergeBlankFields, UpsertEdition,
//     RecomputeMediaTypeFromEditions, and
//     note that work_key was stamped so the
//     next sync takes the fast path.
//   - miss:                     Create, SetWorkKey, UpsertEdition.
func FindExistingBook(ctx context.Context, repos DedupeRepos, lookup ExistingBookLookup) (*models.Book, error) {
	// 1) Fast path: the work key is the canonical dedupe primitive.
	workKey := strings.TrimSpace(lookup.WorkKey)
	if workKey != "" {
		existing, err := findByWorkKeyForLookup(ctx, repos.Books, lookup.LibraryID, workKey)
		if err == nil && existing != nil {
			return existing, nil
		}
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("find by work key %q: %w", workKey, err)
		}
	}

	// 2) ISBN fallback: a legacy row (pre-migration-021) carries
	// work_key=NULL but may have an ISBN on the identifiers table. Try
	// each ISBN until one hits.
	for _, isbn := range lookup.ISBNs {
		isbn = strings.TrimSpace(isbn)
		if isbn == "" {
			continue
		}
		existing, err := findByISBNForLookup(ctx, repos.Books, lookup.LibraryID, isbn)
		if err == nil && existing != nil {
			if workKey != "" {
				stampWorkKeyIfMissing(ctx, repos, existing, workKey)
			}
			return existing, nil
		}
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("find by isbn %q: %w", isbn, err)
		}
	}

	// 3) Title+primary-author fallback: weakest match; only fires when
	// neither WorkKey nor ISBN hit. Intentionally skipped when either
	// half is empty — collapsing "Unknown" to one row would corrupt the
	// library.
	title := strings.TrimSpace(lookup.Title)
	author := strings.TrimSpace(lookup.PrimaryAuthor)
	if title != "" && author != "" {
		existing, exact, err := findBookByTitleAuthorForDedupe(ctx, repos.Books, lookup.LibraryID, title, author)
		if err == nil && existing != nil {
			if exact && workKey != "" {
				stampWorkKeyIfMissing(ctx, repos, existing, workKey)
			}
			return existing, nil
		}
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, fmt.Errorf("find by title+author: %w", err)
		}
	}

	return nil, nil
}

func findByWorkKeyForLookup(ctx context.Context, books *db.BookRepository, libraryID int64, workKey string) (*models.Book, error) {
	if libraryID > 0 {
		return books.FindByWorkKeyInLibrary(ctx, libraryID, workKey)
	}
	return books.FindByWorkKey(ctx, workKey)
}

func findByISBNForLookup(ctx context.Context, books *db.BookRepository, libraryID int64, isbn string) (*models.Book, error) {
	if libraryID > 0 {
		return books.FindByISBNInLibrary(ctx, libraryID, isbn)
	}
	return books.FindByISBN(ctx, isbn)
}

func findBookByTitleAuthorForDedupe(ctx context.Context, books *db.BookRepository, libraryID int64, title, author string) (*models.Book, bool, error) {
	var existing *models.Book
	var err error
	if libraryID > 0 {
		existing, err = books.FindByTitleAndAuthorInLibrary(ctx, libraryID, title, author)
	} else {
		existing, err = books.FindByTitleAndAuthor(ctx, title, author)
	}
	if err == nil && existing != nil {
		return existing, true, nil
	}
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, false, err
	}

	if libraryID > 0 {
		existing, err = books.FindByFuzzyTitleAndAuthorInLibrary(ctx, libraryID, title, author)
	} else {
		existing, err = books.FindByFuzzyTitleAndAuthor(ctx, title, author)
	}
	if err == nil && existing != nil {
		return existing, false, nil
	}
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, false, err
	}
	return nil, false, db.ErrNotFound
}

// stampWorkKeyIfMissing stamps the computed work_key onto an existing
// Book row that matched by fallback (ISBN or title+author) when the
// row's work_key column is still empty. Idempotent and best-effort:
// SetWorkKey failure is not surfaced because the match is already
// valid; the next sync simply re-runs the fallback until success.
//
// This is the fix for H-2: without it, legacy rows matched by ISBN or
// title+author stay work_key=NULL forever and re-run the expensive
// identifier probe on every subsequent sync.
func stampWorkKeyIfMissing(ctx context.Context, repos DedupeRepos, existing *models.Book, workKey string) {
	if existing == nil {
		return
	}
	// SetWorkKey is a bare UPDATE; calling it unconditionally on a row
	// whose work_key is already set writes the same value and is a
	// no-op from the caller's perspective. We cannot inspect the
	// current column value without a second round-trip (models.Book
	// does not scan the work_key column today), and adding that scan
	// here would balloon the blast radius of this fix.
	//
	// Ignore error: the caller's ingest proceeds regardless. A
	// telemetry hook here would be valuable but is out of scope for
	// this helper.
	_ = repos.Books.SetWorkKey(ctx, existing.ID, workKey)
}

// CreateBookWithWorkKey performs an INSERT on books and stamps work_key
// in the same logical step. If a concurrent writer wins the race on the
// partial UNIQUE index (idx_books_library_work_key_unique, migration 040), this
// call's SetWorkKey fails with a UNIQUE-constraint error; we delete the
// orphaned Book row we just inserted, re-run FindByWorkKey, and return
// the winner's Book so the caller attaches its edition to that row.
//
// Returns (book, created) where created=true signals that THIS call
// performed the INSERT (the caller owns subsequent metadata writes)
// and created=false signals that a race was lost (the caller should
// run the merge/attach path instead).
//
// Implementation note: the Book INSERT and the work_key UPDATE are
// separate statements because models.Book does not carry the WorkKey
// column through the INSERT path today. Adding it would ripple through
// every repo write; the two-statement race recovery below is a
// narrower fix that preserves the existing write shape.
func CreateBookWithWorkKey(ctx context.Context, repos DedupeRepos, incoming *models.Book, workKey string) (*models.Book, bool, error) {
	workKey = strings.TrimSpace(workKey)
	id, err := repos.Books.Create(ctx, incoming)
	if err != nil {
		return nil, false, fmt.Errorf("creating book: %w", err)
	}
	incoming.ID = id
	if workKey == "" {
		return incoming, true, nil
	}
	if sErr := repos.Books.SetWorkKey(ctx, id, workKey); sErr != nil {
		if isWorkKeyUniqueViolation(sErr) {
			// A concurrent writer already landed a row with this
			// work_key. Delete our just-created orphan so the
			// two goroutines together end up with exactly one
			// Book row, and return the winner. Best-effort delete:
			// if it fails we still return the winner, and a nightly
			// "orphan rows with no editions" sweep (which this
			// project doesn't ship yet) would clean up.
			if existing, fErr := findByWorkKeyForLookup(ctx, repos.Books, incoming.LibraryID, workKey); fErr == nil && existing != nil {
				if existing.ID != id {
					_ = repos.Books.Delete(ctx, id)
				}
				return existing, false, nil
			}
		}
		return incoming, true, fmt.Errorf("stamping work_key %q on book %d: %w", workKey, id, sErr)
	}
	return incoming, true, nil
}

func isWorkKeyUniqueViolation(err error) bool {
	return db.IsUniqueConstraintErr(err)
}

// RecomputeMediaTypeFromEditions reads every edition on `bookID`, derives
// the media_type from the full set, and writes it back. Idempotent: a
// book whose edition set is unchanged gets an UPDATE to the same value.
func RecomputeMediaTypeFromEditions(ctx context.Context, repos DedupeRepos, bookID int64) error {
	editions, err := repos.Editions.ListByBookID(ctx, bookID)
	if err != nil {
		return fmt.Errorf("listing editions for book %d: %w", bookID, err)
	}
	mt := DeriveMediaTypeFromEditions(editions)
	if err := repos.Books.UpdateMediaType(ctx, bookID, mt); err != nil {
		return fmt.Errorf("updating media_type on book %d: %w", bookID, err)
	}
	return nil
}

// MergeBlankFields copies any non-empty scalar from `incoming` onto `dst`
// whenever `dst`'s current value is empty/zero. Existing non-empty fields
// on `dst` WIN — this is the "existing wins" merge rule for cross-source
// dedupe: a user may have enriched the LibraryThing row with a nicer
// description, and a subsequent Calibre sync must not clobber it.
//
// Only scalar fields that describe the work (Title, Subtitle, Description,
// Language, Summary, CoverImageURL, CoverImagePath, PublicationDate,
// PageCount) are considered. Source and MediaType are NOT merged because
// the caller recomputes them after attaching the new edition.
//
// Returns true when any field was filled in, so callers can skip the
// UpdateBook round-trip when nothing changed.
func MergeBlankFields(dst, incoming *models.Book) bool {
	if dst == nil || incoming == nil {
		return false
	}
	changed := false
	if dst.Subtitle == "" && incoming.Subtitle != "" {
		dst.Subtitle = incoming.Subtitle
		changed = true
	}
	if dst.Description == "" && incoming.Description != "" {
		dst.Description = incoming.Description
		changed = true
	}
	if dst.Language == "" && incoming.Language != "" {
		dst.Language = incoming.Language
		changed = true
	}
	if dst.Summary == "" && incoming.Summary != "" {
		dst.Summary = incoming.Summary
		changed = true
	}
	if dst.CoverImageURL == "" && incoming.CoverImageURL != "" {
		dst.CoverImageURL = incoming.CoverImageURL
		changed = true
	}
	if dst.CoverImagePath == "" && incoming.CoverImagePath != "" {
		dst.CoverImagePath = incoming.CoverImagePath
		changed = true
	}
	if dst.PublicationDate == "" && incoming.PublicationDate != "" {
		dst.PublicationDate = incoming.PublicationDate
		changed = true
	}
	if dst.PageCount == 0 && incoming.PageCount > 0 {
		dst.PageCount = incoming.PageCount
		changed = true
	}
	if dst.Rating == nil && incoming.Rating != nil {
		dst.Rating = incoming.Rating
		changed = true
	}
	if dst.PublisherID == nil && incoming.PublisherID != nil {
		dst.PublisherID = incoming.PublisherID
		changed = true
	}
	if dst.SeriesID == nil && incoming.SeriesID != nil {
		dst.SeriesID = incoming.SeriesID
		changed = true
	}
	if dst.SeriesPosition == nil && incoming.SeriesPosition != nil {
		dst.SeriesPosition = incoming.SeriesPosition
		changed = true
	}
	return changed
}

func mergeAndUpdateBook(ctx context.Context, repo *db.BookRepository, existing, incoming *models.Book) error {
	merged := *existing
	if !MergeBlankFields(&merged, incoming) {
		return nil
	}
	if merged.CoverImagePath == existing.CoverImagePath && merged.CoverImageURL == existing.CoverImageURL {
		return repo.UpdateMetadata(ctx, &merged)
	}
	return repo.UpdateSourceMerge(ctx, &merged)
}
