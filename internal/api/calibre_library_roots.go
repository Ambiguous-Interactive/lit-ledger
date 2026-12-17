package api

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// calibreLibraryRootSource is the slice of the Calibre repository the per-book
// library-root resolver depends on.
type calibreLibraryRootSource interface {
	ListLibraryRootsForBook(ctx context.Context, bookID int64) (db.BookLibraryRoots, error)
	ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error)
}

// newCalibreLibraryRootResolver returns the canonical resolver wired by the
// router: the active libraries a book is actually mapped to, in library-id
// order.
//
// Books with no Calibre mapping fall back to the first active library, which
// is the behaviour every book had before this became per-book. That fallback
// only ever applies to rows the sync did not create, so it cannot reintroduce
// the wrong-library resolution it replaces.
//
// A failed mapping lookup is NOT an empty mapping: falling back there would let
// a transient DB error resolve a mapped book against an unrelated library and
// serve its file, which is the defect this resolver exists to close. On error
// the resolver returns no roots and the caller answers 404.
func newCalibreLibraryRootResolver(
	src calibreLibraryRootSource,
	logger *slog.Logger,
) calibreLibraryResolver {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(ctx context.Context, bookID int64) []string {
		mapping, err := src.ListLibraryRootsForBook(ctx, bookID)
		if err != nil {
			logger.LogAttrs(ctx, slog.LevelWarn,
				"listing calibre library roots for book failed",
				slog.Int64("bookId", bookID),
				slog.Any("error", err),
			)
			return nil
		}
		if len(mapping.ActiveRoots) > 0 {
			return mapping.ActiveRoots
		}
		if mapping.Mapped {
			// Calibre-mapped, but every library it maps to is deactivated (or
			// has a blank path). Falling back would resolve against a library
			// this book was never synced from and serve that library's file at
			// the same relative path.
			logger.LogAttrs(ctx, slog.LevelWarn,
				"calibre book maps only to inactive libraries",
				slog.Int64("bookId", bookID),
			)
			return nil
		}

		libs, err := src.ListLibraries(ctx)
		if err != nil {
			logger.LogAttrs(ctx, slog.LevelWarn,
				"listing calibre libraries failed",
				slog.Int64("bookId", bookID),
				slog.Any("error", err),
			)
			return nil
		}
		for i := range libs {
			if libs[i].IsActive && strings.TrimSpace(libs[i].LibraryPath) != "" {
				return []string{libs[i].LibraryPath}
			}
		}
		return nil
	}
}
