package db

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/sources"
)

// CalibreFormatAsset describes the observed state of a format in one mapping.
type CalibreFormatAsset struct {
	Format        string
	EditionFormat string
	Path          string
	Hash          string
	Size          int64
}

type calibreMappedBook struct {
	calibreMappedTitle
	libraryID       int64
	root            sql.NullString
	sourceCover     string
	hasSourceCover  int64
	catalogCover    string
	catalogCoverURL string
	selectedCover   sql.NullInt64
}

type calibreRefreshResult struct {
	title         CalibreTitleRefresh
	assetsChanged bool
}

// RefreshMappedBook commits title and asset changes together for one observation.
func (r *CalibreRepository) RefreshMappedBook(ctx context.Context, mappingID int64, root, observedTitle, observedUUID, cover string, formats []CalibreFormatAsset) (CalibreTitleRefresh, bool, error) {
	result, err := withSerializableTx(ctx, r.db.Writer(), "Calibre book refresh", func(tx *sql.Tx) (calibreRefreshResult, error) {
		var state calibreMappedBook
		query := r.rewrite(`SELECT m.library_id, b.id, m.calibre_book_id, b.title, m.source_title_baseline, m.source_book_uuid,
			m.asset_root, m.source_cover_path, m.source_cover_available, COALESCE(b.cover_image_path, ''), COALESCE(b.cover_image_url, ''),
			b.cover_calibre_mapping_id
			FROM calibre_book_mappings m JOIN calibre_libraries l ON l.id = m.library_id
			JOIN books b ON b.id = m.book_id AND b.library_id = l.owner_library_id
			WHERE m.id = ? AND l.library_path = ?`)
		//#nosec G701 -- mapping and root are bound parameters
		err := tx.QueryRowContext(ctx, query, mappingID, root).Scan(&state.libraryID, &state.bookID, &state.calibreID, &state.catalog, &state.baseline, &state.uuid,
			&state.root, &state.sourceCover, &state.hasSourceCover, &state.catalogCover, &state.catalogCoverURL, &state.selectedCover)
		if err != nil {
			return calibreRefreshResult{}, fmt.Errorf("reading Calibre source for mapping %d: %w", mappingID, err)
		}

		matches, err := r.verifyMappedSource(ctx, tx, state, observedUUID, formats)
		if err != nil {
			return calibreRefreshResult{}, err
		}
		if !matches {
			err := r.withdrawMappedAssets(ctx, tx, mappingID, root)
			return calibreRefreshResult{title: state.conflict(observedTitle, true)}, err
		}
		if state.uuid == "" && observedUUID != "" {
			if err := r.bindVerifiedSource(ctx, tx, mappingID, observedUUID); err != nil {
				return calibreRefreshResult{}, err
			}
			state.uuid = observedUUID
		}

		title, err := r.refreshMappedTitle(ctx, tx, mappingID, state.calibreMappedTitle, observedTitle, observedUUID)
		if err != nil || observedUUID == "" {
			return calibreRefreshResult{title: title}, err
		}
		changed, err := r.refreshMappedAssets(ctx, tx, mappingID, root, state, cover, formats)
		return calibreRefreshResult{title: title, assetsChanged: changed}, err
	})
	return result.title, result.assetsChanged, err
}

func (r *CalibreRepository) verifyMappedSource(ctx context.Context, tx *sql.Tx, state calibreMappedBook, observedUUID string, formats []CalibreFormatAsset) (bool, error) {
	if state.uuid != "" || observedUUID == "" {
		return state.uuid == observedUUID, nil
	}
	hashes := make([]string, 0, len(formats))
	for _, format := range formats {
		hashes = append(hashes, format.Hash)
	}
	return r.verifyLegacyCalibreMapping(ctx, tx, state.libraryID, state.calibreID, state.bookID, hashes)
}

