package services

import (
	"context"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// OverlapService is a thin read-only facade over CalibreRepository that
// aggregates presence and tombstone data into product-level projections
// (overlap rows, per-book history timelines, and version lists). It owns no
// state beyond its repository handle; callers may share a single instance
// across goroutines.
type OverlapService struct {
	calibreRepo *db.CalibreRepository
}

// NewOverlapService constructs an OverlapService bound to the given
// CalibreRepository. The repo must outlive the service.
func NewOverlapService(repo *db.CalibreRepository) *OverlapService {
	return &OverlapService{calibreRepo: repo}
}

// BookPresenceTimeline is the merged history view returned by
// BookPresenceHistory: every presence observation recorded for a book
// together with every tombstone ever written against it, each slice sorted
// by its own natural temporal key (observed_at ASC, last_seen_at ASC).
// Callers render these two streams side-by-side on the per-book history page.
type BookPresenceTimeline struct {
	// BookID is the logical book the timeline describes. Matches the
	// bookID parameter passed to BookPresenceHistory.
	BookID int64
	// Observations lists every presence row for BookID in chronological
	// order. Empty (non-nil) slice when no observations exist.
	Observations []models.CalibreBookPresence
	// Tombstones lists every tombstone whose book_id matches BookID,
	// ordered by last_seen_at ASC. Empty (non-nil) slice when none exist.
	Tombstones []models.CalibreBookTombstone
}

// ListOverlap returns books observed in more than one Calibre library during
// the most recent completed sync of each library. The result is driven by the
// calibre_book_overlap VIEW, so a running or failed sync can never shadow the
// previous successful snapshot. LibraryIDs within each row are sorted
// ascending and rows are ordered by BookID.
func (s *OverlapService) ListOverlap(ctx context.Context) ([]models.CalibreOverlapRow, error) {
	rows, err := s.calibreRepo.ListOverlap(ctx)
	if err != nil {
		return nil, fmt.Errorf("overlap service: list overlap: %w", err)
	}
	return rows, nil
}

// BookPresenceHistory returns a unified timeline of presence observations and
// tombstones for the given book. The two streams are returned in separate
// slices (rather than merged into a tagged-union) so callers can render them
// with distinct visual treatments; both slices are sorted ascending on their
// natural temporal key. An unknown book yields empty slices, not an error.
func (s *OverlapService) BookPresenceHistory(ctx context.Context, bookID int64) (BookPresenceTimeline, error) {
	observations, err := s.calibreRepo.ListPresenceForBook(ctx, bookID)
	if err != nil {
		return BookPresenceTimeline{}, fmt.Errorf("overlap service: list presence for book %d: %w", bookID, err)
	}
	tombstones, err := s.calibreRepo.ListTombstonesForBook(ctx, bookID)
	if err != nil {
		return BookPresenceTimeline{}, fmt.Errorf("overlap service: list tombstones for book %d: %w", bookID, err)
	}
	return BookPresenceTimeline{
		BookID:       bookID,
		Observations: observations,
		Tombstones:   tombstones,
	}, nil
}

// BookVersions returns the distinct non-null file_hash values observed for
// the given book, each with its first/last observed timestamps and the set
// of libraries that have seen that hash. Two versions means two
// byte-distinct copies of the logical book exist somewhere in the fleet.
func (s *OverlapService) BookVersions(ctx context.Context, bookID int64) ([]models.BookVersion, error) {
	versions, err := s.calibreRepo.ListVersionsForBook(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("overlap service: list versions for book %d: %w", bookID, err)
	}
	return versions, nil
}
