package db

import (
	"context"
	"fmt"
)

// CalibreCopyRepairSource identifies a source mapping and its configured registration.
type CalibreCopyRepairSource struct {
	MappingID        int64
	CalibreLibraryID int64
	CalibreBookID    int64
	SourceUUID       string
	LibraryName      string
	LibraryPath      string
	AssetRoot        string
	Active           bool
}

// ListCopyRepairSources lists mappings for one catalog book in its owning library.
func (r *CalibreRepository) ListCopyRepairSources(ctx context.Context, ownerID, bookID int64) ([]CalibreCopyRepairSource, error) {
	return r.listCopyRepairSources(ctx, r.db.Reader(), ownerID, bookID)
}

func (r *CalibreRepository) listCopyRepairSources(ctx context.Context, reader calibreCopySplitReader, ownerID, bookID int64) ([]CalibreCopyRepairSource, error) {
	query := r.rewrite(`SELECT m.id, m.library_id, m.calibre_book_id, m.source_book_uuid, l.name, l.library_path,
		COALESCE(m.asset_root, ''), l.is_active
		FROM calibre_book_mappings m
		JOIN books b ON b.id = m.book_id
		JOIN calibre_libraries l ON l.id = m.library_id AND l.owner_library_id = b.library_id
		WHERE b.library_id = ? AND b.id = ?
		ORDER BY m.library_id, m.calibre_book_id`)
	//#nosec G701 -- owner and catalog book ID are bound parameters
	rows, err := reader.QueryContext(ctx, query, ownerID, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing Calibre repair sources: %w", err)
	}
	defer rows.Close()

	var sources []CalibreCopyRepairSource
	for rows.Next() {
		var source CalibreCopyRepairSource
		if err := rows.Scan(&source.MappingID, &source.CalibreLibraryID, &source.CalibreBookID, &source.SourceUUID,
			&source.LibraryName, &source.LibraryPath, &source.AssetRoot, &source.Active); err != nil {
			return nil, fmt.Errorf("reading Calibre repair source: %w", err)
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading Calibre repair sources: %w", err)
	}
	return sources, nil
}