func (r *CalibreRepository) verifyLegacyCalibreMapping(ctx context.Context, tx *sql.Tx, libraryID, calibreID, bookID int64, hashes []string) (bool, error) {
	query := r.rewrite(`SELECT EXISTS (
		SELECT 1 FROM calibre_book_presence p JOIN calibre_sync_log s ON s.id = p.sync_log_id
		WHERE p.library_id = ? AND p.calibre_book_id = ? AND p.book_id = ? AND p.file_hash = ?
			AND s.library_id = p.library_id AND s.status = 'completed'
	)`)
	for _, hash := range hashes {
		if hash == emptyCalibreFileHash {
			continue
		}
		var found bool
		//#nosec G701 -- source coordinates and digest are bound parameters
		if err := tx.QueryRowContext(ctx, query, libraryID, calibreID, bookID, hash).Scan(&found); err != nil {
			return false, fmt.Errorf("checking legacy source digest: %w", err)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

func (r *CalibreRepository) bindVerifiedSource(ctx context.Context, tx *sql.Tx, mappingID int64, sourceUUID string) error {
	query := r.rewrite(`UPDATE calibre_book_mappings SET source_book_uuid = ?, last_sync_at = ? WHERE id = ?`)
	//#nosec G701 -- identifier, timestamp and mapping ID are bound parameters
	if _, err := tx.ExecContext(ctx, query, sourceUUID, models.Now(), mappingID); err != nil {
		return fmt.Errorf("binding verified Calibre source: %w", err)
	}
	return nil
}

type calibreAssetWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// WithdrawMappedAssets prevents a mismatched or absent source from
// serving its last observed asset coordinates, while preserving its records.
func (r *CalibreRepository) WithdrawMappedAssets(ctx context.Context, mappingID int64, root string) error {
	return r.withdrawMappedAssets(ctx, r.db.Writer(), mappingID, root)
}

func (r *CalibreRepository) withdrawMappedAssets(ctx context.Context, writer calibreAssetWriter, mappingID int64, root string) error {
	query := r.rewrite(`UPDATE calibre_book_mappings SET asset_root = ''
		WHERE id = ? AND (asset_root IS NULL OR asset_root <> '')
		AND EXISTS (SELECT 1 FROM calibre_libraries l WHERE l.id = calibre_book_mappings.library_id AND l.library_path = ?)`)
	//#nosec G701 -- mapping and configured root are bound parameters
	if _, err := writer.ExecContext(ctx, query, mappingID, root); err != nil {
		return fmt.Errorf("withdrawing assets for mapping %d: %w", mappingID, err)
	}
	return nil
}

func (r *CalibreRepository) refreshMappedAssets(ctx context.Context, tx *sql.Tx, mappingID int64, root string, state calibreMappedBook, cover string, formats []CalibreFormatAsset) (bool, error) {
	coverOwned, err := r.ownsMappedCover(ctx, tx, mappingID, state)
	if err != nil {
		return false, err
	}
	tracked, err := r.listMappedFormats(ctx, tx, mappingID)
	if err != nil {
		return false, err
	}
	changed := false
	for _, format := range formats {
		if !IsCanonicalSHA256Hex(format.Hash) {
			return false, fmt.Errorf("invalid Calibre asset hash for format %q", format.Format)
		}
		updated, oldPath, err := r.writeMappedFormat(ctx, tx, mappingID, state.bookID, state.calibreID, tracked[format.Format], format)
		if err != nil {
			return false, err
		}
		delete(tracked, format.Format)
		if updated {
			if err := r.updateMappedFormatSummary(ctx, tx, state.bookID, oldPath, format); err != nil {
				return false, err
			}
			changed = true
		}
	}

	withdrawn, err := r.withdrawMissingFormats(ctx, tx, tracked)
	if err != nil {
		return false, err
	}
	hasCover := int64(0)
	priorCover := state.sourceCover
	if cover != "" {
		hasCover = 1
		priorCover = cover
	} else if coverOwned {
		priorCover = state.catalogCover
	}
	if coverOwned && cover != "" && cover != state.catalogCover && state.catalogCoverURL == "" {
		query := r.rewrite(`UPDATE books SET cover_image_path = ?, updated_at = ? WHERE id = ?`)
		//#nosec G701 -- cover, timestamp and book ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, cover, models.Now(), state.bookID); err != nil {
			return false, fmt.Errorf("moving cover for book %d: %w", state.bookID, err)
		}
		changed = true
	}
	if !state.root.Valid || state.root.String != root || state.sourceCover != priorCover || state.hasSourceCover != hasCover {
		query := r.rewrite(`UPDATE calibre_book_mappings SET asset_root = ?, source_cover_path = ?, source_cover_available = ? WHERE id = ?`)
		//#nosec G701 -- cover, availability and mapping ID are bound parameters
		if _, err := tx.ExecContext(ctx, query, root, priorCover, hasCover, mappingID); err != nil {
			return false, fmt.Errorf("saving asset source for mapping %d: %w", mappingID, err)
		}
		changed = true
	}
	return changed || withdrawn, nil
}

func (r *CalibreRepository) ownsMappedCover(ctx context.Context, tx *sql.Tx, mappingID int64, state calibreMappedBook) (bool, error) {
	if state.catalogCover == "" {
		return false, nil
	}
	if state.selectedCover.Valid {
		return state.selectedCover.Int64 == mappingID && state.sourceCover == state.catalogCover, nil
	}
	if state.sourceCover != "" {
		return state.sourceCover == state.catalogCover, nil
	}
	if filepath.Base(state.catalogCover) != "cover.jpg" {
		return false, nil
	}
	// A legacy cover has no source record. The saved directory of an
	// imported format gives us evidence for its origin, even when two
	// Calibre mappings share an integer ID and neither can adopt that file.
	query := r.rewrite(`SELECT f.file_path FROM digital_files f JOIN editions e ON e.id = f.edition_id
		WHERE e.book_id = ? AND e.source_id = ? AND f.calibre_id = ? AND f.calibre_mapping_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM calibre_book_mappings m WHERE m.book_id = e.book_id
			AND m.id <> ? AND m.source_cover_path = ?)`)
	//#nosec G701 -- book and cover coordinates are bound parameters
	rows, err := tx.QueryContext(ctx, query, state.bookID, sources.CalibreID, state.calibreID, mappingID, state.catalogCover)
	if err != nil {
		return false, fmt.Errorf("checking legacy Calibre cover: %w", err)
	}
	defer rows.Close()
	coverDir := filepath.Dir(state.catalogCover)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return false, fmt.Errorf("reading legacy Calibre format path: %w", err)
		}
		if filepath.Dir(path) == coverDir {
			return true, nil
		}
	}
	return false, rows.Err()
}

