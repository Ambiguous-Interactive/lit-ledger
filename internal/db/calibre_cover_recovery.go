package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// RecoverLegacyCover records an operator-confirmed UUID and cover as one
// update. The supplied library and old catalog path guard against stale
// operator input and concurrent changes to the book or source.
func (r *CalibreRepository) RecoverLegacyCover(ctx context.Context, library *models.CalibreLibrary, calibreID, bookID int64, uuid, oldPath, cover string) error {
	_, err := withSerializableTx(ctx, r.db.Writer(), "Calibre cover recovery", func(tx *sql.Tx) (struct{}, error) {
		var mappingID int64
		var savedUUID, catalogPath, catalogURL, savedCover string
		var selectedMapping sql.NullInt64
		var assetRoot sql.NullString
		var coverAvailable int64
		query := r.rewrite(`SELECT m.id, m.source_book_uuid, COALESCE(b.cover_image_path, ''),
			COALESCE(b.cover_image_url, ''), b.cover_calibre_mapping_id, m.asset_root,
			m.source_cover_path, m.source_cover_available
			FROM calibre_book_mappings m JOIN calibre_libraries l ON l.id = m.library_id
			JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
			WHERE l.id = ? AND l.library_path = ? AND l.is_active = 1
			AND m.calibre_book_id = ? AND b.id = ?`)
		//#nosec G701 -- library and book coordinates are bound parameters
		err := tx.QueryRowContext(ctx, query, library.ID, library.LibraryPath, calibreID, bookID).
			Scan(&mappingID, &savedUUID, &catalogPath, &catalogURL, &selectedMapping, &assetRoot, &savedCover, &coverAvailable)
		if errors.Is(err, sql.ErrNoRows) {
			return struct{}{}, fmt.Errorf("the selected Calibre source is not an active mapping for catalog book %d", bookID)
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("reading the current cover and Calibre mapping: %w", err)
		}
		if savedUUID != "" && savedUUID != uuid {
			return struct{}{}, fmt.Errorf("the Calibre mapping is bound to a different UUID")
		}
		alreadySelected := catalogURL == "" && catalogPath == cover && selectedMapping.Int64 == mappingID && savedUUID == uuid
		if alreadySelected && assetRoot.String == library.LibraryPath && savedCover == cover && coverAvailable == 1 {
			return struct{}{}, nil
		}
		if !alreadySelected && (catalogURL != "" || catalogPath != oldPath || selectedMapping.Valid) {
			return struct{}{}, fmt.Errorf("the catalog book no longer has the expected legacy cover")
		}

		if !assetRoot.Valid || assetRoot.String != library.LibraryPath {
			// Recovery observed the cover. A normal sync must verify any
			// formats again before they can be served under this root.
			query = r.rewrite(`UPDATE digital_files SET calibre_available = 0
				WHERE calibre_mapping_id = ? AND calibre_available = 1`)
			//#nosec G701 -- mapping ID is bound
			if _, err := tx.ExecContext(ctx, query, mappingID); err != nil {
				return struct{}{}, fmt.Errorf("withdrawing unverified Calibre formats: %w", err)
			}
		}
		query = r.rewrite(`UPDATE calibre_book_mappings SET source_book_uuid = ?,
			asset_root = ?, source_cover_path = ?, source_cover_available = 1 WHERE id = ?`)
		//#nosec G701 -- source coordinates and mapping ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, uuid, library.LibraryPath, cover, mappingID); err != nil {
			return struct{}{}, fmt.Errorf("saving the recovered Calibre source: %w", err)
		}
		if alreadySelected {
			return struct{}{}, nil
		}
		query = r.rewrite(`UPDATE books SET cover_image_path = ?, cover_calibre_mapping_id = ?, updated_at = ? WHERE id = ?`)
		//#nosec G701 -- cover coordinates, timestamp and book ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, cover, mappingID, models.Now(), bookID); err != nil {
			return struct{}{}, fmt.Errorf("saving the recovered catalog cover: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}
