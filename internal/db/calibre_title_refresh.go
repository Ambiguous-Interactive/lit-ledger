package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
)

// CalibreTitleRefresh describes the result of comparing a mapped source title
// with the catalog and the mapping's baseline.
type CalibreTitleRefresh struct {
	Updated  bool
	Conflict *models.CalibreTitleConflict
}

// RefreshMappedTitle updates a catalog title only when the source changed and
// the catalog still matches the baseline. Legacy mappings establish a baseline
// when both titles agree. A divergent observation leaves the baseline intact.
func (r *CalibreRepository) RefreshMappedTitle(ctx context.Context, mappingID int64, sourceTitle, sourceUUID string) (CalibreTitleRefresh, error) {
	return withSerializableTx(ctx, r.db.Writer(), "Calibre title refresh", func(tx *sql.Tx) (CalibreTitleRefresh, error) {
		var result CalibreTitleRefresh
		var bookID, calibreBookID int64
		var catalogTitle, mappedUUID string
		var baseline sql.NullString
		query := r.rewrite(`
			SELECT b.id, m.calibre_book_id, b.title, m.source_title_baseline, m.source_book_uuid
			FROM calibre_book_mappings m
			JOIN calibre_libraries l ON l.id = m.library_id
			JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
			WHERE m.id = ?`)
		//#nosec G701 -- mapping ID is passed as a bound parameter
		if err := tx.QueryRowContext(ctx, query, mappingID).Scan(&bookID, &calibreBookID, &catalogTitle, &baseline, &mappedUUID); err != nil {
			return result, fmt.Errorf("reading Calibre title baseline for mapping %d: %w", mappingID, err)
		}
		if baseline.Valid && sourceTitle == baseline.String && mappedUUID == sourceUUID {
			return result, nil
		}
		identityChanged := mappedUUID != "" && mappedUUID != sourceUUID
		canRefresh := mappedUUID != "" && mappedUUID == sourceUUID && baseline.Valid &&
			catalogTitle == baseline.String && strings.TrimSpace(sourceTitle) != ""
		if identityChanged || (sourceTitle != catalogTitle && !canRefresh) {
			result.Conflict = &models.CalibreTitleConflict{
				CalibreBookID:         calibreBookID,
				BookID:                bookID,
				SourceTitle:           sourceTitle,
				CatalogTitle:          catalogTitle,
				SourceIdentityChanged: identityChanged,
			}
			return result, nil
		}
		if sourceTitle != catalogTitle {
			query := r.rewrite(`UPDATE books SET title = ?, updated_at = ? WHERE id = ?`)
			//#nosec G701 -- refreshed title, timestamp and book ID are bound parameters
			if _, err := tx.ExecContext(ctx, query, sourceTitle, models.Now(), bookID); err != nil {
				return result, fmt.Errorf("refreshing title of book %d: %w", bookID, err)
			}
			result.Updated = true
		}

		query = r.rewrite(`UPDATE calibre_book_mappings SET source_title_baseline = ?, source_book_uuid = ?, last_sync_at = ? WHERE id = ?`)
		//#nosec G701 -- baseline, timestamp and mapping ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, sourceTitle, sourceUUID, models.Now(), mappingID); err != nil {
			return result, fmt.Errorf("saving Calibre title baseline for mapping %d: %w", mappingID, err)
		}
		return result, nil
	})
}