type trackedCalibreFormat struct {
	id        int64
	path      string
	hash      sql.NullString
	size      sql.NullInt64
	available int64
}

func (r *CalibreRepository) listMappedFormats(ctx context.Context, tx *sql.Tx, mappingID int64) (map[string]trackedCalibreFormat, error) {
	query := r.rewrite(`SELECT calibre_format, id, file_path, file_hash, file_size, calibre_available
		FROM digital_files WHERE calibre_mapping_id = ?`)
	//#nosec G701 -- source mapping ID is bound
	rows, err := tx.QueryContext(ctx, query, mappingID)
	if err != nil {
		return nil, fmt.Errorf("listing mapped assets: %w", err)
	}
	defer rows.Close()
	formats := make(map[string]trackedCalibreFormat)
	for rows.Next() {
		var name string
		var format trackedCalibreFormat
		if err := rows.Scan(&name, &format.id, &format.path, &format.hash, &format.size, &format.available); err != nil {
			return nil, fmt.Errorf("reading mapped asset: %w", err)
		}
		formats[name] = format
	}
	return formats, rows.Err()
}

func (r *CalibreRepository) withdrawMissingFormats(ctx context.Context, tx *sql.Tx, formats map[string]trackedCalibreFormat) (bool, error) {
	query := r.rewrite(`UPDATE digital_files SET calibre_available = 0 WHERE id = ?`)
	changed := false
	for _, format := range formats {
		if format.available == 0 {
			continue
		}
		//#nosec G701 -- file ID is bound
		if _, err := tx.ExecContext(ctx, query, format.id); err != nil {
			return false, fmt.Errorf("withdrawing unobserved Calibre format %d: %w", format.id, err)
		}
		changed = true
	}
	return changed, nil
}

