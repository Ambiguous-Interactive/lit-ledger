package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// CalibreTitleRefresh describes the result of comparing a mapped source title
// with the catalog and the mapping's baseline.
type CalibreTitleRefresh struct {
	Updated  bool
	Conflict *models.CalibreTitleConflict
}

type calibreMappedTitle struct {
	bookID, calibreID int64
	catalog, uuid     string
	baseline          sql.NullString
}

func (title calibreMappedTitle) conflict(source string, identityChanged bool) CalibreTitleRefresh {
	return CalibreTitleRefresh{Conflict: &models.CalibreTitleConflict{
		CalibreBookID:         title.calibreID,
		BookID:                title.bookID,
		SourceTitle:           source,
		CatalogTitle:          title.catalog,
		SourceIdentityChanged: identityChanged,
	}}
}

// RefreshMappedTitle updates a catalog title only when the source changed and
// the catalog still matches the baseline. It is the legacy path for mappings
// without a source UUID: identity cannot be confirmed there, so fields adopt
// equal values, keep curator drift without a write, and report the rest. Sync
// uses RefreshMappedBook to verify the source UUID and commit the title
// together with its fields and assets.
func (r *CalibreRepository) RefreshMappedTitle(ctx context.Context, mappingID int64, sourceTitle, sourceUUID string, fields CalibreSourceFields) (CalibreTitleRefresh, []models.CalibreFieldConflict, bool, error) {
	result, err := withSerializableTx(ctx, r.db.Writer(), "Calibre title refresh", func(tx *sql.Tx) (calibreLegacyRefresh, error) {
		var title calibreMappedTitle
		query := r.rewrite(`
			SELECT b.id, m.calibre_book_id, b.title, m.source_title_baseline, m.source_book_uuid
			FROM calibre_book_mappings m
			JOIN calibre_libraries l ON l.id = m.library_id
			JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
			WHERE m.id = ?`)
		//#nosec G701 -- mapping ID is passed as a bound parameter
		if err := tx.QueryRowContext(ctx, query, mappingID).Scan(&title.bookID, &title.calibreID, &title.catalog, &title.baseline, &title.uuid); err != nil {
			return calibreLegacyRefresh{}, fmt.Errorf("reading Calibre title baseline for mapping %d: %w", mappingID, err)
		}
		refresh, err := r.refreshMappedTitle(ctx, tx, mappingID, title, sourceTitle, sourceUUID)
		if err != nil {
			return calibreLegacyRefresh{title: refresh}, err
		}
		fieldRefresh, err := r.refreshMappedFields(ctx, tx, mappingID, title.bookID, title.calibreID, fields, false)
		return calibreLegacyRefresh{title: refresh, fieldConflicts: fieldRefresh.Conflicts, fieldsUpdated: fieldRefresh.Updated}, err
	})
	return result.title, result.fieldConflicts, result.fieldsUpdated, err
}

// calibreLegacyRefresh carries the title-and-field outcome of the
// UUID-less refresh path into the sync log accounting.
type calibreLegacyRefresh struct {
	title          CalibreTitleRefresh
	fieldConflicts []models.CalibreFieldConflict
	fieldsUpdated  bool
}

func (r *CalibreRepository) refreshMappedTitle(ctx context.Context, tx *sql.Tx, mappingID int64, title calibreMappedTitle, sourceTitle, sourceUUID string) (CalibreTitleRefresh, error) {
	var result CalibreTitleRefresh
	if title.baseline.Valid && sourceTitle == title.baseline.String && title.uuid == sourceUUID {
		return result, nil
	}
	identityChanged := title.uuid != "" && title.uuid != sourceUUID
	canRefresh := title.uuid != "" && title.uuid == sourceUUID && title.baseline.Valid &&
		title.catalog == title.baseline.String && strings.TrimSpace(sourceTitle) != ""
	if identityChanged || (sourceTitle != title.catalog && !canRefresh) {
		return title.conflict(sourceTitle, identityChanged), nil
	}
	if sourceTitle != title.catalog {
		query := r.rewrite(`UPDATE books SET title = ?, updated_at = ? WHERE id = ?`)
		//#nosec G701 -- refreshed title, timestamp and book ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, sourceTitle, models.Now(), title.bookID); err != nil {
			return result, fmt.Errorf("refreshing title of book %d: %w", title.bookID, err)
		}
		result.Updated = true
	}

	query := r.rewrite(`UPDATE calibre_book_mappings SET source_title_baseline = ?, source_book_uuid = ?, last_sync_at = ? WHERE id = ?`)
	//#nosec G701 -- baseline, timestamp and mapping ID are bound parameters
	if _, err := tx.ExecContext(ctx, query, sourceTitle, sourceUUID, models.Now(), mappingID); err != nil {
		return result, fmt.Errorf("saving Calibre title baseline for mapping %d: %w", mappingID, err)
	}
	return result, nil
}