func (r *CalibreRepository) writeMappedFormat(ctx context.Context, tx *sql.Tx, mappingID, bookID, calibreID int64, tracked trackedCalibreFormat, format CalibreFormatAsset) (bool, string, error) {
	if tracked.id != 0 {
		if tracked.available == 1 && tracked.path == format.Path && tracked.hash.String == format.Hash && tracked.size.Valid && tracked.size.Int64 == format.Size {
			return false, tracked.path, nil
		}
		return r.updateMappedFile(ctx, tx, tracked.id, mappingID, tracked.path, format)
	}

	// Adopt a legacy row only if exactly one mapping could have produced it.
	// Several Calibre extensions can share the same catch-all edition.
	query := r.rewrite(`SELECT f.id, f.file_path FROM digital_files f JOIN editions e ON e.id = f.edition_id
		WHERE e.book_id = ? AND e.source_id = ? AND f.calibre_id = ? AND f.calibre_mapping_id IS NULL
		AND (SELECT COUNT(*) FROM calibre_book_mappings WHERE book_id = ? AND calibre_book_id = ?) = 1`)
	//#nosec G701 -- coordinates are bound parameters
	rows, err := tx.QueryContext(ctx, query, bookID, sources.CalibreID, calibreID, bookID, calibreID)
	if err != nil {
		return false, "", fmt.Errorf("querying legacy assets: %w", err)
	}
	var legacyID int64
	var oldPath string
	for rows.Next() {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			_ = rows.Close()
			return false, "", fmt.Errorf("reading legacy asset: %w", err)
		}
		if strings.EqualFold(filepath.Ext(path), "."+format.Format) {
			if legacyID != 0 {
				legacyID, oldPath = 0, ""
				break
			}
			legacyID, oldPath = id, path
		}
	}
	if err := rows.Close(); err != nil {
		return false, "", fmt.Errorf("closing legacy asset rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return false, "", fmt.Errorf("reading legacy assets: %w", err)
	}
	if legacyID != 0 {
		return r.updateMappedFile(ctx, tx, legacyID, mappingID, oldPath, format)
	}

	edition := &models.Edition{BookID: bookID, SourceID: sources.CalibreID, Format: format.EditionFormat}
	editionID, err := NewEditionsRepository(r.db).upsertByBookSourceFormat(ctx, edition, tx, tx)
	if err != nil {
		return false, "", err
	}
	query = r.rewrite(`INSERT INTO digital_files (edition_id, file_path, file_hash, file_size, calibre_id, calibre_mapping_id, calibre_format, calibre_available)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1)`)
	//#nosec G701 -- asset fields and coordinates are bound parameters
	result, err := tx.ExecContext(ctx, query, editionID, format.Path, format.Hash, format.Size, calibreID, mappingID, format.Format)
	if err != nil {
		return false, "", fmt.Errorf("saving mapped format %q: %w", format.Format, err)
	}
	count, err := result.RowsAffected()
	return count > 0, "", err
}

func (r *CalibreRepository) updateMappedFile(ctx context.Context, tx *sql.Tx, fileID, mappingID int64, oldPath string, format CalibreFormatAsset) (bool, string, error) {
	query := r.rewrite(`UPDATE digital_files SET calibre_mapping_id = ?, calibre_format = ?,
		file_path = ?, file_hash = ?, file_size = ?, calibre_available = 1 WHERE id = ?`)
	//#nosec G701 -- asset fields and row ID are bound parameters
	if _, err := tx.ExecContext(ctx, query, mappingID, format.Format, format.Path, format.Hash, format.Size, fileID); err != nil {
		return false, "", fmt.Errorf("updating mapped asset %d: %w", fileID, err)
	}
	return true, oldPath, nil
}

func (r *CalibreRepository) updateMappedFormatSummary(ctx context.Context, tx *sql.Tx, bookID int64, oldPath string, format CalibreFormatAsset) error {
	query := r.rewrite(insertBookFormat + r.db.Dialect().OnConflictDoUpdate(" (book_id, format)", `
			relative_path = excluded.relative_path, size_bytes = excluded.size_bytes
			WHERE book_formats.relative_path = ?`))
	//#nosec G701 -- the catalog format and paths are bound parameters
	if _, err := tx.ExecContext(ctx, query, bookID, format.Format, format.Path, format.Size, oldPath); err != nil {
		return fmt.Errorf("updating catalog format %q: %w", format.Format, err)
	}
	return nil
}

// CalibreMediaLocation pairs a book's observed path with its source root.
type CalibreMediaLocation struct {
	Root, Path string
	Size       int64
	// ExpectedHash is required when a legacy path lacks a pinned root.
	ExpectedHash string
}

// ListMediaLocations keeps each verified path paired with its own root. For a
// cover, managed reports whether the catalog path belongs to a Calibre copy.
// For a format it reports whether the book has any Calibre mappings. Shared
// format paths remain eligible while every mapping lacks recorded asset state.
// Once any source is tracked, legacy files need a uniquely attributable path.
func (r *CalibreRepository) ListMediaLocations(ctx context.Context, bookID int64, format, catalogCover, legacyPath string, legacySize int64) (locations []CalibreMediaLocation, managed bool, err error) {
	query := r.rewrite(`SELECT l.library_path, l.is_active, l.owner_library_id = b.library_id, b.cover_calibre_mapping_id, m.id,
			m.asset_root, m.source_cover_path, m.source_cover_available, f.file_path, f.file_size, legacy.file_path, legacy.file_size, legacy.file_hash
		FROM books b JOIN calibre_book_mappings m ON m.book_id = b.id
		JOIN calibre_libraries l ON l.id = m.library_id
		LEFT JOIN digital_files f ON f.calibre_mapping_id = m.id AND f.calibre_format = ? AND f.calibre_available = 1
		LEFT JOIN (
		SELECT d.calibre_id, MIN(d.file_path) AS file_path, MIN(d.file_size) AS file_size, MIN(d.file_hash) AS file_hash
		FROM digital_files d JOIN editions e ON e.id = d.edition_id
		WHERE e.book_id = ? AND e.source_id = ? AND d.calibre_mapping_id IS NULL AND ? <> ''
			AND LOWER(SUBSTR(d.file_path, LENGTH(d.file_path) - LENGTH(?) + 1)) = ?
		GROUP BY d.calibre_id HAVING COUNT(*) = 1
	) legacy ON m.asset_root IS NULL AND legacy.calibre_id = m.calibre_book_id
		AND NOT EXISTS (SELECT 1 FROM calibre_book_mappings other
			WHERE other.book_id = m.book_id AND other.calibre_book_id = m.calibre_book_id AND other.id <> m.id)
	WHERE b.id = ? ORDER BY l.id, m.id`)
	suffix := "." + strings.ToLower(format)
	//#nosec G701 -- format, extension, source and book ID are bound parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, format, bookID, sources.CalibreID, format, suffix, suffix, bookID)
	if err != nil {
		return nil, false, fmt.Errorf("listing Calibre media for book %d: %w", bookID, err)
	}
	defer rows.Close()
	var fallback, attributableLegacy []CalibreMediaLocation
	var recordedAssets bool
	for rows.Next() {
		var location CalibreMediaLocation
		var active, coverAvailable, mappingID int64
		var sameOwner bool
		var selectedCover sql.NullInt64
		var root, filePath, legacyFilePath, legacyHash sql.NullString
		var size, legacyFileSize sql.NullInt64
		var cover string
		if err := rows.Scan(&location.Root, &active, &sameOwner, &selectedCover, &mappingID, &root, &cover, &coverAvailable, &filePath, &size, &legacyFilePath, &legacyFileSize, &legacyHash); err != nil {
			return nil, false, fmt.Errorf("reading Calibre media for book %d: %w", bookID, err)
		}
		matchesCover := catalogCover != "" && cover == catalogCover
		if format == "" && selectedCover.Valid {
			managed = true
			if selectedCover.Int64 != mappingID || !matchesCover {
				continue
			}
		}
		managed = managed || format != "" || matchesCover
		recordedAssets = recordedAssets || root.Valid
		if active != 1 || !sameOwner || location.Root == "" || (root.Valid && root.String != location.Root) {
			continue
		}
		if format == "" {
			if coverAvailable != 1 {
				continue
			}
			location.Path = cover
			if matchesCover {
				locations = append(locations, location)
			} else if cover != "" {
				fallback = append(fallback, location)
			}
			continue
		}
		if filePath.Valid {
			location.Path, location.Size = filePath.String, size.Int64
			locations = append(locations, location)
		} else if !root.Valid {
			if legacyPath != "" {
				fallback = append(fallback, CalibreMediaLocation{Root: location.Root, Path: legacyPath, Size: legacySize})
			}
			if legacyFilePath.Valid && IsCanonicalSHA256Hex(legacyHash.String) {
				attributableLegacy = append(attributableLegacy, CalibreMediaLocation{
					Root: location.Root, Path: legacyFilePath.String, Size: legacyFileSize.Int64, ExpectedHash: legacyHash.String,
				})
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterating Calibre media for book %d: %w", bookID, err)
	}
	if format != "" && recordedAssets {
		fallback = attributableLegacy
	}
	return append(locations, fallback...), managed, nil
}
